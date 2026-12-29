package app

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestResponseHintOpensFreshness(t *testing.T) {
	for _, editor := range []bool{false, true} {
		a := snapshotApp()
		headers := http.Header{"Cache-Control": {"max-age=60"}, "Age": {"12"}}
		a.flows[0].respHeader = headers
		tt := newTester(t, a.view, 1280, 800)
		if editor {
			openEditorResponse(t, tt, a)
			d := a.requestDocument
			d.response = &capture.Flow{Method: "GET", Status: 200, ResponseHeader: headers, ResponseBody: "test"}
			d.responseTab = resViewBody
			d.responseShown()
		}
		step(tt)
		tt.Frame()
		if err := tt.Click(locales.LearnFresh("48")); err != nil {
			t.Fatalf("editor=%v: %v", editor, err)
		}
		tt.Frame()
		if !tt.HasText(locales.LearnWhy()) || !tt.HasText(locales.FindingCalculated()) || !tt.HasText(locales.CacheDecision()) {
			t.Fatalf("editor=%v: hint did not open the cache explanation", editor)
		}
		if err := tt.Click(locales.Back() + " · " + locales.Body()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText(locales.LearnFresh("48")) {
			t.Fatal("did not return to the body")
		}
	}
}

func TestCacheHintDoesNotAssumeAgeOrStorage(t *testing.T) {
	r := &capture.Flow{Method: "GET", Status: 200, ResponseHeader: http.Header{}}
	if _, text := responseLesson(r); text != "" {
		t.Fatal(text)
	}
	r.ResponseHeader.Set("Cache-Control", "max-age=60")
	if _, text := responseLesson(r); text != locales.LearnLifetime("60") {
		t.Fatal(text)
	}
	r.ResponseHeader.Set("Age", "60")
	if _, text := responseLesson(r); text != locales.LearnStale("60") {
		t.Fatal(text)
	}
	r.ResponseHeader.Set("Cache-Control", "no-store, max-age=90")
	if _, text := responseLesson(r); text != locales.LearnStore() {
		t.Fatal(text)
	}
}

func TestResponseHeaderInsightRoundTrip(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	openEditorResponse(t, tt, a)
	r := a.requestDocument.response
	r.URL = "https://shop.example/items"
	r.ResponseHeader["Set-Cookie"] = []string{"broken", "theme=private-one; Path=/", "locale=private-two; Path=/shop"}
	r.ResponseHeader.Set("Content-Encoding", "gzip")
	r.RequestHeader = http.Header{"Accept-Encoding": {"gzip, br"}}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("Response pane: Headers")
	for _, topic := range []string{locales.NegotiationTitle(), locales.TransferTitle()} {
		if _, ok := tt.Find("Content-Encoding · " + topic); !ok {
			t.Fatalf("missing encoding link to %s", topic)
		}
	}
	click(locales.SearchResponseHeaders())
	tt.Type("set-cookie")
	tt.Frame()
	click("Set-Cookie · " + locales.CookieScopeTitle() + " #2")
	if !tt.HasText("locale="+locales.MaskedValue()) || !tt.HasText("/shop") || strings.Contains(strings.Join(tt.Texts(), " "), "private-") {
		t.Fatal("did not pin and expand the second valid cookie safely")
	}
	click(locales.Back() + " · " + locales.ResponseHeadersLabel())
	if !tt.HasText(locales.ResponseHeadersCount(3)) || a.requestDocument.responseTab != resViewHeaders {
		t.Fatal("lost response header search on return")
	}
}

func TestCapturedHeaderInsightOpensRule(t *testing.T) {
	a := workspaceApp()
	a.flows[0].reqHeader.Set("Origin", "https://shop.example")
	a.flows[0].respHeader.Set("Access-Control-Allow-Origin", "*")
	a.inspect.tab[1], a.inspect.ready = resViewHeaders, true
	tt := newTester(t, a.view, 1280, 800)
	step(tt)
	if err := tt.Click("Access-Control-Allow-Origin · CORS"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.CorsOriginRule()) || a.inspect.tab[1] != resViewInsights {
		t.Fatal("did not open the matching CORS rule")
	}
}

func TestPreferenceLabel(t *testing.T) {
	for _, tc := range []struct{ field, offered, actual, want string }{
		{"Accept", "*/*, application/*;q=0.4", "application/json", "q=0.4"},
		{"Accept", `text/plain, text/plain;profile="A,B";q=0.3`, `text/plain;profile="A,B"`, "q=0.3"},
		{"Accept", "text/*, text/plain;q=0", "text/plain; charset=utf-8", locales.NegotiationExcluded()},
		{"Accept-Language", "zh;q=0.7, zh-Hant;q=0.2", "zh-Hant-TW", "q=0.2"},
		{"Accept-Language", "en", "eng", locales.NegotiationOutside()},
		{"Accept-Encoding", "br, *;q=0", "identity", locales.NegotiationExcluded()},
		{"Accept-Encoding", "br, gzip", "identity", locales.NegotiationImplicit()},
		{"Accept-Encoding", "*, gzip;q=0", "GZIP", locales.NegotiationExcluded()},
		{"Accept-Encoding", "gzip;q=1.1", "gzip", locales.Unknown()},
		{"Accept-Encoding", "gzip;q=1, gzip;q=0", "gzip", locales.Unknown()},
		{"Accept-Encoding", "gzip", "gzip, br", locales.Unknown()},
	} {
		if got := preferenceLabel(tc.field, tc.offered, tc.actual); got != tc.want {
			t.Errorf("%s: %s → %s = %s, want %s", tc.field, tc.offered, tc.actual, got, tc.want)
		}
	}
}

func TestTransferInsights(t *testing.T) {
	for _, tc := range []struct {
		name          string
		wire, decoded int
		binary        bool
		want          string
	}{
		{"compressed", 250, 1000, false, locales.TransferSaving() + " 75.0%"},
		{"larger", 125, 100, false, locales.TransferGrowth() + " 25.0%"},
		{"undecoded", 50, 300, true, locales.TransferUnknown()},
		{"raw count only", 50, 50, false, locales.TransferUnknown()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := capture.Flow{Status: 200, Method: "GET", ResponseHeader: http.Header{"Content-Encoding": {"gzip"}, "Transfer-Encoding": {"chunked"}}, ResponseBody: "preview", Bytes: tc.wire, ResponseBodySize: tc.decoded, ResponseBodyBinary: tc.binary}
			tt := newTester(t, func() {
				c := ui.Current()
				c.SetTheme(uikit.Theme(false))
				new(app).responseInsights(&r, 480, insightJump{})
			}, 480, 440)
			if err := tt.Click(locales.TransferTitle()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if texts := tt.Texts(); !slices.Contains(texts, tc.want) || !slices.Contains(texts, locales.TransferChunks()) {
				t.Fatal(texts)
			}
			if tc.want == locales.TransferUnknown() && tt.HasText(locales.InsightCalculation()) {
				t.Fatal("offered a calculation without comparable sizes")
			}
			if tc.name == "larger" {
				if err := tt.Click(locales.InsightCalculation()); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if !tt.HasText("25 ÷ 100 × 100 ≈ 25.0%") {
					t.Fatal(tt.Texts())
				}
			}
		})
	}
}

func TestResponseInsightsUseFinalExchange(t *testing.T) {
	steps := []capture.RedirectStep{{Method: "POST", URL: "https://shop.example/cart", Status: 303}, {Method: "GET", URL: "https://api.example/new/items", Status: 200}}
	res := http.Header{"Set-Cookie": {"theme=private-value; Max-Age=60; Expires=Wed, 21 Oct 2015 07:28:00 GMT", "theme=; Path=/; Max-Age=0"}}
	tt := newTester(t, func() {
		c := ui.Current()
		c.SetTheme(uikit.Theme(false))
		new(app).responseInsights(&capture.Flow{Method: "POST", URL: steps[0].URL, Status: 200, ResponseHeader: res, Redirects: steps}, 520, insightJump{})
	}, 520, 550)
	var texts []string
	for _, button := range []string{locales.Redirects(), locales.CookieScopeTitle()} {
		if err := tt.Click(button); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		texts = append(texts, tt.Texts()...)
	}
	for _, want := range []string{"303 → 200", "POST", "GET", locales.RedirectOriginChange(), "Max-Age · 60 s", locales.CookieRemoval()} {
		if !slices.Contains(texts, want) {
			t.Fatalf("missing %s: %v", want, texts)
		}
	}
	all := strings.Join(texts, " ")
	if strings.Contains(all, "private-value") || !strings.Contains(all, "api.example/new  ·") {
		t.Fatal(texts)
	}
}

func TestInsightTilesOpenFromTheBottomOfTheRow(t *testing.T) {
	a := snapshotApp()
	f := &a.flows[0]
	f.reqHeader.Set("Origin", "https://site.example")
	f.respHeader.Set("Content-Encoding", "gzip")
	f.respHeader.Set("Cache-Control", "no-store")
	f.respHeader.Set("Access-Control-Allow-Origin", "*")
	a.inspect.tab[1] = resViewInsights
	tt := newLayoutTester(t, a.view, 1560, 960)
	step(tt)
	tt.Frame()
	rest := tt.Image()
	short := layoutRect(t, tt, rest, locales.NegotiationTitle())
	tall := layoutRect(t, tt, rest, "CORS")
	if short.Y != tall.Y || short.H != tall.H {
		t.Fatalf("unequal card targets: %+v %+v", short, tall)
	}
	bottom := ui.Point{X: short.X + short.W/2, Y: tall.Y + tall.H - 4}
	tt.MoveTo(bottom)
	tt.Frame()
	hover := tt.Image()
	x, y := int(bottom.X), int(bottom.Y)
	other := int(tall.X + tall.W/2)
	if rest.RGBAAt(x, y) == hover.RGBAAt(x, y) || rest.RGBAAt(other, y) != hover.RGBAAt(other, y) {
		t.Fatalf("only the hovered card should repaint at y=%d: %v → %v, CORS %v → %v", y,
			rest.RGBAAt(x, y), hover.RGBAAt(x, y), rest.RGBAAt(other, y), hover.RGBAAt(other, y))
	}
	tt.ClickAt(bottom)
	tt.Frame()
	if !tt.HasText(locales.InsightEvidence()) {
		t.Fatal("clicking below the summary did not open the insight")
	}
}

func TestInsightNavigationKeepsLayerAndFiltersEvidence(t *testing.T) {
	r := capture.Flow{Method: "GET", URL: "https://shop.example", Status: 200,
		RequestHeader: http.Header{"Accept": {"application/json"}},
		ResponseHeader: http.Header{
			"Cache-Status": {`upper; hit; detail="private-detail", lower; fwd=miss`},
			"Content-Type": {"application/json"}, "Set-Cookie": {"theme=private-cookie"},
		},
	}
	tt := newTester(t, func() {
		c := ui.Current()
		c.SetTheme(uikit.Theme(true))
		new(app).responseInsights(&r, 340, insightJump{})
	}, 340, 590)
	for _, step := range []struct{ click, want, absent string }{
		{locales.CacheLayerIndex("2"), "miss · " + locales.CacheForwarded(), locales.FieldHit()},
		{locales.CacheDecision(), locales.CacheChain(), "private-detail"},
		{locales.InsightEvidence(), "Cache-Status", "Content-Type"},
		{locales.Back(), locales.CacheChain(), "private-detail"},
		{locales.Overview(), "miss · " + locales.CacheForwarded(), locales.FieldHit()},
		{locales.NegotiationTitle(), "q=1", "Set-Cookie"},
		{locales.InsightEvidence(), "Accept", "Cache-Status"},
	} {
		if err := tt.Click(step.click); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		text := strings.Join(tt.Texts(), " ")
		if !strings.Contains(text, step.want) || strings.Contains(text, step.absent) || strings.Contains(text, "private-") {
			t.Fatalf("after %s: %s", step.click, text)
		}
	}
}

func TestRedirectDeclaration(t *testing.T) {
	base, _ := url.Parse("https://shop.example/store/items")
	for raw, want := range map[string]string{"../catalog?q=hidden#x": "https://shop.example/catalog", "//cdn.example/assets": "https://cdn.example/assets", "file:///items": "", "": "", "%zz": ""} {
		got := ""
		if u := redirectAddress(base, raw); u != nil {
			got = u.String()
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", raw, got, want)
		}
	}
	tt := newTester(t, func() {
		c := ui.Current()
		c.SetTheme(uikit.Theme(false))
		new(app).responseInsights(&capture.Flow{Method: "PUT", URL: base.String(), Status: 307, ResponseHeader: http.Header{"Location": {"../catalog"}}}, 380, insightJump{})
	}, 380, 300)
	if err := tt.Click(locales.Redirects()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if texts := tt.Texts(); !slices.Contains(texts, locales.RedirectProposed()) || slices.Contains(texts, locales.RedirectObserved()) || !slices.Contains(texts, "https://shop.example/catalog") {
		t.Fatal(texts)
	}
}
