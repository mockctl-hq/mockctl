package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
)

// HandleRouteNotFound formats an intelligent 404 response with Levenshtein fuzzy guidance (RFC 6.142).
func (e *RuntimeEngine) HandleRouteNotFound(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)

	reqPath := r.URL.Path
	reqMethod := r.Method

	bestPath, availableMethods := e.findClosestRouteSuggestion(reqPath)

	suggestionMethod := reqMethod
	methodFound := false
	for _, m := range availableMethods {
		if strings.EqualFold(m, reqMethod) {
			methodFound = true
			break
		}
	}
	if !methodFound && len(availableMethods) > 0 {
		suggestionMethod = availableMethods[0]
	}

	suggestion := fmt.Sprintf("Did you mean '%s %s'?", suggestionMethod, bestPath)
	if bestPath == "" {
		suggestion = "No similar routes found"
	}

	_, _ = fmt.Fprintf(os.Stderr, "⚠️  [404 Not Found] %s %s -> Suggested matching route: %s %v\n", reqMethod, reqPath, bestPath, availableMethods)

	resp := map[string]any{
		"success": false,
		"error": map[string]any{
			"code":              "ROUTE_NOT_FOUND",
			"message":           fmt.Sprintf("Route '%s %s' not found in OpenAPI specification", reqMethod, reqPath),
			"suggestion":        suggestion,
			"available_methods": availableMethods,
		},
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func (e *RuntimeEngine) findClosestRouteSuggestion(reqPath string) (string, []string) {
	if e.definition == nil || len(e.definition.Endpoints) == 0 {
		return "", nil
	}

	pathMethods := make(map[string][]string)
	for _, ep := range e.definition.Endpoints {
		pathMethods[ep.Path] = append(pathMethods[ep.Path], ep.Method)
	}

	bestDistance := 999999
	bestPath := ""

	cleanReq := strings.Trim(reqPath, "/")

	for path := range pathMethods {
		cleanPath := strings.Trim(path, "/")
		dist := levenshteinDistance(cleanReq, cleanPath)

		// Bonus if last segment matches (e.g. singular/plural user vs users)
		reqSegments := strings.Split(cleanReq, "/")
		pathSegments := strings.Split(cleanPath, "/")
		if len(reqSegments) > 0 && len(pathSegments) > 0 {
			reqLast := reqSegments[len(reqSegments)-1]
			pathLast := pathSegments[len(pathSegments)-1]
			if strings.HasPrefix(pathLast, reqLast) || strings.HasPrefix(reqLast, pathLast) {
				dist -= 2
			}
		}

		if dist < bestDistance {
			bestDistance = dist
			bestPath = path
		}
	}

	methods := pathMethods[bestPath]
	sort.Strings(methods)
	return bestPath, methods
}

func levenshteinDistance(s1, s2 string) int {
	r1, r2 := []rune(s1), []rune(s2)
	d := make([][]int, len(r1)+1)
	for i := range d {
		d[i] = make([]int, len(r2)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(r1); i++ {
		for j := 1; j <= len(r2); j++ {
			cost := 1
			if r1[i-1] == r2[j-1] {
				cost = 0
			}
			d[i][j] = minInt(d[i-1][j]+1, minInt(d[i][j-1]+1, d[i-1][j-1]+cost))
		}
	}
	return d[len(r1)][len(r2)]
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
