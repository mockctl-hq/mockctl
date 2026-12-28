package runtime

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// ApplyContentDisposition applies RFC 6266 Content-Disposition header based on client Prefer / query
// or automatic binary media type synthesis.
func ApplyContentDisposition(w http.ResponseWriter, r *http.Request, contentType string) {
	// 1. Check client override via ?__disposition= or Prefer: disposition=
	if qDisp := r.URL.Query().Get("__disposition"); qDisp != "" {
		w.Header().Set("Content-Disposition", SanitizeHeaderVal(qDisp))
		return
	}
	if pref := r.Header.Get("Prefer"); strings.Contains(pref, "disposition=") {
		parts := strings.Split(pref, ";")
		for _, p := range parts {
			trimmed := strings.TrimSpace(p)
			if strings.HasPrefix(trimmed, "disposition=") {
				val := strings.Trim(strings.TrimPrefix(trimmed, "disposition="), "\"")
				w.Header().Set("Content-Disposition", SanitizeHeaderVal(val))
				return
			}
		}
	}

	// 2. If already set by headers, skip
	if w.Header().Get("Content-Disposition") != "" {
		return
	}

	// 3. Automatic synthesis for binary & downloadable media types
	ct := strings.ToLower(contentType)
	isDownloadable := strings.Contains(ct, "application/pdf") ||
		strings.Contains(ct, "text/csv") ||
		strings.Contains(ct, "application/zip") ||
		strings.Contains(ct, "application/octet-stream") ||
		strings.HasPrefix(ct, "image/") ||
		strings.HasPrefix(ct, "video/") ||
		strings.HasPrefix(ct, "audio/")

	if isDownloadable {
		ext := extensionForMime(ct)
		baseName := path.Base(SanitizeHeaderVal(r.URL.Path))
		baseName = strings.ReplaceAll(baseName, "\"", "")
		baseName = strings.ReplaceAll(baseName, "..", "")
		if baseName == "" || baseName == "/" || baseName == "." {
			baseName = "download"
		}
		if !strings.Contains(baseName, ".") && ext != "" {
			baseName = baseName + ext
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, SanitizeHeaderVal(baseName)))
	}
}

func extensionForMime(ct string) string {
	switch {
	case strings.Contains(ct, "application/pdf"):
		return ".pdf"
	case strings.Contains(ct, "text/csv"):
		return ".csv"
	case strings.Contains(ct, "application/zip"):
		return ".zip"
	case strings.Contains(ct, "image/png"):
		return ".png"
	case strings.Contains(ct, "image/jpeg"):
		return ".jpg"
	case strings.Contains(ct, "image/gif"):
		return ".gif"
	case strings.Contains(ct, "application/octet-stream"):
		return ".bin"
	default:
		return ""
	}
}

// ApplyRedirectionHeaders sets the RFC 9110 Location header and payload for 3xx responses.
func ApplyRedirectionHeaders(w http.ResponseWriter, r *http.Request, status int, body *any) {
	if status < 300 || status >= 400 {
		return
	}

	// For 304 Not Modified, body must be omitted per RFC 9110 Section 15.4.5
	if status == http.StatusNotModified {
		*body = nil
		return
	}

	// 1. Resolve Location precedence:
	// a. ?__location= query param
	// b. Prefer: location="..."
	// c. Existing Location header
	// d. Fallback: "/"
	targetLoc := r.URL.Query().Get("__location")
	if targetLoc == "" {
		if pref := r.Header.Get("Prefer"); strings.Contains(pref, "location=") {
			for _, p := range strings.Split(pref, ";") {
				trimmed := strings.TrimSpace(p)
				if strings.HasPrefix(trimmed, "location=") {
					targetLoc = strings.Trim(strings.TrimPrefix(trimmed, "location="), "\"")
				}
			}
		}
	}
	if targetLoc == "" {
		targetLoc = w.Header().Get("Location")
	}
	if targetLoc == "" {
		targetLoc = "/"
	}
	targetLoc = ValidateSafeRedirectLocation(targetLoc)

	w.Header().Set("Location", targetLoc)

	// If body is empty, synthesize a minimal redirect payload. HTML is the
	// default (browser-friendly); JSON is kept only when the client explicitly
	// prefers it over HTML.
	if *body == nil {
		accept := r.Header.Get("Accept")
		wantsJSON := strings.Contains(accept, "application/json") &&
			!strings.Contains(accept, "text/html") && !strings.Contains(accept, "*/*")
		if wantsJSON {
			w.Header().Set("Content-Type", "application/json")
			*body = map[string]any{
				"status":   status,
				"location": targetLoc,
				"message":  fmt.Sprintf("Redirecting to %s", targetLoc),
			}
		} else {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			safeLoc := html.EscapeString(targetLoc)
			*body = fmt.Sprintf(`<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="refresh" content="0; url=%s"><title>Redirecting</title></head><body><p>Redirecting to <a href="%s">%s</a></p></body></html>`, safeLoc, safeLoc, safeLoc)
		}
	}
}

// CleanseRepresentationHeaders removes representation metadata headers for 304/204/205 per RFC 9110 Section 15.4.5.
func CleanseRepresentationHeaders(h http.Header) {
	h.Del("Content-Type")
	h.Del("Content-Length")
	h.Del("Content-Encoding")
	h.Del("Content-Range")
	h.Del("Transfer-Encoding")
}

// ApplyReturnPreference handles RFC 7240 Prefer: return=minimal / return=representation on mutations.
func ApplyReturnPreference(w http.ResponseWriter, r *http.Request, status *int, body *any) {
	if r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodPatch && r.Method != http.MethodDelete {
		return
	}
	pref := r.Header.Get("Prefer")
	if pref == "" {
		return
	}
	if strings.Contains(pref, "return=minimal") {
		w.Header().Set("Preference-Applied", "return=minimal")
		*body = nil
		if *status == http.StatusOK || *status == http.StatusCreated {
			*status = http.StatusNoContent
		}
	} else if strings.Contains(pref, "return=representation") {
		w.Header().Set("Preference-Applied", "return=representation")
	}
}

// ApplyClearSiteData dynamically injects the W3C Clear-Site-Data response header (RFC 6.248).
func ApplyClearSiteData(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("__clear_site_data")
	if raw == "" {
		raw = r.URL.Query().Get("clear_site_data")
	}

	fromPrefer := false
	if raw == "" {
		pref := r.Header.Get("Prefer")
		if idx := strings.Index(pref, "clear-site-data="); idx >= 0 {
			fromPrefer = true
			part := pref[idx+len("clear-site-data="):]
			inQuote := false
			for i := 0; i < len(part); i++ {
				if part[i] == '"' {
					inQuote = !inQuote
				} else if !inQuote && (part[i] == ';' || part[i] == ',') {
					part = part[:i]
					break
				}
			}
			raw = strings.Trim(strings.TrimSpace(part), "\"';")
		}
	}

	if raw == "" {
		return
	}

	if strings.EqualFold(raw, "all") || raw == "*" {
		w.Header().Set("Clear-Site-Data", `"*"`)
	} else {
		tokens := strings.FieldsFunc(raw, func(c rune) bool {
			return c == ',' || c == ';' || c == ' '
		})
		var valid []string
	clearLoop:
		for _, tok := range tokens {
			clean := strings.ToLower(strings.Trim(tok, "\" '"))
			switch clean {
			case "cache":
				valid = append(valid, `"cache"`)
			case "cookies":
				valid = append(valid, `"cookies"`)
			case "storage":
				valid = append(valid, `"storage"`)
			case "executioncontexts":
				valid = append(valid, `"executionContexts"`)
			case "*", "all":
				valid = []string{`"*"`}
				break clearLoop
			}
		}
		if len(valid) > 0 {
			w.Header().Set("Clear-Site-Data", strings.Join(valid, ", "))
		}
	}

	if fromPrefer && w.Header().Get("Clear-Site-Data") != "" {
		if existing := w.Header().Get("Preference-Applied"); existing != "" {
			w.Header().Set("Preference-Applied", existing+", clear-site-data")
		} else {
			w.Header().Set("Preference-Applied", "clear-site-data")
		}
	}
}

// ValidateSafeRedirectLocation blocks CRLF injection and javascript:/data: schemes in Location headers.
func ValidateSafeRedirectLocation(target string) string {
	clean := shared.StripCRLF(strings.TrimSpace(target))
	if clean == "" {
		return "/"
	}
	if strings.Contains(clean, "://") {
		if u, err := url.Parse(clean); err == nil {
			s := strings.ToLower(u.Scheme)
			if s != "http" && s != "https" {
				return "/"
			}
		}
	} else if strings.HasPrefix(strings.ToLower(clean), "javascript:") || strings.HasPrefix(strings.ToLower(clean), "data:") {
		return "/"
	}
	return clean
}
