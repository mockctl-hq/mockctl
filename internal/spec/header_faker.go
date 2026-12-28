package spec

import (
	"fmt"
	"strings"
	"time"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/getkin/kin-openapi/openapi3"
)

// GenerateHeaderValueFromSchema synthesizes realistic fake data for response headers lacking explicit examples (RFC 6.156).
func GenerateHeaderValueFromSchema(schema *openapi3.Schema) string {
	if schema == nil {
		return ""
	}
	if len(schema.Enum) > 0 {
		return fmt.Sprint(schema.Enum[gofakeit.Number(0, len(schema.Enum)-1)])
	}
	switch schema.Type {
	case "integer":
		min := 1
		max := 100
		if schema.Min != nil {
			min = int(*schema.Min)
			if schema.ExclusiveMin {
				min++
			}
		}
		if schema.Max != nil {
			max = int(*schema.Max)
			if schema.ExclusiveMax {
				max--
			}
		}
		if min > max {
			return fmt.Sprintf("%d", min)
		}
		return fmt.Sprintf("%d", gofakeit.Number(min, max))
	case "number":
		min := 1.0
		max := 100.0
		if schema.Min != nil {
			min = *schema.Min
			if schema.ExclusiveMin {
				min += 0.01
			}
		}
		if schema.Max != nil {
			max = *schema.Max
			if schema.ExclusiveMax {
				max -= 0.01
			}
		}
		if min >= max {
			return fmt.Sprintf("%.2f", min)
		}
		return fmt.Sprintf("%.2f", gofakeit.Float64Range(min, max))
	case "boolean":
		return fmt.Sprintf("%t", gofakeit.Bool())
	case "string":
		switch schema.Format {
		case "uuid":
			return gofakeit.UUID()
		case "date-time":
			return gofakeit.Date().Format(time.RFC3339)
		case "date":
			return gofakeit.Date().Format("2006-01-02")
		case "email":
			return gofakeit.Email()
		case "ipv4":
			return gofakeit.IPv4Address()
		default:
			if schema.Pattern != "" {
				cleaned := strings.TrimSuffix(strings.TrimPrefix(schema.Pattern, "^"), "$")
				if v := gofakeit.Regex(cleaned); v != "" {
					return v
				}
			}
			w := gofakeit.Word()
			minL := 0
			if schema.MinLength > 1<<20 {
				minL = 1 << 20
			} else {
				minL = int(schema.MinLength)
			}
			for minL > 0 && len(w) < minL {
				w += "a"
			}
			if schema.MaxLength != nil {
				maxL := 1 << 20
				if *schema.MaxLength < uint64(maxL) {
					maxL = int(*schema.MaxLength) // #nosec G115 -- guarded by the uint64 comparison above
				}
				if maxL > 0 && len(w) > maxL {
					w = w[:maxL]
				}
			}
			return w
		}
	default:
		return "val"
	}
}

// ExtractResponseHeaders extracts headers from openapi3 response headers with dynamic fallback (RFC 6.156).
func ExtractResponseHeaders(headers map[string]*openapi3.HeaderRef) map[string]string {
	respHeaders := make(map[string]string)
	for hName, hRef := range headers {
		if hRef != nil && hRef.Value != nil {
			if hRef.Value.Example != nil {
				respHeaders[hName] = fmt.Sprint(hRef.Value.Example)
			} else if len(hRef.Value.Examples) > 0 {
				for _, exRef := range hRef.Value.Examples {
					if exRef != nil && exRef.Value != nil && exRef.Value.Value != nil {
						respHeaders[hName] = fmt.Sprint(exRef.Value.Value)
						break
					}
				}
			}
			if _, ok := respHeaders[hName]; !ok && hRef.Value.Schema != nil && hRef.Value.Schema.Value != nil {
				s := hRef.Value.Schema.Value
				if s.Example != nil {
					respHeaders[hName] = fmt.Sprint(s.Example)
				} else if s.Default != nil {
					respHeaders[hName] = fmt.Sprint(s.Default)
				} else {
					respHeaders[hName] = GenerateHeaderValueFromSchema(s)
				}
			}
		}
	}
	return respHeaders
}
