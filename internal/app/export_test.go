package app

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/csv"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/postman"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestSaveResponseBodyPreservesBytesAndRejectsIncompleteSources(t *testing.T) {
	dir := t.TempDir()
	spill := filepath.Join(dir, "spill")
	// Larger than the display and Send previews; includes invalid UTF-8,
	// NUL, CRLF and literal variable syntax, none of which is display text.
	large := bytes.Repeat([]byte("\x00\xff\r\n{{token}}"), 800_000)
	if err := os.WriteFile(spill, large, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		res  capture.Flow
		want []byte
		fail bool
	}{
		{"binary", capture.Flow{Status: 200, ResponseBody: "\x00\xff\r\n{{token}}", ResponseBodySize: 13}, []byte("\x00\xff\r\n{{token}}"), false},
		{"json without formatting", capture.Flow{Status: 400, ResponseBody: "{\"n\":1}\r\n"}, []byte("{\"n\":1}\r\n"), false},
		{"empty", capture.Flow{Status: 204}, nil, false},
		{"spilled", capture.Flow{Status: 200, ResponseBody: "preview only", ResponseBodyFile: spill, ResponseBodySize: len(large)}, large, false},
		{"no response", capture.Flow{}, nil, true},
		{"capture error", capture.Flow{Status: 200, ResponseBody: "partial", ResponseBodyError: "unexpected EOF"}, nil, true},
		{"truncated memory", capture.Flow{Status: 200, ResponseBody: "part", ResponseBodySize: 8}, nil, true},
		{"missing spill", capture.Flow{Status: 200, ResponseBody: "part", ResponseBodyFile: filepath.Join(dir, "gone"), ResponseBodySize: 8}, nil, true},
		{"short spill", capture.Flow{Status: 200, ResponseBodyFile: spill, ResponseBodySize: len(large) + 1}, nil, true},
		{"long spill", capture.Flow{Status: 200, ResponseBodyFile: spill, ResponseBodySize: len(large) - 1}, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "response.bin")
			before := []byte("previous file must survive a failed save")
			if err := os.WriteFile(path, before, 0600); err != nil {
				t.Fatal(err)
			}
			err := writeResponseBody(path, tc.res)
			if (err != nil) != tc.fail {
				t.Fatalf("save error = %v, want failure %v", err, tc.fail)
			}
			want := tc.want
			if tc.fail {
				want = before
			}
			got, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("saved bytes differ: got %d bytes, want %d; %v", len(got), len(want), err)
			}
		})
	}
	t.Run("decoded proxy response", func(t *testing.T) {
		payload := []byte("\x00\xff\r\n{{not-expanded}}")
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Encoding", "gzip")
			z := gzip.NewWriter(w)
			z.Write(payload)
			z.Close()
		}))
		defer upstream.Close()
		out := (request.Request{URL: upstream.URL}).Execute(t.Context(), requestProxy(t), request.Context{}, nil, nil)
		if out.Err != nil || out.Response == nil {
			t.Fatalf("send: %v", out.Err)
		}
		path := filepath.Join(t.TempDir(), "decoded.bin")
		if err := writeResponseBody(path, *out.Response); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(data, payload) {
			t.Fatalf("saved proxy response changed decoded bytes: %v", err)
		}
	})
}

func TestResponseDownloadName(t *testing.T) {
	for _, tc := range []struct {
		name string
		res  capture.Flow
		want string
	}{
		{"content disposition wins", capture.Flow{
			URL:            "https://api.example.com/files/fallback",
			ResponseHeader: http.Header{"Content-Type": {"text/csv"}, "Content-Disposition": {`attachment; filename="Quarterly Report"`}},
		}, "Quarterly Report.csv"},
		{"disposition keeps its extension", capture.Flow{
			URL:            "https://api.example.com/files/fallback",
			ResponseHeader: http.Header{"Content-Disposition": {`attachment; filename=export.json`}},
		}, "export.json"},
		{"url last segment", capture.Flow{
			URL:            "https://api.example.com/v1/projects/73?view=full",
			ResponseHeader: http.Header{"Content-Type": {"application/json; charset=utf-8"}},
		}, "73.json"},
		{"escaped segment", capture.Flow{
			URL:            "https://api.example.com/files/my%20report",
			ResponseHeader: http.Header{"Content-Type": {"application/pdf"}},
		}, "my report.pdf"},
		{"text type is not .asc", capture.Flow{
			URL:            "https://api.example.com/notes",
			ResponseHeader: http.Header{"Content-Type": {"text/plain"}},
		}, "notes.txt"},
		{"no type still names the file", capture.Flow{URL: "https://api.example.com/archive"}, "archive.bin"},
		{"traversal stays one name", capture.Flow{
			URL:            "https://api.example.com/",
			ResponseHeader: http.Header{"Content-Disposition": {`attachment; filename="../../etc/passwd"`}},
		}, "passwd.bin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := responseDownloadName(tc.res); got != tc.want {
				t.Fatalf("name = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResponseDownloadWritesDecodedBytes(t *testing.T) {
	body := "\x00\xff\x01PDF decoded\r\n"
	r := capture.Flow{
		Status: 200, URL: "https://api.example.com/files/report",
		ResponseHeader: http.Header{"Content-Type": {"application/pdf"}},
		ResponseBody:   body, ResponseBodySize: len(body),
	}
	path := filepath.Join(t.TempDir(), responseDownloadName(r))
	if err := writeResponseBody(path, r); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, []byte(body)) {
		t.Fatalf("saved bytes = %q, %v; want %q", got, err, body)
	}
}

func TestResponseBodySaveAvailability(t *testing.T) {
	a := snapshotApp()
	openDraft(a, a.flows[0])
	tt := newTester(t, a.view, 960, 800)
	if save, ok := tt.AccessByRole(ui.RoleButton, "Save body…"); ok && !save.Disabled {
		t.Fatal("save is available without a response")
	}
	d := a.requestDocument
	d.response = &capture.Flow{Status: 200, ResponseBody: `{"n":1}`}
	d.responseShown()
	for format := range responseFormats {
		d.responseView = format
		step(tt)
		if save, ok := tt.AccessByRole(ui.RoleButton, "Save body…"); !ok || save.Disabled {
			t.Fatalf("save is missing or disabled in response format %d", format)
		}
	}
	d.composeWaiting = true
	d.publishSend()
	step(tt)
	if _, ok := tt.Find("Save body…"); ok {
		t.Fatal("save is available while a response is pending")
	}
	a = snapshotApp()
	tt = newTester(t, a.view, 1280, 800)
	if err := tt.Click("Response pane options"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Save body…") {
		t.Fatal("capture response body menu has no save action")
	}
}

type exportFixture struct {
	name string
	data []byte
	// Markers in each explicitly selected scope, including duplicate copies.
	markers map[string][]string
}

func exportFixtures(t *testing.T) []exportFixture {
	t.Helper()
	url := "https://person:auth-password@example.test/path-to-review?token=query-secret&token=query-second#auth-fragment"
	r := request.Request{Name: "Name to review", Collection: "Collection/Folder", Method: "POST", URL: url,
		Headers: "Authorization: header-secret\nX-Custom: header-custom\nAccept: application/json\nContent-Type: application/json",
		Body:    "body-secret", Auth: request.Auth{Type: "Bearer", Token: "auth-token"},
		Pre: `throw "notes-pre"`, Post: `throw "notes-post"`, Checks: request.Checks{Status: "201", JSON: `/id = "assertion-to-review"`},
		Examples: []request.Example{{Name: "Example to review", Status: 201, Headers: "Set-Cookie: header-cookie", Body: "body-example",
			Request: request.ExampleRequest{Method: "POST", URL: url, Headers: "X-Example: header-example", Body: "body-original"}}}}
	folders := []request.Folder{
		{Path: "Collection", Description: "notes-collection", Pre: `throw "notes-root"`, Auth: request.Auth{Type: "Basic", Username: "auth-root-user", Password: "auth-root-password"}, Variables: []request.Variable{{Name: "root", Initial: "variable-root"}}},
		{Path: "Collection/Folder", Description: "notes-folder", Post: `throw "notes-folder-post"`, Auth: request.Auth{Type: "Bearer", Token: "auth-folder"}, Variables: []request.Variable{{Name: "folder", Initial: "variable-folder", Disabled: true}}},
	}
	collection, _, err := postman.WriteCollection("Collection", []request.Request{r,
		{Name: "Upload", Collection: "Collection/Folder", Method: "POST", URL: "https://example.test/upload", BodyMode: "Binary", BodyFile: "/private/body-file-path.bin"},
	}, folders)
	if err != nil {
		t.Fatal(err)
	}
	fixtures := []exportFixture{{"Postman collection", collection, map[string][]string{
		"headers": {"header-secret", "header-custom", "header-cookie", "header-example"},
		"query":   {"query-secret", "query-second"}, "auth": {"auth-password", "auth-fragment", "auth-token", "auth-root-user", "auth-root-password", "auth-folder"},
		"variables": {"variable-root", "variable-folder"}, "bodies": {"body-secret", "body-example", "body-original", "/private/body-file-path.bin"},
		"notes": {"notes-pre", "notes-post", "notes-collection", "notes-root", "notes-folder", "notes-folder-post", "assertion-to-review"},
	}}}
	for _, globals := range []bool{false, true} {
		data, err := postman.WriteEnvironment("Environment", map[string]string{"token": "variable-environment", "ordinary": "variable-ordinary"}, globals)
		if err != nil {
			t.Fatal(err)
		}
		name := "Postman environment"
		if globals {
			name = "Postman globals"
		}
		fixtures = append(fixtures, exportFixture{name, data, map[string][]string{"variables": {"variable-environment", "variable-ordinary"}}})
	}
	f := flow{id: 1, method: "POST", host: "example.test", path: "/path-to-review?token=query-secret&token=query-second", url: url,
		status: 201, reqBody: "body-request", resBody: "body-response",
		reqHeaders: "POST /path-to-review?token=query-secret&token=query-second HTTP/1.1\nAuthorization: header-formatted\nAccept: application/json",
		resHeaders: "HTTP/1.1 201 Created\nSet-Cookie: header-formatted-cookie\nContent-Type: application/json",
		reqHeader:  http.Header{"Authorization": {"header-request", "header-repeated"}, "Accept": {"application/json"}},
		respHeader: http.Header{"Set-Cookie": {"header-response"}, "Content-Type": {"application/json"}},
		reqTrailer: http.Header{"X-Trailer": {"header-request-trailer"}}, resTrailer: http.Header{"X-Trailer": {"header-response-trailer"}},
		note: "notes-note", reqError: "notes-request-error", resError: "notes-response-error", actions: []string{"notes-action"},
		debugKey: "notes-debug-key", debugRun: "notes-debug-run", conn: conn{log: "notes-log", error: "notes-connection-error"}}
	har := harFromFlows([]flow{f})
	har.Log.Entries[0].Response.RedirectURL = url
	har.Log.Entries[0].Request.Headers = append(har.Log.Entries[0].Request.Headers,
		harNameValue{Name: "Cookie", Value: "header-cookie"},
		harNameValue{Name: "x-API-key", Value: "header-key"},
		harNameValue{Name: "Proxy-Authorization", Value: "header-proxy"},
		harNameValue{Name: "X-Trace", Value: "header-trace"})
	// Cover encoded bodies too: stripping Text must also strip Encoding.
	har.Log.Entries[0].Request.PostData.Encoding = "base64"
	har.Log.Entries[0].Request.PostData.Text = base64.StdEncoding.EncodeToString([]byte("body-request"))
	harData, err := json.Marshal(har)
	if err != nil {
		t.Fatal(err)
	}
	fixtures = append(fixtures, exportFixture{"HAR", harData, map[string][]string{
		"headers": {"header-trace"}, "query": {"query-secret", "query-second"},
		"credentials": {"header-request", "header-repeated", "header-response", "header-cookie", "header-key", "header-proxy"},
		"auth":        {"auth-password", "auth-fragment"}, "bodies": {base64.StdEncoding.EncodeToString([]byte("body-request")), "body-response"},
	}})
	session := sessionFrom([]flow{f}, nil)
	session.Title, session.Notes = "notes-session-title", "notes-session-notes"
	session.Flows[0].ReqBytes = []byte("binary-request")
	session.Flows[0].ResBytes = []byte("binary-response")
	session.Frames = map[int][]sessionFrameData{1: {
		{Kind: "text", Data: "body-message", EventID: "body-event-id", EventName: "body-event-name"},
		{Kind: "binary", Payload: []byte("binary-frame"), Data: "body-preview"},
	}}
	sessionData, err := json.Marshal(session)
	if err != nil {
		t.Fatal(err)
	}
	fixtures = append(fixtures, exportFixture{"Session", sessionData, map[string][]string{
		"headers": {"header-formatted", "header-formatted-cookie", "header-request", "header-repeated", "header-response", "header-request-trailer", "header-response-trailer"},
		"query":   {"query-secret", "query-second"}, "auth": {"auth-password", "auth-fragment"},
		"bodies": {"body-request", "body-response", "body-message", "body-event-id", "body-event-name", "body-preview",
			base64.StdEncoding.EncodeToString([]byte("binary-request")), base64.StdEncoding.EncodeToString([]byte("binary-response")), base64.StdEncoding.EncodeToString([]byte("binary-frame"))},
		"notes": {"notes-note", "notes-request-error", "notes-response-error", "notes-action", "notes-debug-key", "notes-debug-run", "notes-log", "notes-connection-error", "notes-session-title", "notes-session-notes"},
	}})
	return fixtures
}

func TestExportRedactionContracts(t *testing.T) {
	for _, fixture := range exportFixtures(t) {
		t.Run(fixture.name, func(t *testing.T) {
			original := bytes.Clone(fixture.data)
			// Exercise every combination: each field is independent, not merely
			// an all-safe vs all-raw switch. This also covers all options off.
			for mask := range 64 {
				o := exportOptions{Headers: mask&1 != 0, Query: mask&2 != 0, Auth: mask&4 != 0,
					Variables: mask&8 != 0, Bodies: mask&16 != 0, ScriptsNotes: mask&32 != 0}
				out, err := redactExport(fixture.data, o)
				if err != nil {
					t.Fatalf("options %+v: %v", o, err)
				}
				if mask == 0 && !bytes.Equal(out, original) {
					t.Fatal("all-off export changed the original bytes")
				}
				selected := map[string]bool{"headers": o.Headers, "query": o.Query, "auth": o.Auth, "variables": o.Variables, "bodies": o.Bodies, "notes": o.ScriptsNotes}
				selected["credentials"] = o.Headers || o.Auth
				for scope, markers := range fixture.markers {
					for _, marker := range markers {
						if !bytes.Contains(original, []byte(marker)) {
							t.Fatalf("bad fixture: missing marker %q", marker)
						}
						if strings.Contains(string(out), marker) == selected[scope] {
							t.Fatalf("options %+v: scope %s marker %q selected=%t", o, scope, marker, selected[scope])
						}
					}
				}
				if !bytes.Equal(fixture.data, original) {
					t.Fatal("redaction mutated the input bytes")
				}
				if fixture.name == "Postman collection" || fixture.name == "HAR" || fixture.name == "Session" {
					for _, unchanged := range []string{"path-to-review", "example.test", "application/json"} {
						if !bytes.Contains(out, []byte(unchanged)) {
							t.Fatalf("removed out-of-scope content %q", unchanged)
						}
					}
				}
			}
			// The raw result is a separate allocation, not a mutable alias.
			out, _ := redactExport(fixture.data, exportOptions{})
			out[0] = '!'
			if !bytes.Equal(fixture.data, original) {
				t.Fatal("unredacted result aliases original")
			}
		})
	}
}

func TestExportPostmanBodyModesAndReimport(t *testing.T) {
	for _, mode := range []string{"Raw", "URL encoded", "Multipart", "Binary", "GraphQL"} {
		t.Run(mode, func(t *testing.T) {
			r := request.Request{Name: "Request", Collection: "Collection", URL: "{{base_url}}/a%2Fb/{{ id }}?tag=first&tag=second",
				BodyMode: mode, Body: "body-secret", Form: []request.Field{{Name: "text", Value: "body-form"}, {Name: "upload", Value: "/body-local-file", File: true}},
				BodyFile: "/body-local-file", GraphQL: request.GraphQLBody{Query: `query { body-secret }`, Variables: `{"q":"body-variable"}`},
				Checks: request.Checks{Status: "201"}}
			data, _, err := postman.WriteCollection("Collection", []request.Request{r}, nil)
			if err != nil {
				t.Fatal(err)
			}
			o := safeExportOptions()
			o.ScriptsNotes = false // Checks are scripts in Postman; retain on request.
			out, err := redactExport(data, o)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(out), "body-") || !strings.Contains(string(out), "pm.test") {
				t.Fatalf("body leaked or selected Checks lost: %s", out)
			}
			col, err := postman.ReadCollection(out)
			if err != nil || len(col.Requests) != 1 || col.Requests[0].URL != "{{base_url}}/a%2Fb/{{ id }}?tag=REDACTED&tag=REDACTED" {
				t.Fatalf("redacted collection cannot round-trip: %+v %v", col, err)
			}
		})
	}
}

func TestExportRejectsUnknownFormatsAndFuturePayloads(t *testing.T) {
	for _, data := range []string{
		`{"format":"vscroxy-regression","version":1,"request":{}}`,
		`{"version":2,"flows":[]}`,
		`{"version":1,"flows":[],"futurePayload":"hidden"}`,
		`{"version":1,"flows":[{"futurePayload":"hidden"}]}`,
		`{"log":{"entries":[],"futurePayload":"hidden"}}`,
		`not JSON`,
	} {
		if out, err := redactExport([]byte(data), safeExportOptions()); err == nil || out != nil {
			t.Fatalf("unsafe format accepted: %s, %s, %v", data, out, err)
		}
	}
}

func TestExportHeaderBlocksAndURLScopes(t *testing.T) {
	block := "X-Custom: header-first\r\nAccept: application/json\r\n folded-secret\r\nmalformed-secret\r\nX-Custom: header-second"
	out := redactExportHeaderBlock(block, safeExportOptions())
	if strings.Contains(out, "secret") || strings.Contains(out, "header-") || strings.Count(out, exportReplacement) != 2 || !strings.Contains(out, "Accept: application/json") {
		t.Fatalf("malformed/repeated headers leaked: %s", out)
	}
	for _, raw := range []string{"{{base_url}}/a%2Fb/{{ id }}?tag=one&tag=two&empty&bad=%zz", "https://u:p@example.test/path?token=one#fragment"} {
		out := redactExportURL(raw, exportOptions{Query: true})
		if strings.Contains(out, "=one") || strings.Contains(out, "=two") || strings.Contains(out, "%zz") {
			t.Fatalf("raw query leaked: %s", out)
		}
	}
}

func TestHARReviewFreezesHTTPRangesAndRechecksConsent(t *testing.T) {
	a := workspaceApp()
	a.flows = []flow{
		{id: 4, method: "GET", url: "http://example.test/orders", status: 503},
		{id: 5, kind: "tunnel"},
		{id: 6, method: "GET", url: "http://example.test/products?page=3", status: 200, resBody: "sample body",
			reqHeader:  http.Header{"Authorization": {"sample-auth"}, "X-Trace": {"sample-trace"}, "X-Amz-Signature": {"sample-signature"}},
			respHeader: http.Header{"Set-Cookie": {"sample-cookie"}, "Location": {"//user:sample-pass@example.test/next?token=sample-token"}}},
		{id: 7, method: "GET", url: "http://example.test/cart", status: 404},
	}
	a.visible = []int{0, 1, 3}
	a.chosen = ui.NewSet[int]()
	a.chosen.Add(5)
	a.chosen.Add(6)
	var queued []func()
	a.quitOnMain = func(fn func()) { queued = append(queued, fn) }
	run := a.reviewHAR(harChosen)
	// Simulate live traffic changing before the UI receives the worker result.
	a.flows[2].url = "http://example.test/later"
	a.visible, a.chosen = nil, ui.NewSet[int]()
	<-run.done
	for _, fn := range queued {
		fn()
	}
	tt := newTester(t, func() {
		c := ui.Current()
		c.SetTheme(uikit.Theme(false))
		a.exportModal()
	}, 960, 600)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		step(tt)
	}
	check := func(label string, statuses ...int) {
		t.Helper()
		if a.exportUI.reviewed || !tt.HasText(label) {
			t.Fatalf("unexpected review state for %s", label)
		}
		data, err := a.exportUI.marshal()
		if err != nil {
			t.Fatal(err)
		}
		var doc harFile
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		if len(doc.Log.Entries) != len(statuses) {
			t.Fatal("wrong HAR count")
		}
		for i, e := range doc.Log.Entries {
			if e.Response.Status != statuses[i] {
				t.Fatal("wrong capture in HAR")
			}
			if e.Response.Status == 200 {
				if !strings.Contains(e.Request.URL, "/products?") || strings.Contains(e.Request.URL, "page=3") != a.exportUI.unredacted || (e.Response.Content.Text == "sample body") != a.exportUI.unredacted {
					t.Fatal("wrong snapshot or redaction")
				}
			}
		}
	}
	check(locales.HarSaveSafe("1"), 200)
	if !tt.HasText(locales.HarOutsideFilter("1")) {
		t.Fatal("hidden selection not disclosed")
	}
	click(locales.UnderstandExportScope())
	click(locales.Filtered() + " · 2")
	check(locales.HarSaveSafe("2"), 503, 404)
	click(locales.All() + " · 3")
	check(locales.HarSaveSafe("3"), 503, 200, 404)
	click(locales.UnderstandExportScope())
	click(locales.ExportUnredacted())
	check(locales.HarSaveRaw("3"), 503, 200, 404)
	click(locales.ExportRawConsent())
	click(locales.Selection() + " · 1")
	check(locales.HarSaveRaw("1"), 200)
	click(locales.ExportUnredacted())
	check(locales.HarSaveSafe("1"), 200)
	click(locales.HarAdjustFields())
	click(locales.HeadersAndTrailers())
	check(locales.HarSaveCustom("1"), 200)
	data, err := a.exportUI.marshal()
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"sample-auth", "sample-cookie", "sample-pass", "sample-token", "sample-signature"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Errorf("custom HAR leaked %s", secret)
		}
	}
	if !bytes.Contains(data, []byte("sample-trace")) || !bytes.Contains(data, []byte("//example.test/next?token=REDACTED")) {
		t.Fatal("keeping ordinary HAR headers must still hide credentials")
	}
	click(locales.Cancel())
	if a.exportUI.har != nil {
		t.Fatal("dismissed review retained the capture")
	}
}

func TestExportReviewOwnsCopyAndRequiresFreshConsent(t *testing.T) {
	a := &app{chosen: ui.NewSet[int]()}
	data := []byte(`{"values":[]}`)
	warnings := []string{"An export warning"}
	a.reviewExport("Export variables", "variables.json", data, warnings)
	data[0], warnings[0] = '!', "changed"
	if a.exportUI.options != safeExportOptions() || a.exportUI.reviewed || a.exportUI.unredacted || a.exportUI.data[0] != '{' || a.exportUI.warnings[0] != "An export warning" {
		t.Fatalf("review did not isolate source/defaults: %+v", a.exportUI)
	}
	tt := newTester(t, func() {
		c := ui.Current()
		c.SetTheme(uikit.Theme(false))
		a.exportModal()
	}, 960, 600)
	if err := tt.Click("I understand the scope and will review the exported file before sharing"); err != nil {
		t.Fatal(err)
	}
	if !a.exportUI.reviewed {
		t.Fatal("review checkbox did not update")
	}
	if err := tt.Click("Export unredacted (include original values)"); err != nil {
		t.Fatal(err)
	}
	if !a.exportUI.unredacted || a.exportUI.reviewed {
		t.Fatal("switching to unredacted did not revoke consent")
	}
	for _, label := range []string{"Export unredacted (include original values)", "Headers, trailers and cookies", "Headers, trailers and cookies"} {
		if err := tt.Click("I understand the scope and will review the exported file before sharing"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if a.exportUI.reviewed {
			t.Fatalf("consent survived change to %s", label)
		}
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.reviewExport("Again", "variables.json", []byte(`{"values":[]}`), nil)
	step(tt)
	if a.exportUI.unredacted || a.exportUI.reviewed {
		t.Fatal("a new export reused unredacted mode or consent")
	}
}

func TestCSVExportUsesVisibleRowsAndRedaction(t *testing.T) {
	a := workspaceApp()
	a.hiddenColumns = []string{"client"}
	a.flows[0].url = "https://user:pass@api.example.com/projects?token=secret"
	a.flows[0].path = "/projects?token=secret"
	a.applyFilter()
	a.exportCSV()
	if !a.exportUI.open || a.exportUI.csv == nil || a.exportUI.title != "Export CSV" || a.exportUI.file != "vscroxy.csv" {
		t.Fatalf("export dialog = %+v", a.exportUI)
	}
	if a.exportUI.data != nil {
		t.Fatal("CSV export retained a second JSON copy")
	}
	data, err := a.exportUI.csv.csv(safeExportOptions())
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want header and two visible requests", len(rows))
	}
	for _, name := range rows[0] {
		if name == "Client" {
			t.Fatal("hidden column was exported")
		}
	}
	found := false
	for _, value := range rows[1] {
		if value == "https://api.example.com/projects?token=REDACTED" {
			found = true
		}
	}
	if !found {
		t.Fatalf("URL query or credentials were not redacted: %v", rows[1])
	}

	a.chosen.Add(2)
	a.exportChosenCSV()
	if a.exportUI.file != "vscroxy-chosen.csv" || len(a.exportUI.csv.rows) != 1 {
		t.Fatalf("chosen CSV export = %q with %d rows", a.exportUI.file, len(a.exportUI.csv.rows))
	}
}

func TestCSVExportRejectsTooManyRows(t *testing.T) {
	a := workspaceApp()
	flows := make([]flow, csvExportRowLimit+1)
	a.exportCSVFlows(flows, "vscroxy.csv")
	if a.exportUI.open {
		t.Fatal("oversized CSV export opened a dialog")
	}
	a.mu.Lock()
	message := a.message
	a.mu.Unlock()
	if !strings.Contains(message, "limited to 10000") {
		t.Fatalf("notice = %q", message)
	}
}
