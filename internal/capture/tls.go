package capture

import (
	"bytes"
	"cmp"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"net"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lqqyt2423/go-mitmproxy/proxy"
	"golang.org/x/crypto/cryptobyte"
)

// TLSEvidence contains only immutable summaries. No DER, keys, session IDs,
// client identities or ticket data cross the capture boundary.
type TLSEvidence struct {
	Client, Server *TLSLeg `json:",omitempty"`
	Direct         *TLSLeg `json:",omitempty"` // editor through a blind tunnel or local socket
}

type TLSLeg struct {
	Version, Cipher, ALPN, Name                           string
	Verified, Skipped, ClientCertificate, Weak, Truncated bool
	Chain                                                 []TLSCertificate
}

type TLSCertificate struct {
	Subject, Issuer, Until      string
	Expired, Future, SelfSigned bool
}

func tlsLeg(state *tls.ConnectionState, downstream bool) *TLSLeg {
	if state == nil {
		return nil
	}
	leg := &TLSLeg{Version: tls.VersionName(state.Version), Cipher: tls.CipherSuiteName(state.CipherSuite), ALPN: displayTLS(state.NegotiatedProtocol), Name: displayTLS(state.ServerName)}
	// Go also uses ServerName as the IP verification target.
	if net.ParseIP(leg.Name) != nil {
		leg.Name = ""
	}
	for _, suite := range tls.InsecureCipherSuites() {
		if suite.ID == state.CipherSuite {
			leg.Weak = true
			break
		}
	}
	const limit = 8
	chain := state.PeerCertificates
	if downstream {
		chain = nil
		leg.Truncated = len(state.LocalCertificate) > limit
		for _, der := range state.LocalCertificate[:min(limit, len(state.LocalCertificate))] {
			if cert, err := x509.ParseCertificate(der); err == nil {
				chain = append(chain, cert)
			}
		}
	} else {
		leg.Verified = len(state.VerifiedChains) > 0
		leg.Skipped = !leg.Verified
		leg.ClientCertificate = len(state.LocalCertificate) > 0
		leg.Truncated = len(chain) > limit
	}
	now := time.Now()
	for _, cert := range chain[:min(limit, len(chain))] {
		name := cert.Subject.CommonName
		if name == "" && len(cert.DNSNames) > 0 {
			name = cert.DNSNames[0]
		}
		if name == "" && len(cert.IPAddresses) > 0 {
			name = cert.IPAddresses[0].String()
		}
		leg.Chain = append(leg.Chain, TLSCertificate{
			Subject: displayTLS(cmp.Or(name, cert.Subject.String())), Issuer: displayTLS(cmp.Or(cert.Issuer.CommonName, cert.Issuer.String())), Until: cert.NotAfter.UTC().Format(time.DateOnly),
			Expired: now.After(cert.NotAfter), Future: now.Before(cert.NotBefore),
			SelfSigned: bytes.Equal(cert.RawIssuer, cert.RawSubject) && cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature) == nil,
		})
	}
	return leg
}

func displayTLS(s string) string {
	if len(s) > 255 {
		s = s[:252] + "…"
	}
	return strings.Clone(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return '�'
		}
		return r
	}, s))
}

// Reused HTTP/2 streams share both summaries. A rewritten target never
// inherits the certificate of the pre-dialed server.
func (s *Server) tlsEvidence(f *proxy.Flow) *TLSEvidence {
	cc := f.ConnContext
	if cc == nil || cc.ClientConn == nil {
		return nil
	}
	client := cc.ClientConn
	upstream := f.SeparateTLS
	if server := cc.ServerConnection(); server != nil && !f.UseSeparateClient {
		upstream = server.TlsState()
	}
	if client.TLSState == nil && upstream == nil {
		return nil
	}
	if !f.UseSeparateClient && client.TLSState != nil && upstream != nil {
		addr := socketOf(client.Conn)
		s.mu.Lock()
		id := s.clients[addr]
		if id.client == client && id.tls != nil && id.upstream == upstream {
			s.mu.Unlock()
			return id.tls
		}
		s.mu.Unlock()
		result := &TLSEvidence{Client: tlsLeg(client.TLSState, true), Server: tlsLeg(upstream, false)}
		s.mu.Lock()
		if id = s.clients[addr]; id.client == client {
			id.tls, id.upstream = result, upstream
			s.clients[addr] = id
		}
		s.mu.Unlock()
		return result
	}
	return &TLSEvidence{Client: tlsLeg(client.TLSState, true), Server: tlsLeg(upstream, false)}
}

// The CONNECT row already exists when the first TLS record arrives. Publish
// one immutable result, never a reference to the in-progress record buffer.
type Hello struct {
	Name, Protocols string
	ECH             bool
}
type Tunnel struct{ hello atomic.Pointer[Hello] }

func (t *Tunnel) Hello() *Hello {
	if t == nil {
		return nil
	}
	return t.hello.Load()
}

func (t *Tunnel) observer(changed func()) func([]byte) bool {
	var header [5]byte
	var used, remaining int
	var message []byte
	return func(p []byte) (more bool) {
		defer func() {
			if !more {
				message = nil
			}
		}()
		for len(p) > 0 {
			if remaining == 0 {
				n := copy(header[used:], p)
				used += n
				p = p[n:]
				if header[0] != 22 {
					return false
				}
				if used < 5 {
					return true
				}
				remaining = int(binary.BigEndian.Uint16(header[3:]))
				used = 0
				if header[1] != 3 || remaining == 0 || remaining > 16384 || len(message)+remaining > 65536 {
					return false
				}
			}
			n := min(remaining, len(p))
			message = append(message, p[:n]...)
			remaining -= n
			p = p[n:]
			if len(message) < 4 {
				continue
			}
			if message[0] != 1 {
				return false
			}
			size := int(binary.BigEndian.Uint32(message[:4])&0xffffff) + 4
			if size > 65536 {
				return false
			}
			if len(message) >= size {
				if h := parseHello(message[4:size]); h != nil {
					t.hello.Store(h)
					changed()
				}
				return false
			}
		}
		return true
	}
}

// RFC 8446 §4.1.2. Ignore unknown extensions and never copy opaque fields.
func parseHello(b cryptobyte.String) *Hello {
	var discard, extensions cryptobyte.String
	if !b.Skip(34) || !b.ReadUint8LengthPrefixed(&discard) || !b.ReadUint16LengthPrefixed(&discard) || !b.ReadUint8LengthPrefixed(&discard) || !b.ReadUint16LengthPrefixed(&extensions) || !b.Empty() {
		return nil
	}
	h := &Hello{}
	var protocols []string
	for !extensions.Empty() {
		var id uint16
		var data, list, value cryptobyte.String
		if !extensions.ReadUint16(&id) || !extensions.ReadUint16LengthPrefixed(&data) {
			return nil
		}
		switch id {
		case 0:
			var nameType uint8
			if !data.ReadUint16LengthPrefixed(&list) || !list.ReadUint8(&nameType) || nameType != 0 || !list.ReadUint16LengthPrefixed(&value) {
				return nil
			}
			h.Name = displayTLS(string(value))
		case 16:
			if !data.ReadUint16LengthPrefixed(&list) {
				return nil
			}
			for !list.Empty() && len(protocols) < 8 {
				if !list.ReadUint8LengthPrefixed(&value) || value.Empty() {
					return nil
				}
				protocols = append(protocols, displayTLS(string(value)))
			}
		case 0xfe0d:
			h.ECH = true
		}
	}
	h.Protocols = displayTLS(strings.Join(protocols, ", "))
	return h
}
