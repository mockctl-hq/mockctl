package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/generator"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

// collectionIsEmpty reports whether a collection currently holds no records.
// A collection that does not exist yet counts as empty.
func (e *RuntimeEngine) collectionIsEmpty(ctx context.Context, collection string) bool {
	docs, err := e.state.List(ctx, collection)
	if err == shared.ErrNotFound {
		return true
	}
	if err != nil {
		return false
	}
	return len(docs) == 0
}

func (e *RuntimeEngine) handleGet(ctx context.Context, w http.ResponseWriter, r *http.Request, endpoint generator.EndpointHandler) {
	if tmpl, ok := endpoint.Responses[http.StatusOK]; ok && tmpl.IsOverride {
		e.formatResponse(w, r, http.StatusOK, tmpl.Headers, tmpl.Body)
		return
	}
	if r.URL.Query().Get("__code") != "" || strings.Contains(r.Header.Get("Prefer"), "code=") ||
		r.Header.Get("X-Mockctl-Status") != "" || r.Header.Get("X-Mockctl-Code") != "" || endpoint.MockStatus > 0 {
		if status, tmpl, ok := getMatchingTemplate(endpoint, r); ok && status != http.StatusOK {
			e.formatResponse(w, r, status, tmpl.Headers, tmpl.Body)
			return
		}
	}

	flatPath := buildFlatPath(r, endpoint)
	collection, id := extractCollectionAndIDWithPattern(flatPath, endpoint.Path)

	if id == "" {
		var rawList []map[string]any
		indexHit := false
		if idxStore, ok := e.state.(shared.IndexedStateStore); ok {
			for paramKey, vals := range r.URL.Query() {
				if len(vals) > 0 && vals[0] != "" && idxStore.IsIndexedField(collection, paramKey) {
					if indexedDocs, hit := idxStore.FindByIndex(ctx, collection, paramKey, vals[0]); hit {
						rawList = indexedDocs
						indexHit = true
						w.Header().Set("X-Mockctl-Index-Hit", "true")
						break
					}
				}
			}
		}

		if !indexHit {
			var err error
			rawList, err = e.state.List(ctx, collection)
			if err != nil {
				if err == shared.ErrNotFound {
					if !e.emptyStore.Load() {
						if status, template, ok := getMatchingTemplate(endpoint, r); ok {
							e.formatResponse(w, r, status, template.Headers, template.Body)
							return
						}
					}
					rawList = []map[string]any{}
				} else {
					e.sendReqError(w, r, "INTERNAL_ERROR", err.Error(), http.StatusInternalServerError)
					return
				}
			}
		}

		if parent, hasParent := ExtractSubResourceParent(endpoint.Path, r.URL.Path); hasParent {
			scoped := make([]map[string]any, 0, len(rawList))
			for _, item := range rawList {
				if VerifySubResourceParentMatch(item, parent) {
					scoped = append(scoped, item)
				}
			}
			rawList = scoped
		}
		rawList = FilterSoftDeleted(rawList, r.URL.Query())

		cleanReqURL := r.URL.String()
		if r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-Host") != "" || r.Header.Get("X-Forwarded-Proto") != "" {
			cleanReqURL = ResolveClientBaseURL(r) + cleanReqURL
		}
		q := r.URL.Query()
		if strings.Contains(r.Header.Get("Prefer"), "shuffle") {
			q.Set("__shuffle", "true")
		}
		if q.Get("__seed") == "" {
			if sHdr := strings.TrimSpace(r.Header.Get("X-Mockctl-Seed")); sHdr != "" {
				q.Set("__seed", sHdr)
			} else if pref := r.Header.Get("Prefer"); pref != "" {
				for _, tok := range strings.FieldsFunc(pref, func(c rune) bool { return c == ',' || c == ';' }) {
					tok = strings.TrimSpace(tok)
					if strings.HasPrefix(strings.ToLower(tok), "seed=") {
						q.Set("__seed", strings.Trim(tok[5:], "\""))
						break
					}
				}
			}
		}

		maxPage := e.maxPageSize
		if maxPage <= 0 {
			maxPage = 100
		}
		for _, lKey := range []string{"limit", "_limit", "per_page", "_per_page", "size", "_size", "page_size", "page[size]", "page.size"} {
			if lStr := q.Get(lKey); lStr != "" {
				if l, err := strconv.Atoi(lStr); err == nil && l > maxPage {
					q.Set(lKey, strconv.Itoa(maxPage))
					w.Header().Set("X-Mockctl-Warning", fmt.Sprintf("Page size limit clamped to maximum allowed (%d)", maxPage))
				}
			}
		}

		rawList = FilterByCrossCollectionChild(ctx, e.state, collection, rawList, q, endpoint.ForeignKeys)
		filteredFull := filterAndSortRecords(rawList, q)

		// Grouped Aggregation Pagination (?_groupBy=category) after filtering & maxPage clamp
		if q.Get("_groupBy") != "" || q.Get("groupBy") != "" {
			if agg := GroupAndPaginate(filteredFull, q); agg != nil {
				e.formatResponse(w, r, http.StatusOK, nil, agg)
				return
			}
		}

		filtered, totalCount, nextLink, nextCursor := paginateFilteredRecords(filteredFull, q, cleanReqURL, e.macroState)
		filtered = ApplyRelationalEmbedExpandList(ctx, e.state, collection, filtered, r.URL.Query())
		w.Header().Set("Accept-Ranges", "items")
		w.Header().Set("X-Total-Count", strconv.Itoa(totalCount))
		if nextCursor != "" {
			w.Header().Set("X-Next-Cursor", nextCursor)
		}
		if (q.Get("q") != "" || q.Get("search") != "") && len(filtered) > 0 {
			if sc, ok := filtered[0]["_score"].(float64); ok {
				w.Header().Set("X-Search-Max-Score", fmt.Sprintf("%.2f", sc))
			}
		}
		if nextLink != "" {
			w.Header().Set("Link", nextLink)
		}

		slicedRange, isRange, isSatisfiable, rStart, rEnd := CheckItemsRangePagination(r, filteredFull, totalCount)
		if isRange {
			if !isSatisfiable {
				w.Header().Set("Content-Range", fmt.Sprintf("items */%d", totalCount))
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			}
			w.Header().Set("Content-Range", fmt.Sprintf("items %d-%d/%d", rStart, rEnd, totalCount))
			e.formatResponse(w, r, http.StatusPartialContent, nil, slicedRange)
			return
		}

		var templateBody any
		var templateHeaders map[string]string
		if t, ok := endpoint.Responses[http.StatusOK]; ok {
			templateBody = t.Body
			templateHeaders = endpointHeadersForStatus(endpoint, http.StatusOK)
			if templateHeaders == nil {
				templateHeaders = make(map[string]string)
			}
			if nextLink != "" {
				templateHeaders["Link"] = nextLink
			}
			templateHeaders["X-Total-Count"] = strconv.Itoa(totalCount)
		} else if defHdrs := endpointHeadersForStatus(endpoint, http.StatusOK); len(defHdrs) > 0 {
			templateHeaders = defHdrs
			if nextLink != "" {
				templateHeaders["Link"] = nextLink
			}
			templateHeaders["X-Total-Count"] = strconv.Itoa(totalCount)
		}
		if len(rawList) == 0 && templateBody != nil {
			if _, isSlice := templateBody.([]any); !isSlice {
				if _, isMapSlice := templateBody.([]map[string]any); !isMapSlice {
					e.formatResponse(w, r, http.StatusOK, templateHeaders, templateBody)
					return
				}
			}
		}

		if r.URL.Query().Get("_aggregate") != "" || r.URL.Query().Get("aggregate") != "" {
			aggExpr := r.URL.Query().Get("_aggregate")
			if aggExpr == "" {
				aggExpr = r.URL.Query().Get("aggregate")
			}
			agg := ComputeCollectionAggregates(filteredFull, aggExpr)
			e.formatResponse(w, r, http.StatusOK, templateHeaders, map[string]any{
				"data":      filtered,
				"aggregate": agg,
			})
			return
		}

		finalData := wrapEnvelopeIfNeeded(templateBody, filtered, totalCount, r.URL.Query(), nextCursor)
		e.formatResponse(w, r, http.StatusOK, templateHeaders, finalData)
		return
	}

	result, err := e.state.Get(ctx, collection, id)
	if err != nil {
		if err == shared.ErrNotFound {
			// Parent-scoped sub-resources must 404 on a miss instead of synthesizing.
			_, hasParent := ExtractSubResourceParent(endpoint.Path, r.URL.Path)
			// Synthesize a mock response only in demo mode (empty collection);
			// once the collection holds data a missing ID is a real 404.
			if !hasParent && !e.emptyStore.Load() && e.collectionIsEmpty(ctx, collection) {
				if status, template, ok := getMatchingTemplate(endpoint, r); ok {
					e.formatResponse(w, r, status, template.Headers, template.Body)
					return
				}
			}
			e.sendReqError(w, r, "NOT_FOUND", "Resource not found", http.StatusNotFound)
			return
		}
		e.sendReqError(w, r, "INTERNAL_ERROR", err.Error(), http.StatusInternalServerError)
		return
	}

	// Expiration check for TTL
	if IsExpired(result) {
		e.sendReqError(w, r, "NOT_FOUND", "Resource expired", http.StatusNotFound)
		return
	}

	// Soft-deleted check for single entity
	if IsRecordSoftDeleted(result) {
		q := r.URL.Query()
		if q.Get("include_deleted") != "true" && q.Get("with_trashed") != "true" && q.Get("_include_deleted") != "true" && q.Get("_with_trashed") != "true" {
			e.sendReqError(w, r, "NOT_FOUND", "Resource not found (soft-deleted)", http.StatusNotFound)
			return
		}
	}

	// Sub-resource parent ownership check
	if parent, hasParent := ExtractSubResourceParent(endpoint.Path, r.URL.Path); hasParent {
		if !VerifySubResourceParentMatch(result, parent) {
			e.sendReqError(w, r, "NOT_FOUND", "Resource does not belong to specified parent", http.StatusNotFound)
			return
		}
	}

	// Relational embedding & expansion (RFC 6.226)
	result = ApplyRelationalEmbedExpand(ctx, e.state, collection, result, r.URL.Query())

	// Sparse fieldsets for single entity (?_fields / ?_select / ?_omit)
	rq := r.URL.Query()
	if fieldFilter := firstNonEmptyQuery(rq, "_fields", "fields", "_select", "select"); fieldFilter != "" {
		resList := ApplySparseFieldsets([]map[string]any{result}, fieldFilter)
		if len(resList) > 0 {
			result = resList[0]
		}
	} else if omitFilter := firstNonEmptyQuery(rq, "_omit", "omit"); omitFilter != "" {
		resList := ApplySparseFieldsets([]map[string]any{result}, "-"+strings.ReplaceAll(omitFilter, ",", ",-"))
		if len(resList) > 0 {
			result = resList[0]
		}
	}

	e.formatResponse(w, r, http.StatusOK, endpointHeadersForStatus(endpoint, http.StatusOK), result)
}

func firstNonEmptyQuery(q map[string][]string, keys ...string) string {
	for _, k := range keys {
		if vals := q[k]; len(vals) > 0 && vals[0] != "" {
			return vals[0]
		}
	}
	return ""
}

func (e *RuntimeEngine) sendJSONParseError(w http.ResponseWriter, r *http.Request, err error) {
	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) {
		msg := fmt.Sprintf("Malformed JSON syntax at byte offset %d: %s", syntaxErr.Offset, syntaxErr.Error())
		e.sendReqError(w, r, "MALFORMED_JSON", msg, http.StatusBadRequest)
		return
	}
	e.sendReqError(w, r, "MALFORMED_JSON", err.Error(), http.StatusBadRequest)
}
