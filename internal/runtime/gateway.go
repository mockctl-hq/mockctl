package runtime

import (
	"context"
	"net/http"
	"strings"
	"sync"
)

// ProjectManager defines the downward dependency for the Admin API to invoke the App Core.
type ProjectManager interface {
	CreateProject(ctx context.Context, name string, fileStream []byte) error
	ListProjects(ctx context.Context) (map[string]map[string]any, error)
	DeleteProject(ctx context.Context, name string) error

	AddEndpoint(ctx context.Context, projectName string, endpointJSON []byte) error
	SetOverrides(ctx context.Context, projectName string, overridesJSON []byte) error
	ResetState(ctx context.Context, projectName string) error
	UpdateChaos(ctx context.Context, projectName string, errorRate int, latencyMs int) error
}

// ProjectGateway handles dynamic routing to multiple projects and headless execution.
type ProjectGateway struct {
	mu                sync.RWMutex
	engines           map[string]*RuntimeEngine
	strictValidation  bool
	validateMutations bool
	lenientBasePath   bool
	defaultEngine     *RuntimeEngine
	defaultProject    string
	basePath          string
	managementHandler http.Handler
	// oauthMirrorHandler serves spec-defined OAuth mirror paths as mock
	// surface (EDL-062) — no admin guard. Falls back to managementHandler
	// when unset (legacy/manual wiring).
	oauthMirrorHandler http.Handler
	fallbackHandler    http.Handler
	oauthMirrorPaths   map[string]bool
}

// NewProjectGateway initializes an empty project gateway router.
func NewProjectGateway() *ProjectGateway {
	return &ProjectGateway{
		engines:          make(map[string]*RuntimeEngine),
		strictValidation: true,
	}
}

// SetEngine mounts a runtime engine under the project's route prefix (/{projectName}/*).
func (g *ProjectGateway) SetEngine(projectName string, engine *RuntimeEngine) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if engine != nil {
		engine.SetStrictValidation(g.strictValidation)
		engine.SetValidateMutations(g.validateMutations)
	}
	g.engines[projectName] = engine
}

// SetDefaultEngine registers a fallback engine for headless single-spec routing
// directly at the root URL (e.g. GET /users instead of GET /{projectName}/users).
func (g *ProjectGateway) SetDefaultEngine(projectName string, engine *RuntimeEngine, basePath string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.defaultProject = projectName
	g.defaultEngine = engine
	if engine != nil {
		engine.SetStrictValidation(g.strictValidation)
		engine.SetValidateMutations(g.validateMutations)
	}

	if basePath != "" {
		if !strings.HasPrefix(basePath, "/") {
			basePath = "/" + basePath
		}
		basePath = strings.TrimSuffix(basePath, "/")
	}
	g.basePath = basePath
}

// DefaultEngine returns the active default root engine, if any.
func (g *ProjectGateway) DefaultEngine() *RuntimeEngine {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.defaultEngine
}

// BasePath returns the configured base path for the default engine.
func (g *ProjectGateway) BasePath() string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.basePath
}

// SetOAuthMirrorHandler registers the handler for spec-defined OAuth
// mirror paths. These are mock surface (EDL-062): the gateway routes them
// here without any admin guard, unlike the management handler.
func (g *ProjectGateway) SetOAuthMirrorHandler(handler http.Handler) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.oauthMirrorHandler = handler
}

// SetManagementHandler registers a handler for /__mockctl/* management requests.
func (g *ProjectGateway) SetManagementHandler(handler http.Handler) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.managementHandler = handler
}

// SetFallbackHandler registers a fallback handler (e.g. static assets or reverse proxy)
// invoked when no project or mock engine route matches the incoming request.
func (g *ProjectGateway) SetFallbackHandler(handler http.Handler) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fallbackHandler = handler
}

// FallbackHandler returns the configured fallback handler, if any.
func (g *ProjectGateway) FallbackHandler() http.Handler {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.fallbackHandler
}

// RemoveEngine removes a project engine from the gateway.
func (g *ProjectGateway) RemoveEngine(projectName string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.engines, projectName)
}

// GetEngine returns the engine associated with the project name.
func (g *ProjectGateway) GetEngine(projectName string) *RuntimeEngine {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.engines[projectName]
}

// ListEngines returns a shallow copy of all registered project engines.
func (g *ProjectGateway) ListEngines() map[string]*RuntimeEngine {
	g.mu.RLock()
	defer g.mu.RUnlock()

	copyEngines := make(map[string]*RuntimeEngine, len(g.engines))
	for k, v := range g.engines {
		copyEngines[k] = v
	}
	return copyEngines
}

// SetOAuthMirrorPaths registers spec-defined OAuth2 token/introspection paths routed to ManagementHandler.
func (g *ProjectGateway) SetOAuthMirrorPaths(paths []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	m := make(map[string]bool, len(paths))
	for _, p := range paths {
		if p != "" {
			m[p] = true
		}
	}
	g.oauthMirrorPaths = m
}

func (g *ProjectGateway) isOAuthMirrorPath(path string) bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.oauthMirrorPaths[path]
}

// ServeHTTP delegates the request to the appropriate project's engine,
// handles server-wide capability probes (OPTIONS *), dispatches management routes,
// and falls back to the default engine for single-spec headless execution.
func (g *ProjectGateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.URL.Path, ";") || strings.Contains(r.URL.Path, ".") {
		normalizeMatrixAndLabelPath(r)
	}
	// 1. Server-wide capability probe (RFC 9110 Section 9.3.7)
	if r.RequestURI == "*" && r.Method == http.MethodOptions {
		w.Header().Set("Allow", "GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// 2. Admin / Management Namespace dispatch (/__mockctl/* only, EDL-061:
	// bare probe aliases no longer capture user-spec routes).
	if r.URL.Path == "/__mockctl" || strings.HasPrefix(r.URL.Path, "/__mockctl/") {
		g.mu.RLock()
		mgmt := g.managementHandler
		g.mu.RUnlock()
		if mgmt != nil {
			mgmt.ServeHTTP(w, r)
			return
		}
	}

	// 2b. Spec-defined OAuth mirror paths are mock surface (EDL-062): route
	// them to the mirror handler without admin guard so the app under test
	// can complete OAuth flows. Falls back to the management handler when
	// no dedicated mirror handler is wired.
	if g.isOAuthMirrorPath(r.URL.Path) {
		g.mu.RLock()
		mirror := g.oauthMirrorHandler
		mgmt := g.managementHandler
		g.mu.RUnlock()
		if mirror != nil {
			mirror.ServeHTTP(w, r)
			return
		}
		if mgmt != nil {
			mgmt.ServeHTTP(w, r)
			return
		}
	}

	// 3. Multi-Project Routing: check if first path segment matches an explicit project engine
	pathParts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)
	projectName := pathParts[0]

	g.mu.RLock()
	engine, exists := g.engines[projectName]
	defaultEngine := g.defaultEngine
	basePath := g.basePath
	lenient := g.lenientBasePath
	fallback := g.fallbackHandler
	g.mu.RUnlock()

	if exists && engine != nil {
		// Strip the /{projectName} prefix before sending to the engine router
		http.StripPrefix("/"+projectName, engine).ServeHTTP(w, r)
		return
	}

	// 4. Fallback to Default Engine (Headless single-spec mode at root /)
	if defaultEngine != nil {
		req := r
		if basePath != "" {
			if strings.HasPrefix(r.URL.Path, basePath) {
				req = r.Clone(r.Context())
				req.URL.Path = strings.TrimPrefix(r.URL.Path, basePath)
				if !strings.HasPrefix(req.URL.Path, "/") {
					req.URL.Path = "/" + req.URL.Path
				}
			} else if lenient {
				reqWithPrefix := r.Clone(r.Context())
				reqWithPrefix.URL.Path = basePath + r.URL.Path
				if defaultEngine.MatchesRoute(r) {
					defaultEngine.ServeHTTP(w, r)
					return
				}
				if defaultEngine.MatchesRoute(reqWithPrefix) {
					defaultEngine.ServeHTTP(w, reqWithPrefix)
					return
				}
			} else {
				if fallback != nil {
					fallback.ServeHTTP(w, r)
					return
				}
				defaultEngine.HandleRouteNotFound(w, r)
				return
			}
		}

		if defaultEngine.MatchesRoute(r) {
			defaultEngine.ServeHTTP(w, r)
			return
		}

		if defaultEngine.MatchesRoute(req) {
			defaultEngine.ServeHTTP(w, req)
			return
		}

		if fallback != nil {
			fallback.ServeHTTP(w, r)
			return
		}

		defaultEngine.ServeHTTP(w, req)
		return
	}

	if fallback != nil {
		fallback.ServeHTTP(w, r)
		return
	}

	if defaultEngine != nil {
		defaultEngine.HandleRouteNotFound(w, r)
		return
	}

	http.NotFound(w, r)
}
