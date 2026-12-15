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

func TestCORSResponseModes(t *testing.T) {
	req := http.Header{"Origin": {"https://shop.example"}}
	res := http.Header{"Access-Control-Allow-Origin": {"*"}, "Access-Control-Allow-Credentials": {"true"}}
	const target = "https://api.example/items"
	if a := analyzeCORS("GET", "https://shop.example:443/items", 200, req, res); a.stage != "" {
		t.Fatal(a)
	}
	if a := analyzeCORS("GET", target, 200, nil, res); a.description != locales.CorsNoOrigin() || len(a.rules) != 0 {
		t.Fatal(a)
	}
	tt := newTester(t, func() {
		c := ui.Current()
		c.SetTheme(uikit.Theme(false))
		new(app).responseInsights(c.Theme(), &capture.Flow{Method: "GET", URL: target, Status: 403, RequestHeader: req, ResponseHeader: res}, 540, insightJump{})
	}, 540, 500)
	if !slices.Contains(tt.Texts(), locales.CorsDepends()) {
		t.Fatal(tt.Texts())
	}
	for _, button := range []string{"CORS", "Allow-Origin", locales.CorsWithCredentials(), locales.InsightEvidence(), locales.Back()} {
		if err := tt.Click(button); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if !slices.Contains(tt.Texts(), locales.CorsOriginRule()) || slices.Contains(tt.Texts(), "—") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click(locales.CorsWithCredentials() + " · Allow-Credentials"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.CorsCredentialsRule()) {
		t.Fatal(tt.Texts())
	}
	if err := tt.Hover("Allow-Origin"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Access-Control-Allow-Origin") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Hover(locales.Overview()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.ResponseHeadersLabel() + " · Access-Control-Allow-Credentials"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Access-Control-Allow-Credentials") || tt.HasText("Access-Control-Allow-Origin") {
		t.Fatal(tt.Texts())
	}
	res.Add("Access-Control-Allow-Origin", "*")
	if analyzeCORS("GET", target, 200, req, res).rules[0].plain {
		t.Error("accepted duplicate origins")
	}
}

func TestCORSPreflight(t *testing.T) {
	req := http.Header{"Origin": {"https://shop.example"}, "Access-Control-Request-Method": {"PUT"}, "Access-Control-Request-Headers": {"x-version, authorization"}}
	res := http.Header{"Access-Control-Allow-Origin": {"https://shop.example"}, "Access-Control-Allow-Methods": {"put"}, "Access-Control-Allow-Headers": {"*"}, "Access-Control-Allow-Credentials": {"True"}}
	check := func(status int, want [][2]bool) {
		t.Helper()
		a := analyzeCORS("OPTIONS", "https://api.example", status, req, res)
		var got [][2]bool
		for _, r := range a.rules {
			got = append(got, [2]bool{r.plain, r.credentialed})
		}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	check(403, [][2]bool{{false, false}, {true, true}, {false, false}, {false, false}, {true, false}})
	res.Set("Access-Control-Allow-Methods", "*")
	res.Add("Access-Control-Allow-Headers", "Authorization")
	res.Set("Access-Control-Allow-Credentials", "true")
	check(204, [][2]bool{{true, true}, {true, true}, {true, false}, {true, false}, {true, true}})
	res.Set("Access-Control-Allow-Methods", "PUT")
	res.Add("Access-Control-Allow-Headers", "X-Version")
	check(200, [][2]bool{{true, true}, {true, true}, {true, true}, {true, true}, {true, true}})
}
