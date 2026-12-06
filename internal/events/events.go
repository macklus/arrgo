// Package events is an in-process publish/subscribe hub. The web streams it to browsers
// over SSE (/events) and components use it to react to each other (new items → decider).
package events

import (
	"sync"
)

// Topics published by arrgo.
const (
	TopicQueue    = "queue"    // a job changed state or progress
	TopicItems    = "items"    // new items were indexed
	TopicLibrary  = "library"  // library changed (add, import, scan)
	TopicNotice   = "notice"   // a message for the users
	TopicHealth   = "health"   // health check result changed
	TopicRequests = "requests" // a user request changed
)

// Event is one message on the hub.
type Event struct {
	Topic string `json:"topic"`
	Data  any    `json:"data,omitempty"`
}

// Hub fans events out to subscribers. Slow subscribers lose events instead of blocking.
type Hub struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

// New returns an empty hub.
func New() *Hub { return &Hub{subs: map[chan Event]struct{}{}} }

// Subscribe returns a channel of events and a function that cancels the subscription.
func (h *Hub) Subscribe(buffer int) (<-chan Event, func()) {
	ch := make(chan Event, buffer)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subs, ch)
			h.mu.Unlock()
			close(ch)
		})
	}
}

// Publish sends an event to every subscriber without blocking.
func (h *Hub) Publish(topic string, data any) {
	if h == nil {
		return
	}
	e := Event{Topic: topic, Data: data}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- e:
		default: // subscriber is behind: drop
		}
	}
}

// Subscribers returns the number of active subscribers.
func (h *Hub) Subscribers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}
