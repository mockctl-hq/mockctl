//go:build integration

package app

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// #102
func TestServe_Stateful_Pagination_Aliases_Size_PageSize(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	_, allBody := doRequest(t, "GET", base+"/orders", nil, nil)
	total := len(decodeArray(t, allBody))
	if total < 3 {
		t.Fatalf("expected pre-seeded orders, got %d", total)
	}

	for _, query := range []string{"?size=2&page=0", "?page_size=2"} {
		resp, body := doRequest(t, "GET", base+"/orders"+query, nil, nil)
		assertStatus(t, resp, 200)
		records := decodeArray(t, body)
		if len(records) != 2 {
			t.Errorf("%s: expected 2 records, got %d", query, len(records))
		}
		if got := resp.Header.Get("X-Total-Count"); got != fmt.Sprint(total) {
			t.Errorf("%s: expected X-Total-Count %d, got %q", query, total, got)
		}
	}
}

// #106
func TestServe_Stateful_OptimisticConcurrency_IfMatch_412PreconditionFailed(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec)

	resp, created := doJSON(t, "POST", base+"/users", `{"name":"Etag"}`, nil)
	assertStatus(t, resp, 201)
	id := decodeObject(t, created)["id"].(string)

	resp, _ = doJSON(t, "PUT", base+"/users/"+id, `{"name":"stale"}`, map[string]string{"If-Match": `"etag-old"`})
	assertStatus(t, resp, 412)

	resp, _ = doJSON(t, "PUT", base+"/users/"+id, `{"name":"fresh"}`, nil)
	assertStatus(t, resp, 200)
}

// #114
func TestServe_Collection_ResponseEnvelope_Wrapping(t *testing.T) {
	base, _ := startServer(t, envelopeSpec)

	resp, body := doRequest(t, "GET", base+"/items", nil, nil)
	assertStatus(t, resp, 200)
	envelope := decodeObject(t, body)
	data, ok := envelope["data"].([]any)
	if !ok {
		t.Fatalf("expected data array in envelope, got %s", string(body))
	}
	total, ok := envelope["total"].(float64)
	if !ok {
		t.Fatalf("expected numeric total in envelope, got %s", string(body))
	}
	if int(total) != len(data) {
		t.Errorf("expected total %d to match data length %d", int(total), len(data))
	}
	if len(data) == 0 {
		t.Error("expected pre-seeded items inside envelope")
	}
}

// #115
func TestServe_Stateful_IdempotencyKey_Replay(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	_, before := doRequest(t, "GET", base+"/orders", nil, nil)
	beforeCount := len(decodeArray(t, before))

	headers := map[string]string{"Idempotency-Key": "idem-42"}
	resp1, body1 := doJSON(t, "POST", base+"/orders", `{"name":"Idempotent","price":9.5}`, headers)
	assertStatus(t, resp1, 201)

	resp2, body2 := doJSON(t, "POST", base+"/orders", `{"name":"Idempotent","price":9.5}`, map[string]string{"Idempotency-Key": "idem-42"})
	assertStatus(t, resp2, 201)
	if resp2.Header.Get("X-Mockctl-Idempotent-Replay") != "true" {
		t.Errorf("expected X-Mockctl-Idempotent-Replay header on replay")
	}
	if string(body1) != string(body2) {
		t.Errorf("expected identical replayed body:\nfirst:  %s\nsecond: %s", string(body1), string(body2))
	}

	_, after := doRequest(t, "GET", base+"/orders", nil, nil)
	if got := len(decodeArray(t, after)); got != beforeCount+1 {
		t.Errorf("expected exactly one new record, before %d after %d", beforeCount, got)
	}
}

// #139
func TestServe_Stateful_CursorBased_Pagination(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec)

	for _, id := range []string{"1", "2", "3", "4", "5"} {
		resp, _ := doJSON(t, "POST", base+"/users", fmt.Sprintf(`{"id":%q,"name":"user-%s"}`, id, id), nil)
		assertStatus(t, resp, 201)
	}

	resp, body := doRequest(t, "GET", base+"/users?after=2&limit=2", nil, nil)
	assertStatus(t, resp, 200)
	records := decodeArray(t, body)
	if len(records) != 2 {
		t.Fatalf("expected 2 records after cursor, got %d", len(records))
	}
	for _, rec := range records {
		if id := rec["id"].(string); id <= "2" {
			t.Errorf("expected ids after cursor 2, got %q", id)
		}
	}
	if resp.Header.Get("X-Next-Cursor") == "" {
		t.Error("expected X-Next-Cursor header")
	}
}

// #158
func TestServe_Stateful_SliceBoundsClamping_HighPage(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	_, all := doRequest(t, "GET", base+"/orders", nil, nil)
	total := len(decodeArray(t, all))

	resp, body := doRequest(t, "GET", base+"/orders?page=99999&limit=10", nil, nil)
	assertStatus(t, resp, 200)
	records := decodeArray(t, body)
	if len(records) != 0 {
		t.Errorf("expected empty slice for out-of-range page, got %d records", len(records))
	}
	if got := resp.Header.Get("X-Total-Count"); got != fmt.Sprint(total) {
		t.Errorf("expected X-Total-Count %d, got %q", total, got)
	}
}

// #245
func TestServe_VendorHeaders_Status_Example_Delay_Overrides(t *testing.T) {
	base, _ := startServer(t, vendorExampleSpec)

	start := time.Now()
	resp, body := doRequest(t, "GET", base+"/widgets", nil, map[string]string{
		"X-Mockctl-Status":  "404",
		"X-Mockctl-Example": "error_v1",
		"X-Mockctl-Delay":   "100",
	})
	elapsed := time.Since(start)

	assertStatus(t, resp, 404)
	if elapsed < 90*time.Millisecond {
		t.Errorf("expected ~100ms vendor delay, got %v", elapsed)
	}
	if !strings.Contains(string(body), "ERR_V1") {
		t.Errorf("expected error_v1 example payload, got %s", string(body))
	}
}

// #267
func TestServe_State_CollectionScoped_Snapshot_Export(t *testing.T) {
	base, _ := startServer(t, usersOrdersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{"id":"user-1","name":"U"}`, nil)
	assertStatus(t, resp, 201)
	resp, _ = doJSON(t, "POST", base+"/orders", `{"id":"order-1","total":10}`, nil)
	assertStatus(t, resp, 201)

	resp, body := doRequest(t, "GET", base+"/__mockctl/state?collection=orders", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	entities, ok := obj["entities"].([]any)
	if !ok || len(entities) != 1 {
		t.Fatalf("expected exactly one orders entity, got %s", string(body))
	}
	if obj["collection"] != "orders" {
		t.Errorf("expected collection orders, got %v", obj["collection"])
	}
	if obj["count"].(float64) != 1 || obj["sequence"].(float64) != 1 {
		t.Errorf("expected count/sequence 1, got count=%v sequence=%v", obj["count"], obj["sequence"])
	}
	text := string(body)
	if !strings.Contains(text, "order-1") || strings.Contains(text, "user-1") {
		t.Errorf("expected only orders records, got %s", text)
	}
}

// #270
func TestServe_RangeHeader_Collection_Item_Pagination(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.EmptyStore = true })
	for i := 1; i <= 20; i++ {
		resp, _ := doJSON(t, "POST", base+"/users", fmt.Sprintf(`{"id":"%d","name":"u-%d"}`, i, i), nil)
		assertStatus(t, resp, 201)
	}

	resp, body := doRequest(t, "GET", base+"/users", nil, map[string]string{"Range": "items=0-4"})
	assertStatus(t, resp, 206)
	if got := resp.Header.Get("Content-Range"); got != "items 0-4/20" {
		t.Errorf("expected Content-Range \"items 0-4/20\", got %q", got)
	}
	if n := len(decodeArray(t, body)); n != 5 {
		t.Errorf("expected 5 ranged records, got %d", n)
	}
}

// #273
func TestServe_MultiTenant_CookieBased_Session_Isolation(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.EmptyStore = true })
	worker1 := map[string]string{"Cookie": "mockctl_session=worker-1"}
	worker2 := map[string]string{"Cookie": "mockctl_session=worker-2"}

	resp, _ := doJSON(t, "POST", base+"/users", `{"id":"w1-only","name":"one"}`, worker1)
	assertStatus(t, resp, 201)

	_, b1 := doRequest(t, "GET", base+"/users", nil, worker1)
	if !strings.Contains(string(b1), "w1-only") {
		t.Errorf("worker-1 should see its own record, got %s", string(b1))
	}
	_, b2 := doRequest(t, "GET", base+"/users", nil, worker2)
	if strings.Contains(string(b2), "w1-only") {
		t.Errorf("worker-2 must not see worker-1 state, got %s", string(b2))
	}
}

// #280
func TestServe_Management_Overrides_TransientRouteStub(t *testing.T) {
	base, _ := startServer(t, checkoutOverrideSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/__mockctl/overrides", `{"method":"POST","path":"/checkout","status":500,"times":1,"body":{"error":"override"}}`, nil)
	assertStatus(t, resp, 201)

	resp, body := doJSON(t, "POST", base+"/checkout", `{}`, nil)
	assertStatus(t, resp, 500)
	if resp.Header.Get("X-Mockctl-Override") != "transient-hit" {
		t.Errorf("expected transient-hit override header")
	}
	if !strings.Contains(string(body), "override") {
		t.Errorf("expected override body, got %s", string(body))
	}

	resp, _ = doJSON(t, "POST", base+"/checkout", `{}`, nil)
	assertStatus(t, resp, 200)
}

// #296
func TestServe_StaticDir_SPA_HTML5_History_Fallback(t *testing.T) {
	dist := t.TempDir()
	index := "<!doctype html><html><body>SPA index</body></html>"
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte(index), 0600); err != nil {
		t.Fatalf("write index: %v", err)
	}
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) {
		o.StaticDir = dist
		o.SPA = true
	})

	resp, body := doRequest(t, "GET", base+"/dashboard", nil, map[string]string{"Accept": "text/html"})
	assertStatus(t, resp, 200)
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("expected text/html content type, got %q", ct)
	}
	if !strings.Contains(string(body), "SPA index") {
		t.Errorf("expected index.html fallback body, got %s", string(body))
	}
}

// #321
func TestServe_Deterministic_Collection_Shuffle_PreferHeader(t *testing.T) {
	shuffledIDs := func(t *testing.T) []string {
		t.Helper()
		base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) {
			o.Seed = 42
			o.EmptyStore = true
		})
		for _, id := range []string{"a", "b", "c", "d", "e"} {
			resp, _ := doJSON(t, "POST", base+"/users", fmt.Sprintf(`{"id":%q}`, id), nil)
			assertStatus(t, resp, 201)
		}
		fetch := func() []string {
			_, body := doRequest(t, "GET", base+"/users", nil, map[string]string{"Prefer": "shuffle"})
			var ids []string
			for _, rec := range decodeArray(t, body) {
				ids = append(ids, rec["id"].(string))
			}
			return ids
		}
		first := fetch()
		second := fetch()
		if strings.Join(first, ",") != strings.Join(second, ",") {
			t.Errorf("shuffle not deterministic within a run: %v vs %v", first, second)
		}
		return first
	}

	var run1, run2 []string
	t.Run("first run", func(t *testing.T) { run1 = shuffledIDs(t) })
	t.Run("second run", func(t *testing.T) { run2 = shuffledIDs(t) })
	if strings.Join(run1, ",") != strings.Join(run2, ",") {
		t.Errorf("expected identical shuffle for seed 42, got %v vs %v", run1, run2)
	}
}

// #331
func TestServe_Stateful_Collection_BulkDelete_QueryFilter(t *testing.T) {
	base, _ := startServer(t, comparisonFilterSpec, func(o *ServeOptions) { o.EmptyStore = true })

	for _, status := range []string{"cancelled", "active", "cancelled"} {
		resp, _ := doJSON(t, "POST", base+"/orders", fmt.Sprintf(`{"status":%q,"total":1}`, status), nil)
		assertStatus(t, resp, 201)
	}

	resp, body := doRequest(t, "DELETE", base+"/orders?status=cancelled", nil, nil)
	assertStatus(t, resp, 200)
	if deleted, _ := decodeObject(t, body)["deleted"].(float64); int(deleted) != 2 {
		t.Errorf("expected deletion count 2, got %v", decodeObject(t, body)["deleted"])
	}

	_, remaining := doRequest(t, "GET", base+"/orders", nil, nil)
	records := decodeArray(t, remaining)
	if len(records) != 1 || records[0]["status"] != "active" {
		t.Errorf("expected only active order intact, got %s", string(remaining))
	}
}

// #333
func TestServe_Stateful_MaxCollectionRecords_Limit_507(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) {
		o.EmptyStore = true
		o.MaxCollectionRecords = 5
		o.MaxCollectionRecordsSet = true
	})

	for i := 1; i <= 5; i++ {
		resp, _ := doJSON(t, "POST", base+"/users", fmt.Sprintf(`{"id":"%d","name":"u"}`, i), nil)
		assertStatus(t, resp, 201)
	}
	resp, _ := doJSON(t, "POST", base+"/users", `{"id":"6","name":"overflow"}`, nil)
	assertStatus(t, resp, 507)
}

// #338
func TestServe_Stateful_Preloaded_Fixture_Schema_Validation_OnBoot(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "corrupted.json")
	if err := os.WriteFile(statePath, []byte(`{"users":{"1":{"name":"missing id"}}}`), 0600); err != nil {
		t.Fatalf("write corrupted state: %v", err)
	}

	opts := DefaultServeOptions()
	opts.SpecPath = writeSpec(t, requiredUserSpec)
	opts.Port = 0
	opts.Host = "127.0.0.1"
	opts.Quiet = true
	opts.Strict = true
	opts.StateFile = statePath

	hs, err := NewHeadlessServer(context.Background(), opts)
	if err == nil {
		if hs != nil {
			_ = hs.Shutdown(context.Background())
		}
		t.Fatal("expected startup to fail for schema-invalid preloaded fixture")
	}
	if !strings.Contains(err.Error(), "users") {
		t.Errorf("expected error to name the offending collection, got %v", err)
	}
}

// #340
func TestServe_Stateful_SoftDelete_Lifecycle_And_AutoExclusion(t *testing.T) {
	base, _ := startServer(t, softDeleteTagsSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, created := doJSON(t, "POST", base+"/users", `{"name":"soft","tags":["x"]}`, nil)
	assertStatus(t, resp, 201)
	id := decodeObject(t, created)["id"].(string)

	resp, _ = doRequest(t, "DELETE", base+"/users/"+id, nil, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		t.Fatalf("soft delete: expected 200/204, got %d", resp.StatusCode)
	}

	_, list := doRequest(t, "GET", base+"/users", nil, nil)
	if strings.Contains(string(list), id) {
		t.Errorf("soft-deleted record must be excluded from list: %s", string(list))
	}

	resp, _ = doRequest(t, "GET", base+"/users/"+id, nil, nil)
	assertStatus(t, resp, 404)

	_, included := doRequest(t, "GET", base+"/users?include_deleted=true", nil, nil)
	if !strings.Contains(string(included), id) {
		t.Errorf("include_deleted must return the record: %s", string(included))
	}
}

// #349
func TestServe_Stateful_Preloaded_Fixture_Macro_Interpolation(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state.json")
	state := `{"users":{"1":{"id":"1","createdAt":"{{$now - 1d}}","expiresAt":"{{$now + 30d}}"}}}`
	if err := os.WriteFile(statePath, []byte(state), 0600); err != nil {
		t.Fatalf("write state: %v", err)
	}
	base, _ := startServer(t, fixtureMacroSpec, func(o *ServeOptions) { o.StateFile = statePath })

	_, body := doRequest(t, "GET", base+"/users", nil, nil)
	records := decodeArray(t, body)
	if len(records) != 1 {
		t.Fatalf("expected one user, got %d", len(records))
	}
	created, err := time.Parse(time.RFC3339, records[0]["createdAt"].(string))
	if err != nil {
		t.Fatalf("createdAt not interpolated to RFC3339: %v (%v)", records[0]["createdAt"], err)
	}
	expires, err := time.Parse(time.RFC3339, records[0]["expiresAt"].(string))
	if err != nil {
		t.Fatalf("expiresAt not interpolated to RFC3339: %v (%v)", records[0]["expiresAt"], err)
	}
	if age := time.Since(created); age < 23*time.Hour || age > 25*time.Hour {
		t.Errorf("expected createdAt about 1 day ago, got %v", age)
	}
	if delta := expires.Sub(created); delta < 30*24*time.Hour || delta > 32*24*time.Hour {
		t.Errorf("expected expiresAt about 30 days after createdAt, got %v", delta)
	}
}

// #350
func TestServe_Management_Overrides_OperationId_Targeting(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{"id":"u1","name":"Target"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doJSON(t, "POST", base+"/__mockctl/overrides", `{"operation_id":"getUserById","status":202,"times":1}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doRequest(t, "GET", base+"/users/u1", nil, nil)
	assertStatus(t, resp, 202)

	resp, _ = doRequest(t, "GET", base+"/users/u1", nil, nil)
	assertStatus(t, resp, 200)
}

// #391
func TestServe_Management_Named_Snapshot_Tag_And_Restore(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{"id":"u0","name":"before"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doJSON(t, "POST", base+"/__mockctl/snapshots?name=p4-tagA", "", nil)
	assertStatus(t, resp, 201)

	resp, _ = doJSON(t, "POST", base+"/users", `{"id":"u1","name":"after"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doJSON(t, "POST", base+"/__mockctl/snapshots/p4-tagA/restore", "", nil)
	assertStatus(t, resp, 200)

	_, list := doRequest(t, "GET", base+"/users", nil, nil)
	text := string(list)
	if !strings.Contains(text, "u0") {
		t.Errorf("expected pre-mutation record restored, got %s", text)
	}
	if strings.Contains(text, "u1") {
		t.Errorf("expected post-snapshot mutation reverted, got %s", text)
	}
}

// #402
func TestServe_Stateful_Secondary_Index_Lookup_Acceleration(t *testing.T) {
	base, _ := startServer(t, indexedCustomersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	for _, rec := range []string{
		`{"id":"1","customerId":"cust_1","name":"A"}`,
		`{"id":"2","customerId":"cust_1","name":"B"}`,
		`{"id":"3","customerId":"cust_2","name":"C"}`,
	} {
		resp, _ := doJSON(t, "POST", base+"/customers", rec, nil)
		assertStatus(t, resp, 201)
	}

	resp, body := doRequest(t, "GET", base+"/customers?customerId=cust_1", nil, nil)
	assertStatus(t, resp, 200)
	if resp.Header.Get("X-Mockctl-Index-Hit") != "true" {
		t.Errorf("expected secondary index hit header, got %q", resp.Header.Get("X-Mockctl-Index-Hit"))
	}
	records := decodeArray(t, body)
	if len(records) != 2 {
		t.Fatalf("expected 2 indexed matches, got %d", len(records))
	}
	for _, rec := range records {
		if rec["customerId"] != "cust_1" {
			t.Errorf("unexpected record %v", rec["customerId"])
		}
	}
}

// #408
func TestServe_Management_Relational_Orphan_Detection_Audit(t *testing.T) {
	base, _ := startServer(t, usersOrdersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{"id":"u1","name":"Parent"}`, nil)
	assertStatus(t, resp, 201)
	resp, _ = doJSON(t, "POST", base+"/orders", `{"id":"o1","userId":"u1"}`, nil)
	assertStatus(t, resp, 201)

	// Delete the parent through the raw transaction endpoint, bypassing the
	// runtime's cascading delete, leaving o1 pointing at a missing user.
	resp, _ = doJSON(t, "POST", base+"/__mockctl/tx", `{"operations":[{"op":"delete","collection":"users","id":"u1"}]}`, nil)
	assertStatus(t, resp, 200)

	resp, body := doRequest(t, "GET", base+"/__mockctl/relations/orphans", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	if count, _ := obj["orphans_count"].(float64); count < 1 {
		t.Errorf("expected orphan detected, got %s", string(body))
	}
	if !strings.Contains(string(body), "o1") {
		t.Errorf("expected orphan order o1 in report, got %s", string(body))
	}
}

// #430
func TestServe_Stateful_Entity_History_Revision_Audit_Trail(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{"id":"hist-1","name":"v1"}`, nil)
	assertStatus(t, resp, 201)
	resp, _ = doJSON(t, "PATCH", base+"/users/hist-1", `{"name":"v2"}`, nil)
	assertStatus(t, resp, 200)

	resp, body := doRequest(t, "GET", base+"/__mockctl/history/users/hist-1", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	total, _ := obj["total_revisions"].(float64)
	if total < 2 {
		t.Fatalf("expected at least 2 revisions, got %v: %s", obj["total_revisions"], string(body))
	}
	revisions, ok := obj["revisions"].([]any)
	if !ok || len(revisions) < 2 {
		t.Fatalf("expected revisions array, got %s", string(body))
	}
	first := revisions[0].(map[string]any)
	last := revisions[len(revisions)-1].(map[string]any)
	if snap, _ := first["snapshot"].(map[string]any); snap["name"] != "v1" {
		t.Errorf("expected first snapshot v1, got %v", first["snapshot"])
	}
	if snap, _ := last["snapshot"].(map[string]any); snap["name"] != "v2" {
		t.Errorf("expected last snapshot v2, got %v", last["snapshot"])
	}
	if last["changes"] == nil {
		t.Errorf("expected delta changes on the update revision")
	}
}
