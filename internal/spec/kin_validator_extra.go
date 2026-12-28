package spec

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

func (v *kinSchemaValidator) recordPatternObject(s *openapi3.Schema) {
	if s == nil || len(s.Extensions) == 0 {
		return
	}
	patRaw, hasPat := s.Extensions["patternProperties"]
	if !hasPat {
		return
	}
	_, strictMarker := s.Extensions["x-mockctl-strict-pattern-obj"]
	isClosed := strictMarker || (s.AdditionalPropertiesAllowed != nil && !*s.AdditionalPropertiesAllowed)
	patMap := extractPatternProps(patRaw)
	var rules []patternRule
	for pat, norm := range patMap {
		if rx, err := regexp.Compile(pat); err == nil {
			var subVal SchemaValidator
			if norm != nil {
				subVal = norm.SelfValidator
			}
			rules = append(rules, patternRule{rx: rx, val: subVal})
		}
	}
	if len(rules) > 0 && isClosed {
		v.strictPatternObjs[s] = rules
		s.Extensions["x-mockctl-strict-pattern-obj"] = true
		allow := true
		s.AdditionalPropertiesAllowed = &allow
	} else if len(rules) > 0 {
		v.strictPatternObjs[s] = append(rules, patternRule{rx: nil})
	}
}

func (v *kinSchemaValidator) validateStrictPatternObjects(val any, s *openapi3.Schema) error {
	if s == nil || val == nil {
		return nil
	}
	if rules, ok := v.strictPatternObjs[s]; ok {
		isOpen := false
		for _, r := range rules {
			if r.rx == nil {
				isOpen = true
				break
			}
		}
		if obj, isObj := val.(map[string]any); isObj {
			for k, propVal := range obj {
				if _, declared := s.Properties[k]; declared {
					continue
				}
				matched := false
				for _, r := range rules {
					if r.rx != nil && r.rx.MatchString(k) {
						matched = true
						if r.val != nil {
							if b, err := json.Marshal(propVal); err == nil {
								if vErr := r.val.ValidateJSON(b); vErr != nil {
									return fmt.Errorf("property %q matching pattern failed validation: %w", k, vErr)
								}
							}
						}
					}
				}
				if !matched && !isOpen {
					return fmt.Errorf("additional property %q is not allowed and does not match patternProperties", k)
				}
			}
		}
	}
	return validateCompositeBranches(val, s, v.validateStrictPatternObjects)
}

func validateIntegerBounds(val any, s *openapi3.Schema) error {
	if s == nil || val == nil {
		return nil
	}
	if s.Format == "int32" || s.Format == "int64" {
		if n, ok := val.(json.Number); ok {
			rawStr := n.String()
			if strings.ContainsAny(rawStr, ".eE") {
				if f, err := n.Float64(); err != nil || f != math.Trunc(f) {
					return fmt.Errorf("value %v is not a whole integer", rawStr)
				}
			} else {
				bitSize := 64
				if s.Format == "int32" {
					bitSize = 32
				}
				if _, err := strconv.ParseInt(rawStr, 10, bitSize); err != nil {
					return fmt.Errorf("value %s exceeds %d-bit integer bounds", rawStr, bitSize)
				}
			}
		} else if f, ok := val.(float64); ok {
			if f != math.Trunc(f) {
				return fmt.Errorf("value %v is not a whole integer", f)
			}
			if s.Format == "int32" && (f < -2147483648 || f > 2147483647) {
				return fmt.Errorf("value %v exceeds 32-bit integer bounds [-2147483648, 2147483647]", f)
			}
			if s.Format == "int64" && (f < -9223372036854775808 || f > 9223372036854775807) {
				return fmt.Errorf("value %v exceeds 64-bit integer bounds [-9223372036854775808, 9223372036854775807]", f)
			}
		}
	}
	return validateCompositeBranches(val, s, validateIntegerBounds)
}
