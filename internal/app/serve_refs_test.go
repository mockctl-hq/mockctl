//go:build integration

package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestServe_Windows_Ref_PathNormalization(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "schemas"), 0700); err != nil {
		t.Fatal(err)
	}
	mainSpec := `
openapi: 3.0.3
info:
  title: Windows Ref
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
                $ref: './schemas\user.yaml'
`
	userSchema := "type: object\nproperties:\n  name:\n    type: string\n"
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

func TestServe_Linux_CaseInsensitive_Ref_Fallback_Resolver(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "schemas"), 0700); err != nil {
		t.Fatal(err)
	}
	mainSpec := `
openapi: 3.0.3
info:
  title: Case Ref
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
                $ref: './schemas/User.yaml'
`
	if err := os.WriteFile(filepath.Join(dir, "main.yaml"), []byte(mainSpec), 0600); err != nil {
		t.Fatal(err)
	}
	// File on disk uses lower case; the reference uses upper case.
	if err := os.WriteFile(filepath.Join(dir, "schemas", "user.yaml"), []byte("type: object\nproperties:\n  name:\n    type: string\n"), 0600); err != nil {
		t.Fatal(err)
	}

	base, _ := startServerFromPath(t, filepath.Join(dir, "main.yaml"))
	resp, _ := doRequest(t, "GET", base+"/users", nil, nil)
	assertStatus(t, resp, 200)
}
