package inspect

import (
	"net/http"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/locales"
)

func TestQUICOffers(t *testing.T) {
	for _, tc := range []struct {
		value string
		offer bool
	}{
		{`h2=":443", h3=":8443"; ma=60`, true},
		{`h2="h3.example:443"; x="ignore, h3=\":443\""`, false},
		{`clear`, false},
	} {
		got := QUIC("HTTP/2.0", http.Header{"Alt-Svc": {tc.value}})
		if (got.Summary == locales.QuicOffer()) != tc.offer || !strings.Contains(got.Note, "HTTP/2.0") {
			t.Errorf("%s: %+v", tc.value, got)
		}
	}
}

func TestConnectionsSeparateHops(t *testing.T) {
	for _, tc := range []struct {
		flows            int
		timing           *capture.Timing
		client, upstream string
	}{
		{3, &capture.Timing{Phases: []capture.TimingPhase{{Name: "Connection"}}}, locales.ReuseObserved(), locales.ReuseFirst()},
		{1, &capture.Timing{Reused: true}, locales.ReuseFirst(), locales.ReuseObserved()},
		{0, nil, locales.ReuseMissing(), locales.ReuseMissing()},
		{0, &capture.Timing{Phases: []capture.TimingPhase{{Name: "Connection", Incomplete: true}}}, locales.ReuseMissing(), locales.ReuseMissing()},
	} {
		got := Connections(capture.ConnInfo{Flows: tc.flows, Proto: "HTTP/2.0"}, "HTTP/1.1", tc.timing, nil, http.Header{"Connection": {"keep-alive"}})
		if got.Summary != "HTTP/2.0 → HTTP/1.1" || got.Rules[0].Label != locales.ReuseClient()+" · "+tc.client || got.Rules[1].Label != locales.ReuseServer()+" · "+tc.upstream {
			t.Error(got)
		}
	}
}

func TestByteRanges(t *testing.T) {
	req := http.Header{"Range": {"bytes=-1"}}
	res := http.Header{"Content-Range": {"bytes 999-999/1000"}}
	if got := ByteRanges("GET", 206, req, res); got.Span == nil || *got.Span != (ByteSpan{999, 999, 1000}) || got.Summary != "206 · 1 / 1000 B" {
		t.Fatal(got)
	}
	if got := ByteRanges("POST", 206, req, res); got.Span != nil || got.Note != locales.RangeMethod() {
		t.Error(got)
	}
	res.Set("Content-Type", "multipart/byteranges; boundary=a")
	if got := ByteRanges("GET", 206, req, res); got.Span != nil || got.Note != locales.RangeMulti() {
		t.Error(got)
	}
	for _, v := range []string{"", "bytes 10-1/12", "bytes 0-5/5", "bytes 0-0/*", "items 1-2/3", "bytes 0-1/18446744073709551616", "bytes */12", "bytes 1-2/3, bytes 1-2/3"} {
		if got := ByteRanges("GET", 206, req, http.Header{"Content-Range": {v}}); got.Span != nil || got.Note != locales.RangeUnclear() {
			t.Errorf("%q: %v", v, got)
		}
	}
	if got := ByteRanges("GET", 416, req, http.Header{"Content-Range": {"bytes */0"}}); got.Span != nil || got.Summary != "416 · 0 B" || got.Note != locales.RangeRejected() {
		t.Error(got)
	}
	if got := ByteRanges("GET", 200, req, nil); got.Note != locales.RangeFull() {
		t.Error(got)
	}
	req.Set("If-Range", `"v1"`)
	if got := ByteRanges("GET", 200, req, nil); got.Span != nil || !strings.Contains(got.Note, locales.RangeValidator()) {
		t.Error(got)
	}
}

func TestBrowserPolicyEffects(t *testing.T) {
	for _, tc := range []struct{ name, value, want string }{
		{"Content-Security-Policy", "default-src 'self'", locales.PolicyCsp()},
		{"Content-Security-Policy-Report-Only", "default-src 'none'", locales.HttpFieldContentSecurityPolicyReportOnly()},
		{"Strict-Transport-Security", "max-age=0", locales.PolicyForget()},
		{"Strict-Transport-Security", "max-age=10; includeSubDomains", locales.PolicyUpgrade()},
		{"Strict-Transport-Security", "max-age=-1", locales.PolicyUnclear()},
		{"Referrer-Policy", "origin, no-referrer, unknown", locales.PolicyNoRef()},
		{"Permissions-Policy", "camera=()", locales.PolicyFeatures()},
		{"X-Frame-Options", "deny", locales.PolicyDeny()},
		{"Cross-Origin-Opener-Policy", "same-origin; report-to=\"a\"", locales.PolicyOpener()},
		{"Cross-Origin-Embedder-Policy", "credentialless", locales.PolicyAnonymous()},
		{"Cross-Origin-Resource-Policy", "same-site", locales.PolicySite()},
		{"Cross-Origin-Resource-Policy", "unknown", locales.PolicyUnclear()},
	} {
		got := BrowserPolicies("https://example.org", http.Header{tc.name: {tc.value}})
		if len(got.Rules) != 1 || got.Rules[0].Detail != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
	if got := BrowserPolicies("http://example.org", http.Header{"Strict-Transport-Security": {"max-age=60"}}); got.Rules[0].Detail != locales.PolicyPlain() {
		t.Error(got)
	}
}

func TestPreconditions(t *testing.T) {
	read := Preconditions("GET", 304, http.Header{"If-None-Match": {"*"}, "If-Modified-Since": {http.TimeFormat}}, nil)
	if read.Note != locales.Field304() || read.Rules[1].Detail != locales.FieldTagFirst() {
		t.Error(read)
	}
	write := Preconditions("PUT", 412, http.Header{"If-Match": {`"old"`}, "If-Unmodified-Since": {http.TimeFormat}}, http.Header{"Etag": {`W/"new"`}})
	if write.Note != locales.ConditionFailed() || write.Rules[1].Detail != locales.ConditionMatchFirst() || write.Rules[2].Detail != locales.FieldWeakTag() {
		t.Error(write)
	}
	if got := Preconditions("PUT", 428, nil, nil); got.Note != locales.ConditionRequired()+" "+locales.ConditionMissing() {
		t.Error(got)
	}
	if got := Preconditions("PUT", 201, http.Header{"If-None-Match": {"*"}}, nil); got.Rules[0].Detail != locales.ConditionCreate() {
		t.Error(got)
	}
	if got := Preconditions("GET", 200, nil, http.Header{"Etag": {`"new"`}}); got.Summary != "" {
		t.Error(got)
	}
}
