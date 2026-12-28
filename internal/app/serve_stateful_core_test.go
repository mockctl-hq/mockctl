//go:build integration

package app

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const userCollectionSpec = `
openapi: 3.0.3
info:
  title: Users API
  version: 1.0.0
paths:
  /users:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/User"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/User"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
  /users/{userId}:
    get:
      parameters:
        - name: userId
          in: path
          required: true
          schema:
            type: integer
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
    put:
      parameters:
        - name: userId
          in: path
          required: true
          schema:
            type: integer
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/User"
      responses:
        "200":
          description: OK
        "201":
          description: Created
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        userId:
          type: integer
        name:
          type: string
`

func TestServe_DynamicPrimaryKey_Resolution(t *testing.T) {
	base, _ := startServer(t, userCollectionSpec)

	resp, created := doJSON(t, "POST", base+"/users", `{"userId":10,"name":"Original"}`, nil)
	assertStatus(t, resp, 201)
	if uid, _ := decodeObject(t, created)["userId"].(float64); int(uid) != 10 {
		t.Fatalf("expected userId 10 stored, got %s", string(created))
	}

	resp, _ = doJSON(t, "PUT", base+"/users/10", `{"name":"Updated"}`, nil)
	assertStatus(t, resp, 200)

	resp, body := doRequest(t, "GET", base+"/users/10", nil, nil)
	assertStatus(t, resp, 200)
	if name, _ := decodeObject(t, body)["name"].(string); name != "Updated" {
		t.Errorf("expected record resolved by userId to be updated, got %s", string(body))
	}
}

func TestServe_FormData_Multipart_Stateful_Mutation(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Form API
  version: 1.0.0
paths:
  /upload:
    post:
      requestBody:
        content:
          multipart/form-data:
            schema:
              type: object
              properties:
                name:
                  type: string
                role:
                  type: string
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                type: object
                properties:
                  name:
                    type: string
                  age:
                    type: integer
`
	base, _ := startServer(t, spec)

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("name", "Alice")
	_ = mw.WriteField("role", "admin")
	_ = mw.Close()

	resp, body := doRequest(t, "POST", base+"/upload", &buf, map[string]string{"Content-Type": mw.FormDataContentType()})
	assertStatus(t, resp, 201)

	obj := decodeObject(t, body)
	if obj["name"] != "Alice" {
		t.Errorf("expected name Alice, got %v", obj["name"])
	}
	if obj["role"] != "admin" {
		t.Errorf("expected role admin, got %v", obj["role"])
	}
}

func TestServe_BulkArray_Ingestion_Stateful(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doJSON(t, "POST", base+"/orders", `[{"name":"Bulk A"},{"name":"Bulk B"}]`, nil)
	assertStatus(t, resp, 201)

	_, body := doRequest(t, "GET", base+"/orders", nil, nil)
	text := string(body)
	for _, want := range []string{"Bulk A", "Bulk B"} {
		if !strings.Contains(text, want) {
			t.Errorf("expected %q in state after bulk ingestion", want)
		}
	}
}

func TestServe_QuerySorting_AscDesc(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	for _, tc := range []struct {
		query      string
		descending bool
	}{
		{"?sort=name", false},
		{"?sort=name&order=desc", true},
	} {
		_, body := doRequest(t, "GET", base+"/orders"+tc.query, nil, nil)
		records := decodeArray(t, body)
		names := make([]string, 0, len(records))
		for _, rec := range records {
			names = append(names, rec["name"].(string))
		}
		ordered := sort.SliceIsSorted(names, func(i, j int) bool {
			if tc.descending {
				return names[i] > names[j]
			}
			return names[i] < names[j]
		})
		if !ordered {
			t.Errorf("%s: expected descending=%v sorted names, got %v", tc.query, tc.descending, names)
		}
	}
}

func TestServe_PreSeededData_Vs_Empty(t *testing.T) {
	t.Run("default seeds", func(t *testing.T) {
		base, _ := startServer(t, smokeSpec)
		_, body := doRequest(t, "GET", base+"/orders", nil, nil)
		if n := len(decodeArray(t, body)); n < 3 || n > 5 {
			t.Errorf("expected 3-5 pre-seeded records, got %d", n)
		}
	})
	t.Run("empty mode", func(t *testing.T) {
		base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.EmptyStore = true })
		_, body := doRequest(t, "GET", base+"/orders", nil, nil)
		if got := strings.TrimSpace(string(body)); got != "[]" {
			t.Errorf("expected empty array, got %s", got)
		}
	})
}

func TestServe_QueryFiltering_TypeCoercion(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	_, body := doRequest(t, "GET", base+"/orders", nil, nil)
	all := decodeArray(t, body)
	if len(all) == 0 {
		t.Fatal("expected pre-seeded orders")
	}
	price, ok := all[0]["price"].(float64)
	if !ok {
		t.Fatalf("expected numeric price, got %v", all[0]["price"])
	}
	id := all[0]["id"].(string)

	_, filtered := doRequest(t, "GET", base+"/orders?price="+strconv.FormatFloat(price, 'f', -1, 64), nil, nil)
	found := false
	for _, rec := range decodeArray(t, filtered) {
		if rec["id"] == id {
			found = true
		}
	}
	if !found {
		t.Errorf("numeric query value did not match record %q (price %v)", id, price)
	}
}

const mergePatchSpec = `
openapi: 3.0.3
info:
  title: Merge Patch API
  version: 1.0.0
paths:
  /orders:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Order"
  /orders/{orderId}:
    get:
      parameters:
        - name: orderId
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: OK
    patch:
      parameters:
        - name: orderId
          in: path
          required: true
          schema:
            type: string
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Order"
      responses:
        "200":
          description: OK
components:
  schemas:
    Order:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        price:
          type: number
`

func TestServe_RFC7396_JSONMergePatch_Stateful(t *testing.T) {
	base, _ := startServer(t, mergePatchSpec)

	_, body := doRequest(t, "GET", base+"/orders", nil, nil)
	id := decodeArray(t, body)[0]["id"].(string)

	resp, patched := doJSON(t, "PATCH", base+"/orders/"+id, `{"name":"Patched","price":null}`, nil)
	assertStatus(t, resp, 200)

	obj := decodeObject(t, patched)
	if obj["name"] != "Patched" {
		t.Errorf("expected merged name, got %v", obj["name"])
	}
	if _, exists := obj["price"]; exists {
		t.Errorf("expected null price to be removed, got %v", obj["price"])
	}
	if obj["id"] != id {
		t.Errorf("expected primary key immutable %q, got %v", id, obj["id"])
	}
}

func TestServe_Stateful_SchemaDefaultField_Injection(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Defaults API
  version: 1.0.0
paths:
  /orders:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Order"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Order"
components:
  schemas:
    Order:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        status:
          type: string
          default: pending
`
	base, _ := startServer(t, spec)

	resp, body := doJSON(t, "POST", base+"/orders", `{"name":"No Status"}`, nil)
	assertStatus(t, resp, 201)
	if status, _ := decodeObject(t, body)["status"].(string); status != "pending" {
		t.Errorf("expected schema default 'pending' injected, got %v", decodeObject(t, body)["status"])
	}
}

func TestServe_Stateful_Pagination_XTotalCountHeader(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	_, body := doRequest(t, "GET", base+"/orders", nil, nil)
	total := len(decodeArray(t, body))
	if total < 3 {
		t.Fatalf("expected pre-seeded records, got %d", total)
	}

	resp, paged := doRequest(t, "GET", base+"/orders?page=1&limit=2", nil, nil)
	assertStatus(t, resp, 200)
	if n := len(decodeArray(t, paged)); n != 2 {
		t.Errorf("expected 2 sliced records, got %d", n)
	}
	if got := resp.Header.Get("X-Total-Count"); got != strconv.Itoa(total) {
		t.Errorf("expected X-Total-Count %d, got %q", total, got)
	}
	if resp.Header.Get("Link") == "" {
		t.Error("expected RFC 8288 Link header")
	}
}

func TestServe_Management_StateSnapshot_ExportImport(t *testing.T) {
	base, _ := startServer(t, fullCrudSpec)

	_, body := doRequest(t, "GET", base+"/orders", nil, nil)
	all := decodeArray(t, body)
	if len(all) == 0 {
		t.Fatal("expected pre-seeded orders")
	}
	id := all[0]["id"].(string)

	resp, exported := doRequest(t, "GET", base+"/__mockctl/state", nil, nil)
	assertStatus(t, resp, 200)

	resp, _ = doRequest(t, "DELETE", base+"/orders/"+id, nil, nil)
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		t.Fatalf("expected delete success, got %d", resp.StatusCode)
	}
	resp, _ = doRequest(t, "GET", base+"/orders/"+id, nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected record deleted, got %d", resp.StatusCode)
	}

	resp, _ = doRequest(t, "POST", base+"/__mockctl/state", bytes.NewReader(exported), map[string]string{"Content-Type": "application/json"})
	assertStatus(t, resp, 200)

	resp, _ = doRequest(t, "GET", base+"/orders/"+id, nil, nil)
	assertStatus(t, resp, 200)
}
