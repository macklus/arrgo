package events

import "testing"

func TestPublishSubscribe(t *testing.T) {
	h := New()
	a, cancelA := h.Subscribe(4)
	b, cancelB := h.Subscribe(1)
	h.Publish(TopicQueue, 1)
	h.Publish(TopicQueue, 2) // b is full: dropped for b only
	if e := <-a; e.Data != 1 {
		t.Fatalf("a got %v", e)
	}
	if e := <-a; e.Data != 2 {
		t.Fatalf("a got %v", e)
	}
	if e := <-b; e.Data != 1 {
		t.Fatalf("b got %v", e)
	}
	cancelB()
	cancelB() // idempotent
	if h.Subscribers() != 1 {
		t.Fatalf("subscribers = %d", h.Subscribers())
	}
	cancelA()
	var nilHub *Hub
	nilHub.Publish(TopicQueue, nil) // no panic
}
