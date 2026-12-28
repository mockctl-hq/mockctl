//go:build integration

package app

import (
	"context"
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

const randomProbeSpec = `
openapi: 3.0.3
info:
  title: PRNG Probe
  version: 1.0.0
paths:
  /probe:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  value:
                    type: integer
              example:
                value: "{{$math.randomInt 1 1000000}}"
`

func probeValue(t *testing.T, base string) int {
	t.Helper()
	resp, body := doRequest(t, "GET", base+"/probe", nil, nil)
	assertStatus(t, resp, 200)
	v, ok := decodeObject(t, body)["value"].(float64)
	if !ok {
		t.Fatalf("expected numeric probe value, got %s", string(body))
	}
	return int(v)
}

func TestServe_DeterministicPRNG_ReSeedingOnReset(t *testing.T) {
	base, _ := startServer(t, randomProbeSpec)

	first, second := probeValue(t, base), probeValue(t, base)
	if first == second {
		t.Fatalf("expected advancing PRNG sequence, got %d twice", first)
	}

	resp, _ := doRequest(t, "POST", base+"/__mockctl/reset", nil, nil)
	assertStatus(t, resp, 200)

	if got := probeValue(t, base); got != first {
		t.Errorf("after reset expected sequence to restart at %d, got %d", first, got)
	}
	if got := probeValue(t, base); got != second {
		t.Errorf("after reset expected second value %d, got %d", second, got)
	}
}

func stripOrderFields(records []map[string]any, fields ...string) []map[string]any {
	out := make([]map[string]any, 0, len(records))
	for _, rec := range records {
		clone := make(map[string]any, len(rec))
		for k, v := range rec {
			clone[k] = v
		}
		for _, f := range fields {
			delete(clone, f)
		}
		out = append(out, clone)
	}
	return out
}

const deterministicSpec = `
openapi: 3.0.3
info:
  title: Determinism API
  version: 1.0.0
paths:
  /events:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  $ref: "#/components/schemas/Event"
components:
  schemas:
    Event:
      type: object
      properties:
        id:
          type: string
          format: uuid
        amount:
          type: number
`

func TestServe_DeterministicSeed(t *testing.T) {
	base1, hs1 := startServer(t, deterministicSpec)
	_, body1 := doRequest(t, "GET", base1+"/events", nil, nil)
	first := stripOrderFields(decodeArray(t, body1), "createdAt", "updatedAt")

	base2, hs2 := startServer(t, deterministicSpec)
	_, body2 := doRequest(t, "GET", base2+"/events", nil, nil)
	second := stripOrderFields(decodeArray(t, body2), "createdAt", "updatedAt")

	_ = hs1.Shutdown(context.Background())
	_ = hs2.Shutdown(context.Background())

	if len(first) == 0 || len(first) != len(second) {
		t.Fatalf("expected equal non-empty seeded collections, got %d and %d", len(first), len(second))
	}
	if !reflect.DeepEqual(first, second) {
		t.Errorf("same --seed produced different mock data:\n%v\n%v", first, second)
	}
}

func TestServe_MaxBytesReader_PayloadTooLarge(t *testing.T) {
	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.MaxBodyBytes = 64 })

	resp, _ := doJSON(t, "POST", base+"/orders", `{"name":"`+strings.Repeat("x", 500)+`"}`, nil)
	assertStatus(t, resp, 413)
}

func TestServe_MockGenerator_RecursionDepthLimit(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Recursive
  version: 1.0.0
paths:
  /folders:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/Folder'
components:
  schemas:
    Folder:
      type: object
      properties:
        id:
          type: string
        name:
          type: string
        subfolders:
          type: array
          items:
            $ref: '#/components/schemas/Folder'
`
	base, _ := startServer(t, spec)

	resp, body := doRequest(t, "GET", base+"/folders", nil, nil)
	assertStatus(t, resp, 200)
	if !json.Valid(body) {
		t.Errorf("expected valid JSON from recursion-limited generator, got %q", string(body))
	}
}

func TestServe_URLEncoded_PathParameter_Decoding(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Encoded Path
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
                  $ref: '#/components/schemas/User'
  /users/{email}:
    get:
      parameters:
        - name: email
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
                $ref: '#/components/schemas/User'
components:
  schemas:
    User:
      x-primary-key: email
      type: object
      properties:
        email:
          type: string
        name:
          type: string
`
	base, _ := startServer(t, spec)

	_, body := doRequest(t, "GET", base+"/users", nil, nil)
	all := decodeArray(t, body)
	if len(all) == 0 {
		t.Fatal("expected pre-seeded users")
	}
	email, _ := all[0]["email"].(string)
	if email == "" {
		t.Fatalf("expected seeded email, got %v", all[0])
	}

	encoded := url.PathEscape(email)
	encoded = strings.ReplaceAll(encoded, "+", "%2B")
	encoded = strings.ReplaceAll(encoded, "@", "%40")

	resp, found := doRequest(t, "GET", base+"/users/"+encoded, nil, nil)
	assertStatus(t, resp, 200)
	if got, _ := decodeObject(t, found)["email"].(string); got != email {
		t.Errorf("expected decoded email %q, got %q", email, got)
	}
}
