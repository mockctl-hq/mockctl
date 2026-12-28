package runtime

import (
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// RuntimeEngine is the core executor that matches routes against the OpenAPI definition
// and interacts with the StateStore. It strictly isolates itself from the presentation layer router.
type RuntimeEngine struct {
	logger                shared.Logger
	definition            *generator.RuntimeDefinition
	state                 shared.StateStore
	chaos                 shared.ChaosEvaluator
	valueProvider         shared.ValueProvider
	clock                 shared.Clock
	broker                EventPublisher
	projectName           string
	mux                   http.Handler // Changed to http.Handler to hold the wrapped mux
	rawMux                *http.ServeMux
	strictValidation      atomic.Bool
	validateMutations     atomic.Bool
	rejectDeprecated      atomic.Bool
	caseInsensitiveQuery  atomic.Bool
	staticMode            atomic.Bool
	emptyStore            atomic.Bool
	sseCount              int
	sseInterval           time.Duration
	sseHeartbeat          time.Duration
	maxPageSize           int
	maxBodyBytes          int64
	idemCache             *IdempotencyCache
	softDeleteCollections map[string]bool
	historyStore          *HistoryStore
	oauthTokens           *OAuthTokenStore
	macroState            *MacroState
	sseHub                *SSEBroadcastHub
}

// NewRuntimeEngine creates a new instance of the RuntimeEngine.
func NewRuntimeEngine(l shared.Logger, def *generator.RuntimeDefinition, store shared.StateStore,
	chaos shared.ChaosEvaluator, vp shared.ValueProvider, clk shared.Clock, broker EventPublisher, projectName string) *RuntimeEngine {
	rawMux := http.NewServeMux()
	e := &RuntimeEngine{
		logger: l, definition: def, state: store, chaos: chaos, valueProvider: vp,
		clock: clk, broker: broker, projectName: projectName, mux: rawMux, rawMux: rawMux,
		idemCache:             NewIdempotencyCache(10000, time.Hour),
		softDeleteCollections: make(map[string]bool),
		historyStore:          NewHistoryStore(),
		oauthTokens:           NewOAuthTokenStore(),
		macroState:            NewMacroState(),
		sseHub:                NewSSEBroadcastHub(),
	}
	e.strictValidation.Store(true)
	e.setupRoutes(rawMux)

	// Apply TelemetryMiddleware wrapping the raw mux
	if broker != nil {
		e.mux = TelemetryMiddleware(broker, projectName)(rawMux)
	}

	return e
}

func (e *RuntimeEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r = WithRequestStartTime(r, time.Now())
	// 1. MaxBytesReader (DoS Protection matching opts.MaxBodyBytes, default 10MB)
	maxBytes := e.maxBodyBytes
	if maxBytes <= 0 {
		maxBytes = 10 * 1024 * 1024
	}
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	}

	if strings.Contains(r.URL.Path, ";") || strings.Contains(r.URL.Path, ".") {
		normalizeMatrixAndLabelPath(r)
	}

	if !CheckSafeMethodMutations(w, r, e.StrictValidationEnabled()) {
		return
	}

	// 3. Delegate to Internal ServeMux
	e.mux.ServeHTTP(w, r)
}

func (e *RuntimeEngine) processRequest(w http.ResponseWriter, r *http.Request, endpoint generator.EndpointHandler) {
	MarkRequestPhase(r, PhaseValidate)

	// Safe methods must stay read-only: mutation directives in the query are
	// rejected in strict mode (RFC 9110 Section 9.2).
	if e.strictValidation.Load() {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			if hasUnsafeMutationDirective(r.URL.Query()) {
				SendProblemOrJSONError(w, r, "METHOD_NOT_ALLOWED", "Mutation directives are not allowed on safe HTTP methods", http.StatusMethodNotAllowed)
				return
			}
		}
	}

	// Baseline Content-Type check when non-strict (strict routes check operation RequestContentTypes).
	if !e.strictValidation.Load() && (r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch) {
		ct := r.Header.Get("Content-Type")
		if ct != "" || r.ContentLength > 0 {
			mediaType, _, _ := mime.ParseMediaType(ct)
			allowed := mediaType == "application/json" || mediaType == "application/json-patch+json" ||
				mediaType == "application/merge-patch+json" || mediaType == "multipart/form-data" ||
				mediaType == "application/x-www-form-urlencoded" || mediaType == "*/*" || mediaType == "application/*"
			if !allowed {
				for _, dec := range endpoint.RequestContentTypes {
					d := strings.ToLower(strings.TrimSpace(dec))
					if d == "*/*" || d == mediaType || (strings.HasSuffix(d, "/*") && strings.HasPrefix(mediaType, strings.TrimSuffix(d, "*"))) {
						allowed = true
						break
					}
				}
			}
			if !allowed {
				SendProblemOrJSONError(w, r, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json, multipart/form-data, or form-urlencoded", http.StatusUnsupportedMediaType)
				return
			}
		}
	}

	// 0. Operation Vendor Extension Latency (RFC 6.174) with Context Disconnect Guard
	if endpoint.MockDelay > 0 && r.URL.Query().Get("__delay") == "" && !strings.Contains(r.Header.Get("Prefer"), "wait=") && r.Header.Get("X-Mockctl-Delay") == "" {
		select {
		case <-time.After(endpoint.MockDelay):
		case <-r.Context().Done():
			return
		}
	}

	// 1. Chaos Evaluation (PKS-029) — skipped if client supplied Prefer: wait= / ?__delay= / X-Mockctl-Delay overriding latency
	if e.chaos != nil && r.URL.Query().Get("__delay") == "" && !strings.Contains(r.Header.Get("Prefer"), "wait=") && r.Header.Get("X-Mockctl-Delay") == "" {
		if status, err := e.chaos.Evaluate(r.Context()); status != 0 {
			if status < 0 {
				if hj, ok := w.(http.Hijacker); ok {
					if conn, _, hErr := hj.Hijack(); hErr == nil && conn != nil {
						_ = conn.Close()
						return
					}
				}
				return
			}
			if status == http.StatusTooManyRequests {
				w.Header().Set("RateLimit-Limit", "100")
				w.Header().Set("RateLimit-Remaining", "0")
				w.Header().Set("RateLimit-Reset", "1")
				w.Header().Set("Retry-After", "1")
			} else if status == http.StatusServiceUnavailable {
				w.Header().Set("Retry-After", "1")
			}
			msg := fmt.Sprintf("Simulated chaos failure (HTTP %d)", status)
			if err != nil {
				msg = err.Error()
			}
			applyChaosEndpointHeaders(w, endpoint, status)
			SendProblemOrJSONError(w, r, "CHAOS_INJECTED", msg, status)
			return
		}
	}

	r = WithResponseMetadata(r, endpoint)
	r = WithResponseLinks(r, endpoint.ResponseLinks)

	// 2. Static Override Check
	// If this endpoint has a user-defined static override, return the override directly.
	if resp, ok := endpoint.Responses[http.StatusOK]; ok && resp.IsOverride {
		e.formatResponse(w, r, http.StatusOK, resp.Headers, resp.Body)
		return
	}
	for status, resp := range endpoint.Responses {
		if resp.IsOverride {
			e.formatResponse(w, r, status, resp.Headers, resp.Body)
			return
		}
	}

	// 2.5 Query Raw Check, Alias & Case Normalization, Empty-Value Check, Media & Delimited Coercion
	// Strict guards route through the declared-422 normalizer (Section 6.26).
	vw := NormalizeDeclaredValidationStatus(w, endpoint)
	if e.strictValidation.Load() {
		if !CheckStrictAllowReservedQueryParams(vw, r, endpoint.AllowReservedParams, endpoint.FormTupleParams, endpoint.ArrayQueryParams) {
			return
		}
	}
	if len(endpoint.ParameterAliases) > 0 {
		r.URL.RawQuery = NormalizeQueryAliases(r.URL.Query(), endpoint.ParameterAliases).Encode()
	}
	if e.caseInsensitiveQuery.Load() && len(endpoint.QueryParams) > 0 {
		r.URL.RawQuery = NormalizeCaseInsensitiveQuery(r.URL.Query(), endpoint.QueryParams).Encode()
	}
	if e.strictValidation.Load() {
		boolParams := make(map[string]bool)
		for name, c := range endpoint.QueryParamConstraints {
			if c != nil && strings.EqualFold(c.Type, "boolean") {
				boolParams[name] = true
			}
		}
		if !CheckStrictEmptyQueryParams(vw, r, endpoint.AllowEmptyParams, boolParams) {
			return
		}
	}
	if !NormalizeAndValidateRequestMediaAndQuery(vw, r, endpoint, e.strictValidation.Load()) {
		return
	}

	// 2.6 Strict Contract Validations (Security, Cookies, Path Params, Headers, Query Params, Multipart Files)
	if len(endpoint.FormTupleParams) > 0 {
		InjectFormTupleParamsToQuery(r, endpoint.FormTupleParams)
	}
	if e.strictValidation.Load() {
		if !CheckStrictContractRules(vw, r, endpoint, e.oauthTokens) {
			return
		}
	}

	// 2.7 RFC 6570 deepObject, Parameter Pollution & Default Parameter Fallback
	if e.strictValidation.Load() {
		if !CheckStrictParameterPollution(vw, r, endpoint.ArrayQueryParams) {
			return
		}
	}
	// Bracket keys may arrive percent-encoded (%5B%5D), so inspect the decoded query.
	if q := r.URL.Query(); hasBracketKey(q) {
		r.URL.RawQuery = FlattenDeepObjectsToQuery(q).Encode()
	}
	// Expand declared array parameters only after strict validation has seen
	// the raw wire representation (singular scalars become one-element slices).
	NormalizeArrayQueryValues(r, endpoint.ArrayQueryParams, endpoint.QueryParamConstraints)
	ApplyParameterDefaults(r, endpoint.DefaultQueryParams, endpoint.DefaultHeaders)
	if !InspectDeprecatedParameters(w, r, endpoint, e.rejectDeprecated.Load()) {
		return
	}
	if endpoint.DeprecatedOperation {
		w.Header().Set("Deprecation", "@true")
	}
	if endpoint.SunsetHeader != "" {
		w.Header().Set("Sunset", endpoint.SunsetHeader)
	}
	if e.strictValidation.Load() {
		if !CheckStrictFormTupleObjects(vw, r, endpoint.FormTupleParams, true) {
			return
		}
	}
	if !ApplyExampleSelection(w, r, &endpoint, e.strictValidation.Load()) {
		return
	}
	if !ApplyVariantSelection(w, r, &endpoint) {
		return
	}

	// 3. Mutation Body Handling (Idempotency, Deprecated, Non-Nullable, Schema Validation)
	if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch {
		var halt bool
		r, halt = e.validateAndBufferMutationRequest(w, r, endpoint)
		if halt {
			return
		}
	}

	// 3. Dispatch to specific handler based on Method (or static mode bypass)
	if e.staticMode.Load() && r.Method != http.MethodGet {
		if status, tmpl, ok := getMatchingTemplate(endpoint, r); ok {
			e.formatResponse(w, r, status, tmpl.Headers, tmpl.Body)
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		e.formatResponse(w, r, http.StatusOK, nil, map[string]any{"status": "ok"})
		return
	}

	MarkRequestPhase(r, PhaseDB)
	switch r.Method {
	case http.MethodGet:
		e.handleGet(r.Context(), w, r, endpoint)
	case http.MethodPost:
		e.handlePost(r.Context(), w, r, endpoint)
	case http.MethodPut:
		e.handlePut(r.Context(), w, r, endpoint)
	case http.MethodPatch:
		e.handlePatch(r.Context(), w, r, endpoint)
	case http.MethodDelete:
		e.handleDelete(r.Context(), w, r, endpoint)
	default:
		SendProblemOrJSONError(w, r, "METHOD_NOT_ALLOWED", "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// sendError is a helper to format standard DomainError JSON responses.
func (e *RuntimeEngine) sendError(w http.ResponseWriter, code string, msg string, status int) {
	SendProblemOrJSONError(w, nil, code, msg, status)
}

func (e *RuntimeEngine) sendReqError(w http.ResponseWriter, r *http.Request, code string, msg string, status int) {
	SendProblemOrJSONError(w, r, code, msg, status)
}

// hasBracketKey reports whether any query key uses bracket notation.
func hasBracketKey(q url.Values) bool {
	for k := range q {
		if strings.Contains(k, "[") {
			return true
		}
	}
	return false
}

// HistoryStore returns the engine-scoped audit-trail store (Batch 4).
func (e *RuntimeEngine) HistoryStore() *HistoryStore { return e.historyStore }

// SetHistoryStore replaces the engine history store (used by headless serve
// to share one store between the engine and the admin history endpoint).
func (e *RuntimeEngine) SetHistoryStore(h *HistoryStore) {
	if h != nil {
		e.historyStore = h
	}
}

// RecordMutationWithSession records an audit-trail revision on this engine's store.
func (e *RuntimeEngine) RecordMutationWithSession(session, collection, id, method string, oldDoc, newDoc map[string]any) {
	e.historyStore.RecordMutationWithSession(session, collection, id, method, oldDoc, newDoc)
}

// OAuthTokens returns the engine-scoped OAuth token store.
func (e *RuntimeEngine) OAuthTokens() *OAuthTokenStore { return e.oauthTokens }

// SetOAuthTokens replaces the engine OAuth token store (shared with serve mirror handlers).
func (e *RuntimeEngine) SetOAuthTokens(s *OAuthTokenStore) {
	if s != nil {
		e.oauthTokens = s
	}
}

// MacroState returns the engine-scoped macro evaluation state (rand/sequences/regex cache).
func (e *RuntimeEngine) MacroState() *MacroState { return e.macroState }

// SetMacroState replaces the engine macro state (shared with serve fixture/override paths).
func (e *RuntimeEngine) SetMacroState(s *MacroState) {
	if s != nil {
		e.macroState = s
	}
}

// sseHubOrNew returns the engine hub, lazily creating it for engines
// constructed without the constructor (tests/manual wiring).
func (e *RuntimeEngine) sseHubOrNew() *SSEBroadcastHub {
	if e.sseHub == nil {
		e.sseHub = NewSSEBroadcastHub()
	}
	return e.sseHub
}

// SSEHub returns the engine-scoped SSE broadcast hub.
func (e *RuntimeEngine) SSEHub() *SSEBroadcastHub { return e.sseHub }
