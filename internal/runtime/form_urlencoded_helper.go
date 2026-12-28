package runtime

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
)

// ParseAndCoerceFormURLEncoded decodes an application/x-www-form-urlencoded body
// and coerces types (numbers, booleans) into a structured JSON-compatible map.
func ParseAndCoerceFormURLEncoded(data []byte) (map[string]any, []byte, error) {
	values, err := url.ParseQuery(string(data))
	if err != nil {
		return nil, nil, err
	}

	coerceFormScalar := func(val string) any {
		if !(len(val) > 1 && val[0] == '0' && val[1] >= '0' && val[1] <= '9') {
			if intVal, err := strconv.ParseInt(val, 10, 64); err == nil {
				return intVal
			}
		}
		if floatVal, err := strconv.ParseFloat(val, 64); err == nil && strings.Contains(val, ".") {
			return floatVal
		}
		if boolVal, err := strconv.ParseBool(val); err == nil && (val == "true" || val == "false") {
			return boolVal
		}
		return val
	}

	result := make(map[string]any)
	for key, valList := range values {
		if len(valList) == 1 {
			result[key] = coerceFormScalar(valList[0])
		} else if len(valList) > 1 {
			arr := make([]any, 0, len(valList))
			for _, v := range valList {
				arr = append(arr, coerceFormScalar(v))
			}
			result[key] = arr
		}
	}

	jsonBytes, err := json.Marshal(result)
	if err != nil {
		return nil, nil, err
	}
	return result, jsonBytes, nil
}

// ExtractPayloadForValidation decodes JSON or URL-encoded form data into a parsed payload map
// and JSON bytes suitable for schema validation, applying x-enum-varnames coercion (RFC 6.243).
func ExtractPayloadForValidation(contentType string, bodyBytes []byte, ep generator.EndpointHandler) (map[string]any, []byte, error) {
	if len(bodyBytes) == 0 {
		return nil, bodyBytes, nil
	}
	var parsed map[string]any
	if strings.HasPrefix(contentType, "application/x-www-form-urlencoded") {
		if m, jBytes, err := ParseAndCoerceFormURLEncoded(bodyBytes); err == nil {
			parsed = m
			bodyBytes = jBytes
		}
	} else {
		_ = UnmarshalWithUseNumber(bodyBytes, &parsed)
	}

	if len(ep.EnumMappings) > 0 && parsed != nil {
		coerced := false
		for prop, mapping := range ep.EnumMappings {
			val, exists := parsed[prop]
			if !exists || val == nil {
				continue
			}
			strVal, ok := val.(string)
			if !ok {
				continue
			}
			if targetVal, found := mapping.NameToValue[strVal]; found {
				parsed[prop] = targetVal
				coerced = true
			} else if _, found := mapping.ValueToName[strVal]; !found {
				return nil, nil, fmt.Errorf("Invalid enum value '%s' for property '%s'. Allowed values: %v (or %v)", strVal, prop, mapping.AllowedValues, mapping.AllowedNames)
			}
		}
		if coerced {
			if jBytes, err := json.Marshal(parsed); err == nil {
				bodyBytes = jBytes
			}
		}
	}

	return parsed, bodyBytes, nil
}
