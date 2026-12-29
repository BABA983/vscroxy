package inspect

import (
	"cmp"
	"net/http"
	"strings"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/locales"
)

// HTTPRule ties an explanation to its request and response evidence.
type HTTPRule struct {
	Request, Response string
	Label, Detail     string
}

type HTTPTopic struct {
	Summary, Note string
	Rules         []HTTPRule
	Span          *ByteSpan
}

func Connections(c capture.ConnInfo, proto string, timing *capture.Timing, req, res http.Header) HTTPTopic {
	var client, upstream string
	if c.Reused || c.Flows > 1 {
		client = locales.ReuseObserved()
	} else if c.Flows == 1 {
		client = locales.ReuseFirst()
	}
	// Timing exists even when no upstream connection was acquired. Only
	// GotConn completes Connection and records the transport's reuse flag.
	if timing != nil {
		if timing.Reused {
			upstream = locales.ReuseObserved()
		} else if !timing.Truncated {
			for _, p := range timing.Phases {
				if p.Name == "Connection" && !p.Incomplete && !p.Failed {
					upstream = locales.ReuseFirst()
				}
			}
		}
	}
	var topic HTTPTopic
	for _, name := range []string{"Connection", "Keep-Alive"} {
		if len(req.Values(name))+len(res.Values(name)) == 0 {
			continue
		}
		detail := locales.HttpFieldConnection()
		if name == "Keep-Alive" {
			detail = locales.HttpFieldKeepAlive()
		}
		topic.Rules = append(topic.Rules, HTTPRule{name, name, name, detail})
	}
	if c.Proto == "" && proto == "" && c.TLS == "" && client == "" && upstream == "" && len(topic.Rules) == 0 {
		return HTTPTopic{}
	}
	client, upstream = cmp.Or(client, locales.ReuseMissing()), cmp.Or(upstream, locales.ReuseMissing())
	// The editor's own send has no client leg, so only name what was seen.
	topic.Summary = cmp.Or(proto, c.Proto, locales.ReuseMissing())
	if c.Proto != "" && proto != "" {
		topic.Summary = c.Proto + " → " + proto
	}
	topic.Note = locales.ReuseHint()
	topic.Rules = append([]HTTPRule{
		{Label: locales.ReuseClient() + " · " + client, Detail: cmp.Or(c.Proto, locales.ReuseMissing()) + " · " + locales.ReuseCount()},
		{Label: locales.ReuseServer() + " · " + upstream, Detail: strings.TrimSpace(cmp.Or(proto, locales.ReuseMissing())+" "+c.TLS) + " · " + locales.ReuseTrace()},
	}, topic.Rules...)
	return topic
}

// QUIC distinguishes an advertisement for a future connection from the
// protocol of the current exchange. Quoted parameters can contain commas.
func QUIC(proto string, res http.Header) HTTPTopic {
	var topic HTTPTopic
	for _, line := range res.Values("Alt-Svc") {
		for line != "" {
			var item string
			item, line = cutTiming(line, ',')
			pair, _ := cutTiming(item, ';')
			name, value, ok := strings.Cut(pair, "=")
			value = strings.TrimSpace(value)
			if ok && strings.TrimSpace(name) == "h3" && len(value) > 2 && value[0] == '"' && value[len(value)-1] == '"' {
				topic.Summary = locales.QuicOffer()
				topic.Rules = []HTTPRule{{Response: "Alt-Svc", Label: "Alt-Svc · h3", Detail: locales.QuicOfferNote()}}
				break
			}
		}
	}
	if topic.Summary == "" && proto == "" {
		return HTTPTopic{}
	}
	topic.Summary = cmp.Or(topic.Summary, locales.QuicLimit())
	topic.Note = strings.TrimSpace(proto + "\n" + locales.QuicTcp())
	topic.Rules = append(topic.Rules, HTTPRule{Label: "UDP → QUIC → HTTP/3", Detail: locales.QuicUdp()}, HTTPRule{Label: locales.QuicMissing(), Detail: strings.Join([]string{locales.QuicProxy(), locales.QuicRetry(), locales.QuicTrust(), locales.QuicPin(), locales.QuicDiagnose()}, "\n\n")})
	return topic
}

func TLSDetails(leg *capture.TLSLeg) []HTTPRule {
	version := locales.TlsOlder()
	switch leg.Version {
	case "TLS 1.3":
		version = locales.TlsCurrent()
	case "TLS 1.0", "TLS 1.1":
		version = locales.TlsObsolete()
	}
	cipher := locales.TlsCipherNote()
	if leg.Weak {
		cipher = locales.TlsWeak()
	}
	name := locales.TlsNameNote()
	if leg.Name == "" {
		name = locales.TlsNameAbsent()
	}
	alpn, protocol := locales.TlsAlpn(), leg.ALPN
	switch protocol {
	case "h2":
		protocol = "h2 → HTTP/2"
	case "":
		alpn = locales.TlsAlpnAbsent()
	}
	return []HTTPRule{
		{Label: leg.Version, Detail: version},
		{Label: locales.TlsSuite(), Detail: leg.Cipher + "\n" + cipher},
		{Label: "ALPN · " + cmp.Or(protocol, locales.None()), Detail: alpn},
		{Label: locales.TlsName() + " · " + cmp.Or(leg.Name, locales.None()), Detail: name},
	}
}
