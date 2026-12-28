package runtime

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// MatchesRoute reports whether the engine has an explicit route matching the request method and path.
func (e *RuntimeEngine) MatchesRoute(r *http.Request) bool {
	if e == nil || e.rawMux == nil {
		return false
	}
	if strings.Contains(r.URL.Path, ";") || strings.Contains(r.URL.Path, ".") {
		normalizeMatrixAndLabelPath(r)
	}
	_, pat := e.rawMux.Handler(r)
	return pat != "" && pat != "/"
}

// Definition exposes the compiled runtime definition for the UI components.
func (e *RuntimeEngine) Definition() *generator.RuntimeDefinition {
	return e.definition
}

// SetRejectDeprecated enables or disables strict rejection of deprecated schema properties.
func (e *RuntimeEngine) SetRejectDeprecated(reject bool) {
	e.rejectDeprecated.Store(reject)
}

// SetStrictValidation updates the OpenAPI schema validation mode (strict vs permissive).
func (e *RuntimeEngine) SetStrictValidation(enabled bool) {
	e.strictValidation.Store(enabled)
}

// StrictValidationEnabled reports whether strict OpenAPI schema validation is active.
func (e *RuntimeEngine) StrictValidationEnabled() bool {
	return e.strictValidation.Load()
}

// SetValidateMutations updates whether stateful mutations validate payloads in non-strict mode.
func (e *RuntimeEngine) SetValidateMutations(enabled bool) {
	e.validateMutations.Store(enabled)
}

// ValidateMutationsEnabled reports whether stateful mutation schema validation is enabled.
func (e *RuntimeEngine) ValidateMutationsEnabled() bool {
	return e.validateMutations.Load()
}

// SetMaxPageSize configures the maximum allowed page size limit.
func (e *RuntimeEngine) SetMaxPageSize(n int) {
	e.maxPageSize = n
}

// SetMaxBodyBytes configures the request body size cap in bytes (default 10MB).
func (e *RuntimeEngine) SetMaxBodyBytes(n int64) {
	e.maxBodyBytes = n
}

// Chaos returns the engine's chaos evaluator.
func (e *RuntimeEngine) Chaos() shared.ChaosEvaluator {
	return e.chaos
}

// SetCaseInsensitiveQuery enables or disables case-insensitive query parameter matching.
func (e *RuntimeEngine) SetCaseInsensitiveQuery(enabled bool) {
	e.caseInsensitiveQuery.Store(enabled)
}

// SetStaticMode disables stateful mutations cleanly so handlers emit static responses.
func (e *RuntimeEngine) SetStaticMode(enabled bool) {
	e.staticMode.Store(enabled)
}

// SetEmptyStore configures collections to start empty without lazy pre-seeding.
func (e *RuntimeEngine) SetEmptyStore(enabled bool) {
	e.emptyStore.Store(enabled)
}

func (e *RuntimeEngine) setupRoutes(rawMux *http.ServeMux) {
	if e.definition == nil {
		return
	}

	eps := make([]generator.EndpointHandler, 0, len(e.definition.Endpoints))
	for _, endpoint := range e.definition.Endpoints {
		eps = append(eps, endpoint)
	}
	// Route Specificity Shadowing Guard: sort by static segment count desc, params asc, wildcards asc
	sort.Slice(eps, func(i, j int) bool {
		si, pi, wi := routeSpecificityScore(eps[i].Path)
		sj, pj, wj := routeSpecificityScore(eps[j].Path)
		if si != sj {
			return si > sj
		}
		if pi != pj {
			return pi < pj
		}
		if wi != wj {
			return wi < wj
		}
		return eps[i].Method+" "+eps[i].Path < eps[j].Method+" "+eps[j].Path
	})

	registeredPatterns := make(map[string]bool)
	for _, endpoint := range eps {
		pattern := endpoint.Method + " " + translateWildcardPath(endpoint.Path)
		ep := endpoint // Capture for closure
		if endpoint.SoftDelete && !strings.HasSuffix(endpoint.Path, "/restore") {
			flat := strings.TrimPrefix(endpoint.Path, "/")
			coll, _ := extractCollectionAndID(flat)
			e.softDeleteCollections[coll] = true
			restorePat := "POST /" + coll + "/{id}/restore"
			if !registeredPatterns[restorePat] {
				registeredPatterns[restorePat] = true
				rawMux.HandleFunc(restorePat, func(w http.ResponseWriter, r *http.Request) {
					e.processRequest(w, r, ep)
				})
			}
		}
		if !registeredPatterns[pattern] {
			registeredPatterns[pattern] = true
			rawMux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
				e.processRequest(w, r, ep)
			})
		}
	}

	rawMux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		e.HandleRouteNotFound(w, r)
	})
}

func (e *RuntimeEngine) validateAndBufferMutationRequest(w http.ResponseWriter, r *http.Request, endpoint generator.EndpointHandler) (*http.Request, bool) {
	var bodyBytes []byte
	if r.Body != nil {
		var err error
		bodyBytes, err = io.ReadAll(r.Body)
		if err != nil {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) {
				e.sendReqError(w, r, "PAYLOAD_TOO_LARGE", "Request payload exceeds maximum allowed size", http.StatusRequestEntityTooLarge)
				return r, true
			}
			e.sendReqError(w, r, "INVALID_REQUEST", "Failed to read request body", http.StatusBadRequest)
			return r, true
		}
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	}

	r = r.WithContext(context.WithValue(r.Context(), BodyCtxKey{}, bodyBytes))
	if e.CheckIdempotencyReplay(w, r, bodyBytes) {
		return r, true
	}

	parsedPayload, valBytes, enumErr := ExtractPayloadForValidation(r.Header.Get("Content-Type"), bodyBytes, endpoint)
	if enumErr != nil && e.strictValidation.Load() {
		e.sendReqError(w, r, "INVALID_ENUM_VALUE", enumErr.Error(), http.StatusUnprocessableEntity)
		return r, true
	}
	if len(valBytes) > 0 && !bytes.Equal(valBytes, bodyBytes) {
		bodyBytes = valBytes
		r = r.WithContext(context.WithValue(r.Context(), BodyCtxKey{}, bodyBytes))
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	}
	if parsedPayload != nil {
		if depProp, found := CheckDeprecatedProperties(parsedPayload, endpoint.DeprecatedProps); found {
			if e.rejectDeprecated.Load() {
				FormatDeprecatedError(w, depProp)
				return r, true
			}
			AppendDeprecatedPropsHeader(w, depProp)
		}
		if e.strictValidation.Load() {
			vw := NormalizeDeclaredValidationStatus(w, endpoint)
			if !ValidateStrictPayloadProperties(vw, parsedPayload, endpoint) ||
				!ValidateStrictBranchGuards(vw, parsedPayload, bodyBytes, endpoint) ||
				!CheckDependentSchemas(vw, parsedPayload, bodyBytes, endpoint.DependentSchemas) ||
				!CheckContentSchemas(vw, parsedPayload, endpoint.ContentEncodings, endpoint.ContentSchemas) {
				return r, true
			}
		}
	} else if e.strictValidation.Load() && (len(endpoint.RootPrefixItems) > 0 || endpoint.UnevaluatedItems != nil || endpoint.RootContains != nil) {
		vw := NormalizeDeclaredValidationStatus(w, endpoint)
		if len(endpoint.RootPrefixItems) > 0 && !ValidateRootPrefixItems(vw, bodyBytes, endpoint.RootPrefixItems) {
			return r, true
		}
		if endpoint.UnevaluatedItems != nil || endpoint.RootContains != nil {
			var arr []any
			if err := UnmarshalWithUseNumber(bodyBytes, &arr); err == nil {
				if msg, ok := CheckUnevaluatedItems(arr, len(endpoint.RootPrefixItems), endpoint.UnevaluatedItems); !ok {
					FormatUnevaluatedError(vw, msg)
					return r, true
				}
				if endpoint.RootContains != nil && !CheckContains(vw, arr, nil, endpoint.RootContains) {
					return r, true
				}
			}
		}
	}

	if endpoint.RequestValidator != nil &&
		!strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") &&
		!strings.Contains(r.Header.Get("Content-Type"), "json-patch+json") &&
		!(r.Method == http.MethodPatch && HasMutationDirectives(parsedPayload, r.URL.Query())) {
		if err := endpoint.RequestValidator.ValidateJSON(valBytes); err != nil {
			resolvedByDiscriminator := e.strictValidation.Load() && resolveDiscriminatorOneOf(endpoint, parsedPayload, valBytes, err)
			if e.strictValidation.Load() && !resolvedByDiscriminator {
				// Section 6.26: 422 only when the operation declares it, else 400.
				status := http.StatusBadRequest
				if DeclaresUnprocessable(endpoint) {
					status = http.StatusUnprocessableEntity
				}
				errCode := "SCHEMA_VALIDATION_FAILED"
				errMsg := err.Error()
				if strings.Contains(errMsg, "malformed JSON") || strings.Contains(errMsg, "request body is required") {
					status = http.StatusBadRequest
				} else if strings.Contains(errMsg, "more than one schema") || strings.Contains(errMsg, "oneOf") {
					errCode = "ONEOF_AMBIGUOUS_MATCH"
					errMsg = "Payload is ambiguous: matches multiple variants in oneOf union (expected exactly 1)"
				}
				SendProblemOrJSONError(w, r, errCode, errMsg, status)
				return r, true
			}
			if e.validateMutations.Load() && IsStatefulMutation(r.Method, e.state != nil) {
				if !ValidateStatefulMutation(w, endpoint, r, valBytes) {
					return r, true
				}
			}
			if e.logger != nil && !resolvedByDiscriminator {
				e.logger.Warn("Request body failed schema validation (permissive mode allowed)", "error", err, "path", r.URL.Path)
			}
		}
	}
	return r, false
}

func routeSpecificityScore(p string) (staticCount, paramCount, wildcardCount int) {
	for _, seg := range strings.Split(strings.Trim(p, "/"), "/") {
		if seg == "" {
			continue
		}
		if strings.Contains(seg, "*") || strings.Contains(seg, "+}") {
			wildcardCount++
		} else if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			paramCount++
		} else if strings.Contains(seg, "{") {
			paramCount++
		} else {
			staticCount++
		}
	}
	return staticCount, paramCount, wildcardCount
}
