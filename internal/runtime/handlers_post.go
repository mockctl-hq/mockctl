package runtime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

func (e *RuntimeEngine) handlePost(ctx context.Context, w http.ResponseWriter, r *http.Request, endpoint generator.EndpointHandler) {
	flatPath := buildFlatPath(r, endpoint)
	collection, _ := extractCollectionAndIDWithPattern(flatPath, endpoint.Path)

	// Soft-delete restoration endpoint: POST /{collection}/{id}/restore
	if strings.HasSuffix(flatPath, "/restore") {
		parts := strings.Split(strings.Trim(flatPath, "/"), "/")
		if len(parts) >= 2 {
			restoreColl := parts[len(parts)-2]
			restoreID := parts[len(parts)-1]
			if len(parts) >= 3 && parts[len(parts)-1] == "restore" {
				restoreColl = strings.Join(parts[:len(parts)-2], "/")
				restoreID = parts[len(parts)-2]
			}
			cascade := r.URL.Query().Get("cascade") == "true"
			restored, err := CascadeRestore(ctx, e.state, restoreColl, restoreID, cascade)
			if err != nil {
				e.sendError(w, "NOT_FOUND", "Resource not found for restore", http.StatusNotFound)
				return
			}
			e.RecordMutationWithSession(shared.SessionFromContext(ctx), restoreColl, restoreID, "RESTORE", nil, restored)
			e.formatResponse(w, r, http.StatusOK, nil, restored)
			return
		}
	}

	var bodyBytes []byte
	if r.Body != nil {
		var err error
		bodyBytes, err = io.ReadAll(r.Body)
		if err != nil {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) {
				e.sendReqError(w, r, "PAYLOAD_TOO_LARGE", "Request payload exceeds maximum allowed size", http.StatusRequestEntityTooLarge)
				return
			}
			e.sendReqError(w, r, "INVALID_REQUEST", "Failed to read request body", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	}

	trimmed := bytes.TrimSpace(bodyBytes)
	// Batch JSON Array Ingestion [...]
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var batch []map[string]any
		if err := UnmarshalWithUseNumber(trimmed, &batch); err == nil {
			for _, item := range batch {
				if depProp, found := CheckDeprecatedProperties(item, endpoint.DeprecatedProps); found {
					if e.rejectDeprecated.Load() {
						FormatDeprecatedError(w, depProp)
						return
					}
					AppendDeprecatedPropsHeader(w, depProp)
				}
				if e.strictValidation.Load() {
					if nullProp, found := CheckNonNullableProperties(item, endpoint.NonNullableProps); found {
						FormatNonNullableError(w, nullProp)
						return
					}
				}
			}
			maxRecs := 0
			if ms, ok := e.state.(interface{ MaxRecords() int }); ok {
				maxRecs = ms.MaxRecords()
			}
			// Pre-generate IDs outside the transaction lock: GeneratePrimaryKey
			// reads the state store and would deadlock inside RunTransaction.
			preIDs := make([]string, len(batch))
			usedIDs := make(map[string]bool, len(batch))
			for i, item := range batch {
				pid := GeneratePrimaryKey(ctx, e.state, e.valueProvider, collection, endpoint, item)
				for usedIDs[pid] {
					if n, err := strconv.Atoi(pid); err == nil {
						pid = strconv.Itoa(n + 1)
					} else {
						pid = e.valueProvider.GenerateUUID(ctx)
					}
				}
				usedIDs[pid] = true
				item["id"] = pid
				preIDs[i] = pid
			}
			var createdList []map[string]any
			if atomicStore, ok := e.state.(shared.AtomicStateStore); ok {
				txErr := atomicStore.RunTransaction(ctx, func(staged map[string]map[string]map[string]any) error {
					collMap := staged[collection]
					if collMap == nil {
						collMap = make(map[string]map[string]any)
						staged[collection] = collMap
					}
					if maxRecs > 0 && len(collMap)+len(batch) > maxRecs {
						return shared.ErrLimitReached
					}
					for i, item := range batch {
						id := preIDs[i]
						if len(endpoint.UniqueFields) > 0 || len(endpoint.UniqueTogether) > 0 {
							if err := checkStagedUniqueness(collMap, id, item, endpoint.UniqueFields, endpoint.UniqueTogether); err != nil {
								return err
							}
						}
						if _, dup := collMap[id]; dup {
							return fmt.Errorf("%w: record with id '%s' already exists", shared.ErrConflict, id)
						}
						collMap[id] = item
						createdList = append(createdList, item)
					}
					return nil
				})
				if txErr != nil {
					e.sendStateWriteError(ctx, w, r, collection, "", txErr)
					return
				}
			} else {
				for _, item := range batch {
					id := GeneratePrimaryKey(ctx, e.state, e.valueProvider, collection, endpoint, item)
					if err := e.state.Insert(ctx, collection, id, item); err != nil {
						e.sendStateWriteError(ctx, w, r, collection, id, err)
						return
					}
					createdList = append(createdList, item)
				}
			}
			e.formatResponse(w, r, http.StatusCreated, endpointHeadersForStatus(endpoint, http.StatusCreated), createdList)
			return
		} else {
			e.sendJSONParseError(w, r, err)
			return
		}
	}

	var payload map[string]any
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if p, ok := DeserializeAndValidateMultipartPayload(w, r, endpoint); ok && p != nil {
			payload = p
		} else if !ok {
			return
		} else {
			payload = make(map[string]any)
		}
	} else if strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		if len(trimmed) > 0 && trimmed[0] == '{' {
			if err := UnmarshalWithUseNumber(trimmed, &payload); err != nil {
				e.sendJSONParseError(w, r, err)
				return
			}
		} else if m, _, err := ParseAndCoerceFormURLEncoded(trimmed); err == nil {
			payload = m
		} else {
			e.sendReqError(w, r, "INVALID_FORM_DATA", err.Error(), http.StatusBadRequest)
			return
		}
	} else if err := UnmarshalWithUseNumber(trimmed, &payload); err != nil {
		e.sendJSONParseError(w, r, err)
		return
	}
	ApplyDefaultBodyProps(payload, endpoint.DefaultBodyProps)

	// Deprecated Property Check (Section 6.327 / 6.96)
	if depProp, found := CheckDeprecatedProperties(payload, endpoint.DeprecatedProps); found {
		if e.rejectDeprecated.Load() {
			FormatDeprecatedError(w, depProp)
			return
		}
		AppendDeprecatedPropsHeader(w, depProp)
	}

	// Non-Nullable Property Check (Section 6.303)
	if e.strictValidation.Load() {
		if nullProp, found := CheckNonNullableProperties(payload, endpoint.NonNullableProps); found {
			FormatNonNullableError(w, nullProp)
			return
		}
	}

	delete(payload, "deletedAt")
	delete(payload, "cascadeBatchId")

	if parent, hasParent := ExtractSubResourceParent(endpoint.Path, r.URL.Path); hasParent {
		InjectSubResourceParentFK(payload, parent)
	}

	ApplyRecordTTL(payload, r.URL.Query(), endpoint.TTL)
	ApplySnakeTimestamps(payload, endpoint.DeclaredProperties, true)
	AutoGenerateNestedChildIDs(ctx, e.valueProvider, payload)

	upsertField := r.URL.Query().Get("_upsert_by")
	if upsertField == "" {
		upsertField = r.URL.Query().Get("upsert_by")
	}
	var idStr string
	insertedViaUpsert := false
	if upsertField != "" && payload[upsertField] != nil {
		if atomicStore, ok := e.state.(shared.AtomicStateStore); ok {
			// Pre-generate the ID outside the store's write lock: GeneratePrimaryKey
			// reads the store and would deadlock if invoked while UpsertByField holds it.
			newID := GeneratePrimaryKey(ctx, e.state, e.valueProvider, collection, endpoint, payload)
			upsertedID, isUpdate, err := atomicStore.UpsertByField(ctx, collection, upsertField, fmt.Sprint(payload[upsertField]), payload, endpoint.UniqueFields, endpoint.UniqueTogether, func() string {
				return newID
			})
			if err != nil {
				e.sendStateWriteError(ctx, w, r, collection, upsertedID, err)
				return
			}
			if isUpdate {
				e.RecordMutationWithSession(shared.SessionFromContext(ctx), collection, upsertedID, http.MethodPost, nil, payload)
				e.formatResponse(w, r, http.StatusOK, nil, payload)
				return
			}
			idStr = upsertedID
			insertedViaUpsert = true
		} else if updated, isUpdate, err := ProcessUpsertBy(ctx, e.state, e.historyStore, collection, payload, upsertField); isUpdate {
			if err != nil {
				e.sendReqError(w, r, "INTERNAL_ERROR", err.Error(), http.StatusInternalServerError)
				return
			}
			e.formatResponse(w, r, http.StatusOK, nil, updated)
			return
		}
	}

	if !insertedViaUpsert {
		idStr = GeneratePrimaryKey(ctx, e.state, e.valueProvider, collection, endpoint, payload)
		if atomicStore, ok := e.state.(shared.AtomicStateStore); ok {
			if err := atomicStore.InsertChecked(ctx, collection, idStr, payload, endpoint.UniqueFields, endpoint.UniqueTogether); err != nil {
				e.sendStateWriteError(ctx, w, r, collection, idStr, err)
				return
			}
		} else {
			if conflictFields, conflictVals, hasConflict := CheckUniqueTogether(ctx, e.state, collection, "", payload, endpoint.UniqueTogether); hasConflict {
				FormatCompoundUniqueError(w, conflictFields, conflictVals)
				return
			}
			if err := e.state.Insert(ctx, collection, idStr, payload); err != nil {
				e.sendStateWriteError(ctx, w, r, collection, idStr, err)
				return
			}
		}
	}

	e.RecordMutationWithSession(shared.SessionFromContext(ctx), collection, idStr, http.MethodPost, nil, payload)

	loc := fmt.Sprintf("/%s/%s", collection, idStr)
	if r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-Host") != "" || r.Header.Get("X-Forwarded-Proto") != "" {
		loc = ResolveClientBaseURL(r) + loc
	}
	w.Header().Set("Location", loc)
	if targetStatus, tmpl, ok := getMatchingTemplate(endpoint, r); ok && tmpl.IsOverride && tmpl.Body != nil {
		e.formatResponse(w, r, targetStatus, tmpl.Headers, tmpl.Body)
		return
	}
	respStatus := http.StatusCreated
	template, hasCreated := endpoint.Responses[http.StatusCreated]
	if !hasCreated {
		// RFC 9110: never answer with a status the operation did not declare.
		// Fall back to a declared 200 when 201 is absent.
		if okTemplate, hasOK := endpoint.Responses[http.StatusOK]; hasOK {
			respStatus = http.StatusOK
			template = okTemplate
		}
	}
	if template.Body == nil {
		if st, tmpl, ok := getMatchingTemplate(endpoint, r); ok && tmpl.Body != nil {
			respStatus = st
			template = tmpl
		}
	}
	respBody := any(payload)
	if template.Body != nil {
		if tmplMap, ok := template.Body.(map[string]any); ok && len(tmplMap) > 0 {
			merged := make(map[string]any, len(tmplMap)+len(payload))
			for k, v := range tmplMap {
				merged[k] = v
			}
			for k, v := range payload {
				merged[k] = v
			}
			delete(merged, "deletedAt")
			delete(merged, "cascadeBatchId")
			respBody = merged
		} else {
			respBody = template.Body
		}
	}
	e.formatResponse(w, r, respStatus, template.Headers, respBody)
}
