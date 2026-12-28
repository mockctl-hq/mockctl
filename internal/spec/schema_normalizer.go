package spec

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// ExtractMediaTypeExample retrieves the named example ("default" or alphabetically first) or single example from an openapi3.MediaType.
func ExtractMediaTypeExample(mt *openapi3.MediaType) any {
	if mt == nil {
		return nil
	}
	if len(mt.Examples) > 0 {
		if exRef := mt.Examples["default"]; exRef != nil && exRef.Value != nil {
			if exRef.Value.Value != nil {
				return exRef.Value.Value
			}
			if exRef.Value.ExternalValue != "" {
				return loadExternalValue(exRef.Value.ExternalValue)
			}
		}
		keys := make([]string, 0, len(mt.Examples))
		for k := range mt.Examples {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			exRef := mt.Examples[k]
			if exRef != nil && exRef.Value != nil {
				if exRef.Value.Value != nil {
					return exRef.Value.Value
				}
				if exRef.Value.ExternalValue != "" {
					return loadExternalValue(exRef.Value.ExternalValue)
				}
			}
		}
	}
	if mt.Example != nil {
		return mt.Example
	}
	return nil
}

// ExtractNamedExamples extracts all named examples from an openapi3.MediaType.
func ExtractNamedExamples(mt *openapi3.MediaType) map[string]any {
	if mt == nil || len(mt.Examples) == 0 {
		return nil
	}
	res := make(map[string]any)
	for name, exRef := range mt.Examples {
		if exRef != nil && exRef.Value != nil {
			if exRef.Value.Value != nil {
				res[name] = exRef.Value.Value
			} else if exRef.Value.ExternalValue != "" {
				res[name] = loadExternalValue(exRef.Value.ExternalValue)
			}
		}
	}
	return res
}

func extractBasePath(serverURL string) string {
	if strings.HasPrefix(serverURL, "http://") || strings.HasPrefix(serverURL, "https://") {
		if parts := strings.SplitN(serverURL, "/", 4); len(parts) == 4 {
			return "/" + parts[3]
		}
		return ""
	}
	return serverURL
}

func normalizeSchema(ref *openapi3.SchemaRef, visited map[string]bool, depth int) (*NormalizedSchema, error) {
	if ref == nil || ref.Value == nil {
		return nil, nil
	}

	if depth > 10 {
		return nil, fmt.Errorf("schema exceeds maximum recursion depth of 10")
	}

	// Cycle detection for $ref
	if ref.Ref != "" {
		if visited[ref.Ref] {
			return &NormalizedSchema{Title: SanitizeDiscriminatorTarget(ref.Ref), Type: "object"}, nil
		}
		visited[ref.Ref] = true
		defer func() { visited[ref.Ref] = false }()
	}

	schema := ref.Value

	deprecated := false
	if len(schema.Extensions) > 0 {
		if dep, ok := schema.Extensions["deprecated"]; ok {
			deprecated = fmt.Sprint(dep) == "true"
		}
	}

	title := schema.Title
	if title == "" && ref.Ref != "" {
		title = SanitizeDiscriminatorTarget(ref.Ref)
	}

	normalized := &NormalizedSchema{
		Title:         title,
		Type:          schema.Type,
		Format:        schema.Format,
		Pattern:       schema.Pattern,
		Required:      schema.Required,
		Example:       schema.Example,
		Default:       schema.Default,
		Min:           schema.Min,
		Max:           schema.Max,
		ExclusiveMin:  schema.ExclusiveMin,
		ExclusiveMax:  schema.ExclusiveMax,
		MultipleOf:    schema.MultipleOf,
		MinLength:     schema.MinLength,
		MaxLength:     schema.MaxLength,
		MinItems:      schema.MinItems,
		MaxItems:      schema.MaxItems,
		UniqueItems:   schema.UniqueItems,
		Nullable:      schema.Nullable,
		Deprecated:    deprecated,
		ReadOnly:      schema.ReadOnly,
		WriteOnly:     schema.WriteOnly,
		SelfValidator: newKinSchemaValidator(schema, false),
	}
	if schema.XML != nil {
		normalized.XML = extractXMLMeta(schema.XML)
	}
	if len(schema.Extensions) > 0 {
		if exList := ExtractSchemaExamplesList(schema.Extensions); len(exList) > 0 {
			normalized.ExamplesList = exList
		}
		normalized.ForeignKey = ExtractForeignKey(schema.Extensions)
		normalized.DeletePolicy = ExtractDeletePolicy(schema.Extensions)
		normalized.UpdatePolicy = ExtractUpdatePolicy(schema.Extensions)
	}

	normalized.Enum = append(normalized.Enum, schema.Enum...)

	if schema.Discriminator != nil {
		normalized.DiscriminatorProperty = schema.Discriminator.PropertyName
		normalized.DiscriminatorMapping = make(map[string]string, len(schema.Discriminator.Mapping))
		for k, v := range schema.Discriminator.Mapping {
			cleanVal := SanitizeDiscriminatorTarget(v)
			normalized.DiscriminatorMapping[k] = cleanVal
			if k != "*" {
				normalized.DiscriminatorVariants = append(normalized.DiscriminatorVariants, k)
			}
			if cleanVal != "" && cleanVal != k && cleanVal != "*" {
				normalized.DiscriminatorVariants = append(normalized.DiscriminatorVariants, cleanVal)
			}
		}
		for _, s := range schema.OneOf {
			if s != nil && s.Ref != "" {
				normalized.DiscriminatorVariants = append(normalized.DiscriminatorVariants, SanitizeDiscriminatorTarget(s.Ref))
			}
		}
		for _, s := range schema.AnyOf {
			if s != nil && s.Ref != "" {
				normalized.DiscriminatorVariants = append(normalized.DiscriminatorVariants, SanitizeDiscriminatorTarget(s.Ref))
			}
		}
		populateDiscriminatorSchemas(schema, normalized)
	}

	if len(schema.Extensions) > 0 {
		if uqSingle, ok := schema.Extensions["x-unique"]; ok {
			normalized.Unique = strings.TrimSpace(strings.Trim(fmt.Sprint(uqSingle), "\"")) == "true"
		}
		if uq, ok := schema.Extensions["x-unique-together"]; ok {
			normalized.UniqueTogether = parseUniqueTogether(uq)
		}
		if dDef, ok := schema.Extensions["x-discriminator-default"]; ok {
			normalized.DiscriminatorFallback = parseFallbackString(dDef)
		}
		if al, ok := schema.Extensions["x-aliases"]; ok {
			normalized.Aliases = parseStringSlice(al)
		}
		if cVal, ok := schema.Extensions["const"]; ok {
			var unmarshaled any
			if raw, isRaw := cVal.(json.RawMessage); isRaw {
				if err := json.Unmarshal(raw, &unmarshaled); err == nil {
					normalized.Const = unmarshaled
				} else {
					normalized.Const = strings.Trim(string(raw), "\"")
				}
			} else {
				normalized.Const = cVal
			}
		}
	}
	// Property-driven extensions (deletedAt soft-delete, x-primary-key, x-faker,
	// contentEncoding) must be inspected even when no schema-level extension map
	// is present.
	extractOpenAPI31Extensions(schema, normalized)
	if normalized.DiscriminatorFallback == "" && normalized.DiscriminatorMapping != nil {
		if wildcard, ok := normalized.DiscriminatorMapping["*"]; ok {
			normalized.DiscriminatorFallback = wildcard
		}
	}
	if normalized.DiscriminatorFallback != "" && normalized.DiscriminatorMapping != nil {
		if _, ok := normalized.DiscriminatorMapping["*"]; !ok {
			normalized.DiscriminatorMapping["*"] = normalized.DiscriminatorFallback
		}
	}
	if normalized.DiscriminatorFallback != "" {
		populateDiscriminatorFallbackSchema(schema, normalized)
	}

	if schema.Items != nil {
		items, err := normalizeSchema(schema.Items, visited, depth+1)
		if err != nil {
			return nil, err
		}
		normalized.Items = items
	}

	if len(schema.Properties) > 0 {
		normalized.Properties = make(map[string]*NormalizedSchema)
		for k, v := range schema.Properties {
			prop, err := normalizeSchema(v, visited, depth+1)
			if err != nil {
				return nil, err
			}
			normalized.Properties[k] = prop
		}
	}

	if len(schema.AllOf) > 0 {
		for _, s := range schema.AllOf {
			n, err := normalizeSchema(s, visited, depth+1)
			if err != nil {
				return nil, err
			}
			normalized.AllOf = append(normalized.AllOf, n)
		}
	}

	if len(schema.OneOf) > 0 {
		for _, s := range schema.OneOf {
			n, err := normalizeSchema(s, visited, depth+1)
			if err != nil {
				return nil, err
			}
			normalized.OneOf = append(normalized.OneOf, n)
		}
	}

	if len(schema.AnyOf) > 0 {
		for _, s := range schema.AnyOf {
			n, err := normalizeSchema(s, visited, depth+1)
			if err != nil {
				return nil, err
			}
			normalized.AnyOf = append(normalized.AnyOf, n)
		}
	}

	return normalized, nil
}
