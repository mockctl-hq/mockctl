package spec

import (
	"encoding/json"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

func parseExtSchemaValidator(raw any) SchemaValidator {
	if raw == nil {
		return nil
	}
	var b []byte
	switch v := raw.(type) {
	case json.RawMessage:
		b = v
	case []byte:
		b = v
	case map[string]any:
		b, _ = json.Marshal(v)
	}
	if len(b) == 0 {
		return nil
	}
	var s openapi3.Schema
	if err := json.Unmarshal(b, &s); err != nil {
		return nil
	}
	return newKinSchemaValidator(&s, false)
}

func populateDiscriminatorSchemas(schema *openapi3.Schema, norm *NormalizedSchema) {
	if schema == nil || norm == nil || schema.Discriminator == nil {
		return
	}
	byShort := make(map[string]*openapi3.Schema)
	schemasMap := make(map[string]SchemaValidator)
	for _, group := range [][]*openapi3.SchemaRef{schema.OneOf, schema.AnyOf} {
		for _, sr := range group {
			if sr == nil || sr.Value == nil {
				continue
			}
			if sr.Ref != "" {
				short := SanitizeDiscriminatorTarget(sr.Ref)
				if short != "" {
					byShort[short] = sr.Value
					byShort[strings.ToLower(short)] = sr.Value
					v := newKinSchemaValidator(sr.Value, false)
					schemasMap[short] = v
					schemasMap[strings.ToLower(short)] = v
				}
			}
		}
	}
	for k, rawTarget := range schema.Discriminator.Mapping {
		shortTarget := SanitizeDiscriminatorTarget(rawTarget)
		target := byShort[shortTarget]
		if target == nil {
			target = byShort[strings.ToLower(shortTarget)]
		}
		if target != nil {
			v := newKinSchemaValidator(target, false)
			schemasMap[k] = v
			schemasMap[strings.ToLower(k)] = v
		}
	}
	if len(schemasMap) > 0 {
		norm.DiscriminatorSchemas = schemasMap
	}
}

func populateDiscriminatorFallbackSchema(schema *openapi3.Schema, norm *NormalizedSchema) {
	if schema == nil || norm == nil || norm.DiscriminatorFallback == "" {
		return
	}
	targetShort := SanitizeDiscriminatorTarget(norm.DiscriminatorFallback)
	for _, group := range [][]*openapi3.SchemaRef{schema.OneOf, schema.AnyOf} {
		for _, sr := range group {
			if sr == nil || sr.Value == nil || sr.Ref == "" {
				continue
			}
			if strings.EqualFold(SanitizeDiscriminatorTarget(sr.Ref), targetShort) {
				if norm.DiscriminatorSchemas == nil {
					norm.DiscriminatorSchemas = make(map[string]SchemaValidator)
				}
				norm.DiscriminatorSchemas["*"] = newKinSchemaValidator(sr.Value, false)
				return
			}
		}
	}
}

func extractXMLMeta(raw any) *XMLMeta {
	if raw == nil {
		return nil
	}
	var b []byte
	switch v := raw.(type) {
	case json.RawMessage:
		b = v
	case []byte:
		b = v
	default:
		b, _ = json.Marshal(v)
	}
	if len(b) == 0 {
		return nil
	}
	var m XMLMeta
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	if m.Name == "" && m.Namespace == "" && m.Prefix == "" && !m.Attribute && !m.Wrapped {
		return nil
	}
	return &m
}

func parseObjectPropertyKeys(raw any) []string {
	var m map[string]any
	switch v := raw.(type) {
	case map[string]any:
		m = v
	case json.RawMessage:
		_ = json.Unmarshal(v, &m)
	case []byte:
		_ = json.Unmarshal(v, &m)
	}
	props, _ := m["properties"].(map[string]any)
	var keys []string
	for k := range props {
		keys = append(keys, k)
	}
	return keys
}

func extractPatternProps(patRaw any) map[string]*NormalizedSchema {
	res := make(map[string]*NormalizedSchema)
	var rawMap map[string]any
	switch v := patRaw.(type) {
	case json.RawMessage:
		_ = json.Unmarshal(v, &rawMap)
	case []byte:
		_ = json.Unmarshal(v, &rawMap)
	case map[string]any:
		rawMap = v
	}
	for pat, val := range rawMap {
		norm := &NormalizedSchema{Type: "string"}
		if vMap, ok := val.(map[string]any); ok {
			b, _ := json.Marshal(vMap)
			var s openapi3.Schema
			if json.Unmarshal(b, &s) == nil {
				if s.Type != "" {
					norm.Type = s.Type
				}
				norm.Format = s.Format
				norm.Pattern = s.Pattern
				norm.Enum = s.Enum
				norm.Min = s.Min
				norm.Max = s.Max
				norm.MinLength = s.MinLength
				norm.MaxLength = s.MaxLength
				norm.SelfValidator = newKinSchemaValidator(&s, false)
			}
		}
		res[pat] = norm
	}
	return res
}
