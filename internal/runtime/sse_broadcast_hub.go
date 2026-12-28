package runtime

import (
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"
)

// SSEBroadcastHub tracks persistent SSE client connections by route (RFC 6.269).
type SSEBroadcastHub struct {
	mu          sync.RWMutex
	subscribers map[string]map[chan []byte]struct{}
}

// NewSSEBroadcastHub creates an isolated broadcast hub (Batch 4: was the
// process-global GlobalSSEHub, which leaked broadcasts across servers).
func NewSSEBroadcastHub() *SSEBroadcastHub {
	return &SSEBroadcastHub{subscribers: make(map[string]map[chan []byte]struct{})}
}

// Subscribe attaches a listener channel to an SSE endpoint path.
func (h *SSEBroadcastHub) Subscribe(routePath string) (chan []byte, func()) {
	cleanPath := "/" + strings.Trim(routePath, "/")
	ch := make(chan []byte, 32)

	h.mu.Lock()
	if h.subscribers[cleanPath] == nil {
		h.subscribers[cleanPath] = make(map[chan []byte]struct{})
	}
	h.subscribers[cleanPath][ch] = struct{}{}
	h.mu.Unlock()

	unsubscribe := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if subs, exists := h.subscribers[cleanPath]; exists {
			delete(subs, ch)
			if len(subs) == 0 {
				delete(h.subscribers, cleanPath)
			}
		}
	}

	return ch, unsubscribe
}

// Broadcast dispatches a live W3C SSE frame to all active route subscribers.
func (h *SSEBroadcastHub) Broadcast(routePath, event, rawData string) int {
	cleanPath := "/" + strings.Trim(routePath, "/")
	h.mu.RLock()
	defer h.mu.RUnlock()

	subs := h.subscribers[cleanPath]
	if len(subs) == 0 {
		for k, v := range h.subscribers {
			if strings.HasSuffix(k, cleanPath) || strings.HasSuffix(cleanPath, k) {
				subs = v
				break
			}
		}
	}

	if len(subs) == 0 {
		return 0
	}

	if event == "" {
		event = "message"
	}
	id := uuid.New().String()
	frame := fmt.Sprintf("event: %s\nid: %s\ndata: %s\n\n", event, id, rawData)
	frameBytes := []byte(frame)

	sentCount := 0
	for ch := range subs {
		select {
		case ch <- frameBytes:
			sentCount++
		default:
		}
	}
	return sentCount
}
