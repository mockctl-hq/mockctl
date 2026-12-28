package runtime

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

// CheckContentSchemas validates OpenAPI 3.1 contentSchema on encoded or media-typed string properties.
func CheckContentSchemas(
	w http.ResponseWriter,
	payload map[string]any,
	encodings map[string]string,
	schemas map[string]spec.SchemaValidator,
) bool {
	if len(schemas) == 0 || payload == nil {
		return true
	}

	for prop, validator := range schemas {
		val, exists := payload[prop]
		if !exists || validator == nil {
			continue
		}
		strVal, ok := val.(string)
		if !ok {
			continue
		}
		rawBytes := []byte(strVal)
		if encodings[prop] == "base64" {
			dec, err := base64.StdEncoding.DecodeString(strVal)
			if err != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(fmt.Sprintf(`{"success":false,"error":{"code":"INVALID_CONTENT_ENCODING","message":"Property '%s' must be valid base64 encoded string"}}`, prop)))
				return false
			}
			rawBytes = dec
		}
		var parsedJSON any
		if err := json.Unmarshal(rawBytes, &parsedJSON); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(fmt.Sprintf(`{"success":false,"error":{"code":"INVALID_CONTENT_MEDIA_TYPE","message":"Property '%s' must be valid JSON matching application/json"}}`, prop)))
			return false
		}
		if !CheckContentSchemaDepth(parsedJSON, 0, 5) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(fmt.Sprintf(`{"success":false,"error":{"code":"CONTENT_SCHEMA_DEPTH_EXCEEDED","message":"Nested contentSchema JSON for property '%s' exceeds maximum recursion depth of 5","status":422}}`, prop)))
			return false
		}
		if err := validator.ValidateJSON(rawBytes); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			errMsg := fmt.Sprintf("Content schema validation failed for property '%s': %v", prop, err)
			_, _ = w.Write([]byte(fmt.Sprintf(`{"success":false,"error":{"code":"CONTENT_SCHEMA_VALIDATION_FAILED","message":%q,"status":422}}`, errMsg)))
			return false
		}
	}
	return true
}

// ValidateStrictPayloadProperties performs strict checks for non-null, const, dependentRequired, content, and discriminator constraints.
func ValidateStrictPayloadProperties(w http.ResponseWriter, parsedPayload map[string]any, endpoint generator.EndpointHandler) bool {
	if endpoint.DiscriminatorProperty != "" {
		if !CheckDiscriminatorValidation(w, parsedPayload, endpoint.DiscriminatorProperty, endpoint.DiscriminatorMapping, endpoint.DiscriminatorVariants) {
			return false
		}
	}
	if !CheckReadOnlyProperties(w, parsedPayload, endpoint.ReadOnlyProps) {
		return false
	}
	if nullProp, found := CheckNonNullableProperties(parsedPayload, endpoint.NonNullableProps); found {
		FormatNonNullableError(w, nullProp)
		return false
	}
	if len(endpoint.ConstProps) > 0 {
		if prop, expected, ok := CheckConstProperties(parsedPayload, endpoint.ConstProps); !ok {
			FormatConstError(w, prop, expected)
			return false
		}
	}
	if len(endpoint.DependentRequired) > 0 {
		if trigger, req, ok := CheckDependentRequired(parsedPayload, endpoint.DependentRequired); !ok {
			FormatDependentRequiredError(w, trigger, req)
			return false
		}
	}
	if len(endpoint.ContentEncodings) > 0 || len(endpoint.ContentMediaTypes) > 0 {
		if _, code, msg, ok := CheckContentEncodingAndMediaType(parsedPayload, endpoint.ContentEncodings, endpoint.ContentMediaTypes); !ok {
			FormatContentConstraintError(w, code, msg)
			return false
		}
	}
	if len(endpoint.PrefixItems) > 0 {
		if _, _, msg, ok := CheckPrefixItems(parsedPayload, endpoint.PrefixItems); !ok {
			FormatPrefixItemError(w, msg)
			return false
		}
	}
	if endpoint.Conditional != nil {
		if branch, prop, ok := CheckConditionalSchema(parsedPayload, endpoint.Conditional); !ok {
			FormatConditionalSchemaError(w, branch, prop)
			return false
		}
	}
	if endpoint.UnevaluatedProperties != nil {
		if msg, ok := CheckUnevaluated(parsedPayload, endpoint.DeclaredProperties, endpoint.UnevaluatedProperties); !ok {
			FormatUnevaluatedError(w, msg)
			return false
		}
	}
	if len(endpoint.PatternProperties) > 0 {
		if prop, pat, ok := CheckPatternProperties(parsedPayload, endpoint.PatternProperties); !ok {
			FormatPatternPropertyError(w, prop, pat)
			return false
		}
	}
	if endpoint.PropertyNames != nil {
		if !CheckPropertyNames(w, parsedPayload, endpoint.PropertyNames) {
			return false
		}
	}
	if len(endpoint.Contains) > 0 || endpoint.RootContains != nil {
		if !CheckContains(w, parsedPayload, endpoint.Contains, endpoint.RootContains) {
			return false
		}
	}
	return true
}

// CheckDiscriminatorValidation enforces RFC 6.140 discriminator property presence and variant matching.
func CheckDiscriminatorValidation(
	w http.ResponseWriter,
	payload map[string]any,
	discProp string,
	mapping map[string]string,
	variants []string,
) bool {
	if discProp == "" || payload == nil {
		return true
	}

	val, exists := payload[discProp]
	if !exists || val == nil || fmt.Sprint(val) == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": false,
			"error": map[string]any{
				"code":    "MISSING_DISCRIMINATOR",
				"message": fmt.Sprintf("Missing required discriminator property '%s'", discProp),
				"field":   discProp,
			},
		})
		return false
	}

	valStr := fmt.Sprint(val)

	// Check explicit mapping
	if len(mapping) > 0 {
		if _, ok := mapping[valStr]; ok {
			return true
		}
		if _, ok := mapping["*"]; ok {
			return true
		}
		for k, target := range mapping {
			if strings.EqualFold(k, valStr) || strings.EqualFold(target, valStr) {
				return true
			}
		}
	}

	// Check supported variants
	for _, v := range variants {
		if strings.EqualFold(v, valStr) {
			return true
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	res := map[string]any{
		"success": false,
		"error": map[string]any{
			"code":    "INVALID_DISCRIMINATOR_VARIANT",
			"message": fmt.Sprintf("Discriminator property '%s' value '%s' does not map to any declared schema variant", discProp, valStr),
			"field":   discProp,
		},
	}
	if len(variants) > 0 {
		res["error"].(map[string]any)["supported_variants"] = variants
	} else if len(mapping) > 0 {
		var mappingKeys []string
		for k := range mapping {
			if k != "*" {
				mappingKeys = append(mappingKeys, k)
			}
		}
		sort.Strings(mappingKeys)
		res["error"].(map[string]any)["supported_variants"] = mappingKeys
	}
	_ = json.NewEncoder(w).Encode(res)
	return false
}
