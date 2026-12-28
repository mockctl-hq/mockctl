package runtime

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
)

// CheckStrictMultipartPartContentTypes validates uploaded part MIME types against encoding[part].contentType.
func CheckStrictMultipartPartContentTypes(w http.ResponseWriter, r *http.Request, ep generator.EndpointHandler) bool {
	if len(ep.MultipartPartContentTypes) == 0 {
		return true
	}

	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return true
	}

	if r.MultipartForm == nil {
		_ = r.ParseMultipartForm(32 << 20) // #nosec G120 -- bounded 32MB in-memory parse // #nosec G120 -- bounded 32MB in-memory parse // #nosec G120 -- bounded 32MB in-memory parse
	}
	if r.MultipartForm == nil || r.MultipartForm.File == nil {
		return true
	}

	for partName, allowedPattern := range ep.MultipartPartContentTypes {
		files, exists := r.MultipartForm.File[partName]
		if !exists || len(files) == 0 {
			continue
		}

		for _, fileHeader := range files {
			actualCT := fileHeader.Header.Get("Content-Type")
			if actualCT == "" {
				actualCT = "application/octet-stream"
			}
			if idx := strings.Index(actualCT, ";"); idx != -1 {
				actualCT = strings.TrimSpace(actualCT[:idx])
			}

			if !matchesAllowedContentType(actualCT, allowedPattern) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnprocessableEntity)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":   "Unprocessable Entity",
					"status":  http.StatusUnprocessableEntity,
					"message": fmt.Sprintf("Multipart part '%s' has unsupported Content-Type '%s'; expected '%s'", partName, actualCT, allowedPattern),
				})
				return false
			}
		}
	}

	return true
}

// DeserializeAndValidateMultipartPayload extracts, deserializes nested JSON parts, and validates the reconstructed payload.
func DeserializeAndValidateMultipartPayload(w http.ResponseWriter, r *http.Request, ep generator.EndpointHandler) (map[string]any, bool) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return nil, true
	}
	if r.MultipartForm == nil {
		_ = r.ParseMultipartForm(32 << 20) // #nosec G120 -- bounded 32MB in-memory parse
	}
	if r.MultipartForm == nil {
		return nil, true
	}

	for k := range r.MultipartForm.Value {
		if ep.ReadOnlyProps != nil && ep.ReadOnlyProps[k] {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":   "READ_ONLY_FIELD_IN_MULTIPART",
				"message": fmt.Sprintf("Multipart form field '%s' is declared readOnly in schema and cannot be supplied by client.", k),
				"field":   k,
			})
			return nil, false
		}
	}
	for k := range r.MultipartForm.File {
		if ep.ReadOnlyProps != nil && ep.ReadOnlyProps[k] {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":   "READ_ONLY_FIELD_IN_MULTIPART",
				"message": fmt.Sprintf("Multipart form field '%s' is declared readOnly in schema and cannot be supplied by client.", k),
				"field":   k,
			})
			return nil, false
		}
	}

	payload := make(map[string]any)
	for k, v := range r.MultipartForm.Value {
		if len(v) == 0 {
			continue
		}
		rawVal := v[0]
		expectedCT := ep.MultipartPartContentTypes[k]
		if expectedCT == "application/json" || strings.HasPrefix(expectedCT, "application/json") || (len(rawVal) > 0 && (rawVal[0] == '{' || rawVal[0] == '[')) {
			var parsed any
			if err := UnmarshalWithUseNumber([]byte(rawVal), &parsed); err == nil {
				payload[k] = parsed
				continue
			} else if expectedCT == "application/json" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnprocessableEntity)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":   "Unprocessable Entity",
					"status":  http.StatusUnprocessableEntity,
					"message": fmt.Sprintf("Malformed JSON in multipart part '%s': %s", k, err.Error()),
				})
				return nil, false
			}
		}
		payload[k] = rawVal
	}

	for k, files := range r.MultipartForm.File {
		if len(files) > 0 {
			expectedCT := ep.MultipartPartContentTypes[k]
			if expectedCT == "application/json" || strings.HasPrefix(expectedCT, "application/json") {
				if f, err := files[0].Open(); err == nil {
					dataBytes, _ := io.ReadAll(f)
					_ = f.Close()
					var parsed any
					if err := UnmarshalWithUseNumber(dataBytes, &parsed); err == nil {
						payload[k] = parsed
						continue
					}
				}
			}
			payload[k] = files[0].Filename
		}
	}

	if len(ep.ReadOnlyProps) > 0 {
		if !CheckReadOnlyProperties(w, payload, ep.ReadOnlyProps) {
			return nil, false
		}
	}

	if ep.RequestValidator != nil {
		valBytes, err := json.Marshal(payload)
		if err == nil {
			if valErr := ep.RequestValidator.ValidateJSON(valBytes); valErr != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnprocessableEntity)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":   "Unprocessable Entity",
					"status":  http.StatusUnprocessableEntity,
					"message": valErr.Error(),
				})
				return nil, false
			}
		}
	}

	return payload, true
}

func matchesAllowedContentType(actual, allowedPattern string) bool {
	actual = strings.ToLower(strings.TrimSpace(actual))
	patterns := strings.Split(allowedPattern, ",")
	for _, p := range patterns {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "*" || p == "*/*" || p == actual {
			return true
		}
		if strings.HasSuffix(p, "/*") {
			prefix := strings.TrimSuffix(p, "/*")
			if strings.HasPrefix(actual, prefix+"/") {
				return true
			}
		}
	}
	return false
}
