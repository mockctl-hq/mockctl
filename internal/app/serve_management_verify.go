package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

func registerEntityHistoryRoute(mux *http.ServeMux, s *HeadlessServer) {
	mux.HandleFunc("/__mockctl/history/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			writeAdminMethodNotAllowed(w)
			return
		}
		parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/__mockctl/history/"), "/"), "/")
		if len(parts) < 2 {
			writeAdminError(w, http.StatusBadRequest, "BAD_REQUEST", "expected /__mockctl/history/{collection}/{id}")
			return
		}
		id := parts[len(parts)-1]
		coll := strings.Join(parts[:len(parts)-1], "/")
		sess := shared.SessionFromContext(txSessionContext(r))
		writeAdminData(w, http.StatusOK, s.history().GetWithSession(sess, coll, id))
	})
}

func handleVerifyGate(w http.ResponseWriter, r *http.Request, journal *RequestJournal) {
	w.Header().Set("Content-Type", "application/json")
	if journal == nil {
		writeAdminError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "journaling disabled")
		return
	}

	method := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("method")))
	path := r.URL.Query().Get("path")
	statusStr := r.URL.Query().Get("status")
	timesStr := r.URL.Query().Get("times")
	minTimesStr := r.URL.Query().Get("min_times")
	maxTimesStr := r.URL.Query().Get("max_times")

	if method != "" {
		switch method {
		case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch,
			http.MethodDelete, http.MethodHead, http.MethodOptions, http.MethodTrace, http.MethodConnect:
		default:
			writeAdminError(w, http.StatusBadRequest, "INVALID_ASSERTION_PARAM", fmt.Sprintf("unsupported HTTP method %q", method))
			return
		}
	}
	for _, p := range []struct {
		name, val string
		minVal    int
	}{
		{"times", timesStr, 0},
		{"min_times", minTimesStr, 0},
		{"max_times", maxTimesStr, 0},
		{"status", statusStr, 100},
	} {
		if p.val != "" {
			v, err := strconv.Atoi(p.val)
			if err != nil || v < p.minVal || (p.name == "status" && v > 599) {
				writeAdminError(w, http.StatusBadRequest, "INVALID_ASSERTION_PARAM", fmt.Sprintf("invalid %s parameter %q", p.name, p.val))
				return
			}
		}
	}

	hasCountAssertion := timesStr != "" || minTimesStr != "" || maxTimesStr != ""

	if hasCountAssertion {
		entries := journal.List(shared.SessionFromContext(txSessionContext(r)), 0, "", "")
		count := 0
		for _, e := range entries {
			if method != "" && !strings.EqualFold(e.Method, method) {
				continue
			}
			if path != "" && !strings.HasPrefix(e.Path, path) {
				continue
			}
			if statusStr != "" {
				st, _ := strconv.Atoi(statusStr)
				if e.StatusCode != st {
					continue
				}
			}
			count++
		}

		if timesStr != "" {
			expected, _ := strconv.Atoi(timesStr)
			if count != expected {
				w.WriteHeader(http.StatusPreconditionFailed)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"verified": false,
					"count":    count,
					"expected": expected,
					"message":  fmt.Sprintf("Expected %d request(s) but found %d", expected, count),
				})
				return
			}
		}

		if minTimesStr != "" {
			minExp, _ := strconv.Atoi(minTimesStr)
			if count < minExp {
				w.WriteHeader(http.StatusPreconditionFailed)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"verified": false,
					"count":    count,
					"expected": minExp,
					"message":  fmt.Sprintf("Expected at least %d request(s) but found %d", minExp, count),
				})
				return
			}
		}

		if maxTimesStr != "" {
			maxExp, _ := strconv.Atoi(maxTimesStr)
			if count > maxExp {
				w.WriteHeader(http.StatusPreconditionFailed)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"verified": false,
					"count":    count,
					"expected": maxExp,
					"message":  fmt.Sprintf("Expected at most %d request(s) but found %d", maxExp, count),
				})
				return
			}
		}

		expVal := count
		if timesStr != "" {
			expVal, _ = strconv.Atoi(timesStr)
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"verified": true,
			"count":    count,
			"expected": expVal,
		})
		return
	}

	// Timeout-based wait gate fallback
	timeout := 5 * time.Second
	if tStr := r.URL.Query().Get("timeout"); tStr != "" {
		if d, err := time.ParseDuration(tStr); err == nil && d > 0 {
			timeout = d
		}
	}

	predicate := func(e RequestJournalEntry) bool {
		if method != "" && !strings.EqualFold(e.Method, method) {
			return false
		}
		if path != "" && !strings.HasPrefix(e.Path, path) {
			return false
		}
		return true
	}

	entry, err := journal.WaitForRequest(r.Context(), predicate, timeout)
	if err != nil {
		w.WriteHeader(http.StatusRequestTimeout)
		_ = json.NewEncoder(w).Encode(map[string]any{"verified": false, "error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"verified": true, "request": entry})
}
