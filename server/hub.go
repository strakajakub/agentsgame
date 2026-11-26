package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// The live channel only carries topic names ("public", "faction:3", "me", ...).
// Clients refetch the data through authorized API calls, so no secret ever travels over a broadcast.

type wsClient struct {
	eventID  int64
	playerID int64 // 0 = screen / public viewer
	send     chan []byte
}

type Hub struct {
	mu      sync.Mutex
	clients map[*wsClient]struct{}
}

func newHub() *Hub { return &Hub{clients: map[*wsClient]struct{}{}} }

// publish sends a topic to clients of an event. allowed == nil means everybody in the event,
// otherwise only players whose id is in the set (screens excluded).
func (h *Hub) publish(eventID int64, topic string, allowed map[int64]bool) {
	msg, _ := json.Marshal(map[string]string{"t": topic})
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if c.eventID != eventID {
			continue
		}
		if allowed != nil && !allowed[c.playerID] {
			continue
		}
		select {
		case c.send <- msg:
		default:
		}
	}
}

func (h *Hub) publishTo(eventID int64, topic string, playerIDs ...int64) {
	set := map[int64]bool{}
	for _, id := range playerIDs {
		set[id] = true
	}
	h.publish(eventID, topic, set)
}

func (a *App) handleWS(w http.ResponseWriter, r *http.Request) {
	c := &wsClient{send: make(chan []byte, 32)}
	if p, ok := a.playerFromRequest(r); ok {
		c.eventID, c.playerID = p.EventID, p.ID
	} else {
		id, err := strconv.ParseInt(r.URL.Query().Get("event"), 10, 64)
		if err != nil {
			http.Error(w, "missing event", http.StatusBadRequest)
			return
		}
		c.eventID = id
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: a.wsOrigins})
	if err != nil {
		log.Printf("ws accept: %v", err)
		return
	}
	defer conn.CloseNow()

	a.hub.mu.Lock()
	a.hub.clients[c] = struct{}{}
	a.hub.mu.Unlock()
	defer func() {
		a.hub.mu.Lock()
		delete(a.hub.clients, c)
		a.hub.mu.Unlock()
	}()

	ctx := conn.CloseRead(r.Context())
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		var msg []byte
		select {
		case <-ctx.Done():
			return
		case msg = <-c.send:
		case <-ping.C:
			msg = []byte(`{"t":"ping"}`)
		}
		wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := conn.Write(wctx, websocket.MessageText, msg)
		cancel()
		if err != nil {
			return
		}
	}
}
