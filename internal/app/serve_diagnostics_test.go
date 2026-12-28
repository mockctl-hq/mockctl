package app

import (
	"os"
	"strings"
	"testing"

	"github.com/mockctl-hq/mockctl/internal/project"
)

func TestServe_Watcher_RouteDelta_Diagnostics(t *testing.T) {
	t.Parallel()
	before := []project.EndpointHandler{
		{Method: "GET", Path: "/a", OperationID: "a", Summary: "A"},
		{Method: "GET", Path: "/b", OperationID: "b", Summary: "B"},
		{Method: "GET", Path: "/c", OperationID: "c", Summary: "C"},
	}
	after := []project.EndpointHandler{
		{Method: "GET", Path: "/a", OperationID: "a", Summary: "A"},
		{Method: "GET", Path: "/b", OperationID: "b", Summary: "B changed"},
		{Method: "GET", Path: "/d", OperationID: "d", Summary: "D"},
	}

	added, modified, removed := computeRouteDelta(before, after)
	if added != 1 || modified != 1 || removed != 1 {
		t.Errorf("expected +1 ~1 -1, got +%d ~%d -%d", added, modified, removed)
	}
}

func TestServe_CrossPlatform_Signal_WindowsBuildTags(t *testing.T) {
	t.Parallel()
	pairs := []struct {
		posix   string
		windows string
	}{
		{"serve_snapshot_signal_posix.go", "serve_snapshot_signal_windows.go"},
		{"../../cmd/mockctl/serve_tty_posix.go", "../../cmd/mockctl/serve_tty_windows.go"},
	}

	for _, pair := range pairs {
		posixSrc, err := os.ReadFile(pair.posix)
		if err != nil {
			t.Fatalf("read %s: %v", pair.posix, err)
		}
		if !strings.Contains(string(posixSrc), "//go:build !windows") {
			t.Errorf("%s: expected '//go:build !windows' tag", pair.posix)
		}

		winSrc, err := os.ReadFile(pair.windows)
		if err != nil {
			t.Fatalf("read %s: %v", pair.windows, err)
		}
		if !strings.Contains(string(winSrc), "//go:build windows") {
			t.Errorf("%s: expected '//go:build windows' tag", pair.windows)
		}
	}
}
