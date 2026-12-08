package realtime

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"example.com/orbit/backend/internal/location"
	"github.com/coder/websocket"
)

const (
	maxClientMessageBytes = 4096
	sendQueueCapacity     = 32
	readIdleTimeout       = 90 * time.Second
	writeTimeout          = 5 * time.Second
	heartbeatInterval     = 25 * time.Second
)

type LocationReader interface {
	LatestForFriends(context.Context, string) ([]location.VisibleLocation, error)
	CanViewOwner(context.Context, string, string) (bool, error)
}

type Hub struct {
	tickets   *Service
	locations LocationReader
	instance  string
	now       func() time.Time

	mu      sync.RWMutex
	clients map[*client]struct{}
	done    chan struct{}
	once    sync.Once
}

type client struct {
	hub        *Hub
	connection *websocket.Conn
	identity   TicketIdentity
	cancel     context.CancelFunc
	subscribed atomic.Bool
	send       chan outbound
	closeOnce  sync.Once
}

type outbound struct {
	eventType string
	event     OutboxEvent
	nonce     string
}

type envelope struct {
	Version int       `json:"v"`
	Type    string    `json:"type"`
	EventID string    `json:"event_id"`
	SentAt  time.Time `json:"sent_at"`
	Payload any       `json:"payload"`
}

type clientMessage struct {
	Version int    `json:"v"`
	Type    string `json:"type"`
	Ticket  string `json:"ticket,omitempty"`
	Channel string `json:"channel,omitempty"`
	Nonce   string `json:"nonce,omitempty"`
}

func NewHub(tickets *Service, locations LocationReader, instanceID string, now func() time.Time) *Hub {
	if now == nil {
		now = time.Now
	}
	return &Hub{
		tickets:   tickets,
		locations: locations,
		instance:  strings.ToLower(instanceID),
		now:       now,
		clients:   make(map[*client]struct{}),
		done:      make(chan struct{}),
	}
}

// ConnectionCount returns the number of currently authenticated WebSocket
// connections without exposing per-user identifiers or subscribed channels.
func (h *Hub) ConnectionCount() int {
	if h == nil {
		return 0
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.tickets == nil || h.locations == nil {
		http.Error(w, "realtime unavailable", http.StatusServiceUnavailable)
		return
	}
	if r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
		http.Error(w, "invalid websocket request", http.StatusBadRequest)
		return
	}
	if r.Header.Get("Origin") != "" {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return
	}
	select {
	case <-h.done:
		http.Error(w, "realtime unavailable", http.StatusServiceUnavailable)
		return
	default:
	}

	connection, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		return
	}
	connection.SetReadLimit(maxClientMessageBytes)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	authCtx, authCancel := context.WithTimeout(ctx, 5*time.Second)
	message, err := readClientMessage(authCtx, connection)
	authCancel()
	if err != nil || message.Version != 1 || message.Type != "auth" || message.Ticket == "" {
		writeErrorAndClose(ctx, connection, "unauthorized")
		return
	}
	consumeCtx, consumeCancel := context.WithTimeout(ctx, 2*time.Second)
	identity, err := h.tickets.ConsumeTicket(consumeCtx, message.Ticket)
	consumeCancel()
	if err != nil || identity.InstanceID != h.instance {
		writeErrorAndClose(ctx, connection, "unauthorized")
		return
	}
	sessionCtx, sessionCancel := context.WithTimeout(ctx, 2*time.Second)
	active, err := h.tickets.SessionActive(sessionCtx, identity)
	sessionCancel()
	if err != nil || !active {
		writeErrorAndClose(ctx, connection, "unauthorized")
		return
	}

	connectionID, err := newUUID()
	if err != nil {
		_ = connection.Close(websocket.StatusInternalError, "unavailable")
		return
	}
	c := &client{
		hub:        h,
		connection: connection,
		identity:   identity,
		cancel:     cancel,
		send:       make(chan outbound, sendQueueCapacity),
	}
	h.add(c)
	defer func() {
		h.remove(c)
		c.close(websocket.StatusNormalClosure, "closed")
	}()

	readyID, err := newUUID()
	if err != nil {
		return
	}
	ready := envelope{
		Version: 1,
		Type:    "session.ready",
		EventID: readyID,
		SentAt:  h.now().UTC(),
		Payload: map[string]any{
			"connection_id": connectionID,
			"server_time":   h.now().UTC(),
		},
	}
	if err = writeEnvelope(ctx, connection, ready); err != nil {
		return
	}

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		c.writeLoop(ctx)
	}()
	c.readLoop(ctx)
	c.close(websocket.StatusNormalClosure, "closed")
	<-writerDone
}

func (h *Hub) Run(ctx context.Context, broker interface {
	Subscribe(context.Context) (<-chan OutboxEvent, error)
}) {
	for {
		select {
		case <-ctx.Done():
			h.Close()
			return
		case <-h.done:
			return
		default:
		}
		events, err := broker.Subscribe(ctx)
		if err != nil {
			if !waitRetry(ctx, h.done) {
				return
			}
			continue
		}
		for event := range events {
			h.Dispatch(event)
			select {
			case <-ctx.Done():
				h.Close()
				return
			case <-h.done:
				return
			default:
			}
		}
		h.disconnectAll(websocket.StatusTryAgainLater, "reconnect")
		if !waitRetry(ctx, h.done) {
			return
		}
	}
}

func (h *Hub) Dispatch(event OutboxEvent) {
	if h == nil || !validOutboxEvent(event) || strings.ToLower(event.InstanceID) != h.instance {
		return
	}
	h.mu.RLock()
	clients := make([]*client, 0, len(h.clients))
	for connected := range h.clients {
		if event.EventType == "sharing.revoked" {
			if event.ViewerID != nil && connected.identity.UserID == *event.ViewerID {
				clients = append(clients, connected)
			}
			continue
		}
		if event.EventType == "notification.created" {
			if event.ViewerID != nil && connected.identity.UserID == *event.ViewerID {
				clients = append(clients, connected)
			}
			continue
		}
		if connected.subscribed.Load() {
			clients = append(clients, connected)
		}
	}
	h.mu.RUnlock()
	for _, connected := range clients {
		connected.enqueue(outbound{eventType: event.EventType, event: event})
	}
}

func (h *Hub) Close() {
	h.once.Do(func() {
		close(h.done)
		h.disconnectAll(websocket.StatusGoingAway, "server shutdown")
	})
}

func (h *Hub) add(c *client) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
}

func (h *Hub) remove(c *client) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
}

func (h *Hub) disconnectAll(code websocket.StatusCode, reason string) {
	h.mu.RLock()
	clients := make([]*client, 0, len(h.clients))
	for connected := range h.clients {
		clients = append(clients, connected)
	}
	h.mu.RUnlock()
	for _, connected := range clients {
		connected.close(code, reason)
	}
}

func (c *client) enqueue(event outbound) {
	select {
	case c.send <- event:
	default:
		c.close(websocket.StatusTryAgainLater, "slow consumer")
	}
}

func (c *client) close(code websocket.StatusCode, reason string) {
	c.closeOnce.Do(func() {
		c.cancel()
		go func() {
			_ = c.connection.Close(code, reason)
		}()
	})
}

func (c *client) readLoop(ctx context.Context) {
	for {
		readCtx, cancel := context.WithTimeout(ctx, readIdleTimeout)
		message, err := readClientMessage(readCtx, c.connection)
		cancel()
		if err != nil {
			return
		}
		if message.Version != 1 {
			c.close(websocket.StatusPolicyViolation, "invalid message")
			return
		}
		switch message.Type {
		case "ping":
			if len(message.Nonce) == 0 || len(message.Nonce) > 64 {
				c.close(websocket.StatusPolicyViolation, "invalid message")
				return
			}
			c.enqueue(outbound{eventType: "pong", nonce: message.Nonce})
		case "subscribe":
			if message.Channel != "friends.latest" {
				c.close(websocket.StatusPolicyViolation, "channel not allowed")
				return
			}
			c.subscribed.Store(true)
			c.enqueue(outbound{eventType: "subscription.ready"})
		case "unsubscribe":
			if message.Channel != "friends.latest" {
				c.close(websocket.StatusPolicyViolation, "channel not allowed")
				return
			}
			c.subscribed.Store(false)
		default:
			c.close(websocket.StatusPolicyViolation, "invalid message")
			return
		}
	}
}

func (c *client) writeLoop(ctx context.Context) {
	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case event := <-c.send:
			if err := c.writeOutbound(ctx, event); err != nil {
				c.close(websocket.StatusPolicyViolation, "session ended")
				return
			}
		case <-ticker.C:
			if !c.sessionActive(ctx) {
				c.close(websocket.StatusPolicyViolation, "session ended")
				return
			}
			pingCtx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := c.connection.Ping(pingCtx)
			cancel()
			if err != nil {
				c.close(websocket.StatusGoingAway, "heartbeat timeout")
				return
			}
		}
	}
}

func (c *client) writeOutbound(ctx context.Context, event outbound) error {
	if !c.sessionActive(ctx) {
		return ErrInvalidTicket
	}
	eventID := event.event.EventID
	if eventID == "" {
		var err error
		eventID, err = newUUID()
		if err != nil {
			return err
		}
	}
	var payload any
	switch event.eventType {
	case "sharing.revoked":
		if event.event.ViewerID == nil || event.event.GrantRevision == nil ||
			*event.event.ViewerID != c.identity.UserID {
			return nil
		}
		payload = map[string]any{
			"owner_id":       event.event.OwnerID,
			"grant_revision": *event.event.GrantRevision,
		}
	case "notification.created":
		if event.event.ViewerID == nil ||
			*event.event.ViewerID != c.identity.UserID ||
			!validUUID(event.event.NotificationID) {
			return nil
		}
		// Notification contents remain in the recipient-authorized inbox API.
		// WS exposes only the opaque row identifier.
		payload = map[string]string{"notification_id": event.event.NotificationID}
	case "location.changed":
		items, err := c.latestForOwner(ctx, event.event.OwnerID)
		if err != nil {
			return err
		}
		var latest *location.VisibleLocation
		for i := range items {
			if items[i].OwnerID == event.event.OwnerID {
				item := items[i]
				latest = &item
				break
			}
		}
		if latest == nil {
			allowed, err := c.hub.locations.CanViewOwner(ctx, c.identity.UserID, event.event.OwnerID)
			if err != nil {
				return err
			}
			if !allowed {
				return nil
			}
			if !c.sessionActive(ctx) {
				return ErrInvalidTicket
			}
			payload = map[string]any{"owner_id": event.event.OwnerID}
			event.eventType = "location.removed"
		} else {
			// Re-fetch immediately before writing so grant and battery scopes are current.
			items, err = c.latestForOwner(ctx, event.event.OwnerID)
			if err != nil {
				return err
			}
			latest = nil
			for i := range items {
				if items[i].OwnerID == event.event.OwnerID {
					item := items[i]
					latest = &item
					break
				}
			}
			if latest == nil {
				return nil
			}
			if !c.sessionActive(ctx) {
				return ErrInvalidTicket
			}
			payload = latest
			event.eventType = "location.updated"
		}
	case "pong":
		payload = map[string]any{"nonce": event.nonce}
	case "subscription.ready":
		payload = map[string]any{"channel": "friends.latest"}
	default:
		return nil
	}
	out := envelope{
		Version: 1, Type: event.eventType, EventID: eventID,
		SentAt: c.hub.now().UTC(), Payload: payload,
	}
	writeCtx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return writeEnvelope(writeCtx, c.connection, out)
}

func (c *client) latestForOwner(ctx context.Context, ownerID string) ([]location.VisibleLocation, error) {
	queryCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return c.hub.locations.LatestForFriends(queryCtx, c.identity.UserID)
}

func (c *client) sessionActive(ctx context.Context) bool {
	checkCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	active, err := c.hub.tickets.SessionActive(checkCtx, c.identity)
	return err == nil && active
}

func readClientMessage(ctx context.Context, connection *websocket.Conn) (clientMessage, error) {
	messageType, data, err := connection.Read(ctx)
	if err != nil {
		return clientMessage{}, err
	}
	if messageType != websocket.MessageText || len(data) == 0 || len(data) > maxClientMessageBytes {
		return clientMessage{}, errors.New("invalid websocket message")
	}
	var message clientMessage
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&message); err != nil {
		return clientMessage{}, err
	}
	var trailing any
	if err = decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return clientMessage{}, errors.New("trailing websocket message data")
	}
	return message, nil
}

func writeEnvelope(ctx context.Context, connection *websocket.Conn, event envelope) error {
	encoded, err := json.Marshal(event)
	if err != nil {
		return err
	}
	return connection.Write(ctx, websocket.MessageText, encoded)
}

func writeErrorAndClose(ctx context.Context, connection *websocket.Conn, code string) {
	eventID, err := newUUID()
	if err == nil {
		_ = writeEnvelope(ctx, connection, envelope{
			Version: 1, Type: "error", EventID: eventID, SentAt: time.Now().UTC(),
			Payload: map[string]any{"code": code, "request_id": eventID},
		})
	}
	_ = connection.Close(websocket.StatusPolicyViolation, "unauthorized")
}

func newUUID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	encoded := make([]byte, 36)
	hex.Encode(encoded[0:8], value[0:4])
	encoded[8] = '-'
	hex.Encode(encoded[9:13], value[4:6])
	encoded[13] = '-'
	hex.Encode(encoded[14:18], value[6:8])
	encoded[18] = '-'
	hex.Encode(encoded[19:23], value[8:10])
	encoded[23] = '-'
	hex.Encode(encoded[24:36], value[10:16])
	return string(encoded), nil
}

func waitRetry(ctx context.Context, done <-chan struct{}) bool {
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-done:
		return false
	case <-timer.C:
		return true
	}
}
