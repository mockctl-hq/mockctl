//go:build integration

package app

import (
	"fmt"
	"net/http"
	"testing"
)

// #66
func TestServe_SubResource_RelationalLinking(t *testing.T) {
	base, _ := startServer(t, subResourceUsersSpec)

	resp, created := doJSON(t, "POST", base+"/users", `{"name":"Alice"}`, nil)
	assertStatus(t, resp, 201)
	aliceID := decodeObject(t, created)["id"].(string)

	resp, other := doJSON(t, "POST", base+"/users", `{"name":"Bob"}`, nil)
	assertStatus(t, resp, 201)
	bobID := decodeObject(t, other)["id"].(string)

	resp, post := doJSON(t, "POST", base+"/users/"+aliceID+"/posts", `{"title":"Alice post"}`, nil)
	assertStatus(t, resp, 201)
	if got, _ := decodeObject(t, post)["userId"].(string); got != aliceID {
		t.Errorf("expected injected userId %q, got %q", aliceID, got)
	}

	resp, _ = doJSON(t, "POST", base+"/users/"+bobID+"/posts", `{"title":"Bob post"}`, nil)
	assertStatus(t, resp, 201)

	resp, listed := doRequest(t, "GET", base+"/users/"+aliceID+"/posts", nil, nil)
	assertStatus(t, resp, 200)
	posts := decodeArray(t, listed)
	if len(posts) != 1 {
		t.Fatalf("expected only Alice's post, got %d records: %s", len(posts), string(listed))
	}
	if posts[0]["userId"] != aliceID {
		t.Errorf("expected post scoped to %q, got %v", aliceID, posts[0]["userId"])
	}
}

// #86
func TestServe_Stateful_CascadingDeletion_SubResources(t *testing.T) {
	base, _ := startServer(t, cascadeParentsSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, created := doJSON(t, "POST", base+"/parents", `{"name":"P"}`, nil)
	assertStatus(t, resp, 201)
	parentID := decodeObject(t, created)["id"].(string)

	for i := 0; i < 2; i++ {
		resp, _ := doJSON(t, "POST", base+"/parents/"+parentID+"/children", fmt.Sprintf(`{"title":"child-%d"}`, i), nil)
		assertStatus(t, resp, 201)
	}

	_, body := doRequest(t, "GET", base+"/parents/"+parentID+"/children", nil, nil)
	if n := len(decodeArray(t, body)); n != 2 {
		t.Fatalf("expected 2 children before deletion, got %d", n)
	}

	resp, _ = doRequest(t, "DELETE", base+"/parents/"+parentID, nil, nil)
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		t.Fatalf("expected delete success, got %d", resp.StatusCode)
	}

	_, after := doRequest(t, "GET", base+"/parents/"+parentID+"/children", nil, nil)
	if n := len(decodeArray(t, after)); n != 0 {
		t.Errorf("expected children cascaded away, got %d: %s", n, string(after))
	}
}

// #137
func TestServe_SubResource_RelationalParentScoping_404(t *testing.T) {
	base, _ := startServer(t, orgUsersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/orgs/20/users", `{"id":"5","name":"Scoped"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doRequest(t, "GET", base+"/orgs/20/users/5", nil, nil)
	assertStatus(t, resp, 200)

	resp, _ = doRequest(t, "GET", base+"/orgs/10/users/5", nil, nil)
	assertStatus(t, resp, 404)
}

// #159
func TestServe_Stateful_Relational_FK_Restrict_Deletion_409(t *testing.T) {
	base, _ := startServer(t, restrictParentsSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, created := doJSON(t, "POST", base+"/parents", `{"name":"P"}`, nil)
	assertStatus(t, resp, 201)
	parentID := decodeObject(t, created)["id"].(string)

	resp, _ = doJSON(t, "POST", base+"/parents/"+parentID+"/children", `{"title":"child"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doRequest(t, "DELETE", base+"/parents/"+parentID, nil, nil)
	assertStatus(t, resp, 409)

	resp, body := doRequest(t, "GET", base+"/parents/"+parentID+"/children", nil, nil)
	assertStatus(t, resp, 200)
	if n := len(decodeArray(t, body)); n != 1 {
		t.Errorf("expected parent and child preserved after restrict, children=%d", n)
	}
}

// #174
func TestServe_Stateful_Relational_FK_SetNull_Deletion(t *testing.T) {
	base, _ := startServer(t, departmentsSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/departments", `{"id":"1","name":"HR"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doJSON(t, "POST", base+"/employees", `{"name":"Alice","departmentId":"1"}`, nil)
	assertStatus(t, resp, 201)
	resp, _ = doRequest(t, "DELETE", base+"/departments/1", nil, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected parent deletion, got %d", resp.StatusCode)
	}

	_, body := doRequest(t, "GET", base+"/employees", nil, nil)
	records := decodeArray(t, body)
	if len(records) != 1 {
		t.Fatalf("expected child preserved, got %d", len(records))
	}
	if records[0]["departmentId"] != nil {
		t.Errorf("expected departmentId nulled, got %v", records[0]["departmentId"])
	}
}

// #292
func TestServe_Stateful_PKS026_Nested_SubResource_CompositeKey_Routing(t *testing.T) {
	base, _ := startServer(t, subResourceUsersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, created := doJSON(t, "POST", base+"/users/123/posts", `{"title":"Scoped post"}`, nil)
	assertStatus(t, resp, 201)
	if got := decodeObject(t, created)["userId"]; got != "123" {
		t.Errorf("expected injected userId \"123\", got %v", got)
	}

	resp, body := doRequest(t, "GET", base+"/users/123/posts", nil, nil)
	assertStatus(t, resp, 200)
	if n := len(decodeArray(t, body)); n != 1 {
		t.Errorf("expected 1 post for user 123, got %d", n)
	}

	resp, body = doRequest(t, "GET", base+"/users/456/posts", nil, nil)
	assertStatus(t, resp, 200)
	if n := len(decodeArray(t, body)); n != 0 {
		t.Errorf("expected no posts for user 456, got %d: %s", n, string(body))
	}
}

// #334
func TestServe_Stateful_Relational_Embed_And_Expand_Query(t *testing.T) {
	base, _ := startServer(t, embedExpandSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/posts", `{"id":"1","title":"First"}`, nil)
	assertStatus(t, resp, 201)
	resp, _ = doJSON(t, "POST", base+"/posts", `{"id":"2","title":"Second"}`, nil)
	assertStatus(t, resp, 201)
	for _, c := range []string{
		`{"id":"101","postId":"1","text":"a"}`,
		`{"id":"102","postId":"1","text":"b"}`,
		`{"id":"103","postId":"2","text":"c"}`,
	} {
		resp, _ := doJSON(t, "POST", base+"/comments", c, nil)
		assertStatus(t, resp, 201)
	}

	resp, post := doRequest(t, "GET", base+"/posts/1?_embed=comments", nil, nil)
	assertStatus(t, resp, 200)
	comments, ok := decodeObject(t, post)["comments"].([]any)
	if !ok || len(comments) != 2 {
		t.Errorf("expected 2 embedded comments for post 1, got %s", string(post))
	}

	resp, comment := doRequest(t, "GET", base+"/comments/101?_expand=post", nil, nil)
	assertStatus(t, resp, 200)
	parent, ok := decodeObject(t, comment)["post"].(map[string]any)
	if !ok || parent["id"] != "1" {
		t.Errorf("expected expanded parent post 1, got %s", string(comment))
	}
}

// #344
func TestServe_Stateful_Relational_FK_OnUpdate_Policies(t *testing.T) {
	base, _ := startServer(t, restrictParentsSpec, func(o *ServeOptions) { o.EmptyStore = true })

	// onUpdate: cascade moves the child foreign key with the parent key.
	resp, _ := doJSON(t, "PUT", base+"/parents/1", `{"name":"P1"}`, nil)
	assertStatus(t, resp, 201)
	resp, _ = doJSON(t, "POST", base+"/parents/1/children", `{"title":"c1"}`, nil)
	assertStatus(t, resp, 201)
	resp, _ = doJSON(t, "PUT", base+"/parents/1?new_id=10&onUpdate=cascade", `{"name":"P1 renamed"}`, nil)
	assertStatus(t, resp, 200)
	_, body := doRequest(t, "GET", base+"/parents/10/children", nil, nil)
	if n := len(decodeArray(t, body)); n != 1 {
		t.Errorf("expected child to follow cascaded parent key, got %d", n)
	}

	// onUpdate: restrict blocks the parent key mutation while children exist.
	resp, _ = doJSON(t, "PUT", base+"/parents/2", `{"name":"P2"}`, nil)
	assertStatus(t, resp, 201)
	resp, _ = doJSON(t, "POST", base+"/parents/2/children", `{"title":"c2"}`, nil)
	assertStatus(t, resp, 201)
	resp, _ = doJSON(t, "PUT", base+"/parents/2?new_id=20&onUpdate=restrict", `{"name":"P2 renamed"}`, nil)
	assertStatus(t, resp, 409)
	resp, body = doRequest(t, "GET", base+"/parents/2/children", nil, nil)
	assertStatus(t, resp, 200)
	if n := len(decodeArray(t, body)); n != 1 {
		t.Errorf("expected parent and child preserved under restrict, got %d", n)
	}
}

// #386
func TestServe_Stateful_Relational_Cascading_SoftDelete_And_Restore(t *testing.T) {
	base, _ := startServer(t, cascadeRestoreSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/parents", `{"id":"1","name":"P"}`, nil)
	assertStatus(t, resp, 201)
	resp, _ = doJSON(t, "POST", base+"/parents/1/children", `{"title":"c"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doRequest(t, "DELETE", base+"/parents/1?cascade=true", nil, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected soft delete success, got %d", resp.StatusCode)
	}

	_, children := doRequest(t, "GET", base+"/parents/1/children?include_deleted=true", nil, nil)
	records := decodeArray(t, children)
	if len(records) != 1 || records[0]["deletedAt"] == nil {
		t.Fatalf("expected cascaded child with deletedAt, got %s", string(children))
	}

	resp, _ = doJSON(t, "POST", base+"/parents/1/restore?cascade=true", "", nil)
	assertStatus(t, resp, 200)

	_, restored := doRequest(t, "GET", base+"/parents/1/children", nil, nil)
	records = decodeArray(t, restored)
	if len(records) != 1 || records[0]["deletedAt"] != nil {
		t.Errorf("expected child restored without deletedAt, got %s", string(restored))
	}
}

// #429
func TestServe_Stateful_Relational_Cascade_MaxDepth_And_Cycle_Guard(t *testing.T) {
	base, _ := startServer(t, circularCascadeSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/authors", `{"id":"1","name":"A","favoriteBookId":"b1"}`, nil)
	assertStatus(t, resp, 201)
	resp, _ = doJSON(t, "POST", base+"/books", `{"id":"b1","title":"B","authorId":"1"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doRequest(t, "DELETE", base+"/authors/1?cascade=cycle", nil, nil)
	assertStatus(t, resp, 409)

	// Aborted cascade must leave the entity untouched.
	resp, _ = doRequest(t, "GET", base+"/authors/1", nil, nil)
	assertStatus(t, resp, 200)
}
