package capture

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"sync"

	"github.com/lqqyt2423/go-mitmproxy/proxy"
)

// Debug controls are session-only. Each exchange snapshots the cache switch,
// so toggling it while a response is in flight cannot change that response.
func (s *Server) SetNoCaching(on bool) { s.noCaching.Store(on) }
func (s *Server) NoCaching() bool      { return s.noCaching.Load() }

type debugKey struct{}
type exchangeDebug struct {
	mapped    *mapping   // the Map Remote rule that sent the request elsewhere
	messageMu sync.Mutex // serialize duplex scripts sharing connection locals
	noCache   bool
	network   *Throttle // immutable once selected, including an explicit Off
	actions   []string
	// hidden keeps the exchange out of the table; drop closes the client's
	// connection once it is published. Block rules set them.
	hidden, drop bool
	// color and strike are a rule's or script's mark for the row.
	color  string
	strike bool
	// scripts are the Script rules whose onResponse waits for the response;
	// locals are the exchange's pm.variables.
	scripts []responseHook
	locals  map[string]string
	// originals are the fields rewrite rules changed, before the first change.
	originals map[string]string
	// held are the fields the scenario changed, which rules in none leave.
	held []string
}

// keepRewrite records the fields rewrite r changed.
func (d *exchangeDebug) keepRewrite(r Rule, fields map[string]string) {
	d.keepOriginals(fields)
	if r.Scenario != "" {
		d.held = slices.AppendSeq(d.held, maps.Keys(fields))
	}
}

// heldFrom are the fields r must leave as the scenario made them.
func (d *exchangeDebug) heldFrom(r Rule) []string {
	if r.Scenario != "" {
		return nil
	}
	return d.held
}

func (d *exchangeDebug) keepOriginals(fields map[string]string) {
	if d.originals == nil {
		d.originals = map[string]string{}
	}
	for path, before := range fields {
		if _, kept := d.originals[path]; !kept {
			d.originals[path] = before
		}
	}
}

func debugOriginals(f *proxy.Flow) map[string]string {
	if d := debugOf(f); d != nil {
		return maps.Clone(d.originals)
	}
	return nil
}

type responseHook struct {
	rule       Rule
	requestHit bool
}

func (s *Server) startDebug(f *proxy.Flow) {
	if raw := f.Request.Raw(); raw != nil {
		d := &exchangeDebug{noCache: s.NoCaching()}
		if d.noCache {
			d.actions = append(d.actions, "No Caching")
		}
		*raw = *raw.WithContext(context.WithValue(raw.Context(), debugKey{}, d))
	}
}

func debugOf(f *proxy.Flow) *exchangeDebug {
	if f.Request != nil && f.Request.Raw() != nil {
		d, _ := f.Request.Raw().Context().Value(debugKey{}).(*exchangeDebug)
		return d
	}
	return nil
}

func recordAction(f *proxy.Flow, action string) {
	if d := debugOf(f); d != nil {
		d.actions = append(d.actions, action)
	}
}

func debugActions(f *proxy.Flow) []string {
	if d := debugOf(f); d != nil {
		return slices.Clone(d.actions)
	}
	return nil
}

// flowMark is the mark a rule or script set for an exchange.
func flowMark(f *proxy.Flow) (color string, strike bool) {
	if d := debugOf(f); d != nil {
		return d.color, d.strike
	}
	return "", false
}

// markFlow records a rule's or a script's mark for an exchange. An unknown
// color is ignored; a known one replaces an earlier rule's color.
func markFlow(f *proxy.Flow, color string, strike bool) {
	d := debugOf(f)
	if d == nil {
		return
	}
	if slices.Contains(MarkColorNames, color) {
		d.color = color
	}
	d.strike = d.strike || strike
}

func noCacheRequest(f *proxy.Flow) {
	if d := debugOf(f); d != nil && d.noCache {
		h := f.Request.Header
		h.Del("If-Modified-Since")
		h.Del("If-None-Match")
		h.Set("Pragma", "no-cache")
		h.Set("Cache-Control", "no-cache")
	}
}

func noCacheResponse(f *proxy.Flow) {
	if d := debugOf(f); d != nil && d.noCache && f.Response != nil {
		if f.Response.Header == nil {
			f.Response.Header = make(http.Header)
		}
		h := f.Response.Header
		for _, name := range []string{"Expires", "ETag", "Last-Modified"} {
			h.Del(name)
		}
		h.Set("Expires", "0")
		h.Set("Cache-Control", "no-cache, no-store, must-revalidate")
	}
}
