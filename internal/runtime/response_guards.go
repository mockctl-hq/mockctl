package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

type respMetaCtxKey struct{}

// responseMetaContext carries endpoint schema metadata into response formatting without changing signatures.
type responseMetaContext struct {
	RoutePattern    string
	WriteOnlyProps  map[string]bool
	WriteOnlySchema *spec.NormalizedSchema
	MimeExamples    map[string]map[string]any
	MimeBodies      map[string]any
	ResponseSchemas map[int]*spec.NormalizedSchema
}

// WithResponseMetadata attaches writeOnly stripping metadata and multi-MIME templates to request context.
func WithResponseMetadata(r *http.Request, ep generator.EndpointHandler) *http.Request {
	var mimeEx map[string]map[string]any
	var mimeBodies map[string]any
	var respSchemas map[int]*spec.NormalizedSchema
	for st, t := range ep.Responses {
		if t.ResponseSchema != nil {
			if respSchemas == nil {
				respSchemas = make(map[int]*spec.NormalizedSchema)
			}
			respSchemas[st] = t.ResponseSchema
		}
	}
	for _, st := range []int{http.StatusOK, http.StatusCreated, http.StatusAccepted} {
		if t, ok := ep.Responses[st]; ok {
			if len(t.MimeExamples) > 0 && mimeEx == nil {
				mimeEx = t.MimeExamples
			}
			if len(t.MimeBodies) > 0 && mimeBodies == nil {
				mimeBodies = t.MimeBodies
			}
		}
	}
	if ep.Path == "" && len(ep.WriteOnlyProps) == 0 && ep.WriteOnlySchema == nil && len(mimeEx) == 0 && len(mimeBodies) == 0 && len(respSchemas) == 0 {
		return r
	}
	meta := &responseMetaContext{
		RoutePattern:    ep.Path,
		WriteOnlyProps:  ep.WriteOnlyProps,
		WriteOnlySchema: ep.WriteOnlySchema,
		MimeExamples:    mimeEx,
		MimeBodies:      mimeBodies,
		ResponseSchemas: respSchemas,
	}
	return r.WithContext(context.WithValue(r.Context(), respMetaCtxKey{}, meta))
}

func getResponseMetadata(r *http.Request) *responseMetaContext {
	if r == nil {
		return nil
	}
	if v, ok := r.Context().Value(respMetaCtxKey{}).(*responseMetaContext); ok {
		return v
	}
	return nil
}

// StripWriteOnlyFields recursively strips writeOnly: true properties from objects and nested arrays (RFC 6.19).
func StripWriteOnlyFields(body any, schema *spec.NormalizedSchema, flatWriteOnly map[string]bool) any {
	if body == nil || (schema == nil && len(flatWriteOnly) == 0) {
		return body
	}
	return stripWriteOnlyRecursive(body, schema, flatWriteOnly, 0)
}

func stripWriteOnlyRecursive(val any, schema *spec.NormalizedSchema, flat map[string]bool, depth int) any {
	if val == nil || depth > 20 {
		return val
	}
	switch v := val.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			if depth == 0 && flat[k] {
				continue
			}
			propSchema := lookupPropSchema(schema, k)
			if propSchema != nil && propSchema.WriteOnly {
				continue
			}
			out[k] = stripWriteOnlyRecursive(item, propSchema, flat, depth+1)
		}
		return out
	case []any:
		var elemSchema *spec.NormalizedSchema
		if schema != nil {
			elemSchema = schema.Items
		}
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = stripWriteOnlyRecursive(item, elemSchema, flat, depth+1)
		}
		return out
	case []map[string]any:
		var elemSchema *spec.NormalizedSchema
		if schema != nil {
			elemSchema = schema.Items
		}
		out := make([]map[string]any, len(v))
		for i, item := range v {
			if stripped, ok := stripWriteOnlyRecursive(item, elemSchema, flat, depth+1).(map[string]any); ok {
				out[i] = stripped
			} else {
				out[i] = item
			}
		}
		return out
	default:
		return val
	}
}

func lookupPropSchema(s *spec.NormalizedSchema, prop string) *spec.NormalizedSchema {
	if s == nil {
		return nil
	}
	if p, ok := s.Properties[prop]; ok && p != nil {
		return p
	}
	for _, sub := range s.AllOf {
		if p := lookupPropSchema(sub, prop); p != nil {
			return p
		}
	}
	return nil
}

const maxDynamicBodyOverrideBytes = 64 * 1024

// ExtractDynamicBodyOverride parses and sanitizes ?__body= and Prefer: body= JSON overrides.
func ExtractDynamicBodyOverride(r *http.Request) (any, bool, error) {
	raw := r.URL.Query().Get("__body")
	if raw == "" {
		if pref := r.Header.Get("Prefer"); strings.Contains(pref, "body=") {
			for _, p := range strings.Split(pref, ";") {
				trimmed := strings.TrimSpace(p)
				if strings.HasPrefix(trimmed, "body=") {
					raw = strings.Trim(strings.TrimPrefix(trimmed, "body="), "\"")
					break
				}
			}
		}
	}
	if raw == "" {
		return nil, false, nil
	}
	if len(raw) > maxDynamicBodyOverrideBytes {
		return nil, true, fmt.Errorf("dynamic body override exceeds 64KB limit")
	}
	var override any
	if err := UnmarshalWithUseNumber([]byte(raw), &override); err != nil {
		return nil, true, fmt.Errorf("malformed dynamic body override JSON: %w", err)
	}
	return override, true, nil
}

// SanitizeHeaderVal strips CR/LF/NUL bytes to block header injection.
func SanitizeHeaderVal(val string) string {
	return shared.StripCRLF(val)
}

// SendProblemOrJSONError renders domain errors respecting Accept: application/problem+json and application/problem+xml.
func SendProblemOrJSONError(w http.ResponseWriter, r *http.Request, code, msg string, status int) {
	accept := ""
	if r != nil {
		accept = strings.ToLower(r.Header.Get("Accept"))
	}
	if strings.Contains(accept, "application/problem+xml") {
		w.Header().Set("Content-Type", "application/problem+xml")
		w.WriteHeader(status)
		xmlDoc := fmt.Sprintf("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<problem xmlns=\"urn:ietf:rfc:7807\">\n  <type>about:blank</type>\n  <title>%s</title>\n  <status>%d</status>\n  <detail>%s</detail>\n</problem>",
			shared.SanitizeXMLText(code), status, shared.SanitizeXMLText(msg))
		_, _ = w.Write([]byte(xmlDoc)) // #nosec G705 -- serialized XML response
		return
	}
	if strings.Contains(accept, "application/problem+json") {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"type":   "about:blank",
			"title":  code,
			"status": status,
			"detail": msg,
			"code":   code,
		})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": false,
		"error": map[string]any{
			"code":    code,
			"message": msg,
			"status":  status,
		},
	})
}

// CheckContentSchemaDepth bounds JSON payload depth <= maxDepth to avoid stack overflow.
func CheckContentSchemaDepth(val any, depth, maxDepth int) bool {
	if depth > maxDepth {
		return false
	}
	switch v := val.(type) {
	case map[string]any:
		for _, item := range v {
			if !CheckContentSchemaDepth(item, depth+1, maxDepth) {
				return false
			}
		}
	case []any:
		for _, item := range v {
			if !CheckContentSchemaDepth(item, depth+1, maxDepth) {
				return false
			}
		}
	}
	return true
}

// ValidateRootPrefixItems checks root-level JSON arrays against OpenAPI 3.1 prefixItems constraints.
func ValidateRootPrefixItems(w http.ResponseWriter, bodyBytes []byte, prefixItems []spec.PrefixItem) bool {
	if len(prefixItems) == 0 {
		return true
	}
	var arr []any
	if err := UnmarshalWithUseNumber(bodyBytes, &arr); err != nil {
		return true
	}
	tmpMap := map[string]any{"_root": arr}
	tmpSpec := map[string][]spec.PrefixItem{"_root": prefixItems}
	if _, _, msg, ok := CheckPrefixItems(tmpMap, tmpSpec); !ok {
		FormatPrefixItemError(w, msg)
		return false
	}
	return true
}

func endpointHeadersForStatus(ep generator.EndpointHandler, status int) map[string]string {
	var src map[string]string
	if tmpl, ok := ep.Responses[status]; ok && len(tmpl.Headers) > 0 {
		src = tmpl.Headers
	} else if ep.DefaultResponse != nil && len(ep.DefaultResponse.Headers) > 0 {
		src = ep.DefaultResponse.Headers
	}
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func applyChaosEndpointHeaders(w http.ResponseWriter, ep generator.EndpointHandler, status int) {
	for k, v := range endpointHeadersForStatus(ep, status) {
		if w.Header().Get(k) == "" {
			w.Header().Set(k, v)
		}
	}
}
