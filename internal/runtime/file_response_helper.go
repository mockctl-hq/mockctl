package runtime

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/shared"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

// ExtractRequestedFile checks for ?__file= or Prefer: file=.
func ExtractRequestedFile(r *http.Request) string {
	if qFile := r.URL.Query().Get("__file"); qFile != "" {
		return qFile
	}
	prefer := r.Header.Get("Prefer")
	if prefer == "" {
		return ""
	}
	for _, part := range strings.Split(prefer, ";") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "file=") {
			raw := strings.TrimPrefix(part, "file=")
			return strings.Trim(raw, "\"")
		}
	}
	for _, part := range strings.Split(prefer, ",") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "file=") {
			raw := strings.TrimPrefix(part, "file=")
			return strings.Trim(raw, "\"")
		}
	}
	return ""
}

// TryServeInjectedFile attempts to read and stream a file injected via Prefer: file= or ?__file=.
// Returns true if a file was served.
func TryServeInjectedFile(w http.ResponseWriter, r *http.Request, filePath string, status int) bool {
	if filepath.IsAbs(filepath.Clean(filePath)) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"FORBIDDEN","message":"Path traversal prohibited"}`))
		return true
	}
	safePath, err := shared.ResolveContainedPath(".", filePath)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"FORBIDDEN","message":"Path traversal prohibited"}`))
		return true
	}

	data, err := os.ReadFile(safePath) // #nosec G304,G703 -- safePath was validated against the configured root above
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"FILE_NOT_FOUND","message":"Requested fixture file does not exist"}`))
		return true
	}

	mimeType := http.DetectContentType(data)
	w.Header().Set("Content-Type", mimeType)
	ApplyContentDisposition(w, r, mimeType)
	w.WriteHeader(status)
	_, _ = w.Write(data) // #nosec G705 -- serves a local fixture file with a detected content type
	return true
}

// SerializeBody converts the body into bytes according to content type and xml negotiation (RFC 6.167).
func SerializeBody(body any, isXML bool, contentType string) []byte {
	return SerializeBodyWithSchema(body, isXML, contentType, nil)
}

// SerializeBodyWithSchema converts the body into bytes honoring schema XML metadata when present (RFC 6.105).
func SerializeBodyWithSchema(body any, isXML bool, contentType string, schema *spec.NormalizedSchema) []byte {
	if body == nil {
		return nil
	}
	if b, ok := body.([]byte); ok {
		return b
	}
	if isXML {
		return serializeXMLWithSchema(body, schema)
	}
	if isBinaryMime(contentType) {
		if body == nil {
			return syntheticBinaryBytes(contentType)
		}
		if s, ok := body.(string); ok {
			trimmed := strings.TrimSpace(s)
			if trimmed == "" || trimmed == "bW9ja2N0bC1iaW5hcnktZGF0YQ==" {
				return syntheticBinaryBytes(contentType)
			}
			if decoded, err := base64.StdEncoding.DecodeString(trimmed); err == nil {
				return decoded
			}
			return []byte(s)
		}
	}
	if strings.HasPrefix(contentType, "text/") {
		if s, ok := body.(string); ok {
			return []byte(s)
		}
	}
	b, _ := json.Marshal(body)
	return b
}

func isBinaryMime(ct string) bool {
	ct = strings.ToLower(ct)
	return strings.HasPrefix(ct, "image/") ||
		strings.HasPrefix(ct, "audio/") ||
		strings.HasPrefix(ct, "video/") ||
		strings.Contains(ct, "application/pdf") ||
		strings.Contains(ct, "application/zip") ||
		strings.Contains(ct, "application/gzip") ||
		strings.Contains(ct, "application/octet-stream")
}

func syntheticBinaryBytes(ct string) []byte {
	lower := strings.ToLower(ct)
	switch {
	case strings.Contains(lower, "image/png"):
		return []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4, 0x89}
	case strings.Contains(lower, "image/jpeg"):
		return []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0xFF, 0xD9}
	case strings.Contains(lower, "application/pdf"):
		return []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n")
	default:
		return []byte("mockctl-binary-data")
	}
}
