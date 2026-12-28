package runtime

import "testing"

// BenchmarkEvaluateMacros measures template-macro evaluation on the
// per-engine macro state (PKS-029 §5.2 hot path).
func BenchmarkEvaluateMacros(b *testing.B) {
	state := NewMacroState()
	state.Seed(42)
	payload := map[string]any{
		"id":        "{{uuid}}",
		"name":      "order-{{math.randomInt 1 1000}}",
		"createdAt": "{{isoTimestamp}}",
		"nested":    map[string]any{"slug": "{{string.slugify \"Hello World\"}}"},
	}
	reqData := map[string]any{"user": "alice"}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = EvaluateMacrosWithState(state, payload, reqData)
	}
}

// BenchmarkDispatchMacro measures single-expression dispatch.
func BenchmarkDispatchMacro(b *testing.B) {
	state := NewMacroState()
	state.Seed(42)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = dispatchMacroState(state, "math.randomInt", []any{1, 100000}, nil)
	}
}
