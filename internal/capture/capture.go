// Package capture runs the MITM proxy and turns what it sees into Flows for
// the UI. The engine is go-mitmproxy; this package owns the boundary, so the
// UI never imports the engine.
package capture

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	mitmcert "github.com/lqqyt2423/go-mitmproxy/cert"
	"github.com/lqqyt2423/go-mitmproxy/proxy"
	"github.com/sirupsen/logrus"
	"golang.org/x/net/http/httpguts"

	"github.com/baba983/vscroxy/internal/applog"
	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/certs"
	"github.com/baba983/vscroxy/internal/datadir"
	"github.com/baba983/vscroxy/internal/dnsmap"
	"github.com/baba983/vscroxy/internal/errorsx"
	"github.com/baba983/vscroxy/internal/graphql"
	"github.com/baba983/vscroxy/internal/hosts"
	"github.com/baba983/vscroxy/internal/linkedmap"
	"github.com/baba983/vscroxy/internal/procinfo"
	"github.com/baba983/vscroxy/internal/rules"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/upstream"
)

func init() {
	// The engine's process-wide logger includes raw URLs both in fields and
	// error text. Traffic belongs in Capture, never diagnostic stderr/files.
	// Apply this at the engine boundary for desktop and headless callers alike;
	// application slog diagnostics remain independent and enabled.
	logrus.SetOutput(io.Discard)
}

const (
	// maxBody bounds what one flow keeps in memory. A larger body is written
	// to the spill directory and the flow keeps only its head, so a capture
	// with many large responses does not grow without limit.
	maxBody = 64 << 10
	// maxRuleBody bounds what a map local rule serves from a file.
	maxRuleBody = 8 << 20
	// maxScriptBody bounds what a script reads; a larger body is not passed.
	maxScriptBody = 8 << 20
	// MaxBreakpointBody bounds the body a breakpoint shows and edits. It is
	// exported so the editor can say why a larger body is kept as bytes.
	// Typing in the dialog measured (median of five 500 ms samples, Apple
	// M4, GOMAXPROCS=1) 1.64, 1.94, 2.02 and 2.66 ms per byte with 1, 4, 8
	// and 16 MiB bodies. 4 MiB stays smooth and leaves headroom under the
	// engine's 8 MiB stream threshold, so larger buffered bodies still reach
	// the dialog and can use the file actions.
	MaxBreakpointBody = 4 << 20
	// MaxBreakpointMessage bounds a WebSocket message the dialog edits. Its
	// payload is kept as base64 text, so it keeps the old, smaller cap.
	MaxBreakpointMessage = 1 << 20
	// maxFrames bounds a batch of messages published with one flow; live
	// messages are published one by one, and the app keeps a longer window.
	// maxFrameBytes is what one message keeps in memory.
	maxFrames     = 200
	maxFrameBytes = 4 << 10
	// maxFrameSpill bounds what one message keeps on disk: a larger message
	// is written out up to this many bytes and reports the rest as cut.
	maxFrameSpill = 256 << 10
	// queue bounds the flows waiting for the UI. A burst past it is dropped
	// and counted instead of growing without limit.
	queue = 1024
	// flowIDsLimit bounds the UUID-to-ID cache. A frame or stream end touches
	// its flow, so a busy long-lived stream keeps its ID while idle ones age
	// out one at a time.
	flowIDsLimit = 4096
)

// BodySource is a request body that streams from disk. A Flow carries one
// for an authored upload; only the transport reads its bytes. Open can be
// called again for a redirect or retry, Len is the exact Content-Length, and
// Summary describes the body for history without its contents.
type BodySource interface {
	Open() (io.ReadCloser, error)
	Len() int64
	Summary() string
}

// Flow is one captured exchange: what the UI shows and what a replay
// rebuilds. It is the boundary type of the capture core.
type Flow struct {
	ID int
	// ReplayOf identifies the original capture; zero for ordinary traffic.
	ReplayOf int
	// DebugRun correlates a local editor send with its exact wire exchanges.
	// It travels through socket ownership, never through an HTTP header.
	DebugRun string
	// Actions records interventions applied to this exchange, not today's rules.
	Actions []string
	// Originals are the values rewrite rules replaced, by field path such as
	// response.json.name; a header that was absent has an empty one. They stay
	// in memory: saved and exported captures hold only what was exchanged.
	Originals map[string]string `json:"-"`
	Method    string
	Scheme    string
	Host      string
	Path      string
	URL       string
	Status    int
	Bytes     int
	Millis    int

	RequestHeaders  string
	ResponseHeaders string

	// RequestBody and ResponseBody are the whole body, or its head when the
	// body was spilled: then the file holds all of it and Size its length.
	// RequestBodyWireSize is the request body as it went over the wire, before
	// its encoding was undone, and Bytes the response body the same way.
	RequestBody         string
	RequestBodyFile     string
	RequestBodySize     int
	RequestBodyWireSize int
	ResponseBody        string
	ResponseBodyFile    string
	ResponseBodySize    int
	// ResponseBodyBinary says the bytes in ResponseBody are not text the
	// viewer may format as such: their Content-Encoding could not be undone,
	// so they are the wire bytes. It is a runtime decoding outcome, not part of
	// a saved capture, and the viewer shows them as hex or an image preview.
	ResponseBodyBinary bool `json:"-"`

	// RequestBodyError and ResponseBodyError say why a body is not the whole
	// one the exchange carried: the transfer stopped before its end, the body
	// could not be kept, or its encoding is not one the capture decodes. Empty
	// means the body beside it is complete.
	RequestBodyError  string
	ResponseBodyError string

	// RequestBodySource streams a body that is too large or file-backed to
	// keep in RequestBody. RequestBody then holds Summary text and
	// RequestBodySize its exact length. It is runtime state, never saved.
	RequestBodySource BodySource `json:"-"`
	// RequestBodySummary says RequestBody is a description of the body (field
	// names, file names and sizes), not its first bytes. Runtime state.
	RequestBodySummary bool `json:"-"`

	// At is when the exchange finished; ResponseHeader the structured
	// response headers, for an export.
	At             time.Time
	ResponseHeader http.Header
	Redirects      []RedirectStep `json:"-"`

	// RequestHeader is the structured request headers, for a replay.
	RequestHeader http.Header

	// RequestTrailer and ResponseTrailer are the trailer blocks the
	// exchange ended with, kept apart from the headers: a gRPC status and
	// its binary details live there, and a trailer may repeat a name the
	// headers also carried, with other values. ResponseProto is the HTTP
	// version the server answered with, such as "HTTP/2.0"; empty when the
	// response never came from a server.
	RequestTrailer  http.Header
	ResponseTrailer http.Header
	ResponseProto   string

	// Kind is "http", "ws" or "sse"; Frames carries the messages of the
	// last two.
	Kind   string
	Frames []Frame

	// Process is the app the connection came from, when it could be told,
	// and ProcessPath its executable's path.
	Process     string
	ProcessPath string

	// DNSMapped says what a Host profile did to the dial, as
	// "name → address", and HostProfile which profile and line did it, as
	// "Staging:2"; both are empty when none did.
	DNSMapped   string
	HostProfile string

	// Conn is what the exchange ran over: the addresses at both ends, the
	// HTTP version, the addresses the name resolved to, and the TLS the
	// upstream negotiated.
	Conn ConnInfo

	// Wait is how long the request took to reach its first response byte,
	// and Download the rest of Millis: the two phases a waterfall shows.
	// Both are zero when the exchange never reached a server.
	Wait     int
	Download int
	// Timing contains request-local trace observations, not connection history.
	Timing *Timing

	// Color and Strike are a mark a rule or a script set for this row.
	Color  string `json:"color,omitempty"`
	Strike bool   `json:"strike,omitempty"`
}

// FrameEvent is a frame that arrived after its flow was published. A frame the
// UI was too slow to take is not sent at all: the next one's Seq shows the gap.
type FrameEvent struct {
	FlowID int
	Frame  Frame
}

// Frame is one WebSocket message or SSE event of a flow. The whole message is
// kept: a large one is written to the spill directory and only its head stays
// in memory, so a stream of long messages does not grow without limit.
type Frame struct {
	// Seq numbers the messages of a flow from 1, so a gap says how many the
	// capture or the UI could not keep.
	Seq       int
	Direction string // "out" for client to server, "in" for server to client
	// Kind is "text", "binary", "close", "ping" or "pong" for a WebSocket
	// message, and "event" for an SSE event, whose EventName says which one.
	Kind string
	// Data is the message, or its head when File holds the rest.
	Data string
	// File holds the message, or its first Kept bytes when it was larger
	// than the spill cap. It is empty for a message kept whole inline.
	File string
	// Size is the message's length in bytes, and Kept how much of it is here:
	// Kept below Size means the message was cut, and by how much.
	Size int
	Kept int
	At   time.Time
	// EventID and EventName are the SSE "id" and "event" fields; the engine
	// names an event that had none "message".
	EventID   string
	EventName string
}

// RuleType is what a rule does to a request that matches it.
type RuleType string

const (
	// RuleMapRemote sends the request to another host or URL.
	RuleMapRemote RuleType = "map_remote"
	// RuleMapLocal answers the request from a file, without an upstream.
	RuleMapLocal RuleType = "map_local"
	// RuleBlock refuses the request, drops its connection or hides it, as
	// its Block says.
	RuleBlock RuleType = "block"
	// RuleBreak pauses a matching request until the UI decides what to do.
	RuleBreak RuleType = "break"
	// RuleBreakResponse pauses a matching response until the UI decides.
	RuleBreakResponse RuleType = "break_response"
	// RuleBreakMessage pauses complete WebSocket data messages, not handshakes.
	RuleBreakMessage RuleType = "break_message"
	// RuleScript runs a script on a matching request and its response: the
	// one its Target names, in the scripts folder (see ScriptRunner).
	RuleScript RuleType = "script"
	// RuleCodeMock answers locally using its script's onMock hook. Failures
	// return a local error, never an upstream fallback.
	RuleCodeMock RuleType = "code_mock"
	// RuleNetwork overrides global network conditions for a matching exchange.
	RuleNetwork RuleType = "network"
)

// What a Block rule does.
const (
	BlockRefuse     = ""            // answer 403 without contacting the server
	BlockDrop       = "drop"        // close the client's connection without an answer
	BlockHide       = "hide"        // proxy it as usual, but keep it out of the table
	BlockRefuseHide = "refuse_hide" // answer 403 and keep it out of the table
)

// BlockActions are the Block actions, in the order an editor offers them.
var BlockActions = []string{BlockRefuse, BlockDrop, BlockHide, BlockRefuseHide}

// MarkColorNames are the colors a rule or a script may mark a row with, in
// the UI's order.
var MarkColorNames = []string{"Red", "Orange", "Yellow", "Green", "Blue", "Purple"}

// errDropped is the failure a Block rule that drops the connection records.
var errDropped = errors.New("connection dropped by a Block rule")

// Rule rewrites requests whose URL contains Match. Mapping/block rules use
// first-match order; breakpoints match independently at their own phase.
// An empty Method matches all methods. Old files remain enabled by default.
type Rule struct {
	rewrite  *Rewrite    // compiled only on the server
	Name     string      `json:"name,omitempty"`
	Type     RuleType    `json:"type"`
	Match    string      `json:"match"`
	Method   string      `json:"method,omitempty"`
	Target   string      `json:"target,omitempty"`
	Status   int         `json:"status,omitzero"`
	Headers  http.Header `json:"headers,omitempty"`
	Disabled bool        `json:"disabled,omitzero"`
	// Network is required for network rules; an all-zero profile means Off.
	Network *Throttle `json:"network,omitempty"`
	// MatchMode says how Match reads: a part of the URL (empty), a
	// "wildcard" for the whole URL or a "regex"; see rules.Matcher.
	MatchMode string `json:"matchMode,omitempty"`
	// Apps limits the rule to requests from these apps (rules.App patterns).
	Apps []string `json:"apps,omitempty"`
	// When are request headers the rule needs, all of them.
	When []rules.HeaderCondition `json:"when,omitempty"`
	// Operation requires a verified selected GraphQL operation, case-sensitive.
	Operation string `json:"operation,omitempty"`
	// PathFrom and PathTo rewrite a Map Remote path: a path starting with
	// PathFrom starts with PathTo instead. KeepHost sends the client's Host
	// header to the new target instead of the target's own.
	PathFrom string `json:"pathFrom,omitempty"`
	PathTo   string `json:"pathTo,omitempty"`
	KeepHost bool   `json:"keepHost,omitzero"`
	// NoFallback leaves a page a Map Local folder has no file for to the
	// server, instead of answering it with the folder's index.html.
	NoFallback bool `json:"noFallback,omitzero"`
	// Block is what a Block rule does: BlockRefuse, BlockDrop, BlockHide or
	// BlockRefuseHide.
	Block string `json:"block,omitempty"`
	// DelayMS waits before a Map Local answer, simulating a slow file.
	DelayMS int64 `json:"delayMS,omitempty"`
	// Color marks every row this rule acts on, from MarkColorNames.
	Color string `json:"color,omitempty"`
	// Scenario groups response-affecting rules; empty is always global.
	// The active group is tried before the global rules, see RuleOrder.
	// Every member of a group has the same ScenarioActive value, and at most
	// one group is active. Disabled remains an independent per-rule choice.
	Scenario       string `json:"scenario,omitempty"`
	ScenarioActive bool   `json:"scenarioActive,omitzero"`
	Direction      string `json:"direction,omitempty"` // message breakpoint: "", "in" or "out"
}

// Phase is where a breakpoint paused an exchange.
type Phase int

const (
	PhaseRequest Phase = iota
	PhaseResponse
	PhaseMessage
)

// Breakpoint is an exchange paused for the UI to edit.
type Breakpoint struct {
	ID     int
	Phase  Phase
	Method string
	URL    string
	Status int
	Body   string
	Header http.Header
	// BodySize is the decoded body length. Body holds the decoded text only
	// while it fits MaxBreakpointBody and is valid UTF-8; BodySize is still
	// reported for a body the editor must not show.
	BodySize     int64
	BodyReadOnly bool            // binary, undecodable or too large for the text editor
	MessageType  string          // message phase: "text" or "binary" (Body is padded base64 for binary)
	Direction    string          // message phase: "out" or "in"
	Done         <-chan struct{} `json:"-"` // pause ended, including timeout/disconnect
	source       breakpointBody  // the original bytes, for SaveBreakpointBody
}

// Decision is what the UI does with a paused exchange.
type Decision struct {
	Abort       bool
	AbortStatus int  // 502 by default; the UI also offers 429 and 503
	Original    bool // discard edits and preserve the message at the breakpoint
	Method      string
	URL         string
	Status      int
	Body        string
	Header      http.Header // nil preserves headers; an empty map removes them
	// BodyFile replaces Body with the exact bytes of a file the user chose.
	// The proxy streams the file; a replacement is always sent as identity
	// bytes, with Content-Length set from the file and Content-Encoding
	// deliberately removed.
	BodyFile string
	KeepBody bool // header-only edit of a body the text editor cannot represent
	Drop     bool // close the client's connection without an answer
	// openReplacement is only set by tests, to observe when the proxy closes
	// a response replacement's file. os.Open is the production opener.
	openReplacement func(string) (replacementFile, error)
}

// replacementFile is what a file body needs: bytes to send, a length for
// Content-Length, and Close so the proxy can release it on every exit path.
type replacementFile interface {
	io.Reader
	io.Closer
	Stat() (os.FileInfo, error)
}

func openReplacementFile(path string) (replacementFile, error) { return os.Open(path) }

// Server is the running MITM proxy. Start it once; Flows drains what it
// captures.
type Server struct {
	proxy   *proxy.Proxy
	addr    string
	out     chan Flow
	dropped atomic.Int64
	nextID  atomic.Int64

	listenMu sync.Mutex // owns addr and listener across Start/Close
	listener net.Listener
	autoPort bool
	running  atomic.Bool
	// serveWG joins the background Serve loop on Close. On Windows the
	// engine's first log line can be held up by time-zone initialization, so
	// closing the listener alone does not mean Serve has returned.
	serveWG sync.WaitGroup

	mu            sync.Mutex
	ids           map[uuid.UUID]int // request start order, claimed in Requestheaders
	started       map[uuid.UUID]time.Time
	firstByte     map[uuid.UUID]time.Time
	original      map[uuid.UUID]url.URL
	clients       map[clientSocket]clientIdentity // active socket -> immutable ownership
	replayClients map[string]replayOrigin         // replay socket address -> local send
	lookupBatch   func([]procinfo.Endpoint) []procinfo.Process
	lookupMu      sync.Mutex
	lookupPending []clientLookup
	lookupRunning bool
	lookupClosed  bool // no new batch worker after Close
	lookupWG      sync.WaitGroup
	closeOnce     sync.Once
	stateChanged  chan struct{} // pulsed when replay/stream metadata changes
	sseEnds       atomic.Uint64
	socketMu      sync.Mutex
	socketWG      sync.WaitGroup
	sockets       map[uuid.UUID]bool

	// bodyDir holds the bodies too large to keep in memory. It is removed
	// when the server closes.
	bodyDir string

	// streams holds the bodies the engine streams past its buffered path,
	// until their flow is published or done.
	streams map[uuid.UUID]*streamBodies

	// mockStates are Code Mock values that persist across requests, one map
	// per rule. mockStatesMu guards the map of maps; each state's own mutex
	// serializes the scripts that share it.
	mockStatesMu sync.Mutex
	mockStates   map[string]*mockState

	// trailers holds the trailer block each side of a flow ended with,
	// until the flow is published.
	trailers map[uuid.UUID]*flowTrailers

	// closed is closed when the server does, so a watcher waiting on a flow
	// never outlives it; sendMu and sendClosed keep a publish off a closed
	// Flows.
	closed     chan struct{}
	sendMu     sync.RWMutex
	sendClosed bool

	// proxyFailures are the proxy's own last failure per host, so a tunneled
	// send that only sees the gateway status can report the cause.
	proxyFailureMu sync.Mutex
	proxyFailures  map[string]proxyFailure

	// dns answers the names mapped to an address and forwards the rest, so
	// the proxy dials a mapping without changing the URL or Host header.
	dns *dnsmap.Server

	// dnsHits are the flows whose target a mapping changed, for the table.
	lastDNS atomic.Value // DNSHit
	dnsHits map[uuid.UUID]DNSHit

	// caPool holds only this proxy's active signing CA, for traffic that
	// must come from this proxy rather than the real server. defaultCA is the
	// generated CA, restored when a custom signing CA is removed.
	caMu      sync.RWMutex
	caPool    *x509.CertPool
	defaultCA mitmcert.CA
	// certs holds the client certificates and extra roots shared by authored
	// sends, intercepted upstream TLS and reverse proxies. Files are read on
	// each handshake.
	certs atomic.Value // certs.Settings

	rulesMu sync.RWMutex
	rules   []Rule
	// hits counts, per rule, the exchanges it changed since launch. It is
	// keyed by what the rule does, so editing a rule starts it over.
	hits map[string]int

	frames  chan FrameEvent
	flowIDs linkedmap.LRUCache[uuid.UUID, int]
	// frameSeq numbers the messages of each flow, and frameDrops counts the
	// ones a full queue took.
	frameSeq   map[uuid.UUID]int
	frameDrops atomic.Int64
	// Retain completion evidence beyond the UI's 5000-flow window, without
	// putting terminal updates into the lossy message queue. IDs are monotonic.
	streamEnds [8192]struct {
		id  int
		end StreamEnd
	}

	scriptMu     sync.RWMutex
	scripts      ScriptRunner
	scriptErrors atomic.Int64

	throttleMu sync.RWMutex
	throttle   Throttle

	upstream   atomic.Value // *UpstreamSnapshot
	ssl        atomic.Value // SSLConfig
	ignoreList atomic.Value // []string
	ignoreApps atomic.Value // []string
	allowList  atomic.Value // AllowList

	// socks is the additional SOCKS5 entry. Its listener and connections
	// belong to this server, so closing capture ends both.
	socksMu    sync.Mutex
	socksCfg   SOCKSConfig
	socksLn    net.Listener
	socksAddr  string
	socksErr   error
	socksConns map[net.Conn]struct{}
	socksWG    sync.WaitGroup

	// reverses are the reverse proxy entries. They forward through this
	// server's own HTTP listener, so rules and capture apply to them.
	reverseMu      sync.Mutex
	reverseCfg     []ReverseProxy
	reverseTargets map[string]*url.URL
	reverses       []*reverseEntry
	reverseStatus  map[string]ReverseProxyStatus
	// reverseToken marks requests the reverse proxies send through this
	// listener, so their HTTPS tunnels are always decrypted for capture.
	reverseToken string

	breakOn     atomic.Bool
	breakWait   atomic.Int64 // how long a pause waits for a decision, in nanoseconds
	noCaching   atomic.Bool
	bpNext      atomic.Int64
	bpMu        sync.Mutex
	bpWait      map[int]chan Decision
	breakpoints chan Breakpoint
}

// CACertFile is the public CA certificate the engine writes into its CA
// directory. Clients trust this file; the signing key beside it is private.
const CACertFile = mitmcert.RootCACertFile

// CADir is the app's own CA directory under the data root. It is the one
// place the engine, the desktop settings and client setup look for the
// signing CA; the engine's old ~/.mitmproxy default is never used.
func CADir(dataDir string) string {
	return filepath.Join(dataDir, "ca")
}

// CACertPath is the public CA certificate clients trust.
func CACertPath(dataDir string) string {
	return filepath.Join(CADir(dataDir), CACertFile)
}

// New builds a proxy to listen on addr, with its CA under caRootPath, or in
// ca/ under the configured data root when that is empty. An empty addr prefers
// 127.0.0.1:7890 and falls back to an OS-assigned port if it cannot be bound.
// An explicit addr is used as-is; port 0 requests an OS-assigned port directly.
func New(addr, caRootPath string) (*Server, error) {
	autoPort := addr == ""
	if addr == "" {
		addr = "127.0.0.1:7890"
	}
	if caRootPath == "" {
		if root, err := datadir.Root(); err == nil {
			caRootPath = CADir(root)
		}
	}
	s := &Server{
		addr:          addr,
		autoPort:      autoPort,
		out:           make(chan Flow, queue),
		ids:           make(map[uuid.UUID]int),
		started:       make(map[uuid.UUID]time.Time),
		firstByte:     make(map[uuid.UUID]time.Time),
		original:      make(map[uuid.UUID]url.URL),
		clients:       make(map[clientSocket]clientIdentity),
		replayClients: make(map[string]replayOrigin),
		lookupBatch:   procinfo.LookupBatch,
		dnsHits:       make(map[uuid.UUID]DNSHit),
		bpWait:        make(map[int]chan Decision),
		breakpoints:   make(chan Breakpoint, 16),
		frames:        make(chan FrameEvent, queue),
		flowIDs:       *linkedmap.NewLRUCache[uuid.UUID, int](flowIDsLimit),
		frameSeq:      make(map[uuid.UUID]int),
		streams:       make(map[uuid.UUID]*streamBodies),
		trailers:      make(map[uuid.UUID]*flowTrailers),
		stateChanged:  make(chan struct{}, 1),
		closed:        make(chan struct{}),
		reverseToken:  uuid.NewString(),
		reverseStatus: make(map[string]ReverseProxyStatus),
	}
	s.certs.Store(certs.Settings{})
	p, err := proxy.NewProxy(&proxy.Options{
		Addr:              addr,
		CaRootPath:        caRootPath,
		StreamLargeBodies: 8 << 20,
		ClientCertificate: func(address string) (*tls.Certificate, error) {
			return s.certificates().ClientCertificate(address)
		},
		ServerCertificate: func(address string) (*tls.Certificate, error) {
			return s.certificates().ServerCertificate(address)
		},
		RootCAs: func() (*x509.CertPool, error) {
			return s.certificates().RootPool(nil)
		},
		AllowUntrustedUpstream: func(address string) bool {
			return s.SSL().AllowsUntrusted(address) || s.reverseAllowsUntrusted(address)
		},
	})
	if err != nil {
		return nil, err
	}
	p.AddAddon(&addon{server: s})
	p.SetShouldInterceptRule(func(req *http.Request) bool {
		// A reverse proxy's own HTTPS tunnel is captured regardless of the
		// decryption lists: it exists to be seen. Only this app knows the
		// per-run token, and the addon removes it from the exchange.
		if req.Header.Get(reverseTokenHeader) == s.reverseToken {
			return true
		}
		// RemoteAddr is supplied by the proxy's HTTP server, never a header.
		// Ownership was resolved from both ends of this accepted socket.
		var process procinfo.Process
		if local, ok := req.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
			addr := clientSocket{req.RemoteAddr, local.String()}
			s.mu.Lock()
			client := s.clients[addr].client
			s.mu.Unlock()
			// net/http retains this accepted TCP socket's LocalAddr object.
			// Equal address text alone could refer to a recycled connection.
			if client != nil && client.Conn.LocalAddr() == local {
				process = s.socketProcess(addr, client)
			}
		}
		return s.SSL().DecryptsProcess(requestHost(req), process.Path)
	})
	p.SetDialFallbackRule(func(req *http.Request) bool {
		s.rulesMu.RLock()
		defer s.rulesMu.RUnlock()
		return mayMapHost(s.rules, req.Host)
	})
	p.SetLazyInterceptRule(func(req *http.Request) bool {
		s.rulesMu.RLock()
		defer s.rulesMu.RUnlock()
		return mayMatchHost(s.rules, req.Host, RuleCodeMock)
	})
	p.SetUpstreamProxy(func(req *http.Request, address string) ([]proxy.UpstreamProxy, error) {
		snapshot, _ := s.upstream.Load().(*UpstreamSnapshot)
		if snapshot == nil {
			return nil, nil
		}
		return snapshot.resolve(req, address)
	})
	s.proxy = p
	s.defaultCA = p.GetCA()
	s.setCAPool(s.defaultCA.GetRootCA())
	if dir, err := os.MkdirTemp("", brand.Name+"-bodies-"); err == nil {
		s.bodyDir = dir
	}
	if resolver, err := dnsmap.Start(net.DefaultResolver); err == nil {
		s.dns = resolver
		s.dns.Install()
	}
	return s, nil
}

// Addr is the requested address before Start and the actual bound address after.
func (s *Server) Addr() string {
	s.listenMu.Lock()
	defer s.listenMu.Unlock()
	return s.addr
}

// Running reports whether this server owns an active proxy listener.
func (s *Server) Running() bool { return s.running.Load() }

// StateChanged signals replay, stream and uncaptured metadata changes.
// Notifications coalesce; the consumer rereads current state. It never closes.
func (s *Server) StateChanged() <-chan struct{} { return s.stateChanged }

func (s *Server) noteStateChanged() {
	select {
	case s.stateChanged <- struct{}{}:
	default:
	}
}

// Listening reports whether this server still owns its listener. Running can
// turn false before Serve exits; this is the socket state itself.
func (s *Server) Listening() bool {
	s.listenMu.Lock()
	defer s.listenMu.Unlock()
	return s.listener != nil
}

// CACertificate returns only the public CA certificate, in DER form. It never
// reads a CA bundle or exposes the signing key.
func (s *Server) CACertificate() []byte {
	ca := s.proxy.GetCertificate()
	return bytes.Clone(ca.Raw)
}

// ValidateSigningCA checks that PEM bytes are a matching CA certificate and
// private key, without changing the running proxy.
func ValidateSigningCA(certPEM, keyPEM []byte) error {
	_, err := mitmcert.NewCustomCA(certPEM, keyPEM)
	return err
}

// SetSigningCA replaces the CA that signs intercepted server certificates.
// Empty PEM arguments restore the app-generated CA. New connections use the
// new CA; existing connections keep the one they started with.
func (s *Server) SetSigningCA(certPEM, keyPEM []byte) error {
	if len(certPEM) == 0 && len(keyPEM) == 0 {
		if s.defaultCA == nil {
			return errors.New("no app-generated signing CA")
		}
		s.proxy.SetCA(s.defaultCA)
		s.setCAPool(s.defaultCA.GetRootCA())
		return nil
	}
	ca, err := mitmcert.NewCustomCA(certPEM, keyPEM)
	if err != nil {
		return err
	}
	s.proxy.SetCA(ca)
	s.setCAPool(ca.GetRootCA())
	return nil
}

func (s *Server) setCAPool(ca *x509.Certificate) {
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	s.caMu.Lock()
	s.caPool = pool
	s.caMu.Unlock()
}

func (s *Server) ownCAPool() *x509.CertPool {
	s.caMu.RLock()
	defer s.caMu.RUnlock()
	return s.caPool
}

// SetCertificates replaces the client certificates and extra roots used by
// authored sends, intercepted upstream TLS and reverse proxies. The snapshot
// is immutable: later edits in the caller do not change an in-flight send.
func (s *Server) SetCertificates(settings certs.Settings) {
	s.certs.Store(settings.Clone())
}

// Certificates returns a copy of the active certificate settings.
func (s *Server) Certificates() certs.Settings {
	return s.certificates().Clone()
}

func (s *Server) certificates() certs.Settings {
	settings, _ := s.certs.Load().(certs.Settings)
	return settings
}

// Flows is the stream of captured exchanges. It closes when the server does.
func (s *Server) Flows() <-chan Flow { return s.out }

// Dropped counts the flows the UI could not keep up with.
func (s *Server) Dropped() int64 { return s.dropped.Load() }

// SSLApp selects an executable for HTTPS inspection. Name is display-only;
// only an exact, nonempty Path can authorize inspection.
type SSLApp struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// SSLConfig says which domains or local executables the proxy decrypts.
// Nothing is decrypted until a domain/app is listed, or All is set. Exclude
// names hosts that are never decrypted, even when All or a broader rule
// matches. AllowUntrusted names hosts whose upstream certificate may be
// accepted without verification; verification is on by default.
type SSLConfig struct {
	All            bool     `json:"all"`
	Hosts          []string `json:"hosts,omitempty"`
	Exclude        []string `json:"exclude,omitempty"`
	AllowUntrusted []string `json:"allowUntrusted,omitempty"`
	Apps           []SSLApp `json:"apps,omitempty"`
}

// Excluded reports whether host must stay an encrypted tunnel. An exclude
// rule wins over every domain, app or All rule.
func (c SSLConfig) Excluded(host string) bool {
	host = sslHostname(host)
	for _, pattern := range c.Exclude {
		if rules.Host(host, []string{sslHostname(pattern)}) {
			return true
		}
	}
	return false
}

// Decrypts reports whether the current rules enable HTTPS inspection for host.
// Existing connections keep the rules they were opened with.
func (c SSLConfig) Decrypts(host string) bool {
	if c.Excluded(host) {
		return false
	}
	if c.All {
		return true
	}
	host = sslHostname(host)
	for _, pattern := range c.Hosts {
		if rules.Host(host, []string{sslHostname(pattern)}) {
			return true
		}
	}
	return false
}

// AllowsUntrusted reports whether an upstream certificate for address may be
// accepted without verification. A pattern may be a host, a path.Match glob
// ("*" and "?"), or "*.parent"; a pattern without a port matches every port.
// An empty list trusts nothing beyond the system and custom roots.
func (c SSLConfig) AllowsUntrusted(address string) bool {
	host, port := splitHostPortPattern(address)
	for _, pattern := range c.AllowUntrusted {
		patternHost, patternPort := splitHostPortPattern(pattern)
		if patternHost == "" || patternPort != "" && patternPort != port {
			continue
		}
		if rules.Host(host, []string{patternHost}) {
			return true
		}
	}
	return false
}

// splitHostPortPattern separates a host pattern from an optional port without
// treating a bare IPv6 address as a host with a port. Brackets are removed.
func splitHostPortPattern(raw string) (host, port string) {
	raw = strings.TrimSpace(raw)
	if h, p, err := net.SplitHostPort(raw); err == nil {
		return strings.Trim(h, "[]"), p
	}
	if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
		return strings.Trim(raw, "[]"), ""
	}
	if strings.Count(raw, ":") == 1 {
		if h, p, ok := strings.Cut(raw, ":"); ok && p != "" {
			return h, p
		}
	}
	return raw, ""
}

// DecryptsProcess adds opt-in executable rules to the host/global rules.
// Names, parent apps, path prefixes and unidentified clients never match, and
// an excluded host stays encrypted even for a selected executable.
func (c SSLConfig) DecryptsProcess(host, path string) bool {
	if c.Excluded(host) {
		return false
	}
	if c.Decrypts(host) {
		return true
	}
	return path != "" && slices.ContainsFunc(c.Apps, func(app SSLApp) bool {
		return app.Path != "" && app.Path == path
	})
}

// SSL rules describe domains, not ports. Accept authorities written by older
// versions of the UI as well as bare hostnames and bracketed IPv6 literals.
func sslHostname(host string) string {
	host = strings.TrimSpace(host)
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	return strings.TrimSuffix(host, ".")
}

// SetHosts sets the hosts the proxy dials elsewhere, as Host profiles map
// them, highest priority first: the request keeps its name, URL and Host
// header, and the proxy connects to the address, so a device's traffic
// reaches another machine as if the name pointed there. Open connections keep
// the address they dialled; DropConnections makes clients dial again.
func (s *Server) SetHosts(rules []hosts.Rule) error {
	if s.dns == nil {
		return errors.New("the DNS server did not start")
	}
	s.dns.SetRules(slices.Clone(rules))
	return nil
}

// DropConnections closes every client connection, so the next requests dial
// again and pick up changed Host profiles. It returns how many it closed.
func (s *Server) DropConnections() int {
	s.mu.Lock()
	open := make([]*proxy.ClientConn, 0, len(s.clients))
	for _, id := range s.clients {
		open = append(open, id.client)
	}
	s.mu.Unlock()
	for _, client := range open {
		_ = client.Conn.Close()
	}
	return len(open)
}

// DNSHit is a flow whose target a Host profile changed: the host, the
// address, and the profile and line that mapped it.
type DNSHit struct {
	Name    string
	IP      net.IP
	Profile string
	Line    int
	At      time.Time
}

// LastDNSMatch is the last flow a mapping changed, for the UI to show.
func (s *Server) LastDNSMatch() (DNSHit, bool) {
	hit, ok := s.lastDNS.Load().(DNSHit)
	return hit, ok
}

// noteDNS records the mapping a flow's dial goes through, for the app the flow
// came from, and hands an app-scoped rule's address to the dial that follows:
// the server answers a name, not an app, so the flow scopes it.
func (s *Server) noteDNS(f *proxy.Flow) {
	if s.dns == nil || f.Request == nil || f.Request.URL == nil {
		return
	}
	host := f.Request.URL.Hostname()
	if host == "" {
		return
	}
	rules := s.dns.Rules()
	app := s.clientProcessReady(f).Name
	if app == "" && slices.ContainsFunc(rules, func(r hosts.Rule) bool { return len(r.Apps) > 0 }) {
		app = s.clientProcess(f).Name
	}
	rule, ok := hosts.Lookup(rules, host, app)
	if !ok {
		return
	}
	hit := DNSHit{Name: host, IP: rule.IP, Profile: rule.Profile, Line: rule.Line, At: time.Now()}
	s.mu.Lock()
	s.dnsHits[f.Id] = hit
	s.mu.Unlock()
	s.lastDNS.Store(hit)
	if len(rule.Apps) > 0 {
		f.Request.SetDialIP(rule.IP)
	}
}

// SetSSL sets what the proxy decrypts.
func (s *Server) SetSSL(c SSLConfig) {
	c.Hosts = slices.Clone(c.Hosts)
	c.Exclude = slices.Clone(c.Exclude)
	c.AllowUntrusted = slices.Clone(c.AllowUntrusted)
	c.Apps = slices.Clone(c.Apps)
	s.ssl.Store(c)
}

// SSL is what the proxy decrypts.
func (s *Server) SSL() SSLConfig {
	c, _ := s.ssl.Load().(SSLConfig)
	c.Hosts = slices.Clone(c.Hosts)
	c.Exclude = slices.Clone(c.Exclude)
	c.AllowUntrusted = slices.Clone(c.AllowUntrusted)
	c.Apps = slices.Clone(c.Apps)
	return c
}

// ParseSSL reads the SSL proxying settings; no data decrypts nothing.
func ParseSSL(data []byte) (SSLConfig, error) {
	var c SSLConfig
	if len(data) == 0 {
		return c, nil
	}
	err := json.Unmarshal(data, &c)
	return c, err
}

// SetIgnore sets the hosts whose flows the table does not show, for traffic
// that is noise: they are still proxied.
func (s *Server) SetIgnore(patterns []string) {
	s.ignoreList.Store(slices.Clone(patterns))
}

// Ignore lists the hosts whose flows are not shown.
func (s *Server) Ignore() []string {
	patterns, _ := s.ignoreList.Load().([]string)
	return patterns
}

// ignored reports whether host is one whose flows are dropped.
func (s *Server) ignored(host string) bool {
	return rules.Host(host, s.Ignore())
}

// SetIgnoreApps sets the apps whose flows the table does not show, for a
// browser's background traffic.
func (s *Server) SetIgnoreApps(apps []string) {
	s.ignoreApps.Store(slices.Clone(apps))
}

// IgnoreApps lists the apps whose flows are not shown.
func (s *Server) IgnoreApps() []string {
	apps, _ := s.ignoreApps.Load().([]string)
	return apps
}

// ignoredApp reports whether the flow of an app is dropped.
func (s *Server) ignoredApp(name string) bool {
	return rules.App(name, s.IgnoreApps())
}

// AllowList narrows the table to the traffic being debugged. While On, only
// flows to a host in Hosts or from an app in Apps are shown, the rest is
// still proxied; with both empty nothing is. The ignore lists still apply.
type AllowList struct {
	On          bool
	Hosts, Apps []string
}

// SetAllow sets the allow list.
func (s *Server) SetAllow(l AllowList) {
	l.Hosts, l.Apps = slices.Clone(l.Hosts), slices.Clone(l.Apps)
	s.allowList.Store(l)
}

// Allow returns the allow list.
func (s *Server) Allow() AllowList {
	l, _ := s.allowList.Load().(AllowList)
	return l
}

// allows reports whether a flow to host from app is shown.
func (l AllowList) allows(host, app string) bool {
	return !l.On || rules.Host(host, l.Hosts) || rules.App(app, l.Apps)
}

// ParseIgnore reads a list of hosts or apps, one per line; a line starting
// with # is a comment.
func ParseIgnore(data []byte) []string {
	var patterns []string
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, line)
	}
	return patterns
}

// requestHost is the host a request goes to, without its port.
func requestHost(req *http.Request) string {
	if req == nil {
		return ""
	}
	if host := req.URL.Hostname(); host != "" {
		return host
	}
	host, _, err := net.SplitHostPort(req.Host)
	if err != nil {
		return req.Host
	}
	return host
}

// SetRules replaces the rules the proxy applies to new requests. Invalid
// snapshots leave the running configuration unchanged, just as SaveRules does.
func (s *Server) SetRules(rules []Rule) error {
	if err := ValidateRules(rules); err != nil {
		return err
	}
	s.rulesMu.Lock()
	s.rules = cloneRules(GroupRules(rules))
	for i, r := range s.rules {
		if r.Type == RuleRewrite {
			w, _ := CompileRewrite(r.Target)
			s.rules[i].rewrite = &w
		}
	}
	s.rulesMu.Unlock()
	return nil
}

// Rules returns the rules in force.
func (s *Server) Rules() []Rule {
	s.rulesMu.RLock()
	defer s.rulesMu.RUnlock()
	return cloneRules(s.rules)
}

// RuleHits is how many exchanges r changed since launch, or since it was
// last edited.
func (s *Server) RuleHits(r Rule) int {
	s.rulesMu.RLock()
	defer s.rulesMu.RUnlock()
	return s.hits[r.key()]
}

func (s *Server) hit(r Rule) {
	s.rulesMu.Lock()
	if s.hits == nil {
		s.hits = make(map[string]int)
	}
	s.hits[r.key()]++
	s.rulesMu.Unlock()
}

// UpstreamSnapshot is one immutable upstream configuration. Passwords live in
// the upstream.Config's credential URLs and are never part of settings.
type UpstreamSnapshot struct {
	settings upstream.Settings
	cfg      *upstream.Config
	err      error
	// gen orders asynchronous loads. A result from an older generation is
	// discarded instead of replacing a save or import that started later.
	gen uint64
}

func (u *UpstreamSnapshot) resolve(req *http.Request, address string) ([]proxy.UpstreamProxy, error) {
	if u.err != nil {
		return nil, u.err
	}
	if u.cfg == nil {
		return nil, nil
	}
	host, port := splitHostPort(address)
	decision, err := u.cfg.ResolveContext(req.Context(), upstreamURL(req, address), host, port)
	if err != nil {
		return nil, err
	}
	out := make([]proxy.UpstreamProxy, len(decision.Candidates))
	for i, candidate := range decision.Candidates {
		out[i].Reason = candidate.Reason
		if candidate.Proxy == nil {
			continue
		}
		out[i].URL = candidate.Proxy.URL
		// NTLM's challenge is tied to one connection, so every candidate
		// resolution builds a fresh exchange for this request.
		session, err := u.cfg.NTLMSession(candidate.Proxy)
		if err != nil {
			return nil, err
		}
		if session != nil {
			out[i].Auth = &proxy.ProxyAuth{Initial: session.Initial(), Answer: session.Answer}
		}
	}
	return out, nil
}

func splitHostPort(address string) (string, int) {
	host, rawPort, err := net.SplitHostPort(address)
	if err != nil {
		return strings.Trim(address, "[]"), 0
	}
	port, _ := strconv.Atoi(rawPort)
	return host, port
}

// upstreamURL is what a PAC script sees. HTTPS (and WSS) uses the origin
// only, as browsers do, so a script matching https://example.com/* works for
// a CONNECT on any port. HTTP keeps its path and query.
func upstreamURL(req *http.Request, address string) string {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		host, port = strings.Trim(address, "[]"), ""
	}
	scheme := "http"
	if req.Method == http.MethodConnect {
		scheme = "https"
	} else if req.URL != nil {
		switch req.URL.Scheme {
		case "https", "wss":
			scheme = "https"
		case "http", "ws":
			scheme = "http"
		}
	}
	if scheme == "https" {
		authority := host
		if port != "" && port != "443" {
			authority = net.JoinHostPort(host, port)
		} else if strings.Contains(host, ":") {
			authority = "[" + host + "]"
		}
		return "https://" + authority + "/"
	}
	if req.URL != nil && req.URL.Host != "" {
		if reqHost, _, err := net.SplitHostPort(address); err == nil && strings.EqualFold(req.URL.Hostname(), reqHost) {
			u := *req.URL
			if u.Scheme == "" || u.Scheme == "ws" {
				u.Scheme = "http"
			}
			return u.String()
		}
	}
	return "http://" + address + "/"
}

// SetUpstreamConfig replaces the host rules, bypass list, PAC script and
// default upstream. Passwords are supplied separately and are never part of
// the settings. Invalid configuration leaves the running one unchanged, so a
// failed edit cannot silently turn a working proxy into a direct connection.
func (s *Server) SetUpstreamConfig(settings upstream.Settings, passwords map[string]string) error {
	settings = settings.Normalize()
	cfg, err := upstream.New(settings, passwords)
	if err != nil {
		return err
	}
	s.upstream.Store(&UpstreamSnapshot{settings: settings.Clone(), cfg: cfg})
	return nil
}

// storeUpstream installs next unless a snapshot from a newer generation is
// already active. It returns whether next was installed.
func (s *Server) storeUpstream(gen uint64, next *UpstreamSnapshot) bool {
	for {
		current, _ := s.upstream.Load().(*UpstreamSnapshot)
		if current != nil && current.gen > gen {
			return false
		}
		if current == nil {
			s.upstream.Store(next)
			return true
		}
		if s.upstream.CompareAndSwap(current, next) {
			return true
		}
	}
}

// SetUpstreamConfigAt is SetUpstreamConfig for an asynchronous load. A result
// from an older generation is discarded instead of replacing a later save.
func (s *Server) SetUpstreamConfigAt(gen uint64, settings upstream.Settings, passwords map[string]string) (bool, error) {
	settings = settings.Normalize()
	cfg, err := upstream.New(settings, passwords)
	if err != nil {
		return false, err
	}
	return s.storeUpstream(gen, &UpstreamSnapshot{settings: settings.Clone(), cfg: cfg, gen: gen}), nil
}

// SetUpstreamPreparedAt installs an already-loaded configuration for gen,
// unless a newer generation is active.
func (s *Server) SetUpstreamPreparedAt(gen uint64, settings upstream.Settings, cfg *upstream.Config) bool {
	return s.storeUpstream(gen, &UpstreamSnapshot{settings: settings.Normalize().Clone(), cfg: cfg, gen: gen})
}

// SetUpstreamConfigFailClosed is SetUpstreamConfig for startup, where no
// previous configuration exists. A load failure is stored and returned for
// every request, so an unreachable PAC URL or VPN does not silently send
// traffic directly. placeholder must be the snapshot returned by
// SetUpstreamUnavailable; the result is installed only if it is still current,
// so a user save or import that replaced it wins.
func (s *Server) SetUpstreamConfigFailClosed(placeholder *UpstreamSnapshot, settings upstream.Settings, passwords map[string]string) (applied bool, err error) {
	settings = settings.Normalize()
	cfg, err := upstream.New(settings, passwords)
	next := &UpstreamSnapshot{settings: settings.Clone(), cfg: cfg, err: err, gen: placeholder.gen}
	if !s.upstream.CompareAndSwap(placeholder, next) {
		return false, nil
	}
	return true, err
}

// SetUpstreamUnavailable installs a temporary error for requests while a
// configuration is loading and returns the snapshot token that
// SetUpstreamConfigFailClosed may replace. A later configuration store makes
// the token stale.
func (s *Server) SetUpstreamUnavailable(settings upstream.Settings, err error) *UpstreamSnapshot {
	snapshot := &UpstreamSnapshot{settings: settings.Clone(), err: err}
	s.upstream.Store(snapshot)
	return snapshot
}

// SetUpstreamUnavailableAt installs a temporary error for gen, unless a newer
// generation is active. It returns whether the snapshot was installed.
func (s *Server) SetUpstreamUnavailableAt(gen uint64, settings upstream.Settings, err error) bool {
	return s.storeUpstream(gen, &UpstreamSnapshot{settings: settings.Clone(), err: err, gen: gen})
}

// UpstreamError is the error the active configuration failed with, or nil.
func (s *Server) UpstreamError() error {
	snapshot, _ := s.upstream.Load().(*UpstreamSnapshot)
	if snapshot == nil {
		return nil
	}
	return snapshot.err
}

// UpstreamConfig returns the active host rules, bypass list, PAC source and
// default upstream, without passwords.
func (s *Server) UpstreamConfig() upstream.Settings {
	snapshot, _ := s.upstream.Load().(*UpstreamSnapshot)
	if snapshot == nil {
		return upstream.Settings{}
	}
	return snapshot.settings.Clone()
}

// ScriptErrors counts the hooks that failed or timed out.
func (s *Server) ScriptErrors() int64 { return s.scriptErrors.Load() }

// SetBreak turns breakpoints on or off. With them off, no request pauses.
func (s *Server) SetBreak(on bool) {
	s.breakOn.Store(on)
	if !on {
		s.bpMu.Lock()
		for id, ch := range s.bpWait {
			ch <- Decision{Original: true}
			delete(s.bpWait, id)
		}
		s.bpMu.Unlock()
	}
}

// defaultBreakWait is how long a paused exchange waits for its user before it
// goes on unchanged.
const defaultBreakWait = 2 * time.Minute

// SetBreakWait sets how long a paused exchange waits for a decision; zero
// restores the default. A pause that has begun keeps the timer it started with.
func (s *Server) SetBreakWait(d time.Duration) { s.breakWait.Store(int64(d)) }

// Breaking reports whether breakpoints are on.
func (s *Server) Breaking() bool { return s.breakOn.Load() }

// ReserveIDs claims n consecutive IDs from the capture sequence, so imported
// rows cannot collide with later live traffic. It returns the first reserved
// ID, or 0 when n is not positive. The capture engine allocates live flows
// from the same counter.
func (s *Server) ReserveIDs(n int) int {
	if s == nil || n <= 0 {
		return 0
	}
	first := s.nextID.Add(int64(n)) - int64(n) + 1
	return int(first)
}

// Frames is the stream of WebSocket messages and SSE events, by flow.
func (s *Server) Frames() <-chan FrameEvent { return s.frames }

// BodyDir is the directory the capture spills large bodies and long messages
// to; empty when the process had no writable temp directory. The directory is
// removed when the server closes.
func (s *Server) BodyDir() string {
	if s == nil {
		return ""
	}
	return s.bodyDir
}

// FrameDropped counts the messages a full queue took, which the sequence
// numbers of the frames that did arrive also show as gaps.
func (s *Server) FrameDropped() int64 { return s.frameDrops.Load() }

// Breakpoints is the stream of paused exchanges waiting for a decision.
func (s *Server) Breakpoints() <-chan Breakpoint { return s.breakpoints }

// Resume answers a paused exchange. It reports false when the breakpoint is
// no longer waiting, as after a timeout.
func (s *Server) Resume(id int, d Decision) bool {
	s.bpMu.Lock()
	ch, ok := s.bpWait[id]
	delete(s.bpWait, id)
	s.bpMu.Unlock()
	if !ok {
		return false
	}
	ch <- d
	return true
}

// maybeBreak pauses the flow when breakpoints are on and a break rule matches,
// and applies what the UI decided. It returns the decision, or nil when the
// exchange should go on unchanged.
func (s *Server) maybeBreak(f *proxy.Flow, phase Phase) *Decision {
	if !s.breakOn.Load() || f.Request == nil {
		return nil
	}
	raw := f.Request.URL.String()
	r, ok := s.breakRule(s.ruleRequest(f), phase)
	if !ok {
		return nil
	}
	s.hit(r)
	markFlow(f, r.Color, false)

	bp := Breakpoint{
		Phase:  phase,
		Method: f.Request.Method,
		URL:    raw,
	}
	if phase == PhaseResponse && f.Response != nil {
		bp.Status = f.Response.StatusCode
		bp.Header = f.Response.Header.Clone()
	} else {
		bp.Header = f.Request.Header.Clone()
	}
	// The engine's DecodedBody would allocate the whole decoded payload.
	// The breakpoint reads only the editor's share from these wire bytes.
	body := f.Request.Body
	encoding := f.Request.Header.Get("Content-Encoding")
	if phase == PhaseResponse && f.Response != nil {
		body = f.Response.Body
		encoding = f.Response.Header.Get("Content-Encoding")
	}
	source := breakpointBody{wire: body, enc: strings.ToLower(strings.TrimSpace(encoding))}
	view := source.view()
	if view.undecodable {
		source = breakpointBody{wire: body, rawOnly: true}
		view = source.view()
	}
	source.known = true
	bp.Body, bp.BodySize, bp.BodyReadOnly = view.text, int64(view.size), view.readOnly
	bp.source = source
	pausedAt := time.Now()
	ctx := context.Background()
	if raw := f.Request.Raw(); raw != nil {
		// The request context ends with the connection, including when the
		// engine's own Proxy.Close closes an in-flight decrypt.
		ctx = raw.Context()
	}
	d := s.waitBreakpoint(ctx, bp)
	if d != nil && bp.BodyReadOnly && d.BodyFile == "" {
		// A binary, undecodable or oversized body never round-trips through
		// text. A file is the only way to replace it; every other decision
		// keeps the original bytes, even if a caller sends edited text.
		d.KeepBody, d.Body = true, ""
	}
	// The user's time at the breakpoint is not network time.
	s.mu.Lock()
	if start, ok := s.started[f.Id]; ok {
		s.started[f.Id] = start.Add(time.Since(pausedAt))
	}
	s.mu.Unlock()
	return d
}

func (s *Server) waitBreakpoint(ctx context.Context, bp Breakpoint) *Decision {
	id := int(s.bpNext.Add(1))
	ch := make(chan Decision, 1)
	done := make(chan struct{})
	bp.ID, bp.Done = id, done
	defer close(done)
	s.bpMu.Lock()
	if !s.breakOn.Load() || ctx.Err() != nil {
		s.bpMu.Unlock()
		return nil
	}
	s.bpWait[id] = ch
	s.bpMu.Unlock()
	defer func() {
		s.bpMu.Lock()
		delete(s.bpWait, id)
		s.bpMu.Unlock()
	}()
	if !s.sendBreakpoint(bp) {
		return nil
	}
	select {
	case decided := <-ch:
		if !decided.Original {
			return &decided
		}
	case <-ctx.Done():
	case <-s.closed:
	case <-time.After(s.breakTimeout()):
	}
	return nil
}

// BreakWait reports how long a paused exchange waits for a decision.
func (s *Server) BreakWait() time.Duration { return s.breakTimeout() }

func (s *Server) breakTimeout() time.Duration {
	if d := time.Duration(s.breakWait.Load()); d > 0 {
		return d
	}
	return defaultBreakWait
}

// ruleRequest is what the rules look at in an exchange, as it is now: after
// a Map Remote rule, the URL it was sent to.
func (s *Server) ruleRequest(f *proxy.Flow) rules.Request {
	s.rulesMu.RLock()
	needed := slices.ContainsFunc(s.rules, func(r Rule) bool {
		return r.Operation != "" && !r.Disabled && (r.Scenario == "" || r.ScenarioActive)
	})
	needsApp := slices.ContainsFunc(s.rules, func(r Rule) bool {
		return !r.Disabled && (len(r.Apps) > 0 || r.Type == RuleRewrite && strings.Contains(r.Target, "client.app"))
	})
	s.rulesMu.RUnlock()
	app := s.clientProcessReady(f).Name
	if needsApp && app == "" {
		app = s.clientProcess(f).Name
	}
	req := rules.Request{URL: f.Request.URL.String(), Method: f.Request.Method, Host: f.Request.URL.Hostname(),
		App: app, Header: f.Request.Header}
	if !needed {
		return req
	}
	var body []byte
	if req.Method == http.MethodPost {
		// Streamed or oversized requests cannot supply verified operation names.
		// Bound decompression as well as the GraphQL parser; never inspect a prefix.
		if f.Request.Body == nil || len(f.Request.Body) > 1<<20 {
			return req
		}
		decoder, err := newDecoder(req.Header.Get("Content-Encoding"), bytes.NewReader(f.Request.Body))
		if err != nil {
			return req
		}
		defer decoder.Close()
		body, err = io.ReadAll(io.LimitReader(decoder, 1<<20+1))
		if err != nil || len(body) > 1<<20 {
			return req
		}
	}
	operations, err := graphql.RequestOperations(req.Method, req.URL, req.Header.Get("Content-Type"), string(body))
	if err == nil {
		for _, op := range operations {
			if op.Name != "" {
				req.Operations = append(req.Operations, op.Name)
			}
		}
	}
	return req
}

// breakRule is the first breakpoint rule that pauses an exchange in phase.
func (s *Server) breakRule(req rules.Request, phase Phase) (Rule, bool) {
	want := RuleBreak
	if phase == PhaseResponse {
		want = RuleBreakResponse
	}
	s.rulesMu.RLock()
	defer s.rulesMu.RUnlock()
	for _, r := range s.rules {
		if r.Type == want && r.matches(req) {
			return r, true
		}
	}
	return Rule{}, false
}

// willBreakResponse reports whether a response for this flow will pause, so
// the Response hook leaves publishing to the stream modifier.
func (s *Server) willBreakResponse(f *proxy.Flow) bool {
	if !s.breakOn.Load() || f.Request == nil {
		return false
	}
	_, ok := s.breakRule(s.ruleRequest(f), PhaseResponse)
	return ok
}

// ParseRules reads and validates rules, in RuleOrder; no data is no rules.
func ParseRules(data []byte) ([]Rule, error) {
	if len(data) == 0 {
		return nil, nil
	}
	data, err := store.Rules.Read(data)
	if err != nil {
		return nil, err
	}
	var file rulesFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	if err := ValidateRules(file.Rules); err != nil {
		return nil, err
	}
	return GroupRules(file.Rules), nil
}

// LoadRules reads a rules file. A missing file is no rules, not an error.
func LoadRules(path string) ([]Rule, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	rules, err := ParseRules(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return rules, nil
}

// Start binds its own listener synchronously, then serves it in the background.
// It never mistakes another application's listener for this proxy.
func (s *Server) Start() error {
	s.listenMu.Lock()
	select {
	case <-s.closed:
		s.listenMu.Unlock()
		return net.ErrClosed
	default:
	}
	if s.listener != nil {
		s.listenMu.Unlock()
		return errors.New("proxy already started")
	}
	ln, err := net.Listen("tcp", s.addr)
	if err != nil && s.autoPort {
		var fallbackErr error
		ln, fallbackErr = net.Listen("tcp", "127.0.0.1:0")
		if fallbackErr != nil {
			s.listenMu.Unlock()
			return fmt.Errorf("preferred proxy address: %w; automatic port: %w", err, fallbackErr)
		}
	} else if err != nil {
		s.listenMu.Unlock()
		return err
	}
	s.listener, s.addr = ln, ln.Addr().String()
	s.running.Store(true)
	applog.For("proxy").Debug("proxy listener started", "address", s.addr)
	serveLn := ln
	s.serveWG.Add(1)
	go errorsx.Guard(func() {
		defer s.serveWG.Done()
		defer s.running.Store(false)
		_ = s.proxy.Serve(serveLn)
	})
	// The extra entries belong to this listener's lifetime: start them while
	// the listener lock is held, so a concurrent Close cannot miss them.
	// Reverse proxies bind first, so an automatic SOCKS5 port cannot land on
	// one of their fixed ports.
	s.startReverseProxies(s.addr, "")
	s.startSOCKS()
	s.listenMu.Unlock()
	return nil
}

// Stop closes the listening socket and the extra entries, and leaves the
// server ready to Start again with the same settings. Close is the one-way
// shutdown at quit; Stop is the capture switch.
func (s *Server) Stop() error {
	s.listenMu.Lock()
	defer s.listenMu.Unlock()
	if s.listener == nil {
		return nil
	}
	s.running.Store(false)
	s.stopSOCKS()
	s.stopReverseProxies()
	s.DropConnections()
	err := s.listener.Close()
	s.listener = nil
	applog.For("proxy").Debug("proxy listener stopped")
	return err
}

// Close stops the proxy and closes the queues the UI reads: Flows, frames
// and breakpoints. Their collectors are blocking range loops.
func (s *Server) Close() error {
	var err error
	s.closeOnce.Do(func() {
		s.listenMu.Lock()
		s.socketMu.Lock()
		close(s.closed)
		s.socketMu.Unlock()
		s.lookupMu.Lock()
		s.lookupClosed = true
		s.lookupMu.Unlock()
		s.running.Store(false)
		// The extra entries are this server's own listeners and connections.
		s.stopSOCKS()
		s.stopReverseProxies()
		// net/http does not own hijacked WebSocket/CONNECT sockets.
		s.DropConnections()
		s.socketWG.Wait()
		// The process lookups also select on closed; join their workers.
		s.lookupWG.Wait()
		// Let net/http close its registered listener first. Closing the raw
		// listener first races Serve's unregister with http.Server.Close,
		// which can then report a duplicate close as a shutdown failure.
		err = s.proxy.Close()
		// Serve may not have registered it yet. Close marks net/http shut
		// down, so a late Serve cannot register this fallback listener.
		if s.listener != nil {
			if e := s.listener.Close(); !errors.Is(e, net.ErrClosed) {
				err = errors.Join(err, e)
			}
		}
		s.serveWG.Wait()
		s.listenMu.Unlock()
		if s.dns != nil {
			_ = s.dns.Close()
		}
		// Nothing may publish into the queues once they are closed. The
		// senders guard their non-blocking sends with sendMu and sendClosed
		// because HTTP handlers are not part of socketWG.
		s.sendMu.Lock()
		s.sendClosed = true
		close(s.out)
		close(s.frames)
		close(s.breakpoints)
		s.sendMu.Unlock()
		s.mu.Lock()
		streams := s.streams
		s.streams = make(map[uuid.UUID]*streamBodies)
		s.trailers = make(map[uuid.UUID]*flowTrailers)
		s.mu.Unlock()
		for _, st := range streams {
			st.release()
		}
		if s.bodyDir != "" {
			_ = os.RemoveAll(s.bodyDir)
		}
	})
	return err
}

// Replay sends the flow's request again through this proxy. It returns the
// response to this send, independently of the capture queue, so concurrent
// sends of the same URL cannot pick up each other's responses. The preview
// keeps at most 8 MiB; the capture still keeps the complete exchange.
func (s *Server) Replay(ctx context.Context, f Flow) (Flow, error) {
	return s.replay(ctx, f, nil, TransferPolicy{HTTPVersion: replayHTTPVersion(f)}, false)
}

// replayHTTPVersion repeats the protocol the client spoke, as Proxyman's
// Repeat does: an HTTPS exchange sent over HTTP/2 negotiates HTTP/2 again,
// falling back through ALPN when the server no longer offers it. Everything
// else, including a flow without its connection, replays over HTTP/1.1.
// Authored requests choose their own version.
func replayHTTPVersion(f Flow) string {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(f.Conn.Proto)), "http/2") {
		return "1.1"
	}
	scheme := f.Scheme
	if u, err := url.Parse(flowURL(f)); scheme == "" && err == nil {
		scheme = u.Scheme
	}
	if !strings.EqualFold(scheme, "https") {
		return "1.1" // h2c is not something the replay transport speaks
	}
	return ""
}

type replaySourceKey struct{}

type replayOrigin struct {
	source           int
	run              string
	withoutRecording bool
	// exchange receives the upstream transfer framing the proxy observed.
	// The proxy may re-frame the body it returns, so its downstream response
	// alone does not say what the server answered with.
	exchange *replayExchange
}

type replayExchange struct {
	mu       sync.Mutex
	transfer []string
	tls      *TLSEvidence
}

func (e *replayExchange) record(encodings []string, evidence *TLSEvidence) {
	e.mu.Lock()
	e.transfer = slices.Clone(encodings)
	e.tls = evidence
	e.mu.Unlock()
}

func (e *replayExchange) response(resp *http.Response) ([]string, *TLSEvidence) {
	e.mu.Lock()
	defer e.mu.Unlock()
	evidence := e.tls
	if resp.TLS != nil {
		leg := tlsLeg(resp.TLS, false)
		if evidence != nil && evidence.Client != nil {
			evidence = &TLSEvidence{Client: leg, Server: evidence.Server}
		} else {
			evidence = &TLSEvidence{Direct: leg}
		}
	}
	return slices.Clone(e.transfer), evidence
}

// ReplayWithCookies uses the request workspace's cookie jar, including across
// redirects. Ordinary capture replay deliberately does not inherit login state.
// Regression checks stop at the original response instead of following redirects.
func (s *Server) ReplayWithCookies(ctx context.Context, f Flow, jar http.CookieJar, followRedirects bool) (Flow, error) {
	policy := TransferPolicy{}
	if !followRedirects {
		policy.Redirects.Mode = RedirectManual
	}
	return s.ReplayWithPolicy(ctx, f, jar, policy)
}

// flowURL is the URL a replay of f requests.
func flowURL(f Flow) string {
	if f.URL != "" {
		return f.URL
	}
	return f.Scheme + "://" + f.Host + f.Path
}

// NewReplayRequest builds the HTTP request a replay of f sends and returns its
// body as sent. Hop-by-hop headers are removed, a captured Host moves to
// Request.Host where Go's transport reads it, and the body comes from f's
// string or spilled file.
func NewReplayRequest(ctx context.Context, f Flow) (*http.Request, string, error) {
	raw := f.RequestBody
	if f.RequestBodyFile != "" {
		if spilled, err := os.ReadFile(f.RequestBodyFile); err == nil {
			raw = string(spilled)
		}
	}
	var body io.Reader
	if f.RequestBodySource != nil {
		stream, err := f.RequestBodySource.Open()
		if err != nil {
			return nil, "", err
		}
		body = stream
	} else if raw != "" {
		body = strings.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, f.Method, flowURL(f), body)
	if err != nil {
		if closer, ok := body.(io.Closer); ok {
			_ = closer.Close()
		}
		return nil, "", err
	}
	if f.RequestBodySource != nil {
		length := f.RequestBodySource.Len()
		req.ContentLength = length
		req.GetBody = f.RequestBodySource.Open
		if length == 0 {
			if closer, ok := body.(io.Closer); ok {
				_ = closer.Close()
			}
			req.Body = http.NoBody
			req.GetBody = func() (io.ReadCloser, error) { return http.NoBody, nil }
		}
	}
	for key, values := range f.RequestHeader {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	StripHopHeaders(req.Header)
	// A captured Host header is sent as the request's Host, which Go's
	// transport takes from Request.Host rather than Header. Ordinary proxy
	// captures have none: their URL names the host.
	if host := req.Header.Get("Host"); host != "" {
		req.Host = host
		req.Header.Del("Host")
	}
	return req, raw, nil
}

// RedirectPolicy keeps imported cURL transfer behavior distinct from ordinary
// workspace sends. The zero value follows Go's standard ten requests. Max is
// the number of redirects to follow; zero keeps the mode's default: 10, or
// 50 for cURL's -L.
type RedirectPolicy struct {
	Mode       string `json:"mode,omitempty"`
	Max        int    `json:"max,omitempty"`
	KeepMethod bool   `json:"keepMethod,omitzero"`
	// KeepBody restores the original body when KeepMethod keeps the method
	// through a 301, 302 or 303. curl's -X keeps the method without it.
	KeepBody bool `json:"keepBody,omitzero"`
	// KeepAuthorization sends the original Authorization header to a redirect
	// on another host; off strips it, even to a subdomain.
	KeepAuthorization bool `json:"keepAuthorization,omitzero"`
	// RemoveReferer leaves the automatic Referer off every redirect.
	RemoveReferer bool `json:"removeReferer,omitzero"`
	// DropContentType marks curl's implicit form Content-Type, not a -H header.
	// It disappears with the body; explicitly authored headers survive redirects.
	DropContentType bool `json:"dropContentType,omitzero"`
}

const (
	RedirectDefault = ""
	RedirectManual  = "manual"
	RedirectCurl    = "curl"
)

// Limit is the number of redirects to follow.
func (p RedirectPolicy) Limit() int {
	if p.Max > 0 {
		return p.Max
	}
	if p.Mode == RedirectCurl {
		return 50
	}
	return 10
}

// Checker is the CheckRedirect a client sending first uses under p. Manual
// stops at the first response; cURL keeps -X's method, drops a form
// Content-Type with the body and never widens Authorization or Cookie;
// otherwise Go's redirects apply up to Limit. The request-level switches can
// keep the original method and body, keep Authorization across hosts, or
// remove the automatic Referer.
func (p RedirectPolicy) Checker(first *http.Request) func(*http.Request, []*http.Request) error {
	if p.Mode == RedirectManual {
		return func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	if p.Mode == RedirectCurl {
		bodyDropped := false
		return func(next *http.Request, via []*http.Request) error {
			if limit := p.Limit(); len(via) > limit {
				return fmt.Errorf("stopped after %d redirects", limit)
			}
			if next.URL.Scheme != "http" && next.URL.Scheme != "https" {
				return errors.New("redirects require HTTP(S)")
			}
			p.keepRedirectShape(first, next, &bodyDropped)
			for _, name := range []string{"Content-Type", "Content-Encoding", "Content-Language", "Content-Location"} {
				if values := first.Header.Values(name); len(values) > 0 {
					next.Header[name] = slices.Clone(values)
				}
			}
			// A multipart type names the boundary of the body it came with. curl
			// writes it for that body alone, so it goes when the body does: a
			// server given only the type waits for a form that never comes.
			contentType := strings.ToLower(first.Header.Get("Content-Type"))
			if bodyDropped && (strings.HasPrefix(contentType, "multipart/form-data") ||
				p.DropContentType && contentType == "application/x-www-form-urlencoded") {
				next.Header.Del("Content-Type")
			}
			// curl does not enable automatic Referer generation without --auto-referer.
			next.Header.Del("Referer")
			if value := first.Header.Get("Referer"); value != "" && !p.RemoveReferer {
				next.Header.Set("Referer", value)
			}
			// Bound Authorization to the original origin; literal cookies to the
			// original host (cookie domains do not include ports). Unlike Go's
			// defaults, never widen either to subdomains or restore stripped values.
			for _, previous := range via {
				if !p.KeepAuthorization && originOf(previous.URL) != originOf(next.URL) {
					next.Header.Del("Authorization")
				}
				if !strings.EqualFold(previous.URL.Hostname(), next.URL.Hostname()) {
					next.Header.Del("Cookie")
				}
			}
			if p.KeepAuthorization {
				restoreAuthorization(first, next)
			}
			if p.RemoveReferer {
				next.Header.Del("Referer")
			}
			return nil
		}
	}
	limit := p.Limit()
	return func(next *http.Request, via []*http.Request) error {
		if len(via) > limit {
			return fmt.Errorf("stopped after %d redirects", limit)
		}
		if p.KeepMethod {
			var bodyDropped bool
			p.keepRedirectShape(first, next, &bodyDropped)
		}
		// Go's copier keeps Authorization for the same domain and subdomains.
		// The request's setting is about the host, so make the boundary exact.
		// A chain that leaves a host and comes back still crossed one.
		crossed := false
		for _, previous := range via {
			if !strings.EqualFold(previous.URL.Hostname(), next.URL.Hostname()) {
				crossed = true
				break
			}
		}
		if crossed {
			if p.KeepAuthorization {
				restoreAuthorization(first, next)
			} else {
				next.Header.Del("Authorization")
			}
		}
		if p.RemoveReferer {
			next.Header.Del("Referer")
		}
		return nil
	}
}

// keepRedirectShape restores the method, and with KeepBody the body, that Go's
// 301, 302 and 303 handling would otherwise replace with GET and no body.
func (p RedirectPolicy) keepRedirectShape(first, next *http.Request, bodyDropped *bool) {
	switch next.Response.StatusCode {
	case 301, 302, 303:
		if !p.KeepMethod {
			*bodyDropped = true
			return
		}
		next.Method = first.Method
		if p.KeepBody && first.GetBody != nil {
			if body, err := first.GetBody(); err == nil {
				next.Body, next.ContentLength = body, first.ContentLength
				*bodyDropped = false
				return
			}
		}
		*bodyDropped = true
	}
}

// restoreAuthorization puts the first request's Authorization on next. Go may
// have stripped it as a cross-domain header before CheckRedirect ran.
func restoreAuthorization(first, next *http.Request) {
	values := first.Header.Values("Authorization")
	if len(values) == 0 {
		return
	}
	next.Header.Del("Authorization")
	for _, value := range values {
		next.Header.Add("Authorization", value)
	}
}

// originOf names a URL's origin: its scheme, host and effective port.
func originOf(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	return u.Scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

// TransferPolicy is what an authored send asks of its HTTP transfer beyond the
// request itself: its redirects and how it treats the server certificate.
// Capture replay keeps the zero value: the proxy accepts an intercepted
// upstream's certificate, and the replay client verifies a tunneled one.
type TransferPolicy struct {
	Redirects RedirectPolicy
	// TLS is TLSDefault (the capture engine's inspection behavior, which the
	// per-host allow list may relax on either leg), TLSVerify (verify even an
	// allowed host), or TLSInsecure (accept any certificate). Authored
	// requests default to TLSDefault.
	TLS string
	// HTTPVersion forces the upstream HTTP version for a replay: "1.1" or "2".
	// Empty lets the proxy negotiate. NTLM sessions keep HTTP/1.1 because the
	// challenge and its answer must share one connection.
	HTTPVersion string
	// TLSVersions are the enabled TLS protocol versions, oldest first. Empty
	// keeps the engine's defaults. A disabled version inside the range is
	// rejected after the handshake, before the request is sent.
	TLSVersions []uint16
	// TLSCipherSuites are the enabled TLS 1.0–1.2 cipher suites. Empty keeps
	// Go's defaults; TLS 1.3 suites cannot be configured.
	TLSCipherSuites []uint16
	// StrictHTTP rejects a response whose header names or values are not
	// valid HTTP, as Postman's strict parser does, instead of reading it
	// leniently.
	StrictHTTP bool
}

const (
	TLSDefault  = ""
	TLSVerify   = "verify"
	TLSInsecure = "insecure"
)

// ValidateResponseHeader rejects a response whose header names or values are
// not valid HTTP. Go's client accepts an invalid name such as "Bad Header" at
// the parser's edge; the strict setting turns that into an error before the
// response reaches Checks or scripts.
func ValidateResponseHeader(h http.Header) error {
	for name, values := range h {
		if !httpguts.ValidHeaderFieldName(name) {
			return fmt.Errorf("strict HTTP parser: invalid response header name %q", name)
		}
		for _, value := range values {
			if !httpguts.ValidHeaderFieldValue(value) {
				return fmt.Errorf("strict HTTP parser: invalid value for response header %q", name)
			}
		}
	}
	return nil
}

// joinUint16 writes a wire-value list for a proxy CONNECT header.
func joinUint16(values []uint16) string {
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = strconv.FormatUint(uint64(value), 10)
	}
	return strings.Join(parts, ",")
}

// validate refuses a policy a send cannot apply.
func (p TransferPolicy) validate() error {
	switch p.Redirects.Mode {
	case RedirectDefault, RedirectManual, RedirectCurl:
	default:
		return errors.New("unsupported request redirect policy")
	}
	switch p.TLS {
	case TLSDefault, TLSVerify, TLSInsecure:
	default:
		return errors.New("unsupported request TLS policy")
	}
	switch p.HTTPVersion {
	case "", "1.1", "2":
	default:
		return errors.New("unsupported request HTTP version")
	}
	return nil
}

// proxyResponseError turns a proxy-generated gateway response back into the
// transport error an authored send expects. Without this, a failed upstream
// certificate would look like the origin answered 502 and Checks and scripts
// would run against it.
func proxyResponseError(host string, resp *http.Response, body []byte) error {
	reason := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(body)), strings.TrimSpace(brand.ErrorPrefix)))
	certificate := false
	if rest, ok := strings.CutPrefix(reason, "TLS upstream failed for "); ok {
		if _, detail, found := strings.Cut(rest, ": "); found {
			reason = detail
		}
		certificate = true
	}
	if reason == "" {
		reason = resp.Status
	}
	return &ProxyResponseError{Host: host, Kind: ProxyErrorOther, Reason: reason, Certificate: certificate}
}

// proxyErrorToken is the exact marker this proxy puts on responses it
// generated. An origin cannot know it.
func (s *Server) proxyErrorToken() string {
	if s.proxy == nil {
		return ""
	}
	return s.proxy.ProxyErrorToken()
}

// ReplayWithPolicy applies an authored transfer policy. cURL modes follow at
// most 50 HTTP(S) hops unless Max says otherwise; -X keeps the method, not a
// body dropped by 301/302/303. TLSVerify asks the proxy to verify an
// intercepted upstream certificate and the client to verify a tunneled one;
// TLSInsecure accepts any certificate on both legs.
func (s *Server) ReplayWithPolicy(ctx context.Context, f Flow, jar http.CookieJar, policy TransferPolicy) (Flow, error) {
	return s.replay(ctx, f, jar, policy, true)
}

func (s *Server) replay(ctx context.Context, f Flow, jar http.CookieJar, policy TransferPolicy, authored bool) (Flow, error) {
	if err := policy.validate(); err != nil {
		return Flow{}, err
	}
	req, raw, err := NewReplayRequest(ctx, f)
	if err != nil {
		return Flow{}, err
	}
	// Only authored sends generate a gzip preference. Capture Replay must
	// preserve absence as well as an explicit empty value.
	if authored && req.Header.Values("Accept-Encoding") == nil && req.Header.Get("Range") == "" && req.Method != http.MethodHead {
		req.Header.Set("Accept-Encoding", "gzip")
	}
	if policy.StrictHTTP {
		req.Header.Set(proxy.HeaderStrictHTTP, "1")
	}
	rawURL := flowURL(f)

	proxyURL := &url.URL{Scheme: "http", Host: s.Addr()}
	suppressed, _ := ctx.Value(withoutRecordingKey{}).(bool)
	exchange := &replayExchange{}
	var addresses []string
	finished := false // guarded by s.mu, including late transport dials
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		finished = true
		if !suppressed {
			for _, addr := range addresses {
				delete(s.replayClients, addr)
			}
		}
		// Suppression must survive a canceled send until the proxy has read
		// everything already sent on its socket. ClientDisconnected removes it.
	}()
	base := &http.Transport{
		// The proxy pins its upstream to each client connection. Redirects
		// must not reuse that socket for a different HTTP origin.
		DisableKeepAlives:  true,
		DisableCompression: true,
		Proxy:              http.ProxyURL(proxyURL),
		// The TLS handshake with the proxy copies its ALPN protocols to the
		// upstream handshake. HTTP/2 therefore needs the client leg to offer
		// h2; HTTP/1.1 keeps it out. Auto leaves the transport's default.
		ForceAttemptHTTP2: policy.HTTPVersion != "1.1",
		// An intercepted upstream is verified by the proxy, not by this
		// client, which only sees the proxy's own certificate.
		GetProxyConnectHeader: func(context.Context, *url.URL, string) (http.Header, error) {
			header := http.Header{}
			if policy.TLS == TLSVerify {
				header.Set(proxy.HeaderVerifyUpstream, "1")
			}
			if policy.StrictHTTP {
				header.Set(proxy.HeaderStrictHTTP, "1")
			}
			if len(policy.TLSVersions) > 0 {
				header.Set(proxy.HeaderTLSVersions, joinUint16(policy.TLSVersions))
			}
			if len(policy.TLSCipherSuites) > 0 {
				header.Set(proxy.HeaderTLSCipherSuites, joinUint16(policy.TLSCipherSuites))
			}
			if len(header) == 0 {
				return nil, nil
			}
			return header, nil
		},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := (&net.Dialer{}).DialContext(ctx, network, addr)
			if err == nil {
				// Register before the transport can send anything. Each send
				// owns its transport, so concurrent identical URLs cannot mix;
				// even an unidentified send needs this link to learn the
				// upstream transfer framing the proxy re-frames away.
				s.mu.Lock()
				select {
				case <-s.closed:
					finished = true
				default:
				}
				if finished {
					s.mu.Unlock()
					_ = conn.Close()
					return nil, net.ErrClosed
				}
				local := conn.LocalAddr().String()
				s.replayClients[local] = replayOrigin{source: f.ID, run: f.DebugRun, withoutRecording: suppressed, exchange: exchange}
				addresses = append(addresses, local)
				s.mu.Unlock()
				s.noteStateChanged()
			}
			return conn, err
		},
	}
	// A tunneled upstream is verified by this client, not the proxy, so the
	// per-host allow list is asked again for each request's own address. An
	// explicit TLSVerify ignores the list; TLSInsecure already skips it.
	tlsOptions := certs.TLSOptions{Versions: policy.TLSVersions, CipherSuites: policy.TLSCipherSuites}
	if policy.TLS == TLSDefault {
		ssl := s.SSL()
		tlsOptions.AllowUntrusted = ssl.AllowsUntrusted
	}
	client := &http.Client{
		Jar: jar,
		// The transport builds TLS per request, so a redirect to another host
		// presents that host's certificate, never the first host's. A tunneled
		// upstream also sees the request's protocol and cipher choices here;
		// an intercepted one gets them on CONNECT.
		Transport: ConnectByURL{s.certificates().TransportWithOptions(base, s.CACertificate(), policy.TLS == TLSInsecure, tlsOptions)},
	}
	client.CheckRedirect = policy.Redirects.Checker(req)
	defer client.CloseIdleConnections()
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		// A failed CONNECT reaches the send as a bare gateway status, and a
		// dropped exchange can lose the body. The proxy recorded the typed
		// cause for this host before it answered, so use that when it belongs
		// to this send. The caller's own deadline or cancellation is the
		// failure, though: a proxy error recorded meanwhile belongs to the
		// canceled exchange, not to the reason the send stopped.
		return Flow{}, s.replayFailure(ctx, req.URL.Host, started, err)
	}
	if policy.StrictHTTP {
		if err := ValidateResponseHeader(resp.Header); err != nil {
			resp.Body.Close()
			return Flow{}, sendEnd(ctx, err)
		}
	}
	if token := s.proxyErrorToken(); token != "" && resp.Header.Get(proxy.HeaderProxyError) == token {
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if readErr != nil {
			return Flow{}, sendEnd(ctx, readErr)
		}
		// The proxy may answer a canceled send before this client observes
		// the cancellation; that gateway response is the stop.
		if err := s.replayFailure(ctx, req.URL.Host, started, nil); err != nil {
			return Flow{}, err
		}
		return Flow{}, proxyResponseError(req.URL.Host, resp, body)
	}
	if policy.HTTPVersion == "2" && resp.ProtoMajor != 2 {
		resp.Body.Close()
		return Flow{}, sendEnd(ctx, fmt.Errorf("HTTP/2 was required, but the server answered %s", resp.Proto))
	}
	defer resp.Body.Close()
	preview, wireSize, decodedSize, binary, err := readReplayBody(resp.Body, contentEncoding(resp.Header))
	if err != nil {
		return Flow{}, sendEnd(ctx, err)
	}
	if policy.StrictHTTP {
		if err := ValidateResponseHeader(resp.Trailer); err != nil {
			return Flow{}, sendEnd(ctx, err)
		}
	}
	requestBody, requestSize, summary := strings.Clone(raw[:min(len(raw), 8<<20)]), len(raw), false
	if f.RequestBodySource != nil {
		requestBody, requestSize, summary = f.RequestBodySource.Summary(), int(f.RequestBodySource.Len()), true
	}
	transfer, evidence := exchange.response(resp)
	if len(transfer) == 0 {
		transfer = resp.TransferEncoding
	}
	return Flow{
		Conn:   ConnInfo{Security: evidence},
		Method: req.Method, URL: rawURL, Status: resp.StatusCode,
		Redirects:     RedirectTrace(resp),
		RequestHeader: req.Header.Clone(), RequestBody: requestBody,
		RequestBodySize: requestSize, RequestBodyWireSize: requestSize,
		RequestBodySummary: summary,
		ResponseHeader:     responseHeaders(resp.Header, transfer), ResponseBody: string(preview),
		ResponseBodySize: decodedSize, ResponseBodyBinary: binary, Bytes: wireSize,
		ResponseTrailer: resp.Trailer.Clone(), ResponseProto: resp.Proto,
		Millis: int(time.Since(started).Milliseconds()), At: time.Now(),
	}, nil
}

// addon records when a request started, applies the rules, and publishes it
// once its response is complete.
type addon struct {
	proxy.BaseAddon
	server *Server
}

func (a *addon) ClientConnected(client *proxy.ClientConn) {
	a.server.noteClient(client, true)
}

func (a *addon) ClientDisconnected(client *proxy.ClientConn) {
	a.server.noteClient(client, false)
}

func (a *addon) Requestheaders(f *proxy.Flow) {
	if f.Request == nil {
		return
	}
	// A replay that asks for a strict HTTP parse marks its request; the mark
	// never reaches the origin. Set the flag on every request: a plain-HTTP
	// keep-alive connection can carry a later, non-strict replay.
	if f.ConnContext != nil {
		f.ConnContext.StrictHTTP = f.Request.Header.Get(proxy.HeaderStrictHTTP) == "1"
	}
	f.Request.Header.Del(proxy.HeaderStrictHTTP)
	if host := f.Request.Header.Get(authoredHostHeader); host != "" {
		f.Request.Header.Set("Host", host)
		f.Request.Header.Del(authoredHostHeader)
	}
	// A reverse proxy names the remote in the request so the engine dials
	// and records it, and carries the local client's Host beside it when the
	// entry keeps that Host. Restore it before rules, scripts or the table
	// see the request; the marker never leaves this process.
	if a.server.reverseToken != "" && f.Request.Header.Get(reverseTokenHeader) == a.server.reverseToken {
		f.Request.Header.Del(reverseTokenHeader)
		if host := f.Request.Header.Get(reverseHostHeader); host != "" && f.Request.Method != http.MethodConnect {
			f.Request.Header.Set("Host", host)
		}
		f.Request.Header.Del(reverseHostHeader)
	}
	if raw := f.Request.Raw(); raw != nil {
		// Keep the socket's identity on the exchange before it disconnects.
		// A later connection reusing its address must not change history.
		process := a.server.clientProcessReady(f)
		*raw = *raw.WithContext(context.WithValue(raw.Context(), clientProcessKey{}, process))
	}
	if raw := f.Request.Raw(); raw != nil && f.ConnContext != nil && f.ConnContext.ClientConn != nil && f.ConnContext.ClientConn.Conn != nil {
		a.server.mu.Lock()
		source := a.server.replayClients[f.ConnContext.ClientConn.Conn.RemoteAddr().String()]
		a.server.mu.Unlock()
		if source != (replayOrigin{}) {
			// A redirect may move between intercepted, local and blind targets.
			if source.exchange != nil {
				source.exchange.record(nil, a.server.tlsEvidence(f))
			}
			// Keep the link on the exchange even if its socket closes before
			// capture finishes. No correlation header reaches the upstream.
			*raw = *raw.WithContext(context.WithValue(raw.Context(), replaySourceKey{}, source))
			if source.withoutRecording {
				// Copy the go statement's argument values before wrapping: a
				// closure would otherwise evaluate them when it runs.
				flowID, flowDone := f.Id, f.Done()
				go errorsx.Guard(func() { a.server.awaitUnrecorded(flowID, flowDone) })
			}
		}
	}
	if f.Request.Method == "CONNECT" {
		// A CONNECT the proxy does not decrypt ends here: show the tunnel so
		// the table says what went through it. An HTTP CONNECT gets its row
		// once establishConnection has answered 200; a SOCKS client was
		// already told the tunnel opened, so its row can be published now.
		a.server.noteDNS(f)
		a.server.publishConnect(f, false)
		return
	}
	// Number the exchange when its request starts, not when its response
	// completes: the table's # is the order requests began, so a slow one
	// does not sort behind the fast one that overtook it.
	a.server.reserveID(f)
	a.server.noteDNS(f)
	start := time.Now()
	a.server.mu.Lock()
	a.server.started[f.Id] = start
	a.server.mu.Unlock()
	startTiming(f, start)
	a.server.startDebug(f)
	noCacheRequest(f)
	if isWebSocket(f.Request.URL) {
		// The engine dials a WebSocket's server after this hook, where the
		// URL says: a rule changes it here or not at all.
		a.server.applyWebSocketRules(f)
		return
	}
	// The engine streams a gRPC call instead of buffering it (it sets Stream
	// before this hook), so it never calls Request for one: apply the rules
	// here, while the URL and the headers are still the proxy's to change and
	// a rule may answer the call itself. A breakpoint or a script that edits
	// the body cannot, since the client is still sending it.
	if f.Stream {
		if a.server.applyNetwork(f) {
			return
		}
		if resp := a.server.applyRules(f); resp != nil {
			a.server.answer(f, resp)
		}
	}
}

// Responseheaders notes when the response started, the end of the wait.
func (a *addon) Responseheaders(f *proxy.Flow) {
	if f.ConnContext != nil && f.ConnContext.StrictHTTP && f.Response != nil {
		if err := ValidateResponseHeader(f.Response.Header); err != nil {
			f.Response.StatusCode = http.StatusBadGateway
			f.Response.Header = http.Header{"Content-Type": {"text/plain; charset=utf-8"}}
			if token := a.server.proxyErrorToken(); token != "" {
				f.Response.Header.Set(proxy.HeaderProxyError, token)
			}
			f.Response.Body = []byte(brand.ErrorPrefix + err.Error())
			f.Response.Trailer = nil
		}
	}
	if f.Response != nil && f.Request != nil {
		if raw := f.Request.Raw(); raw != nil {
			if origin, _ := raw.Context().Value(replaySourceKey{}).(replayOrigin); origin.exchange != nil {
				origin.exchange.record(f.Response.TransferEncoding(), a.server.tlsEvidence(f))
			}
		}
	}
	noCacheResponse(f)
	a.server.keepRedirect(f)
	a.server.mu.Lock()
	a.server.firstByte[f.Id] = time.Now()
	a.server.mu.Unlock()
	if f.Request != nil && f.Request.Method == http.MethodConnect {
		// establishConnection answered 200: the tunnel exists now, so its
		// row says so. A tunnel that failed before this is an error row.
		a.server.publishConnect(f, true)
	} else if !f.Stream && f.Response != nil && !isSSE(f.Response) {
		f.BufferResponse = scriptsResponse(f) || a.server.willBreakResponse(f)
	}
}

func (a *addon) Request(f *proxy.Flow) {
	if f.Request == nil {
		return
	}
	// The buffered body and its trailers are complete before a breakpoint
	// or a rule can publish a local response and short-circuit the exchange.
	a.server.keepTrailers(f, "req", f.Request.Trailers())
	if a.server.applyNetwork(f) {
		return
	}
	a.server.runRequestScripts(f)
	if d := a.server.maybeBreak(f, PhaseRequest); d != nil {
		if d.Drop {
			recordAction(f, "Request breakpoint · drop connection")
			a.server.dropAtBreakpoint(f)
			return
		}
		recordAction(f, "Request breakpoint applied")
		if d.Abort {
			f.Response = breakpointAbort(d.AbortStatus)
			a.server.publish(f)
			return
		}
		if d.Method != "" {
			f.Request.Method = d.Method
		}
		if d.URL != "" {
			if u, err := url.Parse(d.URL); err == nil {
				f.Request.URL = u
			}
		}
		if d.Header != nil {
			f.Request.Header = d.Header.Clone()
		}
		if d.BodyFile != "" {
			// A request reader cannot be handed to the engine here (it
			// rebuilds one from Body), so ReadFile closes it on every path.
			body, err := os.ReadFile(d.BodyFile)
			if err != nil {
				recordAction(f, "Request breakpoint · replacement file could not be read")
				f.Response = breakpointAbort(http.StatusBadGateway)
				a.server.publish(f)
				return
			}
			f.Request.Body = body
			setEditedBodyHeaders(f.Request.Header, int64(len(body)))
		} else if !d.KeepBody {
			f.Request.Body = []byte(d.Body)
			setEditedBodyHeaders(f.Request.Header, int64(len(f.Request.Body)))
		}
	}
	noCacheRequest(f)
	if resp := a.server.applyRules(f); resp != nil {
		// A rule that answers the request itself short-circuits the engine,
		// which then never calls Response: publish it here instead.
		a.server.answer(f, resp)
	}
}

func (a *addon) WebSocketStart(f *proxy.Flow) {
	s := a.server
	s.socketMu.Lock()
	select {
	case <-s.closed:
		s.socketMu.Unlock()
		f.ConnContext.ClientConn.Conn.Close()
		return
	default:
	}
	if s.sockets == nil {
		s.sockets = make(map[uuid.UUID]bool)
	}
	s.sockets[f.Id] = true
	s.socketWG.Add(1)
	s.socketMu.Unlock()
	a.server.publishFlow(f, "ws", nil, http.StatusSwitchingProtocols)
}

func (a *addon) WebSocketMessage(ctx context.Context, f *proxy.Flow, m *proxy.WebSocketMessage) {
	a.server.interceptMessage(ctx, f, m)
	direction := "in"
	if m.FromClient {
		direction = "out"
	}
	kind := wsFrameKind(m.Type)
	if m.Drop {
		kind = "dropped " + kind
	}
	a.server.emitFrame(f, frameInput{
		Direction: direction,
		Kind:      kind,
		Data:      m.Content,
		At:        m.Timestamp,
	})
}

func (a *addon) WebSocketEnd(f *proxy.Flow) {
	a.server.endFrames(f)
	s := a.server
	s.socketMu.Lock()
	active := s.sockets[f.Id]
	delete(s.sockets, f.Id)
	s.socketMu.Unlock()
	if active {
		s.socketWG.Done()
	}
}

func (a *addon) SSEStart(f *proxy.Flow) {
	a.server.publishFlow(f, "sse", nil, 0)
}

func (a *addon) SSEMessage(f *proxy.Flow) {
	if f.SSE == nil {
		return
	}
	e := f.SSE.LastEvent()
	if e == nil {
		return
	}
	a.server.emitFrame(f, frameInput{
		Direction: "in",
		Kind:      "event",
		Data:      []byte(e.Data),
		At:        e.Time,
		EventID:   e.ID,
		EventName: e.Event,
	})
}

func (a *addon) SSEEnd(f *proxy.Flow) { a.server.endFrames(f) }

func (a *addon) Response(f *proxy.Flow) {
	if f.Response == nil || f.Stream || f.Response.StatusCode == http.StatusSwitchingProtocols || isSSE(f.Response) {
		a.server.publish(f)
		return
	}
	// The engine buffered the response body, so its trailer block is complete.
	a.server.keepTrailers(f, "res", f.Response.Trailers())
	// A response script or breakpoint edits the body in
	// StreamResponseModifier, the only place the proxy still lets the reader
	// be replaced: publish there, once the edits are in.
	if scriptsResponse(f) || a.server.willBreakResponse(f) {
		return
	}
	a.server.publish(f)
}

// StreamRequestModifier keeps a request body the engine streams instead of
// buffering, and paces what goes upstream.
func (a *addon) StreamRequestModifier(f *proxy.Flow, in io.Reader) io.Reader {
	noCacheRequest(f)
	if a.server.applyNetwork(f) {
		return in
	}
	// An oversized upload skipped Request. A matching Code Mock must fail
	// locally rather than accidentally forwarding a request it cannot read.
	if f.Stream && a.server.streamCodeMock(f) {
		return in
	}
	// The engine skipped Request for a body past the buffering threshold, so
	// this reader is all of it, the buffered prefix included: keep it.
	if f.Stream && f.Request != nil && f.Request.Body == nil {
		in = a.server.captureStream(f, "req", in, contentEncoding(f.Request.Header), requestLength(f.Request))
	}
	return a.server.throttleUp(f, in)
}

// StreamResponseModifier runs the response script on the body before the
// client gets it, and publishes the flow after the edit.
func (a *addon) StreamResponseModifier(f *proxy.Flow, in io.Reader) io.Reader {
	noCacheResponse(f)
	if f.Response == nil {
		return a.server.throttleDown(f, in)
	}
	if f.Stream {
		// An SSE stream publishes its own flow and events; any other streamed
		// response is a body the engine never buffered, so keep it here and
		// publish the flow when it ends.
		if !isSSE(f.Response) {
			in = a.server.captureStream(f, "res", in, contentEncoding(f.Response.Header), declaredLength(f.Response.Header))
		}
		return a.server.throttleDown(f, in)
	}
	scripted := scriptsResponse(f)
	breaking := a.server.willBreakResponse(f)
	if !scripted && !breaking {
		return a.server.throttleDown(f, in)
	}
	edited, bodyEdited := false, false
	// A body whose encoding cannot be undone is left to the breakpoint alone.
	if body, err := decodeBody(f.Response.Body, contentEncoding(f.Response.Header)); scripted && err == nil {
		edited, bodyEdited = a.server.runResponseScripts(f, body)
	}
	if breaking {
		if d := a.server.maybeBreak(f, PhaseResponse); d != nil {
			if d.Drop {
				recordAction(f, "Response breakpoint · drop connection")
				a.server.dropAtBreakpoint(f)
				return a.server.throttleDown(f, bytes.NewReader(nil))
			}
			recordAction(f, "Response breakpoint applied")
			if err := applyResponseDecision(f, d); err != nil {
				recordAction(f, "Response breakpoint · replacement file could not be read")
				f.Response = breakpointAbort(http.StatusBadGateway)
			}
			edited = true
			bodyEdited = bodyEdited || d.Abort || !d.KeepBody || d.BodyFile != ""
		}
	}
	if !edited {
		a.server.publish(f)
		return a.server.throttleDown(f, in)
	}
	if bodyEdited && f.Response.BodyReader == nil {
		clearBodyEncoding(f.Response.Header)
		f.Response.Header.Set("Content-Length", strconv.Itoa(len(f.Response.Body)))
	}
	a.server.publish(f)
	// reply writes the returned reader and response.Body both: keep the
	// reader, which carries the edit, and clear the field.
	body := f.Response.Body
	f.Response.Body = nil
	return a.server.throttleDown(f, bytes.NewReader(body))
}

// dropAtBreakpoint publishes the flow and closes the client's connection,
// with no answer, as a block rule's drop does.
func (s *Server) dropAtBreakpoint(f *proxy.Flow) {
	f.Error = errDropped
	if d := debugOf(f); d != nil {
		d.drop = true
	}
	s.answer(f, breakpointAbort(http.StatusBadGateway))
}

// applyResponseDecision writes what the user chose at a response breakpoint.
// A replacement file becomes a response reader: its bytes stay on disk until
// the proxy streams them to the client, and the header length is the file's.
func applyResponseDecision(f *proxy.Flow, d *Decision) error {
	if f.Response == nil {
		return nil
	}
	if d.Abort {
		f.Response = breakpointAbort(d.AbortStatus)
		return nil
	}
	if d.Status > 0 {
		f.Response.StatusCode = d.Status
	}
	if d.Header != nil {
		f.Response.Header = d.Header.Clone()
	}
	if d.BodyFile != "" {
		opener := d.openReplacement
		if opener == nil {
			opener = openReplacementFile
		}
		file, err := opener(d.BodyFile)
		if err != nil {
			return err
		}
		info, err := file.Stat()
		if err != nil {
			_ = file.Close()
			return err
		}
		// The engine closes a response BodyReader that implements io.Closer
		// on every exit path, including a client disconnect or an aborted
		// handler. Do not wrap it in a close-on-Read trick here.
		f.Response.BodyReader = file
		f.Response.Body = nil
		setEditedBodyHeaders(f.Response.Header, info.Size())
	} else if !d.KeepBody {
		f.Response.Body = []byte(d.Body)
		f.Response.BodyReader = nil
		setEditedBodyHeaders(f.Response.Header, int64(len(f.Response.Body)))
	}
	return nil
}

func breakpointAbort(status int) *proxy.Response {
	if status != http.StatusTooManyRequests && status != http.StatusServiceUnavailable {
		status = http.StatusBadGateway
	}
	return &proxy.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
		Body:       []byte("aborted at a breakpoint\n"),
	}
}

// The editor holds decoded bytes, so edited messages need fresh framing and
// must not retain the original encoding or integrity fields.
func clearBodyEncoding(h http.Header) {
	for _, name := range []string{"Content-Length", "Transfer-Encoding", "Content-Encoding", "Content-MD5", "Digest", "Content-Digest", "Repr-Digest"} {
		h.Del(name)
	}
}

// setEditedBodyHeaders frames decoded or file-replaced bytes. The editor
// deliberately drops Content-Encoding rather than recompressing, so the
// bytes sent are exactly the bytes shown or chosen; the length is then the
// new body's own length, not the one it inherited.
func setEditedBodyHeaders(h http.Header, length int64) {
	clearBodyEncoding(h)
	h.Set("Content-Length", strconv.FormatInt(length, 10))
}

func isSSE(r *proxy.Response) bool {
	return strings.Contains(r.Header.Get("Content-Type"), "text/event-stream")
}

// RequestError and HTTPConnectError keep failed exchanges visible, since a
// refused connection is what the user is often looking for.
func (a *addon) RequestError(f *proxy.Flow, err error) {
	a.server.publishError(f, err)
}

func (a *addon) HTTPConnectError(f *proxy.Flow, err error) {
	a.server.publishError(f, err)
}

// applyRules runs the first matching rule. It returns a response for a rule
// that answers the request itself, and nil when the request goes upstream,
// with its URL rewritten for map_remote.
func (s *Server) applyRules(f *proxy.Flow) *proxy.Response {
	s.rulesMu.RLock()
	rules := s.rules
	s.rulesMu.RUnlock()
	if len(rules) == 0 || f.Request.URL == nil {
		return nil
	}
	if i := firstResponseRule(rules, s.ruleRequest(f)); i >= 0 {
		r := rules[i]
		file := r.Target
		if r.Type == RuleMapLocal {
			var ok bool
			if file, ok = localFile(r, f.Request); !ok {
				return nil // a folder without the file: the server answers
			}
		}
		if r.Scenario != "" {
			recordAction(f, "Scenario · "+r.Scenario)
		}
		if r.Type != RuleMapRemote {
			s.hit(r) // Map Remote counts once its target is known to work
		}
		markFlow(f, r.Color, false)
		switch r.Type {
		case RuleBlock:
			switch r.Block {
			case BlockHide:
				hideFlow(f)
				return nil
			case BlockDrop:
				recordAction(f, "Block · drop connection · "+r.Match)
				f.Error = errDropped
				if d := debugOf(f); d != nil {
					d.drop = true
				}
				if f.ConnContext != nil {
					f.ConnContext.RecordEvent("Rule", "Dropping the client connection", errDropped)
				}
				// The client never reads this: answer turns it into a closed
				// connection once the row is published.
				return &proxy.Response{
					StatusCode: http.StatusBadGateway,
					Header:     http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
					Body:       []byte(brand.ErrorPrefix + errDropped.Error() + "\n"),
				}
			case BlockRefuseHide:
				hideFlow(f)
			}
			recordAction(f, "Block · "+r.Match)
			return &proxy.Response{
				StatusCode: http.StatusForbidden,
				Header:     http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
				Body:       []byte(brand.BlockedBody),
			}
		case RuleMapLocal:
			recordAction(f, "Map Local · "+r.Match+" → "+file)
			if r.DelayMS > 0 {
				recordAction(f, fmt.Sprintf("Map Local · delay %d ms", r.DelayMS))
				ctx := context.Background()
				if raw := f.Request.Raw(); raw != nil {
					ctx = raw.Context()
				}
				if err := networkWait(ctx, s.closed, nil, time.Duration(r.DelayMS)*time.Millisecond); err != nil {
					return &proxy.Response{
						StatusCode: http.StatusBadGateway,
						Header:     http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
						Body:       []byte("map local: delay interrupted\n"),
					}
				}
			}
			resp, err := localResponse(f, r, file)
			if err != nil {
				return &proxy.Response{
					StatusCode: http.StatusBadGateway,
					Header:     http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
					Body:       []byte("map local: " + err.Error() + "\n"),
				}
			}
			return s.breakLocalResponse(f, resp)
		case RuleCodeMock:
			return s.codeMock(f, r)
		case RuleMapRemote:
			s.mapRemote(f, r)
			return nil
		}
	}
	return nil
}

// localFile is the file a Map Local rule answers u with: its target, or for a
// folder the file at u's path, after PathFrom, inside it (index.html for a
// path ending in /). A page without a file gets the folder's index.html, for
// the routes a single-page app handles itself. ok is false when neither exists.
func localFile(r Rule, req *proxy.Request) (file string, ok bool) {
	info, err := os.Stat(r.Target)
	if err != nil || !info.IsDir() {
		return r.Target, true // a missing file is the rule's error to report
	}
	p := req.URL.Path
	rest, inside := strings.CutPrefix(p, r.PathFrom)
	if inside && r.PathFrom != "" {
		p = "/" + strings.TrimPrefix(rest, "/")
	}
	page := (inside || p+"/" == r.PathFrom) && !r.NoFallback && opensPage(req)
	if strings.HasSuffix(p, "/") {
		p += "index.html"
	}
	// Clean drops every .. against the root: the file stays in the folder.
	file = filepath.Join(r.Target, filepath.FromSlash(path.Clean("/"+p)))
	info, err = os.Stat(file)
	if page && (err != nil || !info.Mode().IsRegular()) {
		file = filepath.Join(r.Target, "index.html")
		info, err = os.Stat(file)
	}
	return file, err == nil && info.Mode().IsRegular()
}

// opensPage reports whether req is a browser opening a page, not a page
// loading a script, an image or data. A name with an extension is a file.
func opensPage(req *proxy.Request) bool {
	mode := req.Header.Get("Sec-Fetch-Mode")
	return (req.Method == http.MethodGet || req.Method == http.MethodHead) && (mode == "" || mode == "navigate") &&
		strings.Contains(req.Header.Get("Accept"), "text/html") && path.Ext(req.URL.Path) == ""
}

// localBodyPreview is how much of a streamed local file the capture keeps for
// the table; the client receives the whole file from disk.
const localBodyPreview = 64 << 10

// localResponse builds the response r answers with from file. A file above
// maxRuleBody is streamed: the flow keeps a 64 KiB preview, and the client
// receives the rest from disk with the file's full Content-Length. The file is
// closed when the exchange finishes.
func localResponse(flow *proxy.Flow, r Rule, file string) (*proxy.Response, error) {
	handle, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	info, err := handle.Stat()
	if err != nil || !info.Mode().IsRegular() {
		handle.Close()
		if err != nil {
			return nil, err
		}
		return nil, errors.New("local response is not a regular file")
	}
	status := r.Status
	if status == 0 {
		status = http.StatusOK
	}
	headers := r.Headers.Clone()
	if headers == nil {
		headers = make(http.Header)
	}
	StripHopHeaders(headers)
	if headers.Get("Content-Type") == "" {
		headers.Set("Content-Type", contentType(file))
	}
	resp := &proxy.Response{StatusCode: status, Header: headers}
	if info.Size() <= maxRuleBody {
		body, err := io.ReadAll(io.LimitReader(handle, maxRuleBody+1))
		handle.Close()
		if err != nil {
			return nil, err
		}
		if len(body) > maxRuleBody {
			return nil, errors.New("the file grew beyond 8 MiB while it was read")
		}
		headers.Set("Content-Length", strconv.Itoa(len(body)))
		resp.Body = body
		return resp, nil
	}
	preview := make([]byte, localBodyPreview)
	n, err := io.ReadFull(handle, preview)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		handle.Close()
		return nil, err
	}
	headers.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	resp.Body = preview[:n]
	resp.BodyReader = handle
	// The engine finishes the flow after it has written the body, including
	// a client that goes away part way.
	flowDone := flow.Done()
	go errorsx.Guard(func() {
		<-flowDone
		handle.Close()
	})
	return resp, nil
}

// breakLocalResponse pauses a Map Local answer at a matching response
// breakpoint and returns the response to send: the original, the edited one,
// or an abort. A drop closes the connection after the answer is published.
func (s *Server) breakLocalResponse(f *proxy.Flow, resp *proxy.Response) *proxy.Response {
	if !s.Breaking() {
		return resp
	}
	f.Response = resp
	d := s.maybeBreak(f, PhaseResponse)
	if d == nil {
		return resp
	}
	if d.Drop {
		recordAction(f, "Response breakpoint · drop connection")
		f.Error = errDropped
		if dbg := debugOf(f); dbg != nil {
			dbg.drop = true
		}
		return breakpointAbort(http.StatusBadGateway)
	}
	recordAction(f, "Response breakpoint applied")
	if err := applyResponseDecision(f, d); err != nil {
		recordAction(f, "Response breakpoint · replacement file could not be read")
		return breakpointAbort(http.StatusBadGateway)
	}
	if (d.Abort || !d.KeepBody) && f.Response.BodyReader == nil {
		clearBodyEncoding(f.Response.Header)
		f.Response.Header.Set("Content-Length", strconv.Itoa(len(f.Response.Body)))
	}
	return f.Response
}

// mapRemote sends the request where r says.
func (s *Server) mapRemote(f *proxy.Flow, r Rule) {
	u, err := mapURL(f.Request.URL, r)
	if err != nil {
		return
	}
	s.hit(r)
	markFlow(f, r.Color, false)
	if d := debugOf(f); d != nil {
		d.mapped = &mapping{rule: r, from: *f.Request.URL}
	}
	recordAction(f, "Map Remote · "+r.Match+" → "+u.String())
	if r.KeepHost && f.Request.Header.Get("Host") == "" {
		host := f.Request.URL.Host
		if raw := f.Request.Raw(); raw != nil && raw.Host != "" {
			host = raw.Host
		}
		f.Request.Header.Set("Host", host)
	}
	// Keep the URL the client asked for: the table shows that one, and a
	// replay sends it again.
	s.mu.Lock()
	s.original[f.Id] = *f.Request.URL
	s.mu.Unlock()
	f.Request.URL = u
}

// applyWebSocketRules acts on a WebSocket handshake, whose URL is ws or wss:
// the first matching Map Remote rule sends it elsewhere, and the first
// matching Block rule answers it, drops it or hides it. It also fixes the
// network conditions its messages use.
func (s *Server) applyWebSocketRules(f *proxy.Flow) {
	s.selectWebSocketNetwork(f)
	s.rulesMu.RLock()
	list := s.rules
	s.rulesMu.RUnlock()
	i := firstResponseRule(list, s.ruleRequest(f))
	if i < 0 {
		return
	}
	r := list[i]
	if r.Type == RuleMapRemote {
		s.mapRemote(f, r)
		return
	}
	if r.Scenario != "" {
		recordAction(f, "Scenario · "+r.Scenario)
	}
	s.hit(r)
	markFlow(f, r.Color, false)
	switch r.Block {
	case BlockHide:
		hideFlow(f)
	case BlockDrop:
		recordAction(f, "Block · drop connection · "+r.Match)
		f.Error = errDropped
		if d := debugOf(f); d != nil {
			d.drop = true
		}
		if f.ConnContext != nil {
			f.ConnContext.RecordEvent("Rule", "Dropping the client connection", errDropped)
		}
		s.answerWebSocket(f, &proxy.Response{
			StatusCode: http.StatusBadGateway,
			Header:     http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
			Body:       []byte(brand.ErrorPrefix + errDropped.Error() + "\n"),
		})
	case BlockRefuseHide:
		hideFlow(f)
		fallthrough
	default:
		recordAction(f, "Block · "+r.Match)
		s.answerWebSocket(f, &proxy.Response{
			StatusCode: http.StatusForbidden,
			Header:     http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
			Body:       []byte(brand.BlockedBody),
		})
	}
}

// answerWebSocket publishes a Block rule's answer to a WebSocket handshake as
// the WebSocket row it refused, and closes the connection when the rule drops
// it. The engine writes the response after the hook returns.
func (s *Server) answerWebSocket(f *proxy.Flow, resp *proxy.Response) {
	f.Response = resp
	s.publishFlow(f, "ws", nil, resp.StatusCode)
	if d := debugOf(f); d != nil && d.drop && f.ConnContext != nil && f.ConnContext.ClientConn != nil && f.ConnContext.ClientConn.Conn != nil {
		_ = f.ConnContext.ClientConn.Conn.Close()
	}
}

// hideFlow keeps an exchange out of the table without changing its traffic.
func hideFlow(f *proxy.Flow) {
	if d := debugOf(f); d != nil {
		d.hidden = true
	}
}

func isWebSocket(u *url.URL) bool { return u.Scheme == "ws" || u.Scheme == "wss" }

// mapURL points a URL at r's target: its scheme (ws or wss for a WebSocket)
// and host, its path rewritten by PathFrom and PathTo and then put after the
// target's own path, and the target's query, if it has one, in place of the
// URL's.
func mapURL(orig *url.URL, r Rule) (*url.URL, error) {
	t, err := url.Parse(r.Target)
	if err != nil {
		return nil, err
	}
	if t.Scheme == "" || t.Host == "" {
		return nil, fmt.Errorf("map remote target %q needs a scheme and a host", r.Target)
	}
	u := *orig
	u.Scheme, u.Host = t.Scheme, t.Host
	if isWebSocket(orig) {
		u.Scheme = map[string]string{"http": "ws", "https": "wss"}[t.Scheme]
	}
	path := orig.EscapedPath()
	if rest, ok := strings.CutPrefix(path, r.PathFrom); ok && r.PathFrom != "" {
		path = r.PathTo + rest
	}
	if t.Path != "" && t.Path != "/" {
		path = strings.TrimRight(t.EscapedPath(), "/") + path
	}
	if u.Path, err = url.PathUnescape(path); err != nil {
		return nil, err
	}
	u.RawPath = path
	if t.RawQuery != "" {
		u.RawQuery = t.RawQuery
	}
	return &u, nil
}

// RemoteURL is where r, a Map Remote rule, sends a request for u.
func (r Rule) RemoteURL(u *url.URL) (*url.URL, error) { return mapURL(u, r) }

// mapping is a Map Remote rule and the URL it was applied to.
type mapping struct {
	rule Rule
	from url.URL
}

// keepRedirect turns a mapped server's redirect to its own address into one
// to the address the client asked for, which the rule then maps again. A
// server that is sent the client's Host names that host itself, but with the
// scheme it was reached by.
func (s *Server) keepRedirect(f *proxy.Flow) {
	d := debugOf(f)
	if d == nil || d.mapped == nil || f.Response == nil || len(f.Response.Header.Values("Location")) != 1 {
		return
	}
	before := f.Response.Header.Get("Location")
	if after := d.mapped.unmap(before); after != before {
		f.Response.Header.Set("Location", after)
		d.keepOriginals(map[string]string{"response.header.Location": before})
	}
}

// unmap is the client's address for location, or location itself when it
// leads anywhere the rule does not.
func (m mapping) unmap(location string) string {
	u, err := url.Parse(location)
	target, targetErr := url.Parse(m.rule.Target)
	if err != nil || targetErr != nil || u.Host == "" || u.Scheme != "" && u.Scheme != target.Scheme {
		return location
	}
	own := sameHost(u, target, target.Scheme)
	if !own && (!m.rule.KeepHost || u.Scheme == "" || !sameHost(u, &m.from, target.Scheme) && u.Host != m.from.Host) {
		return location
	}
	path, inside := u.EscapedPath(), true
	if base := strings.TrimRight(target.EscapedPath(), "/"); base != "" {
		path, inside = cutPathPrefix(path, base)
	}
	if inside && m.rule.PathFrom != "" {
		var rest string
		if rest, inside = strings.CutPrefix(path, m.rule.PathTo); inside {
			path = m.rule.PathFrom + rest
		} else if path+"/" == m.rule.PathTo {
			path, inside = strings.TrimSuffix(m.rule.PathFrom, "/"), true
		}
	}
	if !inside {
		if own {
			return location // no address of the client's leads there
		}
		path = u.EscapedPath()
	}
	if u.Path, err = url.PathUnescape(path); err != nil {
		return location
	}
	u.RawPath, u.Scheme, u.Host = path, m.from.Scheme, m.from.Host
	return u.String()
}

func cutPathPrefix(path, prefix string) (string, bool) {
	rest, ok := strings.CutPrefix(path, prefix)
	return rest, ok && (rest == "" || rest[0] == '/')
}

// sameHost compares hosts and ports, a missing port being scheme's own.
func sameHost(a, b *url.URL, scheme string) bool {
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		return map[string]string{"http": "80", "https": "443"}[scheme]
	}
	return strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

func contentType(path string) string {
	if ct := mime.TypeByExtension(filepath.Ext(path)); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

type clientSocket struct {
	remote, local string
}

func socketOf(conn net.Conn) clientSocket {
	return clientSocket{conn.RemoteAddr().String(), conn.LocalAddr().String()}
}

type clientLookup struct {
	addr   clientSocket
	client *proxy.ClientConn
	ready  chan struct{}
}

type clientIdentity struct {
	client       *proxy.ClientConn
	tls          *TLSEvidence
	upstream     *tls.ConnectionState // what tls summarizes; a WebSocket dials again
	process      procinfo.Process
	ready        chan struct{}
	disconnected bool
}

type clientProcessKey struct{}

// noteClient starts resolving ownership from the full accepted socket as soon
// as it is accepted, so a short-lived connection does not have to survive the
// lookup. A disconnected identity keeps its process for a short grace: a failed
// CONNECT often publishes after its client has gone. A new connection reusing
// the address replaces it, and the old flow's connection pointer no longer
// matches, so history cannot borrow a recycled port.
func (s *Server) noteClient(client *proxy.ClientConn, connected bool) {
	if client == nil || client.Conn == nil {
		return
	}
	addr := socketOf(client.Conn)
	if !connected {
		s.mu.Lock()
		identity := s.clients[addr]
		if identity.client == client {
			identity.disconnected = true
			s.clients[addr] = identity
			// A failed CONNECT can publish after its client closed. Keep the
			// process it was accepted with for a short grace, then forget it.
			time.AfterFunc(10*time.Second, func() {
				s.mu.Lock()
				if current := s.clients[addr]; current.client == client && current.disconnected {
					delete(s.clients, addr)
				}
				s.mu.Unlock()
			})
			delete(s.replayClients, addr.remote)
		}
		s.mu.Unlock()
		s.noteStateChanged()
		return
	}
	identity := clientIdentity{client: client, ready: make(chan struct{})}
	s.mu.Lock()
	s.clients[addr] = identity
	s.mu.Unlock()
	// lsof can take longer than a short-lived connection. The accept path
	// must not wait for it: the request handler waits for the result only
	// while it needs an owner, and publish can use it after disconnect.
	s.queueLookup(clientLookup{addr: addr, client: client, ready: identity.ready})
}

// queueLookup joins the next batch. Queries that arrive together share one
// lsof pass, so a burst of connections does not start a burst of lsof
// processes that then time out together.
func (s *Server) queueLookup(req clientLookup) {
	s.lookupMu.Lock()
	if s.lookupClosed {
		s.lookupMu.Unlock()
		return
	}
	s.lookupPending = append(s.lookupPending, req)
	if s.lookupRunning {
		s.lookupMu.Unlock()
		return
	}
	s.lookupRunning = true
	s.lookupWG.Go(func() {
		errorsx.Guard(func() {
			for {
				// Let the burst arrive before asking the OS once for all of it.
				// Close interrupts the wait instead of leaving this goroutine
				// asleep after the server is gone.
				delay := time.NewTimer(30 * time.Millisecond)
				select {
				case <-delay.C:
				case <-s.closed:
					delay.Stop()
					s.lookupMu.Lock()
					s.lookupPending = nil
					s.lookupRunning = false
					s.lookupMu.Unlock()
					return
				}
				s.lookupMu.Lock()
				pending := s.lookupPending
				s.lookupPending = nil
				if len(pending) == 0 {
					s.lookupRunning = false
					s.lookupMu.Unlock()
					return
				}
				s.lookupMu.Unlock()
				endpoints := make([]procinfo.Endpoint, len(pending))
				for i, req := range pending {
					endpoints[i] = procinfo.Endpoint{Client: req.addr.remote, Server: req.addr.local}
				}
				batch := s.lookupBatch
				if batch == nil {
					batch = procinfo.LookupBatch
				}
				results := batch(endpoints)
				for i, req := range pending {
					s.mu.Lock()
					current := s.clients[req.addr]
					if current.client == req.client {
						current.process = results[i]
						s.clients[req.addr] = current
					}
					close(req.ready)
					s.mu.Unlock()
				}
			}
		})
	})
	s.lookupMu.Unlock()
}

// socketProcess returns the owner of the exact accepted connection. It waits
// briefly for the lookup started at accept, then uses the retained answer even
// after disconnect. A missing owner stays empty rather than borrowing a process
// from a recycled port.
func (s *Server) socketProcess(addr clientSocket, client *proxy.ClientConn) procinfo.Process {
	if client == nil {
		return procinfo.Process{}
	}
	if process, ok := s.replayProcess(addr, client); ok {
		return process
	}
	identity, ok := s.waitLookup(addr, client, 500*time.Millisecond)
	if !ok {
		return procinfo.Process{}
	}
	if identity.process.Name != "" || identity.disconnected {
		return identity.process
	}
	// The batch may have run before the OS listed this socket. A live
	// connection gets one retry through the same batched path.
	ready := make(chan struct{})
	s.mu.Lock()
	current := s.clients[addr]
	if current.client != client || current.disconnected {
		s.mu.Unlock()
		return current.process
	}
	current.ready = ready
	s.clients[addr] = current
	s.mu.Unlock()
	s.queueLookup(clientLookup{addr: addr, client: client, ready: ready})
	identity, _ = s.waitLookup(addr, client, 500*time.Millisecond)
	return identity.process
}

func (s *Server) waitLookup(addr clientSocket, client *proxy.ClientConn, wait time.Duration) (clientIdentity, bool) {
	s.mu.Lock()
	identity := s.clients[addr]
	s.mu.Unlock()
	if identity.client != client {
		return clientIdentity{}, false
	}
	// A connection can close before its owner lookup finishes. Publication
	// still needs that answer: ignore and allow rules must see the app, and a
	// disconnected socket with no owner is not evidence that the app is
	// unknown. Wait for the lookup that was already queued, never longer than
	// wait; forwarding has finished by the time publish reaches here.
	if identity.ready != nil && identity.process.Name == "" {
		select {
		case <-identity.ready:
		case <-time.After(wait):
		}
		s.mu.Lock()
		identity = s.clients[addr]
		s.mu.Unlock()
		if identity.client != client {
			return clientIdentity{}, false
		}
	}
	return identity, true
}

// clientProcess returns the process behind the connection a flow arrived on.
func (s *Server) clientProcess(f *proxy.Flow) procinfo.Process {
	if f.Request != nil {
		if raw := f.Request.Raw(); raw != nil {
			if process, ok := raw.Context().Value(clientProcessKey{}).(procinfo.Process); ok && process.Name != "" {
				return process
			}
		}
	}
	if f.ConnContext == nil || f.ConnContext.ClientConn == nil || f.ConnContext.ClientConn.Conn == nil {
		return procinfo.Process{}
	}
	client := f.ConnContext.ClientConn
	return s.socketProcess(socketOf(client.Conn), client)
}

// Replay registers its own socket before writing even the CONNECT. We know
// the owner without waiting for the OS socket table to catch up.
func (s *Server) replayProcess(addr clientSocket, client *proxy.ClientConn) (procinfo.Process, bool) {
	s.mu.Lock()
	_, own := s.replayClients[addr.remote]
	current := s.clients[addr].client
	s.mu.Unlock()
	if !own || current != client {
		return procinfo.Process{}, false
	}
	path, err := os.Executable()
	return procinfo.Process{Name: filepath.Base(path), Path: path}, err == nil
}

// clientProcessReady returns an owner that is already known, without waiting.
// The request-header path caches this answer so a later socket close cannot
// lose it; publication calls clientProcess and waits for a late answer instead.
func (s *Server) clientProcessReady(f *proxy.Flow) procinfo.Process {
	if f.Request != nil {
		if raw := f.Request.Raw(); raw != nil {
			if process, ok := raw.Context().Value(clientProcessKey{}).(procinfo.Process); ok {
				return process
			}
		}
	}
	if f.ConnContext == nil || f.ConnContext.ClientConn == nil || f.ConnContext.ClientConn.Conn == nil {
		return procinfo.Process{}
	}
	client := f.ConnContext.ClientConn
	if process, ok := s.replayProcess(socketOf(client.Conn), client); ok {
		return process
	}
	s.mu.Lock()
	identity := s.clients[socketOf(client.Conn)]
	s.mu.Unlock()
	if identity.client != client {
		return procinfo.Process{}
	}
	return identity.process
}

// publishConnect shows a CONNECT the proxy tunnels without decrypting it. An
// HTTP CONNECT is published once it has been established, with the 200 the
// client received; a SOCKS tunnel has no HTTP response, and its client was
// already told the tunnel opened. A tunnel the proxy will decrypt publishes no
// row of its own, so it takes no number either.
func (s *Server) publishConnect(f *proxy.Flow, established bool) {
	host := f.Request.URL.Hostname()
	if host == "" || (f.ConnContext != nil && f.ConnContext.Intercept) || s.ignored(host) {
		// The tunnel gets no row of its own, so there is nothing to mark.
		// Responseheaders noted its first byte before calling here, and no
		// publish will take that entry: drop it, or every decrypted or
		// ignored connection leaves one behind for the life of the proxy.
		s.mu.Lock()
		delete(s.dnsHits, f.Id)
		delete(s.firstByte, f.Id)
		s.mu.Unlock()
		return
	}
	if !established && (f.ConnContext == nil || f.ConnContext.TransparentTarget == "") {
		// An HTTP CONNECT waits for establishConnection's 200. A failure
		// before that is published by publishError instead, with its error.
		return
	}
	s.publishFlow(f, "connect", nil, http.StatusOK)
}

func (s *Server) publish(f *proxy.Flow) {
	// The response hook runs before the client gets the buffered response.
	// Waiting for a late owner there would delay forwarding, so publish that
	// wait on its own goroutine; only the UI publication is deferred.
	if f.Response != nil && !f.Stream && !isSSE(f.Response) && s.needsClientIdentity() && s.clientIdentityPending(f) {
		// Snapshot now: the proxy may still be writing f when this runs.
		snapshot := snapshotFlow(f)
		go errorsx.Guard(func() { s.publishFlow(snapshot, "http", nil, 0) })
		return
	}
	s.publishFlow(f, "http", nil, 0)
}

// snapshotFlow copies the fields publication reads, so an asynchronous
// publication cannot race with the proxy writing the response.
func snapshotFlow(f *proxy.Flow) *proxy.Flow {
	out := *f
	if f.Request != nil {
		req := *f.Request
		req.Header = f.Request.Header.Clone()
		req.Trailer = f.Request.Trailer.Clone()
		req.Body = slices.Clone(f.Request.Body)
		if f.Request.URL != nil {
			u := *f.Request.URL
			req.URL = &u
		}
		out.Request = &req
	}
	if f.Response != nil {
		res := *f.Response
		res.Header = f.Response.Header.Clone()
		res.Trailer = f.Response.Trailer.Clone()
		res.Body = slices.Clone(f.Response.Body)
		out.Response = &res
	}
	return &out
}

func (s *Server) needsClientIdentity() bool {
	return len(s.IgnoreApps()) > 0 || s.Allow().On
}

func (s *Server) clientIdentityPending(f *proxy.Flow) bool {
	if f.ConnContext == nil || f.ConnContext.ClientConn == nil || f.ConnContext.ClientConn.Conn == nil {
		return false
	}
	client := f.ConnContext.ClientConn
	s.mu.Lock()
	identity := s.clients[socketOf(client.Conn)]
	s.mu.Unlock()
	return identity.client == client && identity.ready != nil && identity.process.Name == ""
}

// answer publishes a response a rule gave in place of the server's, and
// closes the client's connection when the rule drops it instead.
func (s *Server) answer(f *proxy.Flow, resp *proxy.Response) {
	f.Response = resp
	s.publish(f)
	if d := debugOf(f); d != nil && d.drop && f.ConnContext != nil && f.ConnContext.ClientConn != nil && f.ConnContext.ClientConn.Conn != nil {
		_ = f.ConnContext.ClientConn.Conn.Close()
	} else if f.Error == nil && f.Response != nil {
		// Local answers skip the response modifier. Keep their body before
		// moving it into the same paced download reader used upstream.
		f.Response.BodyReader = s.throttleDown(f, f.Response.BodyReader)
	}
}

// flowTrailers is the trailer block one flow ended each of its sides with. The
// side that finishes its body writes here, and the publisher reads once, under
// the same lock, so the map the transport owns is never read while it fills it.
type flowTrailers struct {
	req, res http.Header
}

// keepTrailers keeps the trailers a side of a flow ended with. It is called
// once that side's body has ended, so the transport has finished the block it
// passes in.
func (s *Server) keepTrailers(f *proxy.Flow, side string, trailer http.Header) {
	if f == nil || len(trailer) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, active := s.started[f.Id]; !active {
		return // A late request EOF must not recreate state after publication.
	}
	select {
	case <-s.closed:
		return
	default:
	}
	t := s.trailers[f.Id]
	if t == nil {
		t = &flowTrailers{}
		s.trailers[f.Id] = t
	}
	if side == "req" {
		t.req = trailer.Clone()
	} else {
		t.res = trailer.Clone()
	}
}

// publishError shows a request that never reached its server as the gateway
// error the client got, with the reason in the body.
func (s *Server) publishError(f *proxy.Flow, err error) {
	f.Error = err
	s.noteProxyFailure(f, err)
	kind := "http"
	if f.Request != nil && f.Request.Method == "CONNECT" {
		kind = "connect"
	}
	if cc := f.ConnContext; cc != nil {
		events := cc.ConnectionEvents()
		if len(events) == 0 || events[len(events)-1].Error == "" || events[len(events)-1].At.Before(f.StartTime) {
			stage := "HTTP"
			if kind == "connect" {
				stage = "CONNECT"
			}
			cc.RecordEvent(stage, "Exchange failed", err)
		}
	}
	if f.Response == nil {
		f.Response = &proxy.Response{
			StatusCode: http.StatusBadGateway,
			Header:     http.Header{"Content-Type": {"text/plain; charset=utf-8"}},
			Body:       []byte(brand.ErrorPrefix + err.Error() + "\n"),
		}
	}
	s.publishFlow(f, kind, nil, 0)
}

// reserveID claims a flow's place in the capture sequence when its request
// starts. The ID stays on the flow until it is published; a flow that never
// reaches Requestheaders claims one when it publishes instead.
func (s *Server) reserveID(f *proxy.Flow) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.ids[f.Id]; ok {
		return
	}
	s.ids[f.Id] = int(s.nextID.Add(1))
}

// takeID is the reserved ID for a flow, or a fresh one for an exchange that
// never passed the request hook. It is called with s.mu held.
func (s *Server) takeID(f *proxy.Flow) int {
	if id, ok := s.ids[f.Id]; ok {
		delete(s.ids, f.Id)
		return id
	}
	return int(s.nextID.Add(1))
}

// publishFlow turns one exchange into the boundary Flow the UI shows. kind is
// "http", "ws" or "sse"; status overrides the response's when non-zero. A
// streamed exchange passes its kept bodies in, since they never reached the
// flow; every other caller leaves them out and publishFlow takes what the
// capture kept, if anything.
func (s *Server) publishFlow(f *proxy.Flow, kind string, frames []Frame, status int, bodies ...*streamBodies) int {
	if f.Request == nil {
		return 0
	}
	if f.Response != nil && f.Response.Header != nil {
		// The marker is for replay clients, not the published exchange.
		f.Response.Header.Del(proxy.HeaderProxyError)
	}
	noCacheResponse(f)
	if recordingSuppressed(f) {
		return 0
	}
	var streamed *streamBodies
	if len(bodies) > 0 {
		streamed = bodies[0]
	} else {
		streamed = s.takeStream(f)
	}
	var reqTrailer, resTrailer http.Header
	now := time.Now()
	s.mu.Lock()
	id := s.takeID(f)
	start, ok := s.started[f.Id]
	delete(s.started, f.Id)
	if trailers := s.trailers[f.Id]; trailers != nil {
		reqTrailer, resTrailer = trailers.req, trailers.res
		delete(s.trailers, f.Id)
	}
	first, hasFirst := s.firstByte[f.Id]
	delete(s.firstByte, f.Id)
	display := f.Request.URL
	if orig, mapped := s.original[f.Id]; mapped {
		display = &orig
		delete(s.original, f.Id)
	}
	if kind == "connect" {
		// A tunnel's URL is its host, with the scheme HTTPS implies.
		host := display.Hostname()
		port := display.Port()
		if port != "" && port != "443" {
			host = net.JoinHostPort(host, port)
		}
		display = &url.URL{Scheme: "https", Host: host}
	}
	s.mu.Unlock()
	if !ok {
		start = f.StartTime
	}

	reqData, decodeErr := decodeBody(f.Request.Body, contentEncoding(f.Request.Header))
	reqErr := ""
	if decodeErr != nil {
		reqData = f.Request.Body
		reqErr = "request body could not be decoded: " + decodeErr.Error()
	}
	if d := debugOf(f); s.ignored(display.Hostname()) || d != nil && d.hidden {
		streamed.release()
		return 0
	}
	client := s.clientProcess(f)
	if s.ignoredApp(client.Name) || !s.Allow().allows(display.Hostname(), client.Name) {
		streamed.release()
		return 0
	}
	keptBody, keptFile, keptSize, keptErr := s.keepBody(f.Id, "req", reqData)
	reqBody, reqFile, reqSize := keptBody, keptFile, keptSize
	if keptErr != "" {
		reqErr = keptErr
	}
	reqWire := len(f.Request.Body)
	streamReq, streamRes := streamed.sides()
	if streamReq != nil {
		r := streamReq.finish()
		reqBody, reqFile, reqSize, reqErr = r.Head, r.File, r.Size, r.Err
		if r.Wire > 0 {
			reqWire = r.Wire
		}
	}
	size, respHeaders, respProto := 0, "", ""
	respBody, respFile, respSize := "", "", 0
	respErr, flowBinary := "", false
	if f.Response != nil {
		size = len(f.Response.Body)
		respHeaders = formatResponse(f.Response)
		respProto = f.Response.Proto
		respData, decodeErr := decodeBody(f.Response.Body, contentEncoding(f.Response.Header))
		respBinary := false
		if decodeErr != nil {
			respData, respBinary = f.Response.Body, len(f.Response.Body) > 0
		}
		respBody, respFile, respSize, respErr = s.keepBody(f.Id, "res", respData)
		flowBinary = respBinary
		// A streamed body's retained bytes are a preview; its declared
		// length is what the client receives.
		if f.Response.BodyReader != nil {
			if n, err := strconv.Atoi(f.Response.Header.Get("Content-Length")); err == nil && n > respSize {
				size, respSize = n, n
			}
		}
	}
	if streamRes != nil {
		r := streamRes.finish()
		respBody, respFile, respSize, respErr = r.Head, r.File, r.Size, r.Err
		flowBinary = r.Binary
		if r.Wire > 0 {
			size = r.Wire
		}
	}
	if status == 0 && f.Response != nil {
		status = f.Response.StatusCode
	}
	if len(frames) > 0 {
		size = 0
		for _, frame := range frames {
			size += len(frame.Data)
		}
	}
	method := f.Request.Method
	if kind == "ws" {
		method = "WS"
	}
	// Both WS and WSS carry the actual upgrade request, including its path
	// and escaped query, rather than the CONNECT envelope.
	shown, shownPath := display, display.RequestURI()
	millis := int(now.Sub(start).Milliseconds())
	if kind == "http" && streamed == nil {
		// Buffered downloads publish before their paced write: include that
		// estimate using this exchange's conditions. Upload and latency have
		// already elapsed. Streamed transfers include their actual read time.
		t := s.flowThrottle(f)
		if f.Error == nil && t.DownPerSec > 0 && f.Response != nil {
			millis += int(float64(len(f.Response.Body)) / float64(t.DownPerSec) * 1000)
		}
	}
	wait, download := 0, 0
	if hasFirst {
		wait = int(first.Sub(start).Milliseconds())
		download = millis - wait
	}
	markColor, markStrike := flowMark(f)
	flow := Flow{
		ID:                  id,
		Color:               markColor,
		Strike:              markStrike,
		Actions:             debugActions(f),
		Originals:           debugOriginals(f),
		Method:              method,
		Scheme:              shown.Scheme,
		Host:                shown.Host,
		Path:                shownPath,
		URL:                 shown.String(),
		Status:              status,
		Bytes:               size,
		Millis:              millis,
		Wait:                wait,
		Download:            download,
		Timing:              snapshotTiming(f, now, kind == "http" && f.Error == nil),
		RequestHeaders:      formatRequest(f.Request, display),
		ResponseHeaders:     respHeaders,
		RequestBody:         reqBody,
		RequestBodyFile:     reqFile,
		RequestBodySize:     reqSize,
		RequestBodyWireSize: reqWire,
		ResponseBody:        respBody,
		ResponseBodyFile:    respFile,
		ResponseBodySize:    respSize,
		ResponseBodyBinary:  flowBinary,
		RequestBodyError:    reqErr,
		ResponseBodyError:   respErr,
		RequestHeader:       f.Request.Header.Clone(),
		ResponseHeader:      responseHeader(f.Response),
		RequestTrailer:      reqTrailer,
		ResponseTrailer:     resTrailer,
		ResponseProto:       respProto,
		At:                  now,
		Kind:                kind,
		Frames:              clipFrames(frames),
		Process:             client.Name,
		ProcessPath:         client.Path,
		Conn:                s.connInfo(f, start),
	}
	if kind == "connect" && f.Error == nil {
		flow.Conn.Tunnel = &Tunnel{}
		f.ObserveTunnel = flow.Conn.Tunnel.observer(s.noteStateChanged)
	}
	flow.DNSMapped, flow.HostProfile = s.dnsMapped(f)
	if raw := f.Request.Raw(); raw != nil {
		origin, _ := raw.Context().Value(replaySourceKey{}).(replayOrigin)
		flow.ReplayOf, flow.DebugRun = origin.source, origin.run
	}
	s.mu.Lock()
	s.flowIDs.Set(f.Id, flow.ID)
	s.mu.Unlock()
	s.send(flow)
	return flow.ID
}

// send hands a flow to the UI, counting it as dropped when the queue is full or
// the server has closed, so a publish never writes to a closed channel.
func (s *Server) send(flow Flow) {
	s.sendMu.RLock()
	defer s.sendMu.RUnlock()
	if s.sendClosed {
		return
	}
	select {
	case s.out <- flow:
	default:
		s.dropped.Add(1)
	}
}

// sendBreakpoint and sendFrame use the same closed guard as send: an HTTP
// handler can still be deciding a breakpoint or reporting a frame while Close
// is joining the socket relays.
func (s *Server) sendBreakpoint(bp Breakpoint) bool {
	s.sendMu.RLock()
	defer s.sendMu.RUnlock()
	if s.sendClosed {
		return false
	}
	select {
	case s.breakpoints <- bp:
		return true
	default:
		return false
	}
}

func (s *Server) sendFrame(ev FrameEvent) bool {
	s.sendMu.RLock()
	defer s.sendMu.RUnlock()
	if s.sendClosed {
		return false
	}
	select {
	case s.frames <- ev:
		return true
	default:
		return false
	}
}

// ConnInfo is the connection an exchange ran over, as the detail pane shows
// it: who talked to the proxy, where the proxy dialled, and what it negotiated.
type ConnInfo struct {
	Security *TLSEvidence `json:",omitempty"`
	Tunnel   *Tunnel      `json:"-"`

	Proto     string // HTTP version the client spoke, such as HTTP/2.0
	Client    string // the client end of the connection to the proxy
	Proxy     string // the proxy end of that connection
	Server    string // the address the proxy dialled
	Remote    string // the IP address that connection reached
	Resolved  string // the addresses the name resolved to
	LookupMs  int    // how long that answer took
	Flows     int    // how many requests this connection carried before this one
	TLS       string // TLS version the upstream agreed on
	Cipher    string // cipher suite the upstream agreed on
	CertCN    string // the upstream certificate's common name
	Issuer    string // who issued that certificate
	CertUntil string // when it expires, as a date

	// Reused says the connection was already open, so this request spent no
	// time on connect or TLS; DNSFresh says the lookup happened during it.
	Reused     bool
	DNSFresh   bool
	Log        string // immutable connection history and metadata, also saved in sessions
	Error      string // transport failure, independent of an HTTP/CONNECT status
	ErrorStage string
}

// connInfo reads the connection an exchange ran over.
func (s *Server) connInfo(f *proxy.Flow, start time.Time) ConnInfo {
	ci := ConnInfo{Security: s.tlsEvidence(f)}
	var log strings.Builder
	if f.Request != nil {
		ci.Proto = f.Request.Proto
	}
	if f.Error != nil {
		ci.Error, ci.ErrorStage = f.Error.Error(), "HTTP"
	}
	if cc := f.ConnContext; cc != nil {
		fmt.Fprintf(&log, "Connection %s\n", cc.Id())
		if conn := cc.ClientConn; conn != nil && conn.Conn != nil {
			ci.Client = conn.Conn.RemoteAddr().String()
			ci.Proxy = conn.Conn.LocalAddr().String()
		}
		ci.Flows = int(cc.FlowCount.Load())
		ci.Reused = ci.Flows > 1
		if ci.Reused {
			fmt.Fprintf(&log, "Reused connection · request #%d (includes connection setup history)\n", ci.Flows)
		} else {
			fmt.Fprintln(&log, "New connection")
		}
		events := cc.ConnectionEvents()
		if f.Error != nil && len(events) > 0 {
			ci.ErrorStage = events[len(events)-1].Stage
		}
		for _, event := range events {
			fmt.Fprintf(&log, "%s  [%s] %s", event.At.Format("15:04:05.000"), event.Stage, event.Message)
			if event.Error != "" {
				fmt.Fprintf(&log, " · FAILED: %s", event.Error)
			}
			fmt.Fprintln(&log)
		}
		if f.UseSeparateClient {
			fmt.Fprintln(&log, "Target changed: upstream details are in the separate transport events above, not the original connection's certificate.")
		}
		if server := cc.ServerConnection(); server != nil && !f.UseSeparateClient {
			ci.Server = server.Address
			if server.Conn != nil {
				if addr, ok := server.Conn.RemoteAddr().(*net.TCPAddr); ok {
					ci.Remote = addr.IP.String()
				}
			}
			if state := server.TlsState(); state != nil {
				ci.TLS = tls.VersionName(state.Version)
				ci.Cipher = tls.CipherSuiteName(state.CipherSuite)
				fmt.Fprintf(&log, "TLS: %s · %s\nALPN: %s\n", ci.TLS, ci.Cipher, cmp.Or(state.NegotiatedProtocol, "none"))
				if len(state.VerifiedChains) > 0 {
					fmt.Fprintln(&log, "Upstream certificate verification: verified")
				} else {
					fmt.Fprintln(&log, "Upstream certificate verification: skipped (debugging proxy accepts untrusted certificates)")
				}
				if len(state.PeerCertificates) > 0 {
					leaf := state.PeerCertificates[0]
					ci.CertCN = leaf.Subject.CommonName
					ci.Issuer = leaf.Issuer.CommonName
					ci.CertUntil = leaf.NotAfter.Format("2006-01-02")
					sans := slices.Clone(leaf.DNSNames)
					for _, ip := range leaf.IPAddresses {
						sans = append(sans, ip.String())
					}
					fmt.Fprintf(&log, "Certificate: %s · issuer %s · expires %s\nSAN: %s\n", ci.CertCN, ci.Issuer, ci.CertUntil, strings.Join(sans, ", "))
				}
			}
		}
	}
	if s.dns != nil && f.Request != nil && f.Request.URL != nil {
		if lookup, ok := s.dns.Resolved(f.Request.URL.Hostname()); ok {
			ips := make([]string, len(lookup.IPs))
			for i, ip := range lookup.IPs {
				ips[i] = ip.String()
			}
			ci.Resolved = strings.Join(ips, ", ")
			ci.LookupMs = int(lookup.Took.Milliseconds())
			ci.DNSFresh = !lookup.At.Before(start)
		}
	}
	if ci.Client != "" {
		fmt.Fprintf(&log, "Client: %s → proxy %s\n", ci.Client, ci.Proxy)
	}
	if ci.Resolved != "" {
		fmt.Fprintf(&log, "Resolved: %s (%d ms; fresh lookup: %t)\n", ci.Resolved, ci.LookupMs, ci.DNSFresh)
	}
	if ci.Error != "" && f.Request != nil && f.Request.Method == "CONNECT" && f.Response != nil && f.Response.StatusCode == 200 {
		fmt.Fprintln(&log, "CONNECT succeeded, but the subsequent connection failed. No HTTP response from the target was received.")
	}
	ci.Log = log.String()
	return ci
}

// keepBody returns the body a flow keeps in memory, the file that holds the
// whole body when it was spilled, and the body's size. A spilled body keeps
// its head inline so search and the table work without touching the disk.
func (s *Server) keepBody(id uuid.UUID, kind string, body []byte) (head, file string, size int, problem string) {
	size = len(body)
	if size <= maxBody {
		return string(body), "", size, ""
	}
	head = string(body[:maxBody])
	if s.bodyDir != "" {
		file = filepath.Join(s.bodyDir, kind+"-"+id.String()+".bin")
		if err := os.WriteFile(file, body, 0o600); err != nil {
			file = ""
			problem = "the body could not be kept: " + err.Error()
		}
	}
	if file == "" && problem == "" {
		problem = "the body could not be kept: no spill directory"
	}
	return head, file, size, problem
}

// Discard deletes spill files of flows the UI no longer keeps. Only files in
// this capture's own spill directory are removed, never a path from elsewhere.
func (s *Server) Discard(files []string) {
	if s.bodyDir == "" {
		return
	}
	for _, file := range files {
		if file != "" && filepath.Dir(file) == s.bodyDir {
			_ = os.Remove(file)
		}
	}
}

// frameInput is one message the engine reported, before the capture keeps it.
type frameInput struct {
	Direction string
	Kind      string
	Data      []byte
	At        time.Time
	EventID   string
	EventName string
}

// emitFrame sends a message that belongs to an already published flow. It
// numbers the message, so a frame the queue could not take leaves a gap the UI
// shows rather than a message that vanishes. A flow the table never saw keeps
// no messages at all.
func (s *Server) emitFrame(f *proxy.Flow, in frameInput) {
	if recordingSuppressed(f) {
		return
	}
	s.mu.Lock()
	// A frame touches the flow, so a busy stream keeps its ID as other flows
	// arrive and the cache trims only the least recently used entry.
	id, ok := s.flowIDs.Get(f.Id)
	seq := 0
	if ok {
		s.frameSeq[f.Id]++
		seq = s.frameSeq[f.Id]
	}
	s.mu.Unlock()
	if !ok {
		return
	}
	frame := s.keepFrame(f, in, seq)
	if !s.sendFrame(FrameEvent{FlowID: id, Frame: frame}) {
		if frame.File != "" {
			_ = os.Remove(frame.File)
		}
		s.frameDrops.Add(1)
	}
}

// StreamEnd also holds control observations while a stream is live. Neither
// a Close frame nor a retry directive is proof of completion or reconnection.
type StreamEnd struct {
	At          time.Time `json:"at,omitzero"`
	Messages    int       `json:"messages,omitzero"`
	Pings       int       `json:"pings,omitempty"`
	Pongs       int       `json:"pongs,omitempty"`
	ServerClose int       `json:"serverClose,omitempty"`
	ClientClose int       `json:"clientClose,omitempty"`
	Comments    int       `json:"comments,omitempty"`
	RetryMS     string    `json:"retryMS,omitempty"`
}

func (a *addon) StreamControl(f *proxy.Flow, kind string, value int) {
	s := a.server
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.flowIDs.Get(f.Id)
	if !ok {
		return
	}
	slot := &s.streamEnds[id%len(s.streamEnds)]
	if slot.id != id {
		slot.id, slot.end = id, StreamEnd{}
	}
	switch kind {
	case "ping":
		slot.end.Pings++
	case "pong":
		slot.end.Pongs++
	case "client-close":
		slot.end.ClientClose = value
	case "server-close":
		slot.end.ServerClose = value
	case "comment":
		slot.end.Comments += value
	case "retry":
		slot.end.RetryMS = strconv.Itoa(value)
	}
	s.noteStateChanged()
}

// StreamEnd returns bounded completion evidence. A zero time means no end was
// recorded, not proof that the socket is still open.
func (s *Server) StreamEnd(id int) StreamEnd {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id <= 0 {
		return StreamEnd{}
	}
	slot := s.streamEnds[id%len(s.streamEnds)]
	if slot.id == id {
		return slot.end
	}
	return StreamEnd{}
}

// SSECompletions lets the table skip checking live streams on unrelated ticks.
func (s *Server) SSECompletions() uint64 { return s.sseEnds.Load() }

// endFrames forgets active numbering but keeps bounded completion evidence,
// including messages dropped at the very end of a full queue.
func (s *Server) endFrames(f *proxy.Flow) {
	s.mu.Lock()
	// The end of a stream is also use: keep its ID for the completion evidence.
	if id, ok := s.flowIDs.Get(f.Id); ok {
		slot := &s.streamEnds[id%len(s.streamEnds)]
		var end StreamEnd
		if slot.id == id {
			end = slot.end
		}
		end.At, end.Messages = time.Now(), s.frameSeq[f.Id]
		// IDs follow the order requests began, so the newest completion is
		// the later time, not the larger number.
		if slot.id == id || !slot.end.At.After(end.At) {
			slot.id, slot.end = id, end
		}
	}
	delete(s.frameSeq, f.Id)
	if f.SSE != nil {
		s.sseEnds.Add(1)
	}
	s.mu.Unlock()
	s.noteStateChanged()
}

// keepFrame returns the frame the UI gets: the whole message, or its head with
// the rest in the spill directory. Kept says how much of the message is here,
// so a message past the spill cap reads as cut instead of silently short.
func (s *Server) keepFrame(f *proxy.Flow, in frameInput, seq int) Frame {
	frame := Frame{
		Seq:       seq,
		Direction: in.Direction,
		Kind:      in.Kind,
		Size:      len(in.Data),
		At:        in.At,
		EventID:   in.EventID,
		EventName: in.EventName,
	}
	kept := in.Data[:min(len(in.Data), maxFrameSpill)]
	if len(kept) > maxFrameBytes {
		// The head stays inline, so the list and a search read it without
		// the disk; the rest goes to a file that Close removes with the
		// bodies.
		if s.bodyDir != "" {
			file := filepath.Join(s.bodyDir, "frame-"+f.Id.String()+"-"+strconv.Itoa(seq)+".bin")
			if err := os.WriteFile(file, kept, 0o600); err == nil {
				frame.File = file
			}
		}
		if frame.File == "" {
			kept = kept[:maxFrameBytes]
		}
	}
	frame.Kept = len(kept)
	frame.Data = string(kept[:min(len(kept), maxFrameBytes)])
	return frame
}

func responseHeader(r *proxy.Response) http.Header {
	if r == nil {
		return nil
	}
	return responseHeaders(r.Header, r.TransferEncoding())
}

// responseHeaders adds the transfer framing Go keeps apart from Header.
// Scripts and the Headers tab show what the server answered with; replay
// still drops Transfer-Encoding as a connection header.
func responseHeaders(header http.Header, encodings []string) http.Header {
	h := header.Clone()
	if h == nil {
		h = http.Header{}
	}
	if len(h.Values("Transfer-Encoding")) == 0 && len(encodings) > 0 {
		h["Transfer-Encoding"] = slices.Clone(encodings)
	}
	return h
}

// wsFrameKind names the WebSocket frame type the engine reported. The engine
// reads data messages only, so the control types are what a flow saved by
// another tool may carry.
func wsFrameKind(t int) string {
	switch t {
	case 1:
		return "text"
	case 2:
		return "binary"
	case 8:
		return "close"
	case 9:
		return "ping"
	case 10:
		return "pong"
	}
	return "frame"
}

func clipFrames(frames []Frame) []Frame {
	if len(frames) > maxFrames {
		frames = frames[len(frames)-maxFrames:]
	}
	return frames
}

func formatRequest(r *proxy.Request, u *url.URL) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s %s\n", r.Method, u.RequestURI(), r.Proto)
	host := u.Host
	if h := r.Header.Get("Host"); h != "" {
		host = h
	}
	fmt.Fprintf(&b, "Host: %s\n", host)
	for _, key := range slices.Sorted(maps.Keys(r.Header)) {
		if strings.EqualFold(key, "Host") {
			continue
		}
		for _, value := range r.Header[key] {
			fmt.Fprintf(&b, "%s: %s\n", key, value)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func formatResponse(r *proxy.Response) string {
	proto := r.Proto
	if proto == "" {
		proto = "HTTP/1.1"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %d %s\n", proto, r.StatusCode, http.StatusText(r.StatusCode))
	writeHeaders(&b, responseHeader(r))
	return strings.TrimRight(b.String(), "\n")
}

func writeHeaders(b *strings.Builder, h http.Header) {
	for _, key := range slices.Sorted(maps.Keys(h)) {
		for _, value := range h[key] {
			fmt.Fprintf(b, "%s: %s\n", key, value)
		}
	}
}

// dnsMapped is the mapping a flow's dial went through, and the profile and
// line it came from, once.
func (s *Server) dnsMapped(f *proxy.Flow) (mapped, profile string) {
	s.mu.Lock()
	hit, ok := s.dnsHits[f.Id]
	delete(s.dnsHits, f.Id)
	s.mu.Unlock()
	if !ok {
		return "", ""
	}
	return hit.Name + " → " + hit.IP.String(), fmt.Sprintf("%s:%d", hit.Profile, hit.Line)
}

// mockState is one Code Mock rule's cross-request state.
type mockState struct {
	mu     sync.Mutex
	values map[string]string
}

// mockStateFor returns the state a Code Mock rule shares between requests.
func (s *Server) mockStateFor(key string) *mockState {
	s.mockStatesMu.Lock()
	defer s.mockStatesMu.Unlock()
	if s.mockStates == nil {
		s.mockStates = map[string]*mockState{}
	}
	state := s.mockStates[key]
	if state == nil {
		state = &mockState{values: map[string]string{}}
		s.mockStates[key] = state
	}
	return state
}
