package playground

import (
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Engine.IO heartbeat and size limits, as the open packet announces them.
const (
	sioPingInterval = 25 * time.Second
	sioPingTimeout  = 20 * time.Second
	sioMaxPayload   = 1_000_000
	sioAttachments  = 32
)

var sioUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

// socketIOHandler serves Socket.IO v5 over Engine.IO v4's WebSocket transport,
// the one vscroxy's client uses; long polling answers Engine.IO's "Transport
// unknown" error. Namespaces are / and /chat.
func socketIOHandler(ctx context.Context) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case q.Get("EIO") != "4":
			writeJSON(w, http.StatusBadRequest, map[string]any{"code": 5, "message": "Unsupported protocol version"})
			return
		case q.Get("transport") != "websocket" || !websocket.IsWebSocketUpgrade(r):
			writeJSON(w, http.StatusBadRequest, map[string]any{"code": 0, "message": "Transport unknown"})
			return
		}
		conn, err := sioUpgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		s := &sioSession{conn: conn, namespaces: map[string]string{}}
		s.serve(ctx)
	})
}

type sioSession struct {
	conn       *websocket.Conn
	writeMu    sync.Mutex
	namespaces map[string]string // connected namespace → its socket id
}

// sioPacket is a decoded Socket.IO packet: kind '0'–'6', its namespace,
// acknowledgement id, JSON data and the binary attachments it announced.
type sioPacket struct {
	kind        byte
	ns          string
	id          *uint64
	data        jsontext.Value
	count       int
	attachments [][]byte
}

func (s *sioSession) serve(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	stop := context.AfterFunc(ctx, func() { s.conn.Close() })
	defer func() {
		cancel()
		wg.Wait()
		stop()
		s.conn.Close()
	}()
	open, _ := json.Marshal(map[string]any{
		"sid": rand.Text(), "upgrades": []string{},
		"pingInterval": sioPingInterval.Milliseconds(), "pingTimeout": sioPingTimeout.Milliseconds(), "maxPayload": sioMaxPayload,
	})
	if s.write(append([]byte{'0'}, open...)) != nil {
		return
	}
	// The server pings; a client that misses a pong past the timeout is gone.
	wg.Go(func() {
		ticker := time.NewTicker(sioPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if s.write([]byte{'2'}) != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	})
	s.conn.SetReadLimit(sioMaxPayload + 1024)
	var pending *sioPacket
	for {
		_ = s.conn.SetReadDeadline(time.Now().Add(sioPingInterval + sioPingTimeout))
		typ, raw, err := s.conn.ReadMessage()
		if err != nil {
			return
		}
		if typ == websocket.BinaryMessage {
			if pending == nil {
				return
			}
			pending.attachments = append(pending.attachments, raw)
			if len(pending.attachments) == pending.count {
				if s.handle(*pending) != nil {
					return
				}
				pending = nil
			}
			continue
		}
		if len(raw) == 0 || pending != nil {
			return
		}
		switch raw[0] {
		case '1': // close
			return
		case '2': // a ping from a client that pings anyway
			if s.write(append([]byte{'3'}, raw[1:]...)) != nil {
				return
			}
		case '4':
			p, err := parseSIOPacket(raw[1:])
			if err != nil {
				return
			}
			if p.count > 0 {
				pending = &p
				continue
			}
			if s.handle(p) != nil {
				return
			}
		}
	}
}

func parseSIOPacket(raw []byte) (sioPacket, error) {
	p := sioPacket{ns: "/"}
	if len(raw) == 0 || raw[0] < '0' || raw[0] > '6' {
		return p, errors.New("invalid packet type")
	}
	p.kind, raw = raw[0], raw[1:]
	if p.kind == '5' || p.kind == '6' {
		count, rest, ok := strings.Cut(string(raw), "-")
		n, err := strconv.Atoi(count)
		if !ok || err != nil || n < 1 || n > sioAttachments {
			return p, errors.New("invalid attachment count")
		}
		p.count, raw = n, []byte(rest)
	}
	if len(raw) > 0 && raw[0] == '/' {
		ns, rest, ok := strings.Cut(string(raw), ",")
		if !ok {
			ns, rest = string(raw), ""
		}
		p.ns, raw = ns, []byte(rest)
	}
	i := 0
	for i < len(raw) && raw[i] >= '0' && raw[i] <= '9' {
		i++
	}
	if i > 0 {
		id, err := strconv.ParseUint(string(raw[:i]), 10, 64)
		if err != nil {
			return p, err
		}
		p.id, raw = &id, raw[i:]
	}
	p.data = jsontext.Value(raw)
	if len(raw) > 0 && !p.data.IsValid() {
		return p, errors.New("invalid JSON")
	}
	return p, nil
}

// wire is the packet's text frame; its attachments follow as binary frames.
func (p sioPacket) wire() []byte {
	b := []byte{'4', p.kind}
	if len(p.attachments) > 0 {
		b = strconv.AppendInt(b, int64(len(p.attachments)), 10)
		b = append(b, '-')
	}
	if p.ns != "/" {
		b = append(b, p.ns...)
		b = append(b, ',')
	}
	if p.id != nil {
		b = strconv.AppendUint(b, *p.id, 10)
	}
	return append(b, p.data...)
}

func (s *sioSession) write(frame []byte, attachments ...[]byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := s.conn.WriteMessage(websocket.TextMessage, frame); err != nil {
		return err
	}
	for _, a := range attachments {
		if err := s.conn.WriteMessage(websocket.BinaryMessage, a); err != nil {
			return err
		}
	}
	return nil
}

func (s *sioSession) send(p sioPacket) error {
	return s.write(p.wire(), p.attachments...)
}

// emit sends event with args, each marshaled to JSON.
func (s *sioSession) emit(ns, event string, args ...any) error {
	data, err := json.Marshal(append([]any{event}, args...))
	if err != nil {
		return err
	}
	return s.send(sioPacket{kind: '2', ns: ns, data: data})
}

func (s *sioSession) handle(p sioPacket) error {
	switch p.kind {
	case '0':
		return s.connect(p)
	case '1':
		delete(s.namespaces, p.ns)
		return nil
	case '2', '5':
		if _, ok := s.namespaces[p.ns]; !ok {
			return nil // events for a namespace this client has not joined
		}
		var args []jsontext.Value
		var event string
		if json.Unmarshal(p.data, &args) != nil || len(args) == 0 || json.Unmarshal(args[0], &event) != nil {
			return nil
		}
		return s.event(p, event, args[1:])
	}
	return nil // acknowledgements of server emits: the server asks for none
}

func (s *sioSession) connect(p sioPacket) error {
	if p.ns != "/" && p.ns != "/chat" {
		return s.send(sioPacket{kind: '4', ns: p.ns, data: jsontext.Value(`{"message":"Invalid namespace"}`)})
	}
	auth := p.data
	if len(auth) == 0 || auth.Kind() != '{' {
		auth = jsontext.Value(`{}`)
	}
	sid := rand.Text()
	s.namespaces[p.ns] = sid
	ack, _ := json.Marshal(map[string]string{"sid": sid})
	if err := s.send(sioPacket{kind: '0', ns: p.ns, data: ack}); err != nil {
		return err
	}
	return s.emit(p.ns, "welcome", map[string]any{"sid": sid, "namespace": p.ns, "auth": auth})
}

// event answers echo, time and, on /chat, message. A requested ACK always
// gets an answer, empty for an event the playground does not know.
func (s *sioSession) event(p sioPacket, event string, args []jsontext.Value) error {
	argsJSON, _ := json.Marshal(args)
	ack := func(data jsontext.Value, attachments [][]byte) error {
		if p.id == nil {
			return nil
		}
		kind := byte('3')
		if len(attachments) > 0 {
			kind = '6'
		}
		return s.send(sioPacket{kind: kind, ns: p.ns, id: p.id, data: data, attachments: attachments})
	}
	switch {
	case event == "echo":
		// The placeholders keep their numbers, so the same attachments follow.
		if err := s.send(sioPacket{kind: p.kind, ns: p.ns, data: p.data, attachments: p.attachments}); err != nil {
			return err
		}
		return ack(argsJSON, p.attachments)
	case event == "time":
		now := map[string]string{"now": time.Now().UTC().Format(time.RFC3339)}
		if p.id == nil {
			return s.emit(p.ns, "time", now)
		}
		data, _ := json.Marshal([]any{now})
		return ack(data, nil)
	case event == "message" && p.ns == "/chat":
		var in struct {
			Text string `json:"text"`
		}
		if len(args) > 0 {
			_ = json.Unmarshal(args[0], &in)
		}
		reply := struct {
			From string `json:"from"`
			Text string `json:"text"`
		}{"server", "You said: " + in.Text}
		if err := s.emit(p.ns, "message", reply); err != nil {
			return err
		}
		data, _ := json.Marshal([]any{reply})
		return ack(data, nil)
	}
	return ack(jsontext.Value(`[]`), nil)
}
