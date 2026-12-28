package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/mockctl-hq/mockctl/internal/shared"
)

// ansiYellow wraps text in a yellow ANSI badge unless NO_COLOR is set.
func ansiYellow(text string) string {
	if os.Getenv("NO_COLOR") != "" {
		return text
	}
	return "\x1b[33m" + text + "\x1b[0m"
}

// IsVerbose returns whether live verbose logging is active.
func (s *HeadlessServer) IsVerbose() bool {
	return s.verbose.Load()
}

// ToggleVerbose flips live verbose logging mode on and off.
func (s *HeadlessServer) ToggleVerbose() bool {
	for {
		cur := s.verbose.Load()
		if s.verbose.CompareAndSwap(cur, !cur) {
			return !cur
		}
	}
}

// DumpStateToStdout pretty-prints and atomically writes current in-memory collections to a snapshot file.
func (s *HeadlessServer) DumpStateToStdout() (string, error) {
	if s.memoryStore == nil {
		_, _ = io.WriteString(accessLogOut(), "\r\n{}\r\n")
		return "", nil
	}
	snap := s.memoryStore.GetSnapshot()
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return "", err
	}

	targetFile := s.opts.StateFile
	if targetFile == "" {
		targetFile = fmt.Sprintf("mockctl-snapshot-%s.json", s.now().Format("20060102-150405"))
	}
	if err := shared.WriteFileAtomic(targetFile, data, 0600); err != nil {
		return "", err
	}

	colCount := len(snap)
	recCount := 0
	for _, col := range snap {
		recCount += len(col)
	}

	timestamp := s.now().Format("15:04:05")
	_, _ = fmt.Fprintf(accessLogOut(), "\r\n📸 [%s] In-memory state snapshot dumped to '%s' (%d collections, %d records)\r\n",
		timestamp, targetFile, colCount, recCount)

	return targetFile, nil
}

// accessLogMiddleware formats concise or verbose live access log diagnostics.
func accessLogMiddleware(s *HeadlessServer) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/__mockctl/") || r.URL.Path == "/favicon.ico" {
				next.ServeHTTP(w, r)
				return
			}

			start := time.Now()
			var reqPreview string
			if r.Body != nil && r.Body != http.NoBody && (s.IsVerbose() || strings.EqualFold(s.opts.LogFormat, "json")) {
				buf, _ := io.ReadAll(io.LimitReader(r.Body, 2049))
				r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(buf), r.Body))
				if len(buf) > 2048 {
					reqPreview = string(buf[:2048]) + "...[truncated 2KB]"
				} else {
					reqPreview = string(buf)
				}
			}
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)
			duration := time.Since(start).Milliseconds()

			if s.IsVerbose() || strings.EqualFold(s.opts.LogFormat, "json") {
				respPreview := rec.bodyBuf.String()
				emitStructuredAccessLogWithHeaders(s.clockOrReal(), s.opts.LogFormat, s.IsVerbose(), s.endpoints, r, rec.status, rec.Header(), duration, reqPreview, respPreview)
			} else if !s.opts.Quiet {
				opID, summary := findEndpointMeta(s.endpoints, r.Method, r.URL.Path)
				meta := ""
				if opID != "" && summary != "" {
					meta = fmt.Sprintf(" [%s: %s]", shared.SanitizeANSI(opID), shared.SanitizeANSI(summary))
				} else if opID != "" {
					meta = fmt.Sprintf(" [%s]", shared.SanitizeANSI(opID))
				}
				depBadge := ""
				if rec.Header().Get("Deprecation") != "" || isEndpointDeprecated(s.endpoints, r.Method, r.URL.Path) {
					depBadge = " " + ansiYellow("⚠️ [Deprecated]")
				}
				statusText := http.StatusText(rec.status)
				_, _ = fmt.Fprintf(accessLogOut(), "[%s] %-6s %-30s %-3d %-14s (%dms)%s%s\n",
					s.now().Format("15:04:05"),
					shared.SanitizeANSI(r.Method),
					shared.SanitizeANSI(r.URL.Path),
					rec.status,
					statusText,
					duration,
					meta,
					depBadge,
				)
			}
		})
	}
}
