package app

import (
	"encoding/json"
	"net/http"
	"strings"
)

// SchemaMigrationRequest defines the declarative directives for schema evolution (RFC 6.288).
type SchemaMigrationRequest struct {
	Collection string            `json:"collection"`
	Rename     map[string]string `json:"rename"`
	Backfill   map[string]any    `json:"backfill"`
	Remove     []string          `json:"remove"`
}

// registerSchemaMigrateRoute mounts POST /__mockctl/schema/migrate.
func registerSchemaMigrateRoute(mux *http.ServeMux, s *HeadlessServer) {
	mux.HandleFunc("/__mockctl/schema/migrate", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			writeAdminMethodNotAllowed(w)
			return
		}

		var req SchemaMigrationRequest
		dec := json.NewDecoder(r.Body)
		dec.UseNumber()
		if err := dec.Decode(&req); err != nil {
			writeAdminError(w, http.StatusBadRequest, "INVALID_MIGRATION_DIRECTIVE", err.Error())
			return
		}

		if strings.TrimSpace(req.Collection) == "" {
			writeAdminError(w, http.StatusBadRequest, "MISSING_COLLECTION", "Field 'collection' is required in migration request")
			return
		}

		count := 0
		if s.memoryStore != nil {
			migrated, err := s.memoryStore.MigrateCollection(req.Collection, req.Rename, req.Backfill, req.Remove)
			if err != nil {
				writeAdminError(w, http.StatusInternalServerError, "MIGRATION_FAILED", err.Error())
				return
			}
			count = migrated
			if (s.opts.Strict || s.opts.ValidateMutations) && s.gateway != nil {
				if eng := s.gateway.DefaultEngine(); eng != nil && eng.Definition() != nil {
					docs, _ := s.memoryStore.List(r.Context(), req.Collection)
					for _, ep := range eng.Definition().Endpoints {
						if ep.RequestValidator != nil && strings.EqualFold(ep.Method, http.MethodPost) && strings.Contains(ep.Path, req.Collection) {
							for _, d := range docs {
								if raw, mErr := json.Marshal(d); mErr == nil {
									if vErr := ep.RequestValidator.ValidateJSON(raw); vErr != nil {
										writeAdminError(w, http.StatusUnprocessableEntity, "MIGRATION_SCHEMA_VIOLATION", vErr.Error())
										return
									}
								}
							}
							break
						}
					}
				}
			}
		}

		writeAdminData(w, http.StatusOK, map[string]any{
			"status":           "migrated",
			"collection":       req.Collection,
			"records_migrated": count,
		})
	})
}
