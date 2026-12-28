package spec

import (
	"fmt"

	"github.com/getkin/kin-openapi/openapi3"
)

func buildParamConstraint(name string, s *openapi3.Schema, required bool, style string, explode *bool) *HeaderParamConstraint {
	c := &HeaderParamConstraint{
		Name:     name,
		Type:     s.Type,
		Format:   s.Format,
		Required: required,
		Style:    style,
		Explode:  explode,
		MinItems: s.MinItems,
		MaxItems: s.MaxItems,
	}
	for _, ev := range s.Enum {
		c.Enum = append(c.Enum, fmt.Sprint(ev))
	}
	if s.Items != nil && s.Items.Value != nil {
		c.ItemsType = s.Items.Value.Type
		c.ItemsFormat = s.Items.Value.Format
		for _, iev := range s.Items.Value.Enum {
			c.ItemsEnum = append(c.ItemsEnum, fmt.Sprint(iev))
		}
	}
	if s.Type == "object" || len(s.Properties) > 0 {
		c.Type = "object"
		if len(s.Properties) > 0 {
			c.AllowedChildren = make(map[string]bool, len(s.Properties))
			for k := range s.Properties {
				c.AllowedChildren[k] = true
			}
		}
		if s.AdditionalPropertiesAllowed != nil && !*s.AdditionalPropertiesAllowed {
			c.RejectUnknownChildren = true
		}
	}
	return c
}

func extractDeepObjectLeafConstraints(dest map[string]*HeaderParamConstraint, prefix string, s *openapi3.Schema, depth int) {
	if s == nil || depth > 6 {
		return
	}
	reqSet := make(map[string]bool, len(s.Required))
	for _, r := range s.Required {
		reqSet[r] = true
	}
	for propName, propRef := range s.Properties {
		if propRef == nil || propRef.Value == nil {
			continue
		}
		fullKey := prefix + "." + propName
		ps := propRef.Value
		dest[fullKey] = buildParamConstraint(fullKey, ps, reqSet[propName], "", nil)
		if ps.Type == "object" || len(ps.Properties) > 0 {
			extractDeepObjectLeafConstraints(dest, fullKey, ps, depth+1)
		}
	}
}
