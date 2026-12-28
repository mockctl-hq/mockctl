package runtime

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// IsSoftDeleteCollection reports whether this engine's specification declared
// soft-deletion for the given collection. Registration is per-engine so that
// independently created servers (and repeated test runs) never inherit
// soft-delete policies from another specification.
func (e *RuntimeEngine) IsSoftDeleteCollection(collection string) bool {
	if e == nil {
		return false
	}
	return e.softDeleteCollections[collection]
}

// IsRecordSoftDeleted reports whether a record has an active soft-deletion timestamp.
func IsRecordSoftDeleted(record map[string]any) bool {
	if record == nil {
		return false
	}
	val, ok := record["deletedAt"]
	if !ok || val == nil {
		return false
	}
	s, isStr := val.(string)
	return isStr && strings.TrimSpace(s) != ""
}

// FilterSoftDeleted applies soft-delete query rules (?include_deleted, ?with_trashed, ?only_deleted).
func FilterSoftDeleted(records []map[string]any, q url.Values) []map[string]any {
	includeDeleted := q.Get("include_deleted") == "true" || q.Get("with_trashed") == "true" || q.Get("_include_deleted") == "true" || q.Get("_with_trashed") == "true"
	onlyDeleted := q.Get("only_deleted") == "true" || q.Get("_only_deleted") == "true"

	if includeDeleted {
		return records
	}

	result := make([]map[string]any, 0, len(records))
	for _, rec := range records {
		deleted := IsRecordSoftDeleted(rec)
		if onlyDeleted {
			if deleted {
				result = append(result, rec)
			}
		} else {
			if !deleted {
				result = append(result, rec)
			}
		}
	}
	return result
}

// SoftDeleteRecord marks a record as deleted with a UTC RFC 3339 timestamp.
func SoftDeleteRecord(ctx context.Context, state shared.StateStore, collection, id string, record map[string]any) error {
	record["deletedAt"] = time.Now().UTC().Format(time.RFC3339)
	return state.Update(ctx, collection, id, record)
}

// RestoreSoftDeletedRecord clears the deletedAt property to un-delete the record.
func RestoreSoftDeletedRecord(ctx context.Context, state shared.StateStore, collection, id string) (map[string]any, error) {
	record, err := state.Get(ctx, collection, id)
	if err != nil {
		return nil, err
	}
	delete(record, "deletedAt")
	if err := state.Update(ctx, collection, id, record); err != nil {
		return nil, err
	}
	return record, nil
}
