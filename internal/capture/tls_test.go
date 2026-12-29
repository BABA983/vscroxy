package capture

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestEditorTLSLegs(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(5), NotBefore: time.Unix(1, 0), NotAfter: time.Unix(3600, 0), DNSNames: []string{"expired.test"}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	origin := httptest.NewUnstartedServer(http.NotFoundHandler())
	defer origin.Close()
	origin.EnableHTTP2 = true
	origin.TLS = &tls.Config{MaxVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	origin.StartTLS()
	s, _ := startServer(t)
	for _, intercept := range []bool{false, true} {
		s.SetSSL(SSLConfig{All: intercept, AllowUntrusted: []string{"127.0.0.1"}})
		r, err := s.ReplayWithPolicy(t.Context(), Flow{Method: "GET", URL: origin.URL}, nil, TransferPolicy{HTTPVersion: "2"})
		if err != nil {
			t.Fatal(err)
		}
		e := r.Conn.Security
		if e == nil {
			t.Fatal("missing editor evidence")
		}
		leg := e.Direct
		if intercept {
			if leg != nil || e.Client == nil || e.Client.Version != "TLS 1.3" || e.Client.ALPN != "h2" {
				t.Fatalf("client: %+v", e.Client)
			}
			leg = e.Server
		} else if e.Client != nil || e.Server != nil {
			t.Fatal("invented a second handshake")
		}
		if leg == nil || leg.Version != "TLS 1.2" || leg.ALPN != "h2" || !leg.Skipped || len(leg.Chain) != 1 || !leg.Chain[0].Expired || !leg.Chain[0].SelfSigned {
			t.Fatalf("origin: %+v", leg)
		}
	}
}

// A WebSocket upgrade on a kept-alive client connection dials the origin
// again, so it must not inherit the handshake of the request before it.
func TestWebSocketTLSIsItsOwn(t *testing.T) {
	var version atomic.Uint32
	version.Store(tls.VersionTLS12)
	origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil); err == nil {
			ws.Close()
		}
	}))
	defer origin.Close()
	origin.TLS = &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		return &tls.Config{MaxVersion: uint16(version.Load()), Certificates: origin.TLS.Certificates}, nil
	}}
	origin.StartTLS()
	s, _ := startServer(t)
	s.SetSSL(SSLConfig{All: true, AllowUntrusted: []string{"127.0.0.1"}})
	raw, err := net.Dial("tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetDeadline(time.Now().Add(10 * time.Second))
	host := origin.Listener.Addr().String()
	fmt.Fprintf(raw, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", host, host)
	if _, err := http.ReadResponse(bufio.NewReader(raw), &http.Request{Method: "CONNECT"}); err != nil {
		t.Fatal(err)
	}
	conn := tls.Client(raw, &tls.Config{InsecureSkipVerify: true})
	fmt.Fprintf(conn, "GET /plain HTTP/1.1\r\nHost: %s\r\n\r\n", host)
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	version.Store(tls.VersionTLS13)
	dialer := websocket.Dialer{NetDialTLSContext: func(context.Context, string, string) (net.Conn, error) { return conn, nil }}
	ws, _, err := dialer.Dial("wss://"+host+"/socket", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	for _, want := range []struct{ path, version string }{{"/plain", "TLS 1.2"}, {"/socket", "TLS 1.3"}} {
		e := waitFlowFor(t, s, want.path).Conn.Security
		if e == nil || e.Client == nil || e.Server == nil || e.Server.Version != want.version {
			t.Fatalf("%s: %+v, want the server on %s", want.path, e, want.version)
		}
	}
}

func TestSplitTunnelHello(t *testing.T) {
	// Obtain a real hello without sending it to a network peer.
	c, p := net.Pipe()
	defer c.Close()
	defer p.Close()
	go func() {
		_ = tls.Client(c, &tls.Config{ServerName: "api.example", NextProtos: []string{"h2", "http/1.1"}}).Handshake()
	}()
	header := make([]byte, 5)
	if _, err := io.ReadFull(p, header); err != nil {
		t.Fatal(err)
	}
	body := make([]byte, binary.BigEndian.Uint16(header[3:]))
	if _, err := io.ReadFull(p, body); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		peer, err := ln.Accept()
		if err == nil {
			defer peer.Close()
			_, _ = io.Copy(peer, peer)
		}
	}()
	s, _ := startServer(t)
	conn, err := net.Dial("tcp", s.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	addr := ln.Addr()
	fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n\x16", addr, addr)
	reader := bufio.NewReader(conn)
	if _, err := http.ReadResponse(reader, &http.Request{Method: "CONNECT"}); err != nil {
		t.Fatal(err)
	}
	f := waitFlow(t, s)
	// Wait for each echo before sending more. No peek may block even one byte.
	for i, chunk := range [][]byte{header[:1], header[1:], body[:3], body[3:]} {
		if i > 0 {
			if _, err := conn.Write(chunk); err != nil {
				t.Fatal(err)
			}
		}
		echo := make([]byte, len(chunk))
		if _, err := io.ReadFull(reader, echo); err != nil || !bytes.Equal(echo, chunk) {
			t.Fatalf("chunk %d changed or blocked: %v", i, err)
		}
	}
	if h := f.Conn.Tunnel.Hello(); h == nil || h.Name != "api.example" || h.Protocols != "h2, http/1.1" {
		t.Fatalf("hello: %+v", h)
	}
}

func TestOuterHelloAcrossRecords(t *testing.T) {
	// A synthetic outer ClientHello with a public name and the ECH extension.
	msg := append(make([]byte, 34), 0, 0, 2, 19, 1, 1, 0)
	ext := append([]byte{0, 0, 0, 10, 0, 8, 0, 0, 5}, "cover"...)
	ext = append(ext, 0xfe, 0x0d, 0, 1, 0)
	msg = append(msg, 0, byte(len(ext)))
	msg = append(msg, ext...)
	var tunnel Tunnel
	updates := 0
	read := tunnel.observer(func() { updates++ })
	read([]byte{22, 3, 3, 0, 4, 1, 0, 0, byte(len(msg))})
	read(append([]byte{22, 3, 3, 0, byte(len(msg))}, msg...))
	if h := tunnel.Hello(); h == nil || !h.ECH || h.Name != "cover" || updates != 1 {
		t.Fatalf("outer hello: %+v", h)
	}
}
