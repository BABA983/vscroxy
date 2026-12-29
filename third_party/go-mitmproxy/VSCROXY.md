# Local go-mitmproxy patch

Runtime packages copied verbatim from `github.com/lqqyt2423/go-mitmproxy v1.9.4`
(`cert`, `internal/helper`, `proxy`), with the original MIT license and module
metadata. Upstream tests, examples, commands and unrelated addons are not copied.
This is the existing capture engine, not another proxy implementation.

The source patches are in `proxy/websocket.go`, `proxy/addon.go`, `proxy/sse.go`, `proxy/flow.go`,
`proxy/attacker.go`, `proxy/helper.go`, `proxy/proxy.go`, `proxy/entry.go`, `proxy/connection.go` and
`internal/helper/proxy.go` and `internal/helper/tls.go`; `proxy/socks.go` and
`proxy/upstream_auth.go` are new. Everything else is upstream.

## TLS insights

`serveConn` exposes the completed client TLS state (including the actual local
certificate). Rewritten flows expose the separate response's TLS state instead
of the original target's. Neither field is serialized. For blind CONNECT and
SOCKS tunnels, `tunnelClient.Read` lets capture observe the start of normal
client reads until it declines more bytes. No extra read, timeout or write is
introduced. CONNECT keeps the hijacked HTTP reader so bytes sent together
with the headers reach the origin too. The opposite direction runs independently.

## TLS key log reset

`internal/helper/tls.go` keeps the key-log writer behind a mutex instead of a
one-shot `sync.Once`: it opens the file named by `SSLKEYLOGFILE` on first use,
and `ClearTlsKeyLogWriter` closes and forgets it. `GetTlsKeyLogWriter` also
closes a cached writer when the variable names another file, so a path change
cannot leak the old handle even if a caller does not clear first. The desktop
app calls the clear function whenever the TLS key log setting changes, both
when it is turned off and when it names a different file, after changing or
unsetting the variable. A handshake between those steps then reads the new
path, never reopens the old file, and later handshakes use the new writer.
`capture.SetTLSKeyLogPath` owns this set-then-clear sequence at the app
boundary. `proxy.ClearTLSKeyLogWriter` and `proxy.TLSKeyLogWriter` let the app's
capture boundary clear the writer and assert that a change closed it; capture's
`ClearTLSKeyLogWriter`, `SetTLSKeyLogPath` and `TLSKeyLogWriter` keep the engine
behind the app's boundary. `TestGetTlsKeyLogWriterClosesOldPathWithoutClear`
in `internal/helper` covers the getter's own leak path; it runs with `go test
./...` inside this module, which the desktop module's CI does not include.

## Signing CA

The engine no longer writes its CA into `~/.mitmproxy`. `cert/self_sign_ca.go`
names the files `vscroxy-ca.pem` (key and certificate, 0600),
`vscroxy-ca-cert.pem` and `vscroxy-ca-cert.cer` (public, 0644), and an empty
`CaRootPath` resolves to `~/.vscroxy/ca` (`cert.DefaultStoreDir`) instead of
mitmproxy's directory. The directory is created 0700 and an existing one is
tightened to 0700; an existing key is tightened to 0600 on load. All three files
are written through a 0600 temporary file, fsynced and renamed into place, so a
reader never sees a partial key. The public `.cer` contains the raw DER of the
same certificate as the public `.pem`, without PEM headers or a private key.
On Windows, `cert/permissions_windows.go` sets a protected current-user ACL
when creating or loading the key file; the public certificates retain the
directory's normal inheritance.

The root is named `vscroxy CA`, organization `vscroxy`, and its extended key
usage is ServerAuth only: it can sign intercepted server certificates and
nothing else. Leaves carry the same organization, ServerAuth only, and an IP
subject alternative name when the host is an IP literal (with any port or
brackets removed). The desktop app passes `~/.vscroxy/ca` explicitly and reads
`vscroxy-ca-cert.pem` for system trust and client setup; an earlier prototype's
`mitmproxy` root is not read or migrated.

### Custom signing CA

`cert.NewCustomCA(certPEM, keyPEM)` builds an in-memory CA from an imported
certificate and key. It requires a valid CA certificate that is currently
valid, a matching RSA or ECDSA key (PKCS#8, PKCS#1 or SEC1), and a key usage
that allows certificate signing; nothing is written to disk. `SelfSignCA`
holds its key as a `crypto.Signer`, and leaf certificates let x509 choose the
signature algorithm from that key, so an ECDSA CA works as well as the
generated RSA one. Leaves for IP-literal hosts carry an IP subject alternative
name, with any port or brackets removed.

`Proxy.SetCA`/`GetCA` swap the active CA under a read/write lock; a handshake
keeps the CA it started with. `capture.SetSigningCA(certPEM, keyPEM)` wraps it
for the desktop app, and empty arguments restore the app-generated CA;
`capture.ValidateSigningCA` checks a pair without applying it. The app copies
the public certificate to `~/.vscroxy/ca/custom-ca-cert.pem`, seals the key in
`certificates-secrets.json`, and points `a.caPath` at that certificate so
system trust, client setup and the LAN certificate endpoint serve the same
root.

## Log privacy

The engine's logrus output is discarded when the `proxy` package initializes:
its lines can contain request targets and net/http error text, and request
content must never reach stdout or a log file. `LogAddon` and
`InstanceLogAddon` keep the event, method, status, body length and timing, but
no URL, header, body or upstream address; the instance logger's file therefore
contains no request content either. Capture records failures on the flow, where
the UI decides what to show. `internal/capture` has a subprocess test for
stdout and a file test for the instance logger, both with a secret path, query,
header and body.

## Connection diagnostics

`ConnContext` keeps a mutex-protected, bounded history of 64 observed connection
events. The normal dial and the separate transport used after URL rewrites attach
`httptrace` hooks for DNS/TCP and transport TLS. The manual MITM handshake records
upstream and client TLS separately. `Flow.Error` holds the exchange's actual
failure; a failed individual dial attempt followed by a successful fallback must
not mark the exchange failed.

`entry.go` and `attacker.go` report failures after CONNECT through
`HTTPConnectError`, including client certificate rejection and failure to read
the handshake. Previously those paths only logged to the process console.
Capture addons can now publish the failed CONNECT without inventing a target
HTTP response or replacing its already-successful CONNECT status.

The desktop's real-socket tests cover DNS/TCP failures, both TLS sides, successful
TLS metadata and connection reuse, plus a rewritten target's separate transport.

## SOCKS5-negotiated connections (`proxy/socks.go`, `proxy/entry.go`, `proxy/connection.go`)

`Proxy.ServeSOCKSConn(conn, target, done)` serves one connection whose
destination a SOCKS5 CONNECT agreed, before any HTTP byte arrived. The SOCKS
protocol itself stays in the desktop module; this seam only needs the agreed
target. Closing `done` (the capture server's shutdown signal) cancels the
initial upstream dial or TLS handshake, as the HTTP front end's request context
does for a CONNECT.

- The target's `shouldIntercept` decision is made before any byte is read,
  exactly as for HTTP CONNECT. A bypassed target gets a short
  `Options.SOCKSSniffTimeout` (400 ms default) peek: a request line with a
  known HTTP method goes to the HTTP front end and is captured, while TLS,
  another protocol, or no bytes goes to the raw tunnel. Any peeked bytes stay
  in the buffered connection for the tunnel, so a client-first non-HTTP
  protocol is forwarded unchanged; a server-first protocol is delayed by at
  most the sniff window. The tunnel is still shown through `Requestheaders`
  with a synthetic CONNECT request.
- A decrypted target is peeked with `Options.SOCKSPeekTimeout` (10 seconds by
  default). TLS goes through the eager or lazy MITM path: the eager path keeps
  its upstream certificate lookup, ALPN and HTTP/2 support, and the lazy path
  and `SetDialFallbackRule` behave as they do after CONNECT. A target that
  sends no bytes is closed when the peek times out.
- A plaintext client is handed to the ordinary HTTP front end. The target is in
  `ConnContext.TransparentTarget`; `entry.ServeHTTP` fills an origin-form
  request's missing scheme and host from it, pins even an absolute-form request
  to it, and refuses a nested CONNECT with 400 before the HTTP CONNECT path can
  open a second target. One SOCKS request therefore opens exactly one target,
  and the usual rules, scripts, breakpoints, capture and upstream proxy apply.
- `wrapListener.Accept` returns an already-wrapped `*wrapClientConn` unchanged:
  `ServeSOCKSConn` registers that client once, before the HTTP server parses a
  request, so one socket keeps one identity and one `ClientConnected` event.
- The plaintext path uses a small channel listener served by the same
  `entry.server`. Closing the proxy closes it with the other listeners.

Real-socket coverage lives in `internal/capture/socks_test.go`: IPv4, IPv6 and
domain greeting/request parsing, BIND and unsupported address types, RFC 1929
success and failure, bypassed and decrypted plaintext HTTP capture with rules,
HTTPS both decrypted and bypassed, a server-first bypassed tunnel, a
client-first non-HTTP bypassed tunnel, a refused nested CONNECT and the
decrypted peek timeout.

## Forward proxy connections that switch targets

A client may keep one connection to the proxy and send requests for different
hosts and ports over it. `attack` used the `ServerConn` dialled for the first
request for every later request; that connection's transport returned its one
socket for any address, so a new target's request went to the previous server,
and the previous response could arrive as an unsolicited response on an idle
channel. A request whose target differs from `ServerConn.Address` now retires
that upstream (`ServerConn.retire` in `connection.go`) and dials the new target
through the request's `dialFn`. Retiring closes the upstream socket without
ending the client's connection, which is still waiting for this response.
Intercepted CONNECT tunnels keep one target for the whole connection and are
unchanged. `TestForwardProxyFollowsTargetOnOneConnection` in `internal/capture`
covers a live switch, a switch back, an unreachable new target and the request
after it, both directly and through an upstream proxy.

## A pinned upstream that dies (`attacker.go`, `entry.go`)

A forward-proxy connection pins its upstream socket, so the next request on
that client connection reuses it. If the upstream closed silently, the
transport's `Do` fails and `attack` used to answer 502. That is indistinguishable
from the origin's own answer, and a client such as the NTLM handshake then
treats a connection loss as a password failure. When the pinned plain-HTTP
upstream is already closed, before or after `Do`, `attack` now ends the client
connection without a response (`abortClient`): the client sees a transport
error and may retry on a new connection, which dials a new upstream. Intercepted
TLS connections keep their existing close path, which already ends the client
connection. `wrapServerConn.isClosed` reports the socket's state.
`TestForwardProxyAbortsWhenPinnedUpstreamDies` in `internal/capture` covers a
live client connection whose upstream reads one request and then hangs up.

## Server connections handed off after client close (`connection.go`, `entry.go`)

`wrapClientConn.Close` used to read `ConnContext.ServerConn` and its `Conn`
while an on-demand dial was still writing them: shutting the capture server
down during a request could close the wrong socket, or none at all. The server
connection now has one guarded handoff. `ConnContext.setServerConn` publishes
the dialled connection and `connCtx.closeServerConn` marks the client closed
before retiring the connection it knows about, both under `serverMu`. If close
wins, the dial retires the connection it produces; if publication wins, close
retires it. `ServerConn.retire` closes the socket only once, so neither ordering
leaks it or closes it twice. All engine reads of the field, including the addon
and diagnostics paths in the desktop capture, go through `ServerConnection()`.

`wrapServerConn` also guards the socket it wraps: a WebSocket target switch
installs the new socket under the same lock that `Close` uses, and closes the
old one afterwards. A switch against a wrapper that already closed returns an
error and closes the fresh socket instead of leaving it behind.

`TestClientCloseRetiresLateServerConn` in `proxy` blocks the upstream CONNECT,
closes the client, then releases the dial and asserts the resulting upstream is
closed both locally and at the remote peer.

## Upstream proxy candidates, fallback and authentication

`SetUpstreamProxy` receives the proxy request and the canonical destination
address and returns an ordered `[]UpstreamProxy`. A nil `URL` means DIRECT;
`Reason` is recorded as an `Upstream` connection event. `dialUpstream` tries the
candidates in order: a failed candidate records its `TCP` or `DNS` event and the
next one is tried, so a PAC list such as `PROXY a; SOCKS5 b; DIRECT` really falls
back. Each candidate has an 8-second total limit for dial, TLS and CONNECT.
`helper.ErrProxyAuth` (re-exported as `proxy.ErrUpstreamAuth`) stops the list
after a 407 or a SOCKS5 username/password rejection, and
`helper.ErrProxyResponse` (re-exported as `proxy.ErrUpstreamResponse`) stops it
after any other non-200 CONNECT response: a proxy's 403 or 502 is a policy
decision, not a transport failure that another candidate may bypass.

`attacker.upstreamClient`, the separate transport for a rewritten target, uses
the same host rules, PAC order and credentials as the main path. A plain HTTP
target through an HTTP(S) upstream keeps net/http's absolute-URI forwarding:
candidates are tried in order, each proxy gets an 8-second TCP dial, and a
DIRECT candidate dials the target directly. The first candidate whose TCP
connection succeeds carries the request; a 407 or other HTTP response from it
is final. There is no response-header deadline on this path, so a slow long
poll is not cut at the dial timeout. Map Remote therefore does not need the
upstream to allow CONNECT to port 80; an HTTPS target or a SOCKS candidate uses
`dialUpstream`. An `https://` upstream's own certificate is always verified
with the system roots and the app's custom roots, independently of whether the
target certificate is verified; Basic credentials are sent only after that
handshake. `helper.GetProxyConn` builds Basic credentials from the raw username
and password, not `url.User.String()`, which would percent-encode reserved
password characters.

`UpstreamProxy.Auth` (`*proxy.ProxyAuth`) replaces Basic when an endpoint needs
an authentication exchange. It carries the initial `Proxy-Authorization` value
and an `Answer` callback for each 407; the helper keeps one connection for every
attempt, drains each intermediate response, and treats a 407 after the answer as
final. `Answer` also reports whether the value is the Type 3 origin request, so
the plain-HTTP transport can bound only the Type 1 challenge rounds with a
one-minute handshake context and leave the origin's response on the request's
own context. A long poll or slow origin behind an NTLM proxy is therefore not
cut at 60 seconds. `internal/upstream` builds the callback from its NTLM
session, which uses `internal/ntlm` (the same NTLMv2 messages as authored
requests) and accepts NTLM inside a Negotiate challenge. The absolute-URI
transport in `proxy/upstream_auth.go` runs the same loop for a rewritten plain
HTTP target, buffering the body so the Type 3 attempt can resend it. That buffer
is capped at 8 MiB (`proxy.MaxProxyAuthBody`): a larger body fails before any
request is written, names the limit, and suggests HTTPS, whose CONNECT tunnel
carries the body without buffering. Kerberos/SSPI/GSSAPI single sign-on and
proxy client certificates remain out of scope. `TestHTTPUpstreamNTLM*` in
`internal/capture` covers NTLM, NTLM inside Negotiate, a wrong password with no
DIRECT fallback, and absolute-URI forwarding; `TestProxyAuthTransport*` in
`proxy` covers the body limit and the unbounded origin response.

The connection log shows the selection reason before the dial. Credentials are
never part of `Reason`, and the helper's errors do not include them.
`internal/capture` supplies the hook from `internal/upstream`; PAC evaluation,
host rules and the bypass list live there, not in this package. A failed
upstream HTTP exchange now writes `vscroxy: <reason>` into the 502 body and
records the same error in `ConnContext`, so authored sends and the inspector
show why the request failed.

## Stream control observations

`StreamControl` reports ping and pong counts, the close code seen on each
WebSocket leg, SSE comments and valid retry delays. It never forwards control
payloads to message hooks or counts them as data. `websocket.go` delegates to
the previous handlers so control replies keep their original behavior. A close
code on one leg says nothing about the other leg. `sse.go` reports controls
even for blocks without data. `TestWebSocketFrames` and `TestSSEEvents` in
the desktop module exercise the hooks through the proxy.

## SSE completion

`attacker.go` pairs `SSEStart` with a deferred `SSEEnd` when the request handler
returns. `sse.go` no longer emits that hook from its reader: an empty response
or a downstream write failure can end without the reader observing EOF. The
hook supplies completion time only, not a normal/error classification.
`TestSSECompletionWithoutMessagesAndWithFullQueue` covers empty streams and
completion evidence independent of the bounded message queue.

`sse.go` recognizes LF, CRLF and lone CR line endings incrementally, including
CRLF split across reads. Only a blank line dispatches a data-bearing block;
EOF or a read failure discards an unfinished block. An empty `data` field still
dispatches, empty data lines retain their newlines, and field parsing removes
only one optional ASCII space after the colon rather than trimming values.
The wrapper continues forwarding the original bytes unchanged. Capture keeps
empty event payloads instead of substituting raw field text.
`TestSSEEventFraming` and `TestSSEFramingAcrossReads` exercise Capture's
`SSEMessage` path over real sockets, checking payloads, counts, incremental
delivery and byte-for-byte forwarding.

Compressed SSE streams are parsed from a decoded copy: `newSSEReader` feeds
the response's `Content-Encoding` (`gzip`, `deflate`, `br` or `zstd`) through a
small queue to a decoder and event parser while the original bytes continue
to the client unchanged. The parser waits for each decoded chunk, so events
appear before EOF; an unrecognized encoding keeps the old byte-scanning
behaviour. The request handler calls `finish` when it exits, including after a
downstream write failure or `http.ErrAbortHandler`: that closes the queue and
waits for the parser, so a client hang-up cannot strand the decoder goroutine.
Gzip uses a member-aware decoder with `Multistream(false)`: at each member
boundary it returns that member's decoded bytes, then resets the reader on the
same buffered feed for the next member. Without that, `gzip.Reader`'s default
multistream mode waits for the next header before returning the current
member's data, so a server that writes one member per event and holds the
connection open delivers nothing until EOF.
`TestGzipSSEEventsArriveBeforeEOF` keeps the stream open after both one member
with sync flushes and one member per event, checks the frames arrive before
release, and still checks byte-identical forwarding;
`TestGzipSSEParserStopsWhenClientDisconnects` resets the client mid-stream and
checks that the parser exits.

## Response transfer framing

Go keeps transfer framing apart from `Header`. `Response.TransferEncoding()`
exposes it to `capture`, which folds it into the structured response headers it
publishes (`responseHeader`) for the Headers view, scripts and HAR. The engine
does not write `Transfer-Encoding` into the header block it forwards, so
net/http owns the client leg's framing (HTTP/1.0 and no-body statuses included).
For an authored send, `capture` also carries the upstream framing from the
proxy's response hook to the replay result, since the proxy may re-frame a
buffered body. Replay requests still remove `Transfer-Encoding` through
`proxy.StripHopHeaders`.

## Hop-by-hop headers

`attack` and the WebSocket paths copied the client's connection headers to the
origin, including `Proxy-Authorization`, and the origin's back to the client.
`StripHopHeaders` in `proxy/helper.go` removes them and any header `Connection`
names; `copyEndToEndHeaders` applies it to a copy in both directions, after the
addons ran, so a captured flow still shows what arrived. An HTTP upgrade keeps
a regenerated `Connection: Upgrade` with its `Upgrade` value, and a request
that accepts trailers keeps `TE: trailers`, which gRPC needs.

`newRequest` deletes `Proxy-Authorization` once the entry has checked it, so
the client's proxy credential reaches no addon or saved flow. The transport
adds an upstream proxy's own credentials later. `TestLiveHopHeaders` in
`internal/capture` covers HTTP, decrypted HTTPS and HTTP/2, and
`TestPlainWebSocketAbsoluteForm` covers the WebSocket handshake.

## `proxy/proxy.go` and `proxy/entry.go`, listener ownership

`Proxy.Serve(net.Listener)` accepts an already bound listener. `Start` still
binds the configured address, then delegates to `Serve`; the entry wraps and
serves that same socket and logs its actual address. The desktop capture can
therefore bind its preferred loopback port synchronously, fall back to an
OS-assigned port if unavailable, and pass ownership straight to the engine.
There is no probe/close/rebind gap, and a competing application's open port can
never be mistaken for successful startup. Regression coverage lives in
`TestStartRejectsAnOccupiedExplicitAddress`, `TestDefaultProxyFallsBackToAnOwnedPort`
and `TestCloseImmediatelyAfterStartReleasesThePort`.

## `proxy/websocket.go`, `webSocketHandler.handle`

- Pass `cloneHeaderWithoutWSHandshake(clientReq.Header)` to the upstream dial,
  as upstream already does for decrypted WSS. Previously every custom header,
  including Authorization and Cookie, was discarded for plain WS.
- Replace the CONNECT envelope's `f.Request` with the actual upgrade request,
  preserving the escaped path/query and headers for capture addons.
- Clear the CONNECT envelope's 200 response before addons see the upgrade, and
  write a response an addon sets during `Requestheaders` to the client instead
  of dialing and upgrading. Capture's Block rules use this to refuse, drop or
  hide a plain or tunneled WebSocket handshake.

Upstream v1.9.4's `handleWSS` fix did not cover `handle`; there is no addon hook
before this plain-WS dial, and the original request is otherwise private.

## Plain WebSocket through the forward proxy (`entry.go`, `attacker.go`, `websocket.go`)

An absolute-form `GET http://…` or `GET ws://…` carrying `Connection: Upgrade`
and `Upgrade: websocket` reached `entry.ServeHTTP`'s ordinary HTTP path, which
calls `attack`. `attack` treats the upstream 101 as a response: it buffers
`proxyRes.Body` (`helper.ReaderToBuffer`) before writing anything, and the 101's
body is the open frame stream, so the client waited for a response that never
came. A `ws://` target failed earlier: net/http's transport rejects the scheme
with 502. CONNECT-based clients were unaffected.

`entry.ServeHTTP` now recognizes the upgrade before `initHttpDialFn`/`attack`,
and `attacker.ServeHTTP` uses the same `handleWebSocketUpgrade` for a decrypted
upgrade. It maps `http`/`ws` to `ws://` and `https`/`wss` to `wss://`, runs
`Requestheaders` (including a rule's local response), and calls
`webSocketHandler.handleUpgrade` (the former `handleWSS`). That dials the target,
upgrades the client, and forwards and captures messages on the same flow.

Detection reads `Connection` and `Upgrade` as header token lists, so
`Connection: keep-alive, Upgrade` is accepted, and requires GET. The upstream
dial uses `cloneHeaderWithoutWSHandshake`, so the client's hop-by-hop
`Connection`/`Upgrade`/`Sec-WebSocket-*` are not forwarded; Gorilla regenerates
them and keeps Authorization, Cookie, Host and custom headers. TLS
configuration is applied only to a `wss` target. A failed upstream dial or
upstream handshake now answers 502 before the upgrade instead of leaving the
client waiting. Before dialing, an upstream the client connection had pinned
from an earlier request (or the pre-dialed upstream of an intercepted CONNECT)
is retired, so the WebSocket owns the only socket.

A CONNECT to the plaintext port still takes its existing path: without
decryption it is a raw tunnel (101 and frames pass, no WS row); with decryption
for the host, `httpsDialFirstAttack`'s peek recognizes the plaintext handshake
and `handle` captures it as a WS flow. `TestPlainWebSocketInsideConnectTunnel`
covers both.

Clients send this path differently: curl 8.14 sends `GET ws://…` and Node `ws`
with `http-proxy-agent` sends `GET http://…` in absolute form, so both reach
it. Chrome/Chromium, Python `websockets`, Go `gorilla/websocket` and Python
`websocket-client` issue CONNECT, so their plaintext handshake was never on the
broken path.

`TestPlainWebSocketAbsoluteForm` in
`internal/capture/websocket_forward_test.go` sends both absolute forms over a
real TCP connection through the real proxy, requires 101 within two seconds,
round-trips one masked text frame, and checks the captured ws flow, both
frames, the path/query, and the forwarded auth/cookie/custom headers. It fails
on the unpatched code with a read timeout for `http://` and a 502 for `ws://`.

## WebSocket targets (Map Remote)

- `handle` runs `Requestheaders` on the upgrade request (URL `ws://…`) and dials
  the server `f.Request.URL` then names. `httpsDialLazyAttack` passes no server
  connection, so the dial waits for addons; a pre-dialed one (`UpstreamCert`)
  is replaced when the URL changed, swapping only the socket inside
  `wrapServerConn`, whose `Close` would end the client's tunnel too.
- `attacker.handleWebSocketUpgrade` shows addons a decrypted upgrade as
  `wss://…` (`ws://` for a plain proxied request) and hands its flow to
  `handleUpgrade`, which dials `f.Request.URL` and uses that same flow for the
  messages instead of a new one.
- `cloneHeaderWithoutWSHandshake` keeps a `Host` header: the server never
  leaves one in the header map, so it is there only when an addon put it there
  to keep the client's host. Gorilla sends it as the request's Host.
- The upstream dialer of `handle` gets `TLSClientConfig`, for a `wss` target.

`TestMapRemoteRewritesPathHostAndWebSockets` in `internal/capture` covers both.

## Unreachable CONNECT targets (`proxy.go`, `entry.go`)

`Proxy.SetDialFallbackRule` decides, for an intercepted CONNECT whose server
`httpsDialFirstAttack` cannot reach, whether to continue as
`httpsDialLazyAttack` does: a certificate generated for the CONNECT's host and
an upstream dialed per request, after addons may have changed its URL. Without
the rule, or when it says no, the CONNECT fails with 502 as upstream does. The
capture answers yes when an active Map Remote rule could match the host.
`TestMapRemoteReachesUnresolvableHTTPSHosts` covers it.
Regression coverage lives in the desktop module's real-socket tests:
`TestStructuredWebSocketSendsAuthHeadersAndCookiesWithVerifiedTLS` and
`TestWebSocketKeepsThePathAndQuery` (alongside the existing WSS regression).

## WebSocket subprotocols

Both WS and decrypted WSS upstream dialers offer the client's subprotocols via
`Dialer.Subprotocols` instead of losing them with regenerated handshake headers.
The downstream upgrader selects only the protocol actually selected upstream,
never its own independent preference. An upstream selection not offered by the
client fails the handshake. `TestWebSocketSubprotocolAndBinaryThroughWSAndWSS`
in `internal/request` covers both transports, server selection/no selection,
auth and binary payloads with invalid UTF-8.

## WebSocket message interception and lifetime

`Addon.WebSocketMessage(context.Context, *Flow, *WebSocketMessage)` receives the
current complete message explicitly. Forwarding consumes its edited Type,
Content and Drop flag. Capture and LogAddon no longer guess the message from
the last entry of a concurrently appended history. History appends stay locked.

An addon may also set `Send` to frames to write after the message and `Close`
to end the connection with a status code and reason. A send always goes to the
server, whichever direction's message it follows, so both processors may write
to that socket; a mutex serializes those writes. Close frames go to both peers,
the history keeps the sent frames, and the forwarding loop then fails with
`closed by script`. `internal/capture` turns a message script's
`pm.websocket.send`/`sendBase64`/`close` into these fields.

Each direction has a reader and a processor joined at connection end. An
unbuffered handoff allows one message of lookahead while a hook pauses, then
applies backpressure. Reading a close/error or closing the wrapped client
cancels both hooks. A close behind queued data may wait until processing
resumes. Shutdown gives pending writes a one-second grace period, forcibly
closes sockets if they are still blocked, joins processors, closes sockets to
release readers, joins them, then emits WebSocketEnd. The hook must honor its
context; arbitrary third-party addons
that ignore cancellation cannot be forcibly interrupted.

Desktop real-socket tests `TestWebSocketMessageBreakpoints` (WS and decrypted
WSS), `TestWebSocketDuplexPausesRelease` and
`TestWebSocketSavedScriptDuplexLocalsAndMessageDecisions` cover byte-exact edits,
isolated drops, duplex identity/locals, and release on peer/proxy close or
breakpoints off. These tests also run with the race detector.

## Local code mocks (`proxy.go`, `entry.go`, `attacker.go`)

`SetLazyInterceptRule` selects intercepted CONNECT hosts whose upstream dial
must wait until after request addons. Unlike dial fallback, it never contacts
the original host to obtain its certificate. The existing SSL interception
policy still decides whether to decrypt; bypassed tunnels are unchanged.
Capture selects hosts potentially covered by an active Code Mock rule. A
nonmatching decrypted request still dials its normal upstream on demand.

`attack` also honors a response set by `StreamRequestModifier`: large uploads
skip `Request`, and a Code Mock must reject an unavailable body locally rather
than accidentally forwarding it. No other addon response semantics change.
`TestCodeMockAnswersWithoutUpstreamConnection` checks actual HTTP/HTTPS
upstream connection counts; `TestCodeMockRefusesUnreadableInputWithoutForwarding`
covers both script and engine body limits and streamed gRPC input.

## `proxy/flow.go`, `Request` and `Response`

`Request` gained `Trailer` and `Response` gained `Trailer` and `Proto`, so what
the transport learned about a message survives into the addon hooks:

- `Proto` is the HTTP version the server answered with (`HTTP/2.0`), which the
  capture shows instead of assuming HTTP/1.1.
- `Trailer` is the trailer block that follows the body. `Request.Trailers()` and
  `Response.Trailers()` read it from the `*http.Request`/`*http.Response` the
  transport filled, because net/http **replaces** `Trailer` with a fresh map when
  a message announced none and the trailers arrive: a copy taken when the flow
  was built would stay empty forever. Both are complete only once the body has
  ended, which is why the capture snapshots them at that point.

## `proxy/attacker.go`

### Response reader ownership

`reply` closes `response.BodyReader` when it implements `io.Closer`. The
reader can own an open file, for example the body a response breakpoint
replaces from a file; copying until EOF is not enough to release it. A client
that disconnects, a response that cannot carry a body (HEAD, 204, 304) and an
addon that aborts the exchange all leave the write loop early, and `abort`
panics with `http.ErrAbortHandler`. A defer inside `reply` runs on the success,
error and panic paths alike. Capture therefore hands the engine a plain
`*os.File` rather than a reader that closes itself after its last successful
read. `TestBreakpointResponseReplacementFileIsClosed` covers the HEAD path
through the proxy with an opener that records `Close`.

### Edited Host headers

When building the upstream request, a `Host` header supplied by an addon sets
`http.Request.Host`; Go's transport ignores `Header["Host"]`. This makes a Host
edit at a breakpoint reach the upstream rather than silently using the URL's
host. `TestBreakpointEditsRequest` checks the received Host alongside URL,
Authorization, Cookie and duplicate-header edits.

### Clients without SNI

When a TLS client omits SNI (normal for IP-literal URLs), certificate issuance
falls back to the original CONNECT hostname, without its port. Previously the
engine signed a certificate for the empty string, so a client trusting the CA
still rejected an inspected IP request. Both eager and lazy handshakes use the
fallback; an explicit SNI name is unchanged. Regression coverage is in
`TestTunnelsUntilADomainIsDecrypted`, using a verified TLS client and a local
upstream on an OS-assigned nonstandard port.

### gRPC is a stream, not a message

`attack` sets `f.Stream = true` for `application/grpc` and `application/grpc+*`
(`isGRPC`). Upstream read the whole request body before dialling, which
deadlocks every client-streaming and bidirectional call: the client sends no end
of body until the server has answered, and the server has nothing to answer
until the proxy forwards. The streamed path also keeps the response from being
buffered, so a server stream reaches the client as it arrives.

`application/grpc-web*` is deliberately **not** matched: a browser sends gRPC-Web
as an ordinary request whose body is complete, and the buffered path shows it.

Consequences of the streamed path, which the desktop module documents as limits:

- `Addon.Request` and `Addon.Response` are not called for a gRPC flow. The
  desktop capture applies its rules from `Addon.Requestheaders` instead, so a
  block, a local answer or a mapped target still applies to a call. A response
  script and a breakpoint cannot: they edit a body, and the body is already
  moving. The capture keeps both bodies through
  `StreamRequestModifier`/`StreamResponseModifier`.
- The captured bodies are the gRPC frame stream as it went on the wire. Message
  compression (`grpc-encoding: gzip`) is left in the frames and named by the
  header; nothing is decompressed.

### Trailers on the wire

`reply` writes `response.Trailers()` after the body, as `http.TrailerPrefix`
keys, so a response's trailer block becomes an HTTP/1.1 chunked trailer block or
an HTTP/2 trailers frame; upstream v1.9.4 wrote only the headers and the body and
dropped the block. For an HTTP/1.1 client the names are also announced in a
`Trailer` header before the headers are written, since that is the only way
net/http chunks such a response instead of giving it a length and losing the
block. `Content-Length` is dropped when there are trailers.

A gRPC server may answer with its status in the header frame itself, with no
body: a client reads that frame as the trailers. `moveGRPCStatusToTrailer` moves
those `grpc-*` fields to the trailer block for such a response, so the call keeps
its shape and the status arrives as a status.

Request trailers are forwarded too: `proxyReq.Trailer` is set from the client's
block, with `ContentLength = -1` so an HTTP/1.1 upstream sends a chunked body and
writes them.

### Streamed responses flush their headers

`reply` flushes right after `WriteHeader` when the response is streamed. Upstream
only flushed after each body chunk, and net/http buffers the header frame until
then: a gRPC server stream that sends its first message late, or a bidirectional
call that sends nothing until the client continues, waited on headers that were
never sent.

### A body that fails is not ended as whole

When copying a response body to the client fails, because the upstream reset its
stream or the client went away, `reply` panics with `http.ErrAbortHandler`, which
the addon-panic `recover` in `attack` re-panics. Upstream only logged the error
and returned. net/http then ended an HTTP/2 stream with END_STREAM, or finished
an HTTP/1.1 chunked body, so the client read a short body as complete. For gRPC,
a server's deadline reset (`RST_STREAM CANCEL`) reached the client as "server
closed the stream without sending trailers". The abort resets the stream, or
closes the connection, as `httputil.ReverseProxy` does. The HTTP/2 server can
reset a stream only with `INTERNAL_ERROR`, so the upstream's code is not kept.
`TestStreamedResponseCutByUpstream` covers this.

### HTTP/2 server configuration

`serveConn` passed the live `http.Server` (`a.server`, the HTTP/1.1 side, which
is being served) as `http2.ServeConnOpts.BaseConfig`. On Go 1.27 the HTTP/2
server copies that config once per connection and runs net/http's setup on the
copy, while `http.Server.Serve` fills the same fields in at startup — two
goroutines reading and writing the same fields, which `-race` reports for any
HTTP/2 client. The patch adds `a.h2Base`, an `http.Server` that is only ever read
as a config and never served, and passes that instead.

## Limits

- Cleartext HTTP/2 (h2c) is not supported: the proxy's front end is HTTP/1.1
  unless a CONNECT tunnel negotiates `h2` through TLS. A gRPC client that needs
  h2c cannot be captured.
- A gRPC call needs an HTTP/2 upstream. The upstream protocol is the one the
  client negotiated, passed through the MITM handshake, so a gRPC server that
  only speaks HTTP/1.1 fails in the client's own ALPN check, not silently here.
- A gRPC flow cannot be replayed: `ReplayWithCookies` speaks HTTP/1.1 to the
  proxy, which a gRPC server will not answer. The replayed result does keep the
  response's trailers and protocol.

## Upstream certificate verification

Intercepted upstream certificates are verified by default. `Options.SslInsecure`
still skips verification for every address when a caller asks for it, but the
desktop capture leaves it off. `Options.AllowUntrustedUpstream(address)` is the
per-host exception: it is consulted only when verification would otherwise
happen and the CONNECT did not ask for it, so it can never weaken an explicit
`HeaderVerifyUpstream` request. The verification result is recorded on the
connection log as `certificate verified`, `certificate verification allowed for
this host`, or `certificate verification skipped by proxy`.

`HeaderVerifyUpstream` (`X-Vscroxy-Verify-TLS: 1`) on a CONNECT makes an
insecure proxy verify for that connection. `entry.handleConnect` records it on
the `ConnContext` and removes the header before the flow is created, so it is
neither captured nor forwarded.

An authored request's TLS choices arrive on the same CONNECT.
`HeaderTLSVersions` (`X-Vscroxy-TLS-Versions`) lists the enabled protocol
versions as decimal wire IDs, and `HeaderTLSCipherSuites`
(`X-Vscroxy-TLS-Cipher-Suites`) lists TLS 1.0–1.2 cipher-suite IDs.
`attacker.serverTlsHandshake` narrows the upstream `tls.Config` to them; a
disabled version inside the min/max range is rejected by `VerifyConnection`
after the handshake and before any HTTP request. TLS 1.3 cipher suites remain
Go's fixed set. Both headers are removed on CONNECT like the verification
signal.

`HeaderStrictHTTP` (`X-Vscroxy-Strict-HTTP: 1`) asks for a strict response
header parse. The flag is refreshed from each request's mark and removed before
the flow is captured or forwarded, so a plain-HTTP keep-alive connection never
carries a previous request's strictness into the next one. When the upstream
response arrives, `Responseheaders` checks every header name and value and
replaces an invalid response with a 502 and the proxy's error token, so the
replay client reports the reason instead of publishing a malformed exchange.
The same header works on a plain HTTP replay request, where the addon removes
it before rules or the origin see it.

An IP target sends no SNI. `attacker.serverTlsHandshake` verifies against the
CONNECT host when `ClientHelloInfo.ServerName` is empty, so a certificate's IP
SAN is checked instead of failing with "either ServerName or
InsecureSkipVerify must be specified".

A Map Remote rule or script can rewrite an intercepted request to another host.
That path has no pre-dialed socket, so `attacker.attack` builds a separate
transport with `attacker.upstreamClient` for the rewritten host. It always
disables keep-alives because it is built per request, and it verifies unless
`SslInsecure` or an allow-untrusted rule names the rewritten host; an explicit
`VerifyUpstream` always verifies. It never uses the inspection client's insecure
pool. It passes `helper.CanonicalAddr` so a certificate or rule for
`api.example.com:443` matches a URL whose host omits the port. A failed check
reaches the client as a 502 and is recorded on the flow. If the configured
upstream is itself an `https://` proxy, this path also verifies that proxy's own
certificate, which is stricter than the inspection client's usual acceptance.
`TestRequestCertificateVerificationAfterMapRemote` reproduces the rewritten-
target check.

A plain decrypted CONNECT has already sent `200 Connection Established` and the
client hello when `httpsDialFirstAttack` starts the upstream handshake. If that
handshake fails verification, `httpsTlsDial` keeps the client connection open,
returns a leaf for the client hello's SNI or the CONNECT host, and forces
HTTP/1.1 for that failed connection because no upstream ALPN was established.
`ServeHTTP` then answers the request with a 502 whose body names the host, the
TLS error and the `Settings → HTTPS decryption → Allow untrusted upstream certificates`
exception. The flow records the same error on its connection detail and log. A
client that pins the upstream certificate, or rejects our leaf, still fails the
client handshake; that is expected. `TestPlainDecryptedConnectShowsUpstreamCertificateError`
covers the 502 and the allow-list success.

`writeGatewayStatus` marks every gateway response with the internal
`HeaderProxyError` header, whose value is a random token generated once per
proxy. `ReplayWithPolicy` and `ReplaySession.RoundTrip` accept only that exact
token and turn the response back into an error carrying the body's reason, so
an authored send stays a network error instead of looking like an origin's 502.
Incoming `HeaderProxyError` values from origins are removed before forwarding,
and `publishFlow` removes the marker before publishing the capture.
`TestReplayIgnoresAnOriginProxyErrorHeader` covers a spoofed origin header, and
`TestReplaySessionTurnsProxyGenerated502IntoError` covers the load-session
transport.

`internal/capture.ReplayWithPolicy` sends the header for an authored request
whose TLS setting verifies the certificate, and sets `InsecureSkipVerify` on the
replay client for the tunneled leg when verification is off. A reverse proxy
entry sends the same header for its HTTPS targets unless that entry explicitly
allows a self-signed certificate; `internal/capture` adds such an entry's target
to the allow-untrusted hook for its own requests, so the exception stays in the
app's reverse configuration and is never a client-supplied header.
`internal/request.TestRequestCertificateVerification` covers a self-signed
server with TLS tunneled and intercepted, verification on and off, and the
allow-untrusted exception; `TestRequestCertificateVerificationUsesTheIPAddress`
covers the IP-SAN success case.

WebSocket upstream dials now use `Proxy.upstreamTLSConfig`, so a captured WSS
handshake presents a configured client certificate and uses the configured
roots when it verifies. `Options.SslInsecure` still decides whether a captured
WSS handshake verifies its upstream by default; `handleUpgrade` reads
`ConnContext.VerifyUpstream`, so an authored HTTP CONNECT's verification header
does reach the WSS upstream dial. WSS host matching uses
`helper.CanonicalAddr`, so a `host:443` rule matches a URL without an explicit
port.

## Upstream client certificates and roots

`proxy.Options` has two hooks for intercepted upstream TLS:
`ClientCertificate(address)` returns the certificate to present to a host:port
(or nil), and `RootCAs()` returns the pool used when verification is on (nil
keeps the system pool). `attacker.serverTlsHandshake` calls both for every
decrypted upstream handshake. A configured certificate is presented even when
`SslInsecure` skips verification; an error from either hook aborts the CONNECT
instead of continuing without the certificate or roots. The connection log
records `Upstream TLS configuration failed` with the hook's error.

`attacker.httpsDial` also sets `ServerConn.Address` from
`helper.CanonicalAddr(req.URL)` when the request names a host, so lazy
interception and decrypted SOCKS connections select certificates and record
the connection log with the same canonical host:port.

`attacker.upstreamClient` builds a per-target transport for a rewritten request
(Map Remote) with the same hooks and a canonical host:port, and
`webSocketHandler.handle`/`handleUpgrade` use `Proxy.upstreamTLSConfig` for WSS.
`internal/capture` supplies the hooks from `Server.SetCertificates`;
`Server.ReplayWithPolicy` also uses the same settings for the client leg, so a
tunneled send and an intercepted send agree. The replay client builds its TLS
configuration per request, so a redirect presents the redirect target's
certificate rather than the first host's. Blind tunnels (`shouldIntercept`
false) are unchanged: the client owns their TLS and the proxy cannot inject a
certificate.

Real-socket coverage lives in `internal/capture/certificates_test.go` (HTTP,
custom roots, reverse proxy and WSS) and `internal/request/certificates_test.go`
(tunneled and intercepted sends, PEM/PKCS#12, wrong passphrase, host mismatch,
verification off).

## Configured server certificates (`proxy.go`, `attacker.go`, `connection.go`)

`Options.ServerCertificate(address)` returns a chain to present to an
intercepted client for a canonical host:port. Both eager and lazy client
handshakes call it from `GetConfigForClient` before falling back to
`getCA().GetCert(name)`, so an unmatched host keeps its generated leaf. A
non-nil hook error fails that handshake instead of silently using a generated
certificate; the reason is recorded on `ConnContext` as a TLS client event and
joined into the error given to `HTTPConnectError`, where the desktop's
connection detail shows the path and cause. A configured chain is also used
when the upstream handshake failed and the client is answered with a 502.

`internal/capture` supplies the hook from `certs.Settings.ServerCertificate`,
which reads the matching host's PEM or PKCS#12 files on every handshake and
checks SAN coverage and key identity. `internal/certs` rejects a mismatched
key and validates SAN at save time; host matching, IDN and sealed passphrases
are the same as for client certificates. Blind tunnels do not call the hook.

`TestConfiguredServerCertificateReachesTLSClient` and
`TestUnreadableServerCertificateFailsTheConnection` in `internal/capture`
cover an exact host, a wildcard host, an unlisted host and a vanished file
over real sockets.

## Closing the intercepted-TLS listener

`Proxy.Close` now closes the attacker's in-memory listener. Upstream left its
`Accept` waiting on a channel that `Close` ignored, so every served proxy left
one goroutine behind after shutdown. The listener has a done channel and a
once-guarded close; `accept` closes a connection offered after shutdown, and
`Accept` returns `net.ErrClosed`, which `Serve` treats as a normal end. `Serve`
tracks the `attacker.start` call in a `WaitGroup` and `Close` joins it, so
closing the listener cannot outlive the loop it woke.

`entry` tracks `net/http` connection goroutines through `Server.ConnState`:
`StateNew` counts one and `StateClosed`/`StateHijacked` release it. `Server.Close`
closes sockets but does not wait for the connection goroutine that calls
`wrapClientConn.Close`, so `entry.close` also joins that count. The attacker's
own HTTP server uses the same count, joined in `attacker.close`, because its
decrypted client connections also reach `wrapClientConn.Close`. Decrypted
HTTP/2 connections bypass the HTTP server's `Serve` and `ConnState` entirely:
`attacker.serveConn` tracks those sockets and `ServeConn` goroutines, cancels
their request contexts and closes the sockets before joining them. Their
`ServeConnOpts.Context` carries request values only; it does not stop the
connection's read loop. Hijacked connections are terminal at `StateHijacked`;
the caller still owns their lifetime through `DropConnections`. Every join
registration is guarded by a mutex and a closed flag (with a per-connection set
for `ConnState`), so an Add cannot race a Wait whose counter has reached zero.
Without the joins, shutdown could return with those goroutines still running.

## Large streamed bodies keep their Content-Length

`helper.ReaderToBuffer` returns a `MultiReader` for a body at or above
`StreamLargeBodies`, so `http.NewRequestWithContext` cannot infer a length and
would send that body chunked. The attacker now copies the downstream request's
`ContentLength` onto the upstream request when `f.Stream` is set. A large
upload therefore reaches its server with the declared length instead of
`Transfer-Encoding: chunked`; a client that actually sent a chunked body keeps
`-1`. `internal/request`'s `TestUploadBodyStreamsWithContentLength` checks both
the length and the absence of chunking through the real proxy.

## HTTP forwarding and capture

`proxy/attacker.go` forwards 103 through a guarded `Got1xxResponse` callback.
For an agreed 101 it calls `Response` for the handshake, hijacks the HTTP/1
client, and copies both directions using the buffered downstream reader and
the transport's duplex body. When one side finishes sending, `CloseWrite` passes
that on and the other direction continues, so `docker run -i` style clients still
get their output. WebSocket message handling stays separate.

Unknown-length responses stream immediately unless a response editor sets
`Flow.BufferResponse` during `Responseheaders`. The usual large-body limit,
SSE and gRPC paths still apply. `internal/helper/helper.go` returns the bytes
read before a buffering failure. The attacker passes that prefix and then the
read error through the same stream hooks, so the client sees the original
headers, partial bytes and an aborted transfer. Buffered uploads use the
post-edit size and `http.NoBody` for zero even when a pacing reader hides it.

`Request.SetDialIP` in `proxy/proxy.go` stores a host-specific override on the
request context. Only direct TCP dials use it, including the separate HTTP
transport in `attacker.go`. It cannot affect DNS for a concurrent request, the
upstream proxy's own address or TLS verification. The desktop module tests
these paths in `internal/capture/forwarding_test.go` and `capture_test.go`.

## Maintaining this patch

### Deliver a closing response before canceling downstream

An upstream `Connection: close` response closes its transport as its body ends.
Do not then close the plain HTTP client's read half: net/http treats that as
request cancellation, so a buffered response still being paced downstream is
aborted. As already intended for TLS, leave the client's lifetime to net/http
after the response has been delivered. The close-after-response flag is atomic
because the upstream transport closes on its own goroutine. The app's
`TestWithoutRecordingPreservesRulesScriptsAndThrottles` exercises a scripted
response sent through the real proxy with both directional limits enabled.

That flag is set only once the transport has returned the response. For an empty
body the transport closes its socket at the same moment, so the flag came too
late and the client's TLS connection closed before a redirect reached it.
`ConnContext` therefore counts the exchanges being answered (`beginExchange`,
`endExchange`): `wrapServerConn.Close` leaves the client open while there are any
and closes it after the last. `reply` flushes a response with a known length, so
it is on the wire by then. `TestEmptyResponseFromClosingUpstream` covers this.

For raw tunnels `transfer` forwards client EOF with `CloseWrite` when supported.
The reverse copy can drain a reply until upstream EOF or 30 seconds without
upstream data after client EOF. Otherwise a silent upstream can hold a dead
client's tunnel forever. See `TestConnectPropagatesClientEOFAndDrainsReply`.

On upgrade, compare these files to the new upstream source, reapply the changes
if still needed, and rerun `go test -race ./...` from the repository root. Remove the
`replace` and this directory once upstream preserves WS headers and capture
metadata, trailers, and streams gRPC. Do not edit the module cache.
