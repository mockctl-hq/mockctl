package app

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/mockctl-hq/mockctl/internal/runtime"
)

// selectAcceptEncoding evaluates RFC 9110 Section 12.5.3 Accept-Encoding quality values for gzip/deflate.
func selectAcceptEncoding(header string) (encoding string, mustCompress bool, allowCompress bool, acceptable bool) {
	if header == "" {
		return "", false, false, true
	}

	qGzip := 0.0
	qDeflate := 0.0
	qIdentity := 1.0
	explicitGzip := false
	explicitDeflate := false
	explicitIdentity := false
	starQ := -1.0

	for _, token := range strings.Split(header, ",") {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		parts := strings.Split(token, ";")
		name := strings.ToLower(strings.TrimSpace(parts[0]))
		q := 1.0
		for _, p := range parts[1:] {
			p = strings.TrimSpace(p)
			if strings.HasPrefix(p, "q=") {
				if parsed, err := strconv.ParseFloat(strings.TrimPrefix(p, "q="), 64); err == nil {
					q = parsed
				}
			}
		}

		switch name {
		case "*":
			starQ = q
		case "gzip":
			qGzip = q
			explicitGzip = true
		case "deflate":
			qDeflate = q
			explicitDeflate = true
		case "identity":
			qIdentity = q
			explicitIdentity = true
		}
	}

	if !explicitGzip && starQ >= 0 {
		qGzip = starQ
	}
	if !explicitDeflate && starQ >= 0 {
		qDeflate = starQ
	}
	if !explicitIdentity && starQ >= 0 {
		qIdentity = starQ
	}

	bestEnc := ""
	bestQ := 0.0
	if qGzip > 0 {
		bestEnc = "gzip"
		bestQ = qGzip
	}
	if qDeflate > bestQ {
		bestEnc = "deflate"
		bestQ = qDeflate
	}

	if bestQ <= 0 && qIdentity <= 0 {
		return "", false, false, false
	}

	if qIdentity <= 0 && bestQ > 0 {
		return bestEnc, true, true, true
	}

	return bestEnc, false, bestQ > 0, true
}

// rejectUnacceptableEncodingMiddleware enforces Accept-Encoding: identity;q=0 -> 406 even when --no-gzip is active (RFC 6.292).
func rejectUnacceptableEncodingMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			runtime.MergeVaryHeader(w, "Accept-Encoding")
			_, _, _, acceptable := selectAcceptEncoding(r.Header.Get("Accept-Encoding"))
			if !acceptable {
				writeEncodingNotAcceptable(w)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func writeEncodingNotAcceptable(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotAcceptable)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":               "ENCODING_NOT_ACCEPTABLE",
		"message":             "Server cannot fulfill request with negotiated content encodings. Identity encoding is explicitly forbidden (q=0).",
		"supported_encodings": []string{"gzip", "deflate", "identity"},
	})
}

// mockctlGzipMiddleware enforces minimum size threshold (256B) and binary media bypass (RFC 6.141, 6.292).
func mockctlGzipMiddleware(level int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			runtime.MergeVaryHeader(w, "Accept-Encoding")

			acceptEncoding := r.Header.Get("Accept-Encoding")
			enc, mustCompress, allowCompress, acceptable := selectAcceptEncoding(acceptEncoding)

			if !acceptable {
				writeEncodingNotAcceptable(w)
				return
			}

			if (!allowCompress && !mustCompress) || isStreamingRequest(r) {
				next.ServeHTTP(w, r)
				return
			}

			rec := &gzipBufferedRecorder{
				ResponseWriter: w,
				buf:            &bytes.Buffer{},
				statusCode:     http.StatusOK,
			}
			next.ServeHTTP(rec, r)
			if rec.hijacked {
				return
			}

			cType := strings.ToLower(rec.Header().Get("Content-Type"))
			isBinary := isPrecompressedMedia(cType)

			rawBytes := rec.buf.Bytes()
			if !mustCompress && (isBinary || len(rawBytes) < 256 || strings.Contains(cType, "text/event-stream")) {
				rec.writeHeaderOnce()
				_, _ = w.Write(rawBytes)
				return
			}

			w.Header().Set("Content-Encoding", enc)
			w.Header().Del("Content-Length")
			rec.writeHeaderOnce()

			if enc == "deflate" {
				zw, err := zlib.NewWriterLevel(w, level)
				if err != nil {
					zw = zlib.NewWriter(w)
				}
				_, _ = zw.Write(rawBytes)
				_ = zw.Close()
				return
			}

			gz, err := gzip.NewWriterLevel(w, level)
			if err != nil {
				gz = gzip.NewWriter(w)
			}
			_, _ = gz.Write(rawBytes)
			_ = gz.Close()
		})
	}
}

func isPrecompressedMedia(contentType string) bool {
	if strings.HasPrefix(contentType, "image/") ||
		strings.HasPrefix(contentType, "video/") ||
		strings.HasPrefix(contentType, "audio/") {
		return true
	}
	if strings.Contains(contentType, "application/zip") ||
		strings.Contains(contentType, "application/gzip") ||
		strings.Contains(contentType, "application/x-tar") ||
		strings.Contains(contentType, "application/x-bzip2") {
		return true
	}
	return false
}

type gzipBufferedRecorder struct {
	http.ResponseWriter
	buf         *bytes.Buffer
	statusCode  int
	wroteHeader bool
	hijacked    bool
}

func (r *gzipBufferedRecorder) WriteHeader(code int) {
	if !r.wroteHeader {
		r.statusCode = code
	}
}

func (r *gzipBufferedRecorder) Write(b []byte) (int, error) {
	return r.buf.Write(b)
}

func (r *gzipBufferedRecorder) Flush() { forwardFlush(r.ResponseWriter) }

func (r *gzipBufferedRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	r.hijacked = true
	return forwardHijack(r.ResponseWriter)
}

func (r *gzipBufferedRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *gzipBufferedRecorder) writeHeaderOnce() {
	if !r.wroteHeader && !r.hijacked {
		r.wroteHeader = true
		r.ResponseWriter.WriteHeader(r.statusCode)
	}
}
