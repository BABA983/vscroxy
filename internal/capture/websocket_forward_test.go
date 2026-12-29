package capture

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// rawUpgrade sends a WebSocket handshake in the request-target form the test
// names and returns the connection, its reader and the response status.
func rawUpgrade(t *testing.T, proxyAddr, target, host, connection string) (net.Conn, *bufio.Reader, int) {
	t.Helper()
	conn, err := net.Dial("tcp", proxyAddr)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	_, err = fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: %s\r\n"+
		"Authorization: Bearer test-token\r\nCookie: session=one\r\nX-Test: one\r\n"+
		"Proxy-Authorization: local\r\nConnection: X-Local\r\nX-Local: private\r\n"+
		"Sec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", target, host, connection, key)
	if err != nil {
		t.Fatalf("write handshake: %v", err)
	}
	br := bufio.NewReader(conn)
	status, _ := readUpgradeResponse(t, br)
	return conn, br, status
}

func readUpgradeResponse(t *testing.T, br *bufio.Reader) (int, http.Header) {
	t.Helper()
	line, err := br.ReadString('\n')
	if err != nil {
		t.Fatalf("read upgrade status: %v", err)
	}
	var proto, status string
	var code int
	if _, err := fmt.Sscanf(strings.TrimSpace(line), "%s %d %s", &proto, &code, &status); err != nil {
		t.Fatalf("parse status line %q: %v", line, err)
	}
	header, err := textproto.NewReader(br).ReadMIMEHeader()
	if err != nil {
		t.Fatalf("read upgrade headers: %v", err)
	}
	return code, http.Header(header)
}

// writeMaskedText writes one masked client text frame, as a WebSocket client
// must.
func writeMaskedText(t *testing.T, w io.Writer, payload string) {
	t.Helper()
	body := []byte(payload)
	if len(body) >= 126 {
		t.Fatalf("test payload is too long: %d", len(body))
	}
	mask := []byte{0x11, 0x22, 0x33, 0x44}
	frame := []byte{0x81, 0x80 | byte(len(body))}
	frame = append(frame, mask...)
	for i, b := range body {
		frame = append(frame, b^mask[i%4])
	}
	if _, err := w.Write(frame); err != nil {
		t.Fatalf("write frame: %v", err)
	}
}

// readServerText reads one unmasked server text frame.
func readServerText(t *testing.T, br *bufio.Reader) string {
	t.Helper()
	var head [2]byte
	if _, err := io.ReadFull(br, head[:]); err != nil {
		t.Fatalf("read frame header: %v", err)
	}
	if head[0]&0x0f != 0x1 {
		t.Fatalf("frame opcode = %#x, want text", head[0]&0x0f)
	}
	if head[1]&0x80 != 0 {
		t.Fatal("server frame is masked")
	}
	n := int(head[1] & 0x7f)
	if n == 126 {
		var ext [2]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			t.Fatalf("read frame length: %v", err)
		}
		n = int(ext[0])<<8 | int(ext[1])
	} else if n == 127 {
		t.Fatal("test does not read 64-bit frame lengths")
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(br, body); err != nil {
		t.Fatalf("read frame body: %v", err)
	}
	return string(body)
}

// TestPlainWebSocketAbsoluteForm covers a plaintext WebSocket sent through the
// forward proxy without CONNECT, as curl (ws://) and Node ws with
// http-proxy-agent (http://) send it. The handshake must reach the server, the
// client must get its 101, one message must round-trip, and the capture must
// show the flow with both frames.
func TestPlainWebSocketAbsoluteForm(t *testing.T) {
	type handshake struct {
		target string
		header http.Header
	}
	seen := make(chan handshake, 4)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- handshake{target: r.URL.RequestURI(), header: r.Header.Clone()}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			kind, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if err := conn.WriteMessage(kind, msg); err != nil {
				return
			}
		}
	}))
	defer upstream.Close()
	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatalf("parse upstream: %v", err)
	}
	host := u.Host
	for _, scheme := range []string{"http", "ws"} {
		t.Run(scheme, func(t *testing.T) {
			s, _ := startServer(t)
			const path = "/socket?x=1"
			connection := "Upgrade"
			if scheme == "http" {
				// Connection is a token list; the upgrade is still valid.
				connection = "keep-alive, Upgrade"
			}
			conn, br, status := rawUpgrade(t, s.Addr(), scheme+"://"+host+path, host, connection)
			if status != http.StatusSwitchingProtocols {
				t.Fatalf("handshake status = %d, want 101", status)
			}
			writeMaskedText(t, conn, "hello")
			if got := readServerText(t, br); got != "hello" {
				t.Fatalf("echo = %q, want hello", got)
			}
			flow := waitFlow(t, s)
			if flow.Kind != "ws" || flow.Status != http.StatusSwitchingProtocols {
				t.Fatalf("flow = kind %q status %d, want ws/101", flow.Kind, flow.Status)
			}
			if want := "ws://" + host + path; flow.URL != want {
				t.Errorf("flow URL = %q, want %q", flow.URL, want)
			}
			out := waitFrame(t, s)
			if out.FlowID != flow.ID || out.Frame.Direction != "out" || out.Frame.Data != "hello" {
				t.Fatalf("first frame = %+v, want hello out", out)
			}
			in := waitFrame(t, s)
			if in.FlowID != flow.ID || in.Frame.Direction != "in" || in.Frame.Data != "hello" {
				t.Fatalf("second frame = %+v, want hello in", in)
			}
			var got handshake
			select {
			case got = <-seen:
			case <-time.After(2 * time.Second):
				t.Fatal("upstream did not see the handshake")
			}
			if got.target != path {
				t.Errorf("upstream saw %q, want %q", got.target, path)
			}
			if got.header.Get("Proxy-Authorization") != "" || got.header.Get("X-Local") != "" {
				t.Fatal("upstream received a connection-local WebSocket header")
			}
			if got.header.Get("Upgrade") != "websocket" || got.header.Get("Connection") != "Upgrade" {
				t.Errorf("upstream upgrade headers = %v, want a regenerated handshake", got.header)
			}
			if got.header.Get("Authorization") != "Bearer test-token" ||
				got.header.Get("Cookie") != "session=one" || got.header.Get("X-Test") != "one" {
				t.Errorf("upstream lost handshake headers: %v", got.header)
			}
			_ = conn.Close()
			waitStreamEnd(t, s, flow.ID, 2)
		})
	}
}

// TestPlainWebSocketInsideConnectTunnel covers the other shape a client may
// use for ws://: CONNECT to the plaintext port, then the handshake inside the
// tunnel. Without decryption the proxy passes it through untouched. With
// decryption enabled it recognizes the plaintext handshake and captures it.
func TestPlainWebSocketInsideConnectTunnel(t *testing.T) {
	for _, decrypt := range []bool{false, true} {
		t.Run(fmt.Sprintf("decrypt=%t", decrypt), func(t *testing.T) {
			upstream, seen := wsEchoOnceServer(t)
			u, err := url.Parse(upstream.URL)
			if err != nil {
				t.Fatalf("parse upstream: %v", err)
			}
			s, _ := startServer(t)
			if decrypt {
				s.SetSSL(SSLConfig{All: true})
			}
			conn, br := rawConnectUpgrade(t, s.Addr(), u.Host, "/tunnel")
			writeMaskedText(t, conn, "tunnel")
			if got := readServerText(t, br); got != "tunnel" {
				t.Fatalf("tunneled echo = %q, want tunnel", got)
			}
			if *seen != "/tunnel" {
				t.Errorf("upstream saw %q, want /tunnel", *seen)
			}
			if !decrypt {
				// A tunnel the proxy does not decrypt carries its bytes and
				// ends with only the CONNECT row. Nothing more to capture here.
				_ = conn.Close()
				return
			}
			flow := waitFlow(t, s)
			if flow.Kind != "ws" || flow.Status != http.StatusSwitchingProtocols {
				t.Fatalf("flow = kind %q status %d, want ws/101", flow.Kind, flow.Status)
			}
			out := waitFrame(t, s)
			if out.FlowID != flow.ID || out.Frame.Direction != "out" || out.Frame.Data != "tunnel" {
				t.Fatalf("first frame = %+v, want tunnel out", out)
			}
			in := waitFrame(t, s)
			if in.FlowID != flow.ID || in.Frame.Direction != "in" || in.Frame.Data != "tunnel" {
				t.Fatalf("second frame = %+v, want tunnel in", in)
			}
			_ = conn.Close()
			waitStreamEnd(t, s, flow.ID, 2)
		})
	}
}

// wsEchoOnceServer completes one handshake, echoes one message and hangs up,
// so a tunnel that the proxy does not decrypt can finish before the test does.
func wsEchoOnceServer(t *testing.T) (*httptest.Server, *string) {
	t.Helper()
	var seen string
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.RequestURI()
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		kind, msg, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.WriteMessage(kind, msg)
	}))
	t.Cleanup(server.Close)
	return server, &seen
}

// rawConnectUpgrade opens a CONNECT tunnel to host and sends a WebSocket
// handshake inside it. It returns the connection and a reader positioned after
// the tunnel's 200.
func rawConnectUpgrade(t *testing.T, proxyAddr, host, path string) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.Dial("tcp", proxyAddr)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", host, host); err != nil {
		t.Fatalf("write CONNECT: %v", err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatalf("read CONNECT response: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("CONNECT status = %d, want 200", resp.StatusCode)
	}
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	if _, err := fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
		"Sec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", path, host, key); err != nil {
		t.Fatalf("write handshake: %v", err)
	}
	status, _ := readUpgradeResponse(t, br)
	if status != http.StatusSwitchingProtocols {
		t.Fatalf("tunneled handshake status = %d, want 101", status)
	}
	return conn, br
}
