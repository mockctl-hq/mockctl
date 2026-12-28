package runtime

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// BuildPaginationLinks constructs RFC 8288 Link headers preserving all existing query filters (RFC 6.171).
func BuildPaginationLinks(cleanBase string, query url.Values, page, limit, totalCount int) string {
	if limit <= 0 || totalCount <= limit {
		return ""
	}

	totalPages := (totalCount + limit - 1) / limit
	var links []string

	buildLink := func(p int, rel string) string {
		q := url.Values{}
		for k, v := range query {
			q[k] = v
		}
		q.Set("page", strconv.Itoa(p))
		q.Set("limit", strconv.Itoa(limit))
		return fmt.Sprintf("<%s?%s>; rel=\"%s\"", cleanBase, q.Encode(), rel)
	}

	if page < totalPages {
		links = append(links, buildLink(page+1, "next"))
	}
	if page > 1 {
		links = append(links, buildLink(page-1, "prev"))
	}
	links = append(links, buildLink(1, "first"))
	links = append(links, buildLink(totalPages, "last"))

	return strings.Join(links, ", ")
}

// ResolveClientBaseURL extracts client-facing scheme and host per RFC 7239 and X-Forwarded-* headers (RFC 6.210).
func ResolveClientBaseURL(r *http.Request) string {
	if r == nil {
		return ""
	}
	proto := "http"
	host := r.Host

	// 1. Check standard RFC 7239 Forwarded header (e.g. Forwarded: proto=https;host=api.example.com)
	if fwd := r.Header.Get("Forwarded"); fwd != "" {
		for _, part := range strings.Split(fwd, ";") {
			kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
			if len(kv) == 2 {
				k := strings.ToLower(kv[0])
				v := strings.Trim(kv[1], "\"")
				if k == "proto" {
					proto = v
				} else if k == "host" {
					host = v
				}
			}
		}
		if host != "" {
			return proto + "://" + host
		}
	}

	// 2. Check legacy X-Forwarded-Proto and X-Forwarded-Host
	if p := r.Header.Get("X-Forwarded-Proto"); p != "" {
		proto = p
	} else if p := r.Header.Get("X-Forwarded-Scheme"); p != "" {
		proto = p
	} else if r.TLS != nil {
		proto = "https"
	}

	if h := r.Header.Get("X-Forwarded-Host"); h != "" {
		host = h
		if port := r.Header.Get("X-Forwarded-Port"); port != "" && !strings.Contains(host, ":") {
			if (proto == "http" && port != "80") || (proto == "https" && port != "443") {
				host = host + ":" + port
			}
		}
	}

	return proto + "://" + host
}

// SliceWithCursor evaluates ?after= / ?cursor= pagination and returns (slicedItems, nextCursor).
func SliceWithCursor(items []map[string]any, cursorID string, limit int) ([]map[string]any, string) {
	if len(items) == 0 {
		return []map[string]any{}, ""
	}
	startIdx := 0
	if cursorID != "" {
		found := false
		for i, doc := range items {
			if idVal, ok := doc["id"]; ok && idVal != nil && fmt.Sprint(idVal) == cursorID {
				startIdx = i + 1
				found = true
				break
			}
		}
		if !found {
			return []map[string]any{}, ""
		}
	}
	if startIdx >= len(items) {
		return []map[string]any{}, ""
	}
	if limit <= 0 {
		limit = len(items) - startIdx
	}
	endIdx := startIdx + limit
	hasMore := false
	if endIdx < len(items) {
		hasMore = true
	} else {
		endIdx = len(items)
	}
	sliced := items[startIdx:endIdx]
	nextCursor := ""
	if hasMore && len(sliced) > 0 && sliced[len(sliced)-1]["id"] != nil {
		nextCursor = fmt.Sprint(sliced[len(sliced)-1]["id"])
	}
	return sliced, nextCursor
}

// SliceWithBeforeCursor evaluates ?before= reverse cursor pagination and returns (slicedItems, prevCursor).
func SliceWithBeforeCursor(items []map[string]any, cursorID string, limit int) ([]map[string]any, string) {
	if len(items) == 0 {
		return []map[string]any{}, ""
	}
	endIdx := len(items)
	if cursorID != "" {
		found := false
		for i, doc := range items {
			if idVal, ok := doc["id"]; ok && idVal != nil && fmt.Sprint(idVal) == cursorID {
				endIdx = i
				found = true
				break
			}
		}
		if !found {
			return []map[string]any{}, ""
		}
	}
	if endIdx <= 0 {
		return []map[string]any{}, ""
	}
	if limit <= 0 || limit > endIdx {
		limit = endIdx
	}
	startIdx := endIdx - limit
	sliced := items[startIdx:endIdx]
	prevCursor := ""
	if startIdx > 0 && len(sliced) > 0 && sliced[0]["id"] != nil {
		prevCursor = fmt.Sprint(sliced[0]["id"])
	}
	return sliced, prevCursor
}

func resolveOffsetPagination(query url.Values, totalCount int) (page, limit, start int) {
	page = 1
	limit = totalCount
	if pStr := firstNonEmptyQuery(query, "page", "_page", "page[number]"); pStr != "" {
		if p, err := strconv.Atoi(pStr); err == nil {
			if p == 0 {
				page = 1
			} else if p > 0 {
				page = p
			}
		}
	}
	if lStr := firstNonEmptyQuery(query, "limit", "_limit", "per_page", "_per_page", "size", "_size", "page_size", "page[size]"); lStr != "" {
		if l, err := strconv.Atoi(lStr); err == nil && l > 0 {
			limit = l
		}
	} else if firstNonEmptyQuery(query, "after", "cursor", "_after", "_cursor", "before", "_before") != "" ||
		query.Has("after") || query.Has("cursor") || query.Has("before") {
		limit = 10
	}
	start = (page - 1) * limit
	if offStr := firstNonEmptyQuery(query, "offset", "_offset"); offStr != "" {
		if off, err := strconv.Atoi(offStr); err == nil && off >= 0 {
			start = off
			if limit > 0 {
				page = (start / limit) + 1
			}
		}
	}
	return page, limit, start
}
