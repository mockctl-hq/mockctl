package runtime

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/data"
)

// formatResponse sets custom headers, body (handling JSON and XML negotiation), and records idempotency.
func (e *RuntimeEngine) formatResponse(w http.ResponseWriter, r *http.Request, status int, headers map[string]string, body any) {
	// Ensure the dispatch phase is closed even when synthesis starts early
	// (e.g. static overrides), then mark the start of response synthesis.
	MarkRequestPhase(r, PhaseDB)
	MarkRequestPhase(r, PhaseSynth)
	e.applyObservabilityHeaders(w, r)
	reqData := ExtractRequestData(r)
	respMeta := getResponseMetadata(r)

	// Check Per-Request Body Override (Section 6.97 / Dynamic Body Override Guard)
	hasCustomBodyOverride := false
	if override, hasOverride, ovErr := ExtractDynamicBodyOverride(r); hasOverride {
		if ovErr != nil {
			SendProblemOrJSONError(w, r, "INVALID_BODY_OVERRIDE", ovErr.Error(), http.StatusBadRequest)
			return
		}
		body = override
		hasCustomBodyOverride = true
	}

	if reqFile := ExtractRequestedFile(r); reqFile != "" {
		if TryServeInjectedFile(w, r, reqFile, status) {
			return
		}
	}

	if TryServeSyntheticStreaming(w, r, headers["Content-Type"], status) {
		return
	}

	if !hasCustomBodyOverride && e.staticMode.Load() {
		body = EchoStaticFields(body, reqData)
	}
	body = data.LocalizeResponseBody(r.Context(), body)

	acceptHeader := r.Header.Get("Accept")
	if strings.Contains(acceptHeader, "text/event-stream") || headers["Content-Type"] == "text/event-stream" {
		e.streamSSE(w, r, body)
		return
	}

	supportedTypes := []string{"application/json", "application/xml", "text/xml"}
	if status >= 300 && status < 400 {
		supportedTypes = append([]string{"text/html"}, supportedTypes...)
	}
	if cType, ok := headers["Content-Type"]; ok && cType != "" && cType != "application/json" && cType != "application/xml" && cType != "text/xml" {
		supportedTypes = append([]string{cType}, supportedTypes...)
	}
	if respMeta != nil {
		for mType := range respMeta.MimeBodies {
			supportedTypes = append(supportedTypes, mType)
		}
		for mType := range respMeta.MimeExamples {
			supportedTypes = append(supportedTypes, mType)
		}
	}
	if strings.Contains(acceptHeader, "problem+xml") {
		supportedTypes = append([]string{"application/problem+xml"}, supportedTypes...)
	}
	if strings.Contains(acceptHeader, "problem+json") {
		supportedTypes = append([]string{"application/problem+json"}, supportedTypes...)
	}

	defaultType := "application/json"
	if cType, ok := headers["Content-Type"]; ok && cType != "" {
		defaultType = cType
	}

	selectedType, acceptable := NegotiateContentType(acceptHeader, supportedTypes, defaultType)
	if !acceptable {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotAcceptable)
		_, _ = w.Write([]byte(fmt.Sprintf(`{"error":"Not Acceptable","message":"Cannot satisfy Accept header %q. Supported media types: %q","status":406}`, acceptHeader, strings.Join(supportedTypes, ", ")))) // #nosec G705 -- JSON error with quoted values
		return
	}
	if len(supportedTypes) > 1 {
		MergeVaryHeader(w, "Accept")
	}

	isProblemXML := selectedType == "application/problem+xml"
	isProblemJSON := selectedType == "application/problem+json"
	isXML := isProblemXML || selectedType == "application/xml" || selectedType == "text/xml"

	for k, v := range headers {
		evalV := EvaluateMacrosWithState(e.macroState, v, reqData)
		safeVal := SanitizeHeaderVal(fmt.Sprintf("%v", evalV))
		if strings.EqualFold(k, "Vary") {
			MergeVaryHeader(w, safeVal)
		} else if strings.EqualFold(k, "Location") && w.Header().Get("Location") != "" && !strings.Contains(fmt.Sprintf("%v", v), "/") {
			continue
		} else {
			w.Header().Set(k, safeVal)
		}
	}

	if status == http.StatusTooManyRequests {
		w.Header().Set("RateLimit-Limit", "100")
		w.Header().Set("RateLimit-Remaining", "0")
		w.Header().Set("RateLimit-Reset", "1")
		w.Header().Set("Retry-After", "1")
	} else if status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "1")
	}

	for _, qHdr := range r.URL.Query()["__header"] {
		applyHeaderOverridePair(w, qHdr)
	}
	if pref := r.Header.Get("Prefer"); pref != "" {
		inQuote := false
		start := 0
		for i := 0; i <= len(pref); i++ {
			if i < len(pref) && pref[i] == '"' {
				inQuote = !inQuote
				continue
			}
			if i == len(pref) || (!inQuote && (pref[i] == ',' || pref[i] == ';')) {
				part := strings.TrimSpace(pref[start:i])
				start = i + 1
				if strings.HasPrefix(part, "header=") {
					applyHeaderOverridePair(w, strings.Trim(strings.TrimPrefix(part, "header="), "\""))
				}
			}
		}
	}

	if isXML {
		if isProblemXML {
			w.Header().Set("Content-Type", "application/problem+xml")
		} else {
			w.Header().Set("Content-Type", "application/xml")
		}
	} else if isProblemJSON {
		w.Header().Set("Content-Type", "application/problem+json")
	} else if selectedType != "" && strings.Contains(selectedType, ";") {
		w.Header().Set("Content-Type", selectedType)
	} else if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json")
	}
	ApplyContentDisposition(w, r, w.Header().Get("Content-Type"))
	if links := ExtractResponseLinksFromContext(r); len(links) > 0 {
		ApplyResponseLinks(w, body, links)
	}
	ApplyRedirectionHeaders(w, r, status, &body)
	ApplyReturnPreference(w, r, &status, &body)
	ApplyClearSiteData(w, r)

	if !hasCustomBodyOverride && respMeta != nil && selectedType != "" && acceptHeader != "" &&
		ExtractRequestedExample(r) == "" &&
		!strings.Contains(acceptHeader, "*/*") && !strings.EqualFold(selectedType, defaultType) && headers["X-Total-Count"] == "" {
		if mBody, ok := respMeta.MimeBodies[strings.ToLower(selectedType)]; ok && mBody != nil {
			body = mBody
		}
	}
	if respMeta != nil {
		body = StripWriteOnlyFields(body, respMeta.WriteOnlySchema, respMeta.WriteOnlyProps)
	}

	var serializedBytes []byte
	if body != nil {
		body = EvaluateMacrosWithState(e.macroState, body, reqData)
		// A string body that is already XML markup (for example a per-media-type
		// example) must be served verbatim instead of being XML-marshaled as a
		// quoted scalar.
		if isXML {
			if raw, ok := body.(string); ok && strings.HasPrefix(strings.TrimSpace(raw), "<") {
				serializedBytes = []byte(raw)
			}
		}
		// A JSON string template that is itself a JSON document and uses block
		// macros ({{#repeat}} / {{#each}}) must be emitted raw so the expanded
		// result can be a real JSON array/object instead of a quoted string.
		if serializedBytes == nil && !isXML {
			if raw, ok := body.(string); ok && strings.Contains(raw, "{{#") {
				trimmed := strings.TrimSpace(raw)
				if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
					serializedBytes = []byte(raw)
				}
			}
		}
		if serializedBytes == nil {
			serializedBytes = SerializeBodyWithSchema(body, isXML, w.Header().Get("Content-Type"), resolveResponseXMLSchema(respMeta, status))
		}
		if strings.Contains(string(serializedBytes), "{{#repeat") || strings.Contains(string(serializedBytes), "{{#each") {
			expanded := ProcessBlockMacrosWithState(e.macroState, string(serializedBytes), reqData)
			serializedBytes = []byte(expanded)
		}
	}

	if w.Header().Get("ETag") == "" && status >= 200 && status < 300 {
		hash := sha256.Sum256(serializedBytes)
		w.Header().Set("ETag", fmt.Sprintf("\"%x\"", hash[:4]))
	}

	if w.Header().Get("Last-Modified") == "" && status >= 200 && status < 300 {
		modTime := time.Now().UTC()
		if m, ok := body.(map[string]any); ok {
			if upStr, ok := m["updatedAt"].(string); ok {
				if t, err := time.Parse(time.RFC3339, upStr); err == nil {
					modTime = t.UTC()
				}
			}
		}
		w.Header().Set("Last-Modified", modTime.Format(http.TimeFormat))
	}

	// Conditional Revalidation (RFC 9110 Section 13 & RFC 9111)
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && (status >= 200 && status < 300) {
		cc := r.Header.Get("Cache-Control")
		pragma := r.Header.Get("Pragma")
		isHardRefresh := strings.Contains(cc, "no-cache") || strings.Contains(cc, "max-age=0") || strings.Contains(pragma, "no-cache")
		if !isHardRefresh {
			matched := false
			serverETag := w.Header().Get("ETag")
			if ifNoneMatch := r.Header.Get("If-None-Match"); ifNoneMatch != "" {
				for _, tag := range strings.Split(ifNoneMatch, ",") {
					if matchETagWeak(tag, serverETag) {
						matched = true
						break
					}
				}
			} else if ifModSince := r.Header.Get("If-Modified-Since"); ifModSince != "" {
				if lastModStr := w.Header().Get("Last-Modified"); lastModStr != "" {
					if ims, err := http.ParseTime(ifModSince); err == nil {
						if !ims.After(time.Now().UTC().Add(time.Second)) {
							if lm, err := http.ParseTime(lastModStr); err == nil && !lm.After(ims) {
								matched = true
							}
						}
					}
				}
			}

			if matched {
				CleanseRepresentationHeaders(w.Header())
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
	}

	// HTTP 206 Partial Content & Range Header Support (Section 6.52 & 6.250)
	var termRange bool
	serializedBytes, status, termRange = HandleByteRanges(w, r, status, serializedBytes)
	if termRange {
		return
	}

	// RFC 9110 Section 15.3.6 (205 Reset Content), Section 15.3.5 (204 No Content), Section 15.4.5 (304 Not Modified)
	if status == http.StatusNoContent || status == http.StatusResetContent || status == http.StatusNotModified {
		CleanseRepresentationHeaders(w.Header())
		w.WriteHeader(status)
		var reqBodyBytes []byte
		if v, ok := r.Context().Value(BodyCtxKey{}).([]byte); ok {
			reqBodyBytes = v
		}
		e.SaveIdempotentResponse(r, reqBodyBytes, status, w.Header(), nil)
		return
	}

	// RFC 9110 Section 12.5.2 Accept-Charset Content Negotiation (Section 6.286)
	if acceptCharset := r.Header.Get("Accept-Charset"); acceptCharset != "" {
		charset, ok := NegotiateCharset(acceptCharset)
		if !ok {
			WriteCharsetNotAcceptable(w)
			return
		}
		if charset == "iso-8859-1" {
			serializedBytes = TranscodeUTF8ToISO8859_1(serializedBytes)
			curCT := w.Header().Get("Content-Type")
			if curCT != "" {
				parts := strings.Split(curCT, ";")
				curCT = strings.TrimSpace(parts[0]) + "; charset=iso-8859-1"
				w.Header().Set("Content-Type", curCT)
			}
		}
	}

	hasTrailers := PrepareTrailers(w, r)
	if !hasTrailers {
		w.Header().Set("Content-Length", strconv.Itoa(len(serializedBytes)))
	}
	w.WriteHeader(status)
	if len(serializedBytes) > 0 && r.Method != http.MethodHead {
		_, _ = w.Write(serializedBytes) // #nosec G705 -- serialized mock response body
		if f, ok := w.(http.Flusher); ok && hasTrailers {
			f.Flush()
		}
	}
	if hasTrailers {
		FlushTrailersWithRequest(w, r, serializedBytes, time.Now())
	}

	// Fintech Idempotency Cache Recording (Section 6.45, 6.95)
	var reqBodyBytes []byte
	if v, ok := r.Context().Value(BodyCtxKey{}).([]byte); ok {
		reqBodyBytes = v
	}
	e.SaveIdempotentResponse(r, reqBodyBytes, status, w.Header(), serializedBytes)
}

func matchETagWeak(clientTag, serverTag string) bool {
	clientTag = strings.TrimSpace(clientTag)
	serverTag = strings.TrimSpace(serverTag)
	if clientTag == "*" {
		return true
	}
	clientVal := strings.TrimPrefix(clientTag, "W/")
	serverVal := strings.TrimPrefix(serverTag, "W/")
	clientVal = strings.Trim(clientVal, "\"")
	serverVal = strings.Trim(serverVal, "\"")
	return clientVal == serverVal
}
