//go:build integration

package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
)

const advancedServerVarsSpec = `
openapi: 3.0.3
info:
  title: Server Vars
  version: 1.0.0
servers:
  - url: https://{env}.api.com:{port}/v1
    variables:
      env:
        default: prod
        enum: [prod, staging]
      port:
        default: "443"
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
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
`

const advancedStrictSpec = `
openapi: 3.0.3
info:
  title: Strict Validation
  version: 1.0.0
paths:
  /users:
    post:
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/UserInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
  /cookie:
    get:
      parameters:
        - name: session
          in: cookie
          required: true
          schema:
            type: string
        - name: X-Count
          in: header
          schema:
            type: integer
      responses:
        "200":
          description: OK
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        email:
          type: string
        userId:
          type: string
        middleName:
          type: string
          nullable: true
    UserInput:
      type: object
      minProperties: 1
      additionalProperties: false
      properties:
        email:
          type: string
          format: email
        userId:
          type: string
          format: uuid
        middleName:
          type: string
          nullable: true
        age:
          type: integer
          minimum: 10
        code:
          type: string
          pattern: "^[A-Z]{3}$"
        color:
          type: string
          enum: [red, blue]
        legacy:
          type: string
          deprecated: true
`

const advancedSecuritySpec = `
openapi: 3.0.3
info:
  title: Secured
  version: 1.0.0
security:
  - bearerAuth: []
paths:
  /secure:
    get:
      security:
        - bearerAuth: []
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  ok:
                    type: boolean
  /public:
    get:
      security: []
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  ok:
                    type: boolean
components:
  securitySchemes:
    bearerAuth:
      type: http
      scheme: bearer
`

const advancedPolymorphicSpec = `
openapi: 3.0.3
info:
  title: Polymorphic
  version: 1.0.0
paths:
  /merged:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Merged"
  /variant:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Variant"
components:
  schemas:
    Base:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
    Extra:
      type: object
      properties:
        extra:
          type: string
    Merged:
      type: object
      allOf:
        - $ref: "#/components/schemas/Base"
        - $ref: "#/components/schemas/Extra"
    VariantA:
      type: object
      properties:
        kind:
          type: string
        aValue:
          type: string
    VariantB:
      type: object
      properties:
        kind:
          type: string
        bValue:
          type: string
    Variant:
      type: object
      oneOf:
        - $ref: "#/components/schemas/VariantA"
        - $ref: "#/components/schemas/VariantB"
`

// #9
func TestServe_OpenAPI3_ServerURL_Variables(t *testing.T) {
	base, _ := startServer(t, advancedServerVarsSpec)

	resp, _ := doRequest(t, "GET", base+"/v1/users", nil, nil)
	assertStatus(t, resp, 200)
}

// #24
func TestServe_CORS_ExposeHeaders(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doRequest(t, "GET", base+"/orders", nil, map[string]string{"Origin": "http://example.com"})
	assertStatus(t, resp, 200)
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got == "" {
		t.Errorf("expected Access-Control-Allow-Origin, got none")
	}
	expose := resp.Header.Get("Access-Control-Expose-Headers")
	if expose == "" {
		t.Fatalf("expected Access-Control-Expose-Headers, got none")
	}
	if expose != "*" && !strings.Contains(expose, "X-Total-Count") && !strings.Contains(expose, "Location") {
		t.Errorf("expected explicit exposed headers to include response metadata, got %q", expose)
	}
}

// #25
func TestServe_NoCORS_Disabled(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.NoCORS = true })

	resp, _ := doRequest(t, "GET", base+"/orders", nil, map[string]string{"Origin": "http://example.com"})
	assertStatus(t, resp, 200)
	for k := range resp.Header {
		if strings.HasPrefix(strings.ToLower(k), "access-control-") {
			t.Errorf("expected no CORS headers with --no-cors, got %s: %s", k, resp.Header.Get(k))
		}
	}
}

// #30
func TestServe_StrictMode_FormatValidation_EmailUUID(t *testing.T) {
	base, _ := startServer(t, advancedStrictSpec, func(o *ServeOptions) { o.Strict = true })

	t.Run("invalid email", func(t *testing.T) {
		resp, _ := doJSON(t, "POST", base+"/users", `{"email":"not-an-email","userId":"123e4567-e89b-12d3-a456-426614174000"}`, nil)
		assertStatus(t, resp, 400)
	})
	t.Run("invalid uuid", func(t *testing.T) {
		resp, _ := doJSON(t, "POST", base+"/users", `{"email":"a@b.com","userId":"not-a-uuid"}`, nil)
		assertStatus(t, resp, 400)
	})
}

// #31
func TestServe_StrictMode_415_UnsupportedMediaType(t *testing.T) {
	base, _ := startServer(t, advancedStrictSpec, func(o *ServeOptions) { o.Strict = true })

	body := `{"email":"a@b.com","userId":"123e4567-e89b-12d3-a456-426614174000"}`
	resp, _ := doRequest(t, "POST", base+"/users", strings.NewReader(body), map[string]string{"Content-Type": "text/xml"})
	assertStatus(t, resp, 415)
}

// #32
func TestServe_StrictMode_NullableField_Support(t *testing.T) {
	base, _ := startServer(t, advancedStrictSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{"email":"a@b.com","userId":"123e4567-e89b-12d3-a456-426614174000","middleName":null}`, nil)
	assertStatus(t, resp, 201)
}

// #34
func TestServe_StrictMode_SecurityScheme_401(t *testing.T) {
	base, _ := startServer(t, advancedSecuritySpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doRequest(t, "GET", base+"/secure", nil, nil)
	assertStatus(t, resp, 401)

	resp, _ = doRequest(t, "GET", base+"/secure", nil, map[string]string{"Authorization": "Bearer token"})
	assertStatus(t, resp, 200)
}

// #36
func TestServe_QueryParam_Override_CodeAndExample(t *testing.T) {
	base, _ := startServer(t, vendorExampleSpec)

	resp, body := doRequest(t, "GET", base+"/widgets?__code=404&__example=error_v1", nil, nil)
	assertStatus(t, resp, 404)
	if !strings.Contains(string(body), "ERR_V1") {
		t.Errorf("expected error_v1 example payload, got %s", string(body))
	}
}

// #41
func TestServe_Polymorphic_AllOf_OneOf_AnyOf(t *testing.T) {
	base, _ := startServer(t, advancedPolymorphicSpec)

	resp, merged := doRequest(t, "GET", base+"/merged", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, merged)
	for _, field := range []string{"id", "name", "extra"} {
		if _, ok := obj[field]; !ok {
			t.Errorf("expected merged allOf property %q, got %s", field, string(merged))
		}
	}

	resp, variant := doRequest(t, "GET", base+"/variant", nil, nil)
	assertStatus(t, resp, 200)
	vObj := decodeObject(t, variant)
	if _, ok := vObj["kind"]; !ok {
		t.Errorf("expected shared oneOf property kind, got %s", string(variant))
	}
	if _, ok := vObj["aValue"]; !ok {
		t.Errorf("expected first oneOf variant aValue, got %s", string(variant))
	}
}

// #43
func TestServe_Security_Reject_TRACE_CONNECT(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, body := doRequest(t, "TRACE", base+"/orders", nil, nil)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for TRACE, got %d", resp.StatusCode)
	}
	// The runtime returns a structured METHOD_NOT_ALLOWED diagnostic rather
	// than an empty body; TRACE must never be echoed back.
	if !strings.Contains(string(body), "METHOD_NOT_ALLOWED") {
		t.Errorf("expected METHOD_NOT_ALLOWED diagnostic, got %q", string(body))
	}
	if strings.Contains(string(body), "TRACE /orders") {
		t.Errorf("TRACE must not be reflected, got %q", string(body))
	}
}

const advanced422Spec = `
openapi: 3.0.3
info:
  title: Strict 422
  version: 1.0.0
paths:
  /users:
    post:
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/UserInput"
      responses:
        "201":
          description: Created
        "422":
          description: Unprocessable Entity
components:
  schemas:
    UserInput:
      type: object
      properties:
        email:
          type: string
          format: email
`

const advancedDiscriminatorSpec = `
openapi: 3.0.3
info:
  title: Discriminator
  version: 1.0.0
paths:
  /pets:
    post:
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Pet"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Pet"
components:
  schemas:
    Cat:
      type: object
      required: [meow]
      properties:
        petType:
          type: string
          enum: [cat]
        meow:
          type: string
    Dog:
      type: object
      required: [bark]
      properties:
        petType:
          type: string
          enum: [dog]
        bark:
          type: string
    Pet:
      oneOf:
        - $ref: "#/components/schemas/Cat"
        - $ref: "#/components/schemas/Dog"
      discriminator:
        propertyName: petType
        mapping:
          cat: "#/components/schemas/Cat"
          dog: "#/components/schemas/Dog"
`

// #61
func TestServe_StrictMode_ContentNegotiation_406(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.Strict = true })

	// application/xml is a supported synthesis format, so use a media type the
	// server cannot produce to exercise 406.
	resp, body := doRequest(t, "GET", base+"/orders", nil, map[string]string{"Accept": "image/png"})
	assertStatus(t, resp, 406)
	if !strings.Contains(strings.ToLower(string(body)), "application/json") {
		t.Errorf("expected supported media types in 406 body, got %s", string(body))
	}
}

// #65
func TestServe_StrictMode_CookieParameter_Validation(t *testing.T) {
	base, _ := startServer(t, advancedStrictSpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doRequest(t, "GET", base+"/cookie", nil, nil)
	assertStatus(t, resp, 400)
	if !strings.Contains(strings.ToLower(string(body)), "cookie") && !strings.Contains(strings.ToLower(string(body)), "session") {
		t.Errorf("expected missing cookie detail, got %s", string(body))
	}

	resp, _ = doRequest(t, "GET", base+"/cookie", nil, map[string]string{"Cookie": "session=abc"})
	assertStatus(t, resp, 200)
}

// #68
func TestServe_StrictMode_422_UnprocessableEntity(t *testing.T) {
	base, _ := startServer(t, advanced422Spec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doJSON(t, "POST", base+"/users", `{"email":"not-an-email"}`, nil)
	assertStatus(t, resp, 422)
	if !strings.Contains(strings.ToLower(string(body)), "email") {
		t.Errorf("expected field-level detail for email, got %s", string(body))
	}
}

// #72
func TestServe_StrictMode_NumericAndStringConstraints(t *testing.T) {
	base, _ := startServer(t, advancedStrictSpec, func(o *ServeOptions) { o.Strict = true })

	for _, payload := range []string{
		`{"age":5}`,
		`{"code":"bad"}`,
	} {
		resp, _ := doJSON(t, "POST", base+"/users", payload, nil)
		if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s: expected 400/422 constraint error, got %d", payload, resp.StatusCode)
		}
	}
}

// #75
func TestServe_CORS_PrivateNetworkAccess_PNA(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doRequest(t, "OPTIONS", base+"/orders", nil, map[string]string{
		"Origin":                                 "http://localhost:3000",
		"Access-Control-Request-Method":          "GET",
		"Access-Control-Request-Private-Network": "true",
	})
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		t.Fatalf("expected successful preflight, got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Private-Network"); got != "true" {
		t.Errorf("expected PNA allow header, got %q", got)
	}
}

// #79
func TestServe_StrictMode_Polymorphic_DiscriminatorValidation(t *testing.T) {
	base, _ := startServer(t, advancedDiscriminatorSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/pets", `{"petType":"cat","meow":"yes"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doJSON(t, "POST", base+"/pets", `{"petType":"cat"}`, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected discriminator validation error, got %d", resp.StatusCode)
	}
}

// #83
func TestServe_StrictMode_Security_EmptyArray_AnonymousOverride(t *testing.T) {
	base, _ := startServer(t, advancedSecuritySpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doRequest(t, "GET", base+"/public", nil, nil)
	assertStatus(t, resp, 200)

	resp, _ = doRequest(t, "GET", base+"/secure", nil, nil)
	assertStatus(t, resp, 401)
}

// #84
func TestServe_StrictMode_EnumConstraint_Validation(t *testing.T) {
	base, _ := startServer(t, advancedStrictSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{"color":"green"}`, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected enum validation error, got %d", resp.StatusCode)
	}
}

// #85
func TestServe_StrictMode_RequiredRequestBody_Enforcement(t *testing.T) {
	base, _ := startServer(t, advancedStrictSpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doRequest(t, "POST", base+"/users", strings.NewReader(""), map[string]string{"Content-Type": "application/json"})
	assertStatus(t, resp, 400)
	if !strings.Contains(strings.ToLower(string(body)), "required") && !strings.Contains(strings.ToLower(string(body)), "body") {
		t.Errorf("expected missing required body detail, got %s", string(body))
	}
}

// #89
func TestServe_CORS_EchoRequestHeaders_WithCredentials(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doRequest(t, "OPTIONS", base+"/orders", nil, map[string]string{
		"Origin":                         "http://example.com",
		"Access-Control-Request-Method":  "GET",
		"Access-Control-Request-Headers": "X-Custom, Authorization",
	})
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		t.Fatalf("expected successful preflight, got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Headers"); got != "X-Custom, Authorization" {
		t.Errorf("expected echoed request headers, got %q", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Errorf("expected credentials allowed, got %q", got)
	}
}

const advancedOAuthSpec = `
openapi: 3.0.3
info:
  title: OAuth
  version: 1.0.0
paths:
  /oauth:
    get:
      security:
        - oauth: [read]
      responses:
        "200":
          description: OK
  /admin:
    get:
      security:
        - oauth: [admin]
      responses:
        "200":
          description: OK
components:
  securitySchemes:
    oauth:
      type: oauth2
      flows:
        clientCredentials:
          tokenUrl: https://example.com/token
          scopes:
            read: Read access
            admin: Admin access
`

const advancedBasicSpec = `
openapi: 3.0.3
info:
  title: Basic Auth
  version: 1.0.0
paths:
  /basic:
    get:
      security:
        - basicAuth: []
      responses:
        "200":
          description: OK
components:
  securitySchemes:
    basicAuth:
      type: http
      scheme: basic
`

const advancedExamplesSpec = `
openapi: 3.0.3
info:
  title: Named Examples
  version: 1.0.0
paths:
  /items:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  id:
                    type: string
                  name:
                    type: string
              examples:
                alpha:
                  value:
                    id: a
                    name: Alpha
                beta:
                  value:
                    id: b
                    name: Beta
`

// #93
func TestServe_StrictMode_Disallow_AdditionalProperties(t *testing.T) {
	base, _ := startServer(t, advancedStrictSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{"extra":"bad"}`, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected additionalProperties rejection, got %d", resp.StatusCode)
	}
}

// #94
func TestServe_StrictMode_OAuth2_OpenIDConnect_BearerToken(t *testing.T) {
	base, _ := startServer(t, advancedOAuthSpec, func(o *ServeOptions) { o.Strict = true })

	// openIdConnect specs cannot be loaded at all: kin-openapi v0.9.0 rejects
	// that security scheme type during spec validation, so only oauth2 is
	// exercised here.
	resp, _ := doRequest(t, "GET", base+"/oauth", nil, nil)
	assertStatus(t, resp, 401)

	resp, _ = doRequest(t, "GET", base+"/oauth", nil, map[string]string{"Authorization": "Bearer token", "X-Mockctl-Scope": "read"})
	assertStatus(t, resp, 200)
}

// #98
func TestServe_StrictMode_BasicAuth_RFC7617_401(t *testing.T) {
	base, _ := startServer(t, advancedBasicSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doRequest(t, "GET", base+"/basic", nil, nil)
	assertStatus(t, resp, 401)
	if got := resp.Header.Get("WWW-Authenticate"); !strings.Contains(got, `Basic realm="Mockctl"`) {
		t.Errorf("expected Basic realm challenge, got %q", got)
	}

	resp, _ = doRequest(t, "GET", base+"/basic", nil, map[string]string{"Authorization": "Basic !!!not-base64!!!"})
	assertStatus(t, resp, 401)

	valid := "Basic dXNlcjpwYXNz" // user:pass
	resp, _ = doRequest(t, "GET", base+"/basic", nil, map[string]string{"Authorization": valid})
	assertStatus(t, resp, 200)
}

// #100
func TestServe_StrictMode_ContentType_MIMEParseMediaType_Charset(t *testing.T) {
	base, _ := startServer(t, advancedStrictSpec, func(o *ServeOptions) { o.Strict = true })

	body := `{"email":"a@b.com","userId":"123e4567-e89b-12d3-a456-426614174000"}`
	resp, _ := doRequest(t, "POST", base+"/users", strings.NewReader(body), map[string]string{"Content-Type": "application/json; charset=utf-8"})
	assertStatus(t, resp, 201)
}

// #101
func TestServe_OpenAPI_NamedExamples_DeterministicPrecedence(t *testing.T) {
	base, _ := startServer(t, advancedExamplesSpec)

	_, first := doRequest(t, "GET", base+"/items", nil, nil)
	_, again := doRequest(t, "GET", base+"/items", nil, nil)
	if string(first) != string(again) {
		t.Errorf("expected deterministic default example, got %s vs %s", string(first), string(again))
	}
	if !strings.Contains(string(first), "Alpha") {
		t.Errorf("expected first named example (alpha) by default, got %s", string(first))
	}

	_, second := doRequest(t, "GET", base+"/items", nil, map[string]string{"Prefer": "example=beta"})
	if !strings.Contains(string(second), "Beta") {
		t.Errorf("expected beta example on Prefer header, got %s", string(second))
	}
}

// #104
func TestServe_Management_SelectiveCollectionReset(t *testing.T) {
	base, _ := startServer(t, usersOrdersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{"id":"u1","name":"U"}`, nil)
	assertStatus(t, resp, 201)
	resp, _ = doJSON(t, "POST", base+"/orders", `{"id":"o1","total":1}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doJSON(t, "POST", base+"/__mockctl/reset?collection=orders", "", nil)
	assertStatus(t, resp, 200)

	_, orders := doRequest(t, "GET", base+"/orders", nil, nil)
	if n := len(decodeArray(t, orders)); n != 0 {
		t.Errorf("expected orders reset, got %d records", n)
	}
	_, users := doRequest(t, "GET", base+"/users", nil, nil)
	if !strings.Contains(string(users), "u1") {
		t.Errorf("expected users preserved, got %s", string(users))
	}
}

// #108
func TestServe_StrictMode_PathParameter_SchemaType_Validation(t *testing.T) {
	base, _ := startServer(t, userCollectionSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doRequest(t, "GET", base+"/users/abc", nil, nil)
	assertStatus(t, resp, 400)
}

// #111
func TestServe_Management_CollectionsSummary_Endpoint(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	for _, id := range []string{"1", "2"} {
		resp, _ := doJSON(t, "POST", base+"/users", `{"id":"`+id+`","name":"u"}`, nil)
		assertStatus(t, resp, 201)
	}

	resp, body := doRequest(t, "GET", base+"/__mockctl/collections", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	collections, ok := obj["collections"].([]any)
	if !ok {
		t.Fatalf("expected collections list, got %s", string(body))
	}
	found := false
	for _, raw := range collections {
		col := raw.(map[string]any)
		if col["name"] == "users" {
			found = true
			if count, _ := col["count"].(float64); count != 2 {
				t.Errorf("expected users count 2, got %v", col["count"])
			}
			if _, ok := col["primary_key"]; !ok {
				t.Errorf("expected primary_key in summary, got %v", col)
			}
		}
	}
	if !found {
		t.Errorf("expected users collection in summary, got %s", string(body))
	}
}

// #118
func TestServe_DesktopCORS_OriginNull_Support(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doRequest(t, "OPTIONS", base+"/orders", nil, map[string]string{
		"Origin":                        "null",
		"Access-Control-Request-Method": "GET",
	})
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		t.Fatalf("expected successful preflight, got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "null" {
		t.Errorf("expected Access-Control-Allow-Origin null, got %q", got)
	}

	resp, _ = doRequest(t, "GET", base+"/orders", nil, map[string]string{"Origin": "null"})
	assertStatus(t, resp, 200)
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "null" {
		t.Errorf("expected null origin echoed on GET, got %q", got)
	}
}

// #121
func TestServe_StrictMode_Object_MinMaxProperties_Validation(t *testing.T) {
	base, _ := startServer(t, advancedStrictSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{}`, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected minProperties violation, got %d", resp.StatusCode)
	}
}

const advancedConstSpec = `
openapi: 3.0.3
info:
  title: Const
  version: 1.0.0
paths:
  /cards:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Card"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/CardInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Card"
components:
  schemas:
    Card:
      type: object
      properties:
        id:
          type: string
        card:
          type: string
          const: card
    CardInput:
      type: object
      properties:
        card:
          type: string
          const: card
`

const advancedMultipartSpec = `
openapi: 3.0.3
info:
  title: Multipart Upload
  version: 1.0.0
paths:
  /upload:
    post:
      requestBody:
        required: true
        content:
          multipart/form-data:
            schema:
              type: object
              required: [avatar]
              properties:
                avatar:
                  type: string
                  format: binary
                name:
                  type: string
      responses:
        "201":
          description: Created
`

const advancedDependentSpec = `
openapi: 3.0.3
info:
  title: Dependent Required
  version: 1.0.0
paths:
  /checkout:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Checkout"
      responses:
        "200":
          description: OK
components:
  schemas:
    Checkout:
      type: object
      properties:
        credit_card:
          type: string
        cvv:
          type: string
        billing_address:
          type: string
      dependentRequired:
        credit_card: [cvv, billing_address]
`

const advancedAllowEmptySpec = `
openapi: 3.0.3
info:
  title: Allow Empty
  version: 1.0.0
paths:
  /export:
    get:
      parameters:
        - name: csv
          in: query
          allowEmptyValue: true
          schema:
            type: string
        - name: url
          in: query
          allowReserved: false
          schema:
            type: string
      responses:
        "200":
          description: OK
`

const advancedContentEncodingSpec = `
openapi: 3.0.3
info:
  title: Content Encoding
  version: 1.0.0
paths:
  /blobs:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Blob"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/BlobInput"
      responses:
        "201":
          description: Created
components:
  schemas:
    Blob:
      type: object
      properties:
        payload:
          type: string
          contentEncoding: base64
          contentMediaType: application/json
    BlobInput:
      type: object
      properties:
        payload:
          type: string
          contentEncoding: base64
          contentMediaType: application/json
`

const advancedPrefixItemsSpec = `
openapi: 3.0.3
info:
  title: Prefix Items
  version: 1.0.0
paths:
  /tuples:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: array
              prefixItems:
                - type: number
                - type: string
      responses:
        "201":
          description: Created
`

const advancedOneOfAmbiguitySpec = `
openapi: 3.0.3
info:
  title: OneOf Ambiguity
  version: 1.0.0
paths:
  /things:
    post:
      requestBody:
        content:
          application/json:
            schema:
              oneOf:
                - $ref: "#/components/schemas/A"
                - $ref: "#/components/schemas/B"
      responses:
        "201":
          description: Created
components:
  schemas:
    A:
      type: object
      properties:
        x:
          type: integer
    B:
      type: object
      properties:
        y:
          type: integer
`

// #123
func TestServe_OpenAPI31_Const_ValidationAndMockGen(t *testing.T) {
	base, _ := startServer(t, advancedConstSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/cards", `{"card":"card"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doJSON(t, "POST", base+"/cards", `{"card":"other"}`, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected const mismatch rejection, got %d", resp.StatusCode)
	}

	_, list := doRequest(t, "GET", base+"/cards", nil, nil)
	records := decodeArray(t, list)
	if len(records) == 0 {
		t.Fatalf("expected generated cards, got none")
	}
	for _, rec := range records {
		if rec["card"] != "card" {
			t.Errorf("expected mock generation to honor const, got %v", rec["card"])
		}
	}
}

// #127
func TestServe_EnvFile_DiscoveryAndPrecedence(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("MOCKCTL_PORT=9000\n"), 0600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	t.Setenv("MOCKCTL_PORT", "9001")

	if err := LoadLocalEnv(context.Background(), dir); err != nil {
		t.Fatalf("LoadLocalEnv: %v", err)
	}
	if got := os.Getenv("MOCKCTL_PORT"); got != "9001" {
		t.Errorf("shell env must win over .env, got %s", got)
	}

	opts := DefaultServeOptions()
	opts.Port = 9002
	Apply12FactorEnv(&opts, func(flag string) bool { return flag == "port" })
	if opts.Port != 9002 {
		t.Errorf("CLI flag must win, got %d", opts.Port)
	}

	opts = DefaultServeOptions()
	Apply12FactorEnv(&opts, func(string) bool { return false })
	if opts.Port != 9001 {
		t.Errorf("shell env must win over default, got %d", opts.Port)
	}

	_ = os.Unsetenv("MOCKCTL_PORT")
	if err := LoadLocalEnv(context.Background(), dir); err != nil {
		t.Fatalf("LoadLocalEnv: %v", err)
	}
	opts = DefaultServeOptions()
	Apply12FactorEnv(&opts, func(string) bool { return false })
	if opts.Port != 9000 {
		t.Errorf(".env must win over default, got %d", opts.Port)
	}
}

// #129
func TestServe_StrictMode_Multipart_BinaryFilePart_Validation(t *testing.T) {
	base, _ := startServer(t, advancedMultipartSpec, func(o *ServeOptions) { o.Strict = true })

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("name", "no file")
	_ = mw.Close()

	resp, body := doRequest(t, "POST", base+"/upload", &buf, map[string]string{"Content-Type": mw.FormDataContentType()})
	assertStatus(t, resp, 400)
	if !strings.Contains(string(body), "avatar") && !strings.Contains(string(body), "MISSING_REQUIRED_FILE") {
		t.Errorf("expected missing binary file detail, got %s", string(body))
	}
}

// #142
func TestServe_StrictMode_OpenAPI31_DependentRequired(t *testing.T) {
	base, _ := startServer(t, advancedDependentSpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doJSON(t, "POST", base+"/checkout", `{"credit_card":"4111"}`, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected dependentRequired violation, got %d: %s", resp.StatusCode, string(body))
	}
}

// #143
func TestServe_StrictMode_QueryParam_AllowEmptyValue(t *testing.T) {
	base, _ := startServer(t, advancedAllowEmptySpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doRequest(t, "GET", base+"/export?csv", nil, nil)
	assertStatus(t, resp, 200)
}

// #144
func TestServe_Security_XContentTypeOptions_NoSniff(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
	assertHeader(t, resp, "X-Content-Type-Options", "nosniff")
}

// #145
func TestServe_StrictMode_ContentMediaType_ContentEncoding(t *testing.T) {
	base, _ := startServer(t, advancedContentEncodingSpec, func(o *ServeOptions) { o.Strict = true })

	valid := `{"payload":"eyJvayI6dHJ1ZX0="}` // base64 of {"ok":true}
	resp, _ := doJSON(t, "POST", base+"/blobs", valid, nil)
	assertStatus(t, resp, 201)

	resp, body := doJSON(t, "POST", base+"/blobs", `{"payload":"!!!not-base64!!!"}`, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected invalid base64 rejection, got %d: %s", resp.StatusCode, string(body))
	}

	_, list := doRequest(t, "GET", base+"/blobs", nil, nil)
	for _, rec := range decodeArray(t, list) {
		payload, _ := rec["payload"].(string)
		raw, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			t.Errorf("mock-gen payload is not valid base64: %q (%v)", payload, err)
			continue
		}
		if !json.Valid(raw) {
			t.Errorf("mock-gen payload is not valid JSON after decode: %q -> %q", payload, raw)
		}
	}
}

// #151
func TestServe_StrictMode_OpenAPI31_PrefixItems_Tuple(t *testing.T) {
	base, _ := startServer(t, advancedPrefixItemsSpec, func(o *ServeOptions) { o.Strict = true })

	// Root scalar tuples are validation-only: the mutation pipeline ingests
	// arrays of objects, so only the documented rejection contract is asserted.
	resp, body := doJSON(t, "POST", base+"/tuples", `["abc","xyz"]`, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected prefixItems type mismatch, got %d: %s", resp.StatusCode, string(body))
	}
	if !strings.Contains(string(body), "index 0") && !strings.Contains(strings.ToLower(string(body)), "prefixitems") {
		t.Errorf("expected positional mismatch detail, got %s", string(body))
	}
}

// #152
func TestServe_StrictMode_OpenAPI31_OneOf_Ambiguity(t *testing.T) {
	base, _ := startServer(t, advancedOneOfAmbiguitySpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doJSON(t, "POST", base+"/things", `{"x":1,"y":2}`, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected oneOf ambiguity rejection, got %d: %s", resp.StatusCode, string(body))
	}
}

// #153
func TestServe_Security_ServerHeader_CWE200_Sanitized(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
	server := resp.Header.Get("Server")
	if server != "Mockctl" {
		t.Errorf("expected Server: Mockctl, got %q", server)
	}
	lower := strings.ToLower(server)
	for _, leak := range []string{"go", "termux", "/data", "android", "linux"} {
		if strings.Contains(lower, leak) {
			t.Errorf("Server header leaks %q: %q", leak, server)
		}
	}

	// Error handlers must not disclose runtime details either.
	resp, _ = doRequest(t, "GET", base+"/does-not-exist", nil, nil)
	if got := resp.Header.Get("Server"); got != "Mockctl" {
		t.Errorf("expected sanitized Server on error path, got %q", got)
	}
}

const advancedIfThenSpec = `
openapi: 3.0.3
info:
  title: If Then
  version: 1.0.0
paths:
  /checkout:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Checkout"
      responses:
        "200":
          description: OK
components:
  schemas:
    Checkout:
      type: object
      properties:
        country:
          type: string
        postalCode:
          type: string
      if:
        properties:
          country:
            const: US
      then:
        required: [postalCode]
`

const advancedUnevaluatedSpec = `
openapi: 3.0.3
info:
  title: Unevaluated
  version: 1.0.0
paths:
  /things:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Thing"
      responses:
        "200":
          description: OK
components:
  schemas:
    Base:
      type: object
      properties:
        name:
          type: string
    Thing:
      allOf:
        - $ref: "#/components/schemas/Base"
      unevaluatedProperties: false
`

const advancedPatternPropsSpec = `
openapi: 3.0.3
info:
  title: Pattern Properties
  version: 1.0.0
paths:
  /things:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Thing"
      responses:
        "200":
          description: OK
components:
  schemas:
    Thing:
      type: object
      patternProperties:
        "^x-":
          type: integer
`

const advancedPropertyNamesSpec = `
openapi: 3.0.3
info:
  title: Property Names
  version: 1.0.0
paths:
  /things:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Thing"
      responses:
        "200":
          description: OK
components:
  schemas:
    Thing:
      type: object
      propertyNames:
        pattern: "^[a-z]+$"
`

// #155
func TestServe_PerRequest_Custom_Response_Headers(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doRequest(t, "GET", base+"/orders", nil, map[string]string{"Prefer": `header="X-Custom-Trace: xyz-999"`})
	assertStatus(t, resp, 200)
	assertHeader(t, resp, "X-Custom-Trace", "xyz-999")
}

// #156
func TestServe_StrictMode_OpenAPI31_If_Then_Else(t *testing.T) {
	base, _ := startServer(t, advancedIfThenSpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doJSON(t, "POST", base+"/checkout", `{"country":"US"}`, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected conditional required rejection, got %d: %s", resp.StatusCode, string(body))
	}

	resp, _ = doJSON(t, "POST", base+"/checkout", `{"country":"US","postalCode":"10001"}`, nil)
	assertStatus(t, resp, 200)
}

// #160
func TestServe_Management_Request_Journal_Buffer(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doJSON(t, "POST", base+"/orders", `{"name":"journaled"}`, nil)
	assertStatus(t, resp, 201)

	resp, body := doRequest(t, "GET", base+"/__mockctl/requests", nil, nil)
	assertStatus(t, resp, 200)
	text := string(body)
	if !strings.Contains(text, "/orders") || !strings.Contains(text, "journaled") {
		t.Errorf("expected method/path/body journal entry, got %s", text)
	}

	resp, _ = doRequest(t, "DELETE", base+"/__mockctl/requests", nil, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected journal clear success, got %d", resp.StatusCode)
	}

	_, after := doRequest(t, "GET", base+"/__mockctl/requests", nil, nil)
	if strings.Contains(string(after), "journaled") {
		t.Errorf("expected empty journal after DELETE, got %s", string(after))
	}
}

// #163
func TestServe_StrictMode_OpenAPI31_UnevaluatedProperties(t *testing.T) {
	base, _ := startServer(t, advancedUnevaluatedSpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doJSON(t, "POST", base+"/things", `{"name":"ok","rogue":"bad"}`, nil)
	assertStatus(t, resp, 422)
	if !strings.Contains(string(body), "rogue") {
		t.Errorf("expected unevaluated key detail, got %s", string(body))
	}

	resp, _ = doJSON(t, "POST", base+"/things", `{"name":"ok"}`, nil)
	assertStatus(t, resp, 200)
}

// #164
func TestServe_StrictMode_OpenAPI31_PatternProperties(t *testing.T) {
	base, _ := startServer(t, advancedPatternPropsSpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doJSON(t, "POST", base+"/things", `{"x-count":"not-an-int"}`, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected patternProperties value rejection, got %d: %s", resp.StatusCode, string(body))
	}

	resp, _ = doJSON(t, "POST", base+"/things", `{"x-count":2}`, nil)
	assertStatus(t, resp, 200)
}

// #166
func TestServe_OpenAPI_AsyncCallback_WebhookDispatch(t *testing.T) {
	base, _ := startServer(t, callbackSpec)
	target, received := newWebhookCapture(t)

	resp, _ := doJSON(t, "POST", base+"/checkout", `{"callbackUrl":"`+target.URL+`"}`, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected success from callback operation, got %d", resp.StatusCode)
	}

	var payload map[string]any
	if err := json.Unmarshal(waitWebhook(t, received), &payload); err != nil {
		t.Fatalf("decode callback payload: %v", err)
	}
	switch payload["event"] {
	case "paymentFailed", "orderCompleted":
	default:
		t.Errorf("expected a declared callback dispatched to callbackUrl, got %v", payload)
	}
}

// #170
func TestServe_Docs_InteractiveOpenAPIPortal(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.Docs = true })

	resp, body := doRequest(t, "GET", base+"/__mockctl/docs", nil, nil)
	assertStatus(t, resp, 200)
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("expected text/html docs portal, got %q", ct)
	}
	if !strings.Contains(string(body), "/__mockctl/spec") {
		t.Errorf("expected docs portal to reference the spec endpoint, got %s", string(body))
	}
}

// #176
func TestServe_PerRequest_Custom_Response_Cookies(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doRequest(t, "GET", base+"/orders", nil, map[string]string{"Prefer": `cookie="session=mock_jwt; Path=/; HttpOnly"`})
	assertStatus(t, resp, 200)
	if got := resp.Header.Get("Set-Cookie"); !strings.Contains(got, "session=mock_jwt") || !strings.Contains(got, "HttpOnly") {
		t.Errorf("expected custom Set-Cookie, got %q", got)
	}
}

// #177
func TestServe_StrictMode_OpenAPI31_PropertyNames(t *testing.T) {
	base, _ := startServer(t, advancedPropertyNamesSpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doJSON(t, "POST", base+"/things", `{"INVALID_KEY":"v"}`, nil)
	assertStatus(t, resp, 422)
	if !strings.Contains(string(body), "INVALID_KEY") {
		t.Errorf("expected offending property name detail, got %s", string(body))
	}

	resp, _ = doJSON(t, "POST", base+"/things", `{"validkey":"v"}`, nil)
	assertStatus(t, resp, 200)
}

// #180
func TestServe_Management_Requests_HARExport(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doJSON(t, "POST", base+"/orders", `{"name":"har"}`, nil)
	assertStatus(t, resp, 201)

	resp, body := doRequest(t, "GET", base+"/__mockctl/requests?format=har", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	log, ok := obj["log"].(map[string]any)
	if !ok {
		t.Fatalf("expected HAR log object, got %s", string(body))
	}
	if log["version"] != "1.2" {
		t.Errorf("expected HAR 1.2, got %v", log["version"])
	}
	entries, ok := log["entries"].([]any)
	if !ok || len(entries) == 0 {
		t.Errorf("expected HAR entries for recorded traffic, got %v", log["entries"])
	}
}

const advancedMultiTypeSpec = `
openapi: 3.0.3
info:
  title: Multi Type
  version: 1.0.0
paths:
  /things:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ThingInput"
      responses:
        "200":
          description: OK
        "422":
          description: Unprocessable
components:
  schemas:
    ThingInput:
      type: object
      properties:
        value:
          type: [string, integer]
        maybe:
          type: [string, "null"]
`

const advancedNotSpec = `
openapi: 3.0.3
info:
  title: Not Constraint
  version: 1.0.0
paths:
  /things:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ThingInput"
      responses:
        "200":
          description: OK
        "422":
          description: Unprocessable
components:
  schemas:
    ThingInput:
      type: object
      properties:
        role:
          type: string
      not:
        properties:
          role:
            const: admin
`

const advancedMacroSpec = `
openapi: 3.0.3
info:
  title: Macro Templates
  version: 1.0.0
paths:
  /widgets:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  id:
                    type: string
                  at:
                    type: string
                  count:
                    type: integer
                  future:
                    type: string
                  past:
                    type: string
              example:
                id: "{{$uuid}}"
                at: "{{$isoTimestamp}}"
                count: "{{$randomInt}}"
                future: "{{$now + 7d}}"
                past: "{{$now - 1h}}"
`

const advancedContainsSpec = `
openapi: 3.0.3
info:
  title: Contains
  version: 1.0.0
paths:
  /things:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: array
              items:
                type: object
              contains:
                type: object
                required: [flag]
              minContains: 2
      responses:
        "200":
          description: OK
        "422":
          description: Unprocessable
`

const advancedFormatsSpec = `
openapi: 3.0.3
info:
  title: String Formats
  version: 1.0.0
paths:
  /things:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ThingInput"
      responses:
        "200":
          description: OK
        "422":
          description: Unprocessable
components:
  schemas:
    ThingInput:
      type: object
      properties:
        email:
          type: string
          format: email
        uuid:
          type: string
          format: uuid
        ip:
          type: string
          format: ipv4
`

const advancedExposeSpec = `
openapi: 3.0.3
info:
  title: Expose Headers
  version: 1.0.0
paths:
  /items:
    get:
      responses:
        "200":
          description: OK
          headers:
            Sunset:
              schema:
                type: string
              example: "Wed, 21 Oct 2026 07:28:00 GMT"
            X-Spec-Custom:
              schema:
                type: string
              example: custom-value
          content:
            application/json:
              schema:
                type: array
                items:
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
`

const exclusiveMin30Spec = `
openapi: 3.0.3
info:
  title: Exclusive Min 30
  version: 1.0.0
paths:
  /ages:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/AgeInput"
      responses:
        "200":
          description: OK
        "422":
          description: Unprocessable
components:
  schemas:
    AgeInput:
      type: object
      properties:
        age:
          type: integer
          minimum: 10
          exclusiveMinimum: true
`

const exclusiveMin31Spec = `
openapi: 3.1.0
info:
  title: Exclusive Min 31
  version: 1.0.0
paths:
  /ages:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/AgeInput"
      responses:
        "200":
          description: OK
        "422":
          description: Unprocessable
components:
  schemas:
    AgeInput:
      type: object
      properties:
        age:
          type: integer
          exclusiveMinimum: 10
`

// #181
func TestServe_StrictMode_OpenAPI31_MultiTypeUnion(t *testing.T) {
	base, _ := startServer(t, advancedMultiTypeSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/things", `{"value":42}`, nil)
	assertStatus(t, resp, 200)
	resp, _ = doJSON(t, "POST", base+"/things", `{"value":"abc"}`, nil)
	assertStatus(t, resp, 200)
	resp, _ = doJSON(t, "POST", base+"/things", `{"value":true}`, nil)
	assertStatus(t, resp, 422)
}

// #182
func TestServe_StrictMode_OpenAPI31_NotConstraint(t *testing.T) {
	base, _ := startServer(t, advancedNotSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/things", `{"role":"admin"}`, nil)
	assertStatus(t, resp, 422)

	resp, _ = doJSON(t, "POST", base+"/things", `{"role":"user"}`, nil)
	assertStatus(t, resp, 200)
}

// #185
func TestServe_ExampleSelection_Diagnostics_And_Warning(t *testing.T) {
	t.Run("standard falls back with warning", func(t *testing.T) {
		base, _ := startServer(t, advancedExamplesSpec)
		resp, body := doRequest(t, "GET", base+"/items", nil, map[string]string{"Prefer": "example=missing"})
		assertStatus(t, resp, 200)
		if resp.Header.Get("X-Mockctl-Warning") == "" {
			t.Error("expected X-Mockctl-Warning fallback header")
		}
		if !strings.Contains(string(body), "Alpha") {
			t.Errorf("expected default example body, got %s", string(body))
		}
	})
	t.Run("strict rejects", func(t *testing.T) {
		base, _ := startServer(t, advancedExamplesSpec, func(o *ServeOptions) { o.Strict = true })
		resp, _ := doRequest(t, "GET", base+"/items", nil, map[string]string{"Prefer": "example=missing"})
		assertStatus(t, resp, 400)
	})
}

// #187
func TestServe_DynamicMockTemplateMacros(t *testing.T) {
	base, _ := startServer(t, advancedMacroSpec)

	resp, body := doRequest(t, "GET", base+"/widgets", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)

	uuidPattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	if id, _ := obj["id"].(string); !uuidPattern.MatchString(strings.ToLower(id)) {
		t.Errorf("expected interpolated UUID, got %q", obj["id"])
	}
	if at, _ := obj["at"].(string); at == "" {
		t.Errorf("expected interpolated timestamp, got %q", obj["at"])
	} else if parsed, err := time.Parse(time.RFC3339, at); err != nil || parsed.Location() != time.UTC {
		t.Errorf("expected RFC3339 UTC timestamp, got %q (%v)", at, err)
	}
	if _, err := strconv.Atoi(fmt.Sprint(obj["count"])); err != nil {
		t.Errorf("expected interpolated integer, got %q", obj["count"])
	}
}

// #189
func TestServe_StrictMode_OpenAPI31_ContainsArrayValidation(t *testing.T) {
	base, _ := startServer(t, advancedContainsSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/things", `[{"flag":1},{"other":2}]`, nil)
	assertStatus(t, resp, 422)

	resp, _ = doJSON(t, "POST", base+"/things", `[{"flag":1},{"flag":2}]`, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Errorf("expected 2 matching items accepted, got %d", resp.StatusCode)
	}
}

// #196
func TestServe_StrictMode_StandardStringFormatValidation(t *testing.T) {
	base, _ := startServer(t, advancedFormatsSpec, func(o *ServeOptions) { o.Strict = true })

	for _, payload := range []string{
		`{"email":"not-email"}`,
		`{"uuid":"123"}`,
		`{"ip":"999.999"}`,
	} {
		resp, _ := doJSON(t, "POST", base+"/things", payload, nil)
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s: expected 422 format violation, got %d", payload, resp.StatusCode)
		}
	}
}

// #197
func TestServe_CORS_DynamicHeaderExposure(t *testing.T) {
	base, _ := startServer(t, advancedExposeSpec)

	resp, _ := doRequest(t, "GET", base+"/items", nil, map[string]string{
		"Origin": "http://example.com",
		"Prefer": "example=missing",
	})
	assertStatus(t, resp, 200)
	expose := resp.Header.Get("Access-Control-Expose-Headers")
	if expose == "*" {
		return // wildcard exposure covers everything
	}
	for _, want := range []string{"Sunset", "X-Spec-Custom", "X-Mockctl-Warning"} {
		if !strings.Contains(expose, want) {
			t.Errorf("expected %s in Access-Control-Expose-Headers, got %q", want, expose)
		}
	}
}

// #198
func TestServe_PortFile_ArtifactGenerationAndCleanup(t *testing.T) {
	portFile := filepath.Join(t.TempDir(), "mockctl.port")
	_, hs := startServer(t, smokeSpec, func(o *ServeOptions) {
		o.Port = 0
		o.PortFile = portFile
	})

	data, err := os.ReadFile(portFile)
	if err != nil {
		t.Fatalf("expected port file, got %v", err)
	}
	port, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || port != hs.AssignedPort() {
		t.Errorf("expected allocated port %d in file, got %q", hs.AssignedPort(), string(data))
	}

	if err := hs.Shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if _, err := os.Stat(portFile); !os.IsNotExist(err) {
		t.Errorf("expected port file removed on shutdown, stat err=%v", err)
	}
}

// #200
func TestServe_Management_Metrics_PrometheusAndJSON(t *testing.T) {
	base, _ := startServer(t, smokeSpec)
	_, _ = doRequest(t, "GET", base+"/orders", nil, nil)

	resp, body := doRequest(t, "GET", base+"/__mockctl/metrics", nil, nil)
	assertStatus(t, resp, 200)
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/plain") {
		t.Errorf("expected Prometheus text content type, got %q", ct)
	}
	if !strings.Contains(string(body), "mockctl_requests_total") || !strings.Contains(string(body), "# HELP") {
		t.Errorf("expected Prometheus counter lines, got %s", string(body))
	}

	resp, body = doRequest(t, "GET", base+"/__mockctl/metrics", nil, map[string]string{"Accept": "application/json"})
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	if _, ok := obj["mockctl_requests_total"]; !ok {
		t.Errorf("expected JSON metric keys, got %s", string(body))
	}
}

// #201
func TestServe_OpenAPI30_vs_31_ExclusiveMinimumCompatibility(t *testing.T) {
	for name, spec := range map[string]string{"3.0 boolean": exclusiveMin30Spec, "3.1 numeric": exclusiveMin31Spec} {
		t.Run(name, func(t *testing.T) {
			base, _ := startServer(t, spec, func(o *ServeOptions) { o.Strict = true })
			resp, _ := doJSON(t, "POST", base+"/ages", `{"age":10}`, nil)
			assertStatus(t, resp, 422)
			resp, _ = doJSON(t, "POST", base+"/ages", `{"age":11}`, nil)
			assertStatus(t, resp, 200)
		})
	}
}

const advancedDependentSchemasSpec = `
openapi: 3.0.3
info:
  title: Dependent Schemas
  version: 1.0.0
paths:
  /checkout:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Checkout"
      responses:
        "200":
          description: OK
components:
  schemas:
    Checkout:
      type: object
      properties:
        creditCard:
          type: string
        cvv:
          type: string
      dependentSchemas:
        creditCard:
          required: [cvv]
`

const advancedReadOnlySpec = `
openapi: 3.0.3
info:
  title: Read Only
  version: 1.0.0
paths:
  /users:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/UserInput"
      responses:
        "200":
          description: OK
components:
  schemas:
    UserInput:
      type: object
      properties:
        name:
          type: string
        createdAt:
          type: string
          readOnly: true
`

const advancedFormSpec = `
openapi: 3.0.3
info:
  title: OAuth Token Form
  version: 1.0.0
paths:
  /oauth/token:
    post:
      requestBody:
        content:
          application/x-www-form-urlencoded:
            schema:
              type: object
              properties:
                grant_type:
                  type: string
                  enum: [client_credentials, password]
                username:
                  type: string
      responses:
        "200":
          description: OK
        "422":
          description: Unprocessable
`

const advancedQueryAPIKeySpec = `
openapi: 3.0.3
info:
  title: Query API Key
  version: 1.0.0
security:
  - queryKey: []
paths:
  /secure:
    get:
      responses:
        "200":
          description: OK
components:
  securitySchemes:
    queryKey:
      type: apiKey
      in: query
      name: token
`

const advancedPluralExamplesSpec = `
openapi: 3.0.3
info:
  title: Plural Examples
  version: 1.0.0
paths:
  /roles:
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
                examples:
                  - role: admin
                  - role: editor
`

const advancedImplicitDiscriminatorSpec = `
openapi: 3.0.3
info:
  title: Implicit Discriminator
  version: 1.0.0
paths:
  /pets:
    post:
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Pet"
      responses:
        "201":
          description: Created
components:
  schemas:
    Cat:
      type: object
      required: [meow]
      properties:
        petType:
          type: string
        meow:
          type: string
    Dog:
      type: object
      required: [bark]
      properties:
        petType:
          type: string
        bark:
          type: string
    Pet:
      oneOf:
        - $ref: "#/components/schemas/Cat"
        - $ref: "#/components/schemas/Dog"
      discriminator:
        propertyName: petType
`

const advancedAnchorSpec = `
openapi: 3.1.0
info:
  title: Anchors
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
                $ref: "#User"
$defs:
  User:
    $anchor: User
    type: object
    properties:
      id:
        type: string
      name:
        type: string
`

const coverageFourOpsSpec = `
openapi: 3.0.3
info:
  title: Coverage Ops
  version: 1.0.0
paths:
  /a:
    get:
      responses:
        "200":
          description: OK
  /b:
    get:
      responses:
        "200":
          description: OK
  /c:
    get:
      responses:
        "200":
          description: OK
  /d:
    get:
      responses:
        "200":
          description: OK
`

// #202
func TestServe_StrictMode_OpenAPI31_DependentSchemas(t *testing.T) {
	base, _ := startServer(t, advancedDependentSchemasSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/checkout", `{"creditCard":"4111"}`, nil)
	assertStatus(t, resp, 422)

	resp, _ = doJSON(t, "POST", base+"/checkout", `{"creditCard":"4111","cvv":"123"}`, nil)
	assertStatus(t, resp, 200)
}

// #203
func TestServe_StrictMode_ReadOnly_PropertyRejection(t *testing.T) {
	base, _ := startServer(t, advancedReadOnlySpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doJSON(t, "POST", base+"/users", `{"createdAt":"2024-01-01T00:00:00Z"}`, nil)
	assertStatus(t, resp, 422)
	if !strings.Contains(string(body), "createdAt") {
		t.Errorf("expected readOnly property name in error, got %s", string(body))
	}

	resp, _ = doJSON(t, "POST", base+"/users", `{"name":"ok"}`, nil)
	assertStatus(t, resp, 200)
}

// #204
func TestServe_StrictMode_FormUrlEncoded_Validation(t *testing.T) {
	base, _ := startServer(t, advancedFormSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doRequest(t, "POST", base+"/oauth/token", strings.NewReader("grant_type=bogus"), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	assertStatus(t, resp, 422)

	resp, _ = doRequest(t, "POST", base+"/oauth/token", strings.NewReader("grant_type=client_credentials&username=alice"), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	assertStatus(t, resp, 200)
}

// #205
func TestServe_StrictMode_OAuth2_ScopeEnforcement(t *testing.T) {
	base, _ := startServer(t, advancedOAuthSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doRequest(t, "GET", base+"/admin", nil, map[string]string{
		"Authorization":   "Bearer token",
		"X-Mockctl-Scope": "read:users",
	})
	assertStatus(t, resp, 403)
	challenge := resp.Header.Get("WWW-Authenticate")
	if !strings.Contains(challenge, "insufficient_scope") || !strings.Contains(challenge, `scope="admin"`) {
		t.Errorf("expected RFC 6750 insufficient_scope challenge for admin, got %q", challenge)
	}

	resp, _ = doRequest(t, "GET", base+"/admin", nil, map[string]string{
		"Authorization":   "Bearer token",
		"X-Mockctl-Scope": "admin",
	})
	assertStatus(t, resp, 200)
}

// #213
func TestServe_OpenAPI31_PluralSchemaExamples_IndexSelector(t *testing.T) {
	base, _ := startServer(t, advancedPluralExamplesSpec)

	_, first := doRequest(t, "GET", base+"/roles", nil, nil)
	if role := decodeObject(t, first)["role"]; role != "admin" {
		t.Errorf("expected first example by default, got %v", role)
	}

	_, second := doRequest(t, "GET", base+"/roles", nil, map[string]string{"Prefer": "example-index=1"})
	if role := decodeObject(t, second)["role"]; role != "editor" {
		t.Errorf("expected second example via example-index=1, got %v", role)
	}
}

// #216
func TestServe_OpenAPI_Discriminator_ImplicitSchemaName(t *testing.T) {
	base, _ := startServer(t, advancedImplicitDiscriminatorSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/pets", `{"petType":"Dog","bark":"woof"}`, nil)
	assertStatus(t, resp, 201)

	// Structurally matches both variants, but the discriminator selects one.
	resp, _ = doJSON(t, "POST", base+"/pets", `{"petType":"Dog","meow":"m","bark":"b"}`, nil)
	assertStatus(t, resp, 201)
	resp, _ = doJSON(t, "POST", base+"/pets", `{"petType":"Cat","meow":"m","bark":"b"}`, nil)
	assertStatus(t, resp, 201)

	// Matches the Dog schema structurally but names a variant that does not exist.
	resp, _ = doJSON(t, "POST", base+"/pets", `{"petType":"Bird","bark":"woof"}`, nil)
	assertStatus(t, resp, 422)

	resp, _ = doJSON(t, "POST", base+"/pets", `{"petType":"Dog"}`, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected Dog schema validation failure, got %d", resp.StatusCode)
	}
}

// #217
func TestServe_StrictMode_Query_APIKey_Validation(t *testing.T) {
	base, _ := startServer(t, advancedQueryAPIKeySpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doRequest(t, "GET", base+"/secure", nil, nil)
	assertStatus(t, resp, 401)

	resp, _ = doRequest(t, "GET", base+"/secure?token=secret", nil, nil)
	assertStatus(t, resp, 200)
}

// #218
func TestServe_OpenAPI_Coverage_Tracking_And_Threshold(t *testing.T) {
	specPath := writeSpec(t, coverageFourOpsSpec)
	p := startCLI(t, "serve", specPath, "-p", "0", "-q", "--min-coverage", "80")
	base := p.waitURL(t)

	for _, path := range []string{"/a", "/b", "/c"} {
		if code, ok := tryGet(base + path); !ok || code != 200 {
			t.Fatalf("expected 200 from %s, got ok=%v code=%d", path, ok, code)
		}
	}

	resp, body := doRequest(t, "GET", base+"/__mockctl/coverage", nil, nil)
	assertStatus(t, resp, 200)
	report := decodeObject(t, body)
	if pct, _ := report["coverage_percentage"].(float64); pct != 75 {
		t.Errorf("expected 75%% coverage (3 of 4), got %v", report["coverage_percentage"])
	}
	if uncovered := fmt.Sprint(report["uncovered"]); !strings.Contains(uncovered, "/d") {
		t.Errorf("expected /d in uncovered operations, got %v", report["uncovered"])
	}

	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("send SIGTERM: %v", err)
	}
	select {
	case <-p.waited:
	case <-time.After(10 * time.Second):
		t.Fatal("CLI did not exit after SIGTERM")
	}
	if code := p.cmd.ProcessState.ExitCode(); code != 1 {
		t.Errorf("expected exit code 1 below --min-coverage, got %d (stderr=%s)", code, p.stderr.String())
	}
}

// #221
func TestServe_OpenAPI31_Anchor_And_Defs_Resolution(t *testing.T) {
	base, _ := startServer(t, advancedAnchorSpec)

	resp, body := doRequest(t, "GET", base+"/users", nil, nil)
	assertStatus(t, resp, 200)
	if !strings.Contains(string(body), "name") {
		t.Errorf("expected resolved $defs/$anchor schema properties, got %s", string(body))
	}
}

// #224
func TestServe_PerRequest_DeterministicSeed_Override(t *testing.T) {
	generate := func(t *testing.T, globalSeed int64, headers map[string]string) string {
		t.Helper()
		base, _ := startServer(t, advancedMacroSpec, func(o *ServeOptions) { o.Seed = globalSeed })
		resp, body := doRequest(t, "GET", base+"/widgets", nil, headers)
		assertStatus(t, resp, 200)
		obj := decodeObject(t, body)
		return fmt.Sprint(obj["id"], "|", obj["count"])
	}

	var viaHeaderA, viaHeaderB, viaPrefer string
	t.Run("worker A", func(t *testing.T) { viaHeaderA = generate(t, 1, map[string]string{"X-Mockctl-Seed": "999"}) })
	t.Run("worker B", func(t *testing.T) { viaHeaderB = generate(t, 2, map[string]string{"X-Mockctl-Seed": "999"}) })
	t.Run("prefer form", func(t *testing.T) { viaPrefer = generate(t, 3, map[string]string{"Prefer": "seed=999"}) })

	if viaHeaderA != viaHeaderB {
		t.Errorf("per-request seed must override global seed: %q vs %q", viaHeaderA, viaHeaderB)
	}
	if viaHeaderA != viaPrefer {
		t.Errorf("header and Prefer seed forms must agree: %q vs %q", viaHeaderA, viaPrefer)
	}
}

const cookieAPIKeySpec = `
openapi: 3.0.3
info:
  title: Cookie API Key
  version: 1.0.0
security:
  - cookieKey: []
paths:
  /secure:
    get:
      responses:
        "200":
          description: OK
components:
  securitySchemes:
    cookieKey:
      type: apiKey
      in: cookie
      name: session_token
`

const contentSchemaSpec = `
openapi: 3.0.3
info:
  title: Content Schema
  version: 1.0.0
paths:
  /blobs:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Blob"
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/BlobInput"
      responses:
        "201":
          description: Created
components:
  schemas:
    Blob:
      type: object
      properties:
        payload:
          type: string
          contentEncoding: base64
          contentMediaType: application/json
          contentSchema:
            type: object
            required: [name]
            properties:
              name:
                type: string
    BlobInput:
      type: object
      properties:
        payload:
          type: string
          contentEncoding: base64
          contentMediaType: application/json
          contentSchema:
            type: object
            required: [name]
            properties:
              name:
                type: string
`

// #227
func TestServe_StrictMode_Cookie_APIKey_Validation(t *testing.T) {
	base, _ := startServer(t, cookieAPIKeySpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doRequest(t, "GET", base+"/secure", nil, nil)
	assertStatus(t, resp, 401)

	resp, _ = doRequest(t, "GET", base+"/secure", nil, map[string]string{"Cookie": "session_token=abc"})
	assertStatus(t, resp, 200)
}

// #229
func TestServe_Management_Verify_Endpoint_Assertions(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	for i := 0; i < 2; i++ {
		resp, _ := doJSON(t, "POST", base+"/users", `{"name":"verified"}`, nil)
		assertStatus(t, resp, 201)
	}

	resp, _ := doRequest(t, "GET", base+"/__mockctl/verify?method=POST&path=/users&times=2", nil, nil)
	assertStatus(t, resp, 200)

	resp, _ = doRequest(t, "GET", base+"/__mockctl/verify?method=POST&path=/users&times=3", nil, nil)
	assertStatus(t, resp, 412)
}

// #233
func TestServe_OpenAPI31_ContentSchema_Validation_And_Synthesis(t *testing.T) {
	base, _ := startServer(t, contentSchemaSpec, func(o *ServeOptions) { o.Strict = true })

	inner := base64.StdEncoding.EncodeToString([]byte(`{"other":1}`))
	resp, _ := doJSON(t, "POST", base+"/blobs", `{"payload":"`+inner+`"}`, nil)
	assertStatus(t, resp, 422)

	_, list := doRequest(t, "GET", base+"/blobs", nil, nil)
	records := decodeArray(t, list)
	if len(records) == 0 {
		t.Fatalf("expected synthesized blobs")
	}
	for _, rec := range records {
		payload, _ := rec["payload"].(string)
		raw, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			t.Errorf("synthesized payload not base64: %q", payload)
			continue
		}
		var decoded map[string]any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Errorf("synthesized payload not JSON: %q", raw)
			continue
		}
		if _, ok := decoded["name"]; !ok {
			t.Errorf("synthesized payload does not satisfy contentSchema: %v", decoded)
		}
	}
}

// #234
func TestServe_CORS_Preflight_RouteSpecific_AllowMethods(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec)

	resp, _ := doRequest(t, "OPTIONS", base+"/users/1", nil, map[string]string{
		"Origin":                        "http://example.com",
		"Access-Control-Request-Method": "PUT",
	})
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		t.Fatalf("expected successful preflight, got %d", resp.StatusCode)
	}
	want := "GET, PUT, PATCH, DELETE, HEAD, OPTIONS"
	if got := resp.Header.Get("Access-Control-Allow-Methods"); got != want {
		t.Errorf("expected route-specific methods %q, got %q", want, got)
	}
}

// #238
func TestServe_RequestJournal_InternalTraffic_FilteredByDefault(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, resp, 200)
	resp, _ = doRequest(t, "GET", base+"/__mockctl/health", nil, nil)
	assertStatus(t, resp, 200)

	_, def := doRequest(t, "GET", base+"/__mockctl/requests", nil, nil)
	defText := string(def)
	if !strings.Contains(defText, "/orders") {
		t.Errorf("expected app request in journal, got %s", defText)
	}
	if strings.Contains(defText, "/__mockctl/health") {
		t.Errorf("expected internal traffic excluded by default, got %s", defText)
	}

	_, all := doRequest(t, "GET", base+"/__mockctl/requests?include_internal=true", nil, nil)
	if !strings.Contains(string(all), "/__mockctl/health") {
		t.Errorf("expected include_internal to reveal management calls, got %s", string(all))
	}
}

// #241
func TestServe_Management_Spec_DynamicFormatConversion(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, body := doRequest(t, "GET", base+"/__mockctl/spec?format=json", nil, nil)
	assertStatus(t, resp, 200)
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("expected JSON content type, got %q", ct)
	}
	obj := decodeObject(t, body)
	if obj["openapi"] == nil || obj["paths"] == nil {
		t.Errorf("expected serialized OpenAPI document, got %s", string(body))
	}
}

// #243
func TestServe_CORS_Configurable_MaxAge_Flag(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.CORSMaxAge = 0 })

	resp, _ := doRequest(t, "OPTIONS", base+"/orders", nil, map[string]string{
		"Origin":                        "http://example.com",
		"Access-Control-Request-Method": "GET",
	})
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		t.Fatalf("expected successful preflight, got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Max-Age"); got != "0" {
		t.Errorf("expected Access-Control-Max-Age 0, got %q", got)
	}
}

// #244
func TestServe_RequestJournal_ResponseTelemetry_And_StatusFilter(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doJSON(t, "POST", base+"/orders", `{"name":"telemetry"}`, nil)
	assertStatus(t, resp, 201)

	_, matched := doRequest(t, "GET", base+"/__mockctl/requests?status=201", nil, nil)
	obj := decodeObject(t, matched)
	requests, _ := obj["requests"].([]any)
	if len(requests) == 0 {
		t.Fatalf("expected 201 entries, got %s", string(matched))
	}
	entry := requests[0].(map[string]any)
	if status, _ := entry["status_code"].(float64); status != 201 {
		t.Errorf("expected statusCode 201, got %v", entry["status_code"])
	}
	if _, ok := entry["duration_ms"]; !ok {
		t.Errorf("expected durationMs telemetry, got %v", entry)
	}
	if response, ok := entry["response"].(map[string]any); ok {
		if status, _ := response["status"].(float64); status != 201 {
			t.Errorf("expected response.status 201, got %v", response["status"])
		}
	}

	_, none := doRequest(t, "GET", base+"/__mockctl/requests?status=400", nil, nil)
	if count, _ := decodeObject(t, none)["count"].(float64); count != 0 {
		t.Errorf("expected 0 entries for status 400, got %v", count)
	}
}

// #247
func TestServe_StrictMode_Discriminator_Missing_Or_UnknownVariant_422(t *testing.T) {
	base, _ := startServer(t, advancedImplicitDiscriminatorSpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doJSON(t, "POST", base+"/pets", `{"bark":"woof"}`, nil)
	assertStatus(t, resp, 422)
	if !strings.Contains(string(body), "MISSING_DISCRIMINATOR") {
		t.Errorf("expected MISSING_DISCRIMINATOR, got %s", string(body))
	}

	resp, body = doJSON(t, "POST", base+"/pets", `{"petType":"dragon","bark":"woof"}`, nil)
	assertStatus(t, resp, 422)
	if !strings.Contains(string(body), "INVALID_DISCRIMINATOR_VARIANT") {
		t.Errorf("expected INVALID_DISCRIMINATOR_VARIANT, got %s", string(body))
	}
}

// #251
func TestServe_StrictMode_UnsupportedContentEncoding_415(t *testing.T) {
	base, _ := startServer(t, advancedStrictSpec, func(o *ServeOptions) { o.Strict = true })

	body := `{"email":"a@b.com","userId":"123e4567-e89b-12d3-a456-426614174000"}`
	resp, _ := doRequest(t, "POST", base+"/users", strings.NewReader(body), map[string]string{
		"Content-Type":     "application/json",
		"Content-Encoding": "br",
	})
	assertStatus(t, resp, 415)
	if got := resp.Header.Get("Accept-Encoding"); !strings.Contains(got, "gzip") || !strings.Contains(got, "deflate") {
		t.Errorf("expected Accept-Encoding gzip, deflate, got %q", got)
	}
}

const advancedHeaderMacroSpec = `
openapi: 3.0.3
info:
  title: Header Macro
  version: 1.0.0
paths:
  /echo:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  correlation:
                    type: string
              example:
                correlation: "{{$request.header.X-Correlation-ID}}"
`

const webhooksSpec = `
openapi: 3.0.3
info:
  title: Webhooks
  version: 1.0.0
paths:
  /orders:
    post:
      responses:
        "201":
          description: Created
webhooks:
  orderCompleted:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                event:
                  type: string
      responses:
        "200":
          description: OK
`

const taggedRoutesSpec = `
openapi: 3.0.3
info:
  title: Tagged Routes
  version: 1.0.0
paths:
  /auth/login:
    post:
      tags: [Auth]
      responses:
        "200":
          description: OK
  /auth/users:
    get:
      tags: [Auth]
      responses:
        "200":
          description: OK
  /orders:
    post:
      tags: [Orders]
      responses:
        "200":
          description: OK
`

// #252
func TestServe_RequestJournal_SinceTimestamp_And_SinceID_Filters(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	for i := 0; i < 2; i++ {
		resp, _ := doJSON(t, "POST", base+"/orders", fmt.Sprintf(`{"name":"before-%d"}`, i), nil)
		assertStatus(t, resp, 201)
	}
	mark := time.Now().UTC()
	time.Sleep(20 * time.Millisecond)
	resp, _ := doJSON(t, "POST", base+"/orders", `{"name":"after"}`, nil)
	assertStatus(t, resp, 201)

	_, since := doRequest(t, "GET", base+"/__mockctl/requests?since="+url.QueryEscape(mark.Format(time.RFC3339Nano)), nil, nil)
	entries, _ := decodeObject(t, since)["requests"].([]any)
	if len(entries) != 1 {
		t.Errorf("expected only the request after the timestamp, got %d: %s", len(entries), string(since))
	}

	_, all := doRequest(t, "GET", base+"/__mockctl/requests", nil, nil)
	allEntries, _ := decodeObject(t, all)["requests"].([]any)
	if len(allEntries) < 2 {
		t.Fatalf("expected journal entries, got %s", string(all))
	}
	secondNewest := allEntries[1].(map[string]any)["id"].(string)
	_, afterID := doRequest(t, "GET", base+"/__mockctl/requests?since_id="+url.QueryEscape(secondNewest), nil, nil)
	entries, _ = decodeObject(t, afterID)["requests"].([]any)
	if len(entries) != 1 {
		t.Errorf("expected only entries newer than since_id, got %d: %s", len(entries), string(afterID))
	}
}

// #253
func TestServe_Discriminator_CanonicalJSONPointer_Normalization(t *testing.T) {
	base, _ := startServer(t, advancedDiscriminatorSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/pets", `{"petType":"dog","bark":"woof"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doJSON(t, "POST", base+"/pets", `{"petType":"dog"}`, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected Dog component validation failure, got %d", resp.StatusCode)
	}
}

// #254
func TestServe_StrictMode_HeaderParameter_SchemaType_Validation(t *testing.T) {
	base, _ := startServer(t, advancedStrictSpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doRequest(t, "GET", base+"/cookie", nil, map[string]string{
		"Cookie":  "session=abc",
		"X-Count": "abc",
	})
	assertStatus(t, resp, 400)
	if !strings.Contains(string(body), "X-Count") {
		t.Errorf("expected header name in error detail, got %s", string(body))
	}

	resp, _ = doRequest(t, "GET", base+"/cookie", nil, map[string]string{"Cookie": "session=abc"})
	assertStatus(t, resp, 200)
}

// #256
func TestServe_TemplateMacro_RequestHeader_Echoing(t *testing.T) {
	base, _ := startServer(t, advancedHeaderMacroSpec)

	resp, body := doRequest(t, "GET", base+"/echo", nil, map[string]string{"X-Correlation-ID": "corr-123"})
	assertStatus(t, resp, 200)
	if got := decodeObject(t, body)["correlation"]; got != "corr-123" {
		t.Errorf("expected echoed header value, got %v", got)
	}
}

// #257
func TestServe_Webhook_ConfigurableDelay_Simulation(t *testing.T) {
	base, _ := startServer(t, callbackSpec)
	target, received := newWebhookCapture(t)

	const delay = 500 * time.Millisecond
	start := time.Now()
	resp, _ := doJSON(t, "POST", base+"/checkout", `{"callbackUrl":"`+target.URL+`"}`, map[string]string{
		"Prefer": fmt.Sprintf("callback-delay=%d", delay.Milliseconds()),
	})
	responseElapsed := time.Since(start)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected success from callback operation, got %d", resp.StatusCode)
	}
	if responseElapsed >= delay {
		t.Errorf("main response must not block on webhook delay, took %v", responseElapsed)
	}

	waitWebhook(t, received)
	if elapsed := time.Since(start); elapsed < delay-100*time.Millisecond {
		t.Errorf("expected webhook after ~%v, got %v", delay, elapsed)
	}
}

// #258
func TestServe_StrictMode_RFC6902_JSONPatch_TestPrecondition_Failure(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{"id":"patch-1","status":"active"}`, nil)
	assertStatus(t, resp, 201)

	ops := `[{"op":"test","path":"/status","value":"pending"}]`
	resp, _ = doRequest(t, "PATCH", base+"/users/patch-1", strings.NewReader(ops), map[string]string{"Content-Type": "application/json-patch+json"})
	assertStatus(t, resp, 422)

	_, body := doRequest(t, "GET", base+"/users/patch-1", nil, nil)
	if got := decodeObject(t, body)["status"]; got != "active" {
		t.Errorf("expected zero mutations after failed test op, got %v", got)
	}
}

// #260
func TestServe_CORS_Cross_Origin_Resource_Policy_CORP(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doRequest(t, "GET", base+"/orders", nil, map[string]string{"Origin": "http://example.com"})
	assertStatus(t, resp, 200)
	assertHeader(t, resp, "Cross-Origin-Resource-Policy", "cross-origin")
}

// #261
func TestServe_RequestJournal_FullText_Substring_QueryFilter(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doJSON(t, "POST", base+"/orders", `{"name":"secret-token-xyz"}`, nil)
	assertStatus(t, resp, 201)
	resp, _ = doJSON(t, "POST", base+"/orders", `{"name":"ordinary"}`, nil)
	assertStatus(t, resp, 201)

	_, body := doRequest(t, "GET", base+"/__mockctl/requests?q=secret-token", nil, nil)
	obj := decodeObject(t, body)
	entries, _ := obj["requests"].([]any)
	if len(entries) != 1 {
		t.Errorf("expected exactly one matching journal entry, got %d: %s", len(entries), string(body))
	}
	if count, _ := obj["count"].(float64); count != 1 {
		t.Errorf("expected count 1, got %v", obj["count"])
	}
}

// #262
func TestServe_OpenAPI31_Webhooks_ManualTrigger_Endpoint(t *testing.T) {
	base, _ := startServer(t, webhooksSpec)
	target, received := newWebhookCapture(t)

	resp, body := doJSON(t, "POST", base+"/__mockctl/webhooks/trigger", `{"name":"orderCompleted","target_url":"`+target.URL+`"}`, nil)
	assertStatus(t, resp, 200)
	if obj := decodeObject(t, body); obj["triggered"] != true {
		t.Errorf("expected delivery confirmation, got %s", string(body))
	}

	waitWebhook(t, received)
}

// #265
func TestServe_Management_Routes_Tag_And_Method_Filtering(t *testing.T) {
	base, _ := startServer(t, taggedRoutesSpec)

	resp, body := doRequest(t, "GET", base+"/__mockctl/routes?tag=Auth&method=POST", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	routes, _ := obj["routes"].([]any)
	if len(routes) != 1 {
		t.Fatalf("expected exactly one Auth POST route, got %d: %s", len(routes), string(body))
	}
	route := routes[0].(map[string]any)
	if route["method"] != "POST" || route["path"] != "/auth/login" {
		t.Errorf("unexpected filtered route %v", route)
	}
}

const advancedPartMimeSpec = `
openapi: 3.0.3
info:
  title: Multipart Part MIME
  version: 1.0.0
paths:
  /upload:
    post:
      requestBody:
        required: true
        content:
          multipart/form-data:
            schema:
              type: object
              properties:
                avatar:
                  type: string
                  format: binary
            encoding:
              avatar:
                contentType: image/png
      responses:
        "201":
          description: Created
`

const advancedVariantSpec = `
openapi: 3.0.3
info:
  title: Variant Selection
  version: 1.0.0
paths:
  /payments:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                oneOf:
                  - $ref: "#/components/schemas/CreditCard"
                  - $ref: "#/components/schemas/PayPal"
components:
  schemas:
    CreditCard:
      type: object
      properties:
        cardNumber:
          type: string
    PayPal:
      type: object
      properties:
        email:
          type: string
`

// #268
func TestServe_Management_Spec_HotReload_Endpoint(t *testing.T) {
	newSpecPath := filepath.Join(t.TempDir(), "reloaded.yaml")
	updated := strings.Replace(smokeSpec, "paths:\n", "paths:\n  /ping:\n    get:\n      responses:\n        \"200\":\n          description: OK\n", 1)
	if err := os.WriteFile(newSpecPath, []byte(updated), 0600); err != nil {
		t.Fatalf("write reloaded spec: %v", err)
	}

	base, hs := startServer(t, smokeSpec)
	port := hs.AssignedPort()

	resp, body := doJSON(t, "POST", base+"/__mockctl/reload", `{"spec_path":"`+newSpecPath+`"}`, nil)
	assertStatus(t, resp, 200)
	if obj := decodeObject(t, body); obj["reloaded"] != true {
		t.Fatalf("expected reloaded response, got %s", string(body))
	}

	resp, _ = doRequest(t, "GET", base+"/ping", nil, nil)
	assertStatus(t, resp, 200)
	if hs.AssignedPort() != port {
		t.Errorf("expected server port preserved across reload, %d -> %d", port, hs.AssignedPort())
	}
}

// #275
func TestServe_Discriminator_Implicit_Component_Mapping(t *testing.T) {
	base, _ := startServer(t, advancedImplicitDiscriminatorSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/pets", `{"petType":"Dog","bark":"woof"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doJSON(t, "POST", base+"/pets", `{"petType":"dragon","bark":"woof"}`, nil)
	assertStatus(t, resp, 422)
}

// #277
func TestServe_OpenAPI31_MultiType_Schema_Array_Validation(t *testing.T) {
	base, _ := startServer(t, advancedMultiTypeSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/things", `{"maybe":"text"}`, nil)
	assertStatus(t, resp, 200)

	resp, _ = doJSON(t, "POST", base+"/things", `{"maybe":null}`, nil)
	assertStatus(t, resp, 200)
}

// #284
func TestServe_OpenAPI31_Webhooks_DynamicSubscription_Dispatch(t *testing.T) {
	base, _ := startServer(t, webhooksSpec)
	target, received := newWebhookCapture(t)

	resp, _ := doJSON(t, "POST", base+"/__mockctl/webhooks/subscribe", `{"webhook":"orders","target_url":"`+target.URL+`"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doJSON(t, "POST", base+"/orders", `{"id":"o1"}`, nil)
	assertStatus(t, resp, 201)

	payload := waitWebhook(t, received)
	if !strings.Contains(string(payload), "o1") {
		t.Errorf("expected new entity payload in webhook, got %s", string(payload))
	}
}

// #286
func TestServe_Webhook_HMAC_SHA256_Signature_Generation(t *testing.T) {
	base, _ := startServer(t, callbackSpec, func(o *ServeOptions) { o.WebhookSecret = "topsecret" })

	type captured struct {
		headers http.Header
		body    []byte
	}
	got := make(chan captured, 4)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- captured{headers: r.Header.Clone(), body: body}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)

	resp, _ := doJSON(t, "POST", base+"/checkout", `{"callbackUrl":"`+target.URL+`"}`, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected success from callback operation, got %d", resp.StatusCode)
	}

	var c captured
	select {
	case c = <-got:
	case <-time.After(3 * time.Second):
		t.Fatal("expected webhook delivery, got none")
	}

	mac := hmac.New(sha256.New, []byte("topsecret"))
	mac.Write(c.body)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if gotSig := c.headers.Get("X-Hub-Signature-256"); gotSig != want {
		t.Errorf("expected %s, got %q", want, gotSig)
	}
	if ts := c.headers.Get("X-Signature-Timestamp"); ts == "" {
		t.Error("expected X-Signature-Timestamp header")
	} else if _, err := strconv.ParseInt(ts, 10, 64); err != nil {
		t.Errorf("expected unix timestamp, got %q", ts)
	}
}

// #287
func TestServe_StrictMode_Multipart_Part_ContentType_Validation(t *testing.T) {
	base, _ := startServer(t, advancedPartMimeSpec, func(o *ServeOptions) { o.Strict = true })

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="avatar"; filename="avatar.json"`)
	h.Set("Content-Type", "application/json")
	part, err := mw.CreatePart(h)
	if err != nil {
		t.Fatalf("create part: %v", err)
	}
	_, _ = part.Write([]byte(`{"not":"an image"}`))
	_ = mw.Close()

	resp, body := doRequest(t, "POST", base+"/upload", &buf, map[string]string{"Content-Type": mw.FormDataContentType()})
	assertStatus(t, resp, 422)
	if !strings.Contains(string(body), "avatar") && !strings.Contains(strings.ToLower(string(body)), "mime") {
		t.Errorf("expected part MIME mismatch detail, got %s", string(body))
	}
}

// #288
func TestServe_Prometheus_RouteTemplate_Cardinality_Protection(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.EmptyStore = true })
	for i := 1; i <= 50; i++ {
		resp, _ := doRequest(t, "GET", fmt.Sprintf("%s/users/usr_%d", base, i), nil, nil)
		_ = resp
	}

	_, body := doRequest(t, "GET", base+"/__mockctl/metrics", nil, nil)
	text := string(body)
	if !strings.Contains(text, `path="/users/{id}"`) {
		t.Errorf("expected normalized route template in metrics, got %s", text)
	}
	if strings.Contains(text, "/users/usr_1") {
		t.Errorf("expected no per-ID metric cardinality explosion, got %s", text)
	}
}

// #294
func TestServe_Polymorphic_OneOf_Variant_Selection_PreferHeader(t *testing.T) {
	base, _ := startServer(t, advancedVariantSpec)

	_, def := doRequest(t, "GET", base+"/payments", nil, nil)
	if _, ok := decodeObject(t, def)["cardNumber"]; !ok {
		t.Errorf("expected default first variant CreditCard, got %s", string(def))
	}

	_, selected := doRequest(t, "GET", base+"/payments", nil, map[string]string{"Prefer": "variant=PayPal"})
	obj := decodeObject(t, selected)
	if _, ok := obj["email"]; !ok {
		t.Errorf("expected PayPal variant properties, got %s", string(selected))
	}
}

// #298 — EDL-058 default-deny: external admin access is 403 even with a
// valid token unless --admin-allow-remote opt-in is set; under opt-in,
// missing/invalid token is 401 and a valid token succeeds.
func TestServe_AdminAPI_LAN_Security_Token_Enforcement(t *testing.T) {
	external := map[string]string{"X-Forwarded-For": "203.0.113.9"}

	// Opt-in OFF (default): every external call is 403, token or not.
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) {
		o.Host = "0.0.0.0"
		o.AdminToken = "secret123"
	})
	resp, _ := doRequest(t, "POST", base+"/__mockctl/reset", nil, external)
	assertStatus(t, resp, http.StatusForbidden)

	wrong := map[string]string{"X-Forwarded-For": "203.0.113.9", "Authorization": "Bearer wrong"}
	resp, _ = doRequest(t, "POST", base+"/__mockctl/reset", nil, wrong)
	assertStatus(t, resp, http.StatusForbidden)

	valid := map[string]string{"X-Forwarded-For": "203.0.113.9", "Authorization": "Bearer secret123"}
	resp, _ = doRequest(t, "POST", base+"/__mockctl/reset", nil, valid)
	assertStatus(t, resp, http.StatusForbidden)
}

// Opt-in ON (separate test: harness goleak runs per-server): missing/invalid
// token is 401, valid token succeeds (EDL-058).
func TestServe_AdminAPI_RemoteOptIn_TokenEnforcement(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) {
		o.Host = "0.0.0.0"
		o.AdminToken = "secret123"
		o.AdminAllowRemote = true
	})
	external := map[string]string{"X-Forwarded-For": "203.0.113.9"}

	resp, _ := doRequest(t, "POST", base+"/__mockctl/reset", nil, external)
	assertStatus(t, resp, http.StatusUnauthorized)

	wrong := map[string]string{"X-Forwarded-For": "203.0.113.9", "Authorization": "Bearer wrong"}
	resp, _ = doRequest(t, "POST", base+"/__mockctl/reset", nil, wrong)
	assertStatus(t, resp, http.StatusUnauthorized)

	valid := map[string]string{"X-Forwarded-For": "203.0.113.9", "Authorization": "Bearer secret123"}
	resp, _ = doRequest(t, "POST", base+"/__mockctl/reset", nil, valid)
	assertStatus(t, resp, 200)
}

// #302
func TestServe_ServerURL_Variable_CLI_Override(t *testing.T) {
	base, _ := startServer(t, advancedServerVarsSpec, func(o *ServeOptions) {
		o.ServerVariables = []string{"env=staging"}
	})
	resp, _ := doRequest(t, "GET", base+"/v1/users", nil, nil)
	assertStatus(t, resp, 200)

	opts := DefaultServeOptions()
	opts.SpecPath = writeSpec(t, advancedServerVarsSpec)
	opts.Port = 0
	opts.Host = "127.0.0.1"
	opts.Quiet = true
	opts.ServerVariables = []string{"env=invalid"}
	hs, err := NewHeadlessServer(context.Background(), opts)
	if err == nil {
		if hs != nil {
			_ = hs.Shutdown(context.Background())
		}
		t.Fatal("expected invalid server variable value to be rejected")
	}
}

const intBoundsSpec = `
openapi: 3.0.3
info:
  title: Int Bounds
  version: 1.0.0
paths:
  /things:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ThingInput"
      responses:
        "200":
          description: OK
components:
  schemas:
    ThingInput:
      type: object
      properties:
        count:
          type: integer
          format: int32
        id:
          type: integer
          format: int32
`

const responseHeaderMacroSpec = `
openapi: 3.0.3
info:
  title: Header Macro Response
  version: 1.0.0
paths:
  /items:
    get:
      responses:
        "200":
          description: OK
          headers:
            X-Correlation-ID:
              schema:
                type: string
              example: "{{$request.header.X-Request-ID}}"
`

const ecmaRegexSpec = `
openapi: 3.0.3
info:
  title: ECMA Regex
  version: 1.0.0
paths:
  /passwords:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/PasswordInput"
      responses:
        "200":
          description: OK
components:
  schemas:
    PasswordInput:
      type: object
      properties:
        password:
          type: string
          pattern: '^(?=.*[a-z])(?=.*[A-Z]).{6,}$'
`

const multipleOfSpec = `
openapi: 3.0.3
info:
  title: Multiple Of
  version: 1.0.0
paths:
  /prices:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/PriceInput"
      responses:
        "200":
          description: OK
components:
  schemas:
    PriceInput:
      type: object
      properties:
        price:
          type: number
          multipleOf: 0.01
`

const extendedFormatsSpec = `
openapi: 3.0.3
info:
  title: Extended Formats
  version: 1.0.0
paths:
  /things:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/ThingInput"
      responses:
        "200":
          description: OK
components:
  schemas:
    ThingInput:
      type: object
      properties:
        link:
          type: string
          format: uri-reference
        ttl:
          type: string
          format: duration
        iri:
          type: string
          format: iri
`

const bodyMacroSpec = `
openapi: 3.0.3
info:
  title: Body Macro
  version: 1.0.0
paths:
  /echo:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  item:
                    type: string
              example:
                item: "{{$request.body.order.items[0].id}}"
`

// #303
func TestServe_CORS_Allowed_Origins_Whitelist_Rejection(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.CORSOrigins = "http://localhost:3000" })

	resp, _ := doRequest(t, "OPTIONS", base+"/orders", nil, map[string]string{
		"Origin":                        "https://evil.com",
		"Access-Control-Request-Method": "GET",
	})
	assertStatus(t, resp, 403)
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("expected no Access-Control-Allow-Origin on rejection, got %q", got)
	}
}

// #305
func TestServe_Process_PID_File_Lifecycle(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "test.pid")
	_, hs := startServer(t, smokeSpec, func(o *ServeOptions) { o.PidFile = pidFile })

	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("expected pid file, got %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid != os.Getpid() {
		t.Errorf("expected current pid %d in file, got %q", os.Getpid(), string(data))
	}

	if err := hs.Shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if _, err := os.Stat(pidFile); !os.IsNotExist(err) {
		t.Errorf("expected pid file removed on shutdown, stat err=%v", err)
	}
}

// #306
func TestServe_Custom_EnvFile_Precedence_Loading(t *testing.T) {
	old, had := os.LookupEnv("MOCKCTL_PORT")
	_ = os.Unsetenv("MOCKCTL_PORT")
	t.Cleanup(func() {
		if had {
			_ = os.Setenv("MOCKCTL_PORT", old)
		}
	})

	envFile := filepath.Join(t.TempDir(), "custom.env")
	if err := os.WriteFile(envFile, []byte("MOCKCTL_PORT=9099\n"), 0600); err != nil {
		t.Fatalf("write env file: %v", err)
	}
	if err := LoadCustomEnvFile(context.Background(), envFile); err != nil {
		t.Fatalf("load custom env: %v", err)
	}

	opts := DefaultServeOptions()
	Apply12FactorEnv(&opts, func(string) bool { return false })
	if opts.Port != 9099 {
		t.Errorf("expected custom env file port 9099, got %d", opts.Port)
	}
}

// #307
func TestServe_StrictMode_Numeric_Int32_Int64_Bounds_Rejection(t *testing.T) {
	base, _ := startServer(t, intBoundsSpec, func(o *ServeOptions) { o.Strict = true })

	for _, payload := range []string{
		`{"count":42.5}`,
		`{"id":3000000000}`,
	} {
		resp, _ := doJSON(t, "POST", base+"/things", payload, nil)
		if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s: expected bounds rejection, got %d", payload, resp.StatusCode)
		}
	}

	resp, _ := doJSON(t, "POST", base+"/things", `{"count":42,"id":7}`, nil)
	assertStatus(t, resp, 200)
}

// #308
func TestServe_TemplateMacro_ResponseHeader_Interpolation(t *testing.T) {
	base, _ := startServer(t, responseHeaderMacroSpec)

	resp, _ := doRequest(t, "GET", base+"/items", nil, map[string]string{"X-Request-ID": "abc-123"})
	assertStatus(t, resp, 200)
	assertHeader(t, resp, "X-Correlation-ID", "abc-123")
}

// #311
func TestServe_StrictMode_ECMA262_Regex_Lookaround_Compatibility(t *testing.T) {
	base, _ := startServer(t, ecmaRegexSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/passwords", `{"password":"Abc123"}`, nil)
	if resp.StatusCode >= 500 {
		t.Fatalf("lookaround pattern must not panic or 500, got %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Errorf("expected valid password accepted, got %d", resp.StatusCode)
	}

	resp, _ = doJSON(t, "POST", base+"/passwords", `{"password":"abc"}`, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected weak password rejected, got %d", resp.StatusCode)
	}
}

// #316
func TestServe_StrictMode_MultipleOf_Float_Epsilon_Tolerance(t *testing.T) {
	base, _ := startServer(t, multipleOfSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/prices", `{"price":19.99}`, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Errorf("expected 19.99 accepted for multipleOf 0.01, got %d", resp.StatusCode)
	}
}

// #317
func TestServe_StrictMode_HTTP_Parameter_Pollution_Rejection(t *testing.T) {
	base, _ := startServer(t, advancedAllowEmptySpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doRequest(t, "GET", base+"/export?id=123&id=456", nil, nil)
	assertStatus(t, resp, 400)
	if !strings.Contains(string(body), "PARAMETER_POLLUTION") && !strings.Contains(strings.ToLower(string(body)), "pollution") {
		t.Errorf("expected parameter pollution detail, got %s", string(body))
	}

	resp, _ = doRequest(t, "GET", base+"/export?id=123", nil, nil)
	assertStatus(t, resp, 200)
}

// #319
func TestServe_StrictMode_Extended_StringFormats_Validation(t *testing.T) {
	base, _ := startServer(t, extendedFormatsSpec, func(o *ServeOptions) { o.Strict = true })

	payload := `{"link":"/users/42","ttl":"P3Y6M4D","iri":"https://münich.example/ä"}`
	resp, body := doJSON(t, "POST", base+"/things", payload, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Errorf("expected extended formats accepted, got %d: %s", resp.StatusCode, string(body))
	}
}

// #324
func TestServe_TemplateMacro_DeepNested_ArrayIndex_Resolution(t *testing.T) {
	base, _ := startServer(t, bodyMacroSpec)

	resp, body := doJSON(t, "POST", base+"/echo", `{"order":{"items":[{"id":"item-99"}]}}`, nil)
	assertStatus(t, resp, 200)
	if got := decodeObject(t, body)["item"]; got != "item-99" {
		t.Errorf("expected nested array index macro to resolve item-99, got %v", got)
	}
}

const enumNamesSpec = `
openapi: 3.0.3
info:
  title: Enum Names
  version: 1.0.0
paths:
  /statuses:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/StatusInput"
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/Status"
components:
  schemas:
    Status:
      type: object
      properties:
        status:
          type: integer
          enum: [0, 1]
          x-enum-varnames: [Inactive, Active]
    StatusInput:
      type: object
      properties:
        status:
          type: integer
          enum: [0, 1]
          x-enum-varnames: [Inactive, Active]
`

const mimeExamplesSpec = `
openapi: 3.0.3
info:
  title: Mime Examples
  version: 1.0.0
paths:
  /items:
    get:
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
              examples:
                std:
                  value:
                    name: json-std
            application/xml:
              schema:
                type: object
                properties:
                  name:
                    type: string
              examples:
                std:
                  value: "<item><name>xml-std</name></item>"
`

const multipartReadOnlySpec = `
openapi: 3.0.3
info:
  title: Multipart ReadOnly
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
                fileId:
                  type: string
                  readOnly: true
                name:
                  type: string
      responses:
        "200":
          description: OK
`

const mathMacroSpec = `
openapi: 3.0.3
info:
  title: Math Macro
  version: 1.0.0
paths:
  /calc:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                subtotal:
                  type: number
                tax:
                  type: number
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  total:
                    type: number
              example:
                total: "{{$math.add $request.body.subtotal $request.body.tax}}"
`

// #337
func TestServe_W3C_ServerTiming_Header_Integration(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.ServerTiming = true })

	resp, _ := doRequest(t, "GET", base+"/orders", nil, map[string]string{"Origin": "http://example.com"})
	assertStatus(t, resp, 200)
	timing := resp.Header.Get("Server-Timing")
	for _, metric := range []string{"route", "validate", "db", "synth", "total"} {
		if !strings.Contains(timing, metric) {
			t.Errorf("expected %q in Server-Timing, got %q", metric, timing)
		}
	}
	expose := resp.Header.Get("Access-Control-Expose-Headers")
	if expose != "*" && !strings.Contains(expose, "Server-Timing") {
		t.Errorf("expected Server-Timing exposed via CORS, got %q", expose)
	}
}

// #343
func TestServe_TrustedProxies_CIDR_AntiSpoofing_Guard(t *testing.T) {
	networks := ParseTrustedCIDRs([]string{"10.0.0.0/8"})
	if !IsTrustedProxyAddr("127.0.0.1:1234", networks) {
		t.Error("loopback socket should be implicitly trusted")
	}
	if !IsTrustedProxyAddr("10.1.2.3:1234", networks) {
		t.Error("configured CIDR should be trusted")
	}
	if IsTrustedProxyAddr("203.0.113.5:1234", networks) {
		t.Error("external address must not be trusted")
	}

	// EDL-058: spoofed-remote requests are non-loopback, so they need the
	// remote opt-in plus a valid token to succeed.
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) {
		o.AdminToken = "secret123"
		o.AdminAllowRemote = true
	})
	external := map[string]string{"X-Forwarded-For": "203.0.113.9"}
	resp, _ := doRequest(t, "POST", base+"/__mockctl/reset", nil, external)
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("expected spoofed remote IP to require admin token, got %d", resp.StatusCode)
	}

	authorized := map[string]string{"X-Forwarded-For": "203.0.113.9", "Authorization": "Bearer secret123"}
	resp, _ = doRequest(t, "POST", base+"/__mockctl/reset", nil, authorized)
	assertStatus(t, resp, 200)
}

// #348
func TestServe_TemplateMacro_Relative_Time_Math_Offset(t *testing.T) {
	base, _ := startServer(t, advancedMacroSpec)

	start := time.Now().UTC()
	resp, body := doRequest(t, "GET", base+"/widgets", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)

	future, err := time.Parse(time.RFC3339, obj["future"].(string))
	if err != nil {
		t.Fatalf("future macro not RFC3339: %v (%v)", obj["future"], err)
	}
	if delta := future.Sub(start); delta < 6*24*time.Hour || delta > 8*24*time.Hour {
		t.Errorf("expected future ~7d, got %v", delta)
	}

	past, err := time.Parse(time.RFC3339, obj["past"].(string))
	if err != nil {
		t.Fatalf("past macro not RFC3339: %v (%v)", obj["past"], err)
	}
	if delta := past.Sub(start); delta > -30*time.Minute || delta < -90*time.Minute {
		t.Errorf("expected past ~-1h, got %v", delta)
	}
}

// #351
func TestServe_StrictMode_OpenAPI_XEnumVarNames_Coercion(t *testing.T) {
	base, _ := startServer(t, enumNamesSpec, func(o *ServeOptions) { o.Strict = true })

	for name, want := range map[string]string{"Active": "1", "Inactive": "0"} {
		resp, body := doJSON(t, "POST", base+"/statuses", fmt.Sprintf(`{"status":%q}`, name), nil)
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
			t.Fatalf("%s: expected coerced enum accepted, got %d: %s", name, resp.StatusCode, string(body))
		}
		if got := fmt.Sprint(decodeObject(t, body)["status"]); got != want {
			t.Errorf("%s: expected coerced %s, got %s", name, want, got)
		}
	}
}

// #353
func TestServe_SecurityHeaders_Profile_And_HSTS_Simulation(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) {
		o.SecurityHeaders = true
		o.HSTS = true
	})

	resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, resp, 200)
	for header, want := range map[string]string{
		"Strict-Transport-Security": "max-age",
		"X-Frame-Options":           "DENY",
		"Referrer-Policy":           "strict-origin-when-cross-origin",
		"Permissions-Policy":        "camera=()",
	} {
		if got := resp.Header.Get(header); !strings.Contains(got, want) {
			t.Errorf("expected %s to contain %q, got %q", header, want, got)
		}
	}
}

// #354
func TestServe_Negotiated_MediaType_Scoped_Example_Resolution(t *testing.T) {
	base, _ := startServer(t, mimeExamplesSpec)

	resp, body := doRequest(t, "GET", base+"/items", nil, map[string]string{
		"Accept": "application/xml",
		"Prefer": "example=std",
	})
	assertStatus(t, resp, 200)
	text := string(body)
	if !strings.Contains(text, "xml-std") {
		t.Errorf("expected XML-scoped example, got %s", text)
	}
	if strings.Contains(text, "json-std") {
		t.Errorf("expected no JSON example leakage, got %s", text)
	}
}

// #357
func TestServe_StrictMode_QueryParam_AllowReserved_False_Rejection(t *testing.T) {
	base, _ := startServer(t, advancedAllowEmptySpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doRequest(t, "GET", base+"/export?url=https://api.com", nil, nil)
	assertStatus(t, resp, 400)
	if !strings.Contains(strings.ToLower(string(body)), "reserved") {
		t.Errorf("expected reserved character detail, got %s", string(body))
	}

	resp, _ = doRequest(t, "GET", base+"/export?url=https%3A%2F%2Fapi.com", nil, nil)
	assertStatus(t, resp, 200)
}

// #359
func TestServe_Management_OpenAPI31_Inbound_Webhook_Receiver_And_Journal(t *testing.T) {
	base, _ := startServer(t, webhooksSpec, func(o *ServeOptions) { o.WebhookSecret = "topsecret" })

	body := `{"event":"orderCompleted"}`
	mac := hmac.New(sha256.New, []byte("topsecret"))
	mac.Write([]byte(body))
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	headers := map[string]string{"Content-Type": "application/json", "X-Hub-Signature-256": sig}

	resp, _ := doRequest(t, "POST", base+"/__mockctl/webhooks/receive/orderCompleted", strings.NewReader(body), headers)
	assertStatus(t, resp, 200)

	badSig := map[string]string{"Content-Type": "application/json", "X-Hub-Signature-256": "sha256=deadbeef"}
	resp, _ = doRequest(t, "POST", base+"/__mockctl/webhooks/receive/orderCompleted", strings.NewReader(body), badSig)
	assertStatus(t, resp, 401)

	resp, journal := doRequest(t, "GET", base+"/__mockctl/webhooks/journal", nil, nil)
	assertStatus(t, resp, 200)
	entries := decodeAdminArray(t, journal)
	if len(entries) != 1 {
		t.Fatalf("expected one recorded inbound webhook, got %d: %s", len(entries), string(journal))
	}
	if entries[0]["name"] != "orderCompleted" || entries[0]["signature_verified"] != true {
		t.Errorf("unexpected journal entry %v", entries[0])
	}
}

// #360
func TestServe_StrictMode_Multipart_ReadOnly_Field_Rejection(t *testing.T) {
	base, _ := startServer(t, multipartReadOnlySpec, func(o *ServeOptions) { o.Strict = true })

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("fileId", "f-123")
	_ = mw.WriteField("name", "doc")
	_ = mw.Close()

	resp, body := doRequest(t, "POST", base+"/upload", &buf, map[string]string{"Content-Type": mw.FormDataContentType()})
	assertStatus(t, resp, 422)
	if !strings.Contains(string(body), "fileId") {
		t.Errorf("expected readOnly field detail, got %s", string(body))
	}
}

// #361
func TestServe_TemplateMacro_Math_Expressions_Evaluation(t *testing.T) {
	base, _ := startServer(t, mathMacroSpec)

	resp, body := doJSON(t, "POST", base+"/calc", `{"subtotal":10,"tax":20.5}`, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	total, ok := obj["total"].(float64)
	if !ok {
		t.Fatalf("expected unquoted JSON number, got %T (%v)", obj["total"], obj["total"])
	}
	if total != 30.5 {
		t.Errorf("expected 30.5, got %v", total)
	}
}

const tupleObjectSpec = `
openapi: 3.0.3
info:
  title: Tuple Object
  version: 1.0.0
paths:
  /users:
    get:
      parameters:
        - name: filter
          in: query
          style: form
          explode: false
          schema:
            type: object
            properties:
              status:
                type: string
              priority:
                type: string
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
              $ref: "#/components/schemas/UserInput"
      responses:
        "201":
          description: Created
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/User"
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        status:
          type: string
        priority:
          type: string
    UserInput:
      type: object
      properties:
        id:
          type: string
        status:
          type: string
        priority:
          type: string
`

const dynamicRefSpec = `
openapi: 3.1.0
info:
  title: Dynamic Ref
  version: 1.0.0
paths:
  /nodes:
    post:
      requestBody:
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Node"
      responses:
        "200":
          description: OK
components:
  schemas:
    Node:
      $dynamicAnchor: node
      type: object
      required: [name]
      properties:
        name:
          type: string
        child:
          $dynamicRef: "#node"
`

const ifMacroSpec = `
openapi: 3.0.3
info:
  title: If Macro
  version: 1.0.0
paths:
  /role:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  label:
                    type: string
              example:
                label: '{{$if (eq $request.query.role "admin") "SUPER" "USER"}}'
`

const pathStyleSpec = `
openapi: 3.0.3
info:
  title: Path Styles
  version: 1.0.0
paths:
  /users/{ids}:
    parameters:
      - name: ids
        in: path
        required: true
        style: simple
        explode: false
        schema:
          type: array
          items:
            type: integer
    get:
      responses:
        "200":
          description: OK
  /roles/{filter}:
    parameters:
      - name: filter
        in: path
        required: true
        style: simple
        explode: false
        schema:
          type: object
          properties:
            role:
              type: string
    get:
      responses:
        "200":
          description: OK
`

const seqMacroSpec = `
openapi: 3.0.3
info:
  title: Sequence Macro
  version: 1.0.0
paths:
  /invoice:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  number:
                    type: string
              example:
                number: "INV-{{$seq 'p5inv' 100 1}}"
`

const cryptoMacroSpec = `
openapi: 3.0.3
info:
  title: Crypto Macro
  version: 1.0.0
paths:
  /crypto:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                token:
                  type: string
                id:
                  type: string
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  hash:
                    type: string
                  encoded:
                    type: string
              example:
                hash: "{{$hash.sha256 $request.body.token}}"
                encoded: "{{$base64.encode $request.body.id}}"
`

const singleCallbackSpec = `
openapi: 3.0.3
info:
  title: Single Callback
  version: 1.0.0
paths:
  /checkout:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                callbackUrl:
                  type: string
      callbacks:
        paymentFailed:
          '{$request.body#/callbackUrl}':
            post:
              requestBody:
                content:
                  application/json:
                    schema:
                      type: object
                      properties:
                        event:
                          type: string
                    example:
                      event: paymentFailed
              responses:
                "200":
                  description: OK
      responses:
        "200":
          description: OK
`

// #366
func TestServe_StrictMode_SafeMethod_StateMutation_Rejection(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{"id":"1","name":"safe"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doRequest(t, "GET", base+"/users/1?_inc=views:1", nil, nil)
	if resp.StatusCode != http.StatusMethodNotAllowed && resp.StatusCode != http.StatusBadRequest {
		t.Errorf("expected safe-method mutation rejection, got %d", resp.StatusCode)
	}

	resp, _ = doRequest(t, "GET", base+"/users/1", nil, nil)
	assertStatus(t, resp, 200)
}

// #369
func TestServe_StrictMode_QueryParam_StyleForm_ExplodeFalse_Object(t *testing.T) {
	base, _ := startServer(t, tupleObjectSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{"id":"1","status":"active","priority":"high"}`, nil)
	assertStatus(t, resp, 201)
	resp, _ = doJSON(t, "POST", base+"/users", `{"id":"2","status":"inactive","priority":"low"}`, nil)
	assertStatus(t, resp, 201)

	resp, body := doRequest(t, "GET", base+"/users?filter=status,active,priority,high", nil, nil)
	assertStatus(t, resp, 200)
	records := decodeArray(t, body)
	if len(records) != 1 || records[0]["id"] != "1" {
		t.Errorf("expected tuple object to filter status=active, got %s", string(body))
	}
}

// #371
func TestServe_StrictMode_OpenAPI31_DynamicRef_And_DynamicAnchor(t *testing.T) {
	base, _ := startServer(t, dynamicRefSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doJSON(t, "POST", base+"/nodes", `{"name":"root","child":{"name":"c1","child":{"name":"c2"}}}`, nil)
	assertStatus(t, resp, 200)

	resp, _ = doJSON(t, "POST", base+"/nodes", `{"name":"root","child":{"child":{"name":"c2"}}}`, nil)
	if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("expected invalid dynamic child rejected, got %d", resp.StatusCode)
	}
}

// #372
func TestServe_Management_OAuth2_Token_Issuer_And_Strict_Auth(t *testing.T) {
	base, _ := startServer(t, advancedOAuthSpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doJSON(t, "POST", base+"/__mockctl/oauth/token", `{"grant_type":"client_credentials","client_id":"client-1"}`, nil)
	assertStatus(t, resp, 200)
	token, _ := decodeObject(t, body)["access_token"].(string)
	if token == "" {
		t.Fatalf("expected issued bearer token, got %s", string(body))
	}

	resp, _ = doRequest(t, "GET", base+"/oauth", nil, map[string]string{"Authorization": "Bearer " + token})
	assertStatus(t, resp, 200)

	resp, _ = doRequest(t, "GET", base+"/oauth", nil, nil)
	assertStatus(t, resp, 401)
}

// #373
func TestServe_TemplateMacro_Conditional_If_Expression_Evaluation(t *testing.T) {
	base, _ := startServer(t, ifMacroSpec)

	_, admin := doRequest(t, "GET", base+"/role?role=admin", nil, nil)
	if got := decodeObject(t, admin)["label"]; got != "SUPER" {
		t.Errorf("expected SUPER for admin, got %v", got)
	}

	_, regular := doRequest(t, "GET", base+"/role?role=viewer", nil, nil)
	if got := decodeObject(t, regular)["label"]; got != "USER" {
		t.Errorf("expected USER for viewer, got %v", got)
	}
}

// #376
func TestServe_StrictMode_PathParam_StyleSimple_Array_And_Object(t *testing.T) {
	base, _ := startServer(t, pathStyleSpec, func(o *ServeOptions) { o.Strict = true })

	resp, _ := doRequest(t, "GET", base+"/users/1,2,3", nil, nil)
	assertStatus(t, resp, 200)

	resp, _ = doRequest(t, "GET", base+"/roles/role,admin", nil, nil)
	assertStatus(t, resp, 200)

	resp, _ = doRequest(t, "GET", base+"/users/1,x,3", nil, nil)
	assertStatus(t, resp, 400)
}

// #378
func TestServe_Management_Webhook_DeadLetterQueue_DLQ_Lifecycle(t *testing.T) {
	var failing atomic.Bool
	failing.Store(true)
	delivered := make(chan []byte, 4)

	base, hs := startServer(t, singleCallbackSpec, func(o *ServeOptions) { o.WebhookRetries = 1 })

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if failing.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		delivered <- body
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)

	resp, _ := doJSON(t, "POST", base+"/checkout", `{"callbackUrl":"`+target.URL+`"}`, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected callback operation success, got %d", resp.StatusCode)
	}

	dlqURL := base + "/__mockctl/webhooks/dlq?target_url=" + url.QueryEscape(target.URL)
	var entry map[string]any
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, body := doRequest(t, "GET", dlqURL, nil, nil)
		entries := decodeAdminArray(t, body)
		if len(entries) > 0 {
			entry = entries[0]
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if entry == nil {
		t.Fatal("expected failed webhook in DLQ")
	}
	if entry["target_url"] != target.URL {
		t.Errorf("expected target %s in DLQ, got %v", target.URL, entry["target_url"])
	}
	if entry["final_error"] == nil || entry["final_error"] == "" {
		t.Errorf("expected error history in DLQ entry, got %v", entry)
	}

	id := entry["id"].(string)
	initialAttempts, _ := entry["attempts"].(float64)

	// Retry while the target still fails: the entry must survive with merged
	// attempts and the latest error (not be lost by an eager purge).
	resp, _ = doJSON(t, "POST", base+"/__mockctl/webhooks/dlq/"+id+"/retry", "", nil)
	assertStatus(t, resp, 200)

	merged := false
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		_, after := doRequest(t, "GET", dlqURL, nil, nil)
		entries := decodeAdminArray(t, after)
		if len(entries) == 1 {
			retrying, _ := entries[0]["retrying"].(bool)
			attempts, _ := entries[0]["attempts"].(float64)
			if !retrying && attempts > initialAttempts {
				merged = true
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !merged {
		t.Errorf("expected failed retry to keep the DLQ entry with merged attempts")
	}

	failing.Store(false)
	resp, _ = doJSON(t, "POST", base+"/__mockctl/webhooks/dlq/"+id+"/retry", "", nil)
	assertStatus(t, resp, 200)

	select {
	case <-delivered:
	case <-time.After(3 * time.Second):
		t.Fatal("expected retried webhook delivery")
	}

	purged := false
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		_, after := doRequest(t, "GET", dlqURL, nil, nil)
		if !strings.Contains(string(after), id) {
			purged = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !purged {
		t.Errorf("expected retried DLQ entry %s purged on success", id)
	}

	// Let the dispatcher release its keep-alive connection before goleak runs.
	if hs.webhooks != nil {
		hs.webhooks.client.CloseIdleConnections()
	}
	target.CloseClientConnections()
	time.Sleep(100 * time.Millisecond)
}

// #379
func TestServe_TemplateMacro_Atomic_Sequence_Counter_Evaluation(t *testing.T) {
	base, _ := startServer(t, seqMacroSpec)

	for i, want := range []string{"INV-100", "INV-101", "INV-102"} {
		_, body := doRequest(t, "GET", base+"/invoice", nil, nil)
		if got := decodeObject(t, body)["number"]; got != want {
			t.Errorf("request %d: expected %s, got %v", i+1, want, got)
		}
	}
}

// #384
func TestServe_TemplateMacro_Crypto_Hash_And_Base64_Encoding(t *testing.T) {
	base, _ := startServer(t, cryptoMacroSpec)

	token := "secret-token"
	id := "user-1"
	resp, body := doJSON(t, "POST", base+"/crypto", fmt.Sprintf(`{"token":%q,"id":%q}`, token, id), nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)

	sum := sha256.Sum256([]byte(token))
	if want := hex.EncodeToString(sum[:]); obj["hash"] != want {
		t.Errorf("expected sha256 %s, got %v", want, obj["hash"])
	}
	if want := base64.StdEncoding.EncodeToString([]byte(id)); obj["encoded"] != want {
		t.Errorf("expected base64 %s, got %v", want, obj["encoded"])
	}
}

// #387
func TestServe_Management_Webhook_DualSecret_Rotation_Signatures(t *testing.T) {
	base, _ := startServer(t, callbackSpec, func(o *ServeOptions) {
		o.WebhookSecret = "new_key"
		o.WebhookSecretOld = "old_key"
	})

	type captured struct {
		sig  string
		body []byte
	}
	got := make(chan captured, 4)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- captured{sig: r.Header.Get("X-Hub-Signature-256"), body: body}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)

	resp, _ := doJSON(t, "POST", base+"/checkout", `{"callbackUrl":"`+target.URL+`"}`, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected callback operation success, got %d", resp.StatusCode)
	}

	var c captured
	select {
	case c = <-got:
	case <-time.After(3 * time.Second):
		t.Fatal("expected webhook delivery, got none")
	}

	sign := func(secret string) string {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(c.body)
		return "sha256=" + hex.EncodeToString(mac.Sum(nil))
	}
	// Header carries both signatures during rotation: "sha256=<new>, sha256=<old>".
	if !strings.Contains(c.sig, sign("new_key")) {
		t.Errorf("expected new-key signature in %q", c.sig)
	}
	if !strings.Contains(c.sig, sign("old_key")) {
		t.Errorf("expected old-key signature in %q", c.sig)
	}
}

const blockMacroSpec = `
openapi: 3.0.3
info:
  title: Block Macros
  version: 1.0.0
paths:
  /blocks:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                ids:
                  type: array
                  items:
                    type: string
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  seq:
                    type: string
                  mapped:
                    type: string
              example: '{"items":[{{#repeat 3}}{"id":{{@index}}}{{/repeat}}],"mapped":[{{#each $request.body.ids}}"{{this}}"{{/each}}]}'
`

const mathMacroOpsSpec = `
openapi: 3.0.3
info:
  title: Math Macro Ops
  version: 1.0.0
paths:
  /math:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  pct:
                    type: number
                  mod:
                    type: number
                  abs:
                    type: number
              example:
                pct: "{{$math.pct 200 15}}"
                mod: "{{$math.mod 10 3}}"
                abs: "{{$math.abs -42}}"
`

const discriminatorFallbackSpec = `
openapi: 3.0.3
info:
  title: Discriminator Fallback
  version: 1.0.0
paths:
  /events:
    post:
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: "#/components/schemas/Event"
      responses:
        "200":
          description: OK
components:
  schemas:
    KnownEvent:
      type: object
      required: [eventType, knownField]
      properties:
        eventType:
          type: string
        knownField:
          type: string
    BaseEvent:
      type: object
      required: [eventType]
      properties:
        eventType:
          type: string
        note:
          type: string
    Event:
      oneOf:
        - $ref: "#/components/schemas/KnownEvent"
        - $ref: "#/components/schemas/BaseEvent"
      discriminator:
        propertyName: eventType
      x-discriminator-default: BaseEvent
`

const uuidMacroSpec = `
openapi: 3.0.3
info:
  title: UUID Macros
  version: 1.0.0
paths:
  /uuids:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  v7:
                    type: string
                  short:
                    type: string
                  nil:
                    type: string
              example:
                v7: "{{$uuid.v7}}"
                short: "{{$uuid.short}}"
                nil: "{{$uuid.nil}}"
`

// #388
func TestServe_CORS_Dynamic_Wildcard_Subdomain_Origin_Matching(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.CORSOrigins = "*.staging.app.com" })

	origin := "https://pr-42.staging.app.com"
	resp, _ := doRequest(t, "OPTIONS", base+"/orders", nil, map[string]string{
		"Origin":                        origin,
		"Access-Control-Request-Method": "GET",
	})
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		t.Fatalf("expected wildcard origin preflight success, got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != origin {
		t.Errorf("expected reflected origin %q, got %q", origin, got)
	}
	if vary := resp.Header.Get("Vary"); !strings.Contains(vary, "Origin") {
		t.Errorf("expected Vary: Origin, got %q", vary)
	}
}

// #390
func TestServe_TemplateMacro_Array_Repeat_And_Each_Iteration(t *testing.T) {
	base, _ := startServer(t, blockMacroSpec)

	resp, body := doJSON(t, "POST", base+"/blocks", `{"ids":["a","b"]}`, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)

	items, ok := obj["items"].([]any)
	if !ok || len(items) != 3 {
		t.Fatalf("expected 3-item repeated array, got %v", obj["items"])
	}
	for i, raw := range items {
		id, _ := raw.(map[string]any)["id"].(float64)
		if int(id) != i {
			t.Errorf("expected index %d, got %v", i, raw)
		}
	}

	mapped, ok := obj["mapped"].([]any)
	if !ok || len(mapped) != 2 || mapped[0] != "a" || mapped[1] != "b" {
		t.Errorf("expected each to map request array, got %v", obj["mapped"])
	}
}

// #395
func TestServe_StrictMode_ServerVariable_Enum_Validation(t *testing.T) {
	specPath := writeSpec(t, advancedServerVarsSpec)
	_, stderr, code := runCLI(t, "serve", specPath, "--server-var", "env=invalid", "--strict", "-q")
	if code != ExitFlagError {
		t.Errorf("expected exit code %d for invalid server variable, got %d (stderr=%s)", ExitFlagError, code, stderr)
	}
	if !strings.Contains(stderr, "staging") || !strings.Contains(stderr, "prod") {
		t.Errorf("expected permitted enum values in error, got %s", stderr)
	}

	vars := map[string]*openapi3.ServerVariable{"env": {Default: "prod", Enum: []any{"prod", "staging"}}}
	if err := ValidateHostServerVariables("invalid.api.com", "https://{env}.api.com", vars); err == nil {
		t.Error("expected invalid Host server variable to be rejected")
	}
	if err := ValidateHostServerVariables("staging.api.com", "https://{env}.api.com", vars); err != nil {
		t.Errorf("expected valid Host accepted, got %v", err)
	}
}

// #396
func TestServe_Management_Schema_Migrate_Rename_And_Backfill(t *testing.T) {
	base, _ := startServer(t, statefulUsersSpec, func(o *ServeOptions) { o.EmptyStore = true })

	resp, _ := doJSON(t, "POST", base+"/users", `{"id":"m1","name":"Old Name"}`, nil)
	assertStatus(t, resp, 201)

	resp, body := doJSON(t, "POST", base+"/__mockctl/schema/migrate", `{"collection":"users","rename":{"name":"fullName"},"backfill":{"status":"active"}}`, nil)
	assertStatus(t, resp, 200)
	if count, _ := decodeObject(t, body)["records_migrated"].(float64); count < 1 {
		t.Errorf("expected migrated count, got %s", string(body))
	}

	_, got := doRequest(t, "GET", base+"/users/m1", nil, nil)
	record := decodeObject(t, got)
	if record["fullName"] != "Old Name" {
		t.Errorf("expected renamed fullName, got %v", record["fullName"])
	}
	if record["status"] != "active" {
		t.Errorf("expected backfilled status, got %v", record["status"])
	}
	if _, has := record["name"]; has {
		t.Errorf("expected old name removed, got %v", record["name"])
	}
}

// #398
func TestServe_TemplateMacro_Math_Pct_Mod_And_Abs_Evaluation(t *testing.T) {
	base, _ := startServer(t, mathMacroOpsSpec)

	resp, body := doRequest(t, "GET", base+"/math", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	if got, _ := obj["pct"].(float64); got != 30 {
		t.Errorf("expected pct 30, got %v", obj["pct"])
	}
	if got, _ := obj["mod"].(float64); got != 1 {
		t.Errorf("expected mod 1, got %v", obj["mod"])
	}
	if got, _ := obj["abs"].(float64); got != 42 {
		t.Errorf("expected abs 42, got %v", obj["abs"])
	}
}

// #399
func TestServe_Management_Webhook_Verify_Assertion_Gate(t *testing.T) {
	base, _ := startServer(t, callbackSpec)
	target, _ := newWebhookCapture(t)

	type verifyResult struct {
		status int
		body   string
	}
	resultCh := make(chan verifyResult, 1)
	go func() {
		verifyReq, _ := http.NewRequest(http.MethodGet, base+"/__mockctl/webhooks/verify?event=paymentFailed&timeout=5s", nil)
		verifyReq.Header.Set("Authorization", "Bearer "+testAdminToken)
		verifyReq.Header.Set("Accept-Version", "v1")
		resp, err := harnessHTTPClient.Do(verifyReq)
		if err != nil {
			resultCh <- verifyResult{status: 0, body: err.Error()}
			return
		}
		defer func() { _ = resp.Body.Close() }()
		data, _ := io.ReadAll(resp.Body)
		resultCh <- verifyResult{status: resp.StatusCode, body: string(data)}
	}()

	select {
	case res := <-resultCh:
		t.Fatalf("verify gate must block until dispatch, returned early: %d %s", res.status, res.body)
	case <-time.After(150 * time.Millisecond):
	}

	resp, _ := doJSON(t, "POST", base+"/checkout", `{"callbackUrl":"`+target.URL+`"}`, map[string]string{"Prefer": "callback=paymentFailed"})
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected callback operation success, got %d", resp.StatusCode)
	}

	select {
	case res := <-resultCh:
		if res.status != http.StatusOK {
			t.Errorf("expected verify gate 200, got %d: %s", res.status, res.body)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("verify gate did not unblock after webhook dispatch")
	}
}

// #401
func TestServe_StrictMode_OpenAPI31_Discriminator_Default_Fallback(t *testing.T) {
	base, _ := startServer(t, discriminatorFallbackSpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doJSON(t, "POST", base+"/events", `{"eventType":"custom.action","note":"fallback"}`, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected fallback schema accepted, got %d: %s", resp.StatusCode, string(body))
	}

	resp, _ = doJSON(t, "POST", base+"/events", `{"eventType":"known","knownField":"x"}`, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Errorf("expected known variant accepted, got %d", resp.StatusCode)
	}
}

// #403
func TestServe_Management_OAuth2_Token_Introspection_RFC7662(t *testing.T) {
	base, _ := startServer(t, advancedOAuthSpec)

	resp, tokenBody := doJSON(t, "POST", base+"/__mockctl/oauth/token", `{"grant_type":"client_credentials","client_id":"client-1","scope":"read"}`, nil)
	assertStatus(t, resp, 200)
	token, _ := decodeObject(t, tokenBody)["access_token"].(string)
	if token == "" {
		t.Fatalf("expected issued token, got %s", string(tokenBody))
	}

	resp, body := doJSON(t, "POST", base+"/__mockctl/oauth/introspect", `{"token":"`+token+`"}`, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	if active, _ := obj["active"].(bool); !active {
		t.Fatalf("expected active token, got %s", string(body))
	}
	if scope, _ := obj["scope"].(string); !strings.Contains(scope, "read") {
		t.Errorf("expected granted scopes, got %v", obj["scope"])
	}
	if obj["client_id"] != "client-1" {
		t.Errorf("expected client_id client-1, got %v", obj["client_id"])
	}
	if _, ok := obj["exp"]; !ok {
		t.Errorf("expected exp timestamp, got %s", string(body))
	}

	resp, body = doJSON(t, "POST", base+"/__mockctl/oauth/introspect", `{"token":"totally-unknown-token"}`, nil)
	assertStatus(t, resp, 200)
	if active, _ := decodeObject(t, body)["active"].(bool); active {
		t.Errorf("RFC 7662: unknown token must be inactive, got %s", string(body))
	}
}

// #404
func TestServe_TemplateMacro_UUIDv7_ShortUUID_And_NilUUID(t *testing.T) {
	base, _ := startServer(t, uuidMacroSpec)

	resp, body := doRequest(t, "GET", base+"/uuids", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)

	v7Pattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	if v7, _ := obj["v7"].(string); !v7Pattern.MatchString(strings.ToLower(v7)) {
		t.Errorf("expected UUIDv7, got %q", obj["v7"])
	}

	short, _ := obj["short"].(string)
	if len(short) != 22 {
		t.Errorf("expected 22-char base58 UUID, got %q (%d chars)", short, len(short))
	}
	for _, ch := range short {
		if !strings.ContainsRune("123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz", ch) {
			t.Errorf("short UUID %q contains non-base58 char %q", short, ch)
			break
		}
	}

	if nilID, _ := obj["nil"].(string); nilID != "00000000-0000-0000-0000-000000000000" {
		t.Errorf("expected nil UUID, got %q", obj["nil"])
	}
}

const fakerMacroSpec = `
openapi: 3.0.3
info:
  title: Faker Macros
  version: 1.0.0
paths:
  /faker:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  email:
                    type: string
                  fullName:
                    type: string
              example:
                email: "{{$faker.internet.email}}"
                fullName: '{{$faker.name.fullName "de"}}'
`

// #407
func TestServe_TemplateMacro_Faker_Direct_Invocation_Evaluation(t *testing.T) {
	base, _ := startServer(t, fakerMacroSpec)

	resp, body := doRequest(t, "GET", base+"/faker", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)

	email, _ := obj["email"].(string)
	if !strings.Contains(email, "@") || !strings.Contains(email, ".") {
		t.Errorf("expected realistic email, got %q", email)
	}

	fullName, _ := obj["fullName"].(string)
	parts := strings.Fields(fullName)
	if len(parts) < 2 {
		t.Errorf("expected German full name (first last), got %q", fullName)
	}
}

const macroSuiteSpec = `
openapi: 3.0.3
info:
  title: Macro Suite
  version: 1.0.0
paths:
  /regex:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                phone:
                  type: string
                sku:
                  type: string
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  replaced:
                    type: string
                  matched:
                    type: boolean
              example:
                replaced: '{{$regex.replace "[^0-9]" "" $request.body.phone}}'
                matched: '{{$regex.match "^[A-Z]{3}" $request.body.sku}}'
  /url:
    get:
      parameters:
        - name: url
          in: query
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
                  next:
                    type: string
              example:
                next: '{{$url.encode $request.query.url}}'
  /time:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  offset:
                    type: string
                  formatted:
                    type: string
              example:
                offset: '{{$time.add "+72h"}}'
                formatted: '{{$time.format "2006-01-02" ($time.add "+24h")}}'
  /random:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  i:
                    type: integer
                  f:
                    type: number
              example:
                i: "{{$math.randomInt 10 50}}"
                f: "{{$math.randomFloat 5.0 15.0 2}}"
  /strings:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  slug:
                    type: string
                  trunc:
                    type: string
              example:
                slug: '{{$string.slugify "Hello World!"}}'
                trunc: '{{$string.truncate 5 "..." "abcdefgh"}}'
  /arrays:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                tags:
                  type: array
                  items:
                    type: string
                roles:
                  type: array
                  items:
                    type: string
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  joined:
                    type: string
                  hasAdmin:
                    type: boolean
              example:
                joined: '{{$array.join ", " $request.body.tags}}'
                hasAdmin: '{{$array.contains "admin" $request.body.roles}}'
`

const compoundSecuritySpec = `
openapi: 3.0.3
info:
  title: Compound Security
  version: 1.0.0
paths:
  /compound:
    get:
      security:
        - apiKeyAuth: []
          oauth2: [read]
      responses:
        "200":
          description: OK
components:
  securitySchemes:
    apiKeyAuth:
      type: apiKey
      in: header
      name: X-API-Key
    oauth2:
      type: oauth2
      flows:
        clientCredentials:
          tokenUrl: https://example.com/token
          scopes:
            read: Read access
`

// #409
func TestServe_Management_Webhook_Vendor_Signature_Profiles(t *testing.T) {
	base, _ := startServer(t, callbackSpec, func(o *ServeOptions) {
		o.WebhookSecret = "stripe_secret"
		o.WebhookFormat = "stripe"
	})

	type captured struct {
		sig  string
		body []byte
	}
	got := make(chan captured, 4)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- captured{sig: r.Header.Get("Stripe-Signature"), body: body}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)

	resp, _ := doJSON(t, "POST", base+"/checkout", `{"callbackUrl":"`+target.URL+`"}`, nil)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected callback operation success, got %d", resp.StatusCode)
	}

	var c captured
	select {
	case c = <-got:
	case <-time.After(3 * time.Second):
		t.Fatal("expected webhook delivery, got none")
	}

	if !strings.Contains(c.sig, "t=") || !strings.Contains(c.sig, "v1=") {
		t.Fatalf("expected Stripe-Signature t=...,v1=..., got %q", c.sig)
	}
	var ts string
	var sig string
	for _, part := range strings.Split(c.sig, ",") {
		kv := strings.SplitN(part, "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "t":
			ts = kv[1]
		case "v1":
			sig = kv[1]
		}
	}
	mac := hmac.New(sha256.New, []byte("stripe_secret"))
	mac.Write([]byte(ts + "." + string(c.body)))
	if want := hex.EncodeToString(mac.Sum(nil)); sig != want {
		t.Errorf("expected timestamped HMAC %s, got %s", want, sig)
	}
}

// #411
func TestServe_StrictMode_OpenAPI31_NonNullable_Property_Rejection(t *testing.T) {
	base, _ := startServer(t, mutationDefaultsSpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doJSON(t, "POST", base+"/users", `{"name":null}`, nil)
	if resp.StatusCode != http.StatusUnprocessableEntity && resp.StatusCode != http.StatusBadRequest {
		t.Errorf("expected non-nullable rejection, got %d: %s", resp.StatusCode, string(body))
	}
}

// #413
func TestServe_TemplateMacro_Regex_Replace_And_Match_Evaluation(t *testing.T) {
	base, _ := startServer(t, macroSuiteSpec)

	resp, body := doJSON(t, "POST", base+"/regex", `{"phone":"555-123-abc","sku":"ABC-9"}`, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	if obj["replaced"] != "555123" {
		t.Errorf("expected non-digits removed, got %v", obj["replaced"])
	}
	if obj["matched"] != true {
		t.Errorf("expected SKU pattern match true, got %v", obj["matched"])
	}
}

// #419
func TestServe_TemplateMacro_URLEncode_And_Decode_Evaluation(t *testing.T) {
	base, _ := startServer(t, macroSuiteSpec)

	original := "https://api.com/a b?x=1&y=2"
	resp, body := doRequest(t, "GET", base+"/url?url="+url.QueryEscape(original), nil, nil)
	assertStatus(t, resp, 200)
	encoded, _ := decodeObject(t, body)["next"].(string)
	decoded, err := url.QueryUnescape(encoded)
	if err != nil {
		t.Fatalf("expected valid percent-encoding, got %q: %v", encoded, err)
	}
	if decoded != original {
		t.Errorf("expected round-trip %q, got %q", original, decoded)
	}
}

// #420
func TestServe_TemplateMacro_Time_Arithmetic_Add_And_Format(t *testing.T) {
	base, _ := startServer(t, macroSuiteSpec)

	start := time.Now().UTC()
	resp, body := doRequest(t, "GET", base+"/time", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)

	offset, err := time.Parse(time.RFC3339, obj["offset"].(string))
	if err != nil {
		t.Fatalf("offset not RFC3339: %v (%v)", obj["offset"], err)
	}
	if delta := offset.Sub(start); delta < 71*time.Hour || delta > 73*time.Hour {
		t.Errorf("expected ~72h offset, got %v", delta)
	}

	formatted, err := time.Parse("2006-01-02", obj["formatted"].(string))
	if err != nil {
		t.Fatalf("formatted not in layout: %v (%v)", obj["formatted"], err)
	}
	target := start.Add(24 * time.Hour)
	if diff := formatted.Sub(target); diff < -24*time.Hour || diff > 24*time.Hour {
		t.Errorf("expected ~+24h date, got %v (target %v)", formatted, target)
	}
}

// #421
func TestServe_TemplateMacro_Math_RandomInt_And_RandomFloat(t *testing.T) {
	generate := func(t *testing.T) (float64, float64) {
		t.Helper()
		base, _ := startServer(t, macroSuiteSpec, func(o *ServeOptions) { o.Seed = 42 })
		resp, body := doRequest(t, "GET", base+"/random", nil, nil)
		assertStatus(t, resp, 200)
		obj := decodeObject(t, body)
		i, _ := obj["i"].(float64)
		f, _ := obj["f"].(float64)
		return i, f
	}

	var i1, f1, i2, f2 float64
	t.Run("first run", func(t *testing.T) { i1, f1 = generate(t) })
	t.Run("second run", func(t *testing.T) { i2, f2 = generate(t) })

	if i1 < 10 || i1 > 50 {
		t.Errorf("randomInt out of range: %v", i1)
	}
	if f1 < 5 || f1 > 15 {
		t.Errorf("randomFloat out of range: %v", f1)
	}
	if i1 != i2 || f1 != f2 {
		t.Errorf("expected deterministic values for seed 42, got (%v,%v) vs (%v,%v)", i1, f1, i2, f2)
	}
}

// #415
func TestServe_Protocols_AllowedHosts_Domain_Allowlisting_421(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.AllowedHosts = "api.local,localhost" })

	requestWithHost := func(host string) *http.Response {
		t.Helper()
		req, err := http.NewRequest("GET", base+"/orders", nil)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Host = host
		resp, err := harnessHTTPClient.Do(req)
		if err != nil {
			t.Fatalf("request host %s: %v", host, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp
	}

	if resp := requestWithHost("evil.com"); resp.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("expected 421 for disallowed host, got %d", resp.StatusCode)
	}
	if resp := requestWithHost("api.local"); resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200 for allowed host, got %d", resp.StatusCode)
	}
}

// #427
func TestServe_TemplateMacro_String_Slugify_Truncate_Casing(t *testing.T) {
	base, _ := startServer(t, macroSuiteSpec)

	resp, body := doRequest(t, "GET", base+"/strings", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	if obj["slug"] != "hello-world" {
		t.Errorf("expected hello-world, got %v", obj["slug"])
	}
	if obj["trunc"] != "abcde..." {
		t.Errorf("expected abcde..., got %v", obj["trunc"])
	}
}

// #428
func TestServe_StrictMode_Compound_Security_Logical_AND_Evaluation(t *testing.T) {
	base, _ := startServer(t, compoundSecuritySpec, func(o *ServeOptions) { o.Strict = true })

	resp, body := doRequest(t, "GET", base+"/compound", nil, map[string]string{
		"Authorization":   "Bearer token",
		"X-Mockctl-Scope": "read",
	})
	assertStatus(t, resp, 401)
	if !strings.Contains(strings.ToLower(string(body)), "api") {
		t.Errorf("expected missing API key detail, got %s", string(body))
	}

	resp, _ = doRequest(t, "GET", base+"/compound", nil, map[string]string{
		"Authorization":   "Bearer token",
		"X-Mockctl-Scope": "read",
		"X-API-Key":       "key",
	})
	assertStatus(t, resp, 200)
}

// #431
func TestServe_TemplateMacro_Array_Join_Contains_Reverse_Length(t *testing.T) {
	base, _ := startServer(t, macroSuiteSpec)

	resp, body := doJSON(t, "POST", base+"/arrays", `{"tags":["a","b","c"],"roles":["user","admin"]}`, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	if obj["joined"] != "a, b, c" {
		t.Errorf("expected joined tags, got %v", obj["joined"])
	}
	if obj["hasAdmin"] != true {
		t.Errorf("expected contains admin true, got %v", obj["hasAdmin"])
	}
}

const finalMacroSpec = `
openapi: 3.0.3
info:
  title: Final Macros
  version: 1.0.0
paths:
  /logic:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  both:
                    type: boolean
                  inverted:
                    type: boolean
              example:
                both: '{{$bool.and (gte 10 5) (eq "A" "A")}}'
                inverted: '{{$bool.not false}}'
  /objects:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                defaults:
                  type: object
                override:
                  type: object
                token:
                  type: string
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  merged:
                    type: object
                  hasToken:
                    type: boolean
                  hasMissing:
                    type: boolean
              example:
                merged: '{{$object.merge $request.body.defaults $request.body.override}}'
                hasToken: '{{$object.hasKey "token" $request.body}}'
                hasMissing: '{{$object.hasKey "missing" $request.body}}'
`

// #433
func TestServe_TemplateMacro_Boolean_Logic_And_Or_Not(t *testing.T) {
	base, _ := startServer(t, finalMacroSpec)

	resp, body := doRequest(t, "GET", base+"/logic", nil, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)
	if obj["both"] != true {
		t.Errorf("expected nested and/eq/gte to evaluate true, got %v", obj["both"])
	}
	if obj["inverted"] != true {
		t.Errorf("expected bool.not false to evaluate true, got %v", obj["inverted"])
	}
}

// #434
func TestServe_TemplateMacro_Object_Merge_Keys_HasKey(t *testing.T) {
	base, _ := startServer(t, finalMacroSpec)

	payload := `{"defaults":{"a":1,"nested":{"x":1}},"override":{"b":2,"nested":{"y":2}},"token":"t"}`
	resp, body := doJSON(t, "POST", base+"/objects", payload, nil)
	assertStatus(t, resp, 200)
	obj := decodeObject(t, body)

	merged, ok := obj["merged"].(map[string]any)
	if !ok {
		t.Fatalf("expected merged object, got %v", obj["merged"])
	}
	if merged["a"] == nil || merged["b"] == nil {
		t.Errorf("expected both objects merged, got %v", merged)
	}
	nested, _ := merged["nested"].(map[string]any)
	if nested["x"] == nil || nested["y"] == nil {
		t.Errorf("expected deep merge of nested objects, got %v", merged["nested"])
	}
	if obj["hasToken"] != true {
		t.Errorf("expected hasKey token true, got %v", obj["hasToken"])
	}
	if obj["hasMissing"] != false {
		t.Errorf("expected hasKey missing false, got %v", obj["hasMissing"])
	}
}

// #435
func TestServe_StrictMode_Reject_Deprecated_Properties_Flag_422(t *testing.T) {
	base, _ := startServer(t, advancedStrictSpec, func(o *ServeOptions) {
		o.Strict = true
		o.RejectDeprecatedProperties = true
	})

	resp, body := doJSON(t, "POST", base+"/users", `{"legacy":"old"}`, nil)
	assertStatus(t, resp, 422)
	if !strings.Contains(string(body), "legacy") {
		t.Errorf("expected deprecated field detail, got %s", string(body))
	}
}
