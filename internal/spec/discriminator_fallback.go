package spec

import (
	"fmt"
	"path/filepath"
	"strings"
)

// SanitizeDiscriminatorTarget strips JSON Pointer prefixes and file paths to isolate the canonical model name (RFC 6.146).
func SanitizeDiscriminatorTarget(target string) string {
	target = strings.TrimSpace(target)
	target = strings.TrimPrefix(target, "#/components/schemas/")
	target = strings.TrimPrefix(target, "#/definitions/")
	if strings.Contains(target, "/") || strings.HasSuffix(target, ".yaml") || strings.HasSuffix(target, ".json") {
		target = filepath.Base(target)
		target = strings.TrimSuffix(target, filepath.Ext(target))
	}
	return target
}

// DiscriminatorResolver manages polymorphic variant selection with fallback support.
type DiscriminatorResolver struct {
	PropertyName string
	Mapping      map[string]string
	DefaultRef   string
}

// NewDiscriminatorResolver builds a resolver from property name, mapping and fallback extension.
func NewDiscriminatorResolver(propertyName string, mapping map[string]string, defaultRef string) *DiscriminatorResolver {
	resolvedFallback := defaultRef
	if resolvedFallback == "" && mapping != nil {
		if wildcard, ok := mapping["*"]; ok {
			resolvedFallback = wildcard
		}
	}
	return &DiscriminatorResolver{
		PropertyName: propertyName,
		Mapping:      mapping,
		DefaultRef:   resolvedFallback,
	}
}

// Resolve identifies the schema target for a given discriminator value.
// Returns target schema ref, whether it fell back to default, and whether resolution succeeded.
func (d *DiscriminatorResolver) Resolve(variantValue string) (string, bool, error) {
	if variantValue == "" {
		if d.DefaultRef != "" {
			return d.DefaultRef, true, nil
		}
		return "", false, fmt.Errorf("missing value for discriminator property '%s'", d.PropertyName)
	}

	// 1. Explicit mapping lookup
	if d.Mapping != nil {
		if target, ok := d.Mapping[variantValue]; ok {
			return SanitizeDiscriminatorTarget(target), false, nil
		}
		for k, target := range d.Mapping {
			if strings.EqualFold(k, variantValue) {
				return SanitizeDiscriminatorTarget(target), false, nil
			}
		}
	}

	// 2. Implicit component schema name match
	if strings.Contains(variantValue, "/") {
		return variantValue, false, nil
	}

	// 3. Fallback to designated default schema (Section 6.293)
	if d.DefaultRef != "" {
		return d.DefaultRef, true, nil
	}

	return "", false, fmt.Errorf("unknown discriminator variant '%s' for property '%s'", variantValue, d.PropertyName)
}
