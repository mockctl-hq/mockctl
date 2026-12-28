package runtime

import (
	"bytes"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// ByteRange represents a parsed half-open or closed byte interval.
type ByteRange struct {
	Start int
	End   int
}

// HandleByteRanges evaluates the RFC 9110 Range header on 200 OK GET/HEAD responses.
// Supports single ranges and RFC 9110 multipart/byteranges multi-range requests.
// Returns processed bytes, HTTP status code, and whether the handler wrote and terminated (e.g. 416).
func HandleByteRanges(w http.ResponseWriter, r *http.Request, status int, serializedBytes []byte) ([]byte, int, bool) {
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || status != http.StatusOK || len(serializedBytes) == 0 {
		return serializedBytes, status, false
	}
	w.Header().Set("Accept-Ranges", "bytes")
	rangeHdr := r.Header.Get("Range")
	if !strings.HasPrefix(rangeHdr, "bytes=") {
		return serializedBytes, status, false
	}

	if ifRange := r.Header.Get("If-Range"); ifRange != "" {
		if !checkIfRange(ifRange, w) {
			// RFC 9110 Section 13.1.5: If-Range mismatch -> ignore Range, send full 200 OK
			return serializedBytes, status, false
		}
	}

	raw := strings.TrimPrefix(rangeHdr, "bytes=")
	total := len(serializedBytes)

	// Check for multiple ranges (comma-separated, RFC 9110 Section 14.1.2)
	if strings.Contains(raw, ",") {
		parts := strings.Split(raw, ",")
		var validRanges []ByteRange
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			s, e, ok := parseSingleRange(p, total)
			if ok && s < total {
				validRanges = append(validRanges, ByteRange{Start: s, End: e})
			}
		}
		if len(validRanges) == 0 {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", total))
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return nil, http.StatusRequestedRangeNotSatisfiable, true
		}
		if len(validRanges) == 1 {
			br := validRanges[0]
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", br.Start, br.End, total))
			return serializedBytes[br.Start : br.End+1], http.StatusPartialContent, false
		}

		origContentType := w.Header().Get("Content-Type")
		if origContentType == "" {
			origContentType = "application/json; charset=utf-8"
		}
		const boundary = "mockctl-range-boundary-42"
		var buf bytes.Buffer
		for _, br := range validRanges {
			buf.WriteString(fmt.Sprintf("--%s\r\n", boundary))
			buf.WriteString(fmt.Sprintf("Content-Type: %s\r\n", origContentType))
			buf.WriteString(fmt.Sprintf("Content-Range: bytes %d-%d/%d\r\n\r\n", br.Start, br.End, total))
			buf.Write(serializedBytes[br.Start : br.End+1])
			buf.WriteString("\r\n")
		}
		buf.WriteString(fmt.Sprintf("--%s--\r\n", boundary))

		w.Header().Del("Content-Range")
		w.Header().Set("Content-Type", fmt.Sprintf("multipart/byteranges; boundary=%s", boundary))
		return buf.Bytes(), http.StatusPartialContent, false
	}

	// Single range
	start, end, ok := parseSingleRange(raw, total)
	if !ok || start >= total {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", total))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return nil, http.StatusRequestedRangeNotSatisfiable, true
	}
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
	return serializedBytes[start : end+1], http.StatusPartialContent, false
}

func parseSingleRange(part string, total int) (int, int, bool) {
	sub := strings.Split(part, "-")
	if len(sub) != 2 {
		return 0, 0, false
	}
	sStr, eStr := strings.TrimSpace(sub[0]), strings.TrimSpace(sub[1])
	if sStr == "" && eStr == "" {
		return 0, 0, false
	}
	if sStr == "" {
		suffix, err := strconv.Atoi(eStr)
		if err != nil || suffix <= 0 {
			return 0, 0, false
		}
		start := total - suffix
		if start < 0 {
			start = 0
		}
		return start, total - 1, true
	}
	start, err := strconv.Atoi(sStr)
	if err != nil || start < 0 {
		return 0, 0, false
	}
	if eStr == "" {
		return start, total - 1, true
	}
	end, err := strconv.Atoi(eStr)
	if err != nil || end < start {
		return 0, 0, false
	}
	if end >= total {
		end = total - 1
	}
	return start, end, true
}

func checkIfRange(ifRange string, w http.ResponseWriter) bool {
	if ifRange == "" {
		return true
	}
	currentETag := w.Header().Get("ETag")
	if strings.HasPrefix(ifRange, "\"") || strings.HasPrefix(ifRange, "W/\"") {
		if strings.HasPrefix(ifRange, "W/") || strings.HasPrefix(currentETag, "W/") {
			return false
		}
		cTag := strings.Trim(currentETag, "\"")
		iTag := strings.Trim(ifRange, "\"")
		return cTag != "" && cTag == iTag
	}

	lastMod := w.Header().Get("Last-Modified")
	if lastMod != "" {
		tIf, err1 := http.ParseTime(ifRange)
		tMod, err2 := http.ParseTime(lastMod)
		if err1 == nil && err2 == nil {
			return tIf.Equal(tMod)
		}
	}
	return false
}
