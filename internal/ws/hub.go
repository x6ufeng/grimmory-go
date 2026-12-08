// Package ws implements a minimal STOMP-over-WebSocket broker compatible
// with the Angular @stomp/rx-stomp client used by Grimmory.
//
// Supported client frames: CONNECT/STOMP, SUBSCRIBE, UNSUBSCRIBE, DISCONNECT, SEND (ignored).
// Server frames: CONNECTED, MESSAGE, ERROR.
// Destinations used by the UI: /user/queue/task-progress, /user/queue/book-add, etc.
// This is a compatible subset, not a full Spring broker. book-add is filtered by
// library assignment; bookdrop-file by admin/manageLibrary; session-revoked uses SendJSONToUser.
package ws

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Hub fans out STOMP MESSAGE frames to subscribed clients.
type Hub struct {
	mu             sync.RWMutex
	clients        map[*client]struct{}
	OriginPatterns []string
}

type client struct {
	conn    *websocket.Conn
	subsMu  sync.RWMutex
	subs    map[string]string // id -> destination
	writeMu sync.Mutex
	userID  int64
}

func NewHub() *Hub {
	return &Hub{clients: map[*client]struct{}{}}
}

// AuthFunc validates CONNECT Authorization / login headers.
// Returning ok=false rejects the socket after CONNECT.
type AuthFunc func(headers map[string]string) (userID int64, ok bool)

// ServeHTTP upgrades to WebSocket and speaks STOMP.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request, auth AuthFunc) {
	origins := h.OriginPatterns
	if len(origins) == 0 {
		origins = []string{"*"}
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: origins,
	})
	if err != nil {
		return
	}
	c := &client{conn: conn, subs: map[string]string{}}
	defer func() {
		h.remove(c)
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}()

	ctx := r.Context()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		frames := splitFrames(data)
		for _, raw := range frames {
			if len(strings.TrimSpace(string(raw))) == 0 {
				continue
			}
			cmd, headers, body := parseFrame(raw)
			switch strings.ToUpper(cmd) {
			case "CONNECT", "STOMP":
				uid, ok := int64(0), true
				if auth != nil {
					uid, ok = auth(headers)
				}
				if !ok {
					_ = c.writeFrame(ctx, "ERROR", map[string]string{"message": "Unauthorized"}, []byte("Unauthorized"))
					return
				}
				c.userID = uid
				h.add(c)
				_ = c.writeFrame(ctx, "CONNECTED", map[string]string{
					"version":    firstNonEmpty(headers["accept-version"], "1.2"),
					"heart-beat": "0,0",
					"server":     "grimmory-go/stomp-lite",
				}, nil)
			case "SUBSCRIBE":
				id := headers["id"]
				dest := headers["destination"]
				if id != "" && dest != "" {
					c.subsMu.Lock()
					c.subs[id] = dest
					c.subsMu.Unlock()
				}
			case "UNSUBSCRIBE":
				c.subsMu.Lock()
				delete(c.subs, headers["id"])
				c.subsMu.Unlock()
			case "DISCONNECT":
				return
			case "SEND":
				// Clients rarely SEND; ignore body for now.
				_ = body
			default:
				// ignore unknown / heartbeats (empty newlines already skipped)
			}
		}
	}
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

// BroadcastJSON sends a MESSAGE to every client subscribed to destination.
func (h *Hub) BroadcastJSON(destination string, payload any) {
	if h == nil {
		return
	}
	body, err := json.Marshal(payload)
	if err != nil {
		slog.Warn("ws marshal", "err", err)
		return
	}
	h.Broadcast(destination, "application/json", body)
}


// SendJSONToUser sends to clients whose userID matches.
func (h *Hub) SendJSONToUser(userID int64, destination string, payload any) {
	if h == nil {
		return
	}
	body, err := json.Marshal(payload)
	if err != nil {
		slog.Warn("ws marshal", "err", err)
		return
	}
	h.sendFiltered(destination, "application/json", body, func(c *client) bool {
		return c.userID == userID
	})
}

// BroadcastJSONExcept broadcasts to every subscriber except userID (unused helper).
func (h *Hub) BroadcastJSONFiltered(destination string, payload any, keep func(userID int64) bool) {
	if h == nil {
		return
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	h.sendFiltered(destination, "application/json", body, func(c *client) bool {
		return keep == nil || keep(c.userID)
	})
}

func (h *Hub) sendFiltered(destination, contentType string, body []byte, keep func(*client) bool) {
	h.mu.RLock()
	clients := make([]*client, 0, len(h.clients))
	for c := range h.clients {
		clients = append(clients, c)
	}
	h.mu.RUnlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, c := range clients {
		if keep != nil && !keep(c) {
			continue
		}
		matched := false
		subID := ""
		c.subsMu.RLock()
		for id, dest := range c.subs {
			if destMatches(dest, destination) {
				matched = true
				subID = id
				break
			}
		}
		c.subsMu.RUnlock()
		if !matched {
			continue
		}
		headers := map[string]string{
			"destination":    destination,
			"content-type":   contentType,
			"content-length": fmt.Sprintf("%d", len(body)),
			"subscription":   subID,
			"message-id":     fmt.Sprintf("msg-%d", time.Now().UnixNano()),
		}
		if err := c.writeFrame(ctx, "MESSAGE", headers, body); err != nil {
			slog.Debug("ws write", "err", err)
		}
	}
}

func (h *Hub) Broadcast(destination, contentType string, body []byte) {
	h.sendFiltered(destination, contentType, body, nil)
}

func destMatches(sub, dest string) bool {
	return sub == dest
}

func (c *client) writeFrame(ctx context.Context, cmd string, headers map[string]string, body []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	var b strings.Builder
	b.WriteString(cmd)
	b.WriteByte('\n')
	for k, v := range headers {
		b.WriteString(k)
		b.WriteByte(':')
		b.WriteString(v)
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	if len(body) > 0 {
		b.Write(body)
	}
	b.WriteByte(0)
	return c.conn.Write(ctx, websocket.MessageText, []byte(b.String()))
}

func splitFrames(data []byte) [][]byte {
	var out [][]byte
	start := 0
	for i := 0; i < len(data); i++ {
		if data[i] == 0 {
			out = append(out, data[start:i])
			start = i + 1
		}
	}
	if start < len(data) {
		out = append(out, data[start:])
	}
	return out
}

func parseFrame(raw []byte) (cmd string, headers map[string]string, body []byte) {
	headers = map[string]string{}
	s := string(raw)
	s = strings.TrimLeft(s, "\r\n")
	parts := strings.SplitN(s, "\n\n", 2)
	head := parts[0]
	if len(parts) == 2 {
		body = []byte(parts[1])
	}
	lines := strings.Split(head, "\n")
	if len(lines) == 0 {
		return "", headers, body
	}
	cmd = strings.TrimSpace(lines[0])
	for _, line := range lines[1:] {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		kv := strings.SplitN(line, ":", 2)
		if len(kv) == 2 {
			headers[strings.ToLower(strings.TrimSpace(kv[0]))] = strings.TrimSpace(kv[1])
		}
	}
	return cmd, headers, body
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// TaskProgress is the payload for /user/queue/task-progress.
type TaskProgress struct {
	TaskID     string `json:"taskId"`
	TaskType   string `json:"taskType"`
	Message    string `json:"message"`
	Progress   int    `json:"progress"`
	TaskStatus string `json:"taskStatus"`
}

// MetadataBatchProgress is the payload for /user/queue/book-metadata-batch-progress.
type MetadataBatchProgress struct {
	TaskID    string `json:"taskId"`
	Completed int    `json:"completed"`
	Total     int    `json:"total"`
	Message   string `json:"message"`
	Status    string `json:"status"`
	Review    bool   `json:"review"`
}

// BroadcastLog sends a UI log notification. The Angular client reads
// `severity`, so it is emitted alongside `level`.
func (h *Hub) BroadcastLog(level, message string) {
	h.BroadcastJSON("/user/queue/log", map[string]any{
		"level": level, "severity": level, "message": message, "timestamp": time.Now().UTC().Format(time.RFC3339),
	})
}
