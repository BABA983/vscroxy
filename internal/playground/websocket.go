package playground

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// The playground serves loopback only, so any page may connect.
var upgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

const wsWriteWait = 5 * time.Second

// registerWebSocket serves /ws/echo and /ws/ticker. Hijacked connections
// are not closed by http.Server.Close, so each one closes when ctx ends.
func registerWebSocket(ctx context.Context, mux *http.ServeMux) {
	rt := newRoutes(mux)
	rt.handle("GET /ws/echo", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		defer context.AfterFunc(ctx, func() { conn.Close() })()
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if conn.WriteMessage(kind, data) != nil {
				return
			}
		}
	})
	rt.handle("GET /ws/ticker", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		count, interval := 10, 1000
		if v := q.Get("count"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 100 {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "count must be 1 to 100"})
				return
			}
			count = n
		}
		if v := q.Get("interval"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 100 || n > 10000 {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "interval must be 100 to 10000 ms"})
				return
			}
			interval = n
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		defer context.AfterFunc(ctx, func() { conn.Close() })()

		var mu sync.Mutex // gorilla allows one writer at a time
		writeJSONMessage := func(v any) bool {
			data, _ := json.Marshal(v)
			mu.Lock()
			defer mu.Unlock()
			_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			return conn.WriteMessage(websocket.TextMessage, data) == nil
		}
		// The reader echoes what the client sends; it ends when the
		// connection closes, which this handler waits for.
		readerDone := make(chan struct{})
		go func() {
			defer close(readerDone)
			for {
				kind, data, err := conn.ReadMessage()
				if err != nil {
					return
				}
				var payload any = string(data)
				if kind == websocket.BinaryMessage {
					payload = data // base64 in JSON
				}
				if !writeJSONMessage(map[string]any{"type": "echo", "data": payload}) {
					return
				}
			}
		}()
		defer func() {
			conn.Close()
			<-readerDone
		}()

		tick := time.NewTicker(time.Duration(interval) * time.Millisecond)
		defer tick.Stop()
		for n := 1; n <= count; n++ {
			if n > 1 {
				select {
				case <-tick.C:
				case <-readerDone:
					return
				case <-ctx.Done():
					return
				}
			}
			if !writeJSONMessage(map[string]any{"type": "tick", "n": n, "at": time.Now().UTC().Format(time.RFC3339)}) {
				return
			}
		}
		mu.Lock()
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "done"), time.Now().Add(wsWriteWait))
		mu.Unlock()
		// Give the client a moment to answer the close before dropping it.
		select {
		case <-readerDone:
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	})
}
