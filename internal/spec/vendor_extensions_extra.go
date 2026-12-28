package spec

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
)

// OperationExtraExtensions captures additional per-operation vendor extensions (Section 6).
type OperationExtraExtensions struct {
	RateLimit       float64
	RateLimitBurst  int
	WebhookFormat   string
	TTL             time.Duration
	SuppressHeaders []string
}

// ExtractOperationExtraExtensions parses x-rate-limit, x-rate-limit-burst,
// x-webhook-format, x-ttl, and x-suppress-headers from operation extensions.
func ExtractOperationExtraExtensions(op *openapi3.Operation) OperationExtraExtensions {
	var out OperationExtraExtensions
	if op == nil || len(op.Extensions) == 0 {
		return out
	}

	if raw := parseExtensionValue(getExtension(op.Extensions, "x-rate-limit")); raw != nil {
		out.RateLimit = parseFloatExt(raw)
	}
	if raw := parseExtensionValue(getExtension(op.Extensions, "x-rate-limit-burst")); raw != nil {
		out.RateLimitBurst = int(parseFloatExt(raw))
	}
	if raw := parseExtensionValue(getExtension(op.Extensions, "x-webhook-format")); raw != nil {
		out.WebhookFormat = strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))
	}
	if raw := parseExtensionValue(getExtension(op.Extensions, "x-ttl")); raw != nil {
		out.TTL = parseDurationExt(raw)
	}
	if raw := getExtension(op.Extensions, "x-suppress-headers"); raw != nil {
		out.SuppressHeaders = parseSuppressHeadersExt(raw)
	}
	return out
}

// ExtractDeletePolicy parses x-on-delete or onDelete schema extensions ("restrict", "set-null", "cascade").
func ExtractDeletePolicy(ext map[string]any) string {
	return extractLifecyclePolicy(ext, "x-on-delete", "onDelete")
}

// ExtractUpdatePolicy parses x-on-update or onUpdate schema extensions ("restrict", "set-null", "cascade").
func ExtractUpdatePolicy(ext map[string]any) string {
	return extractLifecyclePolicy(ext, "x-on-update", "onUpdate")
}

func extractLifecyclePolicy(ext map[string]any, keys ...string) string {
	if len(ext) == 0 {
		return ""
	}
	raw := parseExtensionValue(getExtension(ext, keys...))
	if raw == nil {
		return ""
	}
	val := strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))
	switch val {
	case "restrict", "set-null", "cascade":
		return val
	default:
		return ""
	}
}

// ExtractForeignKey parses x-foreign-key / x-fk / x-references schema extensions.
func ExtractForeignKey(ext map[string]any) string {
	if len(ext) == 0 {
		return ""
	}
	raw := parseExtensionValue(getExtension(ext, "x-foreign-key", "x-fk", "x-references"))
	if raw == nil {
		return ""
	}
	s := strings.TrimSpace(fmt.Sprint(raw))
	if s == "" || s == "<nil>" {
		return ""
	}
	return s
}

// ExtractSchemaUpdatePolicy inspects normalized schemas to extract any declared update policy.
func ExtractSchemaUpdatePolicy(schemas ...*NormalizedSchema) string {
	for _, s := range schemas {
		if s == nil {
			continue
		}
		if s.UpdatePolicy != "" {
			return s.UpdatePolicy
		}
		target := s
		if target.Type == "array" && target.Items != nil {
			if target.Items.UpdatePolicy != "" {
				return target.Items.UpdatePolicy
			}
			target = target.Items
		}
		for _, prop := range target.Properties {
			if prop != nil && prop.UpdatePolicy != "" {
				return prop.UpdatePolicy
			}
		}
	}
	return ""
}

// ExtractSchemaRelationalMeta inspects normalized schemas to extract delete policies and property foreign keys.
func ExtractSchemaRelationalMeta(schemas ...*NormalizedSchema) (string, map[string]string) {
	var policy string
	var fks map[string]string
	for _, s := range schemas {
		if s == nil {
			continue
		}
		if policy == "" && s.DeletePolicy != "" {
			policy = s.DeletePolicy
		}
		target := s
		if target.Type == "array" && target.Items != nil {
			if policy == "" && target.Items.DeletePolicy != "" {
				policy = target.Items.DeletePolicy
			}
			target = target.Items
		}
		for propName, prop := range target.Properties {
			if prop == nil {
				continue
			}
			if policy == "" && prop.DeletePolicy != "" {
				policy = prop.DeletePolicy
			}
			if prop.ForeignKey != "" {
				if fks == nil {
					fks = make(map[string]string)
				}
				if _, exists := fks[propName]; !exists {
					fks[propName] = prop.ForeignKey
				}
			}
		}
	}
	return policy, fks
}

func parseFloatExt(raw any) float64 {
	switch v := raw.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return f
		}
	}
	return 0
}

func parseDurationExt(raw any) time.Duration {
	switch v := raw.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		if d, err := time.ParseDuration(trimmed); err == nil {
			return d
		}
		if secs, err := strconv.ParseFloat(trimmed, 64); err == nil && secs > 0 {
			return time.Duration(secs * float64(time.Second))
		}
	case float64:
		if v > 0 {
			return time.Duration(v * float64(time.Second))
		}
	case int:
		if v > 0 {
			return time.Duration(v) * time.Second
		}
	}
	return 0
}

func parseSuppressHeadersExt(raw any) []string {
	parsed := parseExtensionValue(raw)
	switch v := parsed.(type) {
	case []string:
		return append([]string(nil), v...)
	case []any:
		var out []string
		for _, item := range v {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		trimmed := strings.TrimSpace(v)
		if strings.HasPrefix(trimmed, "[") {
			var arr []string
			if err := json.Unmarshal([]byte(trimmed), &arr); err == nil {
				return arr
			}
		}
		var out []string
		for _, tok := range strings.Split(trimmed, ",") {
			if s := strings.TrimSpace(tok); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}
