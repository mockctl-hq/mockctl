package generator

import (
	"strings"

	"github.com/mockctl-hq/mockctl/internal/spec"
)

type schemaFlags struct {
	deprecated       []string
	readOnlyProps    map[string]bool
	writeOnlyProps   map[string]bool
	nonNull          map[string]bool
	constProps       map[string]any
	contentEnc       map[string]string
	contentMedia     map[string]string
	contentSchemas   map[string]spec.SchemaValidator
	prefixItems      map[string][]spec.PrefixItem
	conditional      *spec.ConditionalSchema
	unevaluatedProps *bool
	unevaluatedItems *bool
	patternProps     map[string]*spec.NormalizedSchema
	declaredProps    map[string]bool
	contains         map[string]*spec.ContainsConstraint
	discProp         string
	discMapping      map[string]string
	discVariants     []string
	discSchemas      map[string]spec.SchemaValidator
	uniqueFields     []string
}

func extractSchemaFlags(norm *spec.NormalizedSchema) schemaFlags {
	flags := schemaFlags{
		readOnlyProps:  make(map[string]bool),
		writeOnlyProps: make(map[string]bool),
		nonNull:        make(map[string]bool),
		constProps:     make(map[string]any),
		contentEnc:     make(map[string]string),
		contentMedia:   make(map[string]string),
		contentSchemas: make(map[string]spec.SchemaValidator),
		prefixItems:    make(map[string][]spec.PrefixItem),
		patternProps:   make(map[string]*spec.NormalizedSchema),
		declaredProps:  make(map[string]bool),
		contains:       make(map[string]*spec.ContainsConstraint),
	}
	if norm == nil {
		return flags
	}
	if norm.DiscriminatorProperty != "" {
		flags.discProp = norm.DiscriminatorProperty
		flags.discMapping = norm.DiscriminatorMapping
		flags.discVariants = norm.DiscriminatorVariants
		flags.discSchemas = norm.DiscriminatorSchemas
		if norm.DiscriminatorFallback != "" {
			if flags.discMapping == nil {
				flags.discMapping = make(map[string]string)
			}
			if _, exists := flags.discMapping["*"]; !exists {
				flags.discMapping["*"] = norm.DiscriminatorFallback
			}
		}
	}
	flags.conditional = norm.Conditional
	flags.unevaluatedProps = norm.UnevaluatedProperties
	flags.unevaluatedItems = norm.UnevaluatedItems
	if len(norm.PatternProperties) > 0 {
		flags.patternProps = norm.PatternProperties
	}
	collectSubSchemaFlags := func(sub *spec.NormalizedSchema) {
		if sub == nil {
			return
		}
		for name, p := range sub.Properties {
			flags.declaredProps[name] = true
			if p.Deprecated {
				flags.deprecated = append(flags.deprecated, name)
			}
			if p.ReadOnly {
				flags.readOnlyProps[name] = true
			}
			if p.WriteOnly {
				flags.writeOnlyProps[name] = true
			}
			if p.Unique {
				flags.uniqueFields = append(flags.uniqueFields, name)
			}
			if !p.Nullable && p.Type != "" && !strings.Contains(p.Type, "null") {
				flags.nonNull[name] = true
			}
			if p.Const != nil {
				flags.constProps[name] = p.Const
			}
			if p.ContentEncoding != "" {
				flags.contentEnc[name] = p.ContentEncoding
			}
			if p.ContentMediaType != "" {
				flags.contentMedia[name] = p.ContentMediaType
			}
			if p.ContentSchema != nil {
				flags.contentSchemas[name] = p.ContentSchema
			}
			if len(p.PrefixItems) > 0 {
				flags.prefixItems[name] = p.PrefixItems
			}
			if p.Contains != nil {
				flags.contains[name] = p.Contains
			}
		}
	}
	collectSubSchemaFlags(norm)
	for _, sub := range norm.AllOf {
		collectSubSchemaFlags(sub)
	}
	for _, sub := range norm.OneOf {
		collectSubSchemaFlags(sub)
	}
	for _, sub := range norm.AnyOf {
		collectSubSchemaFlags(sub)
	}
	collectNestedDeprecatedAndReadOnly(norm, &flags, make(map[*spec.NormalizedSchema]bool), 0)
	return flags
}

func collectNestedDeprecatedAndReadOnly(s *spec.NormalizedSchema, flags *schemaFlags, seen map[*spec.NormalizedSchema]bool, depth int) {
	if s == nil || depth > 6 || seen[s] {
		return
	}
	seen[s] = true
	if depth > 0 {
		for name, p := range s.Properties {
			if p == nil {
				continue
			}
			if p.Deprecated {
				flags.deprecated = append(flags.deprecated, name)
			}
			if p.ReadOnly && !flags.declaredProps[name] {
				flags.readOnlyProps[name] = true
			}
		}
	}
	for _, p := range s.Properties {
		collectNestedDeprecatedAndReadOnly(p, flags, seen, depth+1)
	}
	collectNestedDeprecatedAndReadOnly(s.Items, flags, seen, depth+1)
	for _, g := range [][]*spec.NormalizedSchema{s.AllOf, s.OneOf, s.AnyOf} {
		for _, sub := range g {
			collectNestedDeprecatedAndReadOnly(sub, flags, seen, depth+1)
		}
	}
}

func resolvePrimaryKeyType(norm *spec.NormalizedSchema, pkField string, pathTypes map[string]string) string {
	if norm != nil {
		target := pkField
		if target == "" {
			target = "id"
		}
		if p, ok := norm.Properties[target]; ok && p != nil && p.Type != "" {
			return p.Type
		}
		for _, sub := range norm.AllOf {
			if p, ok := sub.Properties[target]; ok && p != nil && p.Type != "" {
				return p.Type
			}
		}
	}
	if pkField != "" {
		if t, ok := pathTypes[pkField]; ok {
			return t
		}
	}
	for _, t := range pathTypes {
		if t != "" {
			return t
		}
	}
	return ""
}
