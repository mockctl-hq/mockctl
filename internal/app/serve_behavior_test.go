//go:build integration

package app

import (
	"net/http"
	"strings"
	"testing"
)

const visibilitySpec = `
openapi: 3.0.3
info:
  title: Visibility API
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
        required: true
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
        "422":
          description: Validation Error
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
          readOnly: true
        name:
          type: string
        password:
          type: string
          writeOnly: true
`

func TestServe_ReadOnly_WriteOnly_SchemaEnforcement(t *testing.T) {
	base, _ := startServer(t, visibilitySpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doRequest(t, "GET", base+"/users", nil, nil)
	assertStatus(t, resp, 200)
	if strings.Contains(string(body), "password") {
		t.Errorf("expected writeOnly password to be stripped from GET response, got %s", string(body))
	}

	resp, _ = doJSON(t, "POST", base+"/users", `{"id":"client-supplied","name":"Alice"}`, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity && resp.StatusCode != http.StatusBadRequest {
		t.Errorf("expected readOnly property rejection (422/400) in strict mode, got %d", resp.StatusCode)
	}
}

func TestServe_MalformedJSON_ByteOffset_Details(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, body := doJSON(t, "POST", base+"/orders", `{"name": "test",}`, nil)
	assertStatus(t, resp, http.StatusBadRequest)
	if !strings.Contains(string(body), "byte offset") {
		t.Errorf("expected byte offset details in malformed JSON error, got %s", string(body))
	}
}

const defaultParamSpec = `
openapi: 3.0.3
info:
  title: Default Param API
  version: 1.0.0
paths:
  /orders:
    get:
      parameters:
        - name: status
          in: query
          schema:
            type: string
            default: active
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Order"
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
        status:
          type: string
`

func TestServe_OpenAPI_DefaultParameterValue_Injection(t *testing.T) {
	base, _ := startServer(t, defaultParamSpec)

	doJSON(t, "POST", base+"/orders", `{"status":"inactive"}`, nil)
	doJSON(t, "POST", base+"/orders", `{"status":"active"}`, nil)

	resp, body := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, resp, 200)
	records := decodeArray(t, body)
	if len(records) == 0 {
		t.Fatal("expected at least the active record")
	}
	for _, rec := range records {
		if rec["status"] != "active" {
			t.Errorf("expected default status=active filter, got record %v", rec)
		}
	}
}

func TestServe_DeepRecursive_WriteOnly_Stripping(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Deep WriteOnly
  version: 1.0.0
paths:
  /accounts:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Account"
components:
  schemas:
    Account:
      type: object
      properties:
        id:
          type: string
        card:
          type: object
          properties:
            number:
              type: string
            cvv:
              type: string
              writeOnly: true
        members:
          type: array
          items:
            type: object
            properties:
              name:
                type: string
              secret:
                type: string
                writeOnly: true
`
	base, _ := startServer(t, spec)

	resp, body := doRequest(t, "GET", base+"/accounts", nil, nil)
	assertStatus(t, resp, 200)
	for _, forbidden := range []string{"cvv", "secret"} {
		if strings.Contains(string(body), forbidden) {
			t.Errorf("expected %q stripped recursively, got %s", forbidden, string(body))
		}
	}
}

func TestServe_SparseFieldsets_FieldProjection(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	_, body := doRequest(t, "GET", base+"/orders", nil, nil)
	all := decodeArray(t, body)
	if len(all) == 0 {
		t.Fatal("expected pre-seeded orders")
	}
	id, _ := all[0]["id"].(string)

	resp, projected := doRequest(t, "GET", base+"/orders/"+id+"?fields=id,name", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, projected)
	if _, ok := obj["id"]; !ok {
		t.Errorf("expected id in projection, got %v", obj)
	}
	if _, ok := obj["name"]; !ok {
		t.Errorf("expected name in projection, got %v", obj)
	}
	if _, ok := obj["price"]; ok {
		t.Errorf("expected price pruned from projection, got %v", obj)
	}
}

const arrayBoundsSpec = `
openapi: 3.0.3
info:
  title: Array Bounds
  version: 1.0.0
paths:
  /batches:
    post:
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              properties:
                items:
                  type: array
                  minItems: 2
                  maxItems: 4
                  uniqueItems: true
                  items:
                    type: string
      responses:
        "201":
          description: Created
`

func TestServe_OpenAPI_ArrayBounds_MinMaxItems_UniqueItems(t *testing.T) {
	base, _ := startServer(t, arrayBoundsSpec, func(o *ServeOptions) { o.Strict = true })

	for _, tc := range []struct {
		name string
		body string
		want int
	}{
		{"too few", `{"items":["a"]}`, http.StatusBadRequest},
		{"duplicates", `{"items":["a","a"]}`, http.StatusBadRequest},
		{"valid", `{"items":["a","b","c"]}`, http.StatusCreated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := doJSON(t, "POST", base+"/batches", tc.body, nil)
			if resp.StatusCode != tc.want {
				t.Errorf("expected %d, got %d: %s", tc.want, resp.StatusCode, string(body))
			}
		})
	}
}
