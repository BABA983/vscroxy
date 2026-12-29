package proxy

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/lqqyt2423/go-mitmproxy/cert"
	"github.com/lqqyt2423/go-mitmproxy/internal/helper"
	log "github.com/sirupsen/logrus"
)

// The engine's log lines can contain request targets and net/http error text.
// They must never reach stdout or a log file: capture owns diagnostics and
// records failures on the flow, where the UI decides what to show. A caller
// that wants engine diagnostics can still install its own logger, but the
// default is silence.
func init() {
	log.SetOutput(io.Discard)
}

type Options struct {
	Debug             int
	Addr              string
	StreamLargeBodies int64 // 当请求或响应体大于此字节时，转为 stream 模式
	SslInsecure       bool
	CaRootPath        string
	NewCaFunc         func() (cert.CA, error) //创建 Ca 的函数
	Upstream          string
	LogFilePath       string // Path to write logs to file
	// SOCKSPeekTimeout bounds how long a SOCKS connection whose target is
	// decrypted may take to send its first bytes. Zero uses 10 seconds.
	SOCKSPeekTimeout time.Duration
	// SOCKSSniffTimeout bounds the peek for a target that is not decrypted,
	// to tell plaintext HTTP from TLS or another protocol. Zero uses 400 ms.
	SOCKSSniffTimeout time.Duration
	// ClientCertificate returns the client certificate to present to an
	// upstream host:port, or nil when none is configured. An error aborts the
	// handshake instead of continuing without the certificate.
	ClientCertificate func(address string) (*tls.Certificate, error)
	// ServerCertificate returns the chain to present to an intercepted
	// client for a canonical host:port, or nil to mint a leaf with the active
	// CA. An error fails that client handshake; the file is never silently
	// replaced with a generated certificate.
	ServerCertificate func(address string) (*tls.Certificate, error)
	// RootCAs returns the roots to verify an upstream certificate. A nil
	// function keeps the system pool; an error aborts the handshake.
	RootCAs func() (*x509.CertPool, error)
	// AllowUntrustedUpstream reports whether the certificate of an
	// intercepted upstream may be accepted without verification. It is
	// consulted only when verification would otherwise happen and the
	// connection did not explicitly ask for it; nil allows no exception.
	AllowUntrustedUpstream func(address string) bool
}

// HeaderVerifyUpstream on a CONNECT asks the proxy to verify the upstream
// server's certificate instead of accepting any. It can only make an insecure
// inspection proxy stricter, never weaker; the header is not forwarded.
const HeaderVerifyUpstream = "X-Vscroxy-Verify-TLS"

// HeaderTLSVersions on a CONNECT lists the TLS protocol versions a replay may
// negotiate upstream, oldest first, as decimal wire IDs separated by commas.
// HeaderTLSCipherSuites lists the allowed TLS 1.0–1.2 cipher suites the same
// way. Both are proxy signals, never forwarded.
const (
	HeaderTLSVersions     = "X-Vscroxy-TLS-Versions"
	HeaderTLSCipherSuites = "X-Vscroxy-TLS-Cipher-Suites"
)

// HeaderStrictHTTP asks the proxy to reject an upstream response whose header
// names or values are not valid HTTP, as an authored request's strict parser
// setting does. It is a proxy signal, never forwarded.
const HeaderStrictHTTP = "X-Vscroxy-Strict-HTTP"

// HeaderProxyError marks a response the proxy generated because an exchange
// failed before an origin answered. Replay clients turn it back into a
// transport error; capture removes it before publishing the flow.
const HeaderProxyError = "X-Vscroxy-Proxy-Error"

// ErrorPrefix opens the body of a response the proxy makes for a failure.
const ErrorPrefix = "vscroxy: "

// UpstreamProxy is one place a request can go, in preference order. A nil URL
// is a direct connection. Reason is a user-facing explanation that is recorded
// in the connection log and never contains credentials.
type UpstreamProxy struct {
	URL    *url.URL
	Reason string
	// Auth, when set, negotiates a challenge exchange with an HTTP(S) proxy
	// instead of sending Basic credentials from URL. A SOCKS5 proxy ignores
	// it.
	Auth *ProxyAuth
}

// ProxyAuth negotiates authentication on an upstream HTTP proxy connection.
// The proxy package performs the HTTP exchange; the callbacks supply the
// Proxy-Authorization value for each attempt. A nil *ProxyAuth uses Basic
// credentials from the proxy URL.
type ProxyAuth = helper.ProxyAuth

type Proxy struct {
	Opts    *Options
	Version string
	Addons  []Addon

	entry            *entry
	attacker         *attacker
	attackerMu       sync.Mutex
	attackerClosed   bool
	attackerWG       sync.WaitGroup // joins attacker.start's Serve loop
	webSocketHandler *webSocketHandler
	shouldIntercept  func(req *http.Request) bool                                     // req is received by proxy.server
	dialFallback     func(req *http.Request) bool                                     // see SetDialFallbackRule
	lazyIntercept    func(req *http.Request) bool                                     // see SetLazyInterceptRule
	upstreamProxy    func(req *http.Request, address string) ([]UpstreamProxy, error) // req is received by proxy.server, not client request
	authProxy        func(res http.ResponseWriter, req *http.Request) (bool, error)

	// socksHTTP carries plaintext connections whose target a SOCKS5 CONNECT
	// agreed. It is served by entry.server, which parses their origin-form
	// requests; TLS connections go straight to the interception path.
	socksOnce sync.Once
	socksHTTP *connListener

	// proxyErrorToken is this proxy's secret marker for responses it generated.
	// It is never logged or published.
	proxyErrorToken string
}

// Version is the release version of the proxy library.
var Version = "1.9.4"

func NewProxy(opts *Options) (*Proxy, error) {
	if opts.StreamLargeBodies <= 0 {
		opts.StreamLargeBodies = 1024 * 1024 * 5 // default: 5mb
	}
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return nil, err
	}

	proxy := &Proxy{
		Opts:            opts,
		Version:         Version,
		Addons:          make([]Addon, 0),
		proxyErrorToken: hex.EncodeToString(token),
	}

	proxy.entry = newEntry(proxy)

	attacker, err := newAttacker(proxy)
	if err != nil {
		return nil, err
	}
	proxy.attacker = attacker

	proxy.webSocketHandler = newWebSocketHandler(proxy)

	return proxy, nil
}

func (proxy *Proxy) AddAddon(addon Addon) {
	proxy.Addons = append(proxy.Addons, addon)
}

func (proxy *Proxy) Start() error {
	addr := proxy.Opts.Addr
	if addr == "" {
		addr = ":http"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return proxy.Serve(ln)
}

// Serve serves on an already bound listener and closes it when serving ends.
// This lets callers reserve an OS-assigned port without a close/rebind race.
func (proxy *Proxy) Serve(ln net.Listener) error {
	proxy.attackerMu.Lock()
	if proxy.attackerClosed {
		proxy.attackerMu.Unlock()
		return net.ErrClosed
	}
	proxy.attackerWG.Go(func() {
		if err := proxy.attacker.start(); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			log.Error(err)
		}
	})
	proxy.attackerMu.Unlock()
	return proxy.entry.serve(ln)
}

func (proxy *Proxy) Close() error {
	proxy.attackerMu.Lock()
	proxy.attackerClosed = true
	proxy.attackerMu.Unlock()
	err := proxy.attacker.close()
	proxy.attackerWG.Wait()
	return errors.Join(err, proxy.entry.close())
}

func (proxy *Proxy) Shutdown(ctx context.Context) error {
	return proxy.entry.shutdown(ctx)
}

func (proxy *Proxy) GetCertificate() x509.Certificate {
	return *proxy.attacker.getCA().GetRootCA()
}

func (proxy *Proxy) GetCertificateByCN(commonName string) (*tls.Certificate, error) {
	return proxy.attacker.getCA().GetCert(commonName)
}

// SetCA replaces the CA that signs intercepted certificates. New handshakes
// use it; existing connections keep the CA they started with.
func (proxy *Proxy) SetCA(ca cert.CA) {
	proxy.attacker.setCA(ca)
}

// GetCA returns the active signing CA.
func (proxy *Proxy) GetCA() cert.CA {
	return proxy.attacker.getCA()
}

// ProxyErrorToken returns the value that marks a response this proxy generated.
// Replay clients compare it exactly; it is never logged.
func (proxy *Proxy) ProxyErrorToken() string {
	return proxy.proxyErrorToken
}

func (proxy *Proxy) SetShouldInterceptRule(rule func(req *http.Request) bool) {
	proxy.shouldIntercept = rule
}

// SetDialFallbackRule decides, for an intercepted CONNECT whose server cannot
// be reached, whether to go on with a certificate generated for its host
// instead of failing the CONNECT: addons may send its requests elsewhere.
func (proxy *Proxy) SetDialFallbackRule(rule func(req *http.Request) bool) {
	proxy.dialFallback = rule
}

// SetLazyInterceptRule defers the upstream dial for selected intercepted
// CONNECTs. Local response addons can then answer without contacting the
// original server, even to obtain its certificate. The interception policy
// is still authoritative; this never decrypts a bypassed tunnel.
func (proxy *Proxy) SetLazyInterceptRule(rule func(req *http.Request) bool) {
	proxy.lazyIntercept = rule
}

func (proxy *Proxy) SetUpstreamProxy(fn func(req *http.Request, address string) ([]UpstreamProxy, error)) {
	proxy.upstreamProxy = fn
}

// getUpstreamProxies returns the ordered candidates for a destination. The
// hook is authoritative; without one, Options.Upstream or the environment
// supplies a single proxy.
func (proxy *Proxy) getUpstreamProxies(req *http.Request, address string) ([]UpstreamProxy, error) {
	if proxy.upstreamProxy != nil {
		return proxy.upstreamProxy(req, address)
	}
	if len(proxy.Opts.Upstream) > 0 {
		u, err := url.Parse(proxy.Opts.Upstream)
		if err != nil {
			return nil, err
		}
		return []UpstreamProxy{{URL: u}}, nil
	}
	cReq := &http.Request{URL: &url.URL{Scheme: "https", Host: address}}
	u, err := http.ProxyFromEnvironment(cReq)
	if err != nil {
		return nil, err
	}
	return []UpstreamProxy{{URL: u}}, nil
}

// verifiesUpstream decides whether an intercepted upstream certificate is
// verified. A connection that explicitly asked always verifies; otherwise an
// allow-untrusted rule may skip verification for this address, and
// SslInsecure skips it for every address.
func (proxy *Proxy) verifiesUpstream(address string, explicit bool) bool {
	if explicit {
		return true
	}
	if proxy.Opts.SslInsecure {
		return false
	}
	return proxy.Opts.AllowUntrustedUpstream == nil || !proxy.Opts.AllowUntrustedUpstream(address)
}

// ClearTLSKeyLogWriter closes and forgets the engine's cached TLS key-log
// writer. The app calls it whenever the key log setting changes; later TLS
// configurations read SSLKEYLOGFILE again, and in-flight ones hold a closed
// writer rather than continuing to write secrets to the old file.
func ClearTLSKeyLogWriter() { helper.ClearTlsKeyLogWriter() }

// TLSKeyLogWriter returns the writer currently cached for SSLKEYLOGFILE, or
// nil. It lets the app prove a reset detached the writer from new handshakes.
func TLSKeyLogWriter() io.Writer { return helper.GetTlsKeyLogWriter() }

// upstreamTLSConfig builds the client side of an intercepted upstream TLS
// connection: the configured client certificate for address and, when verify
// is on, the configured roots. An error must abort the handshake.
func (proxy *Proxy) upstreamTLSConfig(address string, verify bool) (*tls.Config, error) {
	config := &tls.Config{
		InsecureSkipVerify: !verify,
		KeyLogWriter:       helper.GetTlsKeyLogWriter(),
	}
	if verify && proxy.Opts.RootCAs != nil {
		roots, err := proxy.Opts.RootCAs()
		if err != nil {
			return nil, err
		}
		config.RootCAs = roots
	}
	if proxy.Opts.ClientCertificate != nil {
		cert, err := proxy.Opts.ClientCertificate(address)
		if err != nil {
			return nil, err
		}
		if cert != nil {
			config.Certificates = []tls.Certificate{*cert}
		}
	}
	return config, nil
}

// ErrUpstreamAuth marks an upstream proxy that rejected the configured
// credentials. It stops the candidate fallback: trying the next proxy (or
// DIRECT) after a 407 or a SOCKS5 authentication failure would silently
// bypass the proxy the user configured.
var ErrUpstreamAuth = helper.ErrProxyAuth

// ErrUpstreamResponse marks a proxy's non-200 CONNECT response. Like an
// authentication failure it is final: a 403 or 502 is the proxy's policy, not
// a transport failure that another candidate may bypass.
var ErrUpstreamResponse = helper.ErrProxyResponse

// upstreamDialTimeout bounds one upstream candidate's dial, TLS handshake and
// CONNECT together. A candidate that cannot connect within it yields to the
// next one, including DIRECT.
const upstreamDialTimeout = 8 * time.Second

type dialHost string

// SetDialIP scopes a host override to this request. The original host still
// selects upstream proxies and TLS certificates, even after a URL rewrite.
func (r *Request) SetDialIP(ip net.IP) {
	if r.raw != nil {
		key := dialHost(strings.ToLower(r.URL.Hostname()))
		*r.raw = *r.raw.WithContext(context.WithValue(r.raw.Context(), key, ip.String()))
	}
}

func directAddress(req *http.Request, address string) string {
	host, port, err := net.SplitHostPort(address)
	if err == nil {
		if ip, ok := req.Context().Value(dialHost(strings.ToLower(host))).(string); ok {
			return net.JoinHostPort(ip, port)
		}
	}
	return address
}

func (proxy *Proxy) getUpstreamConn(ctx context.Context, req *http.Request) (net.Conn, error) {
	return proxy.dialUpstream(ctx, req, helper.CanonicalAddr(req.URL))
}

// proxyTLSConfig verifies an https upstream proxy with the system roots and
// the app's custom roots. It never skips verification: Basic credentials are
// sent to the proxy after this handshake, so an unverified proxy would receive
// them.
func (proxy *Proxy) proxyTLSConfig() (*tls.Config, error) {
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	if proxy.Opts.RootCAs != nil {
		roots, err := proxy.Opts.RootCAs()
		if err != nil {
			return nil, err
		}
		config.RootCAs = roots
	}
	return config, nil
}

// dialUpstream tries the request's candidates in order and returns the first
// connection. A proxy authentication failure or HTTP response stops the
// fallback; other failures try the next candidate, including a final DIRECT.
// Each candidate has its own total deadline for dial, TLS and CONNECT. Proxy
// TLS roots are loaded only for an https candidate, so an unrelated broken
// certificate setting does not affect a direct request.
func (proxy *Proxy) dialUpstream(ctx context.Context, req *http.Request, address string) (net.Conn, error) {
	cc := req.Context().Value(connContextKey).(*ConnContext)
	ctx = httptrace.WithClientTrace(ctx, cc.trace())
	candidates, err := proxy.getUpstreamProxies(req, address)
	if err != nil {
		cc.RecordEvent("TCP", "Upstream proxy configuration", err)
		return nil, err
	}
	if len(candidates) == 0 {
		candidates = []UpstreamProxy{{}}
	}
	timeout := upstreamDialTimeout
	var failures []error
	for _, candidate := range candidates {
		target := address
		if candidate.URL != nil {
			target += " via proxy " + candidate.URL.Host
		}
		if candidate.Reason != "" {
			cc.RecordEvent("Upstream", candidate.Reason, nil)
		}
		cc.RecordEvent("TCP", "Connecting to "+target, nil)
		candidateCtx, cancel := context.WithTimeout(ctx, timeout)
		var conn net.Conn
		if candidate.URL != nil {
			var proxyTLS *tls.Config
			if candidate.URL.Scheme == "https" {
				proxyTLS, err = proxy.proxyTLSConfig()
				if err != nil {
					cancel()
					cc.RecordEvent("TLS upstream", "Upstream proxy TLS configuration failed", err)
					return nil, err
				}
			}
			conn, err = helper.GetProxyConn(candidateCtx, candidate.URL, address, proxyTLS, candidate.Auth)
		} else {
			conn, err = (&net.Dialer{}).DialContext(candidateCtx, "tcp", directAddress(req, address))
		}
		cancel()
		if err != nil {
			stage := "TCP"
			if _, ok := errors.AsType[*net.DNSError](err); ok {
				stage = "DNS"
			}
			cc.RecordEvent(stage, "Could not connect to "+target, err)
			failures = append(failures, err)
			if errors.Is(err, ErrUpstreamAuth) || errors.Is(err, ErrUpstreamResponse) {
				break
			}
			continue
		}
		cc.RecordEvent("TCP", "Connected to "+conn.RemoteAddr().String(), nil)
		return conn, nil
	}
	if len(failures) == 1 {
		return nil, failures[0]
	}
	return nil, errors.Join(failures...)
}

func (proxy *Proxy) SetAuthProxy(fn func(res http.ResponseWriter, req *http.Request) (bool, error)) {
	proxy.authProxy = fn
}
