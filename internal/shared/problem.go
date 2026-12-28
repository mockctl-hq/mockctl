package shared

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// WantsProblemXML returns true when the request prefers RFC 7807 application/problem+xml.
func WantsProblemXML(r *http.Request) bool {
	if r == nil {
		return false
	}
	return strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/problem+xml")
}

// WantsProblemJSON returns true when the request prefers RFC 7807 application/problem+json.
func WantsProblemJSON(r *http.Request) bool {
	if r == nil {
		return false
	}
	return strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/problem+json")
}

// WriteErrorOrProblem writes RFC 7807 application/problem+xml, application/problem+json, or standard JSON error payload.
func WriteErrorOrProblem(w http.ResponseWriter, r *http.Request, status int, code, title, detail string, standardBody any) {
	if WantsProblemXML(r) {
		instance := ""
		if r != nil && r.URL != nil {
			instance = r.URL.Path
		}
		if title == "" {
			title = http.StatusText(status)
		}
		w.Header().Set("Content-Type", "application/problem+xml")
		w.WriteHeader(status)
		xmlBody := fmt.Sprintf("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<problem xmlns=\"urn:ietf:rfc:7807\">\n  <type>about:blank</type>\n  <title>%s</title>\n  <status>%d</status>\n  <detail>%s</detail>\n  <instance>%s</instance>\n</problem>",
			SanitizeXMLText(title), status, SanitizeXMLText(detail), SanitizeXMLText(instance))
		_, _ = w.Write([]byte(xmlBody)) // #nosec G705 -- serialized problem details, not HTML
		return
	}
	if WantsProblemJSON(r) {
		instance := ""
		if r != nil && r.URL != nil {
			instance = r.URL.Path
		}
		if title == "" {
			title = http.StatusText(status)
		}
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"type":     "about:blank",
			"title":    title,
			"status":   status,
			"detail":   detail,
			"instance": instance,
			"code":     code,
			"success":  false,
		})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(standardBody)
}
