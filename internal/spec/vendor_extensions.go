package spec

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
)

// ExtractOperationVendorExtensions parses x-mock-delay, x-mock-status, and x-mock-example from operation extensions.
func ExtractOperationVendorExtensions(op *openapi3.Operation) (time.Duration, int, string) {
	if op == nil || len(op.Extensions) == 0 {
		return 0, 0, ""
	}

	var delay time.Duration
	var status int
	var example string

	// 1. Delay: x-mock-delay or x-delay
	rawDelay := parseExtensionValue(getExtension(op.Extensions, "x-mock-delay", "x-delay"))
	if rawDelay != nil {
		switch v := rawDelay.(type) {
		case string:
			if d, err := time.ParseDuration(v); err == nil {
				delay = d
			} else if ms, err := strconv.Atoi(v); err == nil {
				delay = time.Duration(ms) * time.Millisecond
			}
		case float64:
			delay = time.Duration(v) * time.Millisecond
		case int:
			delay = time.Duration(v) * time.Millisecond
		}
	}

	// 2. Status: x-mock-status or x-status or x-code
	rawStatus := parseExtensionValue(getExtension(op.Extensions, "x-mock-status", "x-status", "x-code"))
	if rawStatus != nil {
		switch v := rawStatus.(type) {
		case int:
			status = v
		case float64:
			status = int(v)
		case string:
			if c, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				status = c
			}
		}
	}

	// 3. Example: x-mock-example or x-example
	rawEx := parseExtensionValue(getExtension(op.Extensions, "x-mock-example", "x-example"))
	if rawEx != nil {
		example = fmt.Sprintf("%v", rawEx)
	}

	return delay, status, example
}

// ExtractPrimaryKeyExtension parses x-primary-key or x-pk from extensions map.
func ExtractPrimaryKeyExtension(ext map[string]any) string {
	if ext == nil {
		return ""
	}
	raw := parseExtensionValue(getExtension(ext, "x-primary-key", "x-pk"))
	if raw == nil {
		return ""
	}
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v)
	default:
		return fmt.Sprint(v)
	}
}

// ExtractFakerExtension parses x-faker or x-fake from schema extensions (RFC 6.227).
func ExtractFakerExtension(ext map[string]any) string {
	if ext == nil {
		return ""
	}
	raw := parseExtensionValue(getExtension(ext, "x-faker", "x-fake"))
	if raw == nil {
		return ""
	}
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v)
	default:
		return fmt.Sprint(v)
	}
}

func parseExtensionValue(val any) any {
	if val == nil {
		return nil
	}
	switch v := val.(type) {
	case string, int, float64, bool:
		return v
	case []byte:
		var parsed any
		if err := json.Unmarshal(v, &parsed); err == nil {
			return parsed
		}
		return string(v)
	default:
		s := fmt.Sprint(v)
		var parsed any
		if err := json.Unmarshal([]byte(s), &parsed); err == nil {
			return parsed
		}
		return strings.Trim(s, "\"")
	}
}

// ExtractSoftDeleteExtension checks if x-soft-delete is enabled on the schema or operation.
func ExtractSoftDeleteExtension(ext map[string]any) bool {
	if ext == nil {
		return false
	}
	raw := parseExtensionValue(getExtension(ext, "x-soft-delete", "x-softdelete"))
	if b, ok := raw.(bool); ok {
		return b
	}
	if s, ok := raw.(string); ok {
		return strings.EqualFold(s, "true")
	}
	return false
}

func getExtension(ext map[string]any, keys ...string) any {
	for _, k := range keys {
		for ek, val := range ext {
			if strings.EqualFold(ek, k) {
				return val
			}
		}
	}
	return nil
}

// ExtractEnumMappings extracts x-enum-varnames and x-enum-descriptions from schema properties (RFC 6.243).
func ExtractEnumMappings(schema *openapi3.Schema) map[string]*EnumMapping {
	if schema == nil || len(schema.Properties) == 0 {
		return nil
	}
	mappings := make(map[string]*EnumMapping)
	for propName, propRef := range schema.Properties {
		if propRef == nil || propRef.Value == nil {
			continue
		}
		pSchema := propRef.Value
		varNamesRaw := getExtension(pSchema.Extensions, "x-enum-varnames", "x-enumNames", "x-enum-values")
		if varNamesRaw == nil {
			continue
		}
		varNames := parseStringSlice(parseExtensionValue(varNamesRaw))
		if len(varNames) == 0 || len(pSchema.Enum) == 0 {
			continue
		}
		varDescsRaw := getExtension(pSchema.Extensions, "x-enum-descriptions", "x-enumDescriptions")
		varDescs := parseStringSlice(parseExtensionValue(varDescsRaw))

		em := &EnumMapping{
			NameToValue:   make(map[string]any),
			ValueToName:   make(map[string]string),
			Descriptions:  make(map[string]string),
			AllowedNames:  varNames,
			AllowedValues: pSchema.Enum,
		}
		for i, name := range varNames {
			if i < len(pSchema.Enum) {
				val := pSchema.Enum[i]
				em.NameToValue[name] = val
				em.ValueToName[fmt.Sprint(val)] = name
				if i < len(varDescs) {
					em.Descriptions[name] = varDescs[i]
				}
			}
		}
		mappings[propName] = em
	}
	if len(mappings) == 0 {
		return nil
	}
	return mappings
}
