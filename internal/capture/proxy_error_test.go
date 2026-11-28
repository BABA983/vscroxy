package capture

import (
	"context"
	"errors"
	"net"
	"testing"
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
