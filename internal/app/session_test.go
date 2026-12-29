package app

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestSensitiveCaptureExportsReplacePrivately(t *testing.T) {
	for _, format := range []string{"HAR", "session"} {
		t.Run(format, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "export.json")
			existing := "old"
			if format == "session" {
				// A session save replaces a session file, not an arbitrary one.
				existing = `{"version":1,"flows":[]}`
			}
			if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
				t.Fatal(err)
			}
			flows := []flow{{method: "POST", url: "http://example.test", reqBody: "secret", reqHeader: http.Header{"Authorization": {"Bearer private"}}}}
			var err error
			if format == "HAR" {
				err = writeHAR(path, flows)
			} else {
				err = writeSession(path, flows, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
				t.Fatalf("permissions = %o, want 600", info.Mode().Perm())
			}
			data, err := os.ReadFile(path)
			if err != nil || !strings.Contains(string(data), "Bearer private") || !strings.Contains(string(data), "secret") {
				t.Fatalf("export lost data: %s, %v", data, err)
			}
		})
	}
}

func TestHARBodyNoticesStayOutOfPayloads(t *testing.T) {
	body := strings.Repeat("x", maxBodyView+1)
	e := harFromFlows([]flow{{reqBody: "partial", reqError: "upload stopped", resBody: body, resSize: len(body)}}).Log.Entries[0]
	if p := e.Request.PostData; p == nil || p.Text != "partial" || !strings.Contains(p.Comment, "upload stopped") {
		t.Fatal("request notice was lost or included in the upload")
	}
	if c := e.Response.Content; c.Text != body[:maxBodyView] || c.Size != len(body) || c.Comment == "" {
		t.Fatal("response must contain only retained bytes and a separate truncation notice")
	}
}

func TestHARExport(t *testing.T) {
	f := flow{
		id: 1, method: "GET", scheme: "https", host: "api.example.com",
		path: "/v1/users?page=2", url: "https://api.example.com/v1/users?page=2",
		status: 200, millis: 42, resBody: `{"ok":true}`,
		respHeader: http.Header{"Content-Type": {"application/json"}},
		at:         time.Now(),
	}
	ws := flow{id: 2, method: "WS", kind: "ws", url: "ws://example.com/"}

	har := harFromFlows([]flow{f, ws})
	if len(har.Log.Entries) != 1 {
		t.Fatalf("entries = %d, want 1 (WebSocket left out)", len(har.Log.Entries))
	}
	entry := har.Log.Entries[0]
	if entry.Request.URL != f.url || entry.Response.Status != 200 {
		t.Fatalf("entry = %+v", entry)
	}
	if entry.Response.Content.Text != `{"ok":true}` || entry.Response.Content.MimeType != "application/json" {
		t.Fatalf("content = %+v", entry.Response.Content)
	}
	if len(entry.Request.QueryString) != 1 || entry.Request.QueryString[0].Name != "page" || entry.Request.QueryString[0].Value != "2" {
		t.Fatalf("query = %+v", entry.Request.QueryString)
	}
	if entry.Time != 42 {
		t.Fatalf("time = %v", entry.Time)
	}
	f.resError = "body ended early: unexpected EOF"
	partial := harFromFlows([]flow{f}).Log.Entries[0]
	if partial.Response.Status != 200 || partial.Response.Error != f.resError || partial.Response.Content.Text != f.resBody {
		t.Fatalf("incomplete response: %+v", partial.Response)
	}
}

// TestHARExportUsesCapturedHTTPVersion covers what Chrome's HAR export writes:
// the dotted protocol each side was captured with, and HTTP/1.1 only when the
// flow has no protocol at all.
func TestHARExportUsesCapturedHTTPVersion(t *testing.T) {
	cases := []struct {
		name     string
		conn     conn
		resProto string
		want     string
	}{
		{"http2", conn{proto: "HTTP/2.0"}, "HTTP/2.0", "HTTP/2.0"},
		{"response leg", conn{}, "HTTP/2.0", "HTTP/2.0"},
		{"h2 spelling", conn{proto: "h2"}, "", "HTTP/2.0"},
		{"http1", conn{proto: "HTTP/1.1"}, "HTTP/1.1", "HTTP/1.1"},
		{"unknown", conn{}, "", "HTTP/1.1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := flow{id: 1, method: "GET", url: "https://api.example.com/v1", status: 200, conn: tc.conn, resProto: tc.resProto}
			entry := harFromFlows([]flow{f}).Log.Entries[0]
			if entry.Request.HTTPVersion != tc.want || entry.Response.HTTPVersion != tc.want {
				t.Fatalf("versions = request %q, response %q; want %q", entry.Request.HTTPVersion, entry.Response.HTTPVersion, tc.want)
			}
		})
	}
}

// TestHARExportMarksUndecodedContentEncoding keeps a response the capture
// could not decode as its exact wire bytes, marked as such for HAR readers.
func TestHARExportMarksUndecodedContentEncoding(t *testing.T) {
	body := "\x28\xb5\x2f\xfd\x00dcz wire bytes"
	f := flow{id: 1, method: "GET", scheme: "https", host: "ads.example.com", path: "/ad",
		url: "https://ads.example.com/ad", status: 200,
		resBody: body, resSize: len(body), resBinary: true,
		respHeader: http.Header{"Content-Type": {"text/html"}, "Content-Encoding": {"dcz"}}}
	har := harFromFlows([]flow{f})
	data, err := json.Marshal(har)
	if err != nil {
		t.Fatalf("marshal HAR: %v", err)
	}
	var doc struct {
		Log struct {
			Entries []struct {
				Response struct {
					Content struct {
						Text     string `json:"text"`
						Encoding string `json:"encoding"`
						Comment  string `json:"comment"`
					} `json:"content"`
				} `json:"response"`
			} `json:"entries"`
		} `json:"log"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("read HAR: %v", err)
	}
	content := doc.Log.Entries[0].Response.Content
	if content.Encoding != "base64" {
		t.Fatalf("encoding = %q, want base64 for wire bytes", content.Encoding)
	}
	if content.Comment != "Encoded with dcz; shown as received." {
		t.Fatalf("comment = %q", content.Comment)
	}
	if got := harBody(harContent{Text: content.Text, Encoding: content.Encoding}); got != body {
		t.Fatalf("body = %q, want the wire bytes %q", got, body)
	}
}

func TestHARTimingRoundTrip(t *testing.T) {
	f := flow{method: "GET", url: "https://example.test/", status: 200, millis: 42, wait: 31, download: 11,
		timing: &capture.Timing{TotalNS: 42_123_456, Reused: true, Truncated: true, Phases: []capture.TimingPhase{
			{Name: "Connection", StartNS: 123, DurationNS: 30_000_000},
			{Name: "TCP", StartNS: 456, DurationNS: 10_000_000, Failed: true},
			{Name: "Receive", StartNS: 30_000_123, DurationNS: 12_123_333, Incomplete: true},
		}},
	}
	path := filepath.Join(t.TempDir(), "timing.har")
	if err := writeHAR(path, []flow{f}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var har harFile
	if err := json.Unmarshal(data, &har); err != nil {
		t.Fatal(err)
	}
	entry := har.Log.Entries[0]
	if entry.Timings.Wait != 31 || entry.Timings.Receive != 11 || entry.Time != 42 {
		t.Fatalf("aggregate HAR timings lost: %+v", entry)
	}
	got, err := readHAR(path)
	if err != nil || len(got) != 1 {
		t.Fatalf("read: %+v, %v", got, err)
	}
	if !reflect.DeepEqual(got[0].timing, f.timing) || got[0].wait != 31 || got[0].download != 11 {
		t.Fatalf("HAR lost overlapping offsets, precision or state: %+v", got[0])
	}
}

func TestSessionRoundTrip(t *testing.T) {
	flows := []flow{{
		id: 7, method: "WS", scheme: "ws", host: "example.com", path: "/",
		url: "ws://example.com/", status: 101, kind: "ws",
		process: "Browser", processPath: "/private/user/Browser",
		reqHeaders: "CONNECT / HTTP/1.1", resHeaders: "HTTP/1.1 101",
		color: "Red", note: "the frame that breaks it",
		actions: []string{"No Caching", "Map Remote · /api → https://staging.test/api"},
		conn:    conn{log: "[TLS client] FAILED: certificate rejected\n", error: "certificate rejected", errorStage: "TLS client"},
		wait:    13, download: 7,
		timing: &capture.Timing{TotalNS: 20_500_000, Reused: true, Phases: []capture.TimingPhase{
			{Name: "Proxy", DurationNS: 500_000},
			{Name: "Wait", StartNS: 500_000, DurationNS: 13_000_000},
			{Name: "Receive", StartNS: 13_500_000, DurationNS: 7_000_000, Incomplete: true},
		}},
	}}
	flows[0].conn.security = &capture.TLSEvidence{Server: &capture.TLSLeg{ALPN: "h2", Chain: []capture.TLSCertificate{{Issuer: "test CA"}}}}
	frames := map[int][]frame{7: {
		{direction: "out", kind: "text", data: "hi"},
		{direction: "in", kind: "text", data: "hello"},
	}}

	path := filepath.Join(t.TempDir(), "session.json")
	if err := writeSession(path, flows, frames); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, gotFrames, err := readSession(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(got) != 1 || got[0].id != 7 || got[0].kind != "ws" || got[0].status != 101 {
		t.Fatalf("flows = %+v", got)
	}
	if data, err := os.ReadFile(path); err != nil || bytes.Contains(data, []byte(flows[0].processPath)) || got[0].process != "Browser" {
		t.Fatal("session should keep only the client name")
	}
	if got[0].color != "Red" || got[0].note != "the frame that breaks it" {
		t.Fatalf("mark = %q / %q, want it kept", got[0].color, got[0].note)
	}
	if strings.Join(got[0].actions, "\n") != strings.Join(flows[0].actions, "\n") {
		t.Fatal("session lost applied interventions")
	}
	if got[0].conn.log != flows[0].conn.log || got[0].conn.error != "certificate rejected" || got[0].conn.errorStage != "TLS client" {
		t.Fatalf("connection diagnosis lost: %+v", got[0].conn)
	}
	if !reflect.DeepEqual(got[0].conn.security, flows[0].conn.security) {
		t.Fatal("TLS handshake summary lost")
	}
	if !reflect.DeepEqual(got[0].timing, flows[0].timing) || got[0].wait != 13 || got[0].download != 7 {
		t.Fatalf("timing precision or state lost: %+v", got[0].timing)
	}
	if len(gotFrames[7]) != 2 || gotFrames[7][1].data != "hello" {
		t.Fatalf("frames = %+v", gotFrames)
	}
}

// TestSessionAfterClearSavesOnlyWrittenFlowFrames is the clear→capture→save
// path: Clear keeps deleted flows' messages for Undo, so saving right then must
// not write messages whose exchanges are gone. The reader stays strict.
func TestSessionAfterClearSavesOnlyWrittenFlowFrames(t *testing.T) {
	a := workspaceApp()
	a.frames = map[int][]frame{
		1: {{direction: "out", kind: "text", data: "stale one"}},
		2: {{direction: "in", kind: "text", data: "stale two"}},
	}
	a.clearCaptured()
	a.flows = append(a.flows, flow{id: 3, method: "GET", scheme: "https", host: "api.example.com",
		path: "/after-clear", url: "https://api.example.com/after-clear", status: 200})
	a.frames[3] = []frame{{direction: "in", kind: "text", data: "kept"}}

	flows, frames := a.snapshot()
	path := filepath.Join(t.TempDir(), "cleared.session.json")
	if err := writeSession(path, flows, frames); err != nil {
		t.Fatalf("write: %v", err)
	}
	saved, err := readSessionFile(path)
	if err != nil {
		t.Fatalf("read back the saved session: %v", err)
	}
	if len(saved.Flows) != 1 || saved.Flows[0].ID != 3 {
		t.Fatalf("saved flows = %+v, want only the flow captured after Clear", saved.Flows)
	}
	if len(saved.Frames) != 1 || len(saved.Frames[3]) != 1 || saved.Frames[3][0].Data != "kept" {
		t.Fatalf("saved frames = %+v, want only the remaining flow's message", saved.Frames)
	}
}

func TestSessionRetainsReplaySources(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	flows := []flow{{id: 17, method: "GET", status: 200}, {id: 41, replayOf: 17, method: "GET", status: 201}}
	if err := writeSession(path, flows, nil); err != nil {
		t.Fatal(err)
	}
	got, _, err := readSession(path)
	if err != nil || len(got) != 2 || got[0].replayOf != 0 || got[1].replayOf != 17 {
		t.Fatalf("lost replay relationship: %+v %v", got, err)
	}
}

func TestSessionKeepsFullBodiesAndIncompleteState(t *testing.T) {
	large := strings.Repeat("x", 9<<20) + "session-tail-marker"
	spill := filepath.Join(t.TempDir(), "body")
	if err := os.WriteFile(spill, []byte(large), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "session.json")
	flows := []flow{
		{id: 1, resBody: "head", resFile: spill, resSize: len(large)},
		{id: 2, reqBody: "partial", reqSize: 100, reqError: "transfer aborted"},
		{id: 3, resBody: "head", resFile: spill + ".missing", resSize: 100},
		{id: 4, reqBody: "\xff\x00upload", resBody: "\x80\x00download"},
	}
	if err := writeSession(path, flows, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(spill); err != nil {
		t.Fatal(err)
	}
	got, _, err := readSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0].resBody != large || got[0].resSize != len(large) {
		t.Fatal("session did not preserve the entire spilled body")
	}
	if ok, err := searchBody(t.Context(), bodyJobOf(&got[0]), "session-tail-marker"); err != nil || !ok {
		t.Fatalf("reopened full-body search = %v, %v", ok, err)
	}
	if got[1].reqBody != "partial" || got[1].reqSize != 100 || got[1].reqError != "transfer aborted" {
		t.Fatalf("lost incomplete state: %+v", got[1])
	}
	if ok, err := searchBody(t.Context(), bodyJobOf(&got[1]), "partial"); ok || err == nil {
		t.Fatalf("partial capture treated as complete: %v, %v", ok, err)
	}
	if got[2].resBody != "head" || got[2].resError == "" || strings.Contains(got[2].resBody, "gone") {
		t.Fatal("missing spill must preserve the head and a separate error, not a display notice")
	}
	if got[3].reqBody != "\xff\x00upload" || got[3].resBody != "\x80\x00download" {
		t.Fatal("session changed non-UTF-8 body bytes")
	}
}

// A saved session is a store.Session file: the fixture the store tests use
// opens here, and a file from a newer version is refused without a write.
func TestSavedSessionReadsTheStoreFixture(t *testing.T) {
	path := filepath.Join("..", "store", "testdata", "session.json")
	file, err := readSessionFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if file.Version != 1 || file.Title != "Fixture capture" || len(file.Flows) != 1 {
		t.Fatalf("fixture = version %d, title %q, %d flows", file.Version, file.Title, len(file.Flows))
	}
	if got := file.Flows[0].URL; got != "https://example.test/hello" {
		t.Fatalf("fixture flow URL = %q", got)
	}
}

func TestFullCaptureOmitsOversizeSpillButKeepsExchange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "body")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 60<<20); err != nil {
		t.Fatal(err)
	}
	a := workspaceApp()
	a.flows[0].resBody, a.flows[0].resFile = "head", path
	a.flows[1].reqBody = "keep"
	if err := a.saveSessionNow(); err != nil {
		t.Fatal(err)
	}
	s := a.sessions.current().data
	if len(s.Flows) != 2 || s.Notes == "" || s.Flows[0].ResBody != "" || s.Flows[0].ResError == "" || s.Flows[0].ResSize != 60<<20 || s.Flows[1].ReqBody != "keep" || a.flows[0].resFile != path {
		t.Fatal("save should omit only the largest body and explain the omission without changing Live")
	}
}

func TestOpenSessionRejectsOtherDocuments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "document.json")
	for _, data := range []string{`{}`, `{"flows":[{}]}`, `{"version":1,"results":[]}`, `{"version":1,"format":"other","flows":[{"id":1,"method":"GET"}]}`} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readSessionFile(path); err == nil {
			t.Errorf("accepted %s as a session", data)
		}
	}
}

func TestSessionSaveRefusesUnreadableSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "capture.json")
	if err := writeSession(path, []flow{{id: 1}}, nil); err != nil {
		t.Fatal(err)
	}
	// JSON escapes each NUL into six bytes, before the flow metadata.
	if err := writeSession(path, []flow{{id: 2, resBody: strings.Repeat("\x00", 8<<20)}}, nil); err == nil {
		t.Fatal("saved a session too large to reopen")
	}
	if file, err := readSessionFile(path); err != nil || len(file.Flows) != 1 || file.Flows[0].ID != 1 {
		t.Fatalf("original session lost: %v", err)
	}
}

func TestSavedSessionRefusesANewerFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "future.json")
	newer := []byte("{\"version\":2,\"title\":\"from the future\",\"flows\":[]}\n")
	if err := os.WriteFile(path, newer, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSessionFile(path); !errors.Is(err, store.ErrNewer) {
		t.Fatalf("read = %v, want ErrNewer", err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, newer) {
		t.Fatalf("a newer file was changed: %s", got)
	}
	if err := writeSession(path, []flow{{id: 1, url: "https://example.test/"}}, nil); !errors.Is(err, store.ErrNewer) {
		t.Fatalf("write = %v, want ErrNewer", err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, newer) {
		t.Fatalf("a newer file was overwritten: %s", got)
	}
}

func TestSessionScanListsValidFilesAndReportsANewerOne(t *testing.T) {
	valid, err := os.ReadFile(filepath.Join("..", "store", "testdata", "session.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "valid.json"), valid, 0o600); err != nil {
		t.Fatal(err)
	}
	newer := []byte("{\"version\":2,\"title\":\"from the future\",\"flows\":[]}\n")
	future := filepath.Join(dir, "future.json")
	if err := os.WriteFile(future, newer, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &sessionWorkspace{}
	err = s.load(dir)
	if !errors.Is(err, store.ErrNewer) {
		t.Fatalf("scan = %v, want ErrNewer", err)
	}
	if !strings.Contains(err.Error(), "future.json") {
		t.Fatalf("scan error does not name the file: %v", err)
	}
	if len(s.items) != 1 || s.items[0].key != "valid.json" {
		t.Fatalf("listed sessions = %+v, want only valid.json", s.items)
	}
	if got, _ := os.ReadFile(future); !bytes.Equal(got, newer) {
		t.Fatalf("the scan changed a newer file: %s", got)
	}
}

// TestSessionLoadsAnOlderFile covers a session written before messages carried
// their number, length and time: it opens with what it has.
func TestSessionLoadsAnOlderFile(t *testing.T) {
	const doc = `{"version":1,
		"flows":[{"id":4,"method":"WS","scheme":"ws","host":"example.com","path":"/stream",
			"url":"ws://example.com/stream","status":101,"kind":"ws"}],
		"frames":{"4":[{"direction":"out","kind":"text","data":"hi"},
			{"direction":"in","kind":"tick","data":"one"}]}}`
	path := filepath.Join(t.TempDir(), "older.json")
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	flows, frames, err := readSession(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(flows) != 1 || flows[0].url != "ws://example.com/stream" {
		t.Fatalf("flows = %+v", flows)
	}
	list := frames[4]
	if len(list) != 2 {
		t.Fatalf("messages = %d, want 2", len(list))
	}
	if list[0].data != "hi" || list[0].direction != "out" || list[1].kind != "tick" {
		t.Fatalf("messages = %+v, want what the file holds", list)
	}
	if got := list[1].payload(); got != "one" {
		t.Errorf("payload = %q, want the data the file has", got)
	}
	if list[1].size != 3 || list[1].cut() != 0 {
		t.Errorf("size = %d, cut = %d, want the data it has and nothing missing", list[1].size, list[1].cut())
	}
	if !list[0].at.IsZero() {
		t.Errorf("at = %v, want none, as the file has none", list[0].at)
	}
	if note := messagesNote(list); note != "2 messages" {
		t.Errorf("note = %q, want no loss claimed", note)
	}
}

// A session keeps whatever status a tunnel row had. Files written before
// established tunnels recorded 200 still load with 0, and both read as a
// tunnel rather than as an error or an HTTP response.
func TestSessionKeepsTunnelStatusFromOldAndNewFiles(t *testing.T) {
	const doc = `{"version":1,"flows":[
		{"id":1,"method":"CONNECT","scheme":"https","host":"old.test:443","url":"https://old.test:443","status":0,"kind":"connect"},
		{"id":2,"method":"CONNECT","scheme":"https","host":"new.test:443","url":"https://new.test:443","status":200,"kind":"connect"}]}`
	path := filepath.Join(t.TempDir(), "tunnels.json")
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	flows, _, err := readSession(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(flows) != 2 || flows[0].status != 0 || flows[1].status != 200 {
		t.Fatalf("tunnel statuses = %+v", flows)
	}
	for _, f := range flows {
		if f.kind != "connect" || f.failed() {
			t.Fatalf("tunnel read as something else: %+v", f)
		}
		if got := (&app{chosen: ui.NewSet[int]()}).captureCellValue(f, captureColumn{id: "status"}).value; got != locales.Tunnel() {
			t.Fatalf("tunnel status cell = %q, want %q", got, locales.Tunnel())
		}
	}
}

func TestSelectedFlows(t *testing.T) {
	a := &app{chosen: ui.NewSet[int](), flows: []flow{{id: 1, path: "/a"}, {id: 2, path: "/b"}, {id: 3, path: "/c"}}}
	a.chosen.Add(3)
	a.chosen.Add(1)
	got := a.selectedFlows()
	if len(got) != 2 || got[0].id != 1 || got[1].id != 3 {
		t.Fatalf("selected = %+v, want 1 then 3 in capture order", got)
	}
	if all := (&app{chosen: ui.NewSet[int](), flows: a.flows}).selectedFlows(); all != nil {
		t.Fatalf("selected with nothing chosen = %+v, want none", all)
	}
}

func TestReadHAR(t *testing.T) {
	// What another tool writes: a JSON body, a base64 body, and timings.
	const doc = `{"log":{"version":"1.2","creator":{"name":"other","version":"1"},"entries":[
		{"startedDateTime":"2026-10-20T10:00:00.000Z","time":42,
		 "request":{"method":"post","url":"https://api.test/v1/owners?page=2","httpVersion":"HTTP/2.0",
			"headers":[{"name":"Content-Type","value":"application/json"},{"name":"X-Trace","value":"abc"}],
			"postData":{"mimeType":"application/json","text":"{\"name\":\"vscroxy\"}"}},
		 "response":{"status":201,"httpVersion":"HTTP/2.0",
			"headers":[{"name":"Content-Type","value":"application/json"}],
			"content":{"size":13,"mimeType":"application/json","text":"{\"id\":7}"}},
		 "timings":{"wait":30,"receive":12}},
		{"startedDateTime":"2026-10-20T10:00:01.000Z","time":5,
		 "request":{"method":"GET","url":"https://api.test/logo.png","headers":[]},
		 "response":{"status":200,"headers":[{"name":"Content-Type","value":"image/png"}],
			"content":{"size":3,"mimeType":"image/png","text":"AAEC","encoding":"base64"}},
		 "timings":{"wait":4,"receive":1}},
		{"time":1,"request":{"method":"GET","url":"/relative"},"response":{"status":200}}
	]}}`
	path := filepath.Join(t.TempDir(), "other.har")
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	flows, err := readHAR(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	// The entry without a host is not a request the table can show.
	if len(flows) != 2 {
		t.Fatalf("flows = %d, want 2", len(flows))
	}
	f := flows[0]
	if f.method != "POST" || f.host != "api.test" || f.path != "/v1/owners?page=2" || f.status != 201 {
		t.Errorf("first flow = %s %s%s %d", f.method, f.host, f.path, f.status)
	}
	if f.millis != 42 || f.wait != 30 || f.download != 12 {
		t.Errorf("timings = %d/%d/%d, want 42/30/12", f.millis, f.wait, f.download)
	}
	if got := f.reqHeader.Get("X-Trace"); got != "abc" {
		t.Errorf("X-Trace = %q", got)
	}
	if f.reqBody != `{"name":"vscroxy"}` || f.resBody != `{"id":7}` {
		t.Errorf("bodies = %q / %q", f.reqBody, f.resBody)
	}
	if f.bytes != 13 {
		t.Errorf("bytes = %d, want the content size", f.bytes)
	}
	if !f.at.Equal(time.Date(2026, 10, 20, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("at = %v", f.at)
	}
	// A body the file carries as base64 is decoded, so the Body tab shows
	// the bytes the server sent.
	if got := flows[1].resBody; got != "\x00\x01\x02" {
		t.Errorf("base64 body = %q, want the decoded bytes", got)
	}
}

func TestReadHARRejectsWhatItCannotUse(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.har")
	if err := os.WriteFile(empty, []byte(`{"log":{"entries":[]}}`), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := readHAR(empty); err == nil {
		t.Error("a HAR with no entries was accepted")
	}
	broken := filepath.Join(dir, "broken.har")
	if err := os.WriteFile(broken, []byte(`not json`), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := readHAR(broken); err == nil {
		t.Error("a file that is not JSON was accepted")
	}
}

func TestSessionsAnnotateCompareAndReopenWithoutChangingLiveTraffic(t *testing.T) {
	a := workspaceApp()
	a.openCompose() // A hidden draft must not be sent from a historical tab.
	if err := a.sessions.load(filepath.Join(t.TempDir(), "sessions")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.sessions.close)
	live, _ := json.Marshal(sessionFrom(a.flows, a.frames))
	for i, name := range []string{"Before", "After"} {
		file := sessionFrom([]flow{{id: 7, at: time.Unix(100, 0), method: "GET", url: "https://example.test/", status: 200 + i, resBody: []string{"before", "after"}[i]}}, nil)
		file.Title = name
		a.keepSession(file)
	}
	tt := newTester(t, a.view, 1280, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Before")
	// Choosing a session makes its tab the active one on the next tick, and
	// the exchange view follows that tab: settle it before reading it.
	step(tt)
	click(locales.SavedSessionOverview())
	click("Errors · 0")
	click("Inspect #7")
	click(locales.SavedSessionOverview())
	if !tt.HasText("Timeline · Errors") || a.overviewState.metric != 0 {
		t.Fatal("saved overview lost its metric or changed the live overview")
	}
	click("Back to session")
	click("Session actions")
	if err := pickMenu(tt, "Pin"); err != nil {
		t.Fatal(err)
	}
	note, ok := tt.AccessByRole(ui.RoleTextField, locales.SessionExchangeNote())
	if !ok {
		t.Fatal("no exchange note field")
	}
	tt.ClickAt(ui.Point{X: note.Bounds.X + note.Bounds.W/2, Y: note.Bounds.Y + note.Bounds.H/2})
	tt.Type("Observed once")
	click("Session color")
	if err := pickMenu(tt, "Purple"); err != nil {
		t.Fatal(err)
	}
	click("Set as comparison base")
	click("After")
	click("Compare with base")
	for label, want := range map[string]string{"Old text": "before", "New text": "after"} {
		click(label)
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(ui.Cmd, ui.KeyC)
		if tt.Clipboard() != want {
			t.Fatalf("cross-session %s = %q, want %q", label, tt.Clipboard(), want)
		}
	}
	click("Back to session")
	click("Close tab: After")
	click("Before")
	step(tt)
	click("Response")
	click("Body")
	click("Session payload")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("must not edit")
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "before" {
		t.Fatal("historical payload was editable")
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	if a.requestDocument != nil && a.composeWaiting {
		t.Fatal("browsing sessions sent an unrelated hidden draft")
	}
	click(locales.ReproBundle())
	if !strings.Contains(strings.Join(tt.Texts(), " "), locales.ReproShareWarning()) {
		t.Fatal("repro bundle did not disclose retained notes and payloads")
	}
	tt.Key(0, ui.KeyEscape)
	click(locales.ExportSession())
	var saved sessionFile
	if err := json.Unmarshal(a.exportUI.data, &saved); err != nil || saved.Title != "Before" || len(saved.Flows) != 1 || saved.Flows[0].ID != 7 || a.exportUI.har != nil {
		t.Fatal("historical export included another source")
	}
	click(locales.Cancel())
	stillLive, _ := json.Marshal(sessionFrom(a.flows, a.frames))
	if !bytes.Equal(live, stillLive) {
		t.Fatal("historical browsing replaced live traffic")
	}
	// Annotations save as they change; closing only waits for the writes.
	a.sessions.close()
	reopened := sessionWorkspace{}
	if err := reopened.load(a.sessions.dir); err != nil || len(reopened.items) != 2 {
		t.Fatal("restart lost sessions", err)
	}
	var before *savedSession
	for _, item := range reopened.items {
		if item.data.Title == "Before" {
			before = item
		}
	}
	if before == nil || before.loaded || before.data.Flows != nil || before.count != 1 {
		t.Fatalf("startup loaded session payloads: %+v", before)
	}
	file, err := readSessionFile(before.path)
	if err != nil || !file.Flows[0].Pinned || file.Flows[0].Note != "Observed once" || file.Flows[0].Color != "Purple" {
		t.Fatalf("annotations did not survive a restart: %+v, %v", file.Flows[0], err)
	}
	// Opening a session after a restart loads its payloads in the background.
	b := workspaceApp()
	if err := b.sessions.load(a.sessions.dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.sessions.close)
	b.selectSession(before.key)
	waitAppSignal(t, b, func() bool { return b.sessions.current().loaded }, b.checkpointSessions,
		func() string { return "session never loaded" })
	if got := b.sessions.current().data.Flows; len(got) != 1 || got[0].ResBody != "before" {
		t.Fatalf("opened session = %+v", got)
	}
	if err := reopened.remove(before.key); err != nil || len(reopened.items) != 1 {
		t.Fatal("delete kept the session", err)
	}
	if _, err := os.Stat(before.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("delete left the session file", err)
	}
}

func TestMarksRoundTripThroughASession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "marks.json")
	flows := []flow{{id: 1, method: "GET", url: "http://example.test", color: "Blue", note: "watch this", strike: true}}
	if err := writeSession(path, flows, nil); err != nil {
		t.Fatal(err)
	}
	got, _, err := readSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].color != "Blue" || got[0].note != "watch this" || !got[0].strike {
		t.Fatalf("marks: %+v", got)
	}
}

func TestMarkDialogSavesNote(t *testing.T) {
	a := workspaceApp()
	a.flows = []flow{{id: 7, url: "http://example.test/", color: "Red", strike: true}}
	a.openMark(a.flows[0])
	a.markNote = "  broken "
	a.saveMark()
	if f := a.flows[0]; f.note != "broken" || f.color != "Red" || !f.strike {
		t.Fatalf("saved note: color %q strike %t note %q", f.color, f.strike, f.note)
	}
}

func TestSavedRequestAndSingleFlowHistoryReopenSeparately(t *testing.T) {
	dir := t.TempDir()
	a := workspaceApp()
	a.sessions.dir = dir
	a.flows = []flow{{id: 1, method: "GET", host: "shop.test", path: "/cart?page=2", url: "https://shop.test/cart?page=2", status: 200}}
	a.recount()
	a.applyFilter()
	a.togglePin(a.flows[0])
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 || len(a.sessions.items) != 0 {
		t.Fatal("pinning saved a session")
	}
	a.saveEvidence(a.flows[0])
	key := a.sessions.active
	a.saveSessionNow()
	a.sessions.close()
	b := workspaceApp()
	if err := b.sessions.load(dir); err != nil {
		t.Fatal(err)
	}
	requests, history := b.sessions.groups("")
	if len(requests) != 1 || len(history) != 1 || requests[0].key != key || requests[0].loaded || history[0].loaded || requests[0].data.Title != "GET shop.test/cart" {
		t.Fatal("session scan failed to separate saved requests from full captures")
	}
	tt := newTester(t, b.view, 1280, 800)
	tt.Frame()
	if err := tt.Click(locales.SearchSessions()); err != nil {
		t.Fatal(err)
	}
	tt.Type("CART")
	tt.Frame()
	if _, ok := tt.Find(locales.SessionHistory()); ok {
		t.Fatal("unmatched history still visible")
	}
	tt.Key(0, ui.KeyEnter)
	waitForText(t, b, tt, locales.SavedSessionOverview())
	if b.sessions.active != key || requests[0].data.Flows[0].URL != a.flows[0].url || history[0].loaded {
		t.Fatal("search opened the wrong snapshot")
	}
}

// The Sessions section offers Save session… beside Open session…. With no
// captured traffic the save is disabled and says why; captured traffic makes
// it available again.
func TestSessionsSidebarOffersSaveBesideOpen(t *testing.T) {
	a := workspaceApp()
	a.flows, a.frames = nil, nil
	a.recount()
	a.applyFilter()
	save := a.sessionSaveAction()
	if save.id != "session.save" || save.label != locales.SaveSession() || save.enabled || save.reason != locales.NoCapturedTrafficToSave() {
		t.Fatalf("empty capture save action = %+v", save)
	}
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	open, openOK := tt.Find(locales.OpenSession())
	button, saveOK := tt.Find(locales.SaveSession())
	if !openOK || !saveOK || button.Y <= open.Y {
		t.Fatalf("Save session… is not beside Open session…: open %v (%t), save %v (%t)", open, openOK, button, saveOK)
	}
	tt.ClickAt(ui.Point{X: button.X + button.W/2, Y: button.Y + button.H/2})
	if len(a.sessions.items) != 0 {
		t.Fatal("a disabled Save session… saved an empty capture")
	}
	a.flows = []flow{{id: 1, method: "GET", url: "https://example.test"}}
	a.recount()
	a.applyFilter()
	if !a.sessionSaveAction().enabled {
		t.Fatal("Save session… stayed disabled with captured traffic")
	}
	step(tt)
	// Queue the worker's updates as a native window does. Running them
	// inline races the sidebar that Click is still drawing.
	main := make(chan func())
	a.quitOnMain = func(fn func()) { main <- fn }
	if err := tt.Click(locales.SaveSession()); err != nil {
		t.Fatal(err)
	}
	for len(a.sessions.items) == 0 {
		awaitProgressSignal(t, main)()
	}
	waitForText(t, a, tt, locales.SavedSessionOverview())
}

// The Sessions empty state offers Save session… as its second action too.
func TestSessionsEmptyStateOffersSaveSession(t *testing.T) {
	a := workspaceApp()
	a.flows, a.frames = nil, nil
	a.recount()
	a.applyFilter()
	a.workbench.sidebarHidden = true
	a.openPageTab(pageSession, tabOpen{})
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	open, openOK := tt.Find(locales.OpenSession())
	button, saveOK := tt.Find(locales.SaveSession())
	if !openOK || !saveOK || button.X <= open.X {
		t.Fatalf("the Sessions empty state lacks Open/Save buttons: open %v (%t), save %v (%t)", open, openOK, button, saveOK)
	}
	tt.ClickAt(ui.Point{X: button.X + button.W/2, Y: button.Y + button.H/2})
	if len(a.sessions.items) != 0 {
		t.Fatal("a disabled Save session… saved an empty capture")
	}
}
