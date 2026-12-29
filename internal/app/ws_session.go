package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/certs"
	"github.com/baba983/vscroxy/internal/lifecycle"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/gorilla/websocket"
)

// A session is explicitly opened, never restored or automatically reconnected.
// It owns one reader and serializes writes; UI frames only read snapshots.
type wsSession struct {
	mu                sync.Mutex
	write             sync.Mutex
	conn              *websocket.Conn
	cancel            context.CancelFunc
	done              chan struct{}
	lifetime          *lifecycle.DisposableStore
	notify            func()
	changedSignal     chan struct{} // test hook: pulsed whenever the session state changes
	state             string
	events            []wsSessionEvent
	sent              []wsSessionSent
	sequence, evicted int
	localClose        bool
}

// wsSessionSent is one message the session sent, kept whole so the request can
// save it; events truncate their payload for the timeline.
type wsSessionSent struct {
	Kind int
	Data []byte
}

type wsSessionEvent struct {
	Sequence  int
	At        time.Time
	Direction string
	Kind      int
	Data      []byte
	Size      int
	Detail    string
	PeerClose bool
	CloseCode int
	// Failed marks a lifecycle event that reports a failure, so its row can
	// carry the error mark rather than the connection one.
	Failed bool
}

func openWSSession(proxy string, req *request.Prepared, ca []byte, certificates certs.Settings, jar http.CookieJar, notify func()) *wsSession {
	ctx, cancel := context.WithCancel(context.Background())
	s := &wsSession{state: "Connecting", cancel: cancel, done: make(chan struct{}), lifetime: newSessionLifetime(cancel),
		notify: notify, changedSignal: make(chan struct{}, 1)}
	go guarded(func() {
		defer close(s.done)
		c, err := request.DialWebSocket(ctx, proxy, req, ca, certificates, jar)
		if err != nil {
			s.finish(err)
			return
		}
		defer c.Close()
		stop := context.AfterFunc(ctx, func() { c.Close() })
		defer stop()
		c.SetReadLimit(1 << 20)
		s.mu.Lock()
		s.conn = c
		if !s.localClose {
			s.state = "Connected"
		}
		s.mu.Unlock()
		protocol := c.Subprotocol()
		if protocol == "" {
			protocol = locales.NoneLower()
		}
		s.add(wsSessionEvent{Detail: locales.HandshakeAccepted(req.URL, protocol)})
		for {
			kind, data, err := c.ReadMessage()
			if err != nil {
				s.finish(err)
				return
			}
			s.add(wsSessionEvent{Direction: "In", Kind: kind, Data: data, Size: len(data)})
		}
	})
	return s
}

func (s *wsSession) add(event wsSessionEvent) {
	s.mu.Lock()
	s.sequence++
	event.Sequence = s.sequence
	event.At = time.Now()
	event.Data = slices.Clone(event.Data[:min(len(event.Data), 64<<10)])
	if len(s.events) == 200 {
		s.events = slices.Delete(s.events, 0, 1)
		s.evicted++
	}
	s.events = append(s.events, event)
	s.mu.Unlock()
	if s.changedSignal != nil {
		select {
		case s.changedSignal <- struct{}{}:
		default:
		}
	}
	if s.notify != nil {
		s.notify()
	}
}

func (s *wsSession) finish(err error) {
	s.mu.Lock()
	s.conn = nil
	connecting := s.state == "Connecting"
	s.state = "Disconnected"
	local := s.localClose
	s.mu.Unlock()
	e := wsSessionEvent{Detail: err.Error(), Failed: true}
	if closed, ok := errors.AsType[*websocket.CloseError](err); ok && closed.Code != websocket.CloseAbnormalClosure {
		e.PeerClose, e.Failed = true, false
		if closed.Code == websocket.CloseNoStatusReceived {
			e.Detail = locales.PeerCloseWithoutStatus()
		} else {
			e.CloseCode = closed.Code
			e.Detail = locales.PeerClose(closed.Code, closed.Text)
		}
	} else if local {
		e.Failed = false
		e.Detail = locales.LocalDisconnectRequestedNoPeer()
	} else if connecting {
		e.Detail = locales.HandshakeFailedWith(err.Error())
	} else {
		e.Detail = locales.ConnectionEndedWithoutCloseWith(err.Error())
	}
	s.add(e)
}

func (s *wsSession) send(kind int, data []byte) error {
	if kind != websocket.TextMessage && kind != websocket.BinaryMessage {
		return errors.New(locales.ProblemSocketKind())
	}
	if kind == websocket.TextMessage && !utf8.Valid(data) {
		return errors.New(locales.ProblemSocketText())
	}
	if len(data) > 1<<20 {
		return errors.New(locales.ProblemSocketSize())
	}
	s.write.Lock()
	defer s.write.Unlock()
	s.mu.Lock()
	c, ready := s.conn, s.state == "Connected"
	s.mu.Unlock()
	if c == nil || !ready {
		return errors.New(locales.ProblemSocketConnect())
	}
	_ = c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := c.WriteMessage(kind, data); err != nil {
		return err
	}
	s.mu.Lock()
	s.sent = append(s.sent, wsSessionSent{Kind: kind, Data: slices.Clone(data)})
	s.mu.Unlock()
	s.add(wsSessionEvent{Direction: "Out", Kind: kind, Data: data, Size: len(data)})
	return nil
}

// sendAll sends the saved messages in order, waiting for each one's replies
// before the next, as a saved request does.
func (s *wsSession) sendAll(messages []request.WebSocketMessage, wait time.Duration) error {
	for i, message := range messages {
		kind, data, err := message.Decode()
		if err != nil {
			return fmt.Errorf("%s: %w", locales.ProblemMessage(i+1), err)
		}
		if err := s.send(kind, data); err != nil {
			return fmt.Errorf("%s: %w", locales.ProblemMessage(i+1), err)
		}
		if i < len(messages)-1 {
			select {
			case <-s.done:
				return nil
			case <-time.After(wait):
			}
		}
	}
	return nil
}

// sentMessages returns what the session sent, in order.
func (s *wsSession) sentMessages() []wsSessionSent {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.sent)
}

func (s *wsSession) disconnect() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.localClose || s.state == "Disconnected" {
		s.mu.Unlock()
		return
	}
	s.localClose = true
	s.state = "Disconnecting"
	c := s.conn
	s.mu.Unlock()
	go guarded(func() {
		if c != nil {
			_ = c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
		}
		stopSessionLifetime(s.lifetime, s.cancel)
	})
}

// Dispose is the lifecycle form of Disconnect: send the same close frame and
// produce the same local-disconnect event the button does.
func (s *wsSession) Dispose() {
	if s == nil {
		return
	}
	s.disconnect()
}

func (s *wsSession) snapshot() (string, []wsSessionEvent, int) {
	if s == nil {
		return "Not connected", nil, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state, slices.Clone(s.events), s.evicted
}
