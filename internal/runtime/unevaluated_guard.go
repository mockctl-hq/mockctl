package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

// ValidateStrictBranchGuards runs discriminator variant schema validation, full if/then/else schemas,
// and branch-aware recursive unevaluatedProperties/unevaluatedItems validation.
func ValidateStrictBranchGuards(w http.ResponseWriter, parsedPayload map[string]any, bodyBytes []byte, ep generator.EndpointHandler) bool {
	if !checkDiscriminatorVariantBody(w, parsedPayload, bodyBytes, ep) {
		return false
	}
	if ep.Conditional != nil && !checkConditionalFull(w, parsedPayload, bodyBytes, ep.Conditional) {
		return false
	}
	if ep.RequestBodySchema != nil && parsedPayload != nil {
		if !checkUnevaluatedNode(w, parsedPayload, bodyBytes, ep.RequestBodySchema, 0) {
			return false
		}
	}
	return true
}

func checkDiscriminatorVariantBody(w http.ResponseWriter, payload map[string]any, bodyBytes []byte, ep generator.EndpointHandler) bool {
	if ep.DiscriminatorProperty == "" || len(ep.DiscriminatorSchemas) == 0 || payload == nil || len(bodyBytes) == 0 {
		return true
	}
	val, exists := payload[ep.DiscriminatorProperty]
	if !exists || val == nil {
		return true
	}
	key := fmt.Sprint(val)
	v := ep.DiscriminatorSchemas[key]
	if v == nil {
		v = ep.DiscriminatorSchemas[strings.ToLower(key)]
	}
	if v == nil {
		v = ep.DiscriminatorSchemas["*"]
	}
	if v == nil {
		return true
	}
	if err := v.ValidateJSON(bodyBytes); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": false,
			"error": map[string]any{
				"code":    "DISCRIMINATOR_VARIANT_INVALID",
				"message": err.Error(),
				"field":   ep.DiscriminatorProperty,
			},
		})
		return false
	}
	return true
}

func evalIfCondition(payload map[string]any, bodyBytes []byte, cond *spec.ConditionalSchema) bool {
	if len(cond.IfCondition) > 0 {
		for prop, expectedVal := range cond.IfCondition {
			val, exists := payload[prop]
			if !exists {
				return false
			}
			v1, _ := json.Marshal(val)
			v2, _ := json.Marshal(expectedVal)
			if string(v1) != string(v2) {
				return false
			}
		}
	}
	if cond.IfValidator != nil && len(bodyBytes) > 0 {
		if err := cond.IfValidator.ValidateJSON(bodyBytes); err != nil {
			return false
		}
	}
	return true
}

func checkConditionalFull(w http.ResponseWriter, payload map[string]any, bodyBytes []byte, cond *spec.ConditionalSchema) bool {
	if cond == nil || payload == nil || (len(cond.IfCondition) == 0 && cond.IfValidator == nil) {
		return true
	}
	matchesIf := evalIfCondition(payload, bodyBytes, cond)
	branch, subVal := "else", cond.ElseValidator
	if matchesIf {
		branch, subVal = "then", cond.ThenValidator
	}
	if subVal != nil && len(bodyBytes) > 0 {
		if err := subVal.ValidateJSON(bodyBytes); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": false,
				"error": map[string]any{
					"code":    "CONDITIONAL_SCHEMA_FAILED",
					"message": fmt.Sprintf("Conditional '%s' schema constraint failed: %s", branch, err.Error()),
				},
			})
			return false
		}
	}
	return true
}

func checkUnevaluatedNode(w http.ResponseWriter, val any, rawBytes []byte, schema *spec.NormalizedSchema, depth int) bool {
	if schema == nil || val == nil || depth > 8 {
		return true
	}
	switch typed := val.(type) {
	case map[string]any:
		evalKeys := make(map[string]bool)
		propSchemas := make(map[string]*spec.NormalizedSchema)
		branchMatched := collectEvaluatedKeys(schema, typed, rawBytes, evalKeys, propSchemas, 0)
		if schema.UnevaluatedProperties != nil && !*schema.UnevaluatedProperties && branchMatched && len(evalKeys) > 0 {
			for k := range typed {
				if !evalKeys[k] {
					FormatUnevaluatedError(w, fmt.Sprintf("Property '%s' is not evaluated and prohibited by unevaluatedProperties: false", k))
					return false
				}
			}
		}
		for k, childVal := range typed {
			if childSchema := propSchemas[k]; childSchema != nil {
				childBytes, _ := json.Marshal(childVal)
				if !checkUnevaluatedNode(w, childVal, childBytes, childSchema, depth+1) {
					return false
				}
			}
		}
	case []any:
		if schema.UnevaluatedItems != nil && !*schema.UnevaluatedItems && schema.Items == nil && len(typed) > len(schema.PrefixItems) {
			FormatUnevaluatedError(w, fmt.Sprintf("Array has %d elements which exceeds unevaluatedItems: false bound (%d)", len(typed), len(schema.PrefixItems)))
			return false
		}
		if schema.Items != nil {
			for _, item := range typed {
				itemBytes, _ := json.Marshal(item)
				if !checkUnevaluatedNode(w, item, itemBytes, schema.Items, depth+1) {
					return false
				}
			}
		}
	}
	return true
}

func collectEvaluatedKeys(s *spec.NormalizedSchema, obj map[string]any, rawBytes []byte, evalKeys map[string]bool, propSchemas map[string]*spec.NormalizedSchema, depth int) bool {
	if s == nil || depth > 8 {
		return true
	}
	for k, ps := range s.Properties {
		evalKeys[k] = true
		if ps != nil {
			propSchemas[k] = ps
		}
	}
	for pat, ps := range s.PatternProperties {
		rx, err := regexp.Compile(pat)
		if err != nil {
			continue
		}
		for k := range obj {
			if rx.MatchString(k) {
				evalKeys[k] = true
				if ps != nil {
					propSchemas[k] = ps
				}
			}
		}
	}
	if s.Conditional != nil {
		for _, k := range s.Conditional.IfProperties {
			evalKeys[k] = true
		}
		var branchProps []string
		if evalIfCondition(obj, rawBytes, s.Conditional) {
			branchProps = append(append([]string(nil), s.Conditional.ThenRequired...), s.Conditional.ThenProperties...)
		} else {
			branchProps = append(append([]string(nil), s.Conditional.ElseRequired...), s.Conditional.ElseProperties...)
		}
		for _, k := range branchProps {
			evalKeys[k] = true
		}
	}
	for _, sub := range s.AllOf {
		if !collectEvaluatedKeys(sub, obj, rawBytes, evalKeys, propSchemas, depth+1) {
			return false
		}
	}
	for _, group := range [][]*spec.NormalizedSchema{s.OneOf, s.AnyOf} {
		if len(group) == 0 {
			continue
		}
		matchedAny := false
		for _, sub := range group {
			if sub == nil {
				continue
			}
			if sub.SelfValidator == nil || len(rawBytes) == 0 || sub.SelfValidator.ValidateJSON(rawBytes) == nil {
				matchedAny = true
				collectEvaluatedKeys(sub, obj, rawBytes, evalKeys, propSchemas, depth+1)
			}
		}
		if !matchedAny {
			return false
		}
	}
	return true
}
