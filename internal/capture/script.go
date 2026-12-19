package capture

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/condition"
	"github.com/lqqyt2423/go-mitmproxy/proxy"
)

// ScriptRunner runs the scripts Script rules name. capture cannot run them
// itself: the pm runtime is internal/request's, which builds on capture.
type ScriptRunner interface {
	// Hooks says which hooks the named script defines: neither when it is
	// missing or does not parse.
	Hooks(script string) (onRequest, onResponse, onMessage bool)
	// Run runs the hook of x's phase on x, which it edits in place.
	Run(ctx context.Context, script string, x *ScriptExchange) error
}

// ScriptExchange is an exchange as a rule script reads and edits it. In the
// request phase the request's fields are what the script may change; in the
// response phase, the response's. Body and ResponseBody hold the bytes, up to
// maxScriptBody; BinaryBody and BinaryResult say a body has no text form, so
// only its base64 accessor reads it and a text edit cannot replace it. In the
// mock phase the request is read-only and the script generates the response.
type ScriptExchange struct {
	Phase string // "request", "response", "mock" or "message"
	Rule  string // the rule's name, or its script's
	App   string

	Method       string
	URL          string
	Header       http.Header
	Body         []byte
	BinaryBody   bool
	Status       int
	Response     http.Header
	ResponseBody []byte
	BinaryResult bool
	Message      *ScriptMessage
	// Send are frames a message script adds after this one, and Close ends the
	// connection after them.
	Send  []ScriptMessage
	Close *ScriptClose
	// Locals are pm.variables, which the scripts of one exchange share from
	// its request to its response.
	Locals map[string]string
	// State is a Code Mock's values that persist across requests, exposed as
	// pm.mock.state. Only the mock phase has one.
	State map[string]string
	// Color and Strike are the mark pm.vscroxy.mark set; Color is one of
	// MarkColorNames.
	Color  string
	Strike bool
}

// ScriptClose is a message script's request to end the WebSocket connection.
type ScriptClose struct {
	Code   int
	Reason string
}

// maxScriptMessage bounds one WebSocket message a script reads or edits.
const maxScriptMessage = 1 << 20

// ScriptMessage is one complete WebSocket data message. Edits apply only when
// the hook succeeds. Locals on its exchange are shared for this connection.
type ScriptMessage struct {
	Type      string // "text" or "binary"
	Direction string // "out" client to server, "in" server to client
	Data      []byte
	Drop      bool
}

// CheckScriptName says what is wrong with a script's name, which names its
// file: name.js in the scripts folder.
func CheckScriptName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return fmt.Errorf("enter a name")
	case name != strings.TrimSpace(name) || strings.HasPrefix(name, "."):
		return fmt.Errorf("names cannot start or end with a space or start with a dot")
	case utf8.RuneCountInString(name) > 64:
		return fmt.Errorf("names are at most 64 characters")
	case strings.ContainsAny(name, `/\:*?"<>|`) || strings.ContainsFunc(name, unicode.IsControl):
		return fmt.Errorf(`names cannot contain / \ : * ? " < > |`)
	}
	return nil
}

// SetScriptRunner sets what runs Script rules' scripts; without one they do
// nothing.
func (s *Server) SetScriptRunner(r ScriptRunner) {
	s.scriptMu.Lock()
	s.scripts = r
	s.scriptMu.Unlock()
}

func (s *Server) scriptRunner() ScriptRunner {
	s.scriptMu.RLock()
	defer s.scriptMu.RUnlock()
	return s.scripts
}

// textBody is a body a script may read and edit.
func textBody(body []byte, encoding string) bool {
	return encoding == "" && len(body) <= maxScriptBody && utf8.Valid(body) && !strings.ContainsRune(string(body), 0)
}

func (s *Server) rewriteExchange(f *proxy.Flow) *condition.Exchange {
	x := requestExchange(s.ruleRequest(f), len(f.Request.Body))
	readRequest := sync.OnceValues(func() (string, error) {
		body := f.Request.Body
		encoding := strings.Join(x.RequestHeader.Values("Content-Encoding"), ",")
		if !identityEncoding(encoding) {
			dec, err := newDecoder(encoding, bytes.NewReader(body))
			if err != nil {
				return "", errUnreadableBody
			}
			defer dec.Close()
			body, err = io.ReadAll(io.LimitReader(dec, maxScriptBody+1))
			if err != nil {
				return "", errUnreadableBody
			}
		}
		if !textBody(body, "") {
			return "", errUnreadableBody
		}
		return string(body), nil
	})
	x.ReadBody = func(response bool, contains string) (string, bool, error) {
		text := x.ResponseBody
		if !response {
			var err error
			text, err = readRequest()
			if err != nil {
				return "", false, err
			}
		} else if !textBody([]byte(text), "") {
			return "", false, errUnreadableBody
		}
		return text, contains != "" && strings.Contains(strings.ToLower(text), contains), nil
	}
	if cc := f.ConnContext; cc != nil {
		if c := cc.ClientConn; c != nil && c.Conn != nil {
			x.ClientIP, _, _ = net.SplitHostPort(c.Conn.RemoteAddr().String())
		}
		if server := cc.ServerConnection(); server != nil && server.Conn != nil && !f.UseSeparateClient {
			x.ServerIP, _, _ = net.SplitHostPort(server.Conn.RemoteAddr().String())
		}
	}
	x.Color = debugOf(f).color
	return &x
}

// runRequestScripts runs the onRequest hooks of the Script rules that match
// f, in their order, each seeing what the ones before it changed, and keeps
// those with onResponse for its response.
func (s *Server) runRequestScripts(f *proxy.Flow) {
	runner := s.scriptRunner()
	d := debugOf(f)
	if d == nil || f.Request == nil || f.Request.URL == nil {
		return
	}
	s.rulesMu.RLock()
	list := s.rules
	s.rulesMu.RUnlock()
	for _, r := range list {
		if r.Type == RuleRewrite {
			if r.Disabled || r.Scenario != "" && !r.ScenarioActive {
				continue
			}
			x := s.rewriteExchange(f)
			if !r.rewrite.when.NeedsResponse() {
				if ok, _ := r.rewrite.when.Match(*x); !ok {
					continue
				}
			}
			var result RewriteResult
			r.rewrite.apply(x, false, &result, false)
			if len(r.rewrite.response) > 0 {
				d.scripts = append(d.scripts, responseHook{rule: r, requestHit: result.Applied > 0})
			}
			if result.Applied > 0 {
				f.Request.Header = x.RequestHeader
				s.hit(r)
				markFlow(f, r.Color, false)
				recordAction(f, "Rewrite request header")
			}
			continue
		}
		if r.Type != RuleScript || runner == nil {
			continue
		}
		req := s.ruleRequest(f)
		if !r.matches(req) {
			continue
		}
		onRequest, onResponse, _ := runner.Hooks(r.Target)
		if !onRequest && !onResponse {
			continue
		}
		s.hit(r)
		markFlow(f, r.Color, false)
		if r.Scenario != "" {
			recordAction(f, "Scenario · "+r.Scenario)
		}
		if onResponse {
			d.scripts = append(d.scripts, responseHook{rule: r})
		}
		if !onRequest {
			continue
		}
		if d.locals == nil {
			d.locals = map[string]string{}
		}
		binary := !textBody(f.Request.Body, f.Request.Header.Get("Content-Encoding"))
		x := &ScriptExchange{Phase: "request", Rule: scriptRuleName(r), App: req.App,
			Method: f.Request.Method, URL: f.Request.URL.String(), Header: f.Request.Header.Clone(), Body: f.Request.Body, BinaryBody: binary, Locals: d.locals}
		if err := runner.Run(s.scriptContext(f), r.Target, x); err != nil {
			s.scriptErrors.Add(1)
			recordAction(f, "Request script "+r.Target+" failed")
			continue
		}
		markFlow(f, x.Color, x.Strike)
		if x.Method != "" {
			f.Request.Method = x.Method
		}
		if u, err := url.Parse(x.URL); err == nil && u.Host != "" {
			f.Request.URL = u
		}
		f.Request.Header = x.Header
		if !binary && string(x.Body) != string(f.Request.Body) {
			f.Request.Body = x.Body
			f.Request.Header.Del("Content-Length")
		}
		recordAction(f, "Request script "+r.Target)
	}
}

// scriptsResponse reports whether a script will edit f's response, so the
// Response hook leaves publishing to the stream modifier.
func scriptsResponse(f *proxy.Flow) bool {
	d := debugOf(f)
	return d != nil && len(d.scripts) > 0
}

// runResponseScripts runs the onResponse hooks of the rules that matched f's
// request, with body as f's decoded response body. It reports whether one
// ran, and whether one changed the body, which f.Response.Body then holds.
func (s *Server) runResponseScripts(f *proxy.Flow, body []byte) (ran, bodyEdited bool) {
	runner := s.scriptRunner()
	d := debugOf(f)
	if d == nil || f.Response == nil {
		return false, false
	}
	binary := !textBody(body, "")
	for _, hook := range d.scripts {
		r := hook.rule
		if r.Type == RuleRewrite {
			x := s.rewriteExchange(f)
			x.Status, x.ResponseHeader, x.ResponseBody, x.ResponseSize = f.Response.StatusCode, f.Response.Header, string(body), len(body)
			s.mu.Lock()
			start := s.started[f.Id]
			s.mu.Unlock()
			x.Duration = int(time.Since(start).Milliseconds())
			if r.rewrite.when.NeedsResponse() {
				if ok, _ := r.rewrite.when.Match(*x); !ok {
					continue
				}
			}
			var result RewriteResult
			r.rewrite.apply(x, true, &result, false)
			if result.Delay > 0 {
				_ = networkWait(s.scriptContext(f), s.closed, nil, result.Delay)
			}
			if result.Applied > 0 {
				f.Response.Header = x.ResponseHeader
				if !binary && x.ResponseBody != string(body) {
					body, bodyEdited = []byte(x.ResponseBody), true
				}
				ran = true
				if !hook.requestHit {
					s.hit(r)
				}
				markFlow(f, r.Color, false)
				recordAction(f, "Rewrite response")
			}
			continue
		}
		if runner == nil {
			continue
		}
		x := &ScriptExchange{Phase: "response", Rule: scriptRuleName(r), App: s.clientProcess(f).Name,
			Method: f.Request.Method, URL: f.Request.URL.String(), Header: f.Request.Header.Clone(),
			Status: f.Response.StatusCode, Response: f.Response.Header.Clone(), BinaryResult: binary, Locals: d.locals}
		x.Body = f.Request.Body
		if !textBody(f.Request.Body, f.Request.Header.Get("Content-Encoding")) {
			x.BinaryBody = true
		}
		x.ResponseBody = body
		if x.Response == nil {
			x.Response = http.Header{}
		}
		if err := runner.Run(s.scriptContext(f), r.Target, x); err != nil {
			s.scriptErrors.Add(1)
			recordAction(f, "Response script "+r.Target+" failed")
			continue
		}
		ran = true
		markFlow(f, x.Color, x.Strike)
		if x.Status > 0 {
			f.Response.StatusCode = x.Status
		}
		f.Response.Header = x.Response
		if !binary && string(x.ResponseBody) != string(body) {
			body, bodyEdited = x.ResponseBody, true
		}
		recordAction(f, "Response script "+r.Target)
	}
	if bodyEdited {
		f.Response.Body = body
	}
	return ran, bodyEdited
}

// scriptContext keeps the request's values after the upstream leg, whose
// context is already canceled by the response hook, but follows the server's
// lifetime instead. A script waiting for a permission decision must end when
// the server closes, or shutdown cannot join the handler that runs it.
func (s *Server) scriptContext(f *proxy.Flow) context.Context {
	return serverLifetimeContext{
		parent: context.WithoutCancel(f.Request.Raw().Context()),
		closed: s.closed,
	}
}

// serverLifetimeContext delegates values to a request context but ends only
// with the server, without a watcher goroutine that shutdown would have to join.
type serverLifetimeContext struct {
	parent context.Context
	closed <-chan struct{}
}

func (c serverLifetimeContext) Deadline() (time.Time, bool) { return c.parent.Deadline() }
func (c serverLifetimeContext) Done() <-chan struct{}       { return c.closed }
func (c serverLifetimeContext) Err() error {
	select {
	case <-c.closed:
		return context.Canceled
	default:
		return c.parent.Err()
	}
}
func (c serverLifetimeContext) Value(key any) any { return c.parent.Value(key) }

func scriptRuleName(r Rule) string {
	if r.Name != "" {
		return r.Name
	}
	return strings.TrimSuffix(r.Target, ".js")
}
