package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestResolveServeAdminToken_PreferenceOrder covers EDL-058 precedence:
// explicit option (flag/env already applied) > token file > generation.
func TestResolveServeAdminToken_PreferenceOrder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".mockctl")
	if err := os.MkdirAll(dir, 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "admin.token"), []byte("  file-token\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Explicit option wins over file.
	opts := ServeOptions{AdminToken: "flag-token"}
	if got := resolveServeAdminToken(&opts); got != "flag-token" {
		t.Errorf("expected flag token to win, got %q", got)
	}

	// File is reused (trimmed) when no explicit option is set.
	opts = ServeOptions{}
	if got := resolveServeAdminToken(&opts); got != "file-token" {
		t.Errorf("expected file token reuse, got %q", got)
	}
	if opts.AdminToken != "file-token" {
		t.Errorf("expected resolved token written back to opts, got %q", opts.AdminToken)
	}

	// Env application (CLI edge) beats file too.
	envOpts := ServeOptions{}
	t.Setenv("MOCKCTL_ADMIN_TOKEN", "env-token")
	Apply12FactorEnv(&envOpts, func(string) bool { return false })
	if got := resolveServeAdminToken(&envOpts); got != "env-token" {
		t.Errorf("expected env token to win over file, got %q", got)
	}
}

// TestResolveServeAdminToken_GeneratesWhenMissing covers generation:
// a fresh HOME gets a 64-hex-char token file with 0600 permissions.
func TestResolveServeAdminToken_GeneratesWhenMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	opts := ServeOptions{}
	got := resolveServeAdminToken(&opts)
	if len(got) != 64 {
		t.Fatalf("expected 64-char hex token, got %q (len %d)", got, len(got))
	}
	if strings.TrimSpace(got) != got {
		t.Errorf("token should have no surrounding whitespace: %q", got)
	}
	file := filepath.Join(home, ".mockctl", "admin.token")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("expected token file to be generated: %v", err)
	}
	if string(data) != got {
		t.Errorf("file content %q != resolved token %q", string(data), got)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0600 {
			t.Errorf("expected token file mode 0600, got %v", perm)
		}
	}
	// Second resolution reuses the generated file (no rotation).
	opts2 := ServeOptions{}
	if again := resolveServeAdminToken(&opts2); again != got {
		t.Errorf("expected stable token across resolutions, got %q then %q", got, again)
	}
}
