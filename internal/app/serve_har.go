package app

import (
	"net/http"
	"strings"
	"time"
)

// ExportHAR converts recorded journal entries into standard W3C HAR 1.2 archive structure (capped at 1000 entries).
func ExportHAR(entries []RequestJournalEntry) map[string]any {
	const maxHAREntries = 1000
	if len(entries) > maxHAREntries {
		entries = entries[:maxHAREntries]
	}
	harEntries := make([]map[string]any, 0, len(entries))

	for _, e := range entries {
		var reqHeaders []map[string]string
		for k, vv := range e.Headers {
			reqHeaders = append(reqHeaders, map[string]string{
				"name":  k,
				"value": strings.Join(vv, ", "),
			})
		}
		var queryParams []map[string]string
		for k, vv := range e.Query {
			for _, v := range vv {
				queryParams = append(queryParams, map[string]string{
					"name":  k,
					"value": v,
				})
			}
		}
		if reqHeaders == nil {
			reqHeaders = []map[string]string{}
		}
		if queryParams == nil {
			queryParams = []map[string]string{}
		}

		respBody := ""
		respHeaders := []map[string]string{}
		respMime := "application/json"
		if e.Response != nil {
			respBody = e.Response.Body
			for k, vv := range e.Response.Headers {
				val := strings.Join(vv, ", ")
				respHeaders = append(respHeaders, map[string]string{"name": k, "value": val})
				if strings.EqualFold(k, "Content-Type") && val != "" {
					respMime = strings.Split(val, ";")[0]
				}
			}
		}

		statusText := http.StatusText(e.StatusCode)
		if statusText == "" {
			statusText = "Custom"
		}

		durationMs := e.DurationMs
		if durationMs == 0 {
			durationMs = 1
		}

		harEntries = append(harEntries, map[string]any{
			"startedDateTime": e.Timestamp.Format(time.RFC3339Nano),
			"time":            durationMs,
			"request": map[string]any{
				"method":      e.Method,
				"url":         e.Path,
				"httpVersion": "HTTP/1.1",
				"cookies":     []any{},
				"headers":     reqHeaders,
				"queryString": queryParams,
				"headersSize": -1,
				"bodySize":    int64(len(e.Body)),
			},
			"response": map[string]any{
				"status":      e.StatusCode,
				"statusText":  statusText,
				"httpVersion": "HTTP/1.1",
				"cookies":     []any{},
				"headers":     respHeaders,
				"content": map[string]any{
					"size":     int64(len(respBody)),
					"mimeType": respMime,
					"text":     respBody,
				},
				"headersSize": -1,
				"bodySize":    int64(len(respBody)),
			},
			"cache": map[string]any{},
			"timings": map[string]any{
				"send":    0,
				"wait":    durationMs,
				"receive": 0,
			},
		})
	}

	return map[string]any{
		"log": map[string]any{
			"version": "1.2",
			"creator": map[string]string{
				"name":    "mockctl",
				"version": "1.0.0",
			},
			"pages":   []any{},
			"entries": harEntries,
		},
	}
}
