package app

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// throttleMiddleware simulates standardized network conditions (Chrome DevTools presets).
func throttleMiddleware(opts ServeOptions) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			preset := r.URL.Query().Get("__throttle")
			if preset == "" {
				if pref := r.Header.Get("Prefer"); strings.Contains(pref, "throttle=") {
					for _, p := range strings.Split(pref, ";") {
						trimmed := strings.TrimSpace(p)
						if strings.HasPrefix(trimmed, "throttle=") {
							preset = strings.Trim(strings.TrimPrefix(trimmed, "throttle="), "\"")
						}
					}
				}
			}
			if preset == "" {
				if strings.HasPrefix(r.URL.Path, "/__mockctl/") {
					next.ServeHTTP(w, r)
					return
				}
				preset = opts.Throttle
			}

			switch strings.ToLower(preset) {
			case "slow-3g":
				if !sleepWithContext(r.Context(), 2000*time.Millisecond) {
					return
				}
			case "fast-3g":
				if !sleepWithContext(r.Context(), 560*time.Millisecond) {
					return
				}
			case "lte":
				if !sleepWithContext(r.Context(), 50*time.Millisecond) {
					return
				}
			case "offline":
				if disconnectClientSocket(w, r) {
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":"NETWORK_OFFLINE","message":"Simulated offline network condition"}`))
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// redirectSimulationMiddleware checks for redirect-hops or redirect-loop test directives.
func redirectSimulationMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/__mockctl/") {
				next.ServeHTTP(w, r)
				return
			}

			// 1. Loop simulation
			isLoop := r.URL.Query().Get("__redirect_loop") == "true" || strings.Contains(r.Header.Get("Prefer"), "redirect-loop=true")
			if isLoop {
				w.Header().Set("Location", "/__mockctl/redirect/loop/a")
				w.WriteHeader(http.StatusFound)
				return
			}

			// 2. Multi-hop simulation
			hopsStr := r.URL.Query().Get("__redirect_hops")
			if hopsStr == "" && strings.Contains(r.Header.Get("Prefer"), "redirect-hops=") {
				for _, p := range strings.FieldsFunc(r.Header.Get("Prefer"), func(c rune) bool { return c == ',' || c == ';' }) {
					trimmed := strings.TrimSpace(p)
					if strings.HasPrefix(trimmed, "redirect-hops=") {
						hopsStr = strings.Trim(strings.TrimPrefix(trimmed, "redirect-hops="), "\"")
					}
				}
			}

			if hopsStr != "" {
				if hops, err := strconv.Atoi(hopsStr); err == nil && hops > 0 {
					w.Header().Set("Location", fmt.Sprintf("/__mockctl/redirect/step/1?total=%d&target=%s", hops, url.QueryEscape(shared.StripCRLF(r.URL.Path))))
					w.WriteHeader(http.StatusFound)
					return
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}

func registerRedirectSimulationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/__mockctl/redirect/step/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeAdminMethodNotAllowed(w)
			return
		}

		sub := strings.TrimPrefix(r.URL.Path, "/__mockctl/redirect/step/")
		curr, _ := strconv.Atoi(sub)
		total, _ := strconv.Atoi(r.URL.Query().Get("total"))
		target := r.URL.Query().Get("target")

		if curr < total {
			nextHop := curr + 1
			w.Header().Set("Location", fmt.Sprintf("/__mockctl/redirect/step/%d?total=%d&target=%s", nextHop, total, url.QueryEscape(shared.StripCRLF(target))))
			w.WriteHeader(http.StatusFound)
			return
		}

		// Final hop to target (allow safe relative paths starting with single '/' only)
		safeTarget := shared.StripCRLF(target)
		if !strings.HasPrefix(safeTarget, "/") || strings.HasPrefix(safeTarget, "//") {
			safeTarget = "/"
		}
		w.Header().Set("Location", safeTarget)
		w.WriteHeader(http.StatusFound)
	})

	mux.HandleFunc("/__mockctl/redirect/loop/a", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeAdminMethodNotAllowed(w)
			return
		}

		w.Header().Set("Location", "/__mockctl/redirect/loop/b")
		w.WriteHeader(http.StatusFound)
	})

	mux.HandleFunc("/__mockctl/redirect/loop/b", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeAdminMethodNotAllowed(w)
			return
		}

		w.Header().Set("Location", "/__mockctl/redirect/loop/a")
		w.WriteHeader(http.StatusFound)
	})
}
