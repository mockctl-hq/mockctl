package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ghodss/yaml"
)

// bundleSpec scans a specification for relative file $ref references,
// records all file dependencies, inlines external schemas under components.schemas,
// and guards against circular references.
func bundleSpec(baseDir string, rawData []byte) ([]byte, []string, error) {
	var root map[string]any
	if err := yaml.Unmarshal(rawData, &root); err != nil {
		// Lenient fallback: unparsable input is returned as-is; the OpenAPI parser
		// will surface a proper error later.
		return rawData, nil, nil //nolint:nilerr // reason: lenient fallback — parser surfaces the real error later
	}

	visited := make(map[string]bool)
	var deps []string
	bundledSchemas := make(map[string]any)

	// Ensure components and schemas map exist
	components, ok := root["components"].(map[string]any)
	if !ok {
		components = make(map[string]any)
		root["components"] = components
	}
	schemas, ok := components["schemas"].(map[string]any)
	if !ok {
		schemas = make(map[string]any)
		components["schemas"] = schemas
	}

	var bundleErr error
	rewriteRefs(baseDir, root, baseDir, visited, &deps, schemas, bundledSchemas, &bundleErr)
	if bundleErr != nil {
		return nil, nil, bundleErr
	}

	out, err := yaml.Marshal(root)
	if err != nil {
		// Fall back to the original bytes when the in-memory document cannot be
		// re-serialized; callers still get a usable spec plus dependencies.
		return rawData, deps, nil //nolint:nilerr // reason: fall back to original bytes when re-serialization fails
	}
	return out, deps, nil
}

func sanitizeSchemaKey(relPath string) string {
	clean := filepath.ToSlash(filepath.Clean(relPath))
	clean = strings.TrimPrefix(clean, "./")
	clean = strings.ReplaceAll(clean, "/", "_")
	clean = strings.ReplaceAll(clean, ".", "_")
	return clean
}

func rewriteRefs(
	currentDir string,
	node any,
	baseDir string,
	visited map[string]bool,
	deps *[]string,
	schemas map[string]any,
	bundled map[string]any,
	bundleErr *error,
) {
	if *bundleErr != nil {
		return
	}
	switch val := node.(type) {
	case map[string]any:
		if refVal, ok := val["$ref"].(string); ok && !strings.HasPrefix(refVal, "#") {
			parts := strings.SplitN(refVal, "#", 2)
			fileRef := strings.TrimSpace(parts[0])
			if strings.HasPrefix(strings.ToLower(fileRef), "file://") {
				fileRef = fileRef[7:]
			} else if strings.HasPrefix(strings.ToLower(fileRef), "file:") {
				fileRef = fileRef[5:]
			}
			// Normalize Windows-style separators so refs authored on Windows
			// resolve on every platform (filepath.ToSlash equivalent).
			fileRef = strings.ReplaceAll(fileRef, `\`, "/")
			if fileRef != "" && !strings.HasPrefix(fileRef, "http://") && !strings.HasPrefix(fileRef, "https://") {
				targetPath := fileRef
				if !filepath.IsAbs(fileRef) {
					targetPath = filepath.Join(currentDir, fileRef)
				}
				resolved, err := ResolveFilePathCaseInsensitive(targetPath)
				if err != nil && strings.Contains(err.Error(), "ambiguous") {
					*bundleErr = err
					return
				}
				if err == nil {
					if symResolved, sErr := filepath.EvalSymlinks(resolved); sErr == nil {
						resolved = symResolved
					}
					if filepath.Base(resolved) != filepath.Base(targetPath) {
						_, _ = fmt.Fprintf(os.Stderr, "⚠️  [Case Mismatch] Referenced '$ref: %s' but file on disk is '%s'.\n    Resolved case-insensitively for Linux compatibility. Please normalize file casing.\n", fileRef, filepath.Base(resolved))
					}
					cleanSlash := filepath.ToSlash(filepath.Clean(resolved))
					relFromBase := cleanSlash
					if rel, rErr := filepath.Rel(baseDir, resolved); rErr == nil {
						relFromBase = rel
					}
					key := sanitizeSchemaKey(relFromBase)

					if !visited[cleanSlash] {
						visited[cleanSlash] = true
						*deps = append(*deps, cleanSlash)

						data, err := os.ReadFile(resolved) // #nosec G304 -- reads user-supplied OpenAPI $ref paths
						if err == nil {
							var childNode any
							if err := yaml.Unmarshal(data, &childNode); err == nil {
								bundled[cleanSlash] = childNode
								schemas[key] = childNode
								rewriteRefs(filepath.Dir(resolved), childNode, baseDir, visited, deps, schemas, bundled, bundleErr)
							}
						}
					}

					if len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
						frag := strings.TrimPrefix(strings.TrimSpace(parts[1]), "/")
						val["$ref"] = "#/components/schemas/" + key + "/" + frag
					} else {
						val["$ref"] = "#/components/schemas/" + key
					}
				}
			}
		}

		for _, v := range val {
			rewriteRefs(currentDir, v, baseDir, visited, deps, schemas, bundled, bundleErr)
		}

	case []any:
		for _, item := range val {
			rewriteRefs(currentDir, item, baseDir, visited, deps, schemas, bundled, bundleErr)
		}
	}
}
