package spec

import (
	"encoding/json"

	"github.com/getkin/kin-openapi/openapi3"
)

func extractOpenAPI31Extensions(schema *openapi3.Schema, norm *NormalizedSchema) {
	if pk := ExtractPrimaryKeyExtension(schema.Extensions); pk != "" {
		norm.PrimaryKeyField = pk
	}
	if sd := ExtractSoftDeleteExtension(schema.Extensions); sd || (schema.Properties != nil && schema.Properties["deletedAt"] != nil) {
		norm.SoftDelete = true
	} else if schema.Items != nil && schema.Items.Value != nil {
		if ExtractSoftDeleteExtension(schema.Items.Value.Extensions) || (schema.Items.Value.Properties != nil && schema.Items.Value.Properties["deletedAt"] != nil) {
			norm.SoftDelete = true
		}
	}
	if fk := ExtractFakerExtension(schema.Extensions); fk != "" {
		norm.XFaker = fk
	}
	if enc, ok := schema.Extensions["contentEncoding"]; ok {
		if s, ok := enc.(string); ok {
			norm.ContentEncoding = s
		} else if raw, ok := enc.(json.RawMessage); ok {
			var s string
			if json.Unmarshal(raw, &s) == nil {
				norm.ContentEncoding = s
			}
		}
	}
	if med, ok := schema.Extensions["contentMediaType"]; ok {
		if s, ok := med.(string); ok {
			norm.ContentMediaType = s
		} else if raw, ok := med.(json.RawMessage); ok {
			var s string
			if json.Unmarshal(raw, &s) == nil {
				norm.ContentMediaType = s
			}
		}
	}
	if csRaw, ok := schema.Extensions["contentSchema"]; ok {
		var csSchema openapi3.Schema
		var csBytes []byte
		if b, ok := csRaw.(json.RawMessage); ok {
			csBytes = b
		} else {
			csBytes, _ = json.Marshal(csRaw)
		}
		if len(csBytes) > 0 && json.Unmarshal(csBytes, &csSchema) == nil {
			norm.ContentSchema = newKinSchemaValidator(&csSchema, false)
			if csNorm, nErr := normalizeSchema(&openapi3.SchemaRef{Value: &csSchema}, make(map[string]bool), 0); nErr == nil {
				norm.ContentSchemaNorm = csNorm
			}
		}
	}
	if depRaw, ok := schema.Extensions["dependentRequired"]; ok {
		depMap := make(map[string][]string)
		if rawBytes, ok := depRaw.(json.RawMessage); ok {
			_ = json.Unmarshal(rawBytes, &depMap)
		} else if m, ok := depRaw.(map[string]any); ok {
			for k, v := range m {
				if sl, ok := v.([]any); ok {
					var strSl []string
					for _, item := range sl {
						if s, ok := item.(string); ok {
							strSl = append(strSl, s)
						}
					}
					depMap[k] = strSl
				}
			}
		}
		if len(depMap) > 0 {
			norm.DependentRequired = depMap
		}
	}
	if depRaw, ok := schema.Extensions["dependentSchemas"]; ok {
		depMap := make(map[string]SchemaValidator)
		var rawMap map[string]json.RawMessage
		if rawBytes, ok := depRaw.(json.RawMessage); ok {
			_ = json.Unmarshal(rawBytes, &rawMap)
		} else if m, ok := depRaw.(map[string]any); ok {
			bytes, _ := json.Marshal(m)
			_ = json.Unmarshal(bytes, &rawMap)
		}
		for prop, rawSchema := range rawMap {
			var s openapi3.Schema
			if err := json.Unmarshal(rawSchema, &s); err == nil {
				depMap[prop] = newKinSchemaValidator(&s, false)
			}
		}
		if len(depMap) > 0 {
			norm.DependentSchemas = depMap
		}
	}
	if piRaw, ok := schema.Extensions["prefixItems"]; ok {
		var pItems []PrefixItem
		if rawBytes, ok := piRaw.(json.RawMessage); ok {
			_ = json.Unmarshal(rawBytes, &pItems)
		} else if sl, ok := piRaw.([]any); ok {
			bytes, _ := json.Marshal(sl)
			_ = json.Unmarshal(bytes, &pItems)
		}
		if len(pItems) > 0 {
			norm.PrefixItems = pItems
		}
	}
	if unEval, ok := schema.Extensions["unevaluatedProperties"]; ok {
		switch v := unEval.(type) {
		case bool:
			norm.UnevaluatedProperties = &v
		case json.RawMessage:
			var b bool
			if json.Unmarshal(v, &b) == nil {
				norm.UnevaluatedProperties = &b
			}
		case []byte:
			var b bool
			if json.Unmarshal(v, &b) == nil {
				norm.UnevaluatedProperties = &b
			}
		}
	}
	if unItems, ok := schema.Extensions["unevaluatedItems"]; ok {
		switch v := unItems.(type) {
		case bool:
			norm.UnevaluatedItems = &v
		case json.RawMessage:
			var b bool
			if json.Unmarshal(v, &b) == nil {
				norm.UnevaluatedItems = &b
			}
		case []byte:
			var b bool
			if json.Unmarshal(v, &b) == nil {
				norm.UnevaluatedItems = &b
			}
		}
	}
	if patRaw, ok := schema.Extensions["patternProperties"]; ok {
		norm.PatternProperties = extractPatternProps(patRaw)
	}
	if pnRaw, ok := schema.Extensions["propertyNames"]; ok {
		var pn PropertyNamesConstraint
		switch v := pnRaw.(type) {
		case json.RawMessage:
			_ = json.Unmarshal(v, &pn)
		case []byte:
			_ = json.Unmarshal(v, &pn)
		case map[string]any:
			b, _ := json.Marshal(v)
			_ = json.Unmarshal(b, &pn)
		}
		if pn.Pattern != "" || pn.MinLength > 0 || pn.MaxLength > 0 {
			norm.PropertyNames = &pn
		}
	}
	if cRaw, ok := schema.Extensions["contains"]; ok {
		norm.Contains = extractContains(cRaw, schema.Extensions["minContains"], schema.Extensions["maxContains"])
	}
	extractConditional(schema, norm)
}

func extractConditional(schema *openapi3.Schema, norm *NormalizedSchema) {
	ifIf, hasIf := schema.Extensions["if"]
	if !hasIf {
		return
	}
	cond := &ConditionalSchema{
		IfCondition: make(map[string]any),
	}
	if m, ok := ifIf.(map[string]any); ok {
		if props, ok := m["properties"].(map[string]any); ok {
			for pName, pVal := range props {
				if pMap, ok := pVal.(map[string]any); ok {
					if c, ok := pMap["const"]; ok {
						cond.IfCondition[pName] = c
					}
				}
			}
		}
	} else if raw, ok := ifIf.(json.RawMessage); ok {
		var obj struct {
			Properties map[string]struct {
				Const any `json:"const"`
			} `json:"properties"`
		}
		if json.Unmarshal(raw, &obj) == nil {
			for k, v := range obj.Properties {
				if v.Const != nil {
					cond.IfCondition[k] = v.Const
				}
			}
		}
	}
	cond.IfProperties = parseObjectPropertyKeys(ifIf)
	cond.IfValidator = parseExtSchemaValidator(ifIf)
	if ifThen, ok := schema.Extensions["then"]; ok {
		cond.ThenRequired = parseRequiredSlice(ifThen)
		cond.ThenProperties = parseObjectPropertyKeys(ifThen)
		cond.ThenValidator = parseExtSchemaValidator(ifThen)
	}
	if ifElse, ok := schema.Extensions["else"]; ok {
		cond.ElseRequired = parseRequiredSlice(ifElse)
		cond.ElseProperties = parseObjectPropertyKeys(ifElse)
		cond.ElseValidator = parseExtSchemaValidator(ifElse)
	}
	if len(cond.IfCondition) > 0 || cond.IfValidator != nil {
		norm.Conditional = cond
	}
}

func parseRequiredSlice(raw any) []string {
	var res []string
	if m, ok := raw.(map[string]any); ok {
		if req, ok := m["required"].([]any); ok {
			for _, r := range req {
				if s, ok := r.(string); ok {
					res = append(res, s)
				}
			}
		}
	} else if b, ok := raw.(json.RawMessage); ok {
		var obj struct {
			Required []string `json:"required"`
		}
		if json.Unmarshal(b, &obj) == nil {
			res = obj.Required
		}
	}
	return res
}

func extractContains(cRaw, minRaw, maxRaw any) *ContainsConstraint {
	var c ContainsConstraint
	switch v := cRaw.(type) {
	case json.RawMessage:
		_ = json.Unmarshal(v, &c)
	case []byte:
		_ = json.Unmarshal(v, &c)
	case map[string]any:
		b, _ := json.Marshal(v)
		_ = json.Unmarshal(b, &c)
	}
	if minRaw != nil {
		if n := parseIntVal(minRaw); n >= 0 {
			c.MinContains = &n
		}
	} else {
		defMin := 1
		c.MinContains = &defMin
	}
	if maxRaw != nil {
		if n := parseIntVal(maxRaw); n >= 0 {
			c.MaxContains = &n
		}
	}
	return &c
}

func parseIntVal(v any) int {
	switch val := v.(type) {
	case int:
		return val
	case float64:
		return int(val)
	case json.RawMessage:
		var n int
		if json.Unmarshal(val, &n) == nil {
			return n
		}
	}
	return -1
}
