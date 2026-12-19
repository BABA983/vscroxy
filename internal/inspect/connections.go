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
	topic.Summary = cmp.Or(c.Proto, "?") + " → " + cmp.Or(proto, "?")
	topic.Note = locales.ReuseHint()
	topic.Rules = append([]HTTPRule{
		{Label: locales.ReuseClient() + " · " + client, Detail: cmp.Or(c.Proto, locales.ReuseMissing()) + " · " + locales.ReuseCount()},
		{Label: locales.ReuseServer() + " · " + upstream, Detail: strings.TrimSpace(cmp.Or(proto, locales.ReuseMissing())+" "+c.TLS) + " · " + locales.ReuseTrace()},
	}, topic.Rules...)
	return topic
}
