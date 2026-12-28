package runtime

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
)

// ExtractRequestedVariant extracts polymorphic variant name or index from headers or query.
func ExtractRequestedVariant(r *http.Request) string {
	if q := r.URL.Query().Get("__variant"); q != "" {
		return q
	}
	if q := r.URL.Query().Get("__oneof_index"); q != "" {
		return q
	}
	prefer := r.Header.Get("Prefer")
	if prefer == "" {
		return ""
	}
	for _, part := range strings.Split(prefer, ";") {
		part = strings.TrimSpace(part)
		lower := strings.ToLower(part)
		for _, prefix := range []string{"variant=", "oneof-index=", "schema="} {
			if strings.HasPrefix(lower, prefix) {
				return strings.Trim(strings.TrimPrefix(part, part[:len(prefix)]), "\"")
			}
		}
	}
	for _, part := range strings.Split(prefer, ",") {
		part = strings.TrimSpace(part)
		lower := strings.ToLower(part)
		for _, prefix := range []string{"variant=", "oneof-index=", "schema="} {
			if strings.HasPrefix(lower, prefix) {
				return strings.Trim(strings.TrimPrefix(part, part[:len(prefix)]), "\"")
			}
		}
	}
	return ""
}

// ApplyVariantSelection inspects polymorphic response variants and updates response template body.
// If requested variant is unknown, it halts with RFC 9110 422 Unprocessable Entity.
func ApplyVariantSelection(w http.ResponseWriter, r *http.Request, endpoint *generator.EndpointHandler) bool {
	reqVariant := ExtractRequestedVariant(r)
	if reqVariant == "" {
		return true
	}

	st, tmpl, ok := getMatchingTemplate(*endpoint, r)
	if !ok {
		return true
	}

	cloned := make(map[int]generator.ResponseTemplate, len(endpoint.Responses))
	for k, v := range endpoint.Responses {
		cloned[k] = v
	}
	setVariant := func(body any) bool {
		tmpl.Body = body
		cloned[st] = tmpl
		endpoint.Responses = cloned
		return true
	}

	if len(tmpl.Variants) > 0 {
		// Look up by direct key or lowercase
		if vBody, found := tmpl.Variants[reqVariant]; found {
			return setVariant(vBody)
		}
		if vBody, found := tmpl.Variants[strings.ToLower(reqVariant)]; found {
			return setVariant(vBody)
		}
		// Look up by integer index
		if idx, err := strconv.Atoi(reqVariant); err == nil && idx >= 0 && idx < len(tmpl.VariantList) {
			return setVariant(tmpl.VariantList[idx])
		}
	}

	// Unknown polymorphic variant -> 422 Unprocessable Entity
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":   "unknown polymorphic variant",
		"message": "Polymorphic variant '" + reqVariant + "' not found on operation union",
		"status":  http.StatusUnprocessableEntity,
	})
	return false
}
