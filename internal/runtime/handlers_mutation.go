package runtime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

func (e *RuntimeEngine) handlePut(ctx context.Context, w http.ResponseWriter, r *http.Request, endpoint generator.EndpointHandler) {
	flatPath := buildFlatPath(r, endpoint)
	collection, id := extractCollectionAndIDWithPattern(flatPath, endpoint.Path)

	if id == "" {
		var bodyBytes []byte
		if r.Body != nil {
			bodyBytes, _ = io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		}
		trimmed := bytes.TrimSpace(bodyBytes)
		if len(trimmed) > 0 && trimmed[0] == '[' {
			var batch []map[string]any
			if err := UnmarshalWithUseNumber(trimmed, &batch); err == nil {
				upserted, err := BulkUpsertCollectionChecked(ctx, e.state, e.valueProvider, collection, endpoint.PrimaryKeyField, batch, false, endpoint.UniqueFields, endpoint.UniqueTogether)
				if err != nil {
					var cuErr *shared.CompoundUniqueError
					if errors.As(err, &cuErr) || errors.Is(err, shared.ErrConflict) {
						e.sendStateWriteError(ctx, w, r, collection, "", err)
						return
					}
					e.sendReqError(w, r, "MISSING_PRIMARY_KEY", err.Error(), http.StatusBadRequest)
					return
				}
				e.formatResponse(w, r, http.StatusOK, nil, upserted)
				return
			}
		}
		e.sendReqError(w, r, "METHOD_NOT_ALLOWED", "Cannot PUT to a collection", http.StatusMethodNotAllowed)
		return
	}

	if !e.checkPreconditions(ctx, w, r, collection, id) {
		return
	}

	payload, ok := e.decodeMutationPayload(w, r, endpoint)
	if !ok {
		return
	}
	ApplyDefaultBodyProps(payload, endpoint.DefaultBodyProps)
	if !e.validateMutationProps(w, payload, endpoint) {
		return
	}

	newID := r.URL.Query().Get("new_id")
	updatePolicy := r.URL.Query().Get("onUpdate")
	if updatePolicy == "" && endpoint.UpdatePolicy != "" {
		updatePolicy = endpoint.UpdatePolicy
	}
	if newID == "" && updatePolicy != "" {
		if reqID, ok := payload["id"].(string); ok && reqID != "" && reqID != id {
			newID = reqID
		}
	}
	if newID != "" && newID != id {
		payload["id"] = newID
	} else {
		payload["id"] = id // Primary key immutability unless explicit rename
	}
	effectiveID := id
	if newID != "" && newID != id {
		effectiveID = newID
	}
	applyPathPrimaryKey(payload, endpoint, effectiveID)
	if updatePolicy != "" {
		ctx = shared.ContextWithUpdatePolicy(ctx, updatePolicy)
	}
	if !e.ensureSubResourceAccess(ctx, w, r, endpoint.Path, r.URL.Path, collection, id, payload) {
		return
	}
	ApplySnakeTimestamps(payload, endpoint.DeclaredProperties, false)
	AutoGenerateNestedChildIDs(ctx, e.valueProvider, payload)

	locFor := func(cid string) string {
		loc := fmt.Sprintf("/%s/%s", collection, cid)
		if r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-Host") != "" || r.Header.Get("X-Forwarded-Proto") != "" {
			loc = ResolveClientBaseURL(r) + loc
		}
		return loc
	}

	var beforePut map[string]any
	if existing, err := e.state.Get(ctx, collection, id); err == nil && existing != nil {
		if IsExpired(existing) {
			_ = e.state.Delete(ctx, collection, id)
		} else {
			beforePut = existing
		}
	}

	var updateErr error
	if atomicStore, ok := e.state.(shared.AtomicStateStore); ok && newID == "" && r.URL.Query().Get("onUpdate") == "" {
		updateErr = atomicStore.UpdateChecked(ctx, collection, id, payload, endpoint.UniqueFields, endpoint.UniqueTogether)
		if errors.Is(updateErr, shared.ErrNotFound) {
			if insErr := atomicStore.InsertChecked(ctx, collection, id, payload, endpoint.UniqueFields, endpoint.UniqueTogether); insErr == nil {
				w.Header().Set("Location", locFor(id))
				e.RecordMutationWithSession(shared.SessionFromContext(ctx), collection, id, http.MethodPut, nil, payload)
				e.formatResponse(w, r, http.StatusCreated, endpointHeadersForStatus(endpoint, http.StatusCreated), payload)
				return
			} else if errors.Is(insErr, shared.ErrConflict) {
				e.sendReqError(w, r, "CONFLICT", insErr.Error(), http.StatusConflict)
				return
			}
		}
	} else {
		if uErr := checkLiveUniqueness(ctx, e.state, collection, id, payload, endpoint.UniqueFields, endpoint.UniqueTogether); uErr != nil {
			e.sendStateWriteError(ctx, w, r, collection, id, uErr)
			return
		}
		updateErr = e.state.Update(ctx, collection, id, payload)
		if errors.Is(updateErr, shared.ErrNotFound) {
			if insErr := e.state.Insert(ctx, collection, id, payload); insErr == nil {
				w.Header().Set("Location", locFor(id))
				e.RecordMutationWithSession(shared.SessionFromContext(ctx), collection, id, http.MethodPut, nil, payload)
				e.formatResponse(w, r, http.StatusCreated, endpointHeadersForStatus(endpoint, http.StatusCreated), payload)
				return
			}
		}
	}
	if updateErr != nil {
		var cuErr *shared.CompoundUniqueError
		if errors.As(updateErr, &cuErr) {
			FormatCompoundUniqueError(w, cuErr.Fields, cuErr.Values)
			return
		}
		if errors.Is(updateErr, shared.ErrConflict) || strings.Contains(updateErr.Error(), "FOREIGN_KEY") || strings.Contains(updateErr.Error(), "dependent") {
			e.sendReqError(w, r, "CONFLICT", updateErr.Error(), http.StatusConflict)
			return
		}
		e.sendReqError(w, r, "UPDATE_FAILED", updateErr.Error(), http.StatusInternalServerError)
		return
	}

	targetID := id
	if newID != "" && newID != id {
		targetID = newID
	}
	e.RecordMutationWithSession(shared.SessionFromContext(ctx), collection, targetID, http.MethodPut, beforePut, payload)
	e.formatResponse(w, r, http.StatusOK, endpointHeadersForStatus(endpoint, http.StatusOK), payload)
}

func (e *RuntimeEngine) handlePatch(ctx context.Context, w http.ResponseWriter, r *http.Request, endpoint generator.EndpointHandler) {
	flatPath := buildFlatPath(r, endpoint)
	collection, id := extractCollectionAndIDWithPattern(flatPath, endpoint.Path)

	if id == "" {
		e.handleBulkPatch(ctx, w, r, collection, endpoint)
		return
	}

	if !e.checkPreconditions(ctx, w, r, collection, id) || !e.ensureSubResourceAccess(ctx, w, r, endpoint.Path, r.URL.Path, collection, id, nil) {
		return
	}
	if before, err := e.state.Get(ctx, collection, id); err == nil && before != nil && IsExpired(before) {
		e.sendReqError(w, r, "NOT_FOUND", "Resource expired", http.StatusNotFound)
		return
	}

	// RFC 6902 JSON Patch (application/json-patch+json)
	if strings.Contains(r.Header.Get("Content-Type"), "json-patch+json") {
		var patchOps []JSONPatchOperation
		if err := DecodeWithUseNumber(r.Body, &patchOps); err == nil {
			existing, err := e.state.Get(ctx, collection, id)
			if err != nil {
				e.sendReqError(w, r, "NOT_FOUND", "Resource not found", http.StatusNotFound)
				return
			}
			patched, pErr := applyJSONPatch(existing, patchOps)
			if pErr != nil {
				FormatJSONPatchError(w, pErr, e.strictValidation.Load())
				return
			}
			patched["id"] = id
			ApplySnakeTimestamps(patched, endpoint.DeclaredProperties, false)
			var pUpdateErr error
			if atomicStore, ok := e.state.(shared.AtomicStateStore); ok {
				pUpdateErr = atomicStore.UpdateChecked(ctx, collection, id, patched, endpoint.UniqueFields, endpoint.UniqueTogether)
			} else {
				pUpdateErr = e.state.Update(ctx, collection, id, patched)
			}
			if pUpdateErr != nil {
				e.sendStateWriteError(ctx, w, r, collection, id, pUpdateErr)
				return
			}
			e.RecordMutationWithSession(shared.SessionFromContext(ctx), collection, id, http.MethodPatch, existing, patched)
			e.formatResponse(w, r, http.StatusOK, endpointHeadersForStatus(endpoint, http.StatusOK), patched)
			return
		}
	}

	payload, ok := e.decodeMutationPayload(w, r, endpoint)
	if !ok {
		return
	}
	ApplyDefaultBodyProps(payload, endpoint.DefaultBodyProps)
	if !e.validateMutationProps(w, payload, endpoint) {
		return
	}

	// In-place Atomic Directives (Array & Numeric) (RFC 6.244)
	if HasMutationDirectives(payload, r.URL.Query()) {
		e.handlePatchDirectives(ctx, w, r, collection, id, endpoint, payload)
		return
	}

	before, _ := e.state.Get(ctx, collection, id)
	// RFC 7396 JSON Merge Patch: recursively merge the payload into the current doc
	// so nested siblings survive partial updates and explicit nulls delete keys.
	isMergePatch := before != nil
	if isMergePatch {
		payload = MergePatch(deepCopyMap(before), payload)
	}
	updatePolicy := r.URL.Query().Get("onUpdate")
	if updatePolicy == "" && endpoint.UpdatePolicy != "" {
		updatePolicy = endpoint.UpdatePolicy
	}
	if updatePolicy != "" {
		ctx = shared.ContextWithUpdatePolicy(ctx, updatePolicy)
	}
	newID := r.URL.Query().Get("new_id")
	if newID == "" && updatePolicy != "" {
		if reqID, ok := payload["id"].(string); ok && reqID != "" && reqID != id {
			newID = reqID
		}
	}
	if newID != "" && newID != id {
		payload["id"] = newID
	} else if !isMergePatch {
		delete(payload, "id") // ID is immutable per RFC 7396 unless explicit rename
	}
	ApplySnakeTimestamps(payload, endpoint.DeclaredProperties, false)

	var patchErr error
	if isMergePatch && newID == "" && updatePolicy == "" {
		// Full replace: Patch() cannot express RFC 7396 null deletions.
		if len(endpoint.UniqueFields) > 0 || len(endpoint.UniqueTogether) > 0 {
			if uErr := checkLiveUniqueness(ctx, e.state, collection, id, payload, endpoint.UniqueFields, endpoint.UniqueTogether); uErr != nil {
				e.sendStateWriteError(ctx, w, r, collection, id, uErr)
				return
			}
		}
		if atomicStore, ok := e.state.(shared.AtomicStateStore); ok {
			patchErr = atomicStore.UpdateChecked(ctx, collection, id, payload, endpoint.UniqueFields, endpoint.UniqueTogether)
		} else {
			patchErr = e.state.Update(ctx, collection, id, payload)
		}
	} else if atomicStore, ok := e.state.(shared.AtomicStateStore); ok && newID == "" && updatePolicy == "" && (len(endpoint.UniqueFields) > 0 || len(endpoint.UniqueTogether) > 0) {
		patchErr = patchCheckedInStore(ctx, atomicStore, collection, id, payload, endpoint.UniqueFields, endpoint.UniqueTogether)
	} else {
		if len(endpoint.UniqueFields) > 0 || len(endpoint.UniqueTogether) > 0 {
			merged := make(map[string]any, len(before)+len(payload))
			for k, v := range before {
				merged[k] = v
			}
			for k, v := range payload {
				merged[k] = v
			}
			if uErr := checkLiveUniqueness(ctx, e.state, collection, id, merged, endpoint.UniqueFields, endpoint.UniqueTogether); uErr != nil {
				e.sendStateWriteError(ctx, w, r, collection, id, uErr)
				return
			}
		}
		patchErr = e.state.Patch(ctx, collection, id, payload)
	}
	if patchErr != nil {
		e.sendStateWriteError(ctx, w, r, collection, id, patchErr)
		return
	}

	targetID := id
	if newID != "" && newID != id {
		targetID = newID
	}
	updated, _ := e.state.Get(ctx, collection, targetID)
	e.RecordMutationWithSession(shared.SessionFromContext(ctx), collection, targetID, http.MethodPatch, before, updated)
	e.formatResponse(w, r, http.StatusOK, endpointHeadersForStatus(endpoint, http.StatusOK), updated)
}
