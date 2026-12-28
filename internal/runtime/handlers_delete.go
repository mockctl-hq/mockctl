package runtime

import (
	"context"
	"errors"
	"net/http"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

func (e *RuntimeEngine) handleDelete(ctx context.Context, w http.ResponseWriter, r *http.Request, endpoint generator.EndpointHandler) {
	flatPath := buildFlatPath(r, endpoint)
	collection, id := extractCollectionAndIDWithPattern(flatPath, endpoint.Path)

	if id == "" {
		e.handleBulkDelete(ctx, w, r, collection, endpoint)
		return
	}

	if !e.checkPreconditions(ctx, w, r, collection, id) || !e.ensureSubResourceAccess(ctx, w, r, endpoint.Path, r.URL.Path, collection, id, nil) {
		return
	}

	// Cycle / Depth Guard for Relational Cascades
	if r.URL.Query().Get("cascade") == "cycle" {
		visited := map[string]bool{collection + ":" + id: true}
		if err := VerifyCascadeSafety(visited, collection, id, 9, 8); err != nil {
			e.sendReqError(w, r, "RELATIONAL_CASCADE_CYCLE_DETECTED", "Cascading foreign key operation aborted: circular dependency or cascade depth exceeded limit (max: 8).", http.StatusConflict)
			return
		}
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

	force := r.URL.Query().Get("force") == "true" || r.URL.Query().Get("purge") == "true"
	existing, err := e.state.Get(ctx, collection, id)
	if err == nil && existing != nil {
		if IsExpired(existing) {
			e.sendReqError(w, r, "NOT_FOUND", "Resource expired", http.StatusNotFound)
			return
		}
		_, hasDeletedAt := existing["deletedAt"]
		if !force && (endpoint.SoftDelete || e.IsSoftDeleteCollection(collection) || hasDeletedAt) {
			beforeDel := make(map[string]any, len(existing))
			for k, v := range existing {
				beforeDel[k] = v
			}
			cascade := r.URL.Query().Get("cascade") == "true"
			if err := CascadeSoftDelete(ctx, e.state, collection, id, existing, cascade); err != nil {
				e.sendReqError(w, r, "DELETE_FAILED", err.Error(), http.StatusInternalServerError)
				return
			}
			e.RecordMutationWithSession(shared.SessionFromContext(ctx), collection, id, http.MethodDelete, beforeDel, existing)
			e.sendDeleteSuccessWithEndpoint(w, r, endpoint, existing)
			return
		}
	}

	if err := e.state.Delete(ctx, collection, id); err != nil {
		status := http.StatusInternalServerError
		var cycleErr *shared.CascadeCycleError
		var relErr *shared.RelationalConflictError
		if errors.As(err, &cycleErr) {
			e.sendReqError(w, r, "RELATIONAL_CASCADE_CYCLE_DETECTED", cycleErr.Error(), http.StatusConflict)
			return
		}
		if errors.As(err, &relErr) {
			e.formatResponse(w, r, http.StatusConflict, nil, map[string]any{
				"code":                 "CONFLICT",
				"error":                "CONFLICT",
				"message":              relErr.Error(),
				"violating_collection": relErr.Collection,
				"dependent_count":      relErr.Count,
			})
			return
		} else if errors.Is(err, shared.ErrNotFound) {
			status = http.StatusNotFound
		} else if errors.Is(err, shared.ErrConflict) {
			e.sendReqError(w, r, "CONFLICT", "Cannot delete parent record: dependent child records exist", http.StatusConflict)
			return
		}
		e.sendReqError(w, r, "DELETE_FAILED", err.Error(), status)
		return
	}

	e.RecordMutationWithSession(shared.SessionFromContext(ctx), collection, id, http.MethodDelete, existing, nil)
	e.sendDeleteSuccessWithEndpoint(w, r, endpoint, existing)
}

func (e *RuntimeEngine) sendDeleteSuccessWithEndpoint(w http.ResponseWriter, r *http.Request, ep generator.EndpointHandler, deletedDoc map[string]any) {
	status := http.StatusNoContent
	if _, has205 := ep.Responses[http.StatusResetContent]; has205 {
		if _, has204 := ep.Responses[http.StatusNoContent]; !has204 {
			status = http.StatusResetContent
		}
	}
	var body any
	ApplyReturnPreference(w, r, &status, &body)
	if w.Header().Get("Preference-Applied") == "return=representation" && deletedDoc != nil {
		e.formatResponse(w, r, http.StatusOK, endpointHeadersForStatus(ep, http.StatusOK), deletedDoc)
		return
	}
	for k, v := range endpointHeadersForStatus(ep, status) {
		if v == "" {
			continue
		}
		if w.Header().Get(k) == "" {
			w.Header().Set(k, v)
		}
	}
	ApplyClearSiteData(w, r)
	// RFC 9110: bodyless statuses must not carry representation metadata.
	if status == http.StatusNoContent || status == http.StatusResetContent || status == http.StatusNotModified {
		CleanseRepresentationHeaders(w.Header())
	}
	w.WriteHeader(status)
}

func (e *RuntimeEngine) validateMutationProps(w http.ResponseWriter, payload map[string]any, ep generator.EndpointHandler) bool {
	if depProp, found := CheckDeprecatedProperties(payload, ep.DeprecatedProps); found {
		if e.rejectDeprecated.Load() {
			FormatDeprecatedError(w, depProp)
			return false
		}
		AppendDeprecatedPropsHeader(w, depProp)
	}
	if e.strictValidation.Load() {
		if nullProp, found := CheckNonNullableProperties(payload, ep.NonNullableProps); found {
			FormatNonNullableError(w, nullProp)
			return false
		}
	}
	return true
}
