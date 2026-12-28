package app

import (
	"net/http"
	"strconv"
	"strings"
)

type routeFilterResponse struct {
	Count  int                  `json:"count"`
	Filter map[string]string    `json:"filter,omitempty"`
	Routes []routeDiscoveryItem `json:"routes"`
}

type routeDiscoveryItem struct {
	Method      string   `json:"method"`
	Path        string   `json:"path"`
	OperationID string   `json:"operation_id,omitempty"`
	Summary     string   `json:"summary,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Service     string   `json:"service,omitempty"`
}

func registerRouteDiscoveryHandler(mux *http.ServeMux, s *HeadlessServer) {
	mux.HandleFunc("/__mockctl/routes", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			writeAdminMethodNotAllowed(w)
			return
		}

		tagFilter := r.URL.Query().Get("tag")
		methodFilter := strings.ToUpper(r.URL.Query().Get("method"))

		filterMap := make(map[string]string)
		if tagFilter != "" {
			filterMap["tag"] = tagFilter
		}
		if methodFilter != "" {
			filterMap["method"] = methodFilter
		}

		var matched []routeDiscoveryItem
		seen := make(map[string]bool)

		for _, ep := range s.Endpoints() {
			if methodFilter != "" && strings.ToUpper(ep.Method) != methodFilter {
				continue
			}
			if tagFilter != "" {
				hasTag := false
				for _, t := range ep.Tags {
					if strings.EqualFold(t, tagFilter) {
						hasTag = true
						break
					}
				}
				if !hasTag {
					continue
				}
			}

			key := ep.Method + ":" + ep.Path
			if seen[key] {
				continue
			}
			seen[key] = true

			matched = append(matched, routeDiscoveryItem{
				Method:      ep.Method,
				Path:        ep.Path,
				OperationID: ep.OperationID,
				Summary:     ep.Summary,
				Tags:        ep.Tags,
				Service:     ep.ServiceName,
			})
		}

		if matched == nil {
			matched = []routeDiscoveryItem{}
		}

		// PKS-027 §4 pagination (opt-in via limit/page params; cap 100).
		if r.URL.Query().Get("limit") != "" || r.URL.Query().Get("page") != "" {
			limit := 50
			if lv, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && lv > 0 {
				limit = lv
			}
			if limit > 100 {
				limit = 100
			}
			page := 1
			if pv, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && pv > 0 {
				page = pv
			}
			offset := (page - 1) * limit
			if offset > len(matched) {
				offset = len(matched)
			}
			end := offset + limit
			if end > len(matched) {
				end = len(matched)
			}
			matched = matched[offset:end]
		}

		resp := routeFilterResponse{
			Count:  len(matched),
			Routes: matched,
		}
		if len(filterMap) > 0 {
			resp.Filter = filterMap
		}

		writeAdminData(w, http.StatusOK, resp)
	})
}
