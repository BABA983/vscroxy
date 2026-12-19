package condition

import (
	"net/http"
	"testing"
)

func TestMatch(t *testing.T) {
	x := Exchange{Host: "XXX.com:443", Method: "POST", Path: "/orders", Status: 500, RequestHeader: http.Header{"Content-Type": {"image/jpeg"}}, ResponseHeader: http.Header{"content-type": {"text/plain", "application/JSON"}}, ResponseBody: `{"data":[{"name":"david","id":7},{"name":"David"}],"ok":false,"none":null}`, RequestBody: `["42819"]`}
	for q, want := range map[string]bool{
		`request.host = xxx.com`: true, `request.host = *.xxx.com`: false, `response.header.Content-Type:image`: false, `response.header.Content-Type:json`: true, `body:42819`: true, `response.body:42819`: false, `request.json[0] = "42819"`: true,
		`response.json.data[0].name = david`: true, `response.json.data[1].name = david`: false, `response.json.data[0].id = "7"`: false, `response.json.data[0].id = 7`: true, `response.json.ok = false`: true, `response.json.none = null`: true, `response.json.absent = null`: false,
		`request.method = GET OR request.method = POST AND NOT request.path = /orders`: false, `(request.method = GET OR request.method = POST) AND NOT request.path = /health`: true, `response.status >= 500`: true, `response.status > 500`: false,
	} {
		e, err := Parse(q)
		if err != nil {
			t.Fatal(q, err)
		}
		got, err := e.Match(x)
		if err != nil || got != want {
			t.Errorf("%s = %v, %v", q, got, err)
		}
	}
	e, err := Parse("request.method = GET OR request.method = POST", "NOT request.path = /health", "response.status >= 500")
	if err != nil || !e.NeedsResponse() || e.NeedsBody() {
		t.Fatal(err)
	}
	x.Status = 499
	if ok, _ := e.Match(x); ok {
		t.Fatal("OR escaped its list item")
	}
	for _, h := range []string{"xxx.com", "api.xxx.com", "v2.api.xxx.com", "notxxx.com"} {
		x.Host = h
		e, _ := Parse("request.host = xxx.com OR request.host = *.xxx.com")
		if ok, _ := e.Match(x); ok != (h != "notxxx.com") {
			t.Error(h)
		}
	}
}

func TestUsesField(t *testing.T) {
	e, err := Parse(`NOT (note:color OR response.header.Content-Type:image)`, `body:order`)
	if err != nil {
		t.Fatal(err)
	}
	if !e.UsesField("note") || !e.UsesField("response.header.") || !e.UsesField("body") || e.UsesField("color") {
		t.Fatal("dependencies must include nested fields, not their values")
	}
}

func TestInvalid(t *testing.T) {
	for _, s := range []string{"", "status:500", "host:a", "request.host := a", "request.method = GET OR", "(request.path = /", "response.json.a[-1] = 2", "response.status >= x", "request.body.foo:a", "request.header.:foo"} {
		if _, err := Parse(s); err == nil {
			t.Error(s)
		}
	}
}
