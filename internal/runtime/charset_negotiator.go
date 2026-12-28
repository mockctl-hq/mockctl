package runtime

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

// NegotiateCharset evaluates RFC 9110 Accept-Charset header.
// Returns ("utf-8", true) or ("iso-8859-1", true), or ("", false) if 406 Not Acceptable.
func NegotiateCharset(header string) (string, bool) {
	if header == "" {
		return "utf-8", true
	}

	qUTF8 := -1.0
	qISO := -1.0
	explicitUTF8 := false
	explicitISO := false
	starQ := -1.0

	for _, token := range strings.Split(header, ",") {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		parts := strings.Split(token, ";")
		name := strings.ToLower(strings.TrimSpace(parts[0]))
		q := 1.0
		if len(parts) > 1 {
			for _, p := range parts[1:] {
				p = strings.TrimSpace(p)
				if strings.HasPrefix(p, "q=") {
					if parsed, err := strconv.ParseFloat(strings.TrimPrefix(p, "q="), 64); err == nil {
						q = parsed
					}
				}
			}
		}

		switch name {
		case "*":
			starQ = q
		case "utf-8", "utf8":
			qUTF8 = q
			explicitUTF8 = true
		case "iso-8859-1", "latin1", "latin-1":
			qISO = q
			explicitISO = true
		}
	}

	if !explicitUTF8 {
		if starQ >= 0 {
			qUTF8 = starQ
		} else {
			qUTF8 = 0.0
		}
	}
	if !explicitISO {
		if starQ >= 0 {
			qISO = starQ
		} else {
			qISO = 0.0
		}
	}

	if qUTF8 <= 0 && qISO <= 0 {
		return "", false
	}

	if qISO > qUTF8 && qISO > 0 {
		return "iso-8859-1", true
	}
	if qUTF8 > 0 {
		return "utf-8", true
	}
	return "iso-8859-1", true
}

// TranscodeUTF8ToISO8859_1 converts UTF-8 bytes to ISO-8859-1 bytes replacing invalid runes with '?'.
func TranscodeUTF8ToISO8859_1(utf8Bytes []byte) []byte {
	runes := []rune(string(utf8Bytes))
	out := make([]byte, len(runes))
	for i, r := range runes {
		if r <= 0xFF {
			out[i] = byte(r)
		} else {
			out[i] = '?'
		}
	}
	return out
}

// WriteCharsetNotAcceptable sends RFC 9110 406 Not Acceptable for unsupported charsets.
func WriteCharsetNotAcceptable(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusNotAcceptable)
	payload := map[string]interface{}{
		"error":     "CHARSET_NOT_ACCEPTABLE",
		"message":   "Server cannot fulfill request with negotiated charsets. Supported: utf-8, iso-8859-1.",
		"supported": []string{"utf-8", "iso-8859-1"},
	}
	_ = json.NewEncoder(w).Encode(payload)
}
