package capture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/lqqyt2423/go-mitmproxy/proxy"
)

// An authored send behind the proxy sees a gateway status, not the upstream's
// own error. The proxy's typed cause must cross that boundary for both a plain
// and a tunneled send, so the editor can say refused or DNS.
func TestReplayReportsTheProxysTypedUpstreamFailure(t *testing.T) {
	previous := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, &net.DNSError{Name: "failure.test", Err: "fixture name not found", IsNotFound: true}
	}}
	t.Cleanup(func() { net.DefaultResolver = previous })
	s, _ := startServer(t)
	defer s.Close()
	cases := []struct {
		url  string
		kind ProxyErrorKind
		host string
	}{
		{"http://127.0.0.1:1/x", ProxyErrorRefused, "127.0.0.1"},
		{"https://127.0.0.1:1/x", ProxyErrorRefused, "127.0.0.1"},
		{"http://failure.test/x", ProxyErrorDNS, "failure.test"},
		{"https://failure.test/x", ProxyErrorDNS, "failure.test"},
	}
	for _, tc := range cases {
		_, err := s.ReplayWithPolicy(t.Context(), Flow{Method: "GET", URL: tc.url}, nil, TransferPolicy{})
		var proxyErr *ProxyResponseError
		if !errors.As(err, &proxyErr) {
			t.Errorf("%s: error = %T %v, want the proxy's typed failure", tc.url, err, err)
			continue
		}
		if proxyErr.Kind != tc.kind || cleanProxyHost(proxyErr.Host) != tc.host || proxyErr.Reason == "" {
			t.Errorf("%s: failure = %+v, want kind %d, host %q and a reason", tc.url, proxyErr, tc.kind, tc.host)
		}
	}
}

// A send that stopped on its own context reports that stop, even when the
// proxy answered the canceled exchange with a gateway response. The proxy may
// record the exchange's cancellation as its own failure, so neither a recorded
// cancellation nor a gateway status may hide context.Canceled/DeadlineExceeded
// from a load run or a caller.
func TestReplayFailureReportsTheSendsOwnEnd(t *testing.T) {
	since := time.Now().Add(-time.Second)
	at := time.Now()
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	live := &Server{proxyFailures: map[string]proxyFailure{
		"api.example.com": {err: refused, at: at},
	}}

	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := live.replayFailure(canceledCtx, "api.example.com:443", since, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled send = %T %v, want context.Canceled", err, err)
	}
	deadlineCtx, stop := context.WithDeadline(t.Context(), time.Now().Add(-time.Millisecond))
	defer stop()
	if err := live.replayFailure(deadlineCtx, "api.example.com:443", since, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("deadline send = %T %v, want context.DeadlineExceeded", err, err)
	}
	// Go's transport reports the context's custom cause, as a load duration
	// does, so the raw client error does not wrap context.DeadlineExceeded.
	stopped := &url.Error{Op: "Get", URL: "http://api.example.com", Err: errors.New("load duration reached")}
	if err := live.replayFailure(deadlineCtx, "api.example.com:443", since, stopped); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("custom-cause deadline = %T %v, want context.DeadlineExceeded", err, err)
	}

	cancelled := fmt.Errorf("Get %q: %w", "https://api.example.com", context.Canceled)
	proxyCancelled := &Server{proxyFailures: map[string]proxyFailure{
		"api.example.com": {err: cancelled, at: at},
	}}
	if err := proxyCancelled.replayFailure(t.Context(), "api.example.com", since, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("proxy-recorded cancellation = %T %v, want context.Canceled", err, err)
	}

	// A live send still reports the proxy's typed cause, and the wrapper keeps
	// that cause's identity.
	err := live.replayFailure(t.Context(), "api.example.com:443", since, nil)
	var proxyErr *ProxyResponseError
	if !errors.As(err, &proxyErr) || proxyErr.Kind != ProxyErrorRefused {
		t.Fatalf("live send = %T %v, want the proxy's refused failure", err, err)
	}
	if !errors.Is(proxyResponseErrorFrom("api.example.com", cancelled), context.Canceled) {
		t.Error("a proxy response error does not unwrap to the proxy's cancellation")
	}

	own := errors.New("client stopped")
	if err := (&Server{}).replayFailure(t.Context(), "api.example.com", since, own); err != own {
		t.Errorf("client error = %v, want %v", err, own)
	}
}

// A canceled exchange is not an upstream failure. Recording it would let a
// later send to the same host inherit a cause that belongs to the send that
// stopped.
func TestNoteProxyFailureLeavesClientStopsUnrecorded(t *testing.T) {
	s := &Server{}
	flow := &proxy.Flow{Request: &proxy.Request{URL: &url.URL{Host: "api.example.com:443"}}}
	s.noteProxyFailure(flow, fmt.Errorf("Get %q: %w", "https://api.example.com", context.Canceled))
	if _, ok := s.proxyFailureSince("api.example.com", time.Time{}); ok {
		t.Fatal("a client stop was recorded as an upstream failure")
	}
	s.noteProxyFailure(flow, &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)})
	if _, ok := s.proxyFailureSince("api.example.com", time.Time{}); !ok {
		t.Fatal("a refused upstream was not recorded")
	}
}
