//go:build integration

package app

import (
	"net/http"
	"testing"
)

func TestServe_BasePath_CLI_Override(t *testing.T) {
	base, _ := startServer(t, simpleOrdersSpec, func(o *ServeOptions) { o.BasePath = "/api/v2" })

	resp, _ := doRequest(t, "GET", base+"/api/v2/orders", nil, nil)
	assertStatus(t, resp, 200)

	resp, _ = doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, resp, http.StatusNotFound)
}

func TestServe_MultiParam_PathSegment_Decomposition(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Composite Segment
  version: 1.0.0
paths:
  /files/{name}.{ext}:
    get:
      parameters:
        - name: name
          in: path
          required: true
          schema:
            type: string
        - name: ext
          in: path
          required: true
          schema:
            type: string
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  name:
                    type: string
                  ext:
                    type: string
              example:
                name: "{{$request.path.name}}"
                ext: "{{$request.path.ext}}"
`
	base, _ := startServer(t, spec)

	resp, body := doRequest(t, "GET", base+"/files/photo.png", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	if obj["name"] != "photo" || obj["ext"] != "png" {
		t.Errorf("expected decomposed name=photo ext=png, got %v", obj)
	}
}
