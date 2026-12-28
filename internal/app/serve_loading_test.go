//go:build integration

package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

const simpleOrdersSpec = `
openapi: 3.0.3
info:
  title: Loading API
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
                  type: object
                  properties:
                    id:
                      type: string
`

func TestServe_SymlinkResolution(t *testing.T) {
	specPath := writeSpec(t, simpleOrdersSpec)
	linkDir := t.TempDir()
	link := filepath.Join(linkDir, "linked.yaml")
	if err := os.Symlink(specPath, link); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}

	base, _ := startServerFromPath(t, link)
	resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, resp, 200)
}

func TestServe_RelativeRef_MultiFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "schemas"), 0700); err != nil {
		t.Fatal(err)
	}
	mainSpec := `
openapi: 3.0.3
info:
  title: Multi File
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
                $ref: './schemas/user.yaml'
`
	userSchema := `
type: object
properties:
  id:
    type: string
  name:
    type: string
`
	if err := os.WriteFile(filepath.Join(dir, "main.yaml"), []byte(mainSpec), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "schemas", "user.yaml"), []byte(userSchema), 0600); err != nil {
		t.Fatal(err)
	}

	base, _ := startServerFromPath(t, filepath.Join(dir, "main.yaml"))
	resp, _ := doRequest(t, "GET", base+"/users", nil, nil)
	assertStatus(t, resp, 200)
}

func TestServe_CircularRef_Safety(t *testing.T) {
	spec := `
openapi: 3.0.3
info:
  title: Circular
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
                $ref: '#/components/schemas/User'
components:
  schemas:
    User:
      type: object
      properties:
        id:
          type: string
        team:
          $ref: '#/components/schemas/Team'
    Team:
      type: object
      properties:
        id:
          type: string
        owner:
          $ref: '#/components/schemas/User'
`
	base, _ := startServer(t, spec)
	resp, _ := doRequest(t, "GET", base+"/users", nil, nil)
	assertStatus(t, resp, 200)
}

func TestServe_RemoteURL_SpecLoading(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write([]byte(simpleOrdersSpec))
	}))
	defer upstream.Close()

	base, _ := startServerFromPath(t, upstream.URL+"/openapi.yaml")
	resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, resp, 200)
}

func TestServe_AutoDiscovery_YmlExtension(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "api.yml"), []byte(simpleOrdersSpec), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	base, _ := startServerFromPath(t, "")
	resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, resp, 200)
}

func TestServe_Swagger2_BasePath(t *testing.T) {
	spec := `
swagger: "2.0"
info:
  title: Swagger Legacy
  version: 1.0.0
basePath: /v1
paths:
  /users:
    get:
      responses:
        "200":
          description: OK
`
	base, _ := startServer(t, spec)
	resp, _ := doRequest(t, "GET", base+"/v1/users", nil, nil)
	assertStatus(t, resp, 200)
}
