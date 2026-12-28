//go:build integration

package app

import (
	"net/http"
	"strings"
	"testing"
)

// #298a — EDL-058 loopback split: mutating admin calls require a valid
// token even from loopback (401 otherwise); a valid token succeeds.
func TestServe_AdminAPI_Loopback_MutatingRequiresToken(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doRequest(t, "POST", base+"/__mockctl/reset", nil, map[string]string{"Authorization": ""})
	assertStatus(t, resp, http.StatusUnauthorized)

	resp, _ = doRequest(t, "POST", base+"/__mockctl/reset", nil, map[string]string{"Authorization": "Bearer wrong"})
	assertStatus(t, resp, http.StatusUnauthorized)

	resp, _ = doRequest(t, "POST", base+"/__mockctl/reset", nil, map[string]string{"Authorization": "Bearer " + testAdminToken})
	assertStatus(t, resp, http.StatusOK)
}

// #298b — EDL-058 loopback split: read-only GET admin calls need no token.
func TestServe_AdminAPI_Loopback_GetTokenFree(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, _ := doRequest(t, "GET", base+"/__mockctl/requests", nil, map[string]string{"Authorization": ""})
	assertStatus(t, resp, http.StatusOK)
}

// #298c — EDL-058 health carve-out: unauthenticated from any origin, body
// is exactly {"status":"ok"}.
func TestServe_Health_UnauthenticatedCarveOut(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	resp, body := doRequest(t, "GET", base+"/__mockctl/health", nil, map[string]string{
		"Authorization":    "",
		"X-Forwarded-For":  "203.0.113.9",
		"X-Forwarded-Host": "shared-lan.example.com",
	})
	assertStatus(t, resp, http.StatusOK)
	if got := strings.TrimSpace(string(body)); got != `{"status":"ok"}` {
		t.Errorf("expected exact health body, got %s", got)
	}
}

// EDL-061: bare probe aliases are gone — a spec-defined /healthz route is
// simulated by the mock engine instead of being captured by admin probes.
func TestServe_BareProbeAliasNotCaptured(t *testing.T) {
	spec := `
openapi: 3.0.0
info:
  title: Own Health API
  version: 1.0.0
paths:
  /healthz:
    get:
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  status:
                    type: string
                    example: "spec-health"
`
	base, _ := startServer(t, spec)
	resp, body := doRequest(t, "GET", base+"/healthz", nil, nil)
	assertStatus(t, resp, http.StatusOK)
	if !strings.Contains(string(body), "spec-health") {
		t.Errorf("expected spec-defined /healthz response, got: %s", string(body))
	}
}

// EDL-062: spec-defined OAuth mirror paths are mock surface — the app under
// test can call them without any Mock:ctl admin token.
func TestServe_OAuthMirrorPathIsMockSurface(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Mirror OAuth API
  version: 1.0.0
paths:
  /users:
    get:
      responses:
        "200":
          description: OK
components:
  securitySchemes:
    oauth:
      type: oauth2
      flows:
        clientCredentials:
          tokenUrl: /oauth/token
          scopes:
            read: Read access
`
	base, _ := startServer(t, spec)

	resp, body := doRequest(t, "POST", base+"/oauth/token", strings.NewReader("grant_type=client_credentials&client_id=app"), map[string]string{
		"Content-Type":  "application/x-www-form-urlencoded",
		"Authorization": "",
	})
	assertStatus(t, resp, http.StatusOK)
	if !strings.Contains(string(body), `"access_token"`) {
		t.Errorf("expected raw RFC token response (no admin envelope/token gate), got: %s", string(body))
	}
}
