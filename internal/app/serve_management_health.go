package app

import (
	"encoding/json"
	"net/http"
	"time"
)

// registerHealthProbes registers granular Kubernetes liveness and readiness probes (RFC 6.169).
func registerHealthProbes(mux *http.ServeMux, s *HeadlessServer) {
	liveHandler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeAdminMethodNotAllowed(w)
			return
		}

		uptimeStr := "1s"
		if !s.startTime.IsZero() {
			d := time.Since(s.startTime).Round(time.Second)
			if d < time.Second {
				d = time.Second
			}
			uptimeStr = d.String()
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "alive",
			"uptime": uptimeStr,
		})
	}

	readyHandler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeAdminMethodNotAllowed(w)
			return
		}

		if s.IsDraining() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":  "draining",
				"message": "Server is draining in-flight connections for graceful shutdown",
			})
			return
		}
		if s.reloading.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":  "compiling",
				"message": "Reloading OpenAPI specification",
			})
			return
		}

		uptimeStr := "1s"
		if !s.startTime.IsZero() {
			d := time.Since(s.startTime).Round(time.Second)
			if d < time.Second {
				d = time.Second
			}
			uptimeStr = d.String()
		}
		colCount := 0
		if s.memoryStore != nil {
			colCount = len(s.memoryStore.Collections())
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":      "ready",
			"uptime":      uptimeStr,
			"routes":      len(s.Endpoints()),
			"collections": colCount,
		})
	}

	// EDL-061: probes exist only inside the reserved namespace. The bare
	// aliases (/healthz, /readyz, /health/live, /health/ready) were removed
	// because they shadowed user-spec routes outside /__mockctl/.
	mux.HandleFunc("/__mockctl/health/live", liveHandler)
	mux.HandleFunc("/__mockctl/health/ready", readyHandler)
}
