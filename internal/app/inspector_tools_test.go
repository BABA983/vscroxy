package app

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestNarrowTimingPreviewOpensTheSameTrace(t *testing.T) {
	layoutSizes(t, func(t *testing.T, width, height float32) {
		a := workspaceApp()
		snapshotTiming(a)
		a.workbench.focused = false
		a.inspect.tab[1] = resViewBody
		tt := newLayoutTester(t, a.view, width, height)
		step(tt)
		label := locales.ResponseTimeValue("300 ms")
		r, ok := tt.Find(label)
		if !ok || !tt.HasText("Response pane: Timing") {
			t.Fatal(tt.Texts())
		}
		tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		tt.Advance(time.Second)
		if !tt.HasText("Wait for first byte · 58%") || tt.HasText("Timing waterfall") {
			t.Fatal(tt.Texts())
		}
		frame := tt.Image()
		note := layoutRect(t, tt, frame, locales.TimingPhasesMayOverlap())
		hint := layoutRect(t, tt, frame, locales.TimingInspect())
		if hint.Y-(note.Y+note.H) < 4 {
			t.Fatalf("duration hint needs space below note: %+v %+v", note, hint)
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.MoveTo(ui.Point{})
		step(tt)
		if !tt.HasText("Timing waterfall") || !tt.HasText("Wait for first byte · 58%") {
			t.Fatal(tt.Texts())
		}
	})
}

func TestTimingWaterfallUsesOffsetsAndPreservesEvidence(t *testing.T) {
	a := workspaceApp()
	snapshotTiming(a)
	var tcpColor s.Color
	// The view is built once, so the waterfall is remade when the flow's
	// timing evidence changes, as the app's own view keys it.
	type timingKey struct {
		at             *capture.Timing
		wait, download int
	}
	tt := newTester(t, func() {
		// This bare view is the window the app shows, as app.view would be.
		c := ui.Current()
		currentUpdates().settle = a.settleWorkspace
		tcpColor = uikit.Colors(c.Theme()).MethodPost
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.DynamicOn(derive(func() timingKey {
				f := a.flows[0]
				return timingKey{at: f.timing, wait: f.wait, download: f.download}
			}).Get, func(timingKey) { a.timingView(a.flows[0]) })
		})
	}, 800, 1000)
	if !tt.HasText("250.00 ms") || !tt.HasText("Wait for first byte · 58%") {
		t.Fatal("first byte offset and wait share must use the recorded axis: ", tt.Texts())
	}
	r, ok := tt.Find("Timing phase 4: TCP handshake")
	if !ok {
		t.Fatal("TCP bar missing: ", tt.Texts())
	}
	// TCP occupies 20–36 ms of a 300 ms axis, regardless of the overlapping
	// Connection/DNS rows before it. A cumulative implementation misses 27 ms.
	img := tt.Image()
	inside := img.RGBAAt(int(r.X+r.W*27/300), int(r.Y+r.H/2))
	before := img.RGBAAt(int(r.X+r.W*10/300), int(r.Y+r.H/2))
	if inside.R != tcpColor.R || inside.G != tcpColor.G || inside.B != tcpColor.B || inside == before {
		t.Fatalf("TCP bar not at its actual offset: inside=%v, before=%v, color=%v", inside, before, tcpColor)
	}
	for _, row := range []string{"TCP handshake", "Wait for first byte", "Wait for first byte"} {
		if err := tt.Click(row); err != nil {
			t.Fatal(err)
		}
		tt.MoveTo(ui.Point{})
		step(tt)
		if row == "TCP handshake" && !tt.HasText("203.0.113.7:443") {
			t.Fatal(tt.Texts())
		}
	}
	if !tt.HasText("Select a phase for details") || tt.HasText("203.0.113.7:443") {
		t.Fatal(tt.Texts())
	}
	a.flows[0].timing = &capture.Timing{TotalNS: 450_000, Reused: true, Truncated: true, Phases: []capture.TimingPhase{
		{Name: "TCP", StartNS: 50_000, DurationNS: 400_000, Failed: true, Incomplete: true},
	}}
	step(tt)
	for _, text := range []string{"Timing waterfall", "0.45 ms", "0.40 ms", "Failed", "Open", "Upstream connection reused", "Trace limit reached"} {
		if !tt.HasText(text) {
			t.Fatalf("lost %q: %v", text, tt.Texts())
		}
	}
	if tt.HasText("First byte") || tt.HasText("Longest completed phase") {
		t.Fatal("an unfinished dial does not establish a first byte or completed phase")
	}
	a.flows[0].timing = &capture.Timing{TotalNS: 100_000_000, Phases: []capture.TimingPhase{
		{Name: "Connection", DurationNS: 40_000_000},
		{Name: "DNS", DurationNS: 1_000},
		{Name: "TLS", StartNS: 10_000_000, DurationNS: 30_000_000},
		{Name: "Receive", StartNS: 42_000_000, DurationNS: 58_000_000, Incomplete: true},
	}}
	step(tt)
	for _, want := range []string{"42.00 ms", "TLS handshake · 30%", "<0.01 ms"} {
		if !tt.HasText(want) {
			t.Fatalf("open stream missing %q: %v", want, tt.Texts())
		}
	}
	a.flows[0].timing = &capture.Timing{Phases: []capture.TimingPhase{{Name: "Proxy"}}}
	step(tt)
	if !tt.HasText("Timing waterfall") || !tt.HasText("0.00 ms") {
		t.Fatal("a real zero-duration observation was treated as missing")
	}
	a.flows[0].timing = &capture.Timing{TotalNS: 1, Phases: []capture.TimingPhase{{Name: "TCP", StartNS: 1, DurationNS: 1}}}
	step(tt)
	if !tt.HasText("Invalid timing data") {
		t.Fatal("out-of-range imported timing was rendered as evidence")
	}
	a.flows[0].timing, a.flows[0].wait, a.flows[0].download = nil, 0, 0
	step(tt)
	if !tt.HasText("No timing for this flow") {
		t.Fatal("missing trace was fabricated")
	}
	a.flows[0].wait, a.flows[0].download = 250, 50
	step(tt)
	if !tt.HasText("Aggregate timing only") || tt.HasText("Timing waterfall") {
		t.Fatal("aggregate imports were presented as measured phase traces")
	}
}

func TestTimingInsightsUseCompletedEvidence(t *testing.T) {
	trace := &capture.Timing{TotalNS: 1_000_000_000, Phases: []capture.TimingPhase{{Name: "Wait", DurationNS: 500_000_000}}}
	check := func(want string) {
		t.Helper()
		if _, got := timingAdvice(trace); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	check("")
	trace.Phases[0].DurationNS++
	check(locales.TimingWaitAdvice())
	trace.Phases[0].Incomplete = true
	check("")
	trace.Phases[0] = capture.TimingPhase{Name: "DNS", DurationNS: 200_000_000}
	check(locales.TimingDNSAdvice())
	trace.Truncated = true
	check("")
	trace.Phases[0].Failed = true
	check(locales.TimingFailedAdvice())
}

func TestHeadlineTimingPreservesOverlapsAndOmitsUnobservedPhases(t *testing.T) {
	th := uikit.Theme(false)
	f := flow{timing: &capture.Timing{TotalNS: int64(400 * time.Millisecond), Phases: []capture.TimingPhase{
		{Name: "DNS", DurationNS: int64(11 * time.Millisecond)},
		{Name: "TCP", StartNS: int64(8 * time.Millisecond), DurationNS: int64(40 * time.Millisecond)},
		{Name: "Wait", StartNS: int64(51 * time.Millisecond), DurationNS: int64(300 * time.Millisecond)},
		{Name: "Receive", StartNS: int64(351 * time.Millisecond), DurationNS: int64(49 * time.Millisecond)},
	}}}
	timing := headlineTiming(th, f)
	if len(timing.Phases) != 4 || timing.Longest != "Wait for first byte · 75%" {
		t.Fatalf("wrong measured phases or share: %+v", timing)
	}
	wantStart := []time.Duration{0, 8 * time.Millisecond, 51 * time.Millisecond, 351 * time.Millisecond}
	wantDuration := []time.Duration{11 * time.Millisecond, 40 * time.Millisecond, 300 * time.Millisecond, 49 * time.Millisecond}
	for i, phase := range timing.Phases {
		if phase.Start != wantStart[i] || phase.Duration != wantDuration[i] {
			t.Fatalf("phase %d is %v at %v, want %v at %v", i, phase.Duration, phase.Start, wantDuration[i], wantStart[i])
		}
		if !phase.Precise {
			t.Fatalf("phase %d lost the trace's sub-millisecond precision", i)
		}
	}
	if timing.Total != 400*time.Millisecond || !timing.Precise {
		t.Fatalf("total is %v (precise %v), want 400ms measured precisely", timing.Total, timing.Precise)
	}
}

func TestInspectorCookiesPreserveScopeAndMaskValues(t *testing.T) {
	a := workspaceApp()
	// The table needs the room of the focused inspector for every attribute
	// column; a pane beside the list keeps the columns that fit.
	a.workbench.focused = true
	a.flows[0].respHeader["Set-Cookie"] = []string{"sid=top-secret; Path=/; Secure; HttpOnly; SameSite=None; Partitioned; Expires=Wed, 21 Oct 2037 07:28:00 GMT", "sid=other-secret; Path=/admin; Max-Age=0", "invalid"}
	a.inspect.ready, a.inspect.tab[1] = true, resViewCookies
	tt := newTester(t, a.view, 1280, 800)
	// The panes take their room on the first tick, not in the build.
	step(tt)
	if tt.HasText("top-secret") || !tt.HasText("2 cookies · captured headers") || !tt.HasText("1 invalid cookie headers; inspect Raw for original bytes") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Reveal cookie values"); err != nil {
		t.Fatal(err)
	}
	// One row per Set-Cookie line, with the name and value in their own cells
	// and the attributes in their own columns.
	ids := 0
	for _, text := range tt.Texts() {
		if text == "sid" {
			ids++
		}
	}
	for _, want := range []string{"top-secret", "other-secret", "Path", "/admin", "HttpOnly", "Secure", "SameSite", "None", "true"} {
		if !tt.HasText(want) {
			t.Fatalf("Set-Cookie attribute %q was lost: %v", want, tt.Texts())
		}
	}
	if ids < 2 {
		t.Fatalf("the repeated cookie name was lost: %v", tt.Texts())
	}
	if err := tt.Click("Hide cookie values"); err != nil {
		t.Fatal(err)
	}
	a.picked = 1
	step(tt)
	if a.inspect.reveal != [2]bool{} {
		t.Fatal("cookie reveal survived changing exchange")
	}
	if len(a.flows[0].respHeader.Values("Set-Cookie")) != 3 {
		t.Fatal("inspection changed captured headers")
	}
}

func TestInspectorDecodeSelectionDoesNotChangeBody(t *testing.T) {
	a := workspaceApp()
	a.flows[0].resBody = "prefix aGVsbG8 suffix"
	a.flows[0].respHeader = http.Header{"Content-Type": {"text/plain"}}
	openResponseBody(a)
	tt := newTester(t, a.view, 1280, 800)
	reader := a.bodyText[0]
	start := strings.Index(reader.Buffer.String(), "aGVsbG8")
	reader.Select(start, start+7)
	if err := tt.Click("Response pane options"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Decode text…"); err != nil {
		t.Fatal(err)
	}
	if a.decoder.input != "aGVsbG8" {
		t.Fatalf("did not capture selection: %q", a.decoder.input)
	}
	if err := tt.Click("Decode"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Copy result"); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != "hello" || reader.Buffer.String() != "prefix aGVsbG8 suffix" || a.flows[0].resBody != "prefix aGVsbG8 suffix" {
		t.Fatal("decoder changed source or copied a different result")
	}
	if err := tt.Click("Decode input"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("not base64!")
	if err := tt.Click("Decode"); err != nil {
		t.Fatal(err)
	}
	if a.decoder.result != nil || !tt.HasText("invalid Base64; use standard or URL-safe encoding") {
		t.Fatal("invalid decode retained stale success")
	}
}

func waitInspection(t *testing.T, tt *ui.Tester, ready func() bool) {
	t.Helper()
	guard, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	for !ready() {
		if guard.Err() != nil {
			t.Fatal("inspection did not settle: ", tt.Texts())
		}
		runtime.Gosched()
		step(tt)
	}
	step(tt)
}

func TestInspectorCompletionWithoutWorkspace(t *testing.T) {
	var job bodyInspection
	var shown string
	posted := make(chan struct{})
	tt := ui.NewTester(func() {
		c := ui.Current()
		state := inspectProgress(&job)
		ui.Watch(state.Get, func(_, _ uint64) {
			if job.result != nil {
				shown = job.result.Buffer.String()
			}
		})
		job.start(func(apply func()) {
			c.Post(apply)
			close(posted)
		}, func(context.Context) inspectionResult {
			return inspectionResult{text: "complete"}
		})
	}, 320, 200)
	defer tt.Close()
	awaitChan(t, posted, "inspection did not post its result")
	tt.Frame()
	if shown != "complete" {
		t.Fatalf("standalone inspection showed %q", shown)
	}
}

func TestInspectorJSONQueryReadsCompleteSideAndKeepsSource(t *testing.T) {
	for _, side := range []string{"Request", "Response", "Sent"} {
		t.Run(side, func(t *testing.T) {
			const body = `{"rows":[{"n":3},{"n":19},{"n":7}],"exact":9007199254740993}`
			path := filepath.Join(t.TempDir(), "body.json")
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			a := workspaceApp()
			a.flows[0].reqBody = `{"wrong":"request preview"}`
			a.flows[0].resBody = `{"wrong":"response preview"}`
			if side == "Request" {
				a.flows[0].reqFile, a.flows[0].reqSize = path, len(body)
			} else {
				a.flows[0].resFile, a.flows[0].resSize = path, len(body)
			}
			if side == "Sent" {
				openDraft(a, a.flows[0])
				a.sentSet = true
				a.response = &capture.Flow{Status: 200, ResponseBody: "{", ResponseBodyFile: path, ResponseBodySize: len(body)}
			}
			t.Cleanup(a.jsonQuery.job.stop)
			tt := newTester(t, a.view, 1280, 800)
			menu := side + " pane options"
			if side == "Sent" {
				menu = "Response body format"
			}
			if err := tt.Click(menu); err != nil {
				t.Fatal(err)
			}
			if err := chooseMenu(tt, "Query JSON…"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("JSON query expression"); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("$.exact")
			if err := tt.Click("Run query"); err != nil {
				t.Fatal(err)
			}
			waitInspection(t, tt, func() bool { return a.jsonQuery.job.answers == nil })
			if err := tt.Click("Copy results"); err != nil {
				t.Fatal(err)
			}
			if got := tt.Clipboard(); got != "[\n  9007199254740993\n]" {
				t.Fatalf("query read a preview/wrong side or rounded: %q", got)
			}
			if err := tt.Click("Query dialect"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Click("jq"); err != nil {
				t.Fatal(err)
			}
			if a.jsonQuery.job.result != nil {
				t.Fatal("dialect change retained stale results")
			}
			if err := tt.Click("JSON query expression"); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type(".rows[] | select(.n > 7) | .n")
			if err := tt.Click("Run query"); err != nil {
				t.Fatal(err)
			}
			waitInspection(t, tt, func() bool { return a.jsonQuery.job.answers == nil })
			if err := tt.Click("Copy results"); err != nil {
				t.Fatal(err)
			}
			if tt.Clipboard() != "19" || a.flows[0].resBody != `{"wrong":"response preview"}` {
				t.Fatal("filter result or original evidence changed")
			}
		})
	}
}

func TestInspectorJSONQueryErrorsCancellationAndNewSource(t *testing.T) {
	a := workspaceApp()
	a.openJSONQuery(inspectionBody{text: `{"n":1}`, size: 200})
	t.Cleanup(a.jsonQuery.job.stop)
	tt := newTester(t, a.view, 960, 600)
	if err := tt.Click("Run query"); err != nil {
		t.Fatal(err)
	}
	waitInspection(t, tt, func() bool { return a.jsonQuery.job.answers == nil })
	if !tt.HasText("body is incomplete") || a.jsonQuery.job.result != nil {
		t.Fatal("queried an incomplete preview: ", tt.Texts())
	}
	a.openJSONQuery(inspectionBody{text: `null`})
	a.jsonQuery.dialect, a.jsonQuery.expression = "jq", "last(repeat(empty))"
	step(tt)
	// A query the run button starts is bounded by its one-second budget, and
	// a loaded runner can take longer than that to find and click Cancel, so
	// the answer would remove the button first. Start a job that waits for
	// its context instead: Cancel is then the only thing that can end it.
	a.jsonQuery.job.start(testWindows[tt].Post, func(ctx context.Context) inspectionResult {
		<-ctx.Done()
		return inspectionResult{err: ctx.Err()}
	})
	step(tt)
	if err := tt.Click("Cancel query"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Query cancelled") || a.jsonQuery.job.answers != nil {
		t.Fatal("cancel did not release the reader")
	}
	if err := tt.Click("Run query"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	if a.jsonQuery.open || a.jsonQuery.job.answers != nil {
		t.Fatal("closing query left work attached")
	}
	a.openJSONQuery(inspectionBody{text: `{"new":73}`})
	a.jsonQuery.dialect, a.jsonQuery.expression = "jq", ".new"
	step(tt)
	if err := tt.Click("Run query"); err != nil {
		t.Fatal(err)
	}
	waitInspection(t, tt, func() bool { return a.jsonQuery.job.answers == nil })
	if err := tt.Click("Copy results"); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != "73" {
		t.Fatal("old job replaced new source")
	}
}

func TestBodyViewReadsTheDraftAsAFormOrProtobuf(t *testing.T) {
	for _, tc := range []struct{ name, contentType, body, format, want string }{
		{"form", "application/x-www-form-urlencoded", "tag=first&tag=a+b&plus=%2B&flag", "Form", "4 form fields · original order"},
		{"protobuf", "application/grpc", string(pbMessage(pbBytes(1, []byte("find")))), "Protobuf", "Schema…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := workspaceApp()
			a.flows[0].reqHeader.Set("Content-Type", tc.contentType)
			a.flows[0].reqBody = tc.body
			a.inspect.tab[0], a.inspect.ready = composeTabBody, true
			t.Cleanup(func() {
				a.structured[0].stop()
				a.structured[1].stop()
				a.protobuf.stop()
			})
			tt := newTester(t, a.view, 1280, 800)
			// Editing unmounts the captured form viewer that polls this job.
			waitInspection(t, tt, func() bool { return a.structured[1].job.answers == nil })
			if err := tt.Click(locales.EditRequest()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			// The editor is the Body view until a format is chosen; the choice
			// reads the draft's own bytes without changing them.
			if !tt.HasText("Request body") {
				t.Fatalf("the body did not open in the editor: %q", tt.Texts())
			}
			if err := tt.Click(locales.ReadBodyAs()); err != nil {
				t.Fatal(err)
			}
			if err := chooseMenu(tt, tc.format); err != nil {
				t.Fatal(err)
			}
			waitInspection(t, tt, func() bool { return a.structured[1].job.answers == nil })
			if !tt.HasText(tc.want) || a.composeBody != tc.body {
				t.Fatalf("reading the draft as %s changed it or showed nothing: %q", tc.format, tt.Texts())
			}
			// Back to the editor: the bytes stay editable.
			if err := tt.Click(locales.ReadBodyAs()); err != nil {
				t.Fatal(err)
			}
			if err := chooseMenu(tt, locales.EditBody()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText("Request body") || a.composeBody != tc.body {
				t.Fatalf("Edit did not return the editor: %q", tt.Texts())
			}
		})
	}
}

func TestInspectorStructuredBodiesAutoCopyAndOriginal(t *testing.T) {
	for _, tc := range []struct{ name, contentType, body, want string }{
		{"request form", "application/x-www-form-urlencoded", "tag=one&tag=a+b&plus=%2B&flag", "4 form fields · original order"},
		{"response multipart", "multipart/form-data; boundary=fixture", "--fixture\r\nContent-Disposition: form-data; name=\"tag\"\r\n\r\nhello\r\n--fixture--\r\n", "1 parts · files are not previewed"},
		{"response XML", "application/xml", "<r><n>73</n><n>19</n></r>", "XML · read-only inspection"},
		{"sent MessagePack", "application/msgpack", "\xcf\x00\x20\x00\x00\x00\x00\x00\x01", "MessagePack · read-only inspection"},
		{"sent form", "application/x-www-form-urlencoded", "name=hello+world&name=second", "2 form fields · original order"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := workspaceApp()
			side := 0
			if strings.HasPrefix(tc.name, "request") {
				side = 1
				a.flows[0].reqBody, a.flows[0].reqHeader = tc.body, http.Header{"Content-Type": {tc.contentType}}
				// The structured reader of a request is a reader: trailers
				// keep this capture out of the editor, which edits the bytes
				// as they are.
				a.flows[0].reqTrailer = http.Header{"X-Done": {"1"}}
			} else {
				a.flows[0].resBody, a.flows[0].respHeader = tc.body, http.Header{"Content-Type": {tc.contentType}}
			}
			if strings.HasPrefix(tc.name, "sent") {
				openDraft(a, a.flows[0])
				a.sentSet = true
				a.response = &capture.Flow{Status: 200, ResponseHeader: http.Header{"Content-Type": {tc.contentType}}, ResponseBody: tc.body}
			}
			t.Cleanup(func() {
				a.structured[0].stop()
				a.structured[1].stop()
				if a.requestDocument != nil {
					a.requestDocument.structured.stop()
				}
			})
			tt := newTester(t, a.view, 1280, 800)
			reader := &a.structured[side]
			if strings.HasPrefix(tc.name, "sent") {
				reader = &a.requestDocument.structured
			}
			waitInspection(t, tt, func() bool { return reader.job.answers == nil })
			if !tt.HasText(tc.want) {
				t.Fatal("Auto did not select structured viewer: ", tt.Texts())
			}
			if err := tt.Click("Copy view"); err != nil {
				t.Fatal(err)
			}
			switch {
			case strings.HasSuffix(tc.name, "XML"):
				if tt.Clipboard() != "<r>\n  <n>73</n>\n  <n>19</n>\n</r>" {
					t.Fatal("XML not formatted: ", tt.Clipboard())
				}
			case strings.HasSuffix(tc.name, "MessagePack"):
				if tt.Clipboard() != "9007199254740993" {
					t.Fatal("MessagePack integer rounded")
				}
			case strings.HasSuffix(tc.name, "form"):
				if !strings.Contains(tt.Clipboard(), `"rawValue"`) || !strings.Contains(tt.Clipboard(), `"key"`) {
					t.Fatal("copy lost form original/decoded spellings")
				}
			}
			if strings.HasPrefix(tc.name, "sent") {
				if a.response.ResponseBody != tc.body {
					t.Fatal("inspection changed sent response")
				}
			} else if side == 1 && a.flows[0].reqBody != tc.body || side == 0 && a.flows[0].resBody != tc.body {
				t.Fatal("inspection changed captured bytes")
			}
		})
	}
}

func TestInspectorStructuredErrorsRemainVisibleAndResetOnNewFlow(t *testing.T) {
	a := workspaceApp()
	// These bytes are also valid protobuf. Auto must still use the declared
	// MessagePack decoder, not confuse its optional format index with protobuf.
	a.flows[0].resBody, a.flows[0].respHeader = "\x08\x01", http.Header{"Content-Type": {"application/msgpack"}}
	t.Cleanup(a.structured[0].stop)
	tt := newTester(t, a.view, 960, 600)
	step(tt)
	waitInspection(t, tt, func() bool { return a.structured[0].job.answers == nil })
	if !tt.HasText("MessagePack requires exactly one value") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Response body format"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, "Hex"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("08 01") {
		t.Fatal("Hex no longer reaches original bytes: ", tt.Texts())
	}
	a.flows[1].resBody, a.flows[1].respHeader = "x=next", http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}
	a.picked = 1
	step(tt)
	waitInspection(t, tt, func() bool { return a.structured[0].job.answers == nil })
	if !tt.HasText("1 form fields · original order") || tt.HasText("MessagePack requires exactly one value") {
		t.Fatal("new flow retained the old decoder/error: ", tt.Texts())
	}
}

func TestInspectorJSONColumnsReadCompleteBodiesSortAndReplace(t *testing.T) {
	a := workspaceApp()
	t.Cleanup(a.columnRead.stop)
	file := filepath.Join(t.TempDir(), "body.json")
	if err := os.WriteFile(file, []byte(`{"ID":9007199254740993,"id":7}`), 0600); err != nil {
		t.Fatal(err)
	}
	a.flows[0].resBody, a.flows[0].resFile = "preview is not JSON", file
	a.flows[1].resBody = `{"ID":100,"id":31}`
	a.flows[0].reqBody, a.flows[1].reqBody = `{"id":"request-first"}`, `{"id":"request-second"}`
	large := customColumn{Source: sourceResponseJSON, Name: "/ID"}
	small := customColumn{Source: sourceResponseJSON, Name: "/id"}
	req := customColumn{Source: sourceRequestJSON, Name: "/id"}
	a.setCustomColumns([]customColumn{large, small, req})
	a.sort = ui.SortOrder{Column: large.id()}
	tt := newTester(t, a.view, 1280, 800)
	settle := func() {
		waitInspection(t, tt, func() bool {
			return a.columnRead.answers == nil && len(a.columnRead.queue) == 0 && !a.columnRead.dirty
		})
	}
	settle()
	if !tt.HasText("9007199254740993") || !tt.HasText("request-first") || a.columnValue(small, a.flows[0]) != "7" || a.visible[0] != 1 {
		t.Fatal("column sides/case, complete retained body, integer precision or lexical sort wrong: ", tt.Texts(), a.visible)
	}
	// A changed body cannot keep a prior answer; malformed data is visible.
	a.flows[1].resBody = `{"ID":1,"ID":2}`
	a.applyFilter()
	step(tt)
	settle()
	if !tt.HasText("Unavailable") || a.columnValue(large, a.flows[1]) != "" {
		t.Fatal("malformed source kept old value", tt.Texts())
	}
	a.setCustomColumns([]customColumn{{Source: sourceQuery, Name: "page"}})
	step(tt)
	if tt.HasText("Unavailable") || tt.HasText("9007199254740993") || a.flows[0].resBody != "preview is not JSON" {
		t.Fatal("removed column persisted, or capture was changed")
	}
}

func TestInspectorGraphQLOperationsSelectFilterAndInvalidate(t *testing.T) {
	a := workspaceApp()
	t.Cleanup(a.columnRead.stop)
	file := filepath.Join(t.TempDir(), "request.json")
	body := `{"query":"query Other { a } mutation Save { b }", "operationName":"Save"}`
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	a.flows[0].method, a.flows[0].reqBody, a.flows[0].reqFile = "POST", "incomplete preview", file
	a.flows[0].reqHeader.Set("Content-Type", "application/json")
	a.flows[1].method, a.flows[1].url = "GET", "https://api.example.com/graphql?query="+url.QueryEscape(`query Search { items { id } }`)
	a.setCustomColumns([]customColumn{graphqlColumn})
	a.sort = ui.SortOrder{Column: graphqlColumn.id()}
	tt := newTester(t, a.view, 1280, 800)
	settle := func() {
		waitInspection(t, tt, func() bool {
			return a.columnRead.answers == nil && len(a.columnRead.queue) == 0 && !a.columnRead.dirty
		})
	}
	settle()
	if !tt.HasText("mutation Save") || !tt.HasText("query Search") || a.visible[0] != 0 {
		t.Fatal("GET, retained POST selection or operation sorting incorrect: ", tt.Texts(), a.visible)
	}
	// The filter must work without the display column and preserve exact case.
	a.setCustomColumns(nil)
	a.filterTriage.Operation = "Save"
	a.applyFilter()
	step(tt)
	settle()
	if got := visibleIDs(a); len(got) != 1 || got[0] != a.flows[0].id {
		t.Fatal("operation filter depends on visible column: ", got)
	}
	a.filterTriage.Operation = "save"
	a.applyFilter()
	if len(a.visible) != 0 {
		t.Fatal("operation matching ignored case")
	}
	a.filterTriage.Operation = "Other"
	a.applyFilter()
	if len(a.visible) != 0 {
		t.Fatal("unselected operation matched")
	}
	// A changed URL alone must invalidate a cached GET operation.
	a.filterTriage.Operation = "Search"
	a.flows[1].url = "https://api.example.com/graphql?query=" + url.QueryEscape(`query Renamed { items { id } }`)
	a.applyFilter()
	if len(a.visible) != 0 {
		t.Fatal("stale operation matched changed metadata")
	}
	step(tt)
	settle()
	a.filterTriage.Operation = "Renamed"
	a.applyFilter()
	if got := visibleIDs(a); len(got) != 1 || got[0] != a.flows[1].id {
		t.Fatal("changed GET URL not parsed", got)
	}
	// A batch matches a selected member; one malformed entry invalidates all.
	a.flows[1].method = "POST"
	a.flows[1].reqHeader = http.Header{"Content-Type": {"application/json"}}
	a.flows[1].reqBody = `[{"query":"query Renamed { a }"},{"query":"{ b }"}]`
	a.applyFilter()
	step(tt)
	settle()
	if len(a.visible) != 1 {
		t.Fatal("selected batch member did not match")
	}
	a.flows[1].reqBody = `[{"query":"query Renamed { a }"},{"query":"not GraphQL"}]`
	a.setCustomColumns([]customColumn{graphqlColumn})
	step(tt)
	settle()
	if len(a.visible) != 0 {
		t.Fatal("partial batch result matched")
	}
	a.filterTriage.Operation = ""
	a.applyFilter()
	step(tt)
	if !tt.HasText("Unavailable") || a.flows[0].reqBody != "incomplete preview" {
		t.Fatal("parse failure not visible, or inspection changed the capture")
	}
}

func TestDecoderShowsKeyValueTableAndInlineImage(t *testing.T) {
	a := workspaceApp()
	a.decoder = quickDecoder{open: true, kind: "Key-value", input: "name=vscroxy&port=8080"}
	tt := newTester(t, a.view, 1100, 800)
	if err := tt.Click("Decode"); err != nil {
		t.Fatal(err)
	}
	if len(a.decoder.fields) != 2 || a.decoder.fields[1].Key != "port" || a.decoder.fields[1].Value != "8080" || a.decoder.result == nil {
		t.Fatalf("key-value decode: %+v", a.decoder.fields)
	}
	if !tt.HasText("8080") {
		t.Fatal("decoded table did not render the value")
	}
	a.decoder = quickDecoder{open: true, kind: "Base64 image", input: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="}
	if err := tt.Click("Decode"); err != nil {
		t.Fatal(err)
	}
	if a.decoder.image == nil || a.decoder.mediaType != "image/png" || a.decoder.result != nil {
		t.Fatalf("image decode: %v %q", a.decoder.image != nil, a.decoder.mediaType)
	}
	a.decoder = quickDecoder{open: true, kind: "Base64 image", input: base64.StdEncoding.EncodeToString(hugePNG(60000, 60000))}
	if err := tt.Click("Decode"); err != nil {
		t.Fatal(err)
	}
	if a.decoder.image != nil || !strings.Contains(a.decoder.error, "60,000×60,000") {
		t.Fatalf("huge decoder image: %v %q", a.decoder.image != nil, a.decoder.error)
	}
}
