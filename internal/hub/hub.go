package hub

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Topic string

const (
	TopicPlay    Topic = "play"
	TopicDisplay Topic = "display"
	TopicAdmin   Topic = "admin"
)

type Event struct {
	Name string
	Data string
}

type Client struct {
	Topic  Topic
	TeamID int64  // > 0 for TopicPlay
	Locale string // "nl" or "en"
	Ch     chan Event
}

type Hub struct {
	mu           sync.RWMutex
	clients      map[Topic]map[*Client]struct{}
	teamRefCount map[int64]int
}

func New() *Hub {
	return &Hub{
		clients: map[Topic]map[*Client]struct{}{
			TopicPlay:    make(map[*Client]struct{}),
			TopicDisplay: make(map[*Client]struct{}),
			TopicAdmin:   make(map[*Client]struct{}),
		},
		teamRefCount: make(map[int64]int),
	}
}

// Subscribe registers a new SSE client and returns whether a team transitioned
// from offline to online (for TopicPlay).
func (h *Hub) Subscribe(topic Topic, teamID int64, locale string) (*Client, bool) {
	c := &Client{
		Topic:  topic,
		TeamID: teamID,
		Locale: locale,
		Ch:     make(chan Event, 128),
	}

	h.mu.Lock()
	h.clients[topic][c] = struct{}{}
	becameOnline := false
	if topic == TopicPlay && teamID > 0 {
		h.teamRefCount[teamID]++
		becameOnline = h.teamRefCount[teamID] == 1
	}
	h.mu.Unlock()

	return c, becameOnline
}

// Unsubscribe removes a client and returns whether a team transitioned from
// online to offline (for TopicPlay).
func (h *Hub) Unsubscribe(c *Client) bool {
	h.mu.Lock()
	delete(h.clients[c.Topic], c)
	becameOffline := false
	if c.Topic == TopicPlay && c.TeamID > 0 {
		h.teamRefCount[c.TeamID]--
		if h.teamRefCount[c.TeamID] <= 0 {
			delete(h.teamRefCount, c.TeamID)
			becameOffline = true
		}
	}
	h.mu.Unlock()
	return becameOffline
}

func (h *Hub) ConnectedTeamIDs() map[int64]bool {
	h.mu.RLock()
	defer h.mu.RUnlock()

	out := make(map[int64]bool, len(h.teamRefCount))
	for id, count := range h.teamRefCount {
		if count > 0 {
			out[id] = true
		}
	}
	return out
}

func (h *Hub) IsTeamConnected(teamID int64) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.teamRefCount[teamID] > 0
}

// Broadcast sends the same event to every client on a topic.
func (h *Hub) Broadcast(topic Topic, ev Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	for c := range h.clients[topic] {
		select {
		case c.Ch <- ev:
		default:
			// Drop if client buffer is full to never block the broadcast loop.
		}
	}
}

// BroadcastByLocale renders once per distinct locale present on the topic and
// fans out synchronously so all subscribers receive the payload together.
func (h *Hub) BroadcastByLocale(topic Topic, eventName string, render func(locale string) string) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	clients := h.clients[topic]
	if len(clients) == 0 {
		return
	}

	rendered := make(map[string]string, 2)
	for c := range clients {
		if _, ok := rendered[c.Locale]; !ok {
			rendered[c.Locale] = render(c.Locale)
		}
	}

	for c := range clients {
		select {
		case c.Ch <- Event{Name: eventName, Data: rendered[c.Locale]}:
		default:
		}
	}
}

// BroadcastPerClient renders personalized payloads per client (e.g. each team's
// own submitted answer when locking or syncing a question).
func (h *Hub) BroadcastPerClient(topic Topic, eventName string, render func(c *Client) string) {
	h.mu.RLock()
	snapshot := make([]*Client, 0, len(h.clients[topic]))
	for c := range h.clients[topic] {
		snapshot = append(snapshot, c)
	}
	h.mu.RUnlock()

	if len(snapshot) == 0 {
		return
	}

	payloads := make([]string, len(snapshot))
	for i, c := range snapshot {
		payloads[i] = render(c)
	}

	// Deliver all prepared payloads in one tight loop for simultaneous release.
	for i, c := range snapshot {
		select {
		case c.Ch <- Event{Name: eventName, Data: payloads[i]}:
		default:
		}
	}
}

// ServeSSE streams events from c.Ch to w until the request context ends.
func ServeSSE(w http.ResponseWriter, r *http.Request, c *Client) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	// Flush headers immediately so EventSource fires "open".
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev := <-c.Ch:
			writeSSEEvent(w, ev)
			flusher.Flush()
		}
	}
}

func writeSSEEvent(w http.ResponseWriter, ev Event) {
	if ev.Name != "" {
		_, _ = fmt.Fprintf(w, "event: %s\n", ev.Name)
	}
	// Multi-line HTML must emit a "data:" line for each newline per SSE spec.
	lines := strings.Split(ev.Data, "\n")
	for _, line := range lines {
		_, _ = fmt.Fprintf(w, "data: %s\n", line)
	}
	_, _ = fmt.Fprint(w, "\n")
}
