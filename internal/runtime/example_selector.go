package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
)

// ExtractRequestedExampleIndex returns requested plural schema.examples index if specified.
func ExtractRequestedExampleIndex(r *http.Request) (int, bool) {
	if qIdx := r.URL.Query().Get("__example_index"); qIdx != "" {
		if n, err := strconv.Atoi(qIdx); err == nil {
			return n, true
		}
	}
	prefer := r.Header.Get("Prefer")
	for _, sep := range []string{";", ","} {
		for _, part := range strings.Split(prefer, sep) {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(strings.ToLower(part), "example-index=") {
				raw := strings.Trim(strings.SplitN(part, "=", 2)[1], "\"")
				if n, err := strconv.Atoi(raw); err == nil {
					return n, true
				}
			}
		}
	}
	return 0, false
}

// ExtractRequestedExample gets requested example name from Prefer: example= or ?__example=.
func ExtractRequestedExample(r *http.Request) string {
	if qEx := r.URL.Query().Get("__example"); qEx != "" {
		return qEx
	}
	if vEx := r.Header.Get("X-Mockctl-Example"); vEx != "" {
		return vEx
	}
	prefer := r.Header.Get("Prefer")
	if prefer == "" {
		return ""
	}
	for _, part := range strings.Split(prefer, ";") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(strings.ToLower(part), "example=") {
			raw := strings.TrimPrefix(part, "example=")
			raw = strings.TrimPrefix(raw, "EXAMPLE=")
			return strings.Trim(raw, "\"")
		}
	}
	for _, part := range strings.Split(prefer, ",") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(strings.ToLower(part), "example=") {
			raw := strings.TrimPrefix(part, "example=")
			raw = strings.TrimPrefix(raw, "EXAMPLE=")
			return strings.Trim(raw, "\"")
		}
	}
	return ""
}

// CheckExampleSelection handles example lookup, MIME scoping, plural example-index, strict validation, and warning headers.
// Returns (exampleBody, matched, shouldHalt)
func CheckExampleSelection(w http.ResponseWriter, r *http.Request, endpoint generator.EndpointHandler, tmpl generator.ResponseTemplate, strict bool) (any, bool, bool) {
	if idx, hasIdx := ExtractRequestedExampleIndex(r); hasIdx && len(tmpl.ExamplesList) > 0 {
		if idx < 0 || idx >= len(tmpl.ExamplesList) {
			idx = 0 // Fall back to index 0 on out-of-bounds per Plural Example Bounds Guard
		}
		return tmpl.ExamplesList[idx], true, false
	}

	reqEx := ExtractRequestedExample(r)
	if reqEx == "" {
		if endpoint.MockExample != "" {
			reqEx = endpoint.MockExample
		} else {
			return tmpl.Body, false, false
		}
	}

	// Negotiated MIME-scoped example lookup first (RFC 6.246)
	accept := strings.ToLower(strings.TrimSpace(r.Header.Get("Accept")))
	matchedMimeBlock := false
	if accept != "" && len(tmpl.MimeExamples) > 0 {
		mimeKeys := make([]string, 0, len(tmpl.MimeExamples))
		for k := range tmpl.MimeExamples {
			mimeKeys = append(mimeKeys, k)
		}
		sort.Strings(mimeKeys)
		bestMime, ok := NegotiateContentType(accept, mimeKeys, "")
		if ok && bestMime != "" {
			if exMap, ok := tmpl.MimeExamples[bestMime]; ok {
				matchedMimeBlock = true
				if exBody, found := exMap[reqEx]; found {
					return exBody, true, false
				}
			}
		}
	}

	if !matchedMimeBlock && len(tmpl.Examples) > 0 {
		if exBody, found := tmpl.Examples[reqEx]; found {
			return exBody, true, false
		}
	}

	avail := endpoint.AvailableExamples
	if len(avail) == 0 {
		for k := range tmpl.Examples {
			avail = append(avail, k)
		}
	}
	if len(avail) == 0 {
		avail = []string{"default"}
	}

	if strict {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error":     "EXAMPLE_NOT_FOUND",
			"message":   fmt.Sprintf("Example %q not found on operation; available: %v", reqEx, avail),
			"available": avail,
		})
		return nil, false, true
	}

	warning := SanitizeHeaderVal(fmt.Sprintf("Example '%s' not found on operation; fell back to 'default'. Available: %v", reqEx, avail))
	w.Header().Set("X-Mockctl-Warning", warning)
	return tmpl.Body, false, false
}

// ApplyExampleSelection applies example overrides to the endpoint, writing errors or warnings if needed.
// Returns false if request should halt.
func ApplyExampleSelection(w http.ResponseWriter, r *http.Request, endpoint *generator.EndpointHandler, strict bool) bool {
	_, hasIdx := ExtractRequestedExampleIndex(r)
	if ExtractRequestedExample(r) == "" && !hasIdx && endpoint.MockExample == "" {
		return true
	}
	st, tmpl, ok := getMatchingTemplate(*endpoint, r)
	if !ok {
		return true
	}
	newBody, matched, halt := CheckExampleSelection(w, r, *endpoint, tmpl, strict)
	if halt {
		return false
	}
	if matched {
		cloned := make(map[int]generator.ResponseTemplate, len(endpoint.Responses))
		for k, v := range endpoint.Responses {
			cloned[k] = v
		}
		tmpl.Body = newBody
		cloned[st] = tmpl
		endpoint.Responses = cloned
	}
	return true
}
