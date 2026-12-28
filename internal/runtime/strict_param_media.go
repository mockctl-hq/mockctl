package runtime

import (
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

func CheckStrictOptionalMultipartBinaryParts(w http.ResponseWriter, r *http.Request, ep generator.EndpointHandler) bool {
	if len(ep.OptionalFileProps) == 0 || !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		return true
	}
	if r.MultipartForm == nil {
		_ = r.ParseMultipartForm(10 * 1024 * 1024) // #nosec G120 -- bounded 10MB in-memory parse
	}
	if r.MultipartForm == nil {
		return true
	}
	for _, propName := range ep.OptionalFileProps {
		if textVals, isText := r.MultipartForm.Value[propName]; isText && len(textVals) > 0 {
			if _, isFile := r.MultipartForm.File[propName]; !isFile {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnprocessableEntity)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": false,
					"error": map[string]any{
						"code":    "INVALID_MULTIPART_FILE_PART",
						"message": fmt.Sprintf("Property '%s' declares format: binary and must be uploaded as a multipart file part", propName),
						"field":   propName,
					},
				})
				return false
			}
		}
	}
	return true
}

// NormalizeAndValidateRequestMediaAndQuery handles strict Content-Type matching, boolean flag coercion, pipe/space splitting, and singular array wrapping.
func NormalizeAndValidateRequestMediaAndQuery(w http.ResponseWriter, r *http.Request, ep generator.EndpointHandler, strict bool) bool {
	if strict && len(ep.RequestContentTypes) > 0 &&
		(r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch) {
		ct := r.Header.Get("Content-Type")
		if ct != "" || r.ContentLength > 0 {
			mediaType, _, _ := mime.ParseMediaType(ct)
			allowed := false
			for _, dec := range ep.RequestContentTypes {
				dLow := strings.ToLower(strings.TrimSpace(dec))
				if dLow == mediaType || dLow == "*/*" || (strings.HasSuffix(dLow, "/*") && strings.HasPrefix(mediaType, strings.TrimSuffix(dLow, "*"))) {
					allowed = true
					break
				}
			}
			if !allowed {
				SendProblemOrJSONError(w, r, "UNSUPPORTED_MEDIA_TYPE",
					fmt.Sprintf("Content-Type '%s' is not supported. Expected: %s", mediaType, strings.Join(ep.RequestContentTypes, ", ")),
					http.StatusUnsupportedMediaType)
				return false
			}
		}
	}

	q := r.URL.Query()
	changed := false
	for qKey, vals := range q {
		if c, ok := ep.QueryParamConstraints[qKey]; ok && c != nil && strings.EqualFold(c.Type, "boolean") {
			if len(vals) == 1 && vals[0] == "" {
				q.Set(qKey, "true")
				changed = true
			}
		}
		delim := ""
		if ep.PipeQueryParams[qKey] {
			delim = "|"
		} else if ep.SpaceQueryParams[qKey] {
			delim = " "
		}
		if delim != "" && len(vals) == 1 && strings.Contains(vals[0], delim) {
			parts := strings.Split(vals[0], delim)
			if len(parts) > 1000 {
				parts = parts[:1000]
			}
			q[qKey] = parts
			changed = true
		}
	}
	if changed {
		r.URL.RawQuery = q.Encode()
	}
	return true
}

// NormalizeArrayQueryValues expands declared array parameters into typed
// one-element-or-more slices after strict validation has inspected the raw
// wire representation (Section 6.209). A singular scalar becomes an explicit
// one-element slice; comma-delimited values are split for explode=false.
func NormalizeArrayQueryValues(r *http.Request, arrayParams map[string]bool, constraints map[string]*spec.HeaderParamConstraint) {
	if r == nil || len(arrayParams) == 0 {
		return
	}
	q := r.URL.Query()
	changed := false
	for key := range arrayParams {
		vals, ok := q[key]
		if !ok {
			continue
		}
		explode := false
		if c := constraints[key]; c != nil && c.Explode != nil {
			explode = *c.Explode
		}
		if explode {
			continue // repeated parameters already represent the array
		}
		expanded := make([]string, 0, len(vals))
		for _, v := range vals {
			if strings.Contains(v, ",") {
				expanded = append(expanded, strings.Split(v, ",")...)
			} else {
				expanded = append(expanded, v)
			}
		}
		if len(expanded) > 1000 {
			expanded = expanded[:1000]
		}
		q[key] = expanded
		changed = true
	}
	if changed {
		r.URL.RawQuery = q.Encode()
	}
}
