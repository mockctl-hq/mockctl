//go:build integration

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mockctl-hq/mockctl/internal/storage"
)

// #40
func TestServe_Concurrent_Stateful_Mutations_RaceSafe(t *testing.T) {
	base, _ := startServer(t, userCollectionSpec)

	const workers = 20
	client := &http.Client{Timeout: 10 * time.Second}
	errCh := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			userID := 1000 + i
			body := fmt.Sprintf(`{"userId":%d,"name":"worker-%d"}`, userID, i)
			resp, err := client.Post(base+"/users", "application/json", strings.NewReader(body))
			if err != nil {
				errCh <- fmt.Errorf("worker %d POST: %w", i, err)
				return
			}
			respBody, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusCreated {
				errCh <- fmt.Errorf("worker %d POST status %d: %s", i, resp.StatusCode, respBody)
				return
			}

			req, err := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/users/%d", base, userID), strings.NewReader(`{"name":"updated"}`))
			if err != nil {
				errCh <- fmt.Errorf("worker %d new PUT: %w", i, err)
				return
			}
			req.Header.Set("Content-Type", "application/json")
			upd, err := client.Do(req)
			if err != nil {
				errCh <- fmt.Errorf("worker %d PUT: %w", i, err)
				return
			}
			updBody, _ := io.ReadAll(upd.Body)
			_ = upd.Body.Close()
			if upd.StatusCode != http.StatusOK {
				errCh <- fmt.Errorf("worker %d PUT status %d: %s", i, upd.StatusCode, updBody)
				return
			}

			get, err := client.Get(fmt.Sprintf("%s/users/%d", base, userID))
			if err != nil {
				errCh <- fmt.Errorf("worker %d GET: %w", i, err)
				return
			}
			_, _ = io.Copy(io.Discard, get.Body)
			_ = get.Body.Close()
			if get.StatusCode != http.StatusOK {
				errCh <- fmt.Errorf("worker %d GET status %d", i, get.StatusCode)
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
}

// #92
func TestServe_Stateful_AutoTimestamp_CreatedAt_UpdatedAt(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec)

	resp, created := doJSON(t, "POST", base+"/users", `{"name":"Timestamps"}`, nil)
	assertStatus(t, resp, 201)
	obj := decodeObject(t, created)
	createdAt, _ := obj["createdAt"].(string)
	updatedAt, _ := obj["updatedAt"].(string)
	if createdAt == "" || updatedAt == "" {
		t.Fatalf("expected createdAt/updatedAt on creation, got %s", string(created))
	}
	id := obj["id"].(string)

	time.Sleep(1100 * time.Millisecond)

	resp, _ = doJSON(t, "PUT", base+"/users/"+id, `{"name":"Timestamps Updated"}`, nil)
	assertStatus(t, resp, 200)

	_, fetched := doRequest(t, "GET", base+"/users/"+id, nil, nil)
	got := decodeObject(t, fetched)
	if got["createdAt"] != createdAt {
		t.Errorf("createdAt must be preserved, want %q got %v", createdAt, got["createdAt"])
	}
	if got["updatedAt"] == updatedAt {
		t.Errorf("expected updatedAt to be refreshed on PUT, still %q", updatedAt)
	}
}

// #99
func TestServe_Stateful_POST_DuplicatePrimaryKey_409Conflict(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec)

	resp, _ := doJSON(t, "POST", base+"/users", `{"id":"dup-1","name":"first"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doJSON(t, "POST", base+"/users", `{"id":"dup-1","name":"second"}`, nil)
	assertStatus(t, resp, 409)
}

// #120
func TestServe_Stateful_RFC6902_JSONPatch_Operations(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec)

	resp, created := doJSON(t, "POST", base+"/users", `{"id":"u1","name":"Before","email":"old@example.com"}`, nil)
	assertStatus(t, resp, 201)
	_ = created

	ops := `[
		{"op":"replace","path":"/name","value":"After"},
		{"op":"add","path":"/nickname","value":"nick"},
		{"op":"remove","path":"/email"}
	]`
	resp, patched := doRequest(t, "PATCH", base+"/users/u1", strings.NewReader(ops), map[string]string{"Content-Type": "application/json-patch+json"})
	assertStatus(t, resp, 200)

	obj := decodeObject(t, patched)
	if obj["name"] != "After" {
		t.Errorf("replace failed, name=%v", obj["name"])
	}
	if obj["nickname"] != "nick" {
		t.Errorf("add failed, nickname=%v", obj["nickname"])
	}
	if _, exists := obj["email"]; exists {
		t.Errorf("remove failed, email still present: %v", obj["email"])
	}
	if obj["id"] != "u1" {
		t.Errorf("primary key must be immutable, got %v", obj["id"])
	}
}

// #125
func TestServe_Stateful_BatchBulkDeletion(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec)

	for _, id := range []string{"1", "2", "3", "4"} {
		resp, _ := doJSON(t, "POST", base+"/users", fmt.Sprintf(`{"id":%q,"name":"user-%s"}`, id, id), nil)
		assertStatus(t, resp, 201)
	}

	resp, _ := doRequest(t, "DELETE", base+"/users?ids=1,2", nil, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		t.Fatalf("query bulk delete: expected 200/204, got %d", resp.StatusCode)
	}

	resp, _ = doRequest(t, "DELETE", base+"/users", strings.NewReader(`["3","4"]`), map[string]string{"Content-Type": "application/json"})
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		t.Fatalf("body bulk delete: expected 200/204, got %d", resp.StatusCode)
	}

	for _, id := range []string{"1", "2", "3", "4"} {
		resp, _ := doRequest(t, "GET", base+"/users/"+id, nil, nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("expected user %s deleted, got %d", id, resp.StatusCode)
		}
	}
}

// #131
func TestServe_Stateful_PUT_CreateOrReplace_201_200(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec)

	resp, _ := doJSON(t, "PUT", base+"/users/99", `{"name":"Created by PUT"}`, nil)
	assertStatus(t, resp, 201)
	if loc := resp.Header.Get("Location"); loc == "" {
		t.Error("expected Location header on 201 create")
	}

	resp, _ = doJSON(t, "PUT", base+"/users/99", `{"name":"Replaced by PUT"}`, nil)
	assertStatus(t, resp, 200)

	_, body := doRequest(t, "GET", base+"/users/99", nil, nil)
	if got := decodeObject(t, body)["name"]; got != "Replaced by PUT" {
		t.Errorf("expected replaced name, got %v", got)
	}
}

// #140
func TestServe_Stateful_Batch_BulkPatch_Updates(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec)

	for _, id := range []string{"1", "2"} {
		resp, _ := doJSON(t, "POST", base+"/users", fmt.Sprintf(`{"id":%q,"status":"pending"}`, id), nil)
		assertStatus(t, resp, 201)
	}

	resp, body := doJSON(t, "PATCH", base+"/users", `[{"id":"1","status":"done"},{"id":"2","status":"done"}]`, nil)
	assertStatus(t, resp, 200)
	updated := decodeArray(t, body)
	if len(updated) != 2 {
		t.Fatalf("expected 2 updated entities, got %d", len(updated))
	}
	for _, rec := range updated {
		if rec["status"] != "done" {
			t.Errorf("expected status done, got %v", rec["status"])
		}
	}

	for _, id := range []string{"1", "2"} {
		_, got := doRequest(t, "GET", base+"/users/"+id, nil, nil)
		if status := decodeObject(t, got)["status"]; status != "done" {
			t.Errorf("user %s not persisted, status=%v", id, status)
		}
	}
}

// #141
func TestServe_Stateful_POST_Deterministic_SeedPK(t *testing.T) {
	generate := func(t *testing.T) string {
		t.Helper()
		base, _ := startServer(t, userCollectionSpec, func(o *ServeOptions) { o.Seed = 42 })
		resp, body := doJSON(t, "POST", base+"/users", `{"name":"Seeded"}`, nil)
		assertStatus(t, resp, 201)
		return fmt.Sprint(decodeObject(t, body)["id"])
	}

	var first, second string
	t.Run("first run", func(t *testing.T) { first = generate(t) })
	t.Run("second run", func(t *testing.T) { second = generate(t) })
	if first != second {
		t.Errorf("expected identical auto-generated PKs for seed 42, got %q vs %q", first, second)
	}
}

// #146
func TestServe_StateStore_DeepClone_ConcurrentIsolation(t *testing.T) {
	ctx := context.Background()
	store := storage.NewMemoryStateStore()
	if err := store.Insert(ctx, "items", "1", map[string]any{"id": "1", "nested": map[string]any{"key": "value"}}); err != nil {
		t.Fatalf("insert: %v", err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 2)
	wg.Add(2)

	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			docs, err := store.List(ctx, "items")
			if err != nil {
				errCh <- err
				return
			}
			if _, err := json.Marshal(docs); err != nil {
				errCh <- err
				return
			}
		}
	}()

	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			payload := map[string]any{"id": "1", "nested": map[string]any{"key": fmt.Sprintf("value-%d", i)}}
			if err := store.Update(ctx, "items", "1", payload); err != nil {
				errCh <- err
				return
			}
		}
	}()

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}
}

// #150
func TestServe_Stateful_NonPK_UniqueConstraint_409(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec)

	resp, _ := doJSON(t, "POST", base+"/users", `{"email":"dup@example.com","name":"first"}`, nil)
	assertStatus(t, resp, 201)

	resp, body := doJSON(t, "POST", base+"/users", `{"email":"dup@example.com","name":"second"}`, nil)
	assertStatus(t, resp, 409)
	if !strings.Contains(strings.ToLower(string(body)), "conflict") && !strings.Contains(strings.ToLower(string(body)), "unique") {
		t.Errorf("expected unique constraint detail, got %s", string(body))
	}
}

// #215
func TestServe_Stateful_BulkUpsert_PUT_Array(t *testing.T) {
	base, _ := startServer(t, productsBulkSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/products", `{"id":"1","name":"Original"}`, nil)
	assertStatus(t, resp, 201)

	resp, body := doJSON(t, "PUT", base+"/products", `[{"id":"1","name":"Updated"},{"id":"99","name":"New"}]`, nil)
	assertStatus(t, resp, 200)
	if n := len(decodeArray(t, body)); n != 2 {
		t.Errorf("expected 2 upserted entities, got %d", n)
	}

	_, one := doRequest(t, "GET", base+"/products/1", nil, nil)
	if got := decodeObject(t, one)["name"]; got != "Updated" {
		t.Errorf("expected existing record updated, got %v", got)
	}
	resp, _ = doRequest(t, "GET", base+"/products/99", nil, nil)
	assertStatus(t, resp, 200)
}

// #235
func TestServe_Stateful_NestedArray_PrimaryKey_AutoGeneration(t *testing.T) {
	generate := func(t *testing.T) string {
		t.Helper()
		base, _ := startServer(t, nestedItemsSpec, func(o *ServeOptions) {
			o.Seed = 42
			o.EmptyStore = true
		})
		resp, body := doJSON(t, "POST", base+"/orders", `{"items":[{"name":"Item A"}]}`, nil)
		assertStatus(t, resp, 201)
		items, ok := decodeObject(t, body)["items"].([]any)
		if !ok || len(items) != 1 {
			t.Fatalf("expected one nested item, got %s", string(body))
		}
		item, _ := items[0].(map[string]any)
		id, _ := item["id"].(string)
		if id == "" {
			t.Fatalf("expected injected nested item id, got %s", string(body))
		}
		return id
	}

	var first, second string
	t.Run("first run", func(t *testing.T) { first = generate(t) })
	t.Run("second run", func(t *testing.T) { second = generate(t) })
	if first != second {
		t.Errorf("expected deterministic nested ids for seed 42, got %q vs %q", first, second)
	}
}

// #239
func TestServe_Stateful_PrimaryKey_LooseTypeCoercion(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state.json")
	state := `{"users":{"42":{"id":42,"name":"Integer PK"}}}`
	if err := os.WriteFile(statePath, []byte(state), 0600); err != nil {
		t.Fatalf("write state: %v", err)
	}
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.StateFile = statePath })

	resp, body := doRequest(t, "GET", base+"/users/42", nil, nil)
	assertStatus(t, resp, 200)
	if got := decodeObject(t, body)["name"]; got != "Integer PK" {
		t.Errorf("expected integer-keyed record, got %s", string(body))
	}
}

// #240
func TestServe_Stateful_SchemaAware_IntegerPK_AutoGeneration(t *testing.T) {
	base, _ := startServer(t, integerPKSpec, func(o *ServeOptions) { o.EmptyStore = true })

	var ids []int
	for i := 0; i < 2; i++ {
		resp, body := doJSON(t, "POST", base+"/orders", fmt.Sprintf(`{"name":"order-%d"}`, i), nil)
		assertStatus(t, resp, 201)
		raw := fmt.Sprint(decodeObject(t, body)["id"])
		id, err := strconv.Atoi(raw)
		if err != nil {
			t.Fatalf("expected numeric primary key, got %q", raw)
		}
		ids = append(ids, id)
	}
	if len(ids) != 2 || ids[1] != ids[0]+1 {
		t.Errorf("expected sequential integer ids, got %v", ids)
	}
}

// #269
func TestServe_Stateful_RFC7396_JSONMergePatch_DeepMerge(t *testing.T) {
	base, _ := startServer(t, nestedProfilePatchSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/profiles", `{"id":"p1","profile":{"bio":"hello","city":"Rome"}}`, nil)
	assertStatus(t, resp, 201)

	resp, body := doJSON(t, "PATCH", base+"/profiles/p1", `{"profile":{"city":"Paris"}}`, nil)
	assertStatus(t, resp, 200)
	profile, ok := decodeObject(t, body)["profile"].(map[string]any)
	if !ok {
		t.Fatalf("expected profile object, got %s", string(body))
	}
	if profile["bio"] != "hello" {
		t.Errorf("expected existing bio preserved by deep merge, got %v", profile["bio"])
	}
	if profile["city"] != "Paris" {
		t.Errorf("expected city replaced, got %v", profile["city"])
	}
}

// #295
func TestServe_Stateful_Mutation_Schema_Default_Injection(t *testing.T) {
	base, _ := startServer(t, mutationDefaultsSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, created := doJSON(t, "POST", base+"/users", `{"name":"No Status"}`, nil)
	assertStatus(t, resp, 201)
	obj := decodeObject(t, created)
	if obj["status"] != "active" {
		t.Errorf("expected default status active in response, got %v", obj["status"])
	}

	id, _ := obj["id"].(string)
	if id == "" {
		t.Fatalf("expected generated id, got %s", string(created))
	}
	_, fetched := doRequest(t, "GET", base+"/users/"+id, nil, nil)
	if got := decodeObject(t, fetched)["status"]; got != "active" {
		t.Errorf("expected default persisted in store, got %v", got)
	}
}

// #326
func TestServe_Stateful_Schema_PrimaryKey_VendorExtension(t *testing.T) {
	base, _ := startServer(t, inventorySKUSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, body := doJSON(t, "PUT", base+"/inventory/SKU-456", `{"name":"Widget"}`, nil)
	assertStatus(t, resp, 201)
	if got := decodeObject(t, body)["sku"]; got != "SKU-456" {
		t.Errorf("expected sku from path, got %v", got)
	}

	resp, _ = doJSON(t, "PUT", base+"/inventory/SKU-456", `{"name":"Widget v2"}`, nil)
	assertStatus(t, resp, 200)

	resp, got := doRequest(t, "GET", base+"/inventory/SKU-456", nil, nil)
	assertStatus(t, resp, 200)
	if name := decodeObject(t, got)["name"]; name != "Widget v2" {
		t.Errorf("expected updated name, got %v", name)
	}
}

// #347
func TestServe_Stateful_RFC6902_JSONPatch_Copy_And_Move(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{"id":"u1","name":"Old","temp":"Temp Name","billing":{"plan":"pro"},"shipping":{"plan":"free"}}`, nil)
	assertStatus(t, resp, 201)

	ops := `[{"op":"copy","from":"/billing","path":"/shipping"},{"op":"move","from":"/temp","path":"/name"}]`
	resp, body := doRequest(t, "PATCH", base+"/users/u1", strings.NewReader(ops), map[string]string{"Content-Type": "application/json-patch+json"})
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	shipping, _ := obj["shipping"].(map[string]any)
	if shipping["plan"] != "pro" {
		t.Errorf("expected copied billing into shipping, got %v", obj["shipping"])
	}
	if obj["name"] != "Temp Name" {
		t.Errorf("expected moved temp into name, got %v", obj["name"])
	}
	if _, exists := obj["temp"]; exists {
		t.Errorf("expected moved source removed, got %v", obj["temp"])
	}

	bad := `[{"op":"move","from":"/nope","path":"/name"}]`
	resp, _ = doRequest(t, "PATCH", base+"/users/u1", strings.NewReader(bad), map[string]string{"Content-Type": "application/json-patch+json"})
	assertStatus(t, resp, 422)
}

// #352
func TestServe_Stateful_Atomic_Field_Increment_And_Decrement(t *testing.T) {
	base, _ := startServer(t, postsStockSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/posts", `{"id":"1","views":10,"stock":5}`, nil)
	assertStatus(t, resp, 201)

	resp, body := doRequest(t, "PATCH", base+"/posts/1?_inc=views:1", strings.NewReader(`{"$dec":{"stock":2}}`), map[string]string{"Content-Type": "application/json"})
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	if views, _ := obj["views"].(float64); views != 11 {
		t.Errorf("expected views incremented to 11, got %v", obj["views"])
	}
	if stock, _ := obj["stock"].(float64); stock != 3 {
		t.Errorf("expected stock decremented to 3, got %v", obj["stock"])
	}
}

// #381
func TestServe_Stateful_MultiCollection_Atomic_Transaction_Rollback(t *testing.T) {
	base, _ := startServer(t, txOrdersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	tx := `{"operations":[
		{"op":"insert","collection":"orders","data":{"id":"a","name":"A","stock":5}},
		{"op":"insert","collection":"orders","data":{"id":"b","name":"B","stock":2}},
		{"op":"insert","collection":"orders","data":{"id":"bad","name":"Bad","stock":-1}}
	]}`
	resp, body := doJSON(t, "POST", base+"/__mockctl/tx", tx, nil)
	assertStatus(t, resp, 422)
	obj := decodeObject(t, body)
	if errObj, _ := obj["error"].(map[string]any); errObj["code"] != "TRANSACTION_ROLLED_BACK" {
		t.Errorf("expected rollback error code, got %s", string(body))
	}
	if idx, _ := obj["failed_operation_index"].(float64); int(idx) != 2 {
		t.Errorf("expected failing op index 2, got %v", obj["failed_operation_index"])
	}

	_, list := doRequest(t, "GET", base+"/orders", nil, nil)
	if n := len(decodeArray(t, list)); n != 0 {
		t.Errorf("expected zero mutations committed, got %d records: %s", n, string(list))
	}
}

// #385
func TestServe_Stateful_ValidateMutations_Flag_Enforcement(t *testing.T) {
	base, _ := startServer(t, validatedUsersSpec, func(o *ServeOptions) {
		o.EmptyStore = true
		o.ValidateMutations = true
	})

	resp, _ := doJSON(t, "POST", base+"/users", `{"age":-5}`, nil)
	assertStatus(t, resp, 422)

	_, list := doRequest(t, "GET", base+"/users", nil, nil)
	if n := len(decodeArray(t, list)); n != 0 {
		t.Errorf("expected clean state after rejected mutation, got %d records", n)
	}
}

// #405
func TestServe_Stateful_Atomic_Array_Push_Unshift_And_Pull(t *testing.T) {
	base, _ := startServer(t, postsStockSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/posts", `{"id":"1","tags":["deprecated","keep"]}`, nil)
	assertStatus(t, resp, 201)

	resp, body := doJSON(t, "PATCH", base+"/posts/1", `{"$push":{"tags":"v1"}}`, nil)
	assertStatus(t, resp, 200)
	tags := toStrings(t, decodeObject(t, body)["tags"])
	if !contains(tags, "v1") || !contains(tags, "keep") || !contains(tags, "deprecated") {
		t.Errorf("expected pushed v1 with existing tags, got %v", tags)
	}

	resp, body = doJSON(t, "PATCH", base+"/posts/1", `{"$unshift":{"tags":"first"}}`, nil)
	assertStatus(t, resp, 200)
	tags = toStrings(t, decodeObject(t, body)["tags"])
	if len(tags) == 0 || tags[0] != "first" {
		t.Errorf("expected unshift to prepend, got %v", tags)
	}

	resp, body = doJSON(t, "PATCH", base+"/posts/1", `{"$pull":{"tags":"deprecated"}}`, nil)
	assertStatus(t, resp, 200)
	tags = toStrings(t, decodeObject(t, body)["tags"])
	if contains(tags, "deprecated") || !contains(tags, "v1") || !contains(tags, "keep") {
		t.Errorf("expected only deprecated pulled, got %v", tags)
	}
}

func toStrings(t *testing.T, val any) []string {
	t.Helper()
	arr, ok := val.([]any)
	if !ok {
		t.Fatalf("expected array, got %T", val)
	}
	out := make([]string, 0, len(arr))
	for _, v := range arr {
		out = append(out, fmt.Sprint(v))
	}
	return out
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

// #416
func TestServe_Stateful_Natural_Key_UpsertBy_Field(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{"id":"u1","email":"a@x.com","name":"First"}`, nil)
	assertStatus(t, resp, 201)

	resp, body := doJSON(t, "POST", base+"/users?_upsert_by=email", `{"email":"a@x.com","name":"Updated"}`, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	if obj["id"] != "u1" {
		t.Errorf("expected existing primary key preserved, got %v", obj["id"])
	}
	if obj["name"] != "Updated" {
		t.Errorf("expected updated name, got %v", obj["name"])
	}

	resp, _ = doJSON(t, "POST", base+"/users?_upsert_by=email", `{"email":"b@x.com","name":"New"}`, nil)
	assertStatus(t, resp, 201)
}

// #417
func TestServe_Stateful_Ephemeral_Record_TTL_Expiration(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/users?_ttl=250ms", `{"id":"ttl1","name":"ephemeral"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doRequest(t, "GET", base+"/users/ttl1", nil, nil)
	assertStatus(t, resp, 200)

	time.Sleep(400 * time.Millisecond)

	resp, _ = doRequest(t, "GET", base+"/users/ttl1", nil, nil)
	assertStatus(t, resp, 404)
}

// #432
func TestServe_Stateful_Compound_Uniqueness_XUniqueTogether_409(t *testing.T) {
	base, _ := startServer(t, membershipUniqueSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/memberships", `{"id":"m1","email":"a@x.com","orgId":"org-1"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doJSON(t, "POST", base+"/memberships", `{"id":"m2","email":"a@x.com","orgId":"org-1"}`, nil)
	assertStatus(t, resp, 409)

	resp, _ = doJSON(t, "POST", base+"/memberships", `{"id":"m3","email":"a@x.com","orgId":"org-2"}`, nil)
	assertStatus(t, resp, 201)
}
