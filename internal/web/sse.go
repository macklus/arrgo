package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/kit/events"
)

// adminTopics are the events only administrators receive (health results carry the errors of
// sources and clients, which the API also keeps to admins).
var adminTopics = map[string]bool{events.TopicHealth: true}

// ssePing is how often the stream is kept alive and its session checked again.
var ssePing = 25 * time.Second

// sse streams hub events to the browser as Server-Sent Events. Each event is named by its
// topic so pages can listen with hx-trigger="sse:<topic>" style handlers or EventSource.
func (s *Server) sse(c *echo.Context) error {
	w := c.Response()
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	ch, cancel := s.Events.Subscribe(64)
	defer cancel()
	fmt.Fprint(w, "retry: 5000\n\n")
	if err := rc.Flush(); err != nil {
		return nil
	}
	ping := time.NewTicker(ssePing)
	defer ping.Stop()
	ctx := c.Request().Context()
	admin := auth.Role(currentUser(c).Role).Can(auth.RoleAdmin)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ping.C:
			// The stream outlives the check made when it opened: a user disabled, logged out
			// elsewhere or whose password changed stops receiving.
			if s.authMode(ctx) != AuthOpen {
				if _, ok := s.sessionUser(ctx); !ok {
					return nil
				}
			}
			fmt.Fprint(w, ": ping\n\n")
		case e, ok := <-ch:
			if !ok {
				return nil
			}
			if adminTopics[e.Topic] && !admin {
				continue
			}
			b, _ := json.Marshal(e.Data)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Topic, b)
		}
		if err := rc.Flush(); err != nil {
			return nil
		}
	}
}
