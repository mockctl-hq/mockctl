package spec

import (
	"context"
	"testing"
)

const benchmarkSpec = `
openapi: 3.0.0
info:
  title: Benchmark API
  version: 1.0.0
servers:
  - url: /api/v1
paths:
  /users:
    get:
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  id:
                    type: string
                  name:
                    type: string
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                name:
                  type: string
      responses:
        '201':
          description: Created
  /orders:
    get:
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                type: array
                items:
                  type: object
`

// BenchmarkParseData measures the OpenAPI parsing hot path (PKS-029 §5.2).
func BenchmarkParseData(b *testing.B) {
	parser := NewOpenAPIParser()
	data := []byte(benchmarkSpec)
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := parser.ParseData(ctx, data); err != nil {
			b.Fatal(err)
		}
	}
}
