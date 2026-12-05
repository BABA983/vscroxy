package capture

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/lqqyt2423/go-mitmproxy/proxy"
)

// ProxyErrorKind is why the capture proxy could not exchange a request with
// its upstream, when the proxy still had the typed cause.
type ProxyErrorKind int

const (
	ProxyErrorOther ProxyErrorKind = iota
	ProxyErrorDNS
	ProxyErrorRefused
	ProxyErrorTimeout
	ProxyErrorTLS
)

// ProxyResponseError is a gateway failure the capture proxy generated for a
// send. A tunneled send only sees the proxy's status line, so the proxy keeps
// its own error and this carries the host and cause to the sender.
type ProxyResponseError struct {
	Host   string
	Kind   ProxyErrorKind
	Reason string
	// Certificate marks a failed upstream certificate check; Reason then
	// names only the certificate's cause.
	Certificate bool
	// cause is the proxy's own error, when it had one. Unwrap keeps its
	// identity, so a canceled or timed-out exchange stays recognizable.
	cause error
}

func (e *ProxyResponseError) Error() string {
	if e.Certificate {
		return fmt.Sprintf("upstream certificate for %s: %s", e.Host, e.Reason)
	}
	return fmt.Sprintf("upstream request for %s failed: %s", e.Host, e.Reason)
}

// Unwrap is the proxy's error whose reason this type carries.
func (e *ProxyResponseError) Unwrap() error { return e.cause }

// classifyProxyError reads the typed error the proxy's dial or handshake
// returned, before it is flattened into a gateway status.
func classifyProxyError(err error) ProxyErrorKind {
	if err == nil {
		return ProxyErrorOther
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return ProxyErrorTimeout
	}
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return ProxyErrorDNS
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return ProxyErrorRefused
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return ProxyErrorTLS
	}
	if _, ok := errors.AsType[x509.UnknownAuthorityError](err); ok {
		return ProxyErrorTLS
	}
	if _, ok := errors.AsType[x509.HostnameError](err); ok {
		return ProxyErrorTLS
	}
	if _, ok := errors.AsType[x509.CertificateInvalidError](err); ok {
		return ProxyErrorTLS
	}
	if networkErr, ok := errors.AsType[net.Error](err); ok && networkErr.Timeout() {
		return ProxyErrorTimeout
	}
	return ProxyErrorOther
}

// proxyFailure is the last upstream failure the proxy reported for one host.
type proxyFailure struct {
	err error
	at  time.Time
}

// proxyFailureWindow bounds how old a recorded failure may be; a tunneled send
// asks immediately after its CONNECT fails.
const proxyFailureWindow = 30 * time.Second

// noteProxyFailure keeps the proxy's typed error for the host whose exchange
// failed, so a send that only sees the gateway status can report its cause.
func (s *Server) noteProxyFailure(f *proxy.Flow, err error) {
	if err == nil || f == nil || f.Request == nil {
		return
	}
	if contextStopped(err) {
		// The client stopped this exchange. That is not a reason an upstream
		// failed, and it must not become another send's cause for this host.
		return
	}
	host := flowRequestHost(f.Request)
	if host == "" {
		return
	}
	now := time.Now()
	s.proxyFailureMu.Lock()
	defer s.proxyFailureMu.Unlock()
	if s.proxyFailures == nil {
		s.proxyFailures = make(map[string]proxyFailure)
	}
	for key, failure := range s.proxyFailures {
		if now.Sub(failure.at) > proxyFailureWindow {
			delete(s.proxyFailures, key)
		}
	}
	s.proxyFailures[host] = proxyFailure{err: err, at: now}
}

// proxyFailureSince is the last typed failure for host recorded after since.
func (s *Server) proxyFailureSince(host string, since time.Time) (error, bool) {
	s.proxyFailureMu.Lock()
	defer s.proxyFailureMu.Unlock()
	failure, ok := s.proxyFailures[cleanProxyHost(host)]
	if !ok || failure.at.Before(since) || time.Since(failure.at) > proxyFailureWindow {
		return nil, false
	}
	return failure.err, true
}

// proxyResponseErrorFrom is the structured failure for an upstream error the
// proxy kept.
func proxyResponseErrorFrom(host string, err error) *ProxyResponseError {
	reason := err.Error()
	certificate := classifyProxyError(err) == ProxyErrorTLS
	if rest, ok := strings.CutPrefix(reason, "TLS upstream failed for "); ok {
		if _, detail, found := strings.Cut(rest, ": "); found {
			reason = detail
		}
		certificate = true
	}
	return &ProxyResponseError{Host: host, Kind: classifyProxyError(err), Reason: reason, Certificate: certificate, cause: err}
}

// contextStopped reports an error that ended on a context, not at the
// upstream: a caller's cancellation or a deadline.
func contextStopped(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded)
}

// sendStopped reports a send that ended because its own deadline passed or
// its caller canceled it, rather than at the upstream.
func sendStopped(err error) bool {
	if contextStopped(err) {
		return true
	}
	networkErr, ok := errors.AsType[net.Error](err)
	return ok && networkErr.Timeout()
}

// sendEnd is err, or the send's own cancellation or deadline once it has
// ended. A response the proxy generated while the client was stopping says
// the send stopped, not why an upstream failed.
func sendEnd(ctx context.Context, err error) error {
	if stop := ctx.Err(); stop != nil {
		return stop
	}
	return err
}

// replayFailure is what a send reports for an exchange without a usable
// response. Its own end wins over a proxy failure recorded while it stopped;
// otherwise the proxy's typed cause replaces its bare gateway status. A proxy
// failure that is itself a context cancellation is the send ending, not an
// upstream result.
func (s *Server) replayFailure(ctx context.Context, host string, since time.Time, clientErr error) error {
	if stop := ctx.Err(); stop != nil {
		return stop
	}
	if clientErr != nil && sendStopped(clientErr) {
		return clientErr
	}
	failure, ok := s.proxyFailureSince(host, since)
	if !ok {
		return clientErr
	}
	if stop := ctx.Err(); stop != nil {
		return stop
	}
	if contextStopped(failure) {
		return failure
	}
	return proxyResponseErrorFrom(host, failure)
}

// flowRequestHost is the bare hostname a proxy flow targets.
func flowRequestHost(req *proxy.Request) string {
	host := ""
	if raw := req.Raw(); raw != nil {
		host = raw.Host
	}
	if host == "" && req.URL != nil {
		host = req.URL.Host
	}
	return cleanProxyHost(host)
}

// cleanProxyHost is lowercase, without a port, brackets or a trailing dot.
func cleanProxyHost(host string) string {
	host = strings.TrimSpace(host)
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	}
	return strings.ToLower(strings.Trim(strings.TrimSuffix(host, "."), "[]"))
}
