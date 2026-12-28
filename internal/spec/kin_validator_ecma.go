package spec

import (
	"fmt"

	"github.com/getkin/kin-openapi/openapi3"
)

func (v *kinSchemaValidator) validateECMAPatterns(val any, s *openapi3.Schema) error {
	if s == nil || val == nil {
		return nil
	}
	if rx2, ok := v.ecmaPatterns[s]; ok && rx2 != nil {
		if str, isStr := val.(string); isStr {
			matched, err := rx2.MatchString(str)
			if err != nil || !matched {
				return fmt.Errorf("string '%s' does not match pattern '%s'", str, rx2.String())
			}
		}
	}
	if err := v.walkECMAChildren(val, s); err != nil {
		return err
	}
	return validateCompositeBranches(val, s, v.validateECMAPatterns)
}

// walkECMAChildren applies ECMA-262 pattern checks to nested properties and array items.
func (v *kinSchemaValidator) walkECMAChildren(val any, s *openapi3.Schema) error {
	if m, ok := val.(map[string]any); ok {
		for name, prop := range s.Properties {
			child, exists := m[name]
			if !exists || prop == nil || prop.Value == nil {
				continue
			}
			if err := v.validateECMAPatterns(child, prop.Value); err != nil {
				return err
			}
		}
	}
	if arr, ok := val.([]any); ok && s.Items != nil && s.Items.Value != nil {
		for _, item := range arr {
			if err := v.validateECMAPatterns(item, s.Items.Value); err != nil {
				return err
			}
		}
	}
	return nil
}

// walkMultipleOfChildren applies multipleOf checks to nested properties and array items.
func (v *kinSchemaValidator) walkMultipleOfChildren(val any, s *openapi3.Schema) error {
	if m, ok := val.(map[string]any); ok {
		for name, prop := range s.Properties {
			child, exists := m[name]
			if !exists || prop == nil || prop.Value == nil {
				continue
			}
			if err := v.validateMultipleOf(child, prop.Value); err != nil {
				return err
			}
		}
	}
	if arr, ok := val.([]any); ok && s.Items != nil && s.Items.Value != nil {
		for _, item := range arr {
			if err := v.validateMultipleOf(item, s.Items.Value); err != nil {
				return err
			}
		}
	}
	return nil
}
