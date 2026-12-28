package spec

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

func (v *kinSchemaValidator) validateMultipleOf(val any, s *openapi3.Schema) error {
	if s == nil || val == nil {
		return nil
	}
	if step, ok := v.multipleOf[s]; ok && step > 0 {
		var f float64
		switch n := val.(type) {
		case float64:
			f = n
		case json.Number:
			parsed, _ := n.Float64()
			f = parsed
		}
		scale := 1.0
		stepStr := strconv.FormatFloat(step, 'f', -1, 64)
		if dot := strings.IndexByte(stepStr, '.'); dot != -1 {
			scale = math.Pow10(len(stepStr) - dot - 1)
		}
		scaledVal := f * scale
		scaledStep := step * scale
		rounded := math.Round(scaledVal / scaledStep)
		diff := math.Abs(scaledVal - (rounded * scaledStep))
		if diff >= 1e-9 && math.Abs(diff-scaledStep) >= 1e-9 {
			return fmt.Errorf("number %v is not a valid multiple of %v", f, step)
		}
	}
	if err := v.walkMultipleOfChildren(val, s); err != nil {
		return err
	}
	return validateCompositeBranches(val, s, v.validateMultipleOf)
}
