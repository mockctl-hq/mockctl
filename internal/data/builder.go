package data

import (
	"context"
	"encoding/base64"
	"fmt"
	"sort"

	"github.com/mockctl-hq/mockctl/internal/shared"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

type PayloadBuilder interface {
	BuildFromSchema(ctx context.Context, schemaRef any) (any, error)
}

type DefaultPayloadBuilder struct {
	provider shared.ValueProvider
}

func NewDefaultPayloadBuilder(provider shared.ValueProvider) *DefaultPayloadBuilder {
	return &DefaultPayloadBuilder{provider: provider}
}

func (b *DefaultPayloadBuilder) BuildFromSchema(ctx context.Context, schemaRef any) (any, error) {
	if schemaRef == nil {
		return nil, nil // Body-less response like 204
	}

	normSchema, ok := schemaRef.(*spec.NormalizedSchema)
	if !ok {
		return nil, nil
	}

	return b.buildWithDepth(ctx, normSchema, make(map[string]int), 0)
}

func (b *DefaultPayloadBuilder) buildWithDepth(ctx context.Context, s *spec.NormalizedSchema, seen map[string]int, depth int) (any, error) {
	if s == nil {
		return nil, nil
	}
	// Max Recursion Depth 3 per named schema model
	modelKey := s.Title
	if modelKey != "" {
		if seen[modelKey] >= 3 {
			if s.Type == "array" {
				return []any{}, nil
			}
			return nil, nil
		}
		seen[modelKey]++
		defer func() { seen[modelKey]-- }()
	}
	if depth > 12 {
		if s.Type == "array" {
			return []any{}, nil
		}
		return nil, nil
	}

	// Priority 0: Const (OpenAPI 3.1)
	if s.Const != nil {
		return s.Const, nil
	}

	// Priority 1: Example / Plural schema.examples[0]
	if s.Example != nil {
		return s.Example, nil
	}
	if len(s.ExamplesList) > 0 {
		return s.ExamplesList[0], nil
	}

	// Priority 2: Default
	if s.Default != nil {
		return s.Default, nil
	}

	// Priority 2.5: Enum (deterministic 0th enum value)
	if len(s.Enum) > 0 {
		return s.Enum[0], nil
	}

	// Priority 3: Polymorphic merging (simplistic pick first)
	if len(s.OneOf) > 0 {
		v, err := b.buildWithDepth(ctx, s.OneOf[0], seen, depth+1)
		if err != nil {
			return nil, err
		}
		return injectOneOfDiscriminator(s, v), nil
	}
	if len(s.AnyOf) > 0 {
		v, err := b.buildWithDepth(ctx, s.AnyOf[0], seen, depth+1)
		if err != nil {
			return nil, err
		}
		return injectOneOfDiscriminator(s, v), nil
	}

	switch s.Type {
	case "string":
		if s.ContentSchemaNorm != nil {
			inner, err := b.buildWithDepth(ctx, s.ContentSchemaNorm, seen, depth+1)
			if err == nil {
				return encodeContentSchemaValue(inner, s.ContentEncoding), nil
			}
		}
		if s.ContentMediaType == "application/json" {
			jsonVal := `{"status":"ok","generated":true}`
			if s.ContentEncoding == "base64" {
				return base64.StdEncoding.EncodeToString([]byte(jsonVal)), nil
			}
			return jsonVal, nil
		}
		if s.ContentEncoding == "base64" || s.Format == "binary" || s.Format == "byte" {
			return "bW9ja2N0bC1iaW5hcnktZGF0YQ==", nil
		}
		var out string
		if s.Pattern != "" {
			out = generateFromPattern(s.Pattern)
		} else if s.XFaker != "" {
			out = generateFromFaker(s.XFaker)
		} else {
			out = b.provider.GenerateString(ctx, s.Format)
		}
		return enforceStringLengthBounds(out, s.MinLength, s.MaxLength), nil
	case "integer", "number":
		minVal, maxVal := 1, 1000
		if s.Min != nil {
			minVal = int(*s.Min)
			if s.ExclusiveMin && s.Type == "integer" {
				minVal++
			}
		}
		if s.Max != nil {
			maxVal = int(*s.Max)
			if s.ExclusiveMax && s.Type == "integer" {
				maxVal--
			}
		}
		if maxVal < minVal {
			maxVal = minVal
		}
		if s.Min == nil && minVal > maxVal {
			minVal = maxVal
		}
		return b.provider.GenerateInt(ctx, minVal, maxVal), nil
	case "boolean":
		return b.provider.GenerateBoolean(ctx), nil
	case "array":
		if len(s.PrefixItems) > 0 {
			tuple := make([]any, len(s.PrefixItems))
			for i, pItem := range s.PrefixItems {
				switch pItem.Type {
				case "number":
					tuple[i] = 0.0
				case "integer":
					tuple[i] = 1
				case "string":
					tuple[i] = "item"
				case "boolean":
					tuple[i] = true
				default:
					tuple[i] = nil
				}
			}
			return tuple, nil
		}
		if s.Items != nil || s.Contains != nil {
			count := 20
			if s.MinItems < 20 {
				count = int(s.MinItems)
			}
			if count < 1 {
				count = 1
			}
			if s.Contains != nil && s.Contains.MinContains != nil && *s.Contains.MinContains > count {
				count = *s.Contains.MinContains
			}
			if count > 20 {
				count = 20
			}
			if s.MaxItems != nil && uint64(count) > *s.MaxItems {
				if *s.MaxItems > 20 {
					count = 20
				} else {
					count = int(*s.MaxItems)
				}
			}
			arr := make([]any, 0, count)
			uniqSeen := make(map[string]bool)
			containsNeeded := 0
			if s.Contains != nil {
				containsNeeded = 1
				if s.Contains.MinContains != nil {
					containsNeeded = *s.Contains.MinContains
				}
			}
			for i := 0; i < count; i++ {
				var item any
				var err error
				if i < containsNeeded {
					item = synthesizeContainsItem(ctx, b.provider, s.Contains)
				} else if s.Items != nil {
					item, err = b.buildWithDepth(ctx, s.Items, seen, depth+1)
					if err != nil {
						return nil, err
					}
				}
				if s.UniqueItems && item != nil {
					key := fmt.Sprint(item)
					for attempts := 0; uniqSeen[key] && attempts < 5; attempts++ {
						switch v := item.(type) {
						case string:
							item = fmt.Sprintf("%s_%d", v, i+attempts+1)
						case int:
							item = v + i + attempts + 1
						}
						key = fmt.Sprint(item)
					}
					uniqSeen[key] = true
				}
				arr = append(arr, item)
			}
			return arr, nil
		}
		return []any{}, nil
	case "object":
		fallthrough
	default: // Treat empty type as object usually
		if len(s.Properties) > 0 || len(s.PatternProperties) > 0 || len(s.AllOf) > 0 {
			obj := make(map[string]any)
			keys := make([]string, 0, len(s.Properties))
			for k := range s.Properties {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				propSchema := s.Properties[k]
				if propSchema != nil && propSchema.Type == "string" && propSchema.Format == "" && len(propSchema.Enum) == 0 && propSchema.Example == nil && propSchema.Default == nil && propSchema.Const == nil && propSchema.Pattern == "" && propSchema.XFaker == "" {
					if locVal, isLoc := GenerateLocalizedProperty(ctx, k); isLoc {
						obj[k] = locVal
						continue
					}
				}
				val, err := b.buildWithDepth(ctx, propSchema, seen, depth+1)
				if err != nil {
					return nil, err
				}
				obj[k] = val
			}
			for pat, patSchema := range s.PatternProperties {
				dynKey := generateFromPattern(pat)
				if dynKey != "" {
					if val, err := b.buildWithDepth(ctx, patSchema, seen, depth+1); err == nil {
						obj[dynKey] = val
					}
				}
			}
			// Merge allOf properties recursively
			for _, allOfSchema := range s.AllOf {
				if allOfSchema != nil {
					allOfVal, err := b.buildWithDepth(ctx, allOfSchema, seen, depth+1)
					if err == nil {
						if allOfMap, ok := allOfVal.(map[string]any); ok {
							deepMergeMaps(obj, allOfMap)
						}
					}
				}
			}
			return obj, nil
		}
		return map[string]any{}, nil
	}
}
