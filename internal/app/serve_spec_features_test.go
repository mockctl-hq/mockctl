//go:build integration

package app

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestServe_OpenAPI_OperationLevel_VendorExtensions(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Vendor Extensions
  version: 1.0.0
paths:
  /slow:
    get:
      x-mock-delay: 120ms
      x-mock-status: 202
      responses:
        "200":
          description: OK
        "202":
          description: Accepted
`
	base, _ := startServer(t, spec)

	start := time.Now()
	resp, _ := doRequest(t, "GET", base+"/slow", nil, nil)
	elapsed := time.Since(start)

	assertStatus(t, resp, 202)
	if elapsed < 100*time.Millisecond {
		t.Errorf("expected x-mock-delay latency, took %v", elapsed)
	}
}

func TestServe_Route_Specificity_Static_Over_Param_Shadowing_Defense(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Route Specificity
  version: 1.0.0
paths:
  /users/me:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  who:
                    type: string
              example:
                who: static
  /users/{id}:
    get:
      parameters:
        - name: id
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
                  who:
                    type: string
              example:
                who: param
`
	for i := 0; i < 5; i++ {
		base, hs := startServer(t, spec)
		resp, body := doRequest(t, "GET", base+"/users/me", nil, nil)
		assertStatus(t, resp, 200)
		if who, _ := decodeObject(t, body)["who"].(string); who != "static" {
			t.Fatalf("boot %d: /users/me was shadowed by /users/{id} (who=%q)", i, who)
		}
		_ = hs.Shutdown(t.Context())
	}
}

func TestServe_JSON_Large_Integer_Snowflake_Precision_UseNumber(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Snowflake
  version: 1.0.0
paths:
  /entities:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                id:
                  type: integer
      responses:
        "201":
          description: Created
  /entities/{id}:
    get:
      parameters:
        - name: id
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
                  id:
                    type: integer
`
	base, _ := startServer(t, spec)

	const snowflake = "9007199254740993"
	resp, _ := doJSON(t, "POST", base+"/entities", `{"id": `+snowflake+`}`, nil)
	assertStatus(t, resp, 201)

	resp, body := doRequest(t, "GET", base+"/entities/"+snowflake, nil, nil)
	assertStatus(t, resp, 200)
	if !strings.Contains(string(body), snowflake) {
		t.Errorf("expected exact 64-bit integer %s, got %s", snowflake, string(body))
	}
}

func TestServe_FakeGenerator_PropertyLevel_Default_Precedence(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Default Precedence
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
                type: object
                properties:
                  role:
                    type: string
                    default: member
`
	base, _ := startServer(t, spec)

	resp, body := doRequest(t, "GET", base+"/users", nil, nil)
	assertStatus(t, resp, 200)
	if role, _ := decodeObject(t, body)["role"].(string); role != "member" {
		t.Errorf("expected schema default 'member', got %q", role)
	}
}

func TestServe_OpenAPI_String_Pattern_ReverseRegex_MockGeneration(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Reverse Regex
  version: 1.0.0
paths:
  /codes:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  code:
                    type: string
                    pattern: '^[A-Z]{3}-[0-9]{4}$'
`
	base, _ := startServer(t, spec)

	resp, body := doRequest(t, "GET", base+"/codes", nil, nil)
	assertStatus(t, resp, 200)
	code, _ := decodeObject(t, body)["code"].(string)
	if !regexp.MustCompile(`^[A-Z]{3}-[0-9]{4}$`).MatchString(code) {
		t.Errorf("generated code %q does not satisfy declared pattern", code)
	}
}

func TestServe_OpenAPI_Schema_XFaker_Extension_Synthesis(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: XFaker
  version: 1.0.0
paths:
  /contacts:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  phone:
                    type: string
                    x-faker: phone.number
`
	base, _ := startServer(t, spec)

	resp, body := doRequest(t, "GET", base+"/contacts", nil, nil)
	assertStatus(t, resp, 200)
	phone, _ := decodeObject(t, body)["phone"].(string)
	if len(phone) < 7 || !regexp.MustCompile(`[0-9]`).MatchString(phone) {
		t.Errorf("expected realistic phone number from x-faker, got %q", phone)
	}
}
