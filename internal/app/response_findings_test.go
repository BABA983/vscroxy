package app

import (
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestGraphQLInsightRoutes(t *testing.T) {
	const body = `{"data":{"orders":[{"price":null}]},"errors":[{"message":"private-message","path":["orders",0,"price"]}]}`
	for _, editor := range []bool{false, true} {
		name := "capture"
		if editor {
			name = "editor"
		}
		t.Run(name, func(t *testing.T) {
			a := workspaceApp()
			f := &a.flows[0]
			f.url, f.resBody = "https://shop.example/graphql", body
			tt := newTester(t, a.view, 1560, 960)
			if editor {
				openEditorResponse(t, tt, a)
				r := a.requestDocument.response
				r.Method, r.URL, r.Status, r.ResponseBody = "GET", f.url, 200, body
			}
			step(tt)
			tt.Frame()
			for _, label := range []string{locales.ResponsePanePrefix(locales.ProtocolInsights()), "GraphQL", locales.FindingEvidence()} {
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if strings.Contains(strings.Join(tt.Texts(), " "), "private-message") {
					t.Fatal("exposed error message")
				}
			}
			if !strings.Contains(strings.Join(tt.Texts(), " "), "orders[0].price") {
				t.Fatal("missing error path")
			}
		})
	}
}

func TestFindingEvidence(t *testing.T) {
	token := "e30." + base64.RawURLEncoding.EncodeToString([]byte(`{"exp":1735689600,"sub":"private-id"}`)) + ".YQ"
	for _, tc := range []struct {
		name                    string
		status                  int
		headers                 http.Header
		title, detail, evidence string
	}{
		{"limit", 429, http.Header{"Retry-After": {"45"}}, locales.FindingRate(), locales.FindingWait("45"), "45"},
		{"no delay", 429, http.Header{}, locales.FindingRate(), locales.FindingNoWait(), "HTTP 429"},
		{"date", 503, http.Header{"Retry-After": {"Wed, 01 Jan 2025 00:01:12 GMT"}, "Date": {"Wed, 01 Jan 2025 00:00:00 GMT"}}, locales.FindingRetry(), locales.FindingWait("72"), "Retry-After"},
		{"challenge", 401, http.Header{"Www-Authenticate": {`Bearer realm="private-realm"`}, "Date": {"Wed, 01 Jan 2025 00:00:00 GMT"}}, locales.Authentication(), locales.FindingExpired(), locales.MaskedValue()},
		{"missing", 401, http.Header{}, locales.Authentication(), locales.FindingNoChallenge(), "HTTP 401"},
		{"proxy", 407, http.Header{"Proxy-Authenticate": {"Basic private-param"}}, locales.Authentication(), "Basic", locales.MaskedValue()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := capture.Flow{Method: "GET", Status: tc.status, ResponseHeader: tc.headers}
			if tc.name == "challenge" {
				r.RequestHeader = http.Header{"Authorization": {"Bearer " + token}}
			}
			tt := newTester(t, func() { new(app).responseInsights(ui.Current().Theme(), &r, 340, insightJump{}) }, 340, 600)
			for _, step := range []struct{ label, want string }{{tc.title, tc.detail}, {locales.FindingEvidence(), tc.evidence}, {locales.Back(), locales.LearnMore()}, {locales.Overview(), tc.title}} {
				if err := tt.Click(step.label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				text := strings.Join(tt.Texts(), " ")
				if strings.Contains(text, "private-") || strings.Contains(text, token) {
					t.Fatal("exposed credential")
				}
				if !strings.Contains(text, step.want) {
					t.Fatalf("after %s, missing %s in %s", step.label, step.want, text)
				}
			}
		})
	}
}

func TestFindingBoundaries(t *testing.T) {
	r := capture.Flow{Method: "GET", URL: "https://example.com/graphql", Status: 200, ResponseBody: `{"data":{},"errors":[{"message":"oops"}]}`}
	for _, mutate := range []func(*capture.Flow){func(r *capture.Flow) { r.ResponseBodyFile = "missing" }, func(r *capture.Flow) { r.ResponseBodyBinary = true }, func(r *capture.Flow) { r.ResponseBodyError = "truncated" }, func(r *capture.Flow) { r.ResponseBodySize = 4096 }} {
		x := r
		mutate(&x)
		cards, _ := responseTopics(uikit.Theme(false), &x)
		if len(cards) == 0 || cards[0].summary != locales.FindingGraphUnknown() {
			t.Fatal("used partial body")
		}
	}
	r.RequestHeader = http.Header{"Authorization": {"Bearer a.b.c"}}
	r.Redirects = []capture.RedirectStep{{Method: "GET", URL: "https://example.com/items", Status: 200}}
	cards, _ := responseTopics(uikit.Theme(false), &r)
	for _, c := range cards {
		if c.finding != nil {
			t.Fatal("borrowed pre-redirect evidence")
		}
	}
}
