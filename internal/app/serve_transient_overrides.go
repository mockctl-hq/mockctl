package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/runtime"
)

// TransientOverride represents a dynamic single-use or multi-use stub interceptor.
func transientOverridesMiddleware(mgr *OverrideManager, state *runtime.MacroState) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/__mockctl/") {
				next.ServeHTTP(w, r)
				return
			}

			if mgr != nil {
				if ov, matched := mgr.MatchAndConsume(r); matched {
					for k, v := range ov.Headers {
						w.Header().Set(k, v)
					}
					if w.Header().Get("Content-Type") == "" {
						w.Header().Set("Content-Type", "application/json")
					}
					w.Header().Set("X-Mockctl-Override", "transient-hit")
					w.WriteHeader(ov.Status)

					if ov.Body != nil {
						bodyVal := runtime.EvaluateMacrosWithState(state, ov.Body, runtime.ExtractRequestData(r))
						switch b := bodyVal.(type) {
						case []byte:
							_, _ = w.Write(b) // #nosec G705 -- mock override response body
						case string:
							_, _ = w.Write([]byte(b)) // #nosec G705 -- mock override response body
						default:
							_ = json.NewEncoder(w).Encode(b)
						}
					}
					return
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}

// registerOverridesHandler mounts dynamic transient override management endpoints.
func registerOverridesHandler(mux *http.ServeMux, s *HeadlessServer) {
	mux.HandleFunc("/__mockctl/overrides", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if s.overrideMgr == nil {
			s.overrideMgr = NewOverrideManager()
		}

		sessionID := r.Header.Get("X-Mockctl-Session")
		if sessionID == "" {
			sessionID = r.URL.Query().Get("__session")
		}

		switch r.Method {
		case http.MethodGet:
			list := s.overrideMgr.List(sessionID)
			writeAdminData(w, http.StatusOK, list)

		case http.MethodPost:
			var req struct {
				TransientOverride
				OpIDAlt string `json:"operationId,omitempty"`
			}
			dec := json.NewDecoder(r.Body)
			dec.UseNumber()
			if err := dec.Decode(&req); err != nil {
				writeAdminError(w, http.StatusBadRequest, "INVALID_JSON", "invalid override JSON payload")
				return
			}
			if req.OperationID == "" && req.OpIDAlt != "" {
				req.OperationID = req.OpIDAlt
			}
			if req.OperationID != "" && (req.Method == "" || req.Path == "") {
				found := false
				for _, ep := range s.endpoints {
					if strings.EqualFold(ep.OperationID, req.OperationID) {
						req.Method = ep.Method
						req.Path = ep.Path
						found = true
						break
					}
				}
				if !found {
					writeAdminError(w, http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("Operation ID '%s' not found in OpenAPI specification", req.OperationID))
					return
				}
			}
			if req.Method == "" || req.Path == "" {
				writeAdminError(w, http.StatusBadRequest, "BAD_REQUEST", "either operation_id or both method and path are required for overrides")
				return
			}
			ov := req.TransientOverride
			if ov.SessionID == "" {
				ov.SessionID = sessionID
			}
			created := s.overrideMgr.Add(&ov)
			writeAdminData(w, http.StatusCreated, map[string]any{
				"created":  true,
				"override": created,
			})

		case http.MethodDelete:
			id := r.URL.Query().Get("id")
			cleared := 0
			for _, ov := range s.overrideMgr.List(sessionID) {
				if id == "" || ov.ID == id {
					cleared++
				}
			}
			s.overrideMgr.Clear(sessionID, id)
			writeAdminData(w, http.StatusOK, map[string]any{"cleared": cleared})

		default:
			writeAdminMethodNotAllowed(w)
		}
	})
}
