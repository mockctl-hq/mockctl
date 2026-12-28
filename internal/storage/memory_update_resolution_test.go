package storage

import (
	"context"
	"testing"
)

// TestUpdateDuplicateBusinessKeyRoundTrip is a regression test: when several
// docs share an alternate identifier value (deptId=10), a Get→Update
// round-trip must update the doc that was fetched, never report a spurious
// primary-key collision against a different duplicate. Map iteration order
// made the old behavior flaky; loop many times to shake it out.
func TestUpdateDuplicateBusinessKeyRoundTrip(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStateStore()

	for _, id := range []string{"uuid-a", "uuid-b", "uuid-c"} {
		if err := store.Insert(ctx, "departments", "", map[string]any{
			"id": id, "deptId": 10, "name": "Dept " + id,
		}); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}

	for i := 0; i < 25; i++ {
		rec, err := store.Get(ctx, "departments", "10")
		if err != nil {
			t.Fatalf("iter %d get: %v", i, err)
		}
		wantID, _ := rec["id"].(string)
		rec["deletedAt"] = "2026-12-28T00:00:00Z"
		if err := store.Update(ctx, "departments", "10", rec); err != nil {
			t.Fatalf("iter %d update of doc %s: %v", i, wantID, err)
		}
		after, err := store.Get(ctx, "departments", wantID)
		if err != nil {
			t.Fatalf("iter %d get by id %s: %v", i, wantID, err)
		}
		if after["deletedAt"] != "2026-12-28T00:00:00Z" {
			t.Fatalf("iter %d: expected fetched doc %s to be updated, got %+v", i, wantID, after)
		}
		// Restore for the next iteration.
		rec["deletedAt"] = nil
		delete(rec, "deletedAt")
		if err := store.Update(ctx, "departments", wantID, rec); err != nil {
			t.Fatalf("iter %d restore: %v", i, err)
		}
	}
}

// TestUpdateGenuinePKCollisionStillRejected guards the other side: renaming
// a doc onto another existing doc's id must still be a conflict.
func TestUpdateGenuinePKCollisionStillRejected(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStateStore()
	if err := store.Insert(ctx, "items", "1", map[string]any{"id": "1", "name": "one"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Insert(ctx, "items", "2", map[string]any{"id": "2", "name": "two"}); err != nil {
		t.Fatal(err)
	}
	err := store.Update(ctx, "items", "1", map[string]any{"id": "2", "name": "one-renamed"})
	if err == nil {
		t.Fatal("expected conflict when renaming doc 1 onto existing doc 2")
	}
}
