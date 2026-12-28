package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

func checkLiveUniqueness(ctx context.Context, state shared.StateStore, collection, id string, doc map[string]any, uniqueFields []string, uniqueTuples [][]string) error {
	if len(uniqueFields) == 0 && len(uniqueTuples) == 0 {
		return nil
	}
	docs, err := state.List(ctx, collection)
	if err != nil {
		return err
	}
	staged := make(map[string]map[string]any, len(docs))
	for _, d := range docs {
		if did := fmt.Sprint(d["id"]); did != "" && did != "<nil>" {
			staged[did] = d
		}
	}
	return checkStagedUniqueness(staged, id, doc, uniqueFields, uniqueTuples)
}

func patchCheckedInStore(ctx context.Context, atomicStore shared.AtomicStateStore, collection, id string, patch map[string]any, uniqueFields []string, uniqueTuples [][]string) error {
	return atomicStore.RunTransaction(ctx, func(staged map[string]map[string]map[string]any) error {
		collMap := staged[collection]
		if collMap == nil || collMap[id] == nil {
			return shared.ErrNotFound
		}
		merged := make(map[string]any, len(collMap[id])+len(patch))
		for k, v := range collMap[id] {
			merged[k] = v
		}
		for k, v := range patch {
			if v == nil {
				delete(merged, k)
			} else {
				merged[k] = v
			}
		}
		merged["id"] = id
		merged["updatedAt"] = time.Now().UTC().Format(time.RFC3339)
		if err := checkStagedUniqueness(collMap, id, merged, uniqueFields, uniqueTuples); err != nil {
			return err
		}
		collMap[id] = merged
		return nil
	})
}

func (e *RuntimeEngine) handlePatchDirectives(ctx context.Context, w http.ResponseWriter, r *http.Request, collection, id string, endpoint generator.EndpointHandler, payload map[string]any) {
	applyOnDoc := func(doc map[string]any) (map[string]any, error) {
		patched, pErr := ApplyMutationDirectives(doc, payload, r.URL.Query())
		if pErr != nil {
			return nil, pErr
		}
		if bErr := ValidateDirectiveSchemaBounds(endpoint.WriteOnlySchema, patched); bErr != nil {
			return nil, bErr
		}
		ApplySnakeTimestamps(patched, endpoint.DeclaredProperties, false)
		return patched, nil
	}

	if atomicStore, ok := e.state.(shared.AtomicStateStore); ok {
		var updated map[string]any
		var mErr error
		if len(endpoint.UniqueFields) > 0 || len(endpoint.UniqueTogether) > 0 {
			mErr = atomicStore.RunTransaction(ctx, func(staged map[string]map[string]map[string]any) error {
				collMap := staged[collection]
				if collMap == nil || collMap[id] == nil {
					return shared.ErrNotFound
				}
				patched, err := applyOnDoc(collMap[id])
				if err != nil {
					return err
				}
				patched["id"] = id
				patched["updatedAt"] = time.Now().UTC().Format(time.RFC3339)
				if uErr := checkStagedUniqueness(collMap, id, patched, endpoint.UniqueFields, endpoint.UniqueTogether); uErr != nil {
					return uErr
				}
				collMap[id] = patched
				updated = patched
				return nil
			})
		} else {
			updated, mErr = atomicStore.MutateUnderLock(ctx, collection, id, func(doc map[string]any) error {
				patched, err := applyOnDoc(doc)
				if err != nil {
					return err
				}
				for k := range doc {
					delete(doc, k)
				}
				for k, v := range patched {
					doc[k] = v
				}
				return nil
			})
		}
		if mErr != nil {
			var cuErr *shared.CompoundUniqueError
			if errors.As(mErr, &cuErr) || errors.Is(mErr, shared.ErrConflict) || errors.Is(mErr, shared.ErrNotFound) {
				e.sendStateWriteError(ctx, w, r, collection, id, mErr)
				return
			}
			e.sendReqError(w, r, "UNPROCESSABLE_ENTITY", mErr.Error(), http.StatusUnprocessableEntity)
			return
		}
		e.RecordMutationWithSession(shared.SessionFromContext(ctx), collection, id, http.MethodPatch, nil, updated)
		e.formatResponse(w, r, http.StatusOK, nil, updated)
		return
	}

	existing, err := e.state.Get(ctx, collection, id)
	if err != nil {
		e.sendReqError(w, r, "NOT_FOUND", "Resource not found", http.StatusNotFound)
		return
	}
	patched, pErr := applyOnDoc(existing)
	if pErr != nil {
		e.sendReqError(w, r, "UNPROCESSABLE_ENTITY", pErr.Error(), http.StatusUnprocessableEntity)
		return
	}
	patched["id"] = id
	if uErr := checkLiveUniqueness(ctx, e.state, collection, id, patched, endpoint.UniqueFields, endpoint.UniqueTogether); uErr != nil {
		e.sendStateWriteError(ctx, w, r, collection, id, uErr)
		return
	}
	_ = e.state.Update(ctx, collection, id, patched)
	e.RecordMutationWithSession(shared.SessionFromContext(ctx), collection, id, http.MethodPatch, existing, patched)
	e.formatResponse(w, r, http.StatusOK, nil, patched)
}
