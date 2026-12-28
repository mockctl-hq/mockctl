//go:build integration

package app

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #109
func TestServe_Stateful_ComparisonFilterOperators(t *testing.T) {
	base, _ := startServer(t, comparisonFilterSpec, func(o *ServeOptions) { o.EmptyStore = true })

	seeds := []struct {
		body  string
		total float64
	}{
		{`{"total":150,"status":"paid"}`, 150},
		{`{"total":50,"status":"paid"}`, 50},
		{`{"total":200,"status":"cancelled"}`, 200},
	}
	for _, s := range seeds {
		resp, _ := doJSON(t, "POST", base+"/orders", s.body, nil)
		assertStatus(t, resp, 201)
	}

	_, body := doRequest(t, "GET", base+"/orders?total_gte=100&status_ne=cancelled", nil, nil)
	records := decodeArray(t, body)
	if len(records) != 1 {
		t.Fatalf("expected 1 matching record, got %d: %s", len(records), string(body))
	}
	if got, _ := records[0]["total"].(float64); got != 150 {
		t.Errorf("expected total 150, got %v", got)
	}
	if records[0]["status"] == "cancelled" {
		t.Errorf("status_ne filter did not exclude cancelled record")
	}
}

// #128
func TestServe_Stateful_SetMembershipFilter_In(t *testing.T) {
	base, _ := startServer(t, comparisonFilterSpec, func(o *ServeOptions) { o.EmptyStore = true })

	for _, status := range []string{"active", "pending", "archived"} {
		resp, _ := doJSON(t, "POST", base+"/orders", fmt.Sprintf(`{"status":%q}`, status), nil)
		assertStatus(t, resp, 201)
	}

	_, body := doRequest(t, "GET", base+"/orders?status_in=active,pending", nil, nil)
	if n := len(decodeArray(t, body)); n != 2 {
		t.Errorf("status_in=active,pending: expected 2 records, got %d", n)
	}

	_, body = doRequest(t, "GET", base+"/orders?status[in]=active", nil, nil)
	records := decodeArray(t, body)
	if len(records) != 1 || records[0]["status"] != "active" {
		t.Errorf("status[in]=active: expected only active record, got %s", string(body))
	}
}

// #134
func TestServe_Stateful_NestedDotPath_QueryFiltering(t *testing.T) {
	base, _ := startServer(t, nestedFilterSpec, func(o *ServeOptions) { o.EmptyStore = true })

	seed := []string{
		`{"profile":{"role":"admin"},"address":{"city":"Berlin"}}`,
		`{"profile":{"role":"viewer"},"address":{"city":"Paris"}}`,
	}
	for _, s := range seed {
		resp, _ := doJSON(t, "POST", base+"/users", s, nil)
		assertStatus(t, resp, 201)
	}

	_, body := doRequest(t, "GET", base+"/users?profile.role=admin", nil, nil)
	records := decodeArray(t, body)
	if len(records) != 1 {
		t.Fatalf("profile.role=admin: expected 1 record, got %d", len(records))
	}
	if city := records[0]["address"].(map[string]any)["city"]; city != "Berlin" {
		t.Errorf("expected Berlin admin, got %v", city)
	}

	_, body = doRequest(t, "GET", base+"/users?address[city]=Berlin", nil, nil)
	if n := len(decodeArray(t, body)); n != 1 {
		t.Errorf("address[city]=Berlin: expected 1 record, got %d", n)
	}
}

// #167
func TestServe_Stateful_SoftDelete_And_ArrayContains_Filter(t *testing.T) {
	base, _ := startServer(t, softDeleteTagsSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, first := doJSON(t, "POST", base+"/users", `{"name":"active","tags":["urgent","ops"]}`, nil)
	assertStatus(t, resp, 201)
	activeID := decodeObject(t, first)["id"].(string)

	resp, second := doJSON(t, "POST", base+"/users", `{"name":"deleted","tags":["urgent","archive"]}`, nil)
	assertStatus(t, resp, 201)
	deletedID := decodeObject(t, second)["id"].(string)

	resp, _ = doRequest(t, "DELETE", base+"/users/"+deletedID, nil, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		t.Fatalf("soft delete: expected 200/204, got %d", resp.StatusCode)
	}

	resp, body := doRequest(t, "GET", base+"/users?tags_contains=urgent&deletedAt_null=true", nil, nil)
	assertStatus(t, resp, 200)
	records := decodeArray(t, body)
	if len(records) != 1 {
		t.Fatalf("expected only active urgent record, got %d: %s", len(records), string(body))
	}
	if records[0]["id"] != activeID {
		t.Errorf("expected active record %q, got %v", activeID, records[0]["id"])
	}
}

// #168
func TestServe_Stateful_MultiWord_Tokenized_FullTextSearch(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	for _, body := range []string{
		`{"name":"John","status":"developer"}`,
		`{"name":"John","status":"designer"}`,
		`{"name":"Mary","status":"developer"}`,
	} {
		resp, _ := doJSON(t, "POST", base+"/users", body, nil)
		assertStatus(t, resp, 201)
	}

	_, body := doRequest(t, "GET", base+"/users?q=john+developer", nil, nil)
	records := decodeArray(t, body)
	if len(records) != 1 {
		t.Fatalf("expected AND match for both tokens, got %d: %s", len(records), string(body))
	}
	if records[0]["status"] != "developer" || records[0]["name"] != "John" {
		t.Errorf("unexpected matched record: %v", records[0])
	}
}

// #171
func TestServe_Stateful_MultiField_CompositeSorting(t *testing.T) {
	// createdAt is server-managed (POST always stamps the current time), so a
	// tie-break on createdAt can only be seeded through a state fixture.
	t.Run("createdAt tie-break from seeded state", func(t *testing.T) {
		statePath := filepath.Join(t.TempDir(), "state.json")
		state := `{"tasks":{
			"a":{"id":"a","priority":2,"createdAt":"2024-01-01T00:00:00Z"},
			"b":{"id":"b","priority":2,"createdAt":"2024-01-02T00:00:00Z"},
			"c":{"id":"c","priority":3,"createdAt":"2024-01-03T00:00:00Z"}
		}}`
		if err := os.WriteFile(statePath, []byte(state), 0600); err != nil {
			t.Fatalf("write state: %v", err)
		}
		base, _ := startServer(t, tasksSortSpec, func(o *ServeOptions) { o.StateFile = statePath })

		_, body := doRequest(t, "GET", base+"/tasks?sort=priority:desc,createdAt:asc", nil, nil)
		assertOrderedIDs(t, body, []string{"c", "a", "b"})
	})

	t.Run("live records from HTTP", func(t *testing.T) {
		base, _ := startServer(t, tasksSortSpec, func(o *ServeOptions) { o.EmptyStore = true })
		for _, task := range []struct {
			name     string
			priority int
		}{{"beta", 2}, {"alpha", 2}, {"gamma", 5}} {
			resp, _ := doJSON(t, "POST", base+"/tasks", fmt.Sprintf(`{"name":%q,"priority":%d}`, task.name, task.priority), nil)
			assertStatus(t, resp, 201)
		}

		_, body := doRequest(t, "GET", base+"/tasks?sort=priority:desc,name:asc", nil, nil)
		records := decodeArray(t, body)
		var names []string
		for _, rec := range records {
			names = append(names, rec["name"].(string))
		}
		want := []string{"gamma", "alpha", "beta"}
		for i := range want {
			if names[i] != want[i] {
				t.Fatalf("expected order %v, got %v", want, names)
			}
		}
	})
}

func assertOrderedIDs(t *testing.T, body []byte, want []string) {
	t.Helper()
	records := decodeArray(t, body)
	if len(records) != len(want) {
		t.Fatalf("expected %d tasks, got %d", len(want), len(records))
	}
	for i, rec := range records {
		if got := rec["id"].(string); got != want[i] {
			t.Fatalf("expected order %v, got %q at index %d", want, got, i)
		}
	}
}

// #312
func TestServe_Stateful_QueryParam_Schema_Default_AutoPopulation(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state.json")
	var b strings.Builder
	b.WriteString(`{"users":{`)
	for i := 1; i <= 30; i++ {
		status := "active"
		if i > 25 {
			status = "pending"
		}
		if i > 1 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `"u%02d":{"id":"u%02d","status":%q}`, i, i, status)
	}
	b.WriteString("}}")
	if err := os.WriteFile(statePath, []byte(b.String()), 0600); err != nil {
		t.Fatalf("write state: %v", err)
	}
	base, _ := startServer(t, queryDefaultsSpec, func(o *ServeOptions) { o.StateFile = statePath })

	resp, body := doRequest(t, "GET", base+"/users", nil, nil)
	assertStatus(t, resp, 200)
	records := decodeArray(t, body)
	if len(records) != 20 {
		t.Errorf("expected limit default 20 to slice records, got %d", len(records))
	}
	for _, rec := range records {
		if rec["status"] != "active" {
			t.Errorf("expected status default active filter, got %v", rec["status"])
		}
	}
	if got := resp.Header.Get("X-Total-Count"); got != "25" {
		t.Errorf("expected X-Total-Count 25 after status filter, got %q", got)
	}
}

// #320
func TestServe_Stateful_MultiField_Compound_Sorting(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state.json")
	state := `{"users":{
		"a":{"id":"a","status":"beta","createdAt":"2024-01-01T00:00:00Z"},
		"b":{"id":"b","status":"alpha","createdAt":"2024-01-02T00:00:00Z"},
		"c":{"id":"c","status":"alpha","createdAt":"2024-01-03T00:00:00Z"}
	}}`
	if err := os.WriteFile(statePath, []byte(state), 0600); err != nil {
		t.Fatalf("write state: %v", err)
	}
	base, _ := startServer(t, compoundSortSpec, func(o *ServeOptions) { o.StateFile = statePath })

	_, body := doRequest(t, "GET", base+"/users?sort=status:asc,createdAt:desc", nil, nil)
	assertOrderedIDs(t, body, []string{"c", "b", "a"})
}

// #362
func TestServe_Stateful_FullTextSearch_Relevance_Scoring_Rank(t *testing.T) {
	base, _ := startServer(t, searchRankSpec, func(o *ServeOptions) { o.EmptyStore = true })

	for _, rec := range []string{
		`{"id":"A","title":"Laptop review","body":"great machine"}`,
		`{"id":"B","title":"Desk review","body":"laptop stand"}`,
	} {
		resp, _ := doJSON(t, "POST", base+"/items", rec, nil)
		assertStatus(t, resp, 201)
	}

	_, body := doRequest(t, "GET", base+"/items?q=laptop", nil, nil)
	records := decodeArray(t, body)
	if len(records) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(records))
	}
	if records[0]["id"] != "A" {
		t.Errorf("expected title match A ranked first, got %v", records[0]["id"])
	}
	scoreA, _ := records[0]["_score"].(float64)
	scoreB, _ := records[1]["_score"].(float64)
	if scoreA <= scoreB {
		t.Errorf("expected descending relevance, got A=%v B=%v", scoreA, scoreB)
	}
}

// #367
func TestServe_Stateful_Collection_Aggregate_And_GroupBy_Metrics(t *testing.T) {
	base, _ := startServer(t, comparisonFilterSpec, func(o *ServeOptions) { o.EmptyStore = true })

	for _, rec := range []string{
		`{"status":"paid","amount":100,"rating":4}`,
		`{"status":"paid","amount":50,"rating":2}`,
		`{"status":"pending","amount":30,"rating":5}`,
	} {
		resp, _ := doJSON(t, "POST", base+"/orders", rec, nil)
		assertStatus(t, resp, 201)
	}

	_, body := doRequest(t, "GET", base+"/orders?_aggregate=sum:amount,avg:rating&_groupBy=status", nil, nil)
	obj := decodeObject(t, body)
	groups, ok := obj["groups"].(map[string]any)
	if !ok {
		t.Fatalf("expected groups envelope, got %s", string(body))
	}
	paid, ok := groups["paid"].(map[string]any)
	if !ok {
		t.Fatalf("expected paid group, got %s", string(body))
	}
	if count, _ := paid["count"].(float64); count != 2 {
		t.Errorf("expected paid count 2, got %v", paid["count"])
	}
	if sum, _ := paid["sum"].(map[string]any); sum["amount"].(float64) != 150 {
		t.Errorf("expected paid sum(amount) 150, got %v", paid["sum"])
	}
	if avg, _ := paid["avg"].(map[string]any); avg["rating"].(float64) != 3 {
		t.Errorf("expected paid avg(rating) 3, got %v", paid["avg"])
	}
	pending, _ := groups["pending"].(map[string]any)
	if count, _ := pending["count"].(float64); count != 1 {
		t.Errorf("expected pending count 1, got %v", pending["count"])
	}
}

// #368
func TestServe_Stateful_Pagination_MaxPageSize_Clamping(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state.json")
	var b strings.Builder
	b.WriteString(`{"users":{`)
	for i := 1; i <= 60; i++ {
		if i > 1 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `"u%02d":{"id":"u%02d","name":"user"}`, i, i)
	}
	b.WriteString("}}")
	if err := os.WriteFile(statePath, []byte(b.String()), 0600); err != nil {
		t.Fatalf("write state: %v", err)
	}
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) {
		o.StateFile = statePath
		o.MaxPageSize = 50
	})

	resp, body := doRequest(t, "GET", base+"/users?limit=999999", nil, nil)
	assertStatus(t, resp, 200)
	if n := len(decodeArray(t, body)); n != 50 {
		t.Errorf("expected page size clamped to 50, got %d", n)
	}
	if warning := resp.Header.Get("X-Mockctl-Warning"); !strings.Contains(warning, "clamped") {
		t.Errorf("expected clamping warning header, got %q", warning)
	}
}

// #374
func TestServe_Stateful_Relational_Child_Attribute_Filtering(t *testing.T) {
	base, _ := startServer(t, usersOrdersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	for _, u := range []string{`{"id":"u1","name":"A"}`, `{"id":"u2","name":"B"}`} {
		resp, _ := doJSON(t, "POST", base+"/users", u, nil)
		assertStatus(t, resp, 201)
	}
	for _, o := range []string{
		`{"id":"o1","userId":"u1","status":"pending"}`,
		`{"id":"o2","userId":"u2","status":"completed"}`,
	} {
		resp, _ := doJSON(t, "POST", base+"/orders", o, nil)
		assertStatus(t, resp, 201)
	}

	_, body := doRequest(t, "GET", base+"/users?_has=orders&orders.status=pending", nil, nil)
	records := decodeArray(t, body)
	if len(records) != 1 || records[0]["id"] != "u1" {
		t.Errorf("expected only u1 (pending order), got %s", string(body))
	}
}

// #383
func TestServe_Stateful_FullTextSearch_Highlighting_And_Snippets(t *testing.T) {
	base, _ := startServer(t, searchRankSpec, func(o *ServeOptions) { o.EmptyStore = true })

	longDesc := "This is a long description mentioning a laptop in the middle of many other words for context and padding"
	resp, _ := doJSON(t, "POST", base+"/items", fmt.Sprintf(`{"id":"A","title":"Laptop review","description":%q}`, longDesc), nil)
	assertStatus(t, resp, 201)

	_, body := doRequest(t, "GET", base+"/items?q=laptop&_highlight=true&_snippet=description:40", nil, nil)
	records := decodeArray(t, body)
	if len(records) != 1 {
		t.Fatalf("expected one match, got %d", len(records))
	}
	hl, ok := records[0]["_highlightResult"].(map[string]any)
	if !ok {
		t.Fatalf("expected _highlightResult, got %s", string(body))
	}
	title, _ := hl["title"].(map[string]any)["value"].(string)
	if !strings.Contains(strings.ToLower(title), "<mark>laptop</mark>") {
		t.Errorf("expected <mark>laptop</mark> in title, got %q", title)
	}
	desc, _ := hl["description"].(map[string]any)["value"].(string)
	if !strings.Contains(strings.ToLower(desc), "laptop") {
		t.Errorf("expected snippet around match, got %q", desc)
	}
	if len(desc) >= len(longDesc) {
		t.Errorf("expected truncated snippet, got %d chars", len(desc))
	}
}

// #389
func TestServe_Stateful_GeoSpatial_Near_Radius_And_BBox_Filtering(t *testing.T) {
	base, _ := startServer(t, storesGeoSpec, func(o *ServeOptions) { o.EmptyStore = true })

	for _, store := range []string{
		`{"id":"sf","name":"SF","latitude":37.7749,"longitude":-122.4194}`,
		`{"id":"near","name":"Near","latitude":37.78,"longitude":-122.41}`,
		`{"id":"la","name":"LA","latitude":34.0522,"longitude":-118.2437}`,
	} {
		resp, _ := doJSON(t, "POST", base+"/stores", store, nil)
		assertStatus(t, resp, 201)
	}

	_, near := doRequest(t, "GET", base+"/stores?_near=37.7749,-122.4194,10", nil, nil)
	nearRecords := decodeArray(t, near)
	if len(nearRecords) != 2 {
		t.Fatalf("expected 2 stores within 10km, got %d: %s", len(nearRecords), string(near))
	}
	d0, _ := nearRecords[0]["_distance_km"].(float64)
	d1, _ := nearRecords[1]["_distance_km"].(float64)
	if d0 > d1 {
		t.Errorf("expected ascending _distance_km, got %v then %v", d0, d1)
	}

	_, bbox := doRequest(t, "GET", base+"/stores?_bbox=-123,37,-122,38", nil, nil)
	bboxRecords := decodeArray(t, bbox)
	if len(bboxRecords) != 2 {
		t.Errorf("expected 2 stores in bbox, got %d: %s", len(bboxRecords), string(bbox))
	}
	for _, rec := range bboxRecords {
		if rec["id"] == "la" {
			t.Errorf("LA must be outside the bbox")
		}
	}
}

// #412
func TestServe_Stateful_Hierarchical_Tree_And_Depth_Traversal(t *testing.T) {
	t.Run("depth cap", func(t *testing.T) {
		base, _ := startServer(t, categoriesTreeSpec, func(o *ServeOptions) { o.EmptyStore = true })
		for _, node := range []struct{ id, parent string }{
			{"r", ""}, {"c1", "r"}, {"c2", "c1"}, {"c3", "c2"},
		} {
			payload := fmt.Sprintf(`{"id":%q,"name":%q`, node.id, node.id)
			if node.parent != "" {
				payload += fmt.Sprintf(`,"parentId":%q`, node.parent)
			}
			payload += "}"
			resp, _ := doJSON(t, "POST", base+"/categories", payload, nil)
			assertStatus(t, resp, 201)
		}

		_, body := doRequest(t, "GET", base+"/categories?_tree=true&_depth=3", nil, nil)
		roots := decodeArray(t, body)
		if len(roots) != 1 || roots[0]["id"] != "r" {
			t.Fatalf("expected single root r, got %s", string(body))
		}
		c1 := roots[0]["children"].([]any)[0].(map[string]any)
		if c1["id"] != "c1" {
			t.Fatalf("expected c1 child, got %v", c1["id"])
		}
		c2 := c1["children"].([]any)[0].(map[string]any)
		if c2["id"] != "c2" {
			t.Fatalf("expected c2 grandchild, got %v", c2["id"])
		}
		if _, has := c2["children"]; has {
			t.Errorf("expected depth 3 to cap traversal under c2, got %v", c2["children"])
		}
	})

	t.Run("cycle guard", func(t *testing.T) {
		base, _ := startServer(t, categoriesTreeSpec, func(o *ServeOptions) { o.EmptyStore = true })
		for _, node := range []string{
			`{"id":"x","parentId":"y"}`,
			`{"id":"y","parentId":"x"}`,
		} {
			resp, _ := doJSON(t, "POST", base+"/categories", node, nil)
			assertStatus(t, resp, 201)
		}
		resp, _ := doRequest(t, "GET", base+"/categories?_tree=true&_depth=5", nil, nil)
		assertStatus(t, resp, 200)
	})
}

// #418
func TestServe_Stateful_Sparse_Fieldsets_Dynamic_Masking(t *testing.T) {
	base, _ := startServer(t, nestedFilterSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, created := doJSON(t, "POST", base+"/users", `{"profile":{"role":"admin","level":9},"address":{"city":"Berlin"}}`, nil)
	assertStatus(t, resp, 201)
	id := decodeObject(t, created)["id"].(string)

	_, body := doRequest(t, "GET", base+"/users?_fields=id,profile.role", nil, nil)
	records := decodeArray(t, body)
	if len(records) != 1 {
		t.Fatalf("expected one record, got %d", len(records))
	}
	rec := records[0]
	if rec["id"] != id {
		t.Errorf("expected primary key preserved, got %v", rec["id"])
	}
	profile, ok := rec["profile"].(map[string]any)
	if !ok || profile["role"] != "admin" {
		t.Fatalf("expected nested profile.role, got %v", rec["profile"])
	}
	if _, has := profile["level"]; has {
		t.Errorf("expected unrequested nested field masked, got %v", profile["level"])
	}
	if _, has := rec["address"]; has {
		t.Errorf("expected unrequested top-level field stripped, got %v", rec["address"])
	}
}

// #422
func TestServe_Stateful_Compound_MultiField_Sorting_TieBreaking(t *testing.T) {
	base, _ := startServer(t, compoundSortSpec, func(o *ServeOptions) { o.EmptyStore = true })

	records := []struct{ id, role, created, name string }{
		{"r1", "admin", "2024-01-02", "Bob"},
		{"r2", "admin", "2024-01-02", "Alice"},
		{"r3", "admin", "2024-01-03", "Zed"},
		{"r4", "user", "2024-01-01", "Ann"},
		{"r5", "admin", "2024-01-01", "Carl"},
	}
	for _, rec := range records {
		body := fmt.Sprintf(`{"id":%q,"role":%q,"created_at":%q,"name":%q}`, rec.id, rec.role, rec.created, rec.name)
		resp, _ := doJSON(t, "POST", base+"/users", body, nil)
		assertStatus(t, resp, 201)
	}

	_, body := doRequest(t, "GET", base+"/users?_sort=role:asc,created_at:desc,name:asc", nil, nil)
	assertOrderedIDs(t, body, []string{"r3", "r2", "r1", "r5", "r4"})
}

// #423
func TestServe_Stateful_Random_Sampling_FisherYates_Seeded(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) {
		o.Seed = 42
		o.EmptyStore = true
	})
	for i := 1; i <= 20; i++ {
		resp, _ := doJSON(t, "POST", base+"/users", fmt.Sprintf(`{"id":"u%02d","name":"user"}`, i), nil)
		assertStatus(t, resp, 201)
	}

	fetch := func() []string {
		_, body := doRequest(t, "GET", base+"/users?_sample=5", nil, nil)
		var ids []string
		for _, rec := range decodeArray(t, body) {
			ids = append(ids, rec["id"].(string))
		}
		return ids
	}

	first := fetch()
	second := fetch()
	if len(first) != 5 {
		t.Fatalf("expected 5 sampled items, got %d", len(first))
	}
	seen := make(map[string]bool, len(first))
	for _, id := range first {
		if seen[id] {
			t.Fatalf("expected distinct sample, duplicate %q in %v", id, first)
		}
		seen[id] = true
	}
	if strings.Join(first, ",") != strings.Join(second, ",") {
		t.Errorf("expected reproducible sample for seed 42, got %v vs %v", first, second)
	}
}

// #426
func TestServe_Stateful_Grouped_Aggregation_Pagination(t *testing.T) {
	base, _ := startServer(t, comparisonFilterSpec, func(o *ServeOptions) { o.EmptyStore = true })
	for i := 0; i < 20; i++ {
		resp, _ := doJSON(t, "POST", base+"/orders", fmt.Sprintf(`{"status":"cat-%02d","amount":%d}`, i, i), nil)
		assertStatus(t, resp, 201)
	}

	_, body := doRequest(t, "GET", base+"/orders?_groupBy=status&_limit=5&_page=2", nil, nil)
	obj := decodeObject(t, body)
	groups, ok := obj["groups"].(map[string]any)
	if !ok {
		t.Fatalf("expected groups envelope, got %s", string(body))
	}
	if len(groups) != 5 {
		t.Fatalf("expected 5 groups on page 2, got %d", len(groups))
	}
	for i := 5; i < 10; i++ {
		if _, ok := groups[fmt.Sprintf("cat-%02d", i)]; !ok {
			t.Errorf("expected cat-%02d in second page groups, got %v", i, groups)
		}
	}

	pagination, ok := obj["pagination"].(map[string]any)
	if !ok {
		t.Fatalf("expected pagination metadata, got %s", string(body))
	}
	if total, _ := pagination["total_groups"].(float64); total != 20 {
		t.Errorf("expected total_groups 20, got %v", pagination["total_groups"])
	}
	if page, _ := pagination["page"].(float64); page != 2 {
		t.Errorf("expected page 2, got %v", pagination["page"])
	}
	if limit, _ := pagination["limit"].(float64); limit != 5 {
		t.Errorf("expected limit 5, got %v", pagination["limit"])
	}
	if hasMore, _ := pagination["has_more"].(bool); !hasMore {
		t.Errorf("expected has_more true on page 2 of 4")
	}
}
