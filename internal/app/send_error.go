package app

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/url"
	"os"
	"strings"
	"syscall"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/locales"
)

// sendErrorKind is what a failed send could not get past, as the response
// pane explains it: the certificate, the name, the connection, or the clock.
type sendErrorKind int

const (
	sendErrorOther sendErrorKind = iota
	sendErrorTLSUnknownAuthority
	sendErrorTLSHostname
	sendErrorTLSExpired
	sendErrorTLS
	sendErrorDNS
	sendErrorRefused
	sendErrorTimeout
)

// sendFailure is a send's error kept for the response pane: its kind, the
// host a certificate exception would name, and the whole error for a tooltip
// or the clipboard.
type sendFailure struct {
	kind sendErrorKind
	host string
	raw  string
}

// tls reports whether allowing the host's untrusted certificate could answer
// this failure.
func (f sendFailure) tls() bool {
	switch f.kind {
	case sendErrorTLSUnknownAuthority, sendErrorTLSHostname, sendErrorTLSExpired, sendErrorTLS:
		return true
	}
	return false
}

// sentence says in plain words what went wrong, without the transport's own
// wording. The raw error stays available beside it.
func (f sendFailure) sentence() string {
	switch f.kind {
	case sendErrorTLSUnknownAuthority:
		return locales.SendErrorTLSUnknownAuthority()
	case sendErrorTLSHostname:
		return locales.SendErrorTLSHostname()
	case sendErrorTLSExpired:
		return locales.SendErrorTLSExpired()
	case sendErrorTLS:
		return locales.SendErrorTLS()
	case sendErrorDNS:
		return locales.SendErrorDNS()
	case sendErrorRefused:
		return locales.SendErrorRefused()
	case sendErrorTimeout:
		return locales.SendErrorTimeout()
	default:
		return locales.SendErrorOther()
	}
}

// newSendFailure classifies a finished send's error. sentURL is the draft's
// URL, used for the host when the error itself does not name one.
func newSendFailure(err error, sentURL string) *sendFailure {
	if err == nil {
		return nil
	}
	raw := err.Error()
	if strings.TrimSpace(raw) == "" {
		raw = locales.SendErrorOther()
	}
	return &sendFailure{kind: classifySendError(err), host: failureHost(err, sentURL), raw: raw}
}

// classifySendError reads the typed transport errors a send can produce. The
// capture proxy reports a failed upstream as a response, so its reason arrives
// as text; that path is the fallback at the end, where no typed error exists.
func classifySendError(err error) sendErrorKind {
	if err == nil {
		return sendErrorOther
	}
	if proxyErr, ok := errors.AsType[*capture.ProxyResponseError](err); ok {
		switch proxyErr.Kind {
		case capture.ProxyErrorDNS:
			return sendErrorDNS
		case capture.ProxyErrorRefused:
			return sendErrorRefused
		case capture.ProxyErrorTimeout:
			return sendErrorTimeout
		case capture.ProxyErrorTLS:
			return classifyTLSText(strings.ToLower(proxyErr.Reason))
		}
		return classifySendErrorText(proxyErr.Reason)
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return sendErrorTimeout
	}
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return sendErrorDNS
	}
	if invalid, ok := errors.AsType[x509.CertificateInvalidError](err); ok && invalid.Reason == x509.Expired {
		return sendErrorTLSExpired
	}
	if _, ok := errors.AsType[x509.HostnameError](err); ok {
		return sendErrorTLSHostname
	}
	if _, ok := errors.AsType[x509.UnknownAuthorityError](err); ok {
		return sendErrorTLSUnknownAuthority
	}
	if certErr, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		// A hostname or expiry error may be wrapped inside; the checks above
		// have already taken those. What is left is a certificate that did
		// not verify for a reason Go does not type.
		if certErr.Err != nil {
			if kind := classifySendErrorText(certErr.Err.Error()); kind != sendErrorOther {
				return kind
			}
		}
		return sendErrorTLS
	}
	if networkErr, ok := errors.AsType[net.Error](err); ok && networkErr.Timeout() {
		return sendErrorTimeout
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return sendErrorRefused
	}
	return classifySendErrorText(err.Error())
}

// classifySendErrorText is for the errors the proxy turns into a sentence:
// its own upstream failures, and a handshake reason carried in a 502 body.
func classifySendErrorText(text string) sendErrorKind {
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "upstream certificate for"),
		strings.Contains(lower, "x509:"),
		strings.Contains(lower, "tls: failed to verify certificate"),
		strings.Contains(lower, "certificate signed by unknown authority"),
		strings.Contains(lower, "certificate has expired"),
		strings.Contains(lower, "certificate is valid for"),
		strings.Contains(lower, "certificate is not valid for"):
		return classifyTLSText(lower)
	case strings.Contains(lower, "no such host"),
		strings.Contains(lower, "server misbehaving"),
		strings.Contains(lower, "lookup "):
		return sendErrorDNS
	case strings.Contains(lower, "connection refused"):
		return sendErrorRefused
	case strings.Contains(lower, "i/o timeout"),
		strings.Contains(lower, "deadline exceeded"),
		strings.Contains(lower, "no response within"),
		strings.Contains(lower, "timed out"),
		strings.Contains(lower, "timeout"):
		return sendErrorTimeout
	}
	return sendErrorOther
}

// classifyTLSText names the certificate failure when the proxy preserved only
// its reason as text.
func classifyTLSText(lower string) sendErrorKind {
	switch {
	case strings.Contains(lower, "unknown authority"),
		strings.Contains(lower, "not trusted"):
		return sendErrorTLSUnknownAuthority
	case strings.Contains(lower, "expired"):
		return sendErrorTLSExpired
	case strings.Contains(lower, "certificate is valid for"),
		strings.Contains(lower, "certificate is not valid for"),
		strings.Contains(lower, "doesn't contain any ip sans"),
		strings.Contains(lower, "not valid for"):
		return sendErrorTLSHostname
	default:
		return sendErrorTLS
	}
}

// failureHost is the host an untrusted-certificate exception would name: the
// dialed host, the proxy's named upstream, or the draft's own URL.
func failureHost(err error, sentURL string) string {
	if proxyErr, ok := errors.AsType[*capture.ProxyResponseError](err); ok && proxyErr.Host != "" {
		return cleanSendHost(proxyErr.Host)
	}
	if dnsErr, ok := errors.AsType[*net.DNSError](err); ok && dnsErr.Name != "" {
		return cleanSendHost(dnsErr.Name)
	}
	if opErr, ok := errors.AsType[*net.OpError](err); ok && opErr.Addr != nil {
		if host, _, splitErr := net.SplitHostPort(opErr.Addr.String()); splitErr == nil {
			return cleanSendHost(host)
		}
	}
	text := err.Error()
	for _, prefix := range []string{"upstream certificate for ", "upstream request for "} {
		if at := strings.Index(text, prefix); at >= 0 {
			rest := text[at+len(prefix):]
			if host, _, found := strings.Cut(rest, ": "); found && !strings.Contains(host, " ") {
				return cleanSendHost(host)
			}
			if host, _, found := strings.Cut(rest, " failed:"); found && !strings.Contains(host, " ") {
				return cleanSendHost(host)
			}
		}
	}
	if u, parseErr := url.Parse(sentURL); parseErr == nil {
		return cleanSendHost(u.Hostname())
	}
	return ""
}

// cleanSendHost is the bare hostname the SSL exception list stores, as
// Settings → HTTPS stores it: lowercase, no brackets, no trailing dot.
func cleanSendHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(hostOnly(host), ".")))
	return strings.Trim(host, "[]")
}
