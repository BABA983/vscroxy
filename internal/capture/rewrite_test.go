package capture

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/condition"
)

func TestRewriteGuardSeesEditedOperation(t *testing.T) {
	x := condition.Exchange{Method: "POST", Operations: []string{"Original"},
		RequestHeader: http.Header{"Content-Type": {"application/json"}},
		RequestBody:   `{"query":"query Original { id }"}`}
	r, err := PreviewRewrite(`when: graphql.operation = Original
then:
  - replace: {request.json.query: "query Edited { id }"}
  - if: graphql.operation = Edited
    set: {request.header.X-Mode: changed}`, x)
	if err != nil || r.Applied != 2 {
		t.Fatal("guard used stale GraphQL metadata", err)
	}
}

func TestRewriteRequestJSONThroughProxy(t *testing.T) {
	const original = `[ {"id":9007199254740993,"data":{"old":"private-input"},"flag":0} ]`
	const want = `[ {"id":9007199254740993,"data":[true,null,3,"三"],"flag":true} ]`
	wire := encodedCaptureBody(t, "gzip", []byte(original))
	rule := Rule{Type: RuleRewrite, Target: fmt.Sprintf(`when: request.method = POST
then:
  - replace: {"request.json[0].data": [true,null,3,"三"]}
  - if: request.json[0].data[2] = 3
    replace: {"request.json[0].flag": true}
  - if: request.size = %d AND request.json[0].flag = true
    set: {request.header.X-Mode: private-output}
  - replace: {"request.json[1]": null}
  - if: request.json[0].flag = true
    set: {response.header.X-Result: success}`, len(want))}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, err := io.ReadAll(r.Body)
		if err != nil || string(got) != want || r.ContentLength != int64(len(want)) || r.Header.Get("Content-Encoding") != "" || r.Header.Get("Digest") != "" || r.Header.Get("X-Mode") != "private-output" {
			t.Error("wrong request text, headers or framing")
		}
	}))
	defer upstream.Close()
	s, _ := startServer(t)
	if err := s.SetRules([]Rule{rule}); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("POST", upstream.URL, bytes.NewReader(wire))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("Digest", "obsolete")
	x := condition.Exchange{Method: req.Method, RequestHeader: req.Header, RequestSize: len(wire), ResponseHeader: http.Header{}, ReadBody: func(response bool, _ string) (string, bool, error) {
		if response {
			t.Error("unnecessary response body read")
		}
		return original, false, nil
	}}
	result, err := PreviewRewrite(rule.Target, x)
	if err != nil || result.Applied != 4 || result.Skipped != 1 || len(result.Changes) != 5 || result.Changes[3].Reason == "" || result.Changes[0].Reason != "" || !strings.HasPrefix(result.Changes[0].After, "array") {
		t.Fatal("wrong preview", err)
	}
	if strings.Contains(fmt.Sprint(result), "private-") || len(req.Header) != 2 || len(x.ResponseHeader) != 0 || s.RuleHits(rule) != 0 {
		t.Fatal("preview leaked values or mutated the original")
	}
	data, err := json.Marshal(result)
	if err != nil || string(data) != `{"applied":4,"skipped":1,"removed":["request.json[0].data.old"]}` {
		t.Fatal("preview exposed local details")
	}
	resp, err := clientFor(t, s, nil).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("X-Result") != "success" || s.RuleHits(rule) != 1 {
		t.Error("response guard did not see the edited request or double counted it")
	}
}

func TestRewriteUnavailablePreview(t *testing.T) {
	const text = `when: request.method = POST
then:
  - if: NOT request.body:missing
    set: {request.header.X-Test: wrong}
  - replace: {request.json.id: 9}
  - delay: 1m`
	for _, x := range []condition.Exchange{
		{RequestBody: "\x00"}, {RequestBody: `{"id":1}`, RequestSize: 100},
		{ReadBody: func(bool, string) (string, bool, error) { return "", false, errors.New("private-error") }},
	} {
		x.Method = "POST"
		result, err := PreviewRewrite(text, x)
		if err != nil || result.Applied != 1 || result.Skipped != 2 || len(result.Changes) != 3 || result.Changes[0].Reason != "body unavailable" || result.Changes[1].Reason != "body unavailable" || result.Delay != time.Minute {
			t.Fatal("unavailable body was not skipped")
		}
	}
}

func TestRewritePreviewSkippedPaths(t *testing.T) {
	text := `when: NOT request.body:missing
then:
  - replace: {request.json.` + strings.Repeat("名", 100) + `: 9}
  - delay: 1s`
	result, err := PreviewRewrite(text, condition.Exchange{RequestBody: "\xff"})
	if err != nil || result.Skipped != 2 || len(result.Changes) != 2 || result.Delay != 0 {
		t.Fatal("unreadable request should skip both phases")
	}
	for _, c := range result.Changes {
		if c.Reason == "" || c.Path == "" || !utf8.ValidString(c.Path) || len(c.Path) > 160 {
			t.Error("expected a bounded path and skip reason")
		}
	}
}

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
	x := condition.Exchange{RequestSize: len(wire), RequestBody: string(plain), RequestHeader: http.Header{"Content-Encoding": {"gzip"}, "x-mode": {"a"}, "X-Mode": {"b", "c"}}}
	result, err := PreviewRewrite(rule.Target, x)
	if err != nil || len(result.Changes) == 0 || result.Changes[0].Before != "3 values" || result.Changes[0].After != "1 value" || len(x.RequestHeader) != 3 {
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
	w, err := CompileRewrite(text)
	if err != nil {
		t.Fatal(err)
	}
	x := condition.Exchange{Host: "example.com", ResponseBody: `{"data":[{},1],"count":3,"list":null}`}
	p := newRewritePlan(x, false)
	p.run(w, true)
	result := p.result
	got := jsontext.Value(p.ResponseBody)
	if err := got.Format(jsontext.ReorderRawObjects(true)); err != nil {
		t.Fatal(err)
	}
	if result.Applied != 4 || result.Skipped != 1 || string(got) != `{"count":"3","data":[{"active":true,"id":9007199254740993,"roles":["editor"]},null],"list":[1,false,null]}` {
		t.Fatal(p.ResponseBody, result)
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
