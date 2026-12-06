package playground

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// registerSSE serves GET /sse: count tick events interval apart, then a
// done event. A reconnect with Last-Event-ID resumes after that event.
func registerSSE(ctx context.Context, mux *http.ServeMux) {
	newRoutes(mux).handle("GET /sse", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		count, interval := 5, 1000
		if v := q.Get("count"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 50 {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "count must be 1 to 50"})
				return
			}
			count = n
		}
		if v := q.Get("interval"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 100 || n > 5000 {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "interval must be 100 to 5000 ms"})
				return
			}
			interval = n
		}
		last := 0
		if v := strings.TrimSpace(r.Header.Get("Last-Event-ID")); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				last = min(n, count)
			}
		}

		h := w.Header()
		h.Set("Content-Type", "text/event-stream; charset=utf-8")
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no")
		rc := http.NewResponseController(w)
		send := func(format string, args ...any) bool {
			if _, err := fmt.Fprintf(w, format, args...); err != nil {
				return false
			}
			return rc.Flush() == nil
		}
		if !send("retry: 3000\n\n") {
			return
		}
		tick := time.NewTicker(time.Duration(interval) * time.Millisecond)
		defer tick.Stop()
		for n := last + 1; n <= count; n++ {
			if n > last+1 {
				select {
				case <-tick.C:
				case <-ctx.Done():
					return
				case <-r.Context().Done():
					return
				}
			}
			data, _ := json.Marshal(map[string]any{"n": n, "at": time.Now().UTC().Format(time.RFC3339)})
			if !send("id: %d\nevent: tick\ndata: %s\n\n", n, data) {
				return
			}
		}
		send("event: done\ndata: {\"count\":%d}\n\n", count)
	})
}
