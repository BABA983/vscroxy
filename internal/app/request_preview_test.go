package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestRequestPreviewFollowsOnlyThisSend(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/orders" || r.Header.Get("X-Step") != "sent" || r.Header.Get("Authorization") != "Bearer test-only" {
			t.Error("origin did not receive the resolved URL, script header and inherited auth")
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	a := workspaceApp()
	a.srv = requestProxy(t)
	a.flows = nil
	a.folders = []request.Folder{{Path: "Shop", Variables: []request.Variable{{Name: "resource", Initial: "orders"}}, Auth: request.Auth{Type: "Bearer", Token: "test-only"}}}
	a.addDocument(savedRequest{Collection: "Shop", Method: "GET", URL: server.URL + "/{{resource}}", Auth: request.Auth{Type: request.AuthInherit}, Pre: `pm.request.headers.upsert("X-Step", "sent")`}, "")
	d := a.requestDocument
	tt := newTester(t, a.view, 1560, 900)
	setLocale(t, tt, "en-US")
	step(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		step(tt)
	}
	click(locales.RequestPreview())
	if !tt.HasText("GET "+server.URL+"/orders") || !tt.HasText(locales.NotSentYet()) || hits.Load() != 0 || d.sentSet {
		t.Fatal("preview did not resolve offline")
	}
	click(locales.EditRequest())
	if d.composeTab != composeTabHeaders {
		t.Fatal("did not return to the editor")
	}
	click(locales.RequestPreview())
	sendHintRequest(t, a, tt, d)
	if hits.Load() != 1 || !tt.HasText(locales.PreviewNoCapture()) || !strings.Contains(strings.Join(tt.Texts(), "\n"), "+ X-Step") {
		t.Fatal("client evidence missing or incorrectly attributed to the proxy")
	}
	select {
	case f := <-a.srv.Flows():
		if f.DebugRun != d.sentRun || f.RequestHeader.Get("X-Step") != "sent" {
			t.Fatal("wrong proxy exchange")
		}
		a.pending = append(a.pending, f)
		a.drain()
	case <-time.After(3 * time.Second):
		t.Fatal("no proxy exchange")
	}
	d.setURL(server.URL + "/other")
	step(tt)
	if !tt.HasText(locales.PreviewProxy()) || !strings.Contains(strings.Join(tt.Texts(), "\n"), "URL · "+locales.PreviewChanged()) {
		t.Fatal("editing lost the last send")
	}
	click(locales.CheckRequestCredentials())
	if d.composeTab != composeTabAuth || hits.Load() != 1 {
		t.Fatal("401 must navigate without retrying")
	}
	click(locales.RequestPreview())
	click(locales.CaptureNumber(a.flows[0].id))
	if a.page != pageLive || a.pickedID != a.flows[0].id {
		t.Fatal("did not inspect linked capture")
	}
}

func TestRequestPreviewMasksInputsAndRejectsUnrelatedCaptures(t *testing.T) {
	a := workspaceApp()
	a.globals = map[string]string{"token": "private-value"}
	a.addDocument(savedRequest{Method: "POST", URL: "https://private-user:private-pass@example.test/{{token}}/:password?private-bare&key=private-query#private-fragment", PathVariables: []request.Field{{Name: "password", Value: "private-path"}}, Headers: "Authorization: private-header", Body: "private-body"}, "")
	d := a.requestDocument
	d.sentSet, d.sentRun = true, "current"
	a.flows = []flow{{id: 1, url: d.composeURL, debugRun: "other"}, {id: 2, debugRun: d.sentRun, kind: "connect"}}
	tt := newTester(t, func() { a.requestPreview(ui.Untrack(ui.Current().Theme), d) }, 640, 900)
	tt.Frame()
	if strings.Contains(strings.Join(tt.Texts(), "\n"), "private-") || !tt.HasText(locales.PreviewNoClient()) || !tt.HasText(locales.PreviewNoCapture()) {
		t.Fatal("sensitive preview or unverified attribution")
	}
	step(tt)
	before := tt.Stats()
	for range 10 {
		step(tt)
	}
	if made := tt.Stats().Made - before.Made; made != 0 {
		t.Fatalf("unchanged preview made %d elements", made)
	}
	d.response = &capture.Flow{Method: "POST", URL: "https://example.test/private-script", RequestHeader: http.Header{"X-Step": {"private-script-header"}}, RequestBody: "private-result", RequestBodySize: 14}
	d.experimentID = 7
	a.experiments.log.Records = []experimentRecord{{ID: 7, RunKey: d.sentRun, Wire: []sessionFlow{{ID: 99, DebugRun: d.sentRun, Method: "POST", URL: d.response.URL, ReqHeader: http.Header{"X-Step": {"private-proxy-header"}}}}}}
	d.publishSend()
	step(tt)
	text := strings.Join(tt.Texts(), "\n")
	if strings.Contains(text, "private-") || !strings.Contains(text, "Δ X-Step") || !strings.Contains(text, locales.CaptureNumber(99)) {
		t.Fatal("retained wire evidence missing or unmasked")
	}
}
