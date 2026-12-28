package generator

import (
	"context"
	"strconv"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/data"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

// BuildPolymorphicVariants generates mock payloads for each oneOf or anyOf sub-schema.
func BuildPolymorphicVariants(ctx context.Context, builder data.PayloadBuilder, norm *spec.NormalizedSchema) (map[string]any, []any) {
	if norm == nil {
		return nil, nil
	}
	var union []*spec.NormalizedSchema
	if len(norm.OneOf) > 0 {
		union = norm.OneOf
	} else if len(norm.AnyOf) > 0 {
		union = norm.AnyOf
	}
	if len(union) == 0 {
		return nil, nil
	}

	variants := make(map[string]any)
	var variantList []any
	for idx, subSchema := range union {
		subBody, err := builder.BuildFromSchema(ctx, subSchema)
		if err != nil {
			continue
		}
		if norm.DiscriminatorProperty != "" {
			if subMap, ok := subBody.(map[string]any); ok && subSchema.Title != "" {
				subMap[norm.DiscriminatorProperty] = subSchema.Title
			}
		}
		variantList = append(variantList, subBody)
		variants[strconv.Itoa(idx)] = subBody
		if subSchema.Title != "" {
			variants[subSchema.Title] = subBody
			variants[strings.ToLower(subSchema.Title)] = subBody
		}
	}
	return variants, variantList
}
