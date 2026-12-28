package app

import (
	"encoding/json"
	"fmt"
	htmlpkg "html"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const scalarDocsHTML = `<!doctype html>
<html lang="en">
  <head>
    <title>Mockctl API Documentation</title>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1" />
    <style>
      body { margin: 0; padding: 0; }
    </style>
  </head>
  <body>
    <script id="api-reference" data-url="/__mockctl/spec"></script>
    <script src="https://cdn.jsdelivr.net/npm/@scalar/api-reference"></script>
  </body>
</html>`

func buildDocsHandler() http.HandlerFunc {
	const docsCSP = "default-src 'self'; script-src 'self' https://cdn.jsdelivr.net 'unsafe-inline'; style-src 'self' 'unsafe-inline' https://cdn.jsdelivr.net https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com https://cdn.jsdelivr.net data:; img-src 'self' data: https:; connect-src 'self' http: https:; frame-ancestors 'none'"
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAdminMethodNotAllowed(w)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", docsCSP)
		html := scalarDocsHTML
		if r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-Host") != "" || r.Header.Get("X-Forwarded-Proto") != "" {
			if base := resolveForwardedOrigin(r); base != "" {
				html = strings.Replace(html, `data-url="/__mockctl/spec"`, fmt.Sprintf(`data-url="%s/__mockctl/spec"`, htmlpkg.EscapeString(base)), 1)
			}
		}
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, html) // #nosec G705 -- static embedded HTML; dynamic origin is HTML-escaped
	}
}

func buildRawSpecHandler(specPath string, rawSpecBytes []byte, multiSpecs map[string][]byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAdminMethodNotAllowed(w)
			return
		}
		service := r.URL.Query().Get("service")
		var content []byte
		if service != "" {
			if multiSpecs != nil && len(multiSpecs[service]) > 0 {
				content = multiSpecs[service]
			} else {
				writeAdminError(w, http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("service '%s' not found", service))
				return
			}
		} else {
			content = rawSpecBytes
			if len(content) == 0 && specPath != "" {
				cleanSpec := filepath.Clean(specPath)
				if resolved, rErr := filepath.EvalSymlinks(cleanSpec); rErr == nil {
					cleanSpec = resolved
				}
				var err error
				content, err = os.ReadFile(cleanSpec)
				if err != nil {
					writeAdminError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Failed to read spec file")
					return
				}
			}
		}

		targetFormat := strings.ToLower(r.URL.Query().Get("format"))
		if targetFormat == "" {
			accept := strings.ToLower(r.Header.Get("Accept"))
			if strings.Contains(accept, "application/json") {
				targetFormat = "json"
			} else if strings.Contains(accept, "application/yaml") || strings.Contains(accept, "text/yaml") {
				targetFormat = "yaml"
			}
		}

		if targetFormat == "json" || targetFormat == "yaml" {
			if converted, cType, err := convertSpecFormat(content, targetFormat); err == nil {
				w.Header().Set("Content-Type", cType)
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(converted)
				return
			}
		}

		contentType := "application/yaml"
		if strings.HasSuffix(strings.ToLower(specPath), ".json") || json.Valid(content) {
			contentType = "application/json"
		}

		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(content)
	}
}

func convertSpecFormat(content []byte, targetFormat string) ([]byte, string, error) {
	if targetFormat == "json" {
		if json.Valid(content) {
			return content, "application/json", nil
		}
		var node any
		if err := yaml.Unmarshal(content, &node); err != nil {
			return nil, "", err
		}
		node = sanitizeForJSON(node)
		jsonBytes, err := json.MarshalIndent(node, "", "  ")
		if err != nil {
			return nil, "", err
		}
		return jsonBytes, "application/json", nil
	}

	if targetFormat == "yaml" {
		if !json.Valid(content) {
			return content, "application/yaml", nil
		}
		var node any
		if err := json.Unmarshal(content, &node); err != nil {
			return nil, "", err
		}
		yamlBytes, err := yaml.Marshal(node)
		if err != nil {
			return nil, "", err
		}
		return yamlBytes, "application/yaml", nil
	}

	return content, "", nil
}

func sanitizeForJSON(v any) any {
	switch val := v.(type) {
	case map[any]any:
		res := make(map[string]any, len(val))
		for k, child := range val {
			res[fmt.Sprint(k)] = sanitizeForJSON(child)
		}
		return res
	case map[string]any:
		res := make(map[string]any, len(val))
		for k, child := range val {
			res[k] = sanitizeForJSON(child)
		}
		return res
	case []any:
		res := make([]any, len(val))
		for i, child := range val {
			res[i] = sanitizeForJSON(child)
		}
		return res
	default:
		return val
	}
}
