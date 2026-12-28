package runtime

import (
	"fmt"
	"sort"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/shared"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

func serializeXMLWithSchema(v any, schema *spec.NormalizedSchema) []byte {
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")

	if m, ok := v.(map[string]any); ok && (m["title"] != nil || m["detail"] != nil) && (schema == nil || schema.XML == nil) {
		b.WriteString("<problem xmlns=\"urn:ietf:rfc:7807\">\n")
		writeXMLNode(&b, v, nil, 1)
		b.WriteString("</problem>")
		return []byte(b.String())
	}

	rootTag := "response"
	nsAttr := ""
	if schema != nil && schema.XML != nil {
		if schema.XML.Name != "" {
			rootTag = safeXMLTag(schema.XML.Name)
		}
		if schema.XML.Prefix != "" {
			rootTag = safeXMLTag(schema.XML.Prefix) + ":" + rootTag
		}
		if schema.XML.Namespace != "" {
			if schema.XML.Prefix != "" {
				nsAttr = fmt.Sprintf(` xmlns:%s="%s"`, safeXMLTag(schema.XML.Prefix), shared.SanitizeXMLText(schema.XML.Namespace))
			} else {
				nsAttr = fmt.Sprintf(` xmlns="%s"`, shared.SanitizeXMLText(schema.XML.Namespace))
			}
		}
	}

	inlineAttrs := collectXMLAttributes(v, schema)
	b.WriteString(fmt.Sprintf("<%s%s%s>\n", rootTag, nsAttr, inlineAttrs))
	writeXMLNode(&b, v, schema, 1)
	b.WriteString(fmt.Sprintf("</%s>", rootTag))
	return []byte(b.String())
}

func safeXMLTag(tag string) string {
	cleaned := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			return r
		}
		return '_'
	}, tag)
	if cleaned == "" {
		return "item"
	}
	return cleaned
}

func xmlTagWithSchema(fallback string, schema *spec.NormalizedSchema) string {
	tag := safeXMLTag(fallback)
	if schema != nil && schema.XML != nil {
		if schema.XML.Name != "" {
			tag = safeXMLTag(schema.XML.Name)
		}
		if schema.XML.Prefix != "" {
			tag = safeXMLTag(schema.XML.Prefix) + ":" + tag
		}
	}
	return tag
}

func collectXMLAttributes(v any, schema *spec.NormalizedSchema) string {
	m, ok := v.(map[string]any)
	if !ok || schema == nil || len(schema.Properties) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		ps := schema.Properties[k]
		if ps != nil && ps.XML != nil && ps.XML.Attribute {
			attrName := xmlTagWithSchema(k, ps)
			b.WriteString(fmt.Sprintf(` %s="%s"`, attrName, shared.SanitizeXMLText(fmt.Sprint(m[k]))))
		}
	}
	return b.String()
}

func writeXMLNode(b *strings.Builder, v any, schema *spec.NormalizedSchema, indent int) {
	indentStr := strings.Repeat("  ", indent)
	switch val := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			var propSchema *spec.NormalizedSchema
			if schema != nil && schema.Properties != nil {
				propSchema = schema.Properties[k]
			}
			if propSchema != nil && propSchema.XML != nil && propSchema.XML.Attribute {
				continue
			}
			tag := xmlTagWithSchema(k, propSchema)
			item := val[k]
			switch sub := item.(type) {
			case map[string]any:
				attrs := collectXMLAttributes(sub, propSchema)
				b.WriteString(fmt.Sprintf("%s<%s%s>\n", indentStr, tag, attrs))
				writeXMLNode(b, sub, propSchema, indent+1)
				b.WriteString(fmt.Sprintf("%s</%s>\n", indentStr, tag))
			case []any:
				wrapped := propSchema == nil || propSchema.XML == nil || propSchema.XML.Wrapped
				var itemSchema *spec.NormalizedSchema
				if propSchema != nil {
					itemSchema = propSchema.Items
				}
				elemTag := xmlTagWithSchema("item", itemSchema)
				if wrapped {
					b.WriteString(fmt.Sprintf("%s<%s>\n", indentStr, tag))
					writeXMLSliceElements(b, sub, elemTag, itemSchema, indent+1)
					b.WriteString(fmt.Sprintf("%s</%s>\n", indentStr, tag))
				} else {
					if elemTag == "item" {
						elemTag = tag
					}
					writeXMLSliceElements(b, sub, elemTag, itemSchema, indent)
				}
			default:
				b.WriteString(fmt.Sprintf("%s<%s>%s</%s>\n", indentStr, tag, shared.SanitizeXMLText(fmt.Sprint(item)), tag))
			}
		}
	case []any:
		var itemSchema *spec.NormalizedSchema
		if schema != nil {
			itemSchema = schema.Items
		}
		writeXMLSliceElements(b, val, xmlTagWithSchema("item", itemSchema), itemSchema, indent)
	default:
		b.WriteString(fmt.Sprintf("%s<value>%s</value>\n", indentStr, shared.SanitizeXMLText(fmt.Sprint(val))))
	}
}

func writeXMLSliceElements(b *strings.Builder, arr []any, elemTag string, itemSchema *spec.NormalizedSchema, indent int) {
	indentStr := strings.Repeat("  ", indent)
	for _, elem := range arr {
		if elemMap, ok := elem.(map[string]any); ok {
			attrs := collectXMLAttributes(elemMap, itemSchema)
			b.WriteString(fmt.Sprintf("%s<%s%s>\n", indentStr, elemTag, attrs))
			writeXMLNode(b, elemMap, itemSchema, indent+1)
			b.WriteString(fmt.Sprintf("%s</%s>\n", indentStr, elemTag))
		} else {
			b.WriteString(fmt.Sprintf("%s<%s>%s</%s>\n", indentStr, elemTag, shared.SanitizeXMLText(fmt.Sprint(elem)), elemTag))
		}
	}
}

func resolveResponseXMLSchema(meta *responseMetaContext, status int) *spec.NormalizedSchema {
	if meta == nil {
		return nil
	}
	if s := meta.ResponseSchemas[status]; s != nil {
		return s
	}
	return meta.WriteOnlySchema
}
