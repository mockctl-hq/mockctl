package spec

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/dlclark/regexp2"
	"github.com/getkin/kin-openapi/openapi3"
)

// kinSchemaValidator validates JSON request bodies against an openapi3.Schema
// while keeping kin-openapi types strictly encapsulated inside internal/spec.
// Registries keep custom constraints for schema nodes whose raw keyword had to be
// cleared so kin-openapi would not evaluate it. Multiple validators can be built
// from the same shared schema tree, so the constraint must survive the first pass.
var (
	ecmaPatternRegistry sync.Map // map[*openapi3.Schema]*regexp2.Regexp
	multipleOfRegistry  sync.Map // map[*openapi3.Schema]float64
)

type kinSchemaValidator struct {
	schema            *openapi3.Schema
	required          bool
	ecmaPatterns      map[*openapi3.Schema]*regexp2.Regexp
	multipleOf        map[*openapi3.Schema]float64
	strictPatternObjs map[*openapi3.Schema][]patternRule
}

type patternRule struct {
	rx  *regexp.Regexp
	val SchemaValidator
}

func newKinSchemaValidator(schema *openapi3.Schema, required bool) SchemaValidator {
	registerKinStringFormats()
	kv := &kinSchemaValidator{
		schema:            schema,
		required:          required,
		ecmaPatterns:      make(map[*openapi3.Schema]*regexp2.Regexp),
		multipleOf:        make(map[*openapi3.Schema]float64),
		strictPatternObjs: make(map[*openapi3.Schema][]patternRule),
	}
	kv.extractCustomConstraints(schema)
	return kv
}

func (v *kinSchemaValidator) extractCustomConstraints(s *openapi3.Schema) {
	visited := make(map[*openapi3.Schema]bool)
	v.walkCustomConstraints(s, visited, 0)
}

func (v *kinSchemaValidator) walkCustomConstraints(s *openapi3.Schema, visited map[*openapi3.Schema]bool, depth int) {
	if s == nil || visited[s] || depth > 20 {
		return
	}
	visited[s] = true
	if s.Pattern != "" {
		if _, err := regexp.Compile(s.Pattern); err != nil {
			if rx2, err2 := regexp2.Compile(s.Pattern, regexp2.None); err2 == nil {
				ecmaPatternRegistry.Store(s, rx2)
				v.ecmaPatterns[s] = rx2
				_, _ = fmt.Fprintf(os.Stderr, "⚠️  [ECMA-262 Regex Fallback] Using regexp2 engine for pattern %q\n", s.Pattern)
				s.Pattern = ""
			} else {
				_, _ = fmt.Fprintf(os.Stderr, "⚠️  [Regex Fallback Warning] Invalid schema pattern %q skipped: %v\n", s.Pattern, err2)
				s.Pattern = ""
			}
		}
	} else if cached, ok := ecmaPatternRegistry.Load(s); ok {
		if rx2, ok := cached.(*regexp2.Regexp); ok && rx2 != nil {
			v.ecmaPatterns[s] = rx2
		}
	}
	if s.MultipleOf != nil && *s.MultipleOf > 0 {
		multipleOfRegistry.Store(s, *s.MultipleOf)
		v.multipleOf[s] = *s.MultipleOf
		s.MultipleOf = nil // prevent kin-openapi binary float modulo bug (RFC 6.208)
	} else if cached, ok := multipleOfRegistry.Load(s); ok {
		if step, ok := cached.(float64); ok {
			v.multipleOf[s] = step
		}
	}
	v.recordPatternObject(s)
	for _, prop := range s.Properties {
		if prop != nil && prop.Value != nil {
			v.walkCustomConstraints(prop.Value, visited, depth+1)
		}
	}
	if s.Items != nil && s.Items.Value != nil {
		v.walkCustomConstraints(s.Items.Value, visited, depth+1)
	}
	for _, allOf := range s.AllOf {
		if allOf != nil && allOf.Value != nil {
			v.walkCustomConstraints(allOf.Value, visited, depth+1)
		}
	}
	for _, anyOf := range s.AnyOf {
		if anyOf != nil && anyOf.Value != nil {
			v.walkCustomConstraints(anyOf.Value, visited, depth+1)
		}
	}
	for _, oneOf := range s.OneOf {
		if oneOf != nil && oneOf.Value != nil {
			v.walkCustomConstraints(oneOf.Value, visited, depth+1)
		}
	}
}

func (v *kinSchemaValidator) ValidateJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if len(trimmed) == 0 {
		if v.required {
			return errors.New("request body is required")
		}
		return nil
	}

	if v.schema == nil {
		return nil
	}

	var val any
	if err := json.Unmarshal([]byte(trimmed), &val); err != nil {
		return fmt.Errorf("malformed JSON body: %w", err)
	}

	var exactVal any
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&exactVal); err != nil {
		exactVal = val
	}

	if err := v.schema.VisitJSON(val); err != nil {
		return fmt.Errorf("schema validation failed: %w", err)
	}

	if err := validateIntegerBounds(exactVal, v.schema); err != nil {
		return fmt.Errorf("schema validation failed: %w", err)
	}

	if err := v.validateECMAPatterns(val, v.schema); err != nil {
		return fmt.Errorf("schema validation failed: %w", err)
	}

	if err := v.validateMultipleOf(exactVal, v.schema); err != nil {
		return fmt.Errorf("schema validation failed: %w", err)
	}

	if err := v.validateStrictPatternObjects(val, v.schema); err != nil {
		return fmt.Errorf("schema validation failed: %w", err)
	}

	return nil
}

func validateCompositeBranches(val any, s *openapi3.Schema, fn func(any, *openapi3.Schema) error) error {
	for _, sub := range s.AllOf {
		if sub != nil && sub.Value != nil {
			if err := fn(val, sub.Value); err != nil {
				return err
			}
		}
	}
	for _, group := range [][]*openapi3.SchemaRef{s.AnyOf, s.OneOf} {
		if len(group) == 0 {
			continue
		}
		var firstErr error
		matchedValid := false
		visitVal := normalizeForKinVisit(val)
		for _, sub := range group {
			if sub != nil && sub.Value != nil {
				if sub.Value.VisitJSON(visitVal) == nil {
					if err := fn(val, sub.Value); err == nil {
						matchedValid = true
						break
					} else if firstErr == nil {
						firstErr = err
					}
				}
			}
		}
		if !matchedValid && firstErr != nil {
			return firstErr
		}
	}
	if m, ok := val.(map[string]any); ok && len(s.Properties) > 0 {
		for propName, propRef := range s.Properties {
			if propVal, exists := m[propName]; exists && propRef != nil && propRef.Value != nil {
				if err := fn(propVal, propRef.Value); err != nil {
					return fmt.Errorf("property '%s': %w", propName, err)
				}
			}
		}
	} else if arr, ok := val.([]any); ok && s.Items != nil && s.Items.Value != nil {
		for i, item := range arr {
			if err := fn(item, s.Items.Value); err != nil {
				return fmt.Errorf("item [%d]: %w", i, err)
			}
		}
	}
	return nil
}

func normalizeForKinVisit(val any) any {
	switch v := val.(type) {
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return f
		}
		return v
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			out[k] = normalizeForKinVisit(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = normalizeForKinVisit(item)
		}
		return out
	default:
		return val
	}
}
