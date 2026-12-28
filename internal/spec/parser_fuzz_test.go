package spec

import (
	"context"
	"testing"
)

// FuzzParseData fuzzes the OpenAPI parsing layer with mutated inputs
// (PKS-029 §5.3): malformed YAML/JSON must never panic the parser, only
// return an error.
func FuzzParseData(f *testing.F) {
	f.Add([]byte(benchmarkSpec))
	f.Add([]byte(""))
	f.Add([]byte("openapi: 3.0.0\ninfo:\n  title: T\n  version: '1'\npaths: {}\n"))
	f.Add([]byte("{not json"))
	f.Add([]byte("\x00\x01\x02binary\xff"))
	f.Add([]byte("openapi: [unclosed"))

	parser := NewOpenAPIParser()
	ctx := context.Background()
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<20 {
			return
		}
		_, _ = parser.ParseData(ctx, data)
	})
}
