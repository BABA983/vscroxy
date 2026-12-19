package app

import (
	"net/http"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestExchangeTopicLinks(t *testing.T) {
	for _, tc := range []struct{ field, value, title, detail string }{
		{"Connection", "close", locales.ReuseTitle(), locales.HttpFieldConnection()},
		{"Content-Range", "bytes 200-499/1000", locales.RangeTitle(), locales.HttpFieldContentRange()},
		{"Cross-Origin-Resource-Policy", "same-site", locales.BrowserPolicies(), locales.PolicySite()},
		{"Etag", `W/"v2"`, locales.ConditionTitle(), locales.FieldWeakTag()},
	} {
		for _, entry := range []string{"capture", "editor"} {
			t.Run(entry+"/"+tc.field, func(t *testing.T) {
				a := workspaceApp()
				req := http.Header{"If-Match": {`"v1"`}, "Range": {"bytes=200-499"}}
				res := http.Header{tc.field: {tc.value}}
				f := &a.flows[0]
				f.reqHeader, f.respHeader, f.status = req, res, 206
				f.conn.proto, f.conn.flows, f.resProto = "HTTP/2.0", 1, "HTTP/1.1"
				f.timing = &capture.Timing{Reused: true}
				a.inspect.tab[1], a.inspect.ready = resViewHeaders, true
				tt := newTester(t, a.view, 1280, 800)
				step(tt)
				click := func(label string) {
					t.Helper()
					if err := tt.Click(label); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
				}
				if entry == "editor" {
					openEditorResponse(t, tt, a)
					r := a.requestDocument.response
					r.Method, r.Status, r.RequestHeader, r.ResponseHeader = "GET", 206, req, res
					click("Response pane: Headers")
				}
				click(tc.field + " · " + tc.title)
				if !tt.HasText(tc.detail) {
					t.Fatalf("missing expanded rule: %s", tc.detail)
				}
				if tc.field == "Connection" && entry == "capture" && (!tt.HasText("HTTP/2.0 → HTTP/1.1") || !tt.HasText(locales.ReuseServer()+" · "+locales.ReuseObserved())) {
					t.Fatal("lost transport observations")
				}
				if tc.field == "Content-Range" && !tt.HasText("200–499 B · 30.0%") {
					t.Fatal("missing byte map")
				}
				click(locales.Back() + " · " + locales.ResponseHeadersLabel())
				if _, ok := tt.Find(tc.field + " · " + tc.title); !ok {
					t.Fatal("did not return to headers")
				}
			})
		}
	}
}

func TestExchangeTopicsUseFinalRequest(t *testing.T) {
	first, _ := http.NewRequest("GET", "http://example.org", nil)
	first.Header.Set("If-Match", `"old"`)
	last, _ := http.NewRequest("GET", "https://example.org", nil)
	last.Response = &http.Response{StatusCode: 301, Request: first}
	last.Header.Set("Range", "bytes=10-")
	last.Header.Set("If-Range", `"new"`)
	last.Header.Set("If-Unmodified-Since", "Tue, 03 Jun 2025 00:00:00 GMT")
	r := &capture.Flow{Status: 200, RequestHeader: first.Header, Redirects: capture.RedirectTrace(&http.Response{Request: last, StatusCode: 200})}
	tt := newTester(t, func() {
		c := ui.Current()
		c.SetTheme(uikit.Theme(false))
		new(app).responseInsights(c.Theme(), r, 340, insightJump{})
	}, 340, 520)
	for _, label := range []string{locales.RangeTitle(), locales.Overview(), locales.ConditionTitle()} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if label == locales.RangeTitle() && !tt.HasText(locales.RangeFull()+" "+locales.RangeValidator()) {
			t.Fatal(tt.Texts())
		}
	}
	if tt.HasText("If-Match") || !tt.HasText("If-Unmodified-Since") {
		t.Fatal(tt.Texts())
	}
}
