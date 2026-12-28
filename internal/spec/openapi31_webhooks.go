package spec

import (
	"encoding/json"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/ghodss/yaml"
)

// ExtractWebhooksFromBytes parses OpenAPI 3.1 root-level webhooks requestBody schemas into validators.
func ExtractWebhooksFromBytes(data []byte) map[string]SchemaValidator {
	var rawMap map[string]any
	if err := yaml.Unmarshal(data, &rawMap); err != nil {
		return nil
	}
	return ExtractWebhooksFromRaw(rawMap)
}

// ExtractWebhooksFromRaw parses OpenAPI 3.1 root-level webhooks requestBody schemas into validators.
func ExtractWebhooksFromRaw(rawMap map[string]any) map[string]SchemaValidator {
	webhooksRaw, ok := rawMap["webhooks"].(map[string]any)
	if !ok || len(webhooksRaw) == 0 {
		return nil
	}
	res := make(map[string]SchemaValidator, len(webhooksRaw))
	for name, node := range webhooksRaw {
		pathItemMap, ok := node.(map[string]any)
		if !ok {
			res[name] = nil
			continue
		}
		var schemaNode any
		for _, method := range []string{"post", "put", "patch"} {
			if opMap, ok := pathItemMap[method].(map[string]any); ok {
				if rb, ok := opMap["requestBody"].(map[string]any); ok {
					if content, ok := rb["content"].(map[string]any); ok {
						if jMt, ok := content["application/json"].(map[string]any); ok {
							schemaNode = jMt["schema"]
							break
						}
						for _, mtVal := range content {
							if mtMap, ok := mtVal.(map[string]any); ok && mtMap["schema"] != nil {
								schemaNode = mtMap["schema"]
								break
							}
						}
					}
				}
			}
			if schemaNode != nil {
				break
			}
		}
		if schemaNode != nil {
			resolvedNode := resolveWebhookNodeRefs(rawMap, schemaNode, make(map[string]bool), 0)
			if sBytes, err := json.Marshal(resolvedNode); err == nil {
				var o3Schema openapi3.Schema
				if err := json.Unmarshal(sBytes, &o3Schema); err == nil {
					res[name] = newKinSchemaValidator(&o3Schema, false)
					continue
				}
			}
		}
		res[name] = nil
	}
	return res
}

func resolveWebhookNodeRefs(root map[string]any, node any, visited map[string]bool, depth int) any {
	if depth > 16 || node == nil {
		return node
	}
	switch v := node.(type) {
	case map[string]any:
		if refStr, ok := v["$ref"].(string); ok && strings.HasPrefix(refStr, "#/") {
			if visited[refStr] {
				return map[string]any{"type": "object"}
			}
			visited[refStr] = true
			if target := resolveJSONPointerInMap(root, strings.TrimPrefix(refStr, "#/")); target != nil {
				resolved := resolveWebhookNodeRefs(root, target, visited, depth+1)
				delete(visited, refStr)
				return resolved
			}
			delete(visited, refStr)
		}
		out := make(map[string]any, len(v))
		for k, val := range v {
			out[k] = resolveWebhookNodeRefs(root, val, visited, depth+1)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = resolveWebhookNodeRefs(root, item, visited, depth+1)
		}
		return out
	default:
		return node
	}
}

func resolveJSONPointerInMap(root map[string]any, pointer string) any {
	var cur any = root
	for _, seg := range strings.Split(pointer, "/") {
		seg = strings.ReplaceAll(strings.ReplaceAll(seg, "~1", "/"), "~0", "~")
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[seg]
	}
	return cur
}

// MultiMimeContent holds extracted schemas and scoped examples across response content media types.
type MultiMimeContent struct {
	PrimaryContentType string
	PrimarySchemaRef   *openapi3.SchemaRef
	PrimaryExample     any
	PrimaryExamples    map[string]any
	MimeExamples       map[string]map[string]any
	MimeSchemas        map[string]any
}

// ExtractMultiMimeContent extracts primary representation metadata along with per-MIME schemas & scoped examples.
func ExtractMultiMimeContent(content openapi3.Content) MultiMimeContent {
	out := MultiMimeContent{
		MimeExamples: make(map[string]map[string]any),
		MimeSchemas:  make(map[string]any),
	}
	visited := make(map[string]bool)
	for ct, mt := range content {
		if mt == nil {
			continue
		}
		if named := ExtractNamedExamples(mt); len(named) > 0 {
			out.MimeExamples[strings.ToLower(ct)] = named
		}
		if mt.Schema != nil {
			if norm, err := normalizeSchema(mt.Schema, visited, 0); err == nil && norm != nil {
				out.MimeSchemas[strings.ToLower(ct)] = norm
			}
		}
	}
	if mediaType, ok := content["application/json"]; ok && mediaType != nil {
		out.PrimarySchemaRef = mediaType.Schema
		out.PrimaryContentType = "application/json"
		out.PrimaryExample = ExtractMediaTypeExample(mediaType)
		out.PrimaryExamples = ExtractNamedExamples(mediaType)
		return out
	}
	for ct, mediaType := range content {
		if mediaType == nil {
			continue
		}
		out.PrimarySchemaRef = mediaType.Schema
		out.PrimaryContentType = ct
		out.PrimaryExample = ExtractMediaTypeExample(mediaType)
		out.PrimaryExamples = ExtractNamedExamples(mediaType)
		break
	}
	return out
}

// ExtractRequestContentTypes lists declared requestBody media types for strict 415 enforcement.
func ExtractRequestContentTypes(reqBody *openapi3.RequestBodyRef) []string {
	if reqBody == nil || reqBody.Value == nil || len(reqBody.Value.Content) == 0 {
		return nil
	}
	res := make([]string, 0, len(reqBody.Value.Content))
	for ct := range reqBody.Value.Content {
		res = append(res, ct)
	}
	return res
}

// ExtractOptionalBinaryFileProps returns all multipart/form-data format:binary property names.
func ExtractOptionalBinaryFileProps(reqBody *openapi3.RequestBodyRef) []string {
	if reqBody == nil || reqBody.Value == nil {
		return nil
	}
	var res []string
	if mp, ok := reqBody.Value.Content["multipart/form-data"]; ok && mp.Schema != nil && mp.Schema.Value != nil {
		for name, propRef := range mp.Schema.Value.Properties {
			if propRef != nil && propRef.Value != nil && propRef.Value.Format == "binary" {
				res = append(res, name)
			}
		}
	}
	return res
}

// SamplePayload generates a deterministic schema-compliant sample payload for webhook simulation.
func (k *kinSchemaValidator) SamplePayload() any {
	if k == nil || k.schema == nil {
		return nil
	}
	return sampleFromO3Schema(k.schema, 0)
}

func sampleFromO3Schema(s *openapi3.Schema, depth int) any {
	if s == nil || depth > 4 {
		return nil
	}
	if s.Example != nil {
		return s.Example
	}
	if s.Default != nil {
		return s.Default
	}
	if len(s.Enum) > 0 {
		return s.Enum[0]
	}
	switch {
	case s.Type == "object" || len(s.Properties) > 0:
		out := make(map[string]any, len(s.Properties))
		for name, propRef := range s.Properties {
			if propRef != nil && propRef.Value != nil {
				out[name] = sampleFromO3Schema(propRef.Value, depth+1)
			}
		}
		return out
	case s.Type == "array":
		if s.Items != nil && s.Items.Value != nil {
			return []any{sampleFromO3Schema(s.Items.Value, depth+1)}
		}
		return []any{}
	case s.Type == "integer":
		if s.Min != nil {
			return int64(*s.Min)
		}
		return int64(1)
	case s.Type == "number":
		if s.Min != nil {
			return *s.Min
		}
		return 1.0
	case s.Type == "boolean":
		return true
	default:
		switch s.Format {
		case "date-time":
			return "2026-01-01T00:00:00Z"
		case "uuid":
			return "550e8400-e29b-41d4-a716-446655440000"
		case "email":
			return "webhook@example.com"
		case "uri", "url":
			return "https://example.com"
		default:
			return "sample"
		}
	}
}
