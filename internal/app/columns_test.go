package app

import (
	"slices"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// The header menu is the table's column manager: the traffic's headers become
// columns in one click, a column hides without losing its definition, and the
// reset puts the default table back. Submenu items are chosen by label, as
// pickMenu does: the menu is drawn in the window, where a tester clicks what
// it shows.
func TestHeaderMenuAddsATrafficHeaderColumnAndHidesIt(t *testing.T) {
	a := workspaceApp()
	a.flows[0].reqHeader.Set("X-Trace", "trace-1")
	tt := newTester(t, a.view, 1920, 900)
	tt.Frame()
	column := customColumn{Source: sourceRequestHeader, Name: "X-Trace"}
	open := func() {
		t.Helper()
		if err := tt.RightClick("Host"); err != nil {
			t.Fatal(err)
		}
	}
	open()
	if err := pickMenu(tt, "Request headers", "X-Trace"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Equal(a.customColumns, []customColumn{column}) {
		t.Fatalf("custom columns = %+v, want the chosen header", a.customColumns)
	}
	if !tt.HasText("X-Trace (request)") {
		t.Fatalf("the added column is not in the table: %v", tt.Texts())
	}
	// The same header again hides its column and keeps the definition, so a
	// column is never lost by unchecking it.
	open()
	if err := pickMenu(tt, "Request headers", "X-Trace"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Equal(a.customColumns, []customColumn{column}) || !slices.Contains(a.hiddenColumns, column.id()) {
		t.Fatalf("custom columns %+v, hidden %v", a.customColumns, a.hiddenColumns)
	}
	if tt.HasText("X-Trace (request)") {
		t.Fatal("a hidden column is still in the table")
	}
	if slices.ContainsFunc(a.captureColumns(), func(col captureColumn) bool { return col.id == column.id() }) {
		t.Fatal("CSV export kept a hidden column")
	}
	// The column's own header still removes it for good. The table lays the
	// column out past its right edge, so click the part of the header the
	// table shows rather than its middle, which the inspector covers.
	open()
	if err := pickMenu(tt, "Request headers", "X-Trace"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	header, ok := tt.Find("X-Trace (request)")
	if !ok {
		t.Fatalf("the column shown again has no header: %v", tt.Texts())
	}
	tt.RightClickAt(ui.Point{X: header.X + 20, Y: header.Y + header.H/2})
	if err := chooseMenu(tt, "Remove “X-Trace (request)” column"); err != nil {
		t.Fatal(err)
	}
	if len(a.customColumns) != 0 {
		t.Fatalf("custom columns = %+v after removing the column", a.customColumns)
	}
}

func TestHeaderMenuResetRestoresTheDefaultTable(t *testing.T) {
	a := workspaceApp()
	a.hiddenColumns = []string{"status"}
	a.customColumns = []customColumn{{Source: sourceRequestHeader, Name: "X-Trace"}}
	a.columns.Order = []string{"method", "id"}
	tt := newTester(t, a.view, 1920, 900)
	tt.Frame()
	if err := tt.RightClick("Host"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Reset all columns"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.hiddenColumns) != 0 || len(a.customColumns) != 0 || len(a.columns.Order) != 0 {
		t.Fatalf("after the reset: hidden %v, custom %+v, order %v", a.hiddenColumns, a.customColumns, a.columns.Order)
	}
	number, _ := tt.Find("#")
	status, _ := tt.Find("Status")
	method, _ := tt.Find("Method")
	if number.X >= status.X || status.X >= method.X {
		t.Fatalf("the reset did not restore the default column order: # at %v, Status at %v, Method at %v", number.X, status.X, method.X)
	}
}

// A column read from a body shows its values again once the table shows it,
// rather than staying blank because its cells were never read while hidden.
func TestHeaderMenuReadsABodyColumnShownAgain(t *testing.T) {
	a := workspaceApp()
	a.flows[0].resBody = `{"data":{"user":{"id":"u-1"}}}`
	column := customColumn{Source: sourceResponseJSON, Name: "/data/user/id"}
	a.customColumns = []customColumn{column}
	a.hiddenColumns = []string{column.id()}
	tt := newTester(t, a.view, 1440, 860)
	tt.Frame()
	if err := tt.RightClick("Host"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("/data/user/id (response JSON)"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); a.columnRead.dirty || a.columnRead.answers != nil || len(a.columnRead.queue) > 0; {
		if time.Now().After(deadline) {
			t.Fatal("the column did not finish reading its body")
		}
		tt.Frame()
	}
	tt.Frame()
	if !tt.HasText("u-1") {
		t.Fatalf("the column shown again has no value: %v", tt.Texts())
	}
}

// The default window puts the inspector beside the list, which leaves the
// table the width where the client used to give way. Which app sent a request
// is what the capture is read for, so the client stays and the columns beside
// it make the room.
func TestCaptureTableKeepsTheClientBesideTheInspector(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !a.workbench.sideBySide {
		t.Fatal("the default 1280x800 window does not put the inspector beside the list")
	}
	header, ok := tt.Find("Client")
	if !ok {
		t.Fatalf("the Client column is missing beside the inspector: %v", tt.Texts())
	}
	cell, ok := tt.Find("Browser")
	if !ok || cell.W <= 0 {
		t.Fatalf("the Client column has no visible text: %+v, ok %v", cell, ok)
	}
	if header.W < uikit.Scaled(90) {
		t.Fatalf("the Client column is too narrow for the app's name: %+v", header)
	}
	if cell.X < header.X || cell.X >= header.X+header.W {
		t.Fatalf("the client's name sits outside its column: name %+v, column %+v", cell, header)
	}
}

// A list too narrow for every column keeps the order it had: the remote
// address goes before the client, and the request and its answer stay.
func TestCaptureTableNarrowListGivesUpRemoteThenClient(t *testing.T) {
	for _, tc := range []struct {
		width          int
		remote, client bool
	}{
		{700, false, true},
		{640, false, false},
		{520, false, false},
	} {
		a := workspaceApp()
		tt := newTester(t, a.view, float32(tc.width), 800)
		tt.Frame()
		if got := tt.HasText("Remote IP"); got != tc.remote {
			t.Errorf("at %d px: Remote IP shown = %v, want %v (%v)", tc.width, got, tc.remote, tt.Texts())
		}
		if got := tt.HasText("Client"); got != tc.client {
			t.Errorf("at %d px: Client shown = %v, want %v (%v)", tc.width, got, tc.client, tt.Texts())
		}
		if !tt.HasText("Method") || !tt.HasText("Path") || !tt.HasText("Status") {
			t.Errorf("at %d px: the columns that name a request gave way: %v", tc.width, tt.Texts())
		}
		duration, ok := tt.Find("Duration")
		if !ok || duration.W < uikit.Scaled(80) || duration.X+duration.W > float32(tc.width) {
			t.Errorf("at %d px: duration clipped: %v", tc.width, duration)
		}
	}
}

func TestCompactCaptureGroupsKeepDestinationsInThePath(t *testing.T) {
	a := splitTestApp(t)
	a.flows[0].kind, a.flows[0].method, a.flows[0].host = "connect", "CONNECT", "tunnel.test"
	a.recount()
	a.applyFilter()
	tt := newTester(t, a.view, 960, 600)
	step(tt)
	if tt.HasText("Host") || !tt.HasText("/health  ·  other.test") || !tt.HasText("tunnel.test") {
		t.Fatalf("compact destinations: %v", tt.Texts())
	}
	a.setColumnShown("host", true)
	step(tt)
	if !tt.HasText("Host") || tt.HasText("/health  ·  other.test") {
		t.Fatal("an explicit Host column should replace the inline destination")
	}
}

func TestCaptureTableKeepsPathBesideCombinedMarks(t *testing.T) {
	a := workspaceApp()
	f := &a.flows[0]
	f.pinned, f.color, f.note, f.dns = true, "Blue", "Review", "api.example.com → 192.0.2.3"
	d := a.newDocument(savedRequest{}, "")
	d.baseline = d.value()
	d.composeMethod = "PATCH"
	d.sentSet = true
	a.flowDrafts = map[int]*requestDocument{f.id: d}
	a.recount()
	a.applyFilter()
	tt := newTester(t, func() { a.trafficTableAt(ui.Current().Theme(), 420, nil) }, 420, 200)
	tt.Frame()
	step(tt)
	path, ok := tt.Find(f.host + f.path)
	mark, mapped := tt.Find(mappedBadgeLabel(*f))
	if !ok || !mapped || path.W < 24 || path.X < mark.X+mark.W || path.X+path.W > 420 {
		t.Fatalf("mapping %v (%t), path %v (%t)", mark, mapped, path, ok)
	}
	for _, state := range []struct{ edited, resent bool }{{true, true}, {true, false}, {false, true}, {false, false}} {
		d.sentSet = state.resent
		d.composeMethod = d.baseline.Method
		if state.edited {
			d.composeMethod = "PATCH"
		}
		step(tt)
		_, edited := tt.Find(locales.Edited())
		_, resent := tt.Find(locales.ResentInInspector())
		if edited != state.edited || resent != state.resent {
			t.Fatalf("want %+v, got edited=%t resent=%t", state, edited, resent)
		}
	}
}

func TestCaptureTableReservesPathBeforeSecondaryColumns(t *testing.T) {
	a := workspaceApp()
	a.workbench.layout = "bottom"
	a.sidebarWidth = 220
	tt := newTester(t, a.view, 1130, 800)
	tt.Frame()
	path, ok := tt.Find("Path")
	if !ok || path.W < uikit.Scaled(200) || tt.HasText("Remote IP") {
		t.Fatalf("secondary columns crowded the path: %+v, %v", path, tt.Texts())
	}
	if err := tt.RightClick("Host"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Remote IP"); err != nil {
		t.Fatal(err)
	}
	step(tt)
	if !tt.HasText("Remote IP") {
		t.Fatal("explicit Remote IP choice lost to automatic sizing")
	}
}

// The columns Proxyman has and this table did not are optional: they cost
// room, so the header menu puts them in and remembers the choice.
func TestHeaderMenuAddsOptionalColumns(t *testing.T) {
	a := workspaceApp()
	a.flows[0].timing = &capture.Timing{TotalNS: 60_000_000, Phases: []capture.TimingPhase{
		{Name: "Send", DurationNS: 2_000_000},
		{Name: "Wait", DurationNS: 30_000_000},
		{Name: "Receive", DurationNS: 28_000_000},
	}}
	tt := newTester(t, a.view, 1920, 900)
	tt.Frame()
	if tt.HasText("Latency") || tt.HasText("SSL") {
		t.Fatalf("an optional column is in the table before it is chosen: %v", tt.Texts())
	}
	if err := tt.RightClick("Host"); err != nil {
		t.Fatal(err)
	}
	if err := pickMenu(tt, "Timing", "Latency"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Contains(a.shownColumns, "latency") {
		t.Fatalf("shown columns = %v", a.shownColumns)
	}
	if !tt.HasText("Latency") || !tt.HasText("30 ms") {
		t.Fatalf("the latency column is not in the table: %v", tt.Texts())
	}
	// Reset puts the default table back, optional columns included.
	if err := tt.RightClick("Host"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Reset all columns"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.shownColumns) != 0 || tt.HasText("Latency") {
		t.Fatalf("after the reset: shown %v, texts %v", a.shownColumns, tt.Texts())
	}
}

// Each optional column shows what it measures, from the trace when there is
// one and from the aggregate when there is not.
func TestOptionalColumnsShowMeasuredValues(t *testing.T) {
	a := workspaceApp()
	a.shownColumns = append([]string(nil), optionalColumns...)
	f := &a.flows[0]
	f.note = "checkout regression"
	f.actions = []string{"No Caching", "Map Remote · /api → https://staging.test/api"}
	f.conn.tls, f.conn.cipher = "TLS 1.3", "TLS_AES_128_GCM_SHA256"
	f.reqWire, f.reqSize, f.resSize = 1200, 2400, 9000
	f.timing = &capture.Timing{TotalNS: 60_000_000, Phases: []capture.TimingPhase{
		{Name: "Send", DurationNS: 2_000_000},
		{Name: "Wait", DurationNS: 30_000_000},
		{Name: "Receive", DurationNS: 28_000_000},
	}}
	// A capture without a trace falls back to the aggregate wait and download.
	a.flows[1].wait, a.flows[1].download = 40, 60
	tt := newTester(t, a.view, 2400, 900)
	tt.Frame()
	for _, want := range []string{"30 ms", "2 ms", "28 ms", "40 ms", "60 ms", "8.8 KB", "1.2 KB", "2.3 KB", "checkout regression"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in the optional columns: %v", want, tt.Texts())
		}
	}
}

// The CSV export mirrors the table's optional columns, with numbers as
// numbers and a measured phase left empty when the capture has none.
func TestOptionalColumnsReachTheCsvExport(t *testing.T) {
	a := workspaceApp()
	a.shownColumns = []string{"latency", "comment", "tools", "ssl"}
	f := &a.flows[0]
	f.note, f.actions = "checkout regression", []string{"No Caching"}
	f.timing = &capture.Timing{TotalNS: 60_000_000, Phases: []capture.TimingPhase{{Name: "Wait", DurationNS: 30_000_000}}}
	want := map[string]string{
		"ssl": "TLS", "latency": "30", "comment": "checkout regression", "tools": "No Caching",
	}
	for _, col := range a.captureColumns() {
		if value, ok := want[col.id]; ok {
			if got := a.captureCellValue(*f, col).value; got != value {
				t.Errorf("%s = %q, want %q", col.id, got, value)
			}
			delete(want, col.id)
		}
	}
	if len(want) != 0 {
		t.Fatalf("the export is missing %v", want)
	}
	// The second capture has no trace, so its latency is the aggregate and an
	// empty phase stays empty.
	if got := a.captureCellValue(a.flows[1], captureColumn{id: "latency"}).value; got != "" {
		t.Errorf("latency without a trace = %q", got)
	}
}

// A credential header would put a token on screen, so the menu leaves it to
// Add column…, where it is added by name.
func TestHeaderMenuLeavesCredentialHeadersToAddColumn(t *testing.T) {
	a := workspaceApp()
	a.flows[0].reqHeader.Set("Authorization", "Bearer secret")
	var headers action
	for _, x := range a.columnActions("", nil) {
		if x.label == locales.RequestHeaders() {
			headers = x
		}
	}
	if headers.items == nil {
		t.Fatal("the header menu has no Request headers submenu")
	}
	var offered []string
	for _, x := range headers.items {
		offered = append(offered, x.label)
	}
	if slices.Contains(offered, "Authorization") {
		t.Fatalf("credential header offered as a column: %v", offered)
	}
	if !slices.Contains(offered, "Accept") {
		t.Fatalf("ordinary headers missing from the submenu: %v", offered)
	}
	if !slices.Contains(offered, locales.CredentialHeadersAreAddedByName()) {
		t.Fatalf("the submenu does not say where credential headers come from: %v", offered)
	}
}
