//go:build integration && !windows

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// #148
func TestServe_Signal_SIGUSR1_SnapshotDump(t *testing.T) {
	base, _ := startServer(t, smokeSpec)

	dir := t.TempDir()
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWD) })

	if err := syscall.Kill(os.Getpid(), syscall.SIGUSR1); err != nil {
		t.Fatalf("send SIGUSR1: %v", err)
	}

	var snapPath string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		matches, _ := filepath.Glob(filepath.Join(dir, "mockctl-snapshot-*.json"))
		if len(matches) > 0 {
			snapPath = matches[0]
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if snapPath == "" {
		t.Fatal("snapshot file was not created after SIGUSR1")
	}

	data, err := os.ReadFile(snapPath)
	if err != nil {
		t.Fatalf("read snapshot: %v", err)
	}
	var snapshot map[string]map[string]map[string]any
	if err := json.Unmarshal(data, &snapshot); err != nil {
		t.Fatalf("snapshot is not valid state JSON: %v", err)
	}
	if len(snapshot) == 0 {
		t.Error("expected active state in snapshot dump")
	}

	// The server must keep serving existing connections after the signal.
	resp, _ := doRequest(t, "GET", base+"/orders", nil, nil)
	assertStatus(t, resp, 200)
}
