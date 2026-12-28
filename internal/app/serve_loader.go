package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi2"
	"github.com/getkin/kin-openapi/openapi2conv"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/ghodss/yaml"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

const maxSpecFileSize = 50 * 1024 * 1024 // 50MB

// CandidateSpecNames lists the spec filenames auto-discovered when no path is given.
var CandidateSpecNames = []string{
	"openapi.yaml", "openapi.yml", "openapi.json",
	"api.yaml", "api.yml", "api.json",
	"swagger.yaml", "swagger.yml", "swagger.json",
}

// LoadedSpec is a fully loaded and parsed OpenAPI specification.
type LoadedSpec struct {
	RawData       []byte
	CanonicalPath string
	BaseDir       string
	Doc           *openapi3.Swagger
	Model         *spec.SpecModel
	BasePath      string
	ServerURL     string
	Dependencies  []string
	IsRemote      bool
	IsStdin       bool
	MultiSpecs    map[string][]byte
}

// SpecLoader loads OpenAPI specifications from files, URLs, or stdin.
type SpecLoader struct {
	HTTPClient       *http.Client
	InsecureTLS      bool
	CACertFile       string
	ServerVars       map[string]string
	ServerIndex      int
	ServerIndexSet   bool
	BasePathOverride string
	Strict           bool
	Stdin            io.Reader
	ExtraPaths       []string // Additional local spec paths supplied as positional args
}

// NewSpecLoader creates a SpecLoader with default settings.
func NewSpecLoader() *SpecLoader {
	return &SpecLoader{
		ServerVars: make(map[string]string),
	}
}

func (l *SpecLoader) ResolveSpecPath(ctx context.Context, path string) (string, error) {
	clean := strings.TrimSpace(path)
	if clean == "" || clean == "." {
		for _, candidate := range CandidateSpecNames {
			if _, err := os.Stat(candidate); err == nil {
				return candidate, nil
			}
		}
		return "", errors.New("no OpenAPI specification found: please specify a file path (e.g. 'mockctl serve <path-to-spec>')")
	}

	if clean == "-" || strings.HasPrefix(clean, "http://") || strings.HasPrefix(clean, "https://") {
		return clean, nil
	}

	info, err := os.Stat(clean)
	if err == nil && info.IsDir() {
		for _, candidate := range CandidateSpecNames {
			cp := filepath.Join(clean, candidate)
			if _, err := os.Stat(cp); err == nil {
				return cp, nil
			}
		}
		return "", fmt.Errorf("no OpenAPI candidate found in directory: %s", clean)
	}

	resolved, err := ResolveFilePathCaseInsensitive(clean)
	if err == nil {
		return resolved, nil
	}
	return clean, nil
}

// ResolveFilePathCaseInsensitive resolves a path whose casing may differ from the on-disk entry.
func ResolveFilePathCaseInsensitive(targetPath string) (string, error) {
	clean := filepath.Clean(targetPath)
	if _, err := os.Stat(clean); err == nil {
		return clean, nil
	}
	dir, base := filepath.Split(clean)
	if dir == "" {
		dir = "."
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return clean, err
	}
	var matches []string
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), base) {
			matches = append(matches, filepath.Join(dir, entry.Name()))
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return clean, fmt.Errorf("ambiguous case-insensitive file reference %q: matches [%s]", targetPath, strings.Join(matches, ", "))
	}
	return clean, os.ErrNotExist
}

func (l *SpecLoader) Load(ctx context.Context, rawPath string) (*LoadedSpec, error) {
	clean := strings.TrimSpace(rawPath)
	if clean == "" || clean == "." {
		for _, candidate := range CandidateSpecNames {
			if _, err := os.Stat(candidate); err == nil {
				return l.loadSingleFile(ctx, candidate)
			}
		}
		if cand, _ := scanSpecDirectory("."); len(cand) > 0 {
			if loaded, err := l.loadDirectory(ctx, "."); err == nil {
				return loaded, nil
			}
		}
		return nil, errors.New("no OpenAPI specification found: please specify a file path (e.g. 'mockctl serve <path-to-spec>')")
	}

	info, err := os.Stat(clean)
	if err == nil && info.IsDir() {
		return l.loadDirectory(ctx, clean)
	}

	// Glob patterns and multiple positional spec paths are unified the same way
	// as directory input.
	if !isRemoteOrStdin(clean) && (hasGlobMeta(clean) || len(l.ExtraPaths) > 0) {
		candidates, err := expandSpecInputs(append([]string{clean}, l.ExtraPaths...))
		if err != nil {
			return nil, err
		}
		if len(candidates) == 0 {
			return nil, fmt.Errorf("no OpenAPI specification found for input: %s", clean)
		}
		return l.loadSpecFiles(ctx, clean, filepath.Dir(candidates[0]), candidates)
	}

	path, err := l.ResolveSpecPath(ctx, rawPath)
	if err != nil {
		return nil, err
	}
	return l.loadSingleFile(ctx, path)
}

func hasGlobMeta(s string) bool { return strings.ContainsAny(s, "*?[") }

func isRemoteOrStdin(s string) bool {
	return s == "-" || strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// expandSpecInputs resolves a mix of file paths, directories, and glob patterns
// into a deduplicated, deterministically ordered list of specification files.
func expandSpecInputs(inputs []string) ([]string, error) {
	var candidates []string
	seen := make(map[string]bool)
	appendUnique := func(p string) {
		if !seen[p] {
			seen[p] = true
			candidates = append(candidates, p)
		}
	}
	appendDir := func(dir string) error {
		sub, err := scanSpecDirectory(dir)
		if err != nil {
			return err
		}
		for _, s := range sub {
			appendUnique(s)
		}
		return nil
	}

	for _, raw := range inputs {
		if hasGlobMeta(raw) {
			matches, err := filepath.Glob(raw)
			if err != nil {
				return nil, fmt.Errorf("invalid glob pattern %q: %w", raw, err)
			}
			if len(matches) == 0 {
				return nil, fmt.Errorf("no files matched glob pattern: %q", raw)
			}
			for _, m := range matches {
				info, statErr := os.Stat(m)
				if statErr != nil {
					continue
				}
				if info.IsDir() {
					if err := appendDir(m); err != nil {
						return nil, err
					}
					continue
				}
				appendUnique(m)
			}
			continue
		}

		info, err := os.Stat(raw)
		if err != nil {
			return nil, fmt.Errorf("failed to access spec path %q: %w", raw, err)
		}
		if info.IsDir() {
			if err := appendDir(raw); err != nil {
				return nil, err
			}
			continue
		}
		appendUnique(raw)
	}
	sort.Strings(candidates)
	return candidates, nil
}

func (l *SpecLoader) loadSingleFile(ctx context.Context, path string) (*LoadedSpec, error) {
	var rawData []byte
	var canonicalPath, baseDir string
	var isRemote, isStdin bool

	if path == "-" {
		stdinReader := l.Stdin
		if stdinReader == nil {
			stdinReader = os.Stdin
		}
		data, err := io.ReadAll(io.LimitReader(stdinReader, maxSpecFileSize))
		if err != nil {
			return nil, fmt.Errorf("failed to read stdin spec: %w", err)
		}
		rawData, canonicalPath, baseDir, isStdin = data, "stdin", ".", true
	} else if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		data, err := fetchRemoteSpec(ctx, path, l.HTTPClient, l.InsecureTLS, l.CACertFile)
		if err != nil {
			return nil, err
		}
		rawData, canonicalPath, baseDir, isRemote = data, path, ".", true
	} else {
		resolved, err := ResolveFilePathCaseInsensitive(path)
		if err != nil {
			return nil, fmt.Errorf("failed to locate spec file: %w", err)
		}
		canonical, err := filepath.EvalSymlinks(resolved)
		if err != nil {
			canonical = resolved
		}
		absPath, err := filepath.Abs(canonical)
		if err != nil {
			absPath = canonical
		}
		data, err := os.ReadFile(absPath) // #nosec G304 -- reads user-supplied OpenAPI spec paths
		if err != nil {
			return nil, fmt.Errorf("failed to read spec file: %w", err)
		}
		rawData, canonicalPath, baseDir = data, absPath, filepath.Dir(absPath)
	}

	doc, dependencies, swagger2BP, err := l.parseSpec(rawData, canonicalPath, baseDir, isRemote || isStdin)
	if err != nil {
		return nil, err
	}

	origServerURL := ""
	if doc != nil && len(doc.Servers) > 0 {
		if sel := SelectSpecServer(doc.Servers, l.ServerIndex, l.ServerIndexSet); sel != nil {
			origServerURL = sel.URL
		}
	}
	basePath := l.resolveBasePath(doc, swagger2BP)
	if doc != nil {
		if len(doc.Servers) > 0 {
			doc.Servers[0].URL = basePath
		} else if basePath != "" {
			doc.Servers = append(doc.Servers, &openapi3.Server{URL: basePath})
		}
	}
	parser := spec.NewOpenAPIParser()
	model, err := parser.ParseDoc(ctx, doc)
	if err != nil {
		return nil, WrapExitCode(ExitSpecSyntaxError, fmt.Errorf("failed to extract route model: %w", err))
	}
	if len(model.Webhooks) == 0 && len(rawData) > 0 {
		model.Webhooks = spec.ExtractWebhooksFromBytes(rawData)
	}

	return &LoadedSpec{
		RawData: rawData, CanonicalPath: canonicalPath, BaseDir: baseDir,
		Doc: doc, Model: model, BasePath: basePath, ServerURL: origServerURL,
		Dependencies: dependencies, IsRemote: isRemote, IsStdin: isStdin,
	}, nil
}

func (l *SpecLoader) parseSpec(data []byte, canonPath string, baseDir string, memoryOnly bool) (*openapi3.Swagger, []string, string, error) {
	bundledData, deps, bErr := bundleSpec(baseDir, data)
	if bErr != nil {
		return nil, nil, "", bErr
	}
	if bytes.Contains(bundledData, []byte("swagger:")) || bytes.Contains(bundledData, []byte(`"swagger":`)) {
		var v2 openapi2.Swagger
		if err := yaml.Unmarshal(bundledData, &v2); err == nil && (v2.BasePath != "" || v2.Host != "" || len(v2.Paths) > 0) {
			doc3, err := openapi2conv.ToV3Swagger(&v2)
			if err == nil {
				return doc3, deps, v2.BasePath, nil
			}
		}
	}

	bundledData = spec.PreprocessOpenAPI(bundledData)

	loader := openapi3.NewSwaggerLoader()
	loader.IsExternalRefsAllowed = false

	doc, err := loader.LoadSwaggerFromData(bundledData)
	if err != nil {
		return nil, nil, "", WrapExitCode(ExitSpecSyntaxError, fmt.Errorf("failed to parse openapi specification: %w", err))
	}
	return doc, deps, "", nil
}

// SelectSpecServer resolves the effective OpenAPI server respecting explicit --server-index and localhost preference.
func SelectSpecServer(servers []*openapi3.Server, index int, explicit bool) *openapi3.Server {
	if len(servers) == 0 {
		return nil
	}
	if (explicit || index > 0) && index >= 0 && index < len(servers) {
		return servers[index]
	}
	for _, s := range servers {
		if strings.Contains(s.URL, "localhost") || strings.Contains(s.URL, "127.0.0.1") {
			return s
		}
	}
	return servers[0]
}

func (l *SpecLoader) resolveBasePath(doc *openapi3.Swagger, swagger2BP string) string {
	if l.BasePathOverride != "" {
		return ExtractURLPath(l.BasePathOverride)
	}
	if swagger2BP != "" {
		return ExtractURLPath(swagger2BP)
	}
	if doc == nil || len(doc.Servers) == 0 {
		return ""
	}
	selected := SelectSpecServer(doc.Servers, l.ServerIndex, l.ServerIndexSet)
	return ExtractURLPath(SubstituteServerVars(selected.URL, selected.Variables, l.ServerVars))
}
