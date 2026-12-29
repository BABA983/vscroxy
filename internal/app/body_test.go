package app

import (
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestContentType(t *testing.T) {
	structured := flow{respHeader: http.Header{"Content-Type": {"Image/PNG; charset=binary"}}}
	if got := structured.contentType(true); got != "image/png" {
		t.Errorf("structured = %q, want image/png", got)
	}
	formatted := flow{resHeaders: "HTTP/1.1 200 OK\nContent-Type: text/html; charset=utf-8\n"}
	if got := formatted.contentType(true); got != "text/html" {
		t.Errorf("formatted = %q, want text/html", got)
	}
	request := flow{reqHeaders: "GET / HTTP/1.1\nContent-Type: application/json\n"}
	if got := request.contentType(false); got != "application/json" {
		t.Errorf("request = %q, want application/json", got)
	}
	if got := (flow{}).contentType(true); got != "" {
		t.Errorf("empty = %q, want empty", got)
	}
}

func TestBodyReadsSpillFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "body.bin")
	if err := os.WriteFile(path, []byte("whole body"), 0o600); err != nil {
		t.Fatalf("write spill file: %v", err)
	}
	f := flow{resBody: "head", resFile: path, resSize: 10}
	if got := f.body(true); got != "whole body" {
		t.Errorf("spilled body = %q, want the file's", got)
	}
	f.resFile = filepath.Join(t.TempDir(), "gone.bin")
	if got := f.body(true); !strings.HasPrefix(got, "head") || !strings.Contains(got, "gone") {
		t.Errorf("missing file = %q, want the head and a note", got)
	}
	if got := (flow{resBody: "inline"}).body(true); got != "inline" {
		t.Errorf("inline body = %q, want inline", got)
	}
}

func TestParseJSON(t *testing.T) {
	parsed := parseJSON(`{"z":[9007199254740993,1.2300e+09],"a":true}`)
	if len(parsed.roots) != 1 {
		t.Fatalf("parse = %+v", parsed)
	}
	root := parsed.roots[0]
	if root.kind != "object" || len(root.children) != 2 {
		t.Fatalf("root = %+v", root)
	}
	if root.children[0].key != "z" || root.children[0].kind != "array" || len(root.children[0].children) != 2 {
		t.Fatalf("first child = %+v", root.children[0])
	}
	if root.children[0].children[0].value != "9007199254740993" || root.children[0].children[1].value != "1.2300e+09" {
		t.Fatal("JSON tree rounded or reformatted the original numbers")
	}
	if root.children[1].key != "a" || root.children[1].value != "true" {
		t.Fatalf("second child = %+v", root.children[1])
	}
	for _, text := range []string{"not json", "<html><body>plain page</body></html>", ""} {
		if got := parseJSON(text); len(got.roots) != 0 || got.stop != "" {
			t.Fatalf("%q should have neither a tree nor a stop line: %+v", text, got)
		}
	}
	for _, partial := range []string{`{"a":1`, `{} {}`} {
		got := parseJSON(partial)
		if len(got.roots) == 0 || got.stop == "" {
			t.Fatalf("partial body %q has no tree or stop line: %+v", partial, got)
		}
	}
}

func TestFormatRequestJSONC(t *testing.T) {
	input := "{\"a\":1,// note\n\"url\":\"http://x\"}"
	got, err := formatRequestJSON(input)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"a\": 1, // note\n  \"url\": \"http://x\"\n}"
	if got != want {
		t.Fatalf("format = %q, want %q", got, want)
	}
	if !strings.Contains(got, "// note") || !strings.Contains(got, "http://x") {
		t.Fatal("formatting changed a comment or a comment marker inside a string")
	}
	if _, err := formatRequestJSON("{\n\"名\":"); err == nil || err.Error() != locales.JsonParsingStopped(2, 5, 8) {
		t.Fatalf("expected the first error after the multibyte key, got %v", err)
	}
}

// The JSON tree is a custom list, but its values must use the same token ink
// Pretty gives them: strings in the string color, everything else in the
// constant color. Body text on both values was invisible as syntax.
func TestJSONTreeUsesEditorTokenColors(t *testing.T) {
	parsed := parseJSON(`{"name":"Demo project","id":73,"active":true,"nothing":null}`)
	if len(parsed.roots) == 0 {
		t.Fatalf("fixture did not parse: %+v", parsed)
	}
	a := &app{chosen: ui.NewSet[int]()}
	rows := make([]jsonRow, 0, len(parsed.roots[0].children))
	for _, n := range parsed.roots[0].children {
		rows = append(rows, jsonRow{node: n, depth: n.depth})
	}
	for _, dark := range []bool{false, true} {
		th := uikit.Theme(dark)
		editorTheme := uikit.EditorTheme()
		tt := newTester(t, func() {
			c := ui.Current()
			c.SetTheme(th)
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(th.Background), s.Padding(20)).Children(func() {
				a.jsonTree(0, rows, editorTheme, nil, nil)
			})
		}, 600, 200)
		setLocale(t, tt, "en-US")
		// At 1×, unhinted glyphs like “true” can have no fully covered
		// pixel. Render at 2× to check the exact ink, not a blend.
		const scale = 2
		tt.SetScale(scale)
		img := tt.Image()
		for _, tc := range []struct {
			label string
			want  s.Color
		}{
			{`"Demo project"`, th.Resolve(editorTheme.Tokens[editor.TokenString].Color)},
			{"73", th.Resolve(editorTheme.Tokens[editor.TokenConstant].Color)},
			{"true", th.Resolve(editorTheme.Tokens[editor.TokenConstant].Color)},
			{"null", th.Resolve(editorTheme.Tokens[editor.TokenConstant].Color)},
		} {
			r, ok := tt.Find(tc.label)
			if !ok {
				t.Fatalf("dark=%t: %q missing from JSON tree: %q", dark, tc.label, tt.Texts())
			}
			found := 0
			for y := max(img.Bounds().Min.Y, int(scale*r.Y)); y < min(img.Bounds().Max.Y, int(scale*(r.Y+r.H))); y++ {
				for x := max(img.Bounds().Min.X, int(scale*r.X)); x < min(img.Bounds().Max.X, int(scale*(r.X+r.W))); x++ {
					got := img.RGBAAt(x, y)
					if got.R == tc.want.R && got.G == tc.want.G && got.B == tc.want.B {
						found++
					}
				}
			}
			if found == 0 {
				t.Errorf("dark=%t: %q has no %v ink", dark, tc.label, tc.want)
			}
		}
	}
}

func TestHexLine(t *testing.T) {
	body := "Hello, world!\x00\x01\x02"
	got := hexLine(body, 0)
	want := "00000000  48 65 6c 6c 6f 2c 20 77  6f 72 6c 64 21 00 01 02  |Hello, world!...|"
	if got != want {
		t.Fatalf("hex line =\n%q\nwant\n%q", got, want)
	}
	if got := hexLine(body, 1); got != "" {
		t.Fatalf("second line = %q, want empty", got)
	}
}

// Display limits are independent of capture errors and must not inject
// warning text into payload bytes used by JSON/image/hex readers.
func TestBodyPreviewLimitAndWarnings(t *testing.T) {
	for _, size := range []int{maxBodyView, maxBodyView + 1} {
		f := flow{resBody: strings.Repeat("x", size), resSize: size}
		body, notice := f.bodyPreview(true)
		if len(body) != maxBodyView || strings.Contains(body, "truncated") {
			t.Fatal("display limit changed the retained payload bytes")
		}
		if (notice != "") != (size > maxBodyView) {
			t.Fatalf("size %d has incorrect limit notice: %q", size, notice)
		}
	}
	f := flow{resBody: `{"ok":true}`, resError: "transfer stopped"}
	body, notice := f.bodyPreview(true)
	if body != `{"ok":true}` || !strings.Contains(notice, "transfer stopped") || f.body(true) != body+notice {
		t.Fatal("capture warning was lost or mixed into the payload")
	}
}

func TestBinaryBodyChoosesHex(t *testing.T) {
	a := workspaceApp()
	png := string([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0xff})
	cases := []struct {
		name string
		f    flow
		body string
		want int
	}{
		{"octet stream", flow{respHeader: http.Header{"Content-Type": {"application/octet-stream"}}}, "\x00\x01", 3},
		{"invalid utf-8", flow{respHeader: http.Header{"Content-Type": {"text/plain"}}}, string([]byte{0xff, 0xfe}), 3},
		{"NUL", flow{respHeader: http.Header{"Content-Type": {"text/plain"}}}, "a\x00b", 3},
		{"undecoded response", flow{resBinary: true, respHeader: http.Header{"Content-Type": {"application/json"}}}, `{"looks":"like text"}`, 3},
		{"JSON text", flow{respHeader: http.Header{"Content-Type": {"application/json"}}}, `{"ok":true}`, 1},
		{"image preview", flow{respHeader: http.Header{"Content-Type": {"image/png"}}}, png, bodyModePreview},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a.bodyModes(tc.f, 0)
			if got := a.autoBodyMode(tc.f, 0, tc.body); got != tc.want {
				t.Fatalf("auto mode = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestUndecodedResponseShowsHexNotJSON is the viewer's half of the fix: a
// response whose encoding could not be undone is shown as binary even when its
// bytes happen to be valid UTF-8 and JSON was the chosen format.
func TestUndecodedResponseShowsHexNotJSON(t *testing.T) {
	a := workspaceApp()
	body := `{"looks":"like text"}`
	a.flows[0].resBody = body
	a.flows[0].resSize = len(body)
	a.flows[0].resBinary = true
	a.flows[0].respHeader = http.Header{
		"Content-Type":     {"application/json"},
		"Content-Encoding": {"br"},
	}
	a.detailFor = -1
	a.applyFilter()
	a.syncDetail()
	openResponseBody(a)
	a.bodyModes(a.flows[0], 0)
	a.bodyMode[0] = 2 // JSON, which must not run on binary bytes
	tt := newTester(t, a.view, 960, 700)
	tt.Frame()
	if !tt.HasText("00000000") {
		t.Fatalf("the body is not a hex dump: %v", tt.Texts())
	}
	if want := locales.BinaryBodySummary(len(body), "application/json"); !tt.HasText(want) {
		t.Fatalf("missing binary summary %q: %v", want, tt.Texts())
	}
	if !tt.HasText(locales.BinaryBodyEncodingUndecoded("br")) {
		t.Fatalf("missing the undecoded encoding: %v", tt.Texts())
	}
}

// TestUnknownContentEncodingSaysShownAsReceived covers dcz, Chrome's
// compression dictionary transport: the capture keeps the wire bytes, and the
// body view names the encoding instead of presenting them as the body.
func TestUnknownContentEncodingSaysShownAsReceived(t *testing.T) {
	a := workspaceApp()
	body := "\x28\xb5\x2f\xfd\x00dcz wire bytes"
	a.flows[0].resBody = body
	a.flows[0].resSize = len(body)
	a.flows[0].resBinary = true
	a.flows[0].respHeader = http.Header{
		"Content-Type":     {"text/html"},
		"Content-Encoding": {"dcz"},
	}
	a.detailFor = -1
	a.applyFilter()
	a.syncDetail()
	openResponseBody(a)
	a.bodyModes(a.flows[0], 0)
	tt := newTester(t, a.view, 960, 700)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if !tt.HasText("00000000") {
		t.Fatalf("the body is not a hex dump: %v", tt.Texts())
	}
	if want := "Encoded with dcz; shown as received."; !tt.HasText(want) {
		t.Fatalf("missing %q: %v", want, tt.Texts())
	}
	if want := locales.BinaryBodyEncodingUndecoded("dcz"); !tt.HasText(want) {
		t.Fatalf("catalog does not carry the line: %v", tt.Texts())
	}
	if a.flows[0].resBody != body {
		t.Fatal("the warning changed the captured wire bytes")
	}
}

// TestUndecodedEditorResponseShowsHex covers the request editor's response
// pane, the one in the bug report: an undecodable body is a hex dump with its
// binary summary even when Pretty was the chosen format.
func TestUndecodedEditorResponseShowsHex(t *testing.T) {
	a := snapshotApp()
	a.addDocument(savedRequest{Method: "GET", URL: "https://api.example.com/data"}, "")
	d := a.requestDocument
	body := `{"looks":"like text"}`
	d.response = &capture.Flow{Status: 200, Bytes: 19,
		ResponseHeader:     http.Header{"Content-Type": {"application/json"}, "Content-Encoding": {"br"}},
		ResponseBody:       body,
		ResponseBodySize:   len(body),
		ResponseBodyBinary: true,
	}
	d.sendOutcome = "Response received"
	d.responseArrived()
	d.responseView = responseFormatIndex("Pretty")
	tt := newTester(t, a.view, 1100, 800)
	tt.Frame()
	if !tt.HasText("00000000") {
		t.Fatalf("the editor response is not a hex dump: %v", tt.Texts())
	}
	if want := locales.BinaryBodySummary(len(body), "application/json"); !tt.HasText(want) {
		t.Fatalf("missing binary summary %q: %v", want, tt.Texts())
	}
	if !tt.HasText(locales.BinaryBodyEncodingUndecoded("br")) {
		t.Fatalf("missing the undecoded encoding: %v", tt.Texts())
	}
}

// TestForcedBase64ViewShowsExactBytes covers the format offered for every
// body: Base64 is the exact captured bytes, even when they are binary.
func TestForcedBase64ViewShowsExactBytes(t *testing.T) {
	a := workspaceApp()
	body := "hello\x00world\xff"
	a.flows[0].resBody = body
	a.flows[0].resSize = len(body)
	a.flows[0].respHeader = http.Header{"Content-Type": {"application/octet-stream"}}
	a.detailFor = -1
	a.applyFilter()
	a.syncDetail()
	openResponseBody(a)
	a.bodyModes(a.flows[0], 0)
	a.bodyMode[0] = bodyModeBase64
	tt := newTester(t, a.view, 960, 700)
	tt.Frame()
	want := base64.StdEncoding.EncodeToString([]byte(body))
	if !tt.HasText(want) {
		t.Fatalf("Base64 view is missing %q: %v", want, tt.Texts())
	}
	if want := locales.BinaryBodySummary(len(body), "application/octet-stream"); !tt.HasText(want) {
		t.Fatalf("missing binary summary %q: %v", want, tt.Texts())
	}
}

func TestBodyFormatIsRememberedPerContentType(t *testing.T) {
	a := workspaceApp()
	a.body = "body{color:red}"
	f := flow{id: 1, resBody: "body{color:red}", respHeader: http.Header{"Content-Type": {"text/css"}}}
	a.bodyFormatByType = map[string]string{"text/css": "CSS"}
	modes := a.bodyModes(f, 0)
	if a.bodyMode[0] >= len(modes) || modes[a.bodyMode[0]] != "CSS" {
		t.Fatalf("remembered CSS mode = %v, %v", a.bodyMode[0], modes)
	}
	for _, tc := range []struct {
		contentType, mode string
	}{
		{"text/javascript", "JavaScript"},
		{"text/markdown", "Markdown"},
		{"text/event-stream", "Merged stream"},
	} {
		f.respHeader = http.Header{"Content-Type": {tc.contentType}}
		modes := a.bodyModes(f, 0)
		if !slices.Contains(modes, tc.mode) {
			t.Fatalf("%s modes = %v, want %s", tc.contentType, modes, tc.mode)
		}
	}
	f.respHeader = http.Header{"Content-Type": {"text/event-stream"}}
	if mode := a.autoBodyMode(f, 0, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n"); mode >= len(a.bodyModes(f, 0)) || a.bodyModes(f, 0)[mode] != "Merged stream" {
		t.Fatalf("SSE auto mode = %v", mode)
	}
}

func TestInspectorBodyWrap(t *testing.T) {
	a := snapshotApp()
	f := &a.flows[0]
	f.reqBody = strings.Repeat("request example ", 2048)
	f.resBody = strings.Repeat("response sample ", 2048)
	f.reqSize, f.resSize, f.bytes = len(f.reqBody), len(f.resBody), len(f.resBody)
	f.reqHeader.Set("Content-Type", "text/plain")
	f.respHeader = http.Header{"Content-Type": {"text/plain"}}
	a.inspect.tab[0] = composeTabBody
	tt := newTester(t, a.view, 1440, 900)
	tt.Frame()
	tt.Frame()
	readers := a.bodyText
	check := func(request, response bool) {
		t.Helper()
		for side, wrap := range [2]bool{response, request} {
			view := a.bodyText[side]
			if view == nil || view != readers[side] {
				t.Fatalf("side %d reader missing or replaced", side)
			}
			if x := view.MaxScrollX(); view.SoftWrap != wrap || (x == 0) != wrap {
				t.Errorf("side %d SoftWrap=%t MaxScrollX=%v, want wrap=%t", side, view.SoftWrap, x, wrap)
			}
		}
	}
	check(true, true)
	for _, wrap := range []bool{false, true} {
		if err := tt.Click(locales.WrapBodyLines()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		check(true, wrap)
	}
	// Only the response pane has a wrap button.
	for _, wrap := range []bool{false, true} {
		a.bodyNoWrap[1] = !wrap
		step(tt)
		check(wrap, true)
	}
}

// A response with no bytes says so in the body area rather than opening an
// editor on an empty line; the format and tool row has nothing to act on.
func TestEmptyResponseBodySaysSoWithoutTools(t *testing.T) {
	a := snapshotApp()
	a.addDocument(savedRequest{Method: "GET", URL: "https://api.example.com/projects"}, "")
	d := a.requestDocument
	d.response = &capture.Flow{Status: 200, ResponseHeader: http.Header{"Content-Type": {"application/json"}}}
	d.sendOutcome = "Response received"
	d.responseArrived()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !tt.HasText("This response has no body") {
		t.Fatalf("an empty response has no explanation: %v", tt.Texts())
	}
	if _, ok := tt.Find("Response body format"); ok {
		t.Fatalf("an empty response still shows the format row: %v", tt.Texts())
	}
}
