package runtime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// CheckStagedUniqueness verifies single-field and compound uniqueness constraints inside a staged transaction map.
func CheckStagedUniqueness(collMap map[string]map[string]any, selfID string, doc map[string]any, uniqueFields []string, uniqueTuples [][]string) error {
	return checkStagedUniqueness(collMap, selfID, doc, uniqueFields, uniqueTuples)
}

func checkStagedUniqueness(collMap map[string]map[string]any, selfID string, doc map[string]any, uniqueFields []string, uniqueTuples [][]string) error {
	for id, existing := range collMap {
		if id == selfID {
			continue
		}
		for _, uf := range uniqueFields {
			if val, exists := doc[uf]; exists && val != nil {
				if eVal, eExists := existing[uf]; eExists && fmt.Sprint(eVal) == fmt.Sprint(val) {
					return fmt.Errorf("%w: duplicate value '%v' for unique field '%s'", shared.ErrConflict, val, uf)
				}
			}
		}
		for _, tuple := range uniqueTuples {
			if len(tuple) == 0 {
				continue
			}
			allPresent, matched := true, true
			vals := make(map[string]any, len(tuple))
			for _, f := range tuple {
				val, exists := doc[f]
				if !exists || val == nil {
					allPresent = false
					break
				}
				vals[f] = val
				if eVal, eExists := existing[f]; !eExists || fmt.Sprint(eVal) != fmt.Sprint(val) {
					matched = false
					break
				}
			}
			if allPresent && matched {
				return &shared.CompoundUniqueError{Fields: tuple, Values: vals}
			}
		}
	}
	return nil
}

// BulkUpsertCollection performs bulk upsert on a list of entities in a stateful collection.
func BulkUpsertCollection(ctx context.Context, state shared.StateStore, vp shared.ValueProvider, collection string, batch []map[string]any) []map[string]any {
	res, err := BulkUpsertCollectionWithPK(ctx, state, vp, collection, "", batch, false)
	if err != nil {
		return nil
	}
	return res
}

// BulkUpsertCollectionWithPK atomically executes a bulk upsert inside RunTransaction when supported
// and enforces explicit primary keys when requirePK is true.
func BulkUpsertCollectionWithPK(ctx context.Context, state shared.StateStore, vp shared.ValueProvider, collection, pkField string, batch []map[string]any, requirePK bool) ([]map[string]any, error) {
	return BulkUpsertCollectionChecked(ctx, state, vp, collection, pkField, batch, requirePK, nil, nil)
}

// BulkUpsertCollectionChecked atomically executes a bulk upsert with optional uniqueness validation.
func BulkUpsertCollectionChecked(ctx context.Context, state shared.StateStore, vp shared.ValueProvider, collection, pkField string, batch []map[string]any, requirePK bool, uniqueFields []string, uniqueTuples [][]string) ([]map[string]any, error) {
	baseColl := strings.TrimRight(collection, "/")
	if idx := strings.LastIndex(baseColl, "/"); idx >= 0 {
		baseColl = baseColl[idx+1:]
	}
	resolveID := func(item map[string]any) string {
		if pkField != "" {
			if v, ok := item[pkField]; ok && v != nil && fmt.Sprint(v) != "" {
				return fmt.Sprint(v)
			}
		}
		for _, k := range []string{"id", baseColl + "Id", strings.TrimSuffix(baseColl, "s") + "Id"} {
			if v, ok := item[k]; ok && v != nil && fmt.Sprint(v) != "" {
				return fmt.Sprint(v)
			}
		}
		return ""
	}

	if atomicStore, ok := state.(shared.AtomicStateStore); ok {
		results := make([]map[string]any, 0, len(batch))
		err := atomicStore.RunTransaction(ctx, func(staged map[string]map[string]map[string]any) error {
			collMap := staged[collection]
			if collMap == nil {
				collMap = make(map[string]map[string]any)
				staged[collection] = collMap
			}
			now := time.Now().UTC().Format(time.RFC3339)
			for _, item := range batch {
				id := resolveID(item)
				if id == "" || id == "<nil>" {
					if requirePK {
						return fmt.Errorf("%w: bulk upsert object missing required primary key", shared.ErrInvalidPayload)
					}
					if vp != nil {
						id = vp.GenerateUUID(ctx)
					} else {
						id = fmt.Sprintf("%d", time.Now().UnixNano())
					}
					item["id"] = id
				}
				cloned := make(map[string]any, len(item)+2)
				for k, v := range item {
					cloned[k] = v
				}
				cloned["id"] = id
				if len(uniqueFields) > 0 || len(uniqueTuples) > 0 {
					if err := checkStagedUniqueness(collMap, id, cloned, uniqueFields, uniqueTuples); err != nil {
						return err
					}
				}
				if old, exists := collMap[id]; exists && old["createdAt"] != nil {
					cloned["createdAt"] = old["createdAt"]
				} else if cloned["createdAt"] == nil {
					cloned["createdAt"] = now
				}
				cloned["updatedAt"] = now
				collMap[id] = cloned
				results = append(results, item)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		return results, nil
	}

	var results []map[string]any
	for _, item := range batch {
		id := resolveID(item)
		if id == "" || id == "<nil>" {
			if requirePK {
				return nil, fmt.Errorf("%w: bulk upsert object missing required primary key", shared.ErrInvalidPayload)
			}
			if vp != nil {
				id = vp.GenerateUUID(ctx)
			} else {
				id = fmt.Sprintf("%d", time.Now().UnixNano())
			}
			item["id"] = id
		}
		if err := state.Update(ctx, collection, id, item); err != nil {
			_ = state.Insert(ctx, collection, id, item)
		}
		results = append(results, item)
	}
	return results, nil
}

func bulkPatchCheckedInStore(ctx context.Context, atomicStore shared.AtomicStateStore, collection string, patches []map[string]any, uniqueFields []string, uniqueTuples [][]string) ([]map[string]any, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	updated := make([]map[string]any, 0, len(patches))
	err := atomicStore.RunTransaction(ctx, func(staged map[string]map[string]map[string]any) error {
		collMap := staged[collection]
		if collMap == nil {
			return shared.ErrNotFound
		}
		for _, p := range patches {
			idVal, ok := p["id"]
			if !ok || fmt.Sprint(idVal) == "" {
				return shared.ErrInvalidPayload
			}
			id := fmt.Sprint(idVal)
			if collMap[id] == nil {
				return shared.ErrNotFound
			}
			merged := make(map[string]any, len(collMap[id])+len(p))
			for k, v := range collMap[id] {
				merged[k] = v
			}
			for k, v := range p {
				if v == nil {
					delete(merged, k)
				} else {
					merged[k] = v
				}
			}
			merged["id"] = id
			merged["updatedAt"] = now
			if err := checkStagedUniqueness(collMap, id, merged, uniqueFields, uniqueTuples); err != nil {
				return err
			}
			collMap[id] = merged
			updated = append(updated, merged)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (e *RuntimeEngine) decodeMutationPayload(w http.ResponseWriter, r *http.Request, endpoint generator.EndpointHandler) (map[string]any, bool) {
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		p, ok := DeserializeAndValidateMultipartPayload(w, r, endpoint)
		if !ok {
			return nil, false
		}
		if p == nil {
			p = make(map[string]any)
		}
		return p, true
	}
	if r.Method == http.MethodPatch && HasMutationDirectives(nil, r.URL.Query()) && r.Body != nil {
		raw, _ := io.ReadAll(r.Body)
		if len(bytes.TrimSpace(raw)) == 0 {
			return map[string]any{}, true
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
	}
	if strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
		raw, _ := io.ReadAll(r.Body)
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) > 0 && trimmed[0] == '{' {
			var p map[string]any
			if err := UnmarshalWithUseNumber(trimmed, &p); err != nil {
				e.sendJSONParseError(w, r, err)
				return nil, false
			}
			return p, true
		}
		m, _, err := ParseAndCoerceFormURLEncoded(trimmed)
		if err != nil {
			e.sendReqError(w, r, "INVALID_FORM_DATA", err.Error(), http.StatusBadRequest)
			return nil, false
		}
		return m, true
	}
	var payload map[string]any
	if err := DecodeWithUseNumber(r.Body, &payload); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			e.sendReqError(w, r, "PAYLOAD_TOO_LARGE", "Request payload exceeds maximum allowed size", http.StatusRequestEntityTooLarge)
			return nil, false
		}
		e.sendJSONParseError(w, r, err)
		return nil, false
	}
	return payload, true
}
