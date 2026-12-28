package api

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Hub tells the open pages that something changed. The messages carry no data, only what to read again.
type Hub struct {
	mu     sync.Mutex
	subs   map[chan string]bool
	closed bool
}

// NewHub returns a hub.
func NewHub() *Hub { return &Hub{subs: map[chan string]bool{}} }

const maxStreams = 64

// Send never waits: a page that does not keep up loses its stream and connects again.
func (h *Hub) Send(msg string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- msg:
		default:
			delete(h.subs, c)
			close(c)
		}
	}
}

// Close ends all streams.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for c := range h.subs {
		delete(h.subs, c)
		close(c)
	}
}

// ServeSSE streams until the page goes away or alive says that the session has ended.
func (h *Hub) ServeSSE(w http.ResponseWriter, r *http.Request, alive func() bool) {
	c := make(chan string, 64)
	h.mu.Lock()
	if h.closed || len(h.subs) >= maxStreams {
		h.mu.Unlock()
		http.Error(w, "too many streams", http.StatusServiceUnavailable)
		return
	}
	h.subs[c] = true
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.subs, c)
		h.mu.Unlock()
	}()
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no") // nginx: do not buffer
	fmt.Fprint(w, "retry: 3000\n: connected\n\n")
	beat := time.NewTicker(25 * time.Second)
	defer beat.Stop()
	for {
		if rc.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case msg, ok := <-c:
			if !ok {
				return
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", msg); err != nil {
				return
			}
		case <-beat.C:
			if !alive() {
				return
			}
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
		}
	}
}
