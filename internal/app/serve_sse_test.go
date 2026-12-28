//go:build integration

package app

import (
	"bufio"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

const sseSpec = `
openapi: 3.0.3
info:
  title: SSE API
  version: 1.0.0
paths:
  /events:
    get:
      responses:
        "200":
          description: OK
          content:
            text/event-stream:
              schema:
                type: string
`

func TestServe_SSE_Deterministic_FrameCount_And_Pacing(t *testing.T) {
	base, _ := startServer(t, sseSpec)

	start := time.Now()
	resp, body := doRequest(t, "GET", base+"/events", nil, map[string]string{
		"Accept": "text/event-stream",
		"Prefer": "sse-count=3, sse-interval=20ms",
	})
	elapsed := time.Since(start)

	assertStatus(t, resp, 200)
	text := string(body)
	if frames := strings.Count(text, "data: "); frames != 4 { // 3 chunks + [DONE]
		t.Errorf("expected 3 data frames + [DONE], got %d: %s", frames, text)
	}
	if !strings.Contains(text, "data: [DONE]") {
		t.Errorf("expected [DONE] terminator, got %s", text)
	}
	if elapsed < 40*time.Millisecond {
		t.Errorf("expected paced streaming (~2x20ms), took %v", elapsed)
	}
}

func TestServe_SSE_LiveChunkStreaming(t *testing.T) {
	base, _ := startServer(t, sseSpec)

	req, err := http.NewRequest("GET", base+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("sse request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	frames := 0
	var firstFrame, lastFrame time.Time
	sawDone := false
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			frames++
			now := time.Now()
			if firstFrame.IsZero() {
				firstFrame = now
			}
			lastFrame = now
			if strings.Contains(line, "[DONE]") {
				sawDone = true
			}
		}
	}
	if frames < 2 {
		t.Errorf("expected multiple streamed frames, got %d", frames)
	}
	if !sawDone {
		t.Error("expected [DONE] terminator")
	}
	if frames >= 2 && lastFrame.Sub(firstFrame) < 20*time.Millisecond {
		t.Errorf("expected frames delivered over time, span=%v", lastFrame.Sub(firstFrame))
	}
}

func TestServe_SSE_LastEventID_Resumption(t *testing.T) {
	base, _ := startServer(t, sseSpec)

	resp, body := doRequest(t, "GET", base+"/events", nil, map[string]string{
		"Accept":        "text/event-stream",
		"Last-Event-ID": "10",
	})
	assertStatus(t, resp, 200)

	ids := regexp.MustCompile(`id: (\d+)`).FindAllStringSubmatch(string(body), -1)
	if len(ids) == 0 {
		t.Fatalf("expected id-tagged frames, got %s", string(body))
	}
	if ids[0][1] != "11" {
		t.Errorf("expected resumption to start at id 11, got %s", ids[0][1])
	}
}
