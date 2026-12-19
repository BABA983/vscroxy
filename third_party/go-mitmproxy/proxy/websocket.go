package proxy

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/lqqyt2423/go-mitmproxy/internal/helper"
	log "github.com/sirupsen/logrus"
)

var wsHandshakeHeaders = map[string]struct{}{
	"Upgrade":                  {},
	"Connection":               {},
	"Sec-Websocket-Key":        {},
	"Sec-Websocket-Version":    {},
	"Sec-Websocket-Extensions": {},
	"Sec-Websocket-Protocol":   {},
}

// isWebSocketUpgrade reports whether a request asks to switch to WebSocket.
// Connection and Upgrade are token lists, not single values: a client may send
// "Connection: keep-alive, Upgrade".
func isWebSocketUpgrade(req *http.Request) bool {
	return req.Method == http.MethodGet &&
		headerHasToken(req.Header, "Connection", "upgrade") &&
		headerHasToken(req.Header, "Upgrade", "websocket")
}

func headerHasToken(header http.Header, name, token string) bool {
	for _, value := range header.Values(name) {
		for part := range strings.SplitSeq(value, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

func cloneHeaderWithoutWSHandshake(h http.Header) http.Header {
	out := make(http.Header, len(h))
	for k, vals := range h {
		if _, skip := wsHandshakeHeaders[http.CanonicalHeaderKey(k)]; skip {
			continue
		}
		cloned := make([]string, len(vals))
		copy(cloned, vals)
		out[k] = cloned
	}
	return out
}

type webSocketHandler struct {
	proxy *Proxy
}

func newWebSocketHandler(proxy *Proxy) *webSocketHandler {
	return &webSocketHandler{proxy: proxy}
}

// connResponseWriter 自定义 ResponseWriter，包装 net.Conn
// 用于让 websocket.Upgrader 能够升级连接
type connResponseWriter struct {
	conn        net.Conn
	header      http.Header
	statusCode  int
	wroteHeader bool
}

func newConnResponseWriter(conn net.Conn) *connResponseWriter {
	return &connResponseWriter{
		conn:   conn,
		header: make(http.Header),
	}
}

func (w *connResponseWriter) Header() http.Header {
	return w.header
}

func (w *connResponseWriter) Write(data []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.conn.Write(data)
}

func (w *connResponseWriter) WriteHeader(statusCode int) {
	w.wroteHeader = true
	w.statusCode = statusCode
}

// Hijack 劫持连接，返回底层的 net.Conn 和 bufio.ReadWriter
// websocket.Upgrader.Upgrade() 需要调用这个方法
func (w *connResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	buf := bufio.NewReadWriter(bufio.NewReader(w.conn), bufio.NewWriter(w.conn))
	return w.conn, buf, nil
}

// handle 处理 WebSocket 连接
// serverConn: 与服务器的连接（已经建立 TCP 连接）, or nil to dial the server
// the handshake goes to once addons have seen it.
// clientConn: 与客户端的连接（已经完成 CONNECT，客户端发送了 WebSocket 握手请求）
func (h *webSocketHandler) handle(serverConn, clientConn net.Conn, f *Flow) error {
	// 步骤 1: 读取客户端握手请求
	buf := bufio.NewReader(clientConn)
	clientReq, err := http.ReadRequest(buf)
	if err != nil {
		log.Errorf("Failed to read client handshake: %v", err)
		return err
	}

	// Keep the actual upgrade request, not the CONNECT envelope, for addons.
	wsURL := *clientReq.URL
	wsURL.Scheme, wsURL.Host = "ws", clientReq.Host
	clientReq.URL = &wsURL
	f.Request = newRequest(clientReq)
	// The CONNECT envelope's own 200 response is not this handshake's: clear
	// it before addons see the upgrade, so a response they set is the only
	// one written instead of dialing and upgrading.
	f.Response = nil
	// Addons may point the WebSocket elsewhere, as for a decrypted one, or
	// answer the handshake themselves: a Block rule's response is written to
	// the client instead of dialing and upgrading.
	for _, addon := range h.proxy.Addons {
		addon.Requestheaders(f)
	}
	if f.Response != nil {
		return writeHandshakeResponse(clientConn, f.Response)
	}
	target := f.Request.URL
	if serverConn == nil || target.Host != clientReq.Host || target.Scheme != "ws" {
		dialReq := clientReq.WithContext(context.WithValue(clientReq.Context(), connContextKey, f.ConnContext))
		conn, err := h.proxy.getUpstreamConn(dialReq.Context(), webSocketDialRequest(dialReq, target))
		if err != nil {
			return err
		}
		// Closing the wrapper would end the client's tunnel too: replace
		// only the socket it wraps.
		if w, ok := serverConn.(*wrapServerConn); ok {
			if err := w.replaceSocket(conn); err != nil {
				return err
			}
		} else {
			if serverConn != nil {
				serverConn.Close()
			}
			serverConn = conn
		}
	}

	log.Debugf("Client WebSocket handshake: %s", clientReq.Method)

	// 步骤 2: 使用 Dialer 连接到服务器
	dialer := &websocket.Dialer{
		NetDial: func(network, addr string) (net.Conn, error) {
			return serverConn, nil
		},
		Subprotocols:     websocket.Subprotocols(clientReq),
		HandshakeTimeout: 0,
	}
	if target.Scheme == "wss" {
		verify := h.proxy.verifiesUpstream(helper.CanonicalAddr(target), f.ConnContext.VerifyUpstream)
		tlsConfig, configErr := h.proxy.upstreamTLSConfig(helper.CanonicalAddr(target), verify)
		if configErr != nil {
			return configErr
		}
		dialer.TLSClientConfig = tlsConfig
	}

	serverURL := target.String()
	log.Debug("Connecting to server")

	// Regenerate protocol headers, preserving auth, cookies and custom headers.
	serverWS, _, err := dialer.Dial(serverURL, cloneHeaderWithoutWSHandshake(f.Request.Header))
	if err != nil {
		log.Errorf("Failed to dial server: %v", err)
		return err
	}
	defer serverWS.Close()
	if selected := serverWS.Subprotocol(); selected != "" && !slices.Contains(dialer.Subprotocols, selected) {
		return fmt.Errorf("upstream selected an unoffered WebSocket subprotocol")
	}

	log.Debugf("Server WebSocket connected, subprotocol: %s", serverWS.Subprotocol())

	// 步骤 3: 使用 Upgrader 升级客户端连接
	respWriter := newConnResponseWriter(clientConn)

	upgrader := &websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 1024,
		Subprotocols:    []string{serverWS.Subprotocol()},
		CheckOrigin: func(r *http.Request) bool {
			return true // 代理模式下总是允许
		},
	}

	clientWS, err := upgrader.Upgrade(respWriter, clientReq, nil)
	if err != nil {
		log.Errorf("Failed to upgrade client connection: %v", err)
		return err
	}
	defer clientWS.Close()

	log.Debugf("Client WebSocket upgraded successfully")

	wsData := newWebSocketData()
	f.WebSocket = wsData

	for _, addon := range h.proxy.Addons {
		addon.WebSocketStart(f)
	}

	// 步骤 4: 双向转发消息
	return h.forwardMessages(clientWS, serverWS, f)
}

// forwardMessages 双向转发 WebSocket 消息
func (h *webSocketHandler) forwardMessages(clientWS, serverWS *websocket.Conn, f *Flow) error {
	defer func() {
		for _, addon := range h.proxy.Addons {
			addon.WebSocketEnd(f)
		}
	}()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errChan := make(chan error, 5)
	fail := func(err error) {
		select {
		case errChan <- err:
		default:
		}
		cancel()
	}
	var readers, writers sync.WaitGroup
	// A script's pm.websocket.send goes to the server, whichever direction's
	// message it runs on, so both processors may write to serverWS: serialize
	// them, as gorilla allows only one writer per connection.
	var serverMu sync.Mutex
	writeServer := func(kind int, data []byte) error {
		serverMu.Lock()
		defer serverMu.Unlock()
		return serverWS.WriteMessage(kind, data)
	}
	// Local shutdown must release hooks even if both directions are paused.
	readers.Go(func() {
		select {
		case <-f.ConnContext.ClientConn.Conn.(*wrapClientConn).closeChan:
			fail(net.ErrClosed)
		case <-ctx.Done():
		}
	})
	forward := func(src, dst *websocket.Conn, fromClient bool) {
		observe := func(kind string, value int) {
			for _, addon := range h.proxy.Addons {
				addon.StreamControl(f, kind, value)
			}
		}
		ping, pong, closeFrame := src.PingHandler(), src.PongHandler(), src.CloseHandler()
		src.SetPingHandler(func(data string) error {
			observe("ping", 1)
			return ping(data)
		})
		src.SetPongHandler(func(data string) error {
			observe("pong", 1)
			return pong(data)
		})
		src.SetCloseHandler(func(code int, reason string) error {
			if code != websocket.CloseNoStatusReceived {
				if fromClient {
					observe("client-close", code)
				} else {
					observe("server-close", code)
				}
			}
			return closeFrame(code, reason)
		})
		messages := make(chan *WebSocketMessage)
		// One bounded lookahead keeps reading control/close frames while a
		// message hook waits. A busy sender then gets normal TCP backpressure.
		readers.Go(func() {
			defer close(messages)
			for {
				kind, data, err := src.ReadMessage()
				if err != nil {
					fail(err)
					return
				}
				select {
				case messages <- newWebSocketMessage(kind, data, fromClient):
				case <-ctx.Done():
					return
				}
			}
		})
		writers.Go(func() {
			for {
				select {
				case <-ctx.Done():
					return
				case m, ok := <-messages:
					if !ok {
						return
					}
					for _, addon := range h.proxy.Addons {
						addon.WebSocketMessage(ctx, f, m)
					}
					f.WebSocket.addMessage(m)
					if !m.Drop {
						write := dst.WriteMessage
						if fromClient {
							write = writeServer
						}
						if err := write(m.Type, m.Content); err != nil {
							fail(err)
							return
						}
					}
					for _, extra := range m.Send {
						if err := writeServer(extra.Type, extra.Content); err != nil {
							fail(err)
							return
						}
						f.WebSocket.addMessage(extra)
					}
					if m.Close != nil {
						// A script asked to end the connection: tell both peers why,
						// then stop forwarding. The cleanup below closes the sockets.
						deadline := time.Now().Add(time.Second)
						frame := websocket.FormatCloseMessage(m.Close.Code, m.Close.Reason)
						clientWS.WriteControl(websocket.CloseMessage, frame, deadline)
						serverWS.WriteControl(websocket.CloseMessage, frame, deadline)
						fail(fmt.Errorf("closed by script: %d %s", m.Close.Code, m.Close.Reason))
						return
					}
				}
			}
		})
	}
	forward(clientWS, serverWS, true)
	forward(serverWS, clientWS, false)
	<-ctx.Done()
	// Let an already received last message finish, but bound a blocked write.
	// A socket deadline is insufficient: gorilla resets it inside WriteMessage.
	// Close is safe concurrently with readers/writers and cannot be reset.
	forceClose := time.AfterFunc(time.Second, func() {
		clientWS.Close()
		serverWS.Close()
	})
	writers.Wait()
	forceClose.Stop()
	deadline := time.Now().Add(time.Second)
	for _, c := range []*websocket.Conn{clientWS, serverWS} {
		c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), deadline)
		c.Close()
	}
	readers.Wait()
	err := <-errChan
	if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
		return nil
	}
	return err
}

// webSocketDialRequest is req pointed at a WebSocket's target, as an http(s)
// request, for getUpstreamConn.
func webSocketDialRequest(req *http.Request, target *url.URL) *http.Request {
	u := *target
	u.Scheme = map[string]string{"ws": "http", "wss": "https"}[target.Scheme]
	dial := req.Clone(req.Context())
	dial.URL, dial.Host = &u, u.Host
	return dial
}

// writeHandshakeResponse writes a response an addon gave a WebSocket handshake
// in place of an upgrade, then leaves the client's connection for it to read.
func writeHandshakeResponse(w io.Writer, resp *Response) error {
	header := resp.Header.Clone()
	if header == nil {
		header = make(http.Header)
	}
	if header.Get("Content-Length") == "" && header.Get("Transfer-Encoding") == "" {
		header.Set("Content-Length", strconv.Itoa(len(resp.Body)))
	}
	header.Set("Connection", "close")
	var b []byte
	b = fmt.Appendf(b, "HTTP/1.1 %d %s\r\n", resp.StatusCode, http.StatusText(resp.StatusCode))
	var headerText []byte
	for name, values := range header {
		for _, value := range values {
			headerText = fmt.Appendf(headerText, "%s: %s\r\n", name, value)
		}
	}
	b = append(b, headerText...)
	b = append(b, "\r\n"...)
	b = append(b, resp.Body...)
	_, err := w.Write(b)
	return err
}

// handleUpgrade proxies a proxied WebSocket whose handshake f holds, to the
// URL f.Request.URL says, which addons may have changed. It serves both a
// decrypted wss:// upgrade from the attacker's HTTP server and a plain ws://
// upgrade received in absolute form by the forward proxy.
func (h *webSocketHandler) handleUpgrade(res http.ResponseWriter, req *http.Request, f *Flow) error {
	defer f.finish()
	target := f.Request.URL
	serverURL := target.String()
	log.Debug("Connecting to WebSocket server")

	connCtx := req.Context().Value(connContextKey).(*ConnContext)

	// A forward-proxy connection can carry an earlier request whose upstream is
	// still pinned, and an intercepted TLS upgrade already has the pre-dialed
	// upstream that its certificate check used. The WebSocket dials its own
	// connection; retire the old one so this connection owns only that socket.
	if old := connCtx.ServerConnection(); old != nil {
		old.retire()
		connCtx.setServerConn(nil)
	}

	// 步骤 1: 获取上游连接
	plainConn, err := h.proxy.getUpstreamConn(req.Context(), webSocketDialRequest(req, target))
	if err != nil {
		log.Errorf("Failed to get upstream connection: %v", err)
		writeGatewayError(res, f, err)
		return err
	}

	// 步骤 2: 创建并初始化 ServerConn
	serverConn := newServerConn()
	serverConn.Address = helper.CanonicalAddr(target)
	serverConn.Conn = &wrapServerConn{
		Conn:    plainConn,
		proxy:   h.proxy,
		connCtx: connCtx,
	}
	connCtx.setServerConn(serverConn)

	// 步骤 3: 调用 addon 的 ServerConnected 回调
	for _, addon := range connCtx.proxy.Addons {
		addon.ServerConnected(connCtx)
	}

	// 步骤 4: 创建 Dialer，使用自定义 NetDial
	dialer := &websocket.Dialer{
		NetDial: func(network, addr string) (net.Conn, error) {
			return serverConn.Conn, nil
		},
		Subprotocols: websocket.Subprotocols(req),
	}
	if target.Scheme == "wss" {
		verify := h.proxy.verifiesUpstream(helper.CanonicalAddr(target), connCtx.VerifyUpstream)
		tlsConfig, err := h.proxy.upstreamTLSConfig(helper.CanonicalAddr(target), verify)
		if err != nil {
			writeGatewayError(res, f, err)
			return err
		}
		dialer.TLSClientConfig = tlsConfig
	}

	upstreamHeader := cloneHeaderWithoutWSHandshake(f.Request.Header)
	serverWS, _, err := dialer.Dial(serverURL, upstreamHeader)
	if err != nil {
		log.Errorf("Failed to dial WebSocket server: %v", err)
		writeGatewayError(res, f, err)
		return err
	}
	defer serverWS.Close()
	if selected := serverWS.Subprotocol(); selected != "" && !slices.Contains(dialer.Subprotocols, selected) {
		return fmt.Errorf("upstream selected an unoffered WebSocket subprotocol")
	}

	upgrader := &websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 1024,
		Subprotocols:    []string{serverWS.Subprotocol()},
		CheckOrigin: func(r *http.Request) bool {
			return true // 代理模式下总是允许
		},
	}

	clientWS, err := upgrader.Upgrade(res, req, nil)
	if err != nil {
		log.Errorf("Failed to upgrade client connection: %v", err)
		return err
	}
	defer clientWS.Close()

	log.Debugf("Client WebSocket upgraded successfully")

	f.WebSocket = newWebSocketData()

	for _, addon := range h.proxy.Addons {
		addon.WebSocketStart(f)
	}

	// 双向转发消息
	return h.forwardMessages(clientWS, serverWS, f)
}
