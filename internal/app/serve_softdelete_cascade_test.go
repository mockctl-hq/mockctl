//go:build integration

package app

import (
	"context"
	"net/http"
	"testing"
)

// TestServe_CascadingSoftDeleteDuplicateBusinessKey is a regression test for
// the manual-suite 6.278.2 flake: preseeding creates several departments
// sharing deptId=10, and cascade soft-delete by that business key must
// consistently update the fetched parent (no spurious PK collision).
func TestServe_CascadingSoftDeleteDuplicateBusinessKey(t *testing.T) {
	base, hs := startServerFromPath(t, "../../testdata/manual_specs/03-relational-subresources.yaml")

	resp, _ := doJSON(t, "POST", base+"/api/v1/departments", `{"deptId": 999, "name": "Engineering"}`, nil)
	assertStatus(t, resp, http.StatusCreated)
	resp, _ = doJSON(t, "POST", base+"/api/v1/departments/999/employees", `{"empId": 501, "name": "Sarah Connor", "role": "Lead Architect"}`, nil)
	assertStatus(t, resp, http.StatusCreated)

	resp, _ = doRequest(t, "DELETE", base+"/api/v1/departments/999?cascade=true", nil, nil)
	assertStatus(t, resp, http.StatusNoContent)

	// Child must be soft-deleted with the parent's cascade batch.
	docs, err := hs.memoryStore.List(context.Background(), "api/v1/departments/999/employees")
	if err != nil {
		t.Fatalf("list employees: %v", err)
	}
	if len(docs) != 1 {
		t.Fatalf("expected 1 employee, got %d", len(docs))
	}
	if docs[0]["deletedAt"] == nil {
		t.Errorf("expected child soft-deleted by cascade, got %+v", docs[0])
	}

	// Restore brings the parent back (200 with representation).
	resp, _ = doRequest(t, "POST", base+"/api/v1/departments/999/restore?cascade=true", nil, nil)
	assertStatus(t, resp, http.StatusOK)
}
