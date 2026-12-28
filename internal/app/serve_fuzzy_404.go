package app

import (
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/project"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// FindClosestRoute searches registered endpoints for the closest matching path.
func FindClosestRoute(reqPath string, endpoints []project.EndpointHandler) (string, []string) {
	if len(endpoints) == 0 {
		return "", nil
	}

	bestPath := ""
	minDistance := 999
	methodMap := make(map[string][]string)

	for _, ep := range endpoints {
		methodMap[ep.Path] = append(methodMap[ep.Path], ep.Method)
		d := levenshteinDistance(strings.ToLower(reqPath), strings.ToLower(ep.Path))
		if d < minDistance {
			minDistance = d
			bestPath = ep.Path
		}
	}

	// Threshold: within 5 edits or partial prefix match
	if minDistance <= 5 || strings.HasPrefix(strings.ToLower(reqPath), strings.ToLower(bestPath)) {
		return fmt.Sprintf("Did you mean '%s'?", bestPath), methodMap[bestPath]
	}

	return "", nil
}

// buildFuzzy404Response writes an RFC 9110 405 Method Not Allowed if path exists with other methods,
// or an intelligent 404 response with path suggestions if path does not exist.
func buildFuzzy404Response(w http.ResponseWriter, r *http.Request, endpoints []project.EndpointHandler) {
	reqPath := r.URL.Path
	reqMethod := r.Method

	// Check if this exact path exists in endpoints under any method
	var allowedMethods []string
	cleanReq := strings.TrimSuffix(reqPath, "/")
	if cleanReq == "" {
		cleanReq = "/"
	}

	for _, ep := range endpoints {
		cleanEp := strings.TrimSuffix(ep.Path, "/")
		if cleanEp == "" {
			cleanEp = "/"
		}
		if cleanReq == cleanEp || matchEndpointPath(cleanEp, cleanReq) {
			allowedMethods = append(allowedMethods, ep.Method)
		}
	}

	if len(allowedMethods) > 0 {
		// RFC 9110 Section 15.5.6: 405 Method Not Allowed
		hasHead := false
		for _, m := range allowedMethods {
			if m == "HEAD" {
				hasHead = true
			}
		}
		for _, m := range allowedMethods {
			if m == "GET" && !hasHead {
				allowedMethods = append(allowedMethods, "HEAD")
				break
			}
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Allow", strings.Join(append(allowedMethods, "OPTIONS"), ", "))
		detail := fmt.Sprintf("Method '%s' is not allowed on '%s'. Supported methods: %s", reqMethod, reqPath, strings.Join(allowedMethods, ", "))
		resp := map[string]any{
			"success": false,
			"error": map[string]any{
				"code":            "METHOD_NOT_ALLOWED",
				"message":         detail,
				"allowed_methods": allowedMethods,
			},
		}
		shared.WriteErrorOrProblem(w, r, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method Not Allowed", detail, resp)
		return
	}

	suggestion, methods := FindClosestRoute(reqPath, endpoints)
	if suggestion != "" {
		_, _ = fmt.Fprintf(os.Stderr, "⚠️  [404 Not Found] %s %s -> Suggested matching route: %s %v\n",
			shared.SanitizeANSI(reqMethod), shared.SanitizeANSI(reqPath), shared.SanitizeANSI(suggestion), methods)
	}

	accept := r.Header.Get("Accept")
	if strings.Contains(accept, "problem+xml") || strings.Contains(accept, "application/xml") || strings.Contains(accept, "text/xml") {
		safePath := shared.SanitizeXMLText(shared.StripCRLF(reqPath))
		w.Header().Set("Content-Type", "application/problem+xml")
		w.WriteHeader(http.StatusNotFound)
		xmlProblem := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<problem xmlns="urn:ietf:rfc:7807">
  <type>about:blank</type>
  <title>Not Found</title>
  <status>404</status>
  <detail>Resource '%s' not found</detail>
  <instance>%s</instance>
</problem>`, safePath, safePath)
		_, _ = w.Write([]byte(xmlProblem)) // #nosec G705 -- serialized problem details
		return
	}

	suggestionWithMethod := suggestion
	if suggestion != "" && len(methods) > 0 {
		cleanSuggestionPath := strings.TrimSuffix(strings.TrimPrefix(suggestion, "Did you mean '"), "'?")
		matchedMethod := reqMethod
		methodExists := false
		for _, m := range methods {
			if strings.EqualFold(m, reqMethod) {
				methodExists = true
				break
			}
		}
		if !methodExists && len(methods) > 0 {
			matchedMethod = methods[0]
		}
		suggestionWithMethod = fmt.Sprintf("Did you mean '%s %s'?", matchedMethod, cleanSuggestionPath)
	}

	resp := map[string]any{
		"success": false,
		"error": map[string]any{
			"code":              "ROUTE_NOT_FOUND",
			"message":           fmt.Sprintf("Route '%s %s' not found in OpenAPI specification", reqMethod, reqPath),
			"suggestion":        suggestionWithMethod,
			"available_methods": methods,
		},
		"code":             "NOT_FOUND",
		"message":          fmt.Sprintf("Resource '%s' not found", reqPath),
		"suggestion":       suggestion,
		"availableMethods": methods,
	}

	shared.WriteErrorOrProblem(w, r, http.StatusNotFound, "ROUTE_NOT_FOUND", "Not Found", fmt.Sprintf("Route '%s %s' not found in OpenAPI specification", reqMethod, reqPath), resp)
}

func levenshteinDistance(s1, s2 string) int {
	r1, r2 := []rune(s1), []rune(s2)
	n, m := len(r1), len(r2)
	if n == 0 {
		return m
	}
	if m == 0 {
		return n
	}

	matrix := make([][]int, n+1)
	for i := range matrix {
		matrix[i] = make([]int, m+1)
		matrix[i][0] = i
	}
	for j := 0; j <= m; j++ {
		matrix[0][j] = j
	}

	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			cost := 0
			if r1[i-1] != r2[j-1] {
				cost = 1
			}
			matrix[i][j] = min(
				matrix[i-1][j]+1,
				matrix[i][j-1]+1,
				matrix[i-1][j-1]+cost,
			)
		}
	}
	return matrix[n][m]
}

func min(a, b, c int) int {
	if a < b {
		if a < c {
			return a
		}
		return c
	}
	if b < c {
		return b
	}
	return c
}
