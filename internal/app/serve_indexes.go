package app

import (
	"fmt"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/mockctl-hq/mockctl/internal/storage"
)

// RegisterDocIndexes discovers x-index and x-indexed vendor extensions across schemas and registers them.
func RegisterDocIndexes(store *storage.MemoryStateStore, doc *openapi3.Swagger) {
	if store == nil || doc == nil {
		return
	}

	// 1. Scan Components.Schemas
	if doc.Components.Schemas != nil {
		for schemaName, schemaRef := range doc.Components.Schemas {
			if schemaRef == nil || schemaRef.Value == nil {
				continue
			}
			registerSchemaIndexes(store, strings.ToLower(schemaName), schemaRef.Value)
		}
	}

	// 2. Scan Paths
	if doc.Paths != nil {
		for path, pathItem := range doc.Paths {
			if pathItem == nil {
				continue
			}
			coll := strings.Trim(path, "/")
			for _, op := range pathItem.Operations() {
				if op == nil {
					continue
				}
				if op.RequestBody != nil && op.RequestBody.Value != nil {
					for _, media := range op.RequestBody.Value.Content {
						if media != nil && media.Schema != nil && media.Schema.Value != nil {
							registerSchemaIndexes(store, coll, media.Schema.Value)
						}
					}
				}
				for _, resp := range op.Responses {
					if resp != nil && resp.Value != nil {
						for _, media := range resp.Value.Content {
							if media != nil && media.Schema != nil && media.Schema.Value != nil {
								s := media.Schema.Value
								if s.Items != nil && s.Items.Value != nil {
									s = s.Items.Value
								}
								registerSchemaIndexes(store, coll, s)
							}
						}
					}
				}
			}
		}
	}
}

func registerSchemaIndexes(store *storage.MemoryStateStore, baseName string, s *openapi3.Schema) {
	if s == nil {
		return
	}
	for propName, propRef := range s.Properties {
		if propRef == nil || propRef.Value == nil {
			continue
		}
		if isIndexedExtension(propRef.Value.Extensions) {
			store.RegisterIndex(baseName, propName)
			if !strings.HasSuffix(baseName, "s") {
				store.RegisterIndex(baseName+"s", propName)
			}
			if strings.HasSuffix(baseName, "y") {
				store.RegisterIndex(strings.TrimSuffix(baseName, "y")+"ies", propName)
			}
		}
	}
}

func isIndexedExtension(ext map[string]any) bool {
	if ext == nil {
		return false
	}
	for _, key := range []string{"x-index", "x-indexed"} {
		if val, ok := ext[key]; ok {
			if b, ok := val.(bool); ok && b {
				return true
			}
			s := strings.TrimSpace(strings.Trim(fmt.Sprint(val), "\""))
			if bs, ok := val.([]byte); ok {
				s = strings.TrimSpace(strings.Trim(string(bs), "\""))
			}
			if strings.EqualFold(s, "true") {
				return true
			}
		}
	}
	return false
}
