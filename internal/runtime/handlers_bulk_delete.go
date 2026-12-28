package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// handleBulkDelete deletes records matching query filters in the specified collection (RFC 6.223).
func (e *RuntimeEngine) handleBulkDelete(ctx context.Context, w http.ResponseWriter, r *http.Request, collection string, endpoint generator.EndpointHandler) {
	var bodyIDs []string
	if r.Body != nil {
		var rawIDs []any
		if err := DecodeWithUseNumber(r.Body, &rawIDs); err == nil && len(rawIDs) > 0 {
			for _, id := range rawIDs {
				if obj, isMap := id.(map[string]any); isMap {
					var objID any
					if endpoint.PrimaryKeyField != "" && obj[endpoint.PrimaryKeyField] != nil {
						objID = obj[endpoint.PrimaryKeyField]
					} else if obj["id"] != nil {
						objID = obj["id"]
					}
					if objID != nil && fmt.Sprint(objID) != "" {
						bodyIDs = append(bodyIDs, fmt.Sprint(objID))
					}
					continue
				}
				bodyIDs = append(bodyIDs, fmt.Sprint(id))
			}
		}
	}
	if len(r.URL.Query()) == 0 && len(bodyIDs) == 0 {
		e.sendReqError(w, r, "METHOD_NOT_ALLOWED", "Cannot DELETE a collection without filter query parameters or ID array body", http.StatusMethodNotAllowed)
		return
	}

	rawList, err := e.state.List(ctx, collection)
	if err != nil {
		if err == shared.ErrNotFound {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"deleted": 0,
				"ids":     []string{},
			})
			return
		}
		e.sendReqError(w, r, "INTERNAL_ERROR", err.Error(), http.StatusInternalServerError)
		return
	}

	policy := r.URL.Query().Get("onDelete")
	if r.URL.Query().Get("cascade") == "false" {
		policy = "restrict"
	}
	if policy == "" && endpoint.DeletePolicy != "" {
		policy = endpoint.DeletePolicy
	}
	if policy != "" {
		ctx = shared.ContextWithDeletePolicy(ctx, policy)
	}

	var toDelete []string
	if len(bodyIDs) > 0 {
		toDelete = bodyIDs
	} else {
		for _, doc := range rawList {
			if matchRecord(doc, r.URL.Query()) {
				docID := fmt.Sprint(doc["id"])
				if docID != "" && docID != "<nil>" {
					toDelete = append(toDelete, docID)
				}
			}
		}
	}

	var deletedIDs []string
	if atomicStore, ok := e.state.(shared.AtomicStateStore); ok {
		existingMap := make(map[string]bool, len(rawList))
		for _, doc := range rawList {
			if dID := fmt.Sprint(doc["id"]); dID != "" && dID != "<nil>" {
				existingMap[dID] = true
			}
		}
		validToDelete := make([]string, 0, len(toDelete))
		for _, dID := range toDelete {
			if existingMap[dID] {
				validToDelete = append(validToDelete, dID)
			}
		}
		if _, err := atomicStore.BulkDelete(ctx, collection, validToDelete); err != nil {
			var relErr *shared.RelationalConflictError
			if errors.As(err, &relErr) {
				e.formatResponse(w, r, http.StatusConflict, nil, map[string]any{
					"code":                 "CONFLICT",
					"error":                "CONFLICT",
					"message":              relErr.Error(),
					"violating_collection": relErr.Collection,
					"dependent_count":      relErr.Count,
				})
				return
			}
			if errors.Is(err, shared.ErrConflict) {
				e.sendReqError(w, r, "CONFLICT", "Cannot delete parent record: dependent child records exist", http.StatusConflict)
				return
			}
			e.sendReqError(w, r, "DELETE_FAILED", err.Error(), http.StatusInternalServerError)
			return
		}
		deletedIDs = validToDelete
	} else {
		deletedIDs = make([]string, 0, len(toDelete))
		for _, dID := range toDelete {
			if err := e.state.Delete(ctx, collection, dID); err == nil {
				deletedIDs = append(deletedIDs, dID)
			} else if err == shared.ErrConflict {
				e.sendReqError(w, r, "CONFLICT", "Cannot delete parent record: dependent child records exist", http.StatusConflict)
				return
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": true,
		"deleted": len(deletedIDs),
		"ids":     deletedIDs,
	})
}

// handleBulkPatch applies partial patches atomically across multiple records from an array body.
func (e *RuntimeEngine) handleBulkPatch(ctx context.Context, w http.ResponseWriter, r *http.Request, collection string, endpoint generator.EndpointHandler) {
	if r.Body == nil {
		e.sendReqError(w, r, "METHOD_NOT_ALLOWED", "Cannot PATCH a collection", http.StatusMethodNotAllowed)
		return
	}
	bodyBytes, _ := io.ReadAll(r.Body)
	trimmed := bytes.TrimSpace(bodyBytes)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		e.sendReqError(w, r, "METHOD_NOT_ALLOWED", "Cannot PATCH a collection", http.StatusMethodNotAllowed)
		return
	}
	var patches []map[string]any
	if err := UnmarshalWithUseNumber(trimmed, &patches); err != nil {
		e.sendJSONParseError(w, r, err)
		return
	}
	if atomicStore, ok := e.state.(shared.AtomicStateStore); ok {
		if len(endpoint.UniqueFields) > 0 || len(endpoint.UniqueTogether) > 0 {
			updated, pErr := bulkPatchCheckedInStore(ctx, atomicStore, collection, patches, endpoint.UniqueFields, endpoint.UniqueTogether)
			if pErr != nil {
				if errors.Is(pErr, shared.ErrInvalidPayload) {
					e.sendReqError(w, r, "BAD_REQUEST", "Each patch object must include a target 'id'", http.StatusBadRequest)
					return
				}
				e.sendStateWriteError(ctx, w, r, collection, "", pErr)
				return
			}
			e.formatResponse(w, r, http.StatusOK, nil, updated)
			return
		}
		updated, err := atomicStore.BulkPatch(ctx, collection, patches)
		if err != nil {
			if errors.Is(err, shared.ErrNotFound) {
				e.sendReqError(w, r, "NOT_FOUND", "One or more target records not found", http.StatusNotFound)
				return
			}
			if errors.Is(err, shared.ErrInvalidPayload) {
				e.sendReqError(w, r, "BAD_REQUEST", "Each patch object must include a target 'id'", http.StatusBadRequest)
				return
			}
			e.sendReqError(w, r, "PATCH_FAILED", err.Error(), http.StatusInternalServerError)
			return
		}
		e.formatResponse(w, r, http.StatusOK, nil, updated)
		return
	}
	e.sendReqError(w, r, "METHOD_NOT_ALLOWED", "Cannot PATCH a collection", http.StatusMethodNotAllowed)
}

func (e *RuntimeEngine) sendStateWriteError(ctx context.Context, w http.ResponseWriter, r *http.Request, collection, idStr string, err error) {
	var cuErr *shared.CompoundUniqueError
	if errors.As(err, &cuErr) {
		FormatCompoundUniqueError(w, cuErr.Fields, cuErr.Values)
		return
	}
	if errors.Is(err, shared.ErrNotFound) {
		e.sendReqError(w, r, "NOT_FOUND", err.Error(), http.StatusNotFound)
		return
	}
	if errors.Is(err, shared.ErrAlreadyExists) || errors.Is(err, shared.ErrConflict) {
		e.sendReqError(w, r, "CONFLICT", err.Error(), http.StatusConflict)
		return
	}
	if errors.Is(err, shared.ErrLimitReached) {
		maxRec := 10000
		if ms, ok := e.state.(interface{ MaxRecords() int }); ok {
			maxRec = ms.MaxRecords()
		}
		cur, _ := e.state.List(ctx, collection)
		FormatInsufficientStorageError(w, collection, len(cur), maxRec)
		return
	}
	e.sendReqError(w, r, "INTERNAL_ERROR", err.Error(), http.StatusInternalServerError)
}

func (e *RuntimeEngine) ensureSubResourceAccess(ctx context.Context, w http.ResponseWriter, r *http.Request, epPath, reqPath, collection, id string, payload map[string]any) bool {
	parent, hasParent := ExtractSubResourceParent(epPath, reqPath)
	if !hasParent {
		return true
	}
	if payload != nil {
		InjectSubResourceParentFK(payload, parent)
	}
	if existing, err := e.state.Get(ctx, collection, id); err == nil && existing != nil {
		if !VerifySubResourceParentMatch(existing, parent) {
			e.sendReqError(w, r, "NOT_FOUND", "Resource does not belong to specified parent", http.StatusNotFound)
			return false
		}
	}
	return true
}

// FormatCompoundUniqueError writes a 409 Conflict response for compound uniqueness violations.
func FormatCompoundUniqueError(w http.ResponseWriter, conflictFields []string, conflictVals map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":   "COMPOUND_UNIQUE_CONSTRAINT_VIOLATION",
		"message": fmt.Sprintf("Record violates compound unique constraint on fields: (%s).", strings.Join(conflictFields, ", ")),
		"fields":  conflictFields,
		"values":  conflictVals,
	})
}

// FormatInsufficientStorageError writes a 507 Insufficient Storage response (RFC 6.225).
func FormatInsufficientStorageError(w http.ResponseWriter, collection string, curCount, maxRecords int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusInsufficientStorage)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":           "INSUFFICIENT_STORAGE",
		"message":         fmt.Sprintf("Collection '%s' has reached maximum capacity of %d records. Configure --max-collection-records or clear state via POST /__mockctl/reset", collection, maxRecords),
		"collection":      collection,
		"current_records": curCount,
		"max_records":     maxRecords,
	})
}
