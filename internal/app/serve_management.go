package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	goruntime "runtime"
	"strings"
	"time"
)

// buildManagementHandler sets up /__mockctl/* endpoints for health, reload, and coverage.
func buildManagementHandler(s *HeadlessServer) http.Handler {
	mux := http.NewServeMux()

	// EDL-058/EDL-061: exactly {"status":"ok"} when healthy (PKS-027 §6.1);
	// detail lives on /__mockctl/health/live|ready instead.
	mux.HandleFunc("/__mockctl/health", func(w http.ResponseWriter, r *http.Request) {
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

		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	mux.HandleFunc("/__mockctl/reload", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			writeAdminMethodNotAllowed(w)
			return
		}
		var bodyReq struct {
			SpecPath    string `json:"spec_path"`
			Spec        string `json:"spec"`
			SpecContent string `json:"spec_content"`
			ResetState  bool   `json:"reset_state"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&bodyReq)
		}
		if r.URL.Query().Get("reset_state") == "true" {
			bodyReq.ResetState = true
		}
		prevEps := s.Endpoints()
		prevSpec := s.opts.SpecPath
		var tempSpecFile string
		rawInline := bodyReq.SpecContent
		if rawInline == "" {
			rawInline = bodyReq.Spec
		}
		if rawInline != "" {
			if f, tmpErr := os.CreateTemp("", "mockctl-reload-*.yaml"); tmpErr == nil {
				_, _ = f.WriteString(rawInline)
				_ = f.Close()
				tempSpecFile = f.Name()
				s.opts.SpecPath = tempSpecFile
			}
		} else if bodyReq.SpecPath != "" {
			s.opts.SpecPath = bodyReq.SpecPath
		}
		if tempSpecFile != "" {
			defer func() { _ = os.Remove(tempSpecFile) }()
		}
		prevReset := s.opts.ResetOnReload
		if bodyReq.ResetState {
			s.opts.ResetOnReload = true
		}
		if err := s.Reload(r.Context()); err != nil {
			s.opts.SpecPath = prevSpec
			s.opts.ResetOnReload = prevReset
			writeAdminError(w, http.StatusUnprocessableEntity, "RELOAD_FAILED", err.Error())
			return
		}
		if tempSpecFile != "" {
			s.opts.SpecPath = prevSpec
		}
		s.opts.ResetOnReload = prevReset
		afterEps := s.Endpoints()
		added, modified, removed := computeRouteDelta(prevEps, afterEps)
		writeAdminData(w, http.StatusOK, map[string]any{
			"reloaded": true,
			"routes":   len(afterEps),
			"added":    added,
			"modified": modified,
			"removed":  removed,
			"spec":     s.opts.SpecPath,
		})
	})

	mux.HandleFunc("/__mockctl/coverage", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			writeAdminMethodNotAllowed(w)
			return
		}

		rep := s.Coverage().Report()
		writeAdminData(w, http.StatusOK, rep)
	})

	mux.HandleFunc("/__mockctl/chaos", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if s.chaos == nil {
			writeAdminError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "chaos engine unavailable")
			return
		}
		if r.Method == http.MethodGet {
			enabled, errorRate, latencyMs, statusCode := s.chaos.Config()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success":    true,
				"enabled":    enabled,
				"errorRate":  errorRate,
				"latencyMs":  latencyMs,
				"statusCode": statusCode,
				"data": map[string]any{
					"enabled":    enabled,
					"error_rate": errorRate,
					"error_code": statusCode,
					"latency_ms": latencyMs,
					"jitter_ms":  0,
				},
			})
			return
		}
		if r.Method == http.MethodPatch || r.Method == http.MethodPost {
			enabled, errorRate, latencyMs, statusCode := s.chaos.Config()
			var update struct {
				Enabled         *bool `json:"enabled"`
				ErrorRate       *int  `json:"errorRate"`
				ErrorRateSnake  *int  `json:"error_rate"`
				LatencyMs       *int  `json:"latencyMs"`
				LatencyMsSnake  *int  `json:"latency_ms"`
				StatusCode      *int  `json:"statusCode"`
				StatusCodeSnake *int  `json:"status_code"`
				ErrorCodeSnake  *int  `json:"error_code"`
			}
			if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
				writeAdminError(w, http.StatusBadRequest, "INVALID_JSON", "invalid JSON")
				return
			}
			if update.Enabled != nil {
				enabled = *update.Enabled
			}
			if update.ErrorRate != nil {
				errorRate = *update.ErrorRate
			} else if update.ErrorRateSnake != nil {
				errorRate = *update.ErrorRateSnake
			}
			if update.LatencyMs != nil {
				latencyMs = *update.LatencyMs
			} else if update.LatencyMsSnake != nil {
				latencyMs = *update.LatencyMsSnake
			}
			if update.StatusCode != nil {
				statusCode = *update.StatusCode
			} else if update.StatusCodeSnake != nil {
				statusCode = *update.StatusCodeSnake
			} else if update.ErrorCodeSnake != nil {
				statusCode = *update.ErrorCodeSnake
			}
			if update.Enabled == nil && (update.ErrorRate != nil || update.ErrorRateSnake != nil || update.LatencyMs != nil || update.LatencyMsSnake != nil) {
				// Implicitly toggle chaos on/off when a numeric knob is patched.
				enabled = errorRate > 0 || latencyMs > 0
			}
			s.chaos.UpdateConfigWithStatus(r.Context(), enabled, errorRate, latencyMs, statusCode)
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success":    true,
				"updated":    true,
				"enabled":    enabled,
				"errorRate":  errorRate,
				"latencyMs":  latencyMs,
				"statusCode": statusCode,
				"data": map[string]any{
					"enabled":    enabled,
					"error_rate": errorRate,
					"error_code": statusCode,
					"latency_ms": latencyMs,
					"jitter_ms":  0,
				},
			})
			return
		}
		writeAdminMethodNotAllowed(w)
	})

	mux.HandleFunc("/__mockctl/metrics", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeAdminMethodNotAllowed(w)
			return
		}

		reqCount := 0
		if s.journal != nil {
			reqCount = s.journal.Count()
		}
		colCount := 0
		if s.memoryStore != nil {
			colCount = len(s.memoryStore.GetSnapshot())
		}
		uptimeSec := time.Since(s.startTime).Seconds()
		if strings.Contains(r.Header.Get("Accept"), "application/json") {
			var ms goruntime.MemStats
			goruntime.ReadMemStats(&ms)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"mockctl_requests_total":     reqCount,
				"mockctl_collections_total":  colCount,
				"mockctl_goroutines_active":  goruntime.NumGoroutine(),
				"mockctl_memory_alloc_bytes": ms.Alloc,
				"mockctl_uptime_seconds":     uptimeSec,
			})
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if s.promMetrics != nil {
			s.promMetrics.WriteMetricsWithUptime(w, reqCount, colCount, uptimeSec)
		} else {
			_, _ = fmt.Fprintf(w, "# HELP mockctl_requests_total Total number of simulated HTTP requests processed\n")
			_, _ = fmt.Fprintf(w, "# TYPE mockctl_requests_total counter\nmockctl_requests_total %d\n\n", reqCount)
			_, _ = fmt.Fprintf(w, "# HELP mockctl_collections_total Total number of active in-memory collections\n")
			_, _ = fmt.Fprintf(w, "# TYPE mockctl_collections_total gauge\nmockctl_collections_total %d\n", colCount)
		}
	})

	registerExtendedManagementRoutes(mux, s)
	registerIntegrityAndOAuthRoutes(mux, s)
	registerTransactionRoute(mux, s)
	registerNamedSnapshotsRoutes(mux, s)
	registerSchemaMigrateRoute(mux, s)
	registerRedirectSimulationRoutes(mux)
	registerRouteDiscoveryHandler(mux, s)
	registerWebhookTriggerHandler(mux, s)
	registerHealthProbes(mux, s)
	registerOverridesHandler(mux, s)
	registerWebhookSubscriptionHandler(mux, s)
	registerWebhookReceiverHandler(mux, s)
	registerWebhookDLQRoutes(mux, s)
	registerSSEEventsRoute(mux, s)

	// Unknown admin routes get the PKS-027 error envelope, not Go's
	// plain-text mux 404 (V2-027-14, canonical V-027-02).
	notFound := func(w http.ResponseWriter, r *http.Request) {
		writeAdminError(w, http.StatusNotFound, "NOT_FOUND", "Admin route does not exist")
	}
	mux.HandleFunc("/__mockctl", notFound)
	mux.HandleFunc("/__mockctl/", notFound)

	// Order: admin CORS (preflight bypasses auth) -> auth/token -> request
	// contract (Accept-Version/415) -> handlers. (Batch 3, EDL-058/061.)
	return adminCorsMiddleware(adminSecurityMiddleware(s)(adminContractMiddleware(mux)))
}
