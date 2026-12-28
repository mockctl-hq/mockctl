package runtime

import (
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// InspectDeprecatedParameters checks deprecated query, path, and header parameters.
// Under --reject-deprecated-properties it rejects matching query/path usage with 422; otherwise emits warning headers.
func InspectDeprecatedParameters(w http.ResponseWriter, r *http.Request, ep generator.EndpointHandler, rejectDeprecated bool) bool {
	var usedProps []string
	seen := make(map[string]bool)

	for _, p := range ep.DeprecatedParams {
		if r.URL.Query().Has(p) && !seen[p] {
			seen[p] = true
			usedProps = append(usedProps, p)
			w.Header().Set("Deprecation", "@true")
			_, _ = fmt.Fprintf(os.Stderr, "⚠️  [DEPRECATED PARAM] Query parameter '%s' on %s is deprecated\n", shared.SanitizeANSI(p), shared.SanitizeANSI(r.URL.Path))
		}
	}

	if len(ep.DeprecatedPathParams) > 0 {
		pathVals := extractPathParams(ep.Path, r.URL.Path)
		for _, pp := range ep.DeprecatedPathParams {
			if _, ok := pathVals[pp]; ok && !seen[pp] {
				seen[pp] = true
				usedProps = append(usedProps, pp)
				w.Header().Set("Deprecation", "@true")
				_, _ = fmt.Fprintf(os.Stderr, "⚠️  [DEPRECATED PARAM] Path parameter '%s' on %s is deprecated\n", shared.SanitizeANSI(pp), shared.SanitizeANSI(r.URL.Path))
			}
		}
	}

	for _, h := range ep.DeprecatedHeaders {
		if r.Header.Get(h) != "" {
			w.Header().Set("Deprecation", "@true")
			_, _ = fmt.Fprintf(os.Stderr, "⚠️  [DEPRECATED HEADER] Request header '%s' on %s is deprecated\n", shared.SanitizeANSI(h), shared.SanitizeANSI(r.URL.Path))
		}
	}

	if len(usedProps) > 0 {
		joined := strings.Join(usedProps, ", ")
		if rejectDeprecated {
			FormatDeprecatedError(w, joined)
			return false
		}
		AppendDeprecatedPropsHeader(w, joined)
	}
	return true
}

// AppendDeprecatedPropsHeader merges newly detected deprecated field names into X-Mockctl-Deprecated-Properties.
func AppendDeprecatedPropsHeader(w http.ResponseWriter, propsCSV string) {
	if propsCSV == "" {
		return
	}
	existing := strings.TrimSpace(w.Header().Get("X-Mockctl-Deprecated-Properties"))
	if existing == "" {
		w.Header().Set("X-Mockctl-Deprecated-Properties", propsCSV)
		return
	}
	seen := make(map[string]bool)
	var merged []string
	for _, part := range append(strings.Split(existing, ","), strings.Split(propsCSV, ",")...) {
		p := strings.TrimSpace(part)
		if p != "" && !seen[p] {
			seen[p] = true
			merged = append(merged, p)
		}
	}
	w.Header().Set("X-Mockctl-Deprecated-Properties", strings.Join(merged, ", "))
}
