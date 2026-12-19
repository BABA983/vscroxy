package capture

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/condition"
)

func TestRewriteEncodedConditionsThroughProxy(t *testing.T) {
	plain := []byte(`{"id":7}`)
	wire := encodedCaptureBody(t, "gzip", plain)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Wrong") != "" {
			t.Error("matched unreadable body")
		}
		if r.Header.Get("X-Mode") != "" {
			got, err := io.ReadAll(r.Body)
			if err != nil || !bytes.Equal(got, wire) || r.Header.Get("Content-Encoding") != "gzip" || len(r.Header.Values("X-Mode")) != 1 {
				t.Error("header rewrite changed body or retained extra values")
			}
			w.Header().Set("X-Seen", r.Header.Get("X-Mode"))
		}
	}))
	defer upstream.Close()
	s, _ := startServer(t)
	rule := Rule{Type: RuleRewrite, Target: fmt.Sprintf(`when: request.size = %d AND request.json.id = 7
then:
  - replace: {request.header.X-Mode: demo}
  - if: request.body:ID
    set: {response.header.X-Done: done}`, len(wire))}
	bad := Rule{Type: RuleRewrite, Target: `when: NOT request.json.id = 7 OR request.body:bad
then:
  - set: {request.header.X-Wrong: matched}`}
	if err := s.SetRules([]Rule{rule, bad}); err != nil {
		t.Fatal(err)
	}
	client := clientFor(t, s, nil)
	for _, tc := range []struct {
		body                 []byte
		encoding, seen, done string
	}{
		{wire, "gzip", "demo", "done"}, {plain, "", "", ""}, {[]byte("bad"), "gzip", "", ""}, {[]byte("bad\x00"), "", "", ""},
	} {
		req, err := http.NewRequest("POST", upstream.URL, bytes.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Encoding", tc.encoding)
		if tc.seen != "" {
			req.Header["X-Mode"] = []string{"a", "b"}
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 || resp.Header.Get("X-Seen") != tc.seen || resp.Header.Get("X-Done") != tc.done {
			t.Errorf("wrong phase matches for %q, size %d", tc.encoding, len(tc.body))
		}
	}
	if s.RuleHits(rule) != 1 || s.RuleHits(bad) != 0 {
		t.Error("expected one hit across both phases")
	}
	x := condition.Exchange{RequestSize: len(wire), RequestBody: string(plain), RequestHeader: http.Header{"x-mode": {"a"}, "X-Mode": {"b", "c"}}}
	result, err := PreviewRewrite(rule.Target, x)
	if err != nil || len(result.Changes) == 0 || result.Changes[0].Before != "3 values" || result.Changes[0].After != "1 value" || len(x.RequestHeader) != 2 {
		t.Fatal(result, err)
	}
}

func TestRewriteThroughProxy(t *testing.T) {
	const original = `{ "id":9007199254740993, "data":[{"name":"david"},{"name":"david"}] }`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Observed", r.Header.Get("X-Debug"))
		if r.Header.Get("X-Mode") != "demo" {
			t.Error("set did not add the missing header")
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, original)
	}))
	defer upstream.Close()
	host, _, _ := strings.Cut(strings.TrimPrefix(upstream.URL, "http://"), ":")
	s, _ := startServer(t)
	if err := s.SetRules([]Rule{
		{Type: RuleRewrite, Target: `when: request.host = ` + host + `
then:
  - set:
      request.header.X-Mode: demo
  - replace:
      request.header.X-Debug: "11111"
  - if:
      - request.path = /users
      - response.json.data[0].name = david
    replace:
      response.json.data[0].name: lucy
  - set:
      response.header.Content-Type: application/vnd.test+json`},
	}); err != nil {
		t.Fatal(err)
	}
	client := clientFor(t, s, nil)
	for _, tc := range []struct{ path, header, want, body string }{
		{"/users?q=1", "old", "11111", strings.Replace(original, "david", "lucy", 1)},
		{"/users/2", "old", "11111", original},
		{"/other", "", "", original},
	} {
		req, err := http.NewRequest("GET", upstream.URL+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if tc.header != "" {
			req.Header.Set("X-Debug", tc.header)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || string(body) != tc.body || resp.Header.Get("X-Observed") != tc.want || resp.Header.Get("Content-Type") != "application/vnd.test+json" {
			t.Errorf("wrong rewrite for %s: %v, body %s", tc.path, err, body)
		}
	}
}

func TestRewriteTypedValuesAndMissingFields(t *testing.T) {
	const text = `when: request.host = example.com
then:
  - replace:
      response.json.data[0]: {id: 9007199254740993, active: true, roles: [editor]}
  - replace:
      response.json.data[1]: null
  - replace:
      response.json.data[2]: missing
  - replace:
      response.json.count: "3"
  - replace:
      response.json.list: [1, false, null]`
	w, err := parseRewrite(Rule{Target: text})
	if err != nil {
		t.Fatal(err)
	}
	x := condition.Exchange{Host: "example.com", ResponseBody: `{"data":[{},1],"count":3,"list":null}`}
	var result RewriteResult
	w.apply(&x, true, &result, false)
	got := jsontext.Value(x.ResponseBody)
	if err := got.Format(jsontext.ReorderRawObjects(true)); err != nil {
		t.Fatal(err)
	}
	if result.Applied != 4 || result.Skipped != 1 || string(got) != `{"count":"3","data":[{"active":true,"id":9007199254740993,"roles":["editor"]},null],"list":[1,false,null]}` {
		t.Fatal(x.ResponseBody, result)
	}
}

func TestRewriteBoundaries(t *testing.T) {
	const prefix = "when: request.host = example.com\nthen:\n  - "
	x := condition.Exchange{Host: "example.com", Status: 500, ResponseBody: `{"data":{"id":7,"name":"david"}}`}
	result, err := PreviewRewrite(prefix+`replace:
      response.json.data: {name: lucy}
  - if: response.status >= 500
    delay: 2s`, x)
	if err != nil || result.Applied != 2 || result.Delay != 2*time.Second || strings.Join(result.Removed, ",") != "response.json.data.id" {
		t.Fatal(result, err)
	}
	for _, body := range []string{`{"data":[]}`, `{"data":[{"name":"David"}]}`, `{"data":{"0":{"name":"david"}}}`, `{"data[0].name":"david"}`, `{"data":[{"name":"david"}]}!`, `not JSON`} {
		x.ResponseBody = body
		if got, err := PreviewRewrite(prefix+"if: response.json.data[0].name = david\n    replace:\n      response.json.data[0].name: lucy", x); err != nil || got.Applied != 0 {
			t.Errorf("unexpected change: %s", body)
		}
	}
	for _, target := range []string{`set: {request.header.X-Debug: "bad\nvalue"}`, `set: {response.header.Content-Length: "0"}`, `replace: {"response.json.user[-1]": null}`, "if: response.status >= 500\n    set: {request.header.X: hi}", "delay: 2s\n    typo: 1", "delay: 2s\n---\nwhen: bad"} {
		if ValidateRules([]Rule{{Type: RuleRewrite, Target: prefix + target}}) == nil {
			t.Errorf("accepted %s", target)
		}
	}
}
