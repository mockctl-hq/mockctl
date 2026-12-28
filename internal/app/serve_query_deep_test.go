//go:build integration

package app

import "testing"

const deepObjectSpec = `
openapi: 3.0.3
info:
  title: Deep Object
  version: 1.0.0
paths:
  /filter:
    get:
      parameters:
        - name: filter
          in: query
          style: deepObject
          explode: true
          schema:
            type: object
            properties:
              user:
                type: object
                properties:
                  name:
                    type: string
              tags:
                type: array
                items:
                  type: string
      responses:
        "200":
          description: OK
`

func TestServe_OpenAPI_DeepObject_ParameterParsing(t *testing.T) {
	base, _ := startServer(t, deepObjectSpec, func(o *ServeOptions) { o.Strict = true })
	resp, _ := doRequest(t, "GET", base+"/filter?filter[user][name]=alice&filter[tags][]=go", nil, nil)
	assertStatus(t, resp, 200)
}

func TestServe_QueryParam_DeepObject_NestedArray_Parsing(t *testing.T) {
	base, _ := startServer(t, deepObjectSpec, func(o *ServeOptions) { o.Strict = true })
	resp, _ := doRequest(t, "GET", base+"/filter?filter[tags][]=urgent&filter[tags][]=bug", nil, nil)
	assertStatus(t, resp, 200)
}
