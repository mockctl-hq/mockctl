package app

import (
	"net/http"
	"strings"
	"time"
)

// NamedSnapshot is a named in-memory state snapshot captured from a server.
type NamedSnapshot struct {
	Name        string                               `json:"name"`
	CreatedAt   time.Time                            `json:"created_at"`
	Collections int                                  `json:"collections"`
	TotalItems  int                                  `json:"total_items"`
	Data        map[string]map[string]map[string]any `json:"-"`
}

func registerNamedSnapshotsRoutes(mux *http.ServeMux, s *HeadlessServer) {
	mux.HandleFunc("/__mockctl/snapshots", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		if r.Method == http.MethodGet {
			s.snapshotsMu.RLock()
			defer s.snapshotsMu.RUnlock()
			list := make([]NamedSnapshot, 0, len(s.snapshots))
			for _, snap := range s.snapshots {
				list = append(list, snap)
			}
			writeAdminData(w, http.StatusOK, list)
			return
		}

		if r.Method == http.MethodPost {
			name := r.URL.Query().Get("name")
			if name == "" {
				writeAdminError(w, http.StatusBadRequest, "BAD_REQUEST", "query parameter 'name' is required")
				return
			}

			if s.memoryStore == nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}

			snap := s.memoryStore.GetSnapshot()
			totalItems := 0
			for _, items := range snap {
				totalItems += len(items)
			}

			entry := NamedSnapshot{
				Name:        name,
				CreatedAt:   s.now().UTC(),
				Collections: len(snap),
				TotalItems:  totalItems,
				Data:        snap,
			}

			s.snapshotsMu.Lock()
			if s.snapshots == nil {
				s.snapshots = make(map[string]NamedSnapshot)
			}
			s.snapshots[name] = entry
			s.snapshotsMu.Unlock()

			writeAdminData(w, http.StatusCreated, map[string]any{
				"status":      "snapshot_created",
				"name":        name,
				"collections": len(snap),
				"items":       totalItems,
			})
			return
		}

		writeAdminMethodNotAllowed(w)
	})

	mux.HandleFunc("/__mockctl/snapshots/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		subPath := strings.TrimPrefix(r.URL.Path, "/__mockctl/snapshots/")
		parts := strings.Split(strings.Trim(subPath, "/"), "/")

		if len(parts) == 0 || parts[0] == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		tag := parts[0]

		if len(parts) == 2 && parts[1] == "restore" && r.Method == http.MethodPost {
			s.snapshotsMu.RLock()
			snap, exists := s.snapshots[tag]
			s.snapshotsMu.RUnlock()

			if !exists {
				writeAdminError(w, http.StatusNotFound, "NOT_FOUND", "snapshot not found")
				return
			}

			if s.memoryStore != nil {
				s.memoryStore.LoadSnapshot(snap.Data)
			}

			writeAdminData(w, http.StatusOK, map[string]any{"status": "restored", "name": tag})
			return
		}

		if r.Method == http.MethodDelete {
			s.snapshotsMu.Lock()
			delete(s.snapshots, tag)
			s.snapshotsMu.Unlock()
			writeAdminData(w, http.StatusOK, map[string]any{"deleted": true, "name": tag})
			return
		}

		writeAdminMethodNotAllowed(w)
	})
}
