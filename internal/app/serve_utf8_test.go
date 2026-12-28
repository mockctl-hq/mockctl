//go:build integration

package app

import (
	"strconv"
	"testing"
)

func TestServe_RFC9110_ContentLength_UTF8_MultiByte_Accuracy(t *testing.T) {
	const text = "नमस्ते दुनिया 🚀"
	spec := `
openapi: 3.0.3
info:
  title: UTF8 API
  version: 1.0.0
paths:
  /hello:
    get:
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  message:
                    type: string
              example:
                message: "` + text + `"
`
	base, _ := startServer(t, spec)
	resp, body := doRequest(t, "GET", base+"/hello", nil, nil)
	assertStatus(t, resp, 200)

	if got, want := resp.Header.Get("Content-Length"), strconv.Itoa(len(body)); got != want {
		t.Errorf("Content-Length %q does not match serialized byte length %q", got, want)
	}
	if !containsUTF8(body, text) {
		t.Errorf("expected multi-byte payload %q, got %s", text, string(body))
	}
}

func containsUTF8(body []byte, text string) bool {
	return len(body) >= len(text) && indexOf(string(body), text) >= 0
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
