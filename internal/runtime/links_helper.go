package runtime

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/spec"
)

type responseLinksKey struct{}

// WithResponseLinks stores the endpoint's response links in the request context.
func WithResponseLinks(r *http.Request, links []spec.ResponseLink) *http.Request {
	if len(links) == 0 {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), responseLinksKey{}, links))
}

// ExtractResponseLinksFromContext retrieves response links from the request context.
func ExtractResponseLinksFromContext(r *http.Request) []spec.ResponseLink {
	if links, ok := r.Context().Value(responseLinksKey{}).([]spec.ResponseLink); ok {
		return links
	}
	return nil
}

// ApplyResponseLinks evaluates OpenAPI 3.0/3.1 links and injects RFC 8288 Link headers.
func ApplyResponseLinks(w http.ResponseWriter, body any, links []spec.ResponseLink) {
	if len(links) == 0 || body == nil {
		return
	}

	bodyMap, ok := body.(map[string]any)
	if !ok {
		return
	}

	for _, link := range links {
		targetPath := link.TargetURL
		if targetPath == "" {
			continue
		}
		for paramName, expr := range link.Parameters {
			var valStr string
			if strings.HasPrefix(expr, "$response.body#/") {
				ptr := strings.TrimPrefix(expr, "$response.body#/")
				if v, exists := bodyMap[ptr]; exists {
					valStr = fmt.Sprint(v)
				}
			} else if strings.HasPrefix(expr, "$response.body.") {
				prop := strings.TrimPrefix(expr, "$response.body.")
				if v, exists := bodyMap[prop]; exists {
					valStr = fmt.Sprint(v)
				}
			} else {
				valStr = expr
			}
			if valStr != "" {
				targetPath = strings.ReplaceAll(targetPath, "{"+paramName+"}", valStr)
			}
		}
		linkHeader := fmt.Sprintf(`<%s>; rel="%s"`, targetPath, link.Rel)
		w.Header().Add("Link", linkHeader)
	}
}
