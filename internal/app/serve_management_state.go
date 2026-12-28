package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

func registerExtendedManagementRoutes(mux *http.ServeMux, s *HeadlessServer) {
	mux.HandleFunc("/__mockctl/requests", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodDelete {
			cleared := 0
			if s.journal != nil {
				if session := shared.SessionFromContext(r.Context()); session != "" {
					cleared = s.journal.ClearSession(session)
				} else {
					cleared = s.journal.Count()
					s.journal.Clear()
				}
			}
			writeAdminData(w, http.StatusOK, map[string]any{"cleared": cleared})
			return
		}

		if r.Method != http.MethodGet {
			writeAdminMethodNotAllowed(w)
			return
		}
		includeInternal := r.URL.Query().Get("include_internal") == "true"
		// PKS-027 §4 pagination: ?page=1&limit=50 (max 100)&sort=createdAt_desc.
		limit := 50
		if lStr := r.URL.Query().Get("limit"); lStr != "" {
			if l, err := strconv.Atoi(lStr); err == nil && l > 0 {
				limit = l
			}
		}
		if limit > 100 {
			limit = 100
		}
		page := 1
		if pStr := r.URL.Query().Get("page"); pStr != "" {
			if pv, err := strconv.Atoi(pStr); err == nil && pv > 0 {
				page = pv
			}
		}
		method := r.URL.Query().Get("method")
		path := r.URL.Query().Get("path")
		statusFilter := 0
		if sStr := r.URL.Query().Get("status"); sStr != "" {
			if sf, err := strconv.Atoi(sStr); err == nil && sf > 0 {
				statusFilter = sf
			}
		}

		sinceID := r.URL.Query().Get("since_id")
		var sinceTime time.Time
		if sinceStr := r.URL.Query().Get("since"); sinceStr != "" {
			if t, err := time.Parse(time.RFC3339, sinceStr); err == nil {
				sinceTime = t
			} else if t, err := time.Parse(time.RFC3339Nano, sinceStr); err == nil {
				sinceTime = t
			}
		}

		searchTerm := strings.ToLower(r.URL.Query().Get("q"))
		if searchTerm == "" {
			searchTerm = strings.ToLower(r.URL.Query().Get("search"))
		}
		if len(searchTerm) > 100 {
			searchTerm = searchTerm[:100]
		}

		var entries []RequestJournalEntry
		if s.journal != nil {
			all := s.journal.List(shared.SessionFromContext(r.Context()), 0, method, path)
			for _, e := range all {
				if sinceID != "" && e.ID == sinceID {
					break
				}
				if !sinceTime.IsZero() && e.Timestamp.Before(sinceTime) {
					continue
				}
				if !includeInternal && (strings.HasPrefix(e.Path, "/__mockctl/") || e.Path == "/favicon.ico") {
					continue
				}
				if statusFilter > 0 && e.StatusCode != statusFilter {
					continue
				}
				if !matchesJournalSearch(e, searchTerm) {
					continue
				}
				entries = append(entries, e)
			}
		}
		if entries == nil {
			entries = []RequestJournalEntry{}
		}
		sortJournalEntries(entries, r.URL.Query().Get("sort"))
		total := len(entries)
		offset := (page - 1) * limit
		if offset > total {
			offset = total
		}
		end := offset + limit
		if end > total {
			end = total
		}
		pageEntries := entries[offset:end]
		if r.URL.Query().Get("format") == "har" {
			_ = json.NewEncoder(w).Encode(ExportHAR(pageEntries))
			return
		}
		if r.URL.Query().Get("wrap") == "false" || r.URL.Query().Get("raw") == "true" {
			_ = json.NewEncoder(w).Encode(pageEntries)
			return
		}
		writeAdminData(w, http.StatusOK, map[string]any{
			"requests": pageEntries,
			"count":    len(pageEntries),
			"total":    total,
			"page":     page,
			"limit":    limit,
		})
	})

	mux.HandleFunc("/__mockctl/verify", func(w http.ResponseWriter, r *http.Request) {
		handleVerifyGate(w, r, s.journal)
	})

	mux.HandleFunc("/__mockctl/state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if s.memoryStore == nil {
				WriteStateJSON(w, r, http.StatusOK, map[string]any{})
				return
			}
			col := r.URL.Query().Get("collection")
			if col != "" {
				snapshot := s.memoryStore.GetSnapshot()
				docs, exists := snapshot[col]
				matchedCol := col
				if !exists {
					for k, v := range snapshot {
						if k == col || strings.HasSuffix(k, "/"+col) || strings.TrimPrefix(k, "/") == col {
							docs, exists, matchedCol = v, true, k
							break
						}
					}
				}
				if !exists {
					WriteStateJSON(w, r, http.StatusNotFound, map[string]any{
						"error": fmt.Sprintf("Collection '%s' does not exist in state store", col),
					})
					return
				}
				var entities []any
				for _, doc := range docs {
					entities = append(entities, doc)
				}
				if entities == nil {
					entities = []any{}
				}
				WriteStateJSON(w, r, http.StatusOK, map[string]any{
					"collection": matchedCol,
					"entities":   entities,
					"count":      len(entities),
					"sequence":   len(entities),
				})
				return
			}
			WriteStateJSON(w, r, http.StatusOK, s.memoryStore.GetSnapshot())
			return
		}

		if r.Method == http.MethodPost {
			handleStateImport(w, r, s)
			return
		}
		writeAdminMethodNotAllowed(w)
	})

	handleReset := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			writeAdminMethodNotAllowed(w)
			return
		}
		if s.memoryStore == nil {
			writeAdminError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "State store unavailable")
			return
		}
		targetCol := strings.TrimPrefix(r.URL.Path, "/__mockctl/reset/")
		if targetCol == r.URL.Path || targetCol == "" {
			targetCol = r.URL.Query().Get("collection")
		}
		if targetCol != "" {
			_ = s.ResetCollectionToSeed(r.Context(), targetCol)
			writeAdminData(w, http.StatusOK, map[string]any{
				"reset":      true,
				"collection": targetCol,
				"message":    "collection reset",
			})
			return
		}
		_ = s.ResetToSeed(r.Context())
		writeAdminData(w, http.StatusOK, map[string]any{"reset": true, "collections": "all", "message": "state reset"})
	}
	mux.HandleFunc("/__mockctl/reset", handleReset)
	mux.HandleFunc("/__mockctl/reset/", handleReset)

	mux.HandleFunc("/__mockctl/collections", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			writeAdminMethodNotAllowed(w)
			return
		}

		type colMeta struct {
			Name       string `json:"name"`
			Count      int    `json:"count"`
			PrimaryKey string `json:"primary_key"`
		}
		if s.memoryStore == nil {
			writeAdminData(w, http.StatusOK, map[string]any{
				"collections":       []colMeta{},
				"total_collections": 0,
				"total_records":     0,
			})
			return
		}

		snapshot := s.memoryStore.GetSnapshot()
		list := make([]colMeta, 0, len(snapshot))
		totalRecords := 0
		for c, docs := range snapshot {
			list = append(list, colMeta{Name: c, Count: len(docs), PrimaryKey: resolveCollectionPK(s.endpoints, c)})
			totalRecords += len(docs)
		}
		writeAdminData(w, http.StatusOK, map[string]any{
			"collections":       list,
			"total_collections": len(list),
			"total_records":     totalRecords,
		})
	})

	if s.opts.Docs {
		mux.HandleFunc("/__mockctl/docs", buildDocsHandler())
	}
	mux.HandleFunc("/__mockctl/spec", buildRawSpecHandler(s.opts.SpecPath, s.rawSpecBytes, s.multiSpecs))

	mux.HandleFunc("/__mockctl/webhooks", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet && r.Method != http.MethodDelete {
			writeAdminMethodNotAllowed(w)
			return
		}
		if s.webhooks == nil {
			writeAdminData(w, http.StatusOK, []any{})
			return
		}
		if r.Method == http.MethodDelete {
			s.webhooks.ClearHistory()
			writeAdminData(w, http.StatusOK, map[string]any{"cleared": true})
			return
		}
		writeAdminData(w, http.StatusOK, s.webhooks.History())
	})

	mux.HandleFunc("/__mockctl/webhooks/dispatch", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost {
			writeAdminMethodNotAllowed(w)
			return
		}
		if s.webhooks == nil {
			writeAdminError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "Webhook dispatcher unavailable")
			return
		}
		var req struct {
			TargetURL      string `json:"targetUrl"`
			TargetURLSnake string `json:"target_url"`
			Event          string `json:"event"`
			Payload        any    `json:"payload"`
		}
		dec := json.NewDecoder(r.Body)
		dec.UseNumber()
		if err := dec.Decode(&req); err != nil {
			writeAdminError(w, http.StatusBadRequest, "INVALID_JSON", "invalid JSON")
			return
		}
		target := req.TargetURL
		if target == "" {
			target = req.TargetURLSnake
		}
		if err := shared.ValidateCallbackURL(target, s.assignedPort); err != nil {
			writeAdminError(w, http.StatusBadRequest, "INVALID_TARGET_URL", err.Error())
			return
		}
		s.webhooks.DispatchAsynchronously(context.Background(), target, req.Event, req.Payload)
		writeAdminData(w, http.StatusAccepted, map[string]any{"dispatched": true})
	})

	registerEntityHistoryRoute(mux, s)
}

// sortJournalEntries applies a PKS-027 §4 sort parameter (Field_asc|Field_desc)
// to journal entries in place. Unknown fields leave insertion order intact.
func sortJournalEntries(entries []RequestJournalEntry, sortParam string) {
	if sortParam == "" {
		return
	}
	desc := false
	field := sortParam
	if strings.HasSuffix(strings.ToLower(sortParam), "_desc") {
		desc = true
		field = sortParam[:len(sortParam)-len("_desc")]
	} else if strings.HasSuffix(strings.ToLower(sortParam), "_asc") {
		field = sortParam[:len(sortParam)-len("_asc")]
	}
	key := func(e RequestJournalEntry) (string, int64) {
		switch strings.ToLower(field) {
		case "createdat", "timestamp":
			return "", e.Timestamp.UnixNano()
		case "statuscode", "status":
			return "", int64(e.StatusCode)
		case "path":
			return e.Path, 0
		case "method":
			return e.Method, 0
		default:
		}
		return "", 0
	}
	switch strings.ToLower(field) {
	case "createdat", "timestamp", "statuscode", "status", "path", "method":
	default:
		return
	}
	sort.SliceStable(entries, func(i, j int) bool {
		si, ni := key(entries[i])
		sj, nj := key(entries[j])
		if si != sj {
			if desc {
				return si > sj
			}
			return si < sj
		}
		if desc {
			return ni > nj
		}
		return ni < nj
	})
}
