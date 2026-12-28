package app

import (
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mockctl-hq/mockctl/internal/runtime"
	"github.com/mockctl-hq/mockctl/internal/shared"
)

var registerStaticMIMETypesOnce sync.Once

// registerStaticMIMETypes registers static-asset MIME types exactly once
// (Batch 5: replaces the package init() side effect, PKS-028 §2.1).
func registerStaticMIMETypes() {
	registerStaticMIMETypesOnce.Do(func() {
		_ = mime.AddExtensionType(".wasm", "application/wasm")
		_ = mime.AddExtensionType(".mjs", "text/javascript; charset=utf-8")
		_ = mime.AddExtensionType(".js", "text/javascript; charset=utf-8")
		_ = mime.AddExtensionType(".woff2", "font/woff2")
		_ = mime.AddExtensionType(".woff", "font/woff")
		_ = mime.AddExtensionType(".webp", "image/webp")
		_ = mime.AddExtensionType(".svg", "image/svg+xml")
		_ = mime.AddExtensionType(".json", "application/json")
	})
}

// NewStaticFallbackHandler creates a filesystem handler for serving static assets and
// SPA single-page application fallback when mock routes do not match.
func NewStaticFallbackHandler(staticDir string, spa bool, next http.Handler) http.Handler {
	registerStaticMIMETypes()
	cleanDir := filepath.Clean(staticDir)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Static assets are only served for read-only GET and HEAD requests
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if next != nil {
				next.ServeHTTP(w, r)
				return
			}
			http.NotFound(w, r)
			return
		}

		relPath := filepath.Clean(filepath.FromSlash(r.URL.Path))
		if strings.HasPrefix(relPath, string(filepath.Separator)) {
			relPath = relPath[1:]
		}

		fullPath, pathErr := shared.ResolveContainedPath(cleanDir, relPath)
		if pathErr != nil {
			if next != nil {
				next.ServeHTTP(w, r)
				return
			}
			http.NotFound(w, r)
			return
		}

		info, err := os.Stat(fullPath) // #nosec G703 -- fullPath is contained under static root by ResolveContainedPath
		if err == nil {
			if info.IsDir() {
				// Directory: check if index.html exists inside
				indexFile := filepath.Join(fullPath, "index.html")
				if idxInfo, idxErr := os.Stat(indexFile); idxErr == nil { // #nosec G703 -- indexFile is joined under the contained directory
					if checkConditionalCache(w, r, idxInfo) {
						return
					}
					http.ServeFile(w, r, indexFile) // #nosec G703 -- indexFile is joined under the contained directory
					return
				}
				// Directory without index.html -> pass to next or 404
				if next != nil {
					next.ServeHTTP(w, r)
					return
				}
				http.NotFound(w, r)
				return
			}

			// Regular static file exists -> check conditional caching (RFC 6.178)
			if checkConditionalCache(w, r, info) {
				return
			}
			http.ServeFile(w, r, fullPath) // #nosec G703 -- fullPath is contained under static root by ResolveContainedPath
			return
		}

		// File does not exist on disk
		if spa {
			// Single Page Application HTML5 History Mode rewrite
			acceptsHTML := strings.Contains(r.Header.Get("Accept"), "text/html")
			hasNoExt := filepath.Ext(relPath) == ""
			if acceptsHTML && hasNoExt {
				spaIndex := filepath.Join(cleanDir, "index.html")
				if resolved, rErr := filepath.EvalSymlinks(spaIndex); rErr == nil {
					spaIndex = resolved
				}
				if _, statErr := os.Stat(spaIndex); statErr == nil {
					http.ServeFile(w, r, spaIndex)
					return
				}
			}
		}

		// Delegate to next fallback handler (e.g. reverse proxy or 404)
		if next != nil {
			next.ServeHTTP(w, r)
			return
		}

		http.NotFound(w, r)
	})
}

// checkConditionalCache evaluates RFC 7232 / RFC 9111 If-None-Match and If-Modified-Since conditional caching.
func checkConditionalCache(w http.ResponseWriter, r *http.Request, info os.FileInfo) bool {
	etag := fmt.Sprintf(`W/"%d-%d"`, info.Size(), info.ModTime().Unix())
	w.Header().Set("ETag", etag)
	w.Header().Set("Last-Modified", info.ModTime().UTC().Format(http.TimeFormat))

	// RFC 9111 Section 5.2: Client revalidation directives bypass conditional caching
	cc := r.Header.Get("Cache-Control")
	pragma := r.Header.Get("Pragma")
	if strings.Contains(cc, "no-cache") || strings.Contains(cc, "max-age=0") || strings.Contains(pragma, "no-cache") {
		return false
	}

	if match := r.Header.Get("If-None-Match"); match != "" {
		if match == "*" || match == etag || strings.Contains(match, etag) || strings.Trim(match, "W/") == strings.Trim(etag, "W/") {
			runtime.CleanseRepresentationHeaders(w.Header())
			w.WriteHeader(http.StatusNotModified)
			return true
		}
	}

	if ims := r.Header.Get("If-Modified-Since"); ims != "" {
		if t, err := http.ParseTime(ims); err == nil {
			if !t.After(time.Now().UTC().Add(time.Second)) && !info.ModTime().After(t.Add(time.Second)) {
				runtime.CleanseRepresentationHeaders(w.Header())
				w.WriteHeader(http.StatusNotModified)
				return true
			}
		}
	}
	return false
}
