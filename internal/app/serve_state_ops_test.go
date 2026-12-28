//go:build integration

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestServe_PristineSeedFixture_Reset(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), "seed.json")
	fixture := `{"orders":{"seed-1":{"id":"seed-1","name":"Seed Order"}}}`
	if err := os.WriteFile(seedPath, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}

	base, _ := startServer(t, smokeSpec, func(o *ServeOptions) { o.SeedFile = seedPath })

	resp, _ := doJSON(t, "POST", base+"/orders", `{"name":"Transient"}`, nil)
	assertStatus(t, resp, 201)

	resp, _ = doRequest(t, "POST", base+"/__mockctl/reset", nil, nil)
	assertStatus(t, resp, 200)

	resp, body := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, resp, 200)
	if !strings.Contains(string(body), "seed-1") {
		t.Errorf("expected pristine seed record after reset, got %s", string(body))
	}
	if strings.Contains(string(body), "Transient") {
		t.Errorf("expected transient record cleared after reset, got %s", string(body))
	}

	onDisk, err := os.ReadFile(seedPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(onDisk) != fixture {
		t.Errorf("seed fixture on disk was mutated: %s", string(onDisk))
	}
}

func TestServe_Watcher_ResetOnReload(t *testing.T) {
	specPath := writeSpec(t, smokeSpec)
	base, _ := startServerFromPath(t, specPath, func(o *ServeOptions) {
		o.Watch = true
		o.ResetOnReload = true
	})

	resp, _ := doJSON(t, "POST", base+"/orders", `{"name":"MUTATED"}`, nil)
	assertStatus(t, resp, 201)
	_, body := doRequest(t, "GET", base+"/orders", nil, nil)
	if !strings.Contains(string(body), "MUTATED") {
		t.Fatalf("expected mutated record before reload, got %s", string(body))
	}

	if err := os.WriteFile(specPath, []byte(smokeSpec+"\n# touch\n"), 0600); err != nil {
		t.Fatal(err)
	}

	cleared := waitFor(t, 8*time.Second, func() bool {
		_, b := doRequest(t, "GET", base+"/orders", nil, nil)
		return !strings.Contains(string(b), "MUTATED")
	})
	if !cleared {
		t.Error("expected --reset-on-reload to flush mutated state after spec reload")
	}
}
