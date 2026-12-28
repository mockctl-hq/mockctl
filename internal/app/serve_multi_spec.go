package app

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

// scanSpecDirectory recursively searches a directory for all .yaml, .yml, and .json files that represent OpenAPI specs.
func scanSpecDirectory(dir string) ([]string, error) {
	var candidates []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := d.Name()
		if path != dir && strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		if ext == ".yaml" || ext == ".yml" || ext == ".json" {
			candidates = append(candidates, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(candidates)
	return candidates, nil
}

// loadDirectory scans and unifies multiple OpenAPI specifications in a directory.
func (l *SpecLoader) loadDirectory(ctx context.Context, dir string) (*LoadedSpec, error) {
	candidates, err := scanSpecDirectory(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to scan directory: %w", err)
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no OpenAPI candidate found in directory: %s", dir)
	}
	return l.loadSpecFiles(ctx, dir, dir, candidates)
}

// loadSpecFiles unifies an explicit list of specification files into one server
// definition. It is shared by directory discovery and glob expansion.
func (l *SpecLoader) loadSpecFiles(ctx context.Context, label, baseDir string, candidates []string) (*LoadedSpec, error) {
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no OpenAPI candidate found: %s", label)
	}

	// If only 1 file is found and matches standard candidate names, load normally
	if len(candidates) == 1 {
		return l.loadSingleFile(ctx, candidates[0])
	}

	type parsedItem struct {
		serviceName string
		filePath    string
		loaded      *LoadedSpec
		basePath    string
	}

	var items []parsedItem
	multiSpecs := make(map[string][]byte)
	basePaths := make(map[string]int)

	for _, cPath := range candidates {
		base := filepath.Base(cPath)
		ext := filepath.Ext(base)
		svcName := strings.TrimSuffix(base, ext)

		loaded, err := l.loadSingleFile(ctx, cPath)
		if err != nil {
			// Skip files that fail OpenAPI parsing (e.g. non-OpenAPI json/yaml)
			continue
		}

		bp := strings.TrimRight(loaded.BasePath, "/")
		basePaths[bp]++
		multiSpecs[svcName] = loaded.RawData
		items = append(items, parsedItem{
			serviceName: svcName,
			filePath:    cPath,
			loaded:      loaded,
			basePath:    bp,
		})
	}

	if len(items) == 0 {
		return nil, fmt.Errorf("no valid OpenAPI specifications found in input: %s", label)
	}
	if len(items) == 1 {
		return items[0].loaded, nil
	}

	// Collision Defense: Check if base paths collide or are root "/"
	hasCollision := false
	for bp, count := range basePaths {
		if bp == "" || bp == "/" || count > 1 {
			hasCollision = true
			break
		}
	}

	var combinedRoutes []spec.RouteDef
	combinedWebhooks := make(map[string]spec.SchemaValidator)
	var allDependencies []string
	unifiedDoc := &openapi3.Swagger{
		OpenAPI: "3.0.3",
		Info: &openapi3.Info{
			Title:   "Unified Microservices Gateway",
			Version: "1.0.0",
		},
		Paths: make(openapi3.Paths),
	}

	for _, item := range items {
		if item.loaded.CanonicalPath != "" {
			allDependencies = append(allDependencies, item.loaded.CanonicalPath)
		}
		allDependencies = append(allDependencies, item.loaded.Dependencies...)
		if item.loaded != nil && item.loaded.Model != nil {
			for k, v := range item.loaded.Model.Webhooks {
				combinedWebhooks[k] = v
			}
		}
		for _, r := range item.loaded.Model.Routes {
			rCopy := r
			rCopy.ServiceName = item.serviceName

			if hasCollision {
				cleanPath := strings.TrimPrefix(rCopy.Path, "/")
				rCopy.Path = "/" + item.serviceName + "/" + cleanPath
			}
			combinedRoutes = append(combinedRoutes, rCopy)
		}
	}

	unifiedModel := &spec.SpecModel{
		Title:    "Unified Microservices Gateway",
		Version:  "1.0.0",
		Routes:   combinedRoutes,
		Webhooks: combinedWebhooks,
	}

	summaryBytes := []byte("openapi: 3.0.3\ninfo:\n  title: Unified Microservices Gateway\n  version: 1.0.0\n")

	return &LoadedSpec{
		RawData:       summaryBytes,
		CanonicalPath: baseDir,
		BaseDir:       baseDir,
		Doc:           unifiedDoc,
		Model:         unifiedModel,
		BasePath:      "",
		Dependencies:  allDependencies,
		MultiSpecs:    multiSpecs,
	}, nil
}
