package runtime

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// ProcessUpsertBy handles ?_upsert_by=<field> logic. Returns (updatedDoc, isUpdate, err).
func ProcessUpsertBy(ctx context.Context, state shared.StateStore, hist *HistoryStore, collection string, payload map[string]any, upsertField string) (map[string]any, bool, error) {
	if upsertField == "" || state == nil {
		return nil, false, nil
	}
	upsertVal, hasVal := payload[upsertField]
	if !hasVal || upsertVal == nil {
		return nil, false, nil
	}

	allDocs, err := state.List(ctx, collection)
	if err != nil && err != shared.ErrNotFound {
		return nil, false, err
	}

	collMap := make(map[string]map[string]any, len(allDocs))
	for _, d := range allDocs {
		if dID, ok := d["id"].(string); ok {
			collMap[dID] = d
		}
	}

	if existingID, oldDoc, found := FindExistingByField(collMap, upsertField, upsertVal); found {
		payload["id"] = existingID
		if cAt, ok := oldDoc["createdAt"]; ok {
			payload["createdAt"] = cAt
		}
		payload["updatedAt"] = time.Now().UTC().Format(time.RFC3339)
		if err := state.Update(ctx, collection, existingID, payload); err != nil {
			return nil, false, err
		}
		delta := CalculateDelta(oldDoc, payload)
		if hist != nil {
			hist.RecordWithSession(shared.SessionFromContext(ctx), collection, existingID, "POST", delta, payload)
		}
		return payload, true, nil
	}

	return nil, false, nil
}

// CheckUniqueTogether verifies compound multi-field uniqueness across existing records.
func CheckUniqueTogether(ctx context.Context, state shared.StateStore, collection, currentID string, payload map[string]any, tuples [][]string) ([]string, map[string]any, bool) {
	if len(tuples) == 0 || state == nil {
		return nil, nil, false
	}

	allDocs, err := state.List(ctx, collection)
	if err != nil {
		return nil, nil, false
	}

	collMap := make(map[string]map[string]any, len(allDocs))
	for _, d := range allDocs {
		if dID, ok := d["id"].(string); ok {
			collMap[dID] = d
		}
	}

	return CheckCompoundUniqueness(collMap, currentID, payload, tuples)
}

// ApplyRecordTTL checks for _ttl query/body directives or default extension TTL and computes _expiresAt.
func ApplyRecordTTL(payload map[string]any, query url.Values, defaultTTL ...time.Duration) {
	if payload == nil {
		return
	}
	ttlRaw := ""
	if query != nil {
		ttlRaw = query.Get("_ttl")
	}
	if ttlRaw == "" {
		if v, ok := payload["_ttl"]; ok {
			ttlRaw = fmt.Sprint(v)
		}
	}
	if d, ok := ParseTTL(ttlRaw); ok {
		payload["_expiresAt"] = time.Now().Add(d).Format(time.RFC3339Nano)
		return
	}
	if len(defaultTTL) > 0 && defaultTTL[0] > 0 {
		payload["_expiresAt"] = time.Now().Add(defaultTTL[0]).Format(time.RFC3339Nano)
	}
}

const maxNestedPKDepth = 5

// AutoGenerateNestedChildIDs inspects nested arrays of objects in payload and injects unique IDs if missing up to depth 5 (RFC 6.128).
func AutoGenerateNestedChildIDs(ctx context.Context, vp shared.ValueProvider, payload map[string]any) {
	autoGenerateNestedChildIDsBounded(ctx, vp, payload, 0)
}

func autoGenerateNestedChildIDsBounded(ctx context.Context, vp shared.ValueProvider, payload map[string]any, depth int) {
	if payload == nil || vp == nil || depth >= maxNestedPKDepth {
		return
	}
	for _, val := range payload {
		switch v := val.(type) {
		case []any:
			for _, item := range v {
				if childMap, ok := item.(map[string]any); ok {
					if childMap["id"] == nil && childMap["_id"] == nil {
						childMap["id"] = vp.GenerateUUID(ctx)
					}
					autoGenerateNestedChildIDsBounded(ctx, vp, childMap, depth+1)
				}
			}
		case []map[string]any:
			for _, childMap := range v {
				if childMap["id"] == nil && childMap["_id"] == nil {
					childMap["id"] = vp.GenerateUUID(ctx)
				}
				autoGenerateNestedChildIDsBounded(ctx, vp, childMap, depth+1)
			}
		case map[string]any:
			autoGenerateNestedChildIDsBounded(ctx, vp, v, depth+1)
		}
	}
}

// GeneratePrimaryKey inspects the schema and response templates to detect whether the primary key
// is typed as integer or string (UUID), and generates the appropriate identifier (RFC 6.133).
func ApplyDefaultBodyProps(payload map[string]any, defaults map[string]any) {
	if payload == nil || len(defaults) == 0 {
		return
	}
	for k, defVal := range defaults {
		if _, exists := payload[k]; !exists && defVal != nil {
			payload[k] = defVal
		}
	}
}

// ApplySnakeTimestamps sets created_at / updated_at when declared in schema or already used on the record.
func ApplySnakeTimestamps(payload map[string]any, declaredProps map[string]bool, isCreate bool) {
	if payload == nil {
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if isCreate && (declaredProps["created_at"] || payload["created_at"] != nil) && payload["created_at"] == nil {
		payload["created_at"] = now
	}
	if declaredProps["updated_at"] || payload["updated_at"] != nil {
		payload["updated_at"] = now
	}
}
