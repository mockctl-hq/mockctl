//go:build integration

package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func newWebhookCapture(t *testing.T) (*httptest.Server, <-chan []byte) {
	t.Helper()
	ch := make(chan []byte, 8)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		select {
		case ch <- body:
		default:
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(ts.Close)
	return ts, ch
}

func waitWebhook(t *testing.T, ch <-chan []byte) []byte {
	t.Helper()
	select {
	case body := <-ch:
		return body
	case <-time.After(3 * time.Second):
		t.Fatal("expected webhook callback delivery, got none")
		return nil
	}
}

const callbackSpec = `
openapi: 3.0.3
info:
  title: Callback API
  version: 1.0.0
paths:
  /checkout:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                callbackUrl:
                  type: string
                notificationUrl:
                  type: string
      callbacks:
        paymentFailed:
          '{$request.body#/callbackUrl}':
            post:
              requestBody:
                content:
                  application/json:
                    schema:
                      type: object
                      properties:
                        event:
                          type: string
                    example:
                      event: paymentFailed
              responses:
                "200":
                  description: OK
        orderCompleted:
          '{$request.body#/callbackUrl}':
            post:
              requestBody:
                content:
                  application/json:
                    schema:
                      type: object
                      properties:
                        event:
                          type: string
                    example:
                      event: orderCompleted
              responses:
                "200":
                  description: OK
        notify:
          '{$request.body#/notificationUrl}':
            post:
              requestBody:
                content:
                  application/json:
                    schema:
                      type: object
                      properties:
                        event:
                          type: string
                    example:
                      event: notified
              responses:
                "200":
                  description: OK
      responses:
        "200":
          description: OK
`

func TestServe_OpenAPI_AsyncCallback_EventSelector(t *testing.T) {
	base, _ := startServer(t, callbackSpec)
	target, received := newWebhookCapture(t)

	resp, _ := doJSON(t, "POST", base+"/checkout", `{"callbackUrl":"`+target.URL+`"}`, map[string]string{
		"Prefer": "callback=paymentFailed",
	})
	if resp.StatusCode != 200 && resp.StatusCode != 201 {
		t.Fatalf("expected 200/201 from callback operation, got %d", resp.StatusCode)
	}

	var payload map[string]any
	if err := json.Unmarshal(waitWebhook(t, received), &payload); err != nil {
		t.Fatalf("decode callback payload: %v", err)
	}
	if payload["event"] != "paymentFailed" {
		t.Errorf("expected paymentFailed callback payload, got %v", payload)
	}
}

func TestServe_OpenAPI_Callback_DynamicRuntimeExpression_URL(t *testing.T) {
	base, _ := startServer(t, callbackSpec)
	target, received := newWebhookCapture(t)

	resp, _ := doJSON(t, "POST", base+"/checkout", `{"notificationUrl":"`+target.URL+`"}`, nil)
	if resp.StatusCode != 200 && resp.StatusCode != 201 {
		t.Fatalf("expected 200/201 from callback operation, got %d", resp.StatusCode)
	}

	var payload map[string]any
	if err := json.Unmarshal(waitWebhook(t, received), &payload); err != nil {
		t.Fatalf("decode callback payload: %v", err)
	}
	if payload["event"] != "notified" {
		t.Errorf("expected notify callback payload, got %v", payload)
	}
}
