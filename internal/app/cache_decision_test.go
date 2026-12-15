package app

import (
	"net/http"
	"slices"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestCacheRouteSelectsEvidence(t *testing.T) {
	req := http.Header{"If-None-Match": {`"catalog"`}}
	res := http.Header{"X-Cache": {"REVALIDATED"}, "Age": {"42"}, "Etag": {`"catalog"`}}
	tt := newTester(t, func() {
		c := ui.Current()
		c.SetTheme(uikit.Theme(false))
		new(app).responseInsights(c.Theme(), &capture.Flow{Method: "GET", Status: 304, RequestHeader: req, ResponseHeader: res}, 540, insightJump{})
	}, 540, 500)
	for _, step := range []struct{ button, present, absent string }{
		{locales.CacheDecision(), locales.CacheUpstreamCheck(), "Age"},
		{locales.Client(), "If-None-Match", "ETag"},
		{locales.CacheEdge(), "Age", "If-None-Match"},
		{locales.CacheUpstream(), "ETag", "Age"},
		{locales.CacheUpstream(), locales.CacheRouteHint(), "ETag"},
	} {
		if err := tt.Click(step.button); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if texts := tt.Texts(); !slices.Contains(texts, step.present) || slices.Contains(texts, step.absent) {
			t.Fatalf("after %q: %v", step.button, texts)
		}
	}
}

func TestCacheTopologyEvidence(t *testing.T) {
	for _, tc := range []struct{ field, value, provider, outcome string }{
		{"Cache-Control", "max-age=60", "", ""},
		{"CDN-Cache-Control", "max-age=120", "", ""},
		{"CF-Ray", "example-trace", "Cloudflare", ""},
		{"Server", "not-cloudflare", "", ""},
		{"CF-Cache-Status", "HIT", "Cloudflare", "HIT"},
		{"X-Cache", "Hit from cloudfront", "CloudFront", "HIT"},
		{"X-Vercel-Cache", "MISS", "Vercel", "MISS"},
		{"X-Cache", "HIT", "", "HIT"},
		{"Cache-Status", "edge; hit; ttl=35", "", "HIT"},
		{"Cache-Status", "edge; fwd=stale", "", "FWD"},
		{"Cache-Status", `edge; detail="x;hit;y"`, "", locales.CacheUnclear()},
		{"Cache-Status", "edge; hit, proxy; fwd=miss", "", locales.CacheChain()},
		{"Cache-Status", "edge; hit; fwd=miss", "", locales.CacheUnclear()},
		{"Cache-Status", "edge; hit, (bad)", "", locales.CacheUnclear()},
	} {
		res := http.Header{}
		res.Set(tc.field, tc.value)
		d := analyzeCache("GET", 304, nil, res)
		if d.provider != tc.provider || d.outcome != tc.outcome || (len(d.evidence) > 0) != (tc.provider != "" || tc.outcome != "") {
			t.Errorf("%s: %+v", tc.field, d)
		}
	}
	res := http.Header{"Cf-Ray": {"example-trace"}, "X-Cache": {"HIT"}}
	if d := analyzeCache("GET", 200, nil, res); d.provider != "" || d.outcome != "HIT" {
		t.Fatalf("generic result attributed to a provider: %+v", d)
	}
	res.Set("CF-Cache-Status", "MISS")
	if d := analyzeCache("GET", 200, nil, res); d.outcome != locales.CacheUnclear() || len(d.evidence) != 3 {
		t.Fatalf("lost conflicting reports: %+v", d)
	}
}

func TestCacheLayerOrder(t *testing.T) {
	res := http.Header{"Cache-Status": {`"shield, one"; hit; detail="private, data"; ttl=-3`, `local; fwd=miss; ttl=0`}}
	d := analyzeCache("GET", 200, nil, res)
	want := []cacheLayer{{"HIT", "", -3, true}, {"FWD", "miss", 0, true}}
	if len(d.evidence) != 1 || !slices.Equal(d.evidence[0].layers, want) {
		t.Fatal(d.evidence)
	}
}

func TestCacheRoutePolicyAloneShowsEndpoints(t *testing.T) {
	tt := newTester(t, func() {
		c := ui.Current()
		c.SetTheme(uikit.Theme(false))
		new(app).responseInsights(c.Theme(), &capture.Flow{Method: "GET", Status: 304, ResponseHeader: http.Header{"Cache-Control": {"max-age=60"}}}, 420, insightJump{})
	}, 420, 400)
	if err := tt.Click(locales.CacheDecision()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if texts := tt.Texts(); !slices.Contains(texts, locales.CacheServer()) || slices.Contains(texts, locales.CacheEdge()) || slices.Contains(texts, locales.CacheUpstream()) {
		t.Fatal(texts)
	}
}

func TestCacheDecisionSeparatesValidationFromHit(t *testing.T) {
	req := http.Header{"If-None-Match": {`"v2"`}, "If-Modified-Since": {http.TimeFormat}}
	res := http.Header{"Age": {"42"}, "Cache-Control": {"max-age=60", "s-maxage=3600"}}
	d := analyzeCache("GET", 304, req, res)
	if d.condition != "If-None-Match" || d.outcome != "" || d.summary != locales.CacheNotModified() {
		t.Fatalf("304: %+v", d)
	}
	if !slices.Equal(d.windows, []cacheWindow{{locales.CachePrivateScope(), 60, 18}, {locales.CacheSharedScope(), 3600, 3558}}) {
		t.Fatalf("windows: %+v", d.windows)
	}
	res.Set("CF-Cache-Status", "revalidated")
	if analyzeCache("GET", 304, req, res).outcome != "REVALIDATED" {
		t.Fatal("missing explicit edge report")
	}
	res.Del("CF-Cache-Status")
	res.Set("X-Cache", "MISS, HIT")
	if analyzeCache("GET", 200, nil, res).outcome != locales.CacheUnclear() {
		t.Fatal("ambiguous cache chain reported as one result")
	}
}

func TestCacheDecisionLimitsEstimates(t *testing.T) {
	for _, tc := range []struct {
		policy, age string
		left        []int64
	}{
		{"max-age=60", "", nil}, {"max-age=60", "-1", nil},
		{"max-age=60, no-store", "1", nil}, {"max-age=60, no-cache", "1", nil},
		{"max-age=60, private", "60", []int64{0}},
		{"max-age=60, s-maxage=abc", "5", []int64{55}},
		{"max-age=60, max-age=80", "1", nil},
		{`ext="a,no-store,b", max-age=0, s-maxage=60`, "3", []int64{0, 57}},
	} {
		res := http.Header{"Cache-Control": {tc.policy}, "Age": {tc.age}}
		d := analyzeCache("HEAD", 200, nil, res)
		var got []int64
		for _, w := range d.windows {
			got = append(got, w.left)
		}
		if !slices.Equal(got, tc.left) {
			t.Errorf("%s with age %q: %v, want %v", tc.policy, tc.age, got, tc.left)
		}
	}
}
