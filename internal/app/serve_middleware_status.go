package app

import (
	"bufio"
	"net"
	"net/http"
)

type statusOverrideWriter struct {
	http.ResponseWriter
	overrideStatus int
	wroteHeader    bool
}

func (w *statusOverrideWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	if w.overrideStatus > 0 {
		if isBodylessStatus(w.overrideStatus) {
			// RFC 9110: 204/205/304 responses must not carry representation metadata.
			w.ResponseWriter.Header().Del("Content-Type")
			w.ResponseWriter.Header().Del("Content-Length")
			w.ResponseWriter.Header().Del("Content-Encoding")
			w.ResponseWriter.Header().Del("Transfer-Encoding")
		}
		w.ResponseWriter.WriteHeader(w.overrideStatus)
	} else {
		w.ResponseWriter.WriteHeader(status)
	}
}

func (w *statusOverrideWriter) Write(p []byte) (int, error) {
	if w.overrideStatus > 0 && isBodylessStatus(w.overrideStatus) {
		if !w.wroteHeader {
			w.WriteHeader(w.overrideStatus)
		}
		return len(p), nil // discard payload for bodyless statuses
	}
	return w.ResponseWriter.Write(p)
}

func isBodylessStatus(status int) bool {
	return status == http.StatusNoContent || status == http.StatusResetContent || status == http.StatusNotModified
}

func (w *statusOverrideWriter) Flush() { forwardFlush(w.ResponseWriter) }

func (w *statusOverrideWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return forwardHijack(w.ResponseWriter)
}

func (w *statusOverrideWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
