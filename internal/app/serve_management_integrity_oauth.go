package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/runtime"
	"github.com/mockctl-hq/mockctl/internal/storage"
)

// registerIntegrityAndOAuthRoutes mounts RFC 7662 OAuth introspection and relational orphan inspection.
func registerIntegrityAndOAuthRoutes(mux *http.ServeMux, s *HeadlessServer) {
	// RFC 6749 Mock OAuth2 Token Issuer (POST /__mockctl/oauth/token)
	mux.HandleFunc("/__mockctl/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		handleOAuthToken(w, r, s)
	})

	// RFC 7662 OAuth2 Token Introspection (POST /__mockctl/oauth/introspect)
	mux.HandleFunc("/__mockctl/oauth/introspect", func(w http.ResponseWriter, r *http.Request) {
		handleOAuthIntrospect(w, r, s)
	})

	// Spec-defined OAuth mirror paths are registered on a separate,
	// unguarded mux wired to the gateway (EDL-062 mock surface) — not here.

	// Relational Referential Integrity & Orphan Detection (GET /__mockctl/relations/orphans)
	mux.HandleFunc("/__mockctl/relations/orphans", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			writeAdminMethodNotAllowed(w)
			return
		}

		violations := detectRelationalOrphans(r.Context(), s)

		isStrict := r.URL.Query().Get("strict") == "true"
		if len(violations) > 0 {
			if isStrict {
				w.WriteHeader(http.StatusUnprocessableEntity)
			} else {
				w.WriteHeader(http.StatusOK)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":        "integrity_violation",
				"orphans_count": len(violations),
				"violations":    violations,
			})
			return
		}

		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":        "healthy",
			"orphans_count": 0,
			"violations":    []any{},
		})
	})

	registerWebhookVerifyRoute(mux, s)
}

func extractTokenFromRequest(r *http.Request) string {
	if strings.Contains(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		_ = r.ParseForm()
		if tok := r.Form.Get("token"); tok != "" {
			return tok
		}
	}

	body, err := io.ReadAll(r.Body)
	if err == nil && len(body) > 0 {
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err == nil {
			if tok, ok := payload["token"].(string); ok {
				return tok
			}
		}
		// Form fallback
		values, err := url.ParseQuery(string(body))
		if err == nil {
			if tok := values.Get("token"); tok != "" {
				return tok
			}
		}
	}
	return r.URL.Query().Get("token")
}

func detectRelationalOrphans(ctx context.Context, s *HeadlessServer) []map[string]any {
	if s.stateStore == nil {
		return nil
	}

	memStore, ok := s.stateStore.(*storage.MemoryStateStore)
	if !ok {
		return nil
	}

	knownCollections := make(map[string]bool)
	declaredFKs := make(map[string]string)
	for _, ep := range s.Endpoints() {
		for k, v := range ep.ForeignKeys {
			declaredFKs[k] = strings.Split(v, ".")[0]
		}
		coll, _ := extractCollectionFromPath(ep.Path)
		if coll != "" {
			knownCollections[coll] = true
		}
		trimmed := strings.Trim(ep.Path, "/")
		if trimmed != "" {
			knownCollections[trimmed] = true
			for _, p := range strings.Split(trimmed, "/") {
				if p != "" && !strings.HasPrefix(p, "{") && p != "api" && !strings.HasPrefix(p, "v") {
					knownCollections[p] = true
				}
			}
		}
	}
	for _, c := range memStore.Collections() {
		knownCollections[c] = true
		trimmed := strings.TrimPrefix(c, "/")
		for _, p := range strings.Split(trimmed, "/") {
			if p != "" && !strings.HasPrefix(p, "{") && p != "api" && !strings.HasPrefix(p, "v") {
				knownCollections[p] = true
			}
		}
	}

	var violations []map[string]any

	for _, childCollKey := range memStore.Collections() {
		records, err := s.stateStore.List(ctx, childCollKey)
		if err != nil || len(records) == 0 {
			continue
		}

		childLeaf := childCollKey
		parts := strings.Split(strings.Trim(childCollKey, "/"), "/")
		if len(parts) > 0 {
			childLeaf = parts[len(parts)-1]
		}

		for _, rec := range records {
			if _, del := rec["deletedAt"]; del || runtime.IsExpired(rec) {
				continue
			}
			childID := fmt.Sprint(rec["id"])
			for field, val := range rec {
				if field == "id" || val == nil {
					continue
				}
				valStr := fmt.Sprint(val)
				if valStr == "" || valStr == "<nil>" {
					continue
				}

				parentColl := declaredFKs[field]
				if parentColl == "" {
					if field == "parentId" || field == "parent_id" || field == "managerId" {
						parentColl = childLeaf
					} else {
						parentColl = deriveParentCollection(field, knownCollections)
					}
				}
				if parentColl == "" {
					continue
				}
				if (parentColl == childLeaf || parentColl == childCollKey) && valStr == childID {
					continue
				}

				parentExists := false
				for _, collKey := range memStore.Collections() {
					if collKey == parentColl || strings.HasSuffix(collKey, "/"+parentColl) || strings.HasSuffix(parentColl, "/"+collKey) {
						if pDoc, err := s.stateStore.Get(ctx, collKey, valStr); err == nil && pDoc != nil {
							if _, pDel := pDoc["deletedAt"]; !pDel && !runtime.IsExpired(pDoc) {
								parentExists = true
								break
							}
						}
					}
				}

				if !parentExists {
					violations = append(violations, map[string]any{
						"child_collection":         childLeaf,
						"child_id":                 childID,
						"foreign_key_field":        field,
						"invalid_parent_id":        valStr,
						"target_parent_collection": parentColl,
					})
				}
			}
		}
	}

	return violations
}

func deriveParentCollection(field string, known map[string]bool) string {
	lower := strings.ToLower(field)
	base := ""
	if strings.HasSuffix(lower, "_id") {
		base = strings.TrimSuffix(lower, "_id")
	} else if strings.HasSuffix(field, "Id") && len(field) > 2 {
		base = strings.ToLower(field[:len(field)-2])
	}
	if base == "" {
		return ""
	}
	for k := range known {
		trimmed := strings.Trim(k, "/")
		parts := strings.Split(trimmed, "/")
		leaf := strings.ToLower(parts[len(parts)-1])
		if leaf == base+"s" || leaf == base+"es" || leaf == base || strings.HasPrefix(leaf, base) {
			return leaf
		}
	}
	return base + "s"
}

func extractCollectionFromPath(path string) (string, string) {
	trimmed := strings.Trim(path, "/")
	var nonMeta []string
	for _, p := range strings.Split(trimmed, "/") {
		if p != "" && p != "api" && !(len(p) >= 2 && p[0] == 'v' && p[1] >= '0' && p[1] <= '9') {
			nonMeta = append(nonMeta, p)
		}
	}
	if len(nonMeta) == 0 {
		return "", ""
	}
	if len(nonMeta) == 1 || strings.HasPrefix(nonMeta[1], "{") {
		if len(nonMeta) > 1 {
			return nonMeta[0], nonMeta[1]
		}
		return nonMeta[0], ""
	}
	return nonMeta[len(nonMeta)-1], ""
}

func extractOAuthTokenParams(r *http.Request) (grantType, clientID, scope string) {
	if strings.Contains(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		_ = r.ParseForm()
		return r.Form.Get("grant_type"), r.Form.Get("client_id"), r.Form.Get("scope")
	}
	body, err := io.ReadAll(r.Body)
	if err == nil && len(body) > 0 {
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err == nil {
			gt, _ := payload["grant_type"].(string)
			cid, _ := payload["client_id"].(string)
			sc, _ := payload["scope"].(string)
			return gt, cid, sc
		}
		if values, err := url.ParseQuery(string(body)); err == nil {
			return values.Get("grant_type"), values.Get("client_id"), values.Get("scope")
		}
	}
	return r.URL.Query().Get("grant_type"), r.URL.Query().Get("client_id"), r.URL.Query().Get("scope")
}
