//go:build integration

package app

import "testing"

const booleanCollectionSpec = `
openapi: 3.0.3
info:
  title: Boolean Flags
  version: 1.0.0
paths:
  /items:
    get:
      parameters:
        - name: active
          in: query
          schema:
            type: boolean
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Item"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Item"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Item"
components:
  schemas:
    Item:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        active:
          type: boolean
`

func TestServe_QueryParam_Boolean_FlagStyle_Presence_Coercion(t *testing.T) {
	base, _ := startServer(t, booleanCollectionSpec, func(o *ServeOptions) { o.Strict = true })

	_, onBody := doJSON(t, "POST", base+"/items", `{"name":"On","active":true}`, nil)
	_, offBody := doJSON(t, "POST", base+"/items", `{"name":"Off","active":false}`, nil)
	onID, _ := decodeObject(t, onBody)["id"].(string)
	offID, _ := decodeObject(t, offBody)["id"].(string)

	resp, body := doRequest(t, "GET", base+"/items?active", nil, nil)
	assertStatus(t, resp, 200)
	ids := map[string]bool{}
	for _, rec := range decodeArray(t, body) {
		ids[rec["id"].(string)] = rec["active"] == true
	}
	if !ids[onID] {
		t.Errorf("expected ?active to coerce to true and include %q", onID)
	}

	resp, body = doRequest(t, "GET", base+"/items?active=false", nil, nil)
	assertStatus(t, resp, 200)
	offFound := false
	for _, rec := range decodeArray(t, body) {
		if rec["id"] == onID {
			t.Errorf("active=true record leaked into ?active=false result")
		}
		if rec["id"] == offID {
			offFound = true
		}
	}
	if !offFound {
		t.Errorf("expected ?active=false to include %q", offID)
	}
}

func TestServe_QueryParam_SingularToArray_AutoWrapping(t *testing.T) {
	base, _ := startServer(t, collectionItemsSpec, func(o *ServeOptions) { o.Strict = true })

	_, body := doJSON(t, "POST", base+"/items", `{"tags":["urgent","bug"]}`, nil)
	id, _ := decodeObject(t, body)["id"].(string)

	resp, body := doRequest(t, "GET", base+"/items?tags=urgent", nil, nil)
	assertStatus(t, resp, 200)
	found := false
	for _, rec := range decodeArray(t, body) {
		if rec["id"] == id {
			found = true
		}
	}
	if !found {
		t.Errorf("expected singular ?tags=urgent to match array element, got %s", string(body))
	}
}
