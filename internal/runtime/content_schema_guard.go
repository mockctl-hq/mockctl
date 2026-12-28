package runtime

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/spec"
)

// CheckDependentRequired validates OpenAPI 3.1 conditional property dependencies.
func CheckDependentRequired(payload map[string]any, depReq map[string][]string) (string, string, bool) {
	if len(depReq) == 0 || payload == nil {
		return "", "", true
	}
	for trigger, reqList := range depReq {
		if _, exists := payload[trigger]; exists {
			for _, req := range reqList {
				if _, hasReq := payload[req]; !hasReq {
					return trigger, req, false
				}
			}
		}
	}
	return "", "", true
}

// FormatDependentRequiredError formats 422 error for missing dependent properties.
func FormatDependentRequiredError(w http.ResponseWriter, trigger, req string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	payload := fmt.Sprintf(`{"success":false,"error":{"code":"DEPENDENT_REQUIRED_FAILED","message":"Property '%s' is required when '%s' is present"}}`, req, trigger)
	_, _ = w.Write([]byte(payload))
}

// CheckStrictEmptyQueryParams validates that empty query parameters are only allowed when allowEmptyValue: true.
func CheckStrictEmptyQueryParams(w http.ResponseWriter, r *http.Request, allowEmptyParams, boolParams map[string]bool) bool {
	for key, vals := range r.URL.Query() {
		for _, v := range vals {
			if strings.TrimSpace(v) == "" && !allowEmptyParams[key] {
				if boolParams[key] && hasBareQueryFlag(r.URL.RawQuery, key) {
					continue // bare boolean flag (?active) coerces to true later
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				payload := fmt.Sprintf(`{"success":false,"error":{"code":"EMPTY_QUERY_PARAMETER","message":"Query parameter '%s' cannot be empty"}}`, key)
				_, _ = w.Write([]byte(payload))
				return false
			}
		}
	}
	return true
}

// CheckContentEncodingAndMediaType validates base64 encoding and JSON media types.
func CheckContentEncodingAndMediaType(payload map[string]any, encodings, mediaTypes map[string]string) (string, string, string, bool) {
	if payload == nil {
		return "", "", "", true
	}
	for prop, enc := range encodings {
		if s, ok := payload[prop].(string); ok && enc == "base64" {
			if _, err := base64.StdEncoding.DecodeString(s); err != nil {
				return prop, "INVALID_CONTENT_ENCODING", fmt.Sprintf("Property '%s' must be valid base64 encoded string", prop), false
			}
		}
	}
	for prop, mediaType := range mediaTypes {
		if s, ok := payload[prop].(string); ok && mediaType == "application/json" {
			b := []byte(s)
			if encodings[prop] == "base64" {
				if dec, err := base64.StdEncoding.DecodeString(s); err == nil {
					b = dec
				}
			}
			if !json.Valid(b) {
				return prop, "INVALID_CONTENT_MEDIA_TYPE", fmt.Sprintf("Property '%s' must be valid JSON matching application/json", prop), false
			}
		}
	}
	return "", "", "", true
}

// FormatContentConstraintError formats 422 error for content encoding or media type failure.
func FormatContentConstraintError(w http.ResponseWriter, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	payload := fmt.Sprintf(`{"success":false,"error":{"code":"%s","message":%q}}`, code, message)
	_, _ = w.Write([]byte(payload))
}

// CheckPrefixItems validates OpenAPI 3.1 positional prefixItems tuple constraints.
func CheckPrefixItems(payload map[string]any, prefixItems map[string][]spec.PrefixItem) (string, int, string, bool) {
	if payload == nil || len(prefixItems) == 0 {
		return "", 0, "", true
	}
	for prop, items := range prefixItems {
		val, exists := payload[prop]
		if !exists {
			continue
		}
		arr, ok := val.([]any)
		if !ok {
			continue
		}
		for i, pItem := range items {
			if i >= len(arr) {
				break
			}
			elem := arr[i]
			switch pItem.Type {
			case "number", "integer":
				var num float64
				switch v := elem.(type) {
				case json.Number:
					f, fErr := v.Float64()
					if fErr != nil {
						return prop, i, fmt.Sprintf("Array element at index %d violates positional prefixItems schema: expected %s", i, pItem.Type), false
					}
					num = f
				case float64:
					num = v
				case int:
					num = float64(v)
				case int64:
					num = float64(v)
				default:
					return prop, i, fmt.Sprintf("Array element at index %d violates positional prefixItems schema: expected %s", i, pItem.Type), false
				}
				if pItem.Minimum != nil && num < *pItem.Minimum {
					return prop, i, fmt.Sprintf("Array element at index %d violates positional prefixItems schema: value %v is less than minimum %v", i, num, *pItem.Minimum), false
				}
				if pItem.Maximum != nil && num > *pItem.Maximum {
					return prop, i, fmt.Sprintf("Array element at index %d violates positional prefixItems schema: value %v exceeds maximum %v", i, num, *pItem.Maximum), false
				}
			case "string":
				if _, ok := elem.(string); !ok {
					return prop, i, fmt.Sprintf("Array element at index %d violates positional prefixItems schema: expected string", i), false
				}
			case "boolean":
				if _, ok := elem.(bool); !ok {
					return prop, i, fmt.Sprintf("Array element at index %d violates positional prefixItems schema: expected boolean", i), false
				}
			}
		}
	}
	return "", 0, "", true
}

// FormatPrefixItemError formats 422 error for prefixItems tuple violation.
func FormatPrefixItemError(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	payload := fmt.Sprintf(`{"success":false,"error":{"code":"TUPLE_VALIDATION_FAILED","message":%q}}`, msg)
	_, _ = w.Write([]byte(payload))
}

// CheckConditionalSchema validates OpenAPI 3.1 if/then/else conditional schema rules.
func CheckConditionalSchema(payload map[string]any, cond *spec.ConditionalSchema) (string, string, bool) {
	if cond == nil || len(cond.IfCondition) == 0 || payload == nil {
		return "", "", true
	}
	matchesIf := true
	for prop, expectedVal := range cond.IfCondition {
		val, exists := payload[prop]
		if !exists {
			matchesIf = false
			break
		}
		v1, _ := json.Marshal(val)
		v2, _ := json.Marshal(expectedVal)
		if string(v1) != string(v2) {
			matchesIf = false
			break
		}
	}
	if matchesIf {
		for _, req := range cond.ThenRequired {
			if _, exists := payload[req]; !exists {
				return "then", req, false
			}
		}
	} else {
		for _, req := range cond.ElseRequired {
			if _, exists := payload[req]; !exists {
				return "else", req, false
			}
		}
	}
	return "", "", true
}

func FormatConditionalSchemaError(w http.ResponseWriter, branch, prop string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	payload := fmt.Sprintf(`{"success":false,"error":{"code":"CONDITIONAL_SCHEMA_FAILED","message":"Property '%s' is required when condition in '%s' branch applies"}}`, prop, branch)
	_, _ = w.Write([]byte(payload))
}

// CheckUnevaluated validates OpenAPI 3.1 unevaluatedProperties: false constraints.
func CheckUnevaluated(payload map[string]any, declared map[string]bool, unEvalProps *bool) (string, bool) {
	if unEvalProps != nil && !*unEvalProps && len(declared) > 0 && payload != nil {
		for k := range payload {
			if !declared[k] {
				return fmt.Sprintf("Property '%s' is not evaluated and prohibited by unevaluatedProperties: false", k), false
			}
		}
	}
	return "", true
}

// CheckUnevaluatedItems enforces OpenAPI 3.1 unevaluatedItems: false beyond prefixItems bounds.
func CheckUnevaluatedItems(arr []any, prefixCount int, unevalItems *bool) (string, bool) {
	if unevalItems != nil && !*unevalItems && len(arr) > prefixCount {
		return fmt.Sprintf("Array has %d elements which exceeds unevaluatedItems: false bound (%d)", len(arr), prefixCount), false
	}
	return "", true
}

func FormatUnevaluatedError(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	payload := fmt.Sprintf(`{"success":false,"error":{"code":"UNEVALUATED_PROPERTIES","message":%q}}`, msg)
	_, _ = w.Write([]byte(payload))
}

// CheckPatternProperties validates OpenAPI 3.1 patternProperties regexes across all declared types.
