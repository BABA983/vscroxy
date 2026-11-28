package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"syscall"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/testcert"
)

// TestClassifySendError feeds the classifier the typed errors a send can
// return, then the sentences the capture proxy produces where its typed error
// cannot cross the proxy boundary.
func TestClassifySendError(t *testing.T) {
	ca := testcert.NewCA(t)
	_, _, pair := ca.Issue(t, "api.example.com", []string{"api.example.com"}, nil, false)
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	refused := &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 1},
		Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	cases := []struct {
		name string
		err  error
		want sendErrorKind
	}{
		{"unknown authority", &url.Error{Op: "Get", URL: "https://api.example.com/",
			Err: &tls.CertificateVerificationError{UnverifiedCertificates: []*x509.Certificate{leaf},
				Err: x509.UnknownAuthorityError{Cert: leaf}}}, sendErrorTLSUnknownAuthority},
		{"hostname", &tls.CertificateVerificationError{Err: x509.HostnameError{Certificate: leaf, Host: "other.example.com"}}, sendErrorTLSHostname},
		{"expired", &tls.CertificateVerificationError{Err: x509.CertificateInvalidError{Cert: leaf, Reason: x509.Expired}}, sendErrorTLSExpired},
		{"untyped tls", &tls.CertificateVerificationError{Err: errors.New("tls: peer is not who it claims")}, sendErrorTLS},
		{"dns", &url.Error{Op: "Get", URL: "https://nope.example/", Err: &net.DNSError{Err: "no such host", Name: "nope.example", IsNotFound: true}}, sendErrorDNS},
		{"refused", &url.Error{Op: "Get", URL: "http://127.0.0.1:1/", Err: refused}, sendErrorRefused},
		{"deadline", fmt.Errorf("no response within 30s: %w", context.DeadlineExceeded), sendErrorTimeout},
		{"other", errors.New("boom"), sendErrorOther},
		{"proxy certificate", errors.New("upstream certificate for api.example.com: x509: certificate signed by unknown authority"), sendErrorTLSUnknownAuthority},
		{"proxy expired", errors.New("upstream certificate for api.example.com: x509: certificate has expired or is not yet valid: current time is after it"), sendErrorTLSExpired},
		{"proxy hostname", errors.New("upstream certificate for api.example.com: x509: certificate is valid for other.example.com, not api.example.com"), sendErrorTLSHostname},
		{"proxy dns", errors.New("upstream request for nope.example failed: dial tcp: lookup nope.example: no such host"), sendErrorDNS},
		{"proxy refused", errors.New("upstream request for 127.0.0.1:1 failed: dial tcp 127.0.0.1:1: connect: connection refused"), sendErrorRefused},
		{"proxy timeout", errors.New("upstream request for api.example.com failed: i/o timeout"), sendErrorTimeout},
		{"typed proxy refused", &capture.ProxyResponseError{Host: "127.0.0.1:1", Kind: capture.ProxyErrorRefused,
			Reason: "dial tcp 127.0.0.1:1: connect: connection refused"}, sendErrorRefused},
		{"typed proxy dns", &capture.ProxyResponseError{Host: "nope.example", Kind: capture.ProxyErrorDNS,
			Reason: "dial tcp: lookup nope.example: no such host"}, sendErrorDNS},
		{"typed proxy timeout", &capture.ProxyResponseError{Host: "api.example.com", Kind: capture.ProxyErrorTimeout,
			Reason: "i/o timeout"}, sendErrorTimeout},
		{"typed proxy certificate", &capture.ProxyResponseError{Host: "api.example.com", Kind: capture.ProxyErrorTLS,
			Certificate: true, Reason: "x509: certificate signed by unknown authority"}, sendErrorTLSUnknownAuthority},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifySendError(tc.err); got != tc.want {
				t.Errorf("classifySendError(%v) = %d, want %d", tc.err, got, tc.want)
			}
		})
	}
}

func TestSendFailureNamesTheHostToAllow(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		sentURL string
		want    string
	}{
		{"proxy certificate", errors.New("upstream certificate for API.Example.com: x509: certificate signed by unknown authority"), "", "api.example.com"},
		{"proxy address", errors.New("upstream request for 127.0.0.1:8443 failed: connection refused"), "", "127.0.0.1"},
		{"typed proxy host", &capture.ProxyResponseError{Host: "API.Example.com:8443", Kind: capture.ProxyErrorRefused}, "", "api.example.com"},
		{"dns name", &net.DNSError{Err: "no such host", Name: "nope.example"}, "", "nope.example"},
		{"dial address", &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8443}, Err: errors.New("boom")}, "", "127.0.0.1"},
		{"draft url", errors.New("Bad Gateway"), "https://[::1]:8443/api", "::1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newSendFailure(tc.err, tc.sentURL)
			if f == nil || f.host != tc.want {
				t.Fatalf("failure = %+v, want host %q", f, tc.want)
			}
		})
	}
}
