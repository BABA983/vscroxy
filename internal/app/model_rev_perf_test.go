package app

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestWorkspaceUpdateIsolation(t *testing.T) {
	a, b := benchApp(1000), benchApp(1000)
	first := newTester(t, a.view, 1440, 900)
	second := newTester(t, b.view, 1440, 900)
	first.Frame()
	second.Frame()
	before := b.builds
	a.togglePin(a.flows[0])
	first.Frame()
	if _, ok := first.Find(locales.Pinned()); !ok {
		t.Fatal("pin did not reach its window")
	}
	if b.builds != before {
		t.Fatal("pin published to the last window opened")
	}
	if n := len(a.mountedRows); n == 0 || n >= len(a.flows) {
		t.Fatalf("mounted %d of %d retained rows", n, len(a.flows))
	}
	first.Close()
	if len(a.mountedRows) != 0 || len(a.updates.fields) != 0 || a.uiContext.Load() != nil || windowUpdates[testWindows[first]] != nil {
		t.Fatal("closing the first window retained row subscriptions or a posting target")
	}
	step(second)
	if b.builds == before {
		t.Fatal("closing another workspace stopped updates")
	}
}

func TestRunnerProgressReachesOnlyMountedResults(t *testing.T) {
	a := workspaceApp()
	a.openRunner()
	r := &a.runner
	r.running = true
	r.events = make(chan runnerEvent, 4)
	wake := a.runnerProgress(r.events)
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	step(tt)
	a.updates.trace = &updateTrace{}
	for _, name := range []string{"first", "second"} {
		r.events <- runnerEvent{row: runnerRow{key: name, name: name, failed: name == "second"}}
		wake()
	}
	tt.Frame()
	if !tt.HasText(locales.RunnerResults(2, 1)) || len(r.rows) != 2 || r.rows[0].name != "first" || r.rows[1].name != "second" || a.updates.trace.scans != 0 {
		t.Fatalf("runner lost progress or woke the workspace: completed=%d scans=%d", r.completed, a.updates.trace.scans)
	}
	r.open = false
	step(tt)
	tt.Advance(time.Second)
	if r.progress != nil {
		t.Fatal("closed dialog retained the progress subscription")
	}
	a.updates.trace = &updateTrace{}
	r.events <- runnerEvent{row: runnerRow{key: "third"}}
	wake()
	tt.Frame()
	if r.completed != 3 || a.updates.trace.scans != 0 {
		t.Fatal("background run must keep recording without refreshing the window")
	}
}

func TestWorkerWakeupsCoalesceWithoutPollingOtherQueues(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	a.certificate.pending = make(chan certificateResult, 1)
	a.certificate.checking = true
	a.certificate.pending <- certificateResult{}
	a.clientUI.result = make(chan clientSetupResult, 1)
	a.clientUI.result <- clientSetupResult{action: "devices"}
	step(tt)
	if !a.certificate.checking || a.clientUI.androidLoaded {
		t.Fatal("an unrelated action drained worker queues")
	}
	a.workerReady(clientSetupReady)
	a.workerReady(certificateReady)
	a.workerReady(clientSetupReady)
	tt.Frame()
	if a.certificate.checking || !a.clientUI.androidLoaded || a.readyWorkers.Load() != 0 {
		t.Fatal("coalescing lost a queued result")
	}
}

func requestLibraryWindow(t testing.TB, size int) (*app, *ui.Tester) {
	t.Helper()
	a := workspaceApp()
	a.globals = map[string]string{"baseUrl": "https://example.test"}
	a.requests[0].URL = "{{baseUrl}}/projects"
	for i := 1; i < size; i++ {
		r := a.requests[0]
		r.Name = "Request " + strconv.Itoa(i)
		a.requests = append(a.requests, r)
	}
	a.addDocument(a.requests[0], a.requests[0].key())
	a.composeTab = composeTabHeaders
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	step(tt)
	return a, tt
}

func TestDocumentAndInspectorSubscriptionLifetime(t *testing.T) {
	a, tt := requestLibraryWindow(t, 1)
	step(tt)
	original := a.requestDocument
	fields, windows := len(a.updates.fields), len(windowUpdates)
	for i := range 100 {
		a.addDocument(savedRequest{Name: "temp", Method: "GET", URL: "https://example.test"}, "")
		step(tt)
		a.closeDocument(a.requestDocument)
		step(tt)
		tt.Frame()
		if a.requestDocument != original || len(a.documents) != 1 || len(a.tabDocuments) != 1 || len(a.updates.fields) != fields || len(windowUpdates) != windows {
			t.Fatalf("close %d: documents=%d tabs=%d fields=%d (want %d) windows=%d", i+1, len(a.documents), len(a.tabDocuments), len(a.updates.fields), fields, len(windowUpdates))
		}
	}
	inspector := newTester(t, a.inspectorWindowView, 800, 600)
	inspector.Frame()
	if windowUpdates[testWindows[inspector]] != &a.updates || len(a.updates.fields) <= fields {
		t.Fatal("detached inspector did not subscribe to the workspace")
	}
	inspector.Close()
	if len(windowUpdates) != windows || len(a.updates.fields) != fields || a.inspectorInWindow {
		t.Fatal("detached inspector left subscriptions behind")
	}
}

func TestURLInputUpdatesCommandsWithoutWorkspaceRefresh(t *testing.T) {
	a := workspaceApp()
	a.menu()
	a.openCompose()
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if err := tt.Click(locales.Url()); err != nil {
		t.Fatal(err)
	}
	step(tt)
	a.updates.trace = &updateTrace{}
	for _, host := range []bool{false, true, false} {
		url := "https://"
		if host {
			url += "example.test"
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(url)
		tt.Frame()
		for _, id := range []string{"request.send", "request.send-download"} {
			if item := a.workbench.menuItems[id]; item == nil || item.IsEnabled() != host {
				t.Fatalf("%s did not follow host availability %t", id, host)
			}
		}
		if tt.HasText(locales.StartFrom()) == host || !tt.Focused(locales.Url()) || a.updates.trace.menuScans != 0 || a.updates.trace.scans != 0 {
			t.Fatalf("URL edit lost focus, left stale templates or scanned: %+v", a.updates.trace)
		}
	}
}

func TestParameterSaveBeforeNextFrame(t *testing.T) {
	a := libraryApp(t)
	a.addDocument(savedRequest{Name: "Search", Method: "GET", URL: "https://example.test/?q=old#top"}, "")
	a.composeTab = composeTabParams
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if err := tt.Click(locales.ValueOfRow(locales.Parameter(), 1)); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("new")
	if !a.saveDocument(a.requestDocument) || a.dirty() {
		t.Fatal("saving the current edit did not establish a new baseline")
	}
	rows, _, _, err := loadLibrary(a.library.root)
	if err != nil || len(rows) != 1 || rows[0].URL != "https://example.test/?q=new#top" {
		t.Fatalf("saved parameter did not match the input: %v", err)
	}
}

func TestParameterEditBudget(t *testing.T) {
	a := workspaceApp()
	a.menu()
	r := a.requests[0]
	r.URL = "https://example.test/?q=1"
	a.addDocument(r, r.key())
	a.composeTab = composeTabParams
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	tt.Frame()
	label := locales.ValueOfRow(locales.Parameter(), 1)
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	step(tt) // settle the native menu's focus and text accelerator ownership
	if !a.workbench.menuItems["request.close-saved"].IsEnabled() {
		t.Fatal("clean request not eligible for Close Saved")
	}
	for _, phase := range []string{"first", "continued"} {
		before, mark, url := tt.Stats(), len(tt.Remakes()), a.composeURL
		trace := &updateTrace{}
		a.updates.trace = trace
		tt.Type("x")
		tt.Frame()
		tt.Frame()
		a.updates.trace = nil
		after := tt.Stats()
		t.Logf("%s: %+v bindings=%d made=%d painted=%d", phase, *trace, after.Bindings-before.Bindings, after.Made-before.Made, after.Painted-before.Painted)
		if a.composeURL == url || !tt.Focused(label) || !a.dirtyRequests.PeekHas(r.key()) {
			t.Fatal("parameter edit lost its URL, focus or unsaved marker")
		}
		if trace.scans != 0 || trace.syncs != 0 || trace.menuScans != 0 || a.workbench.menuItems["request.close-saved"].IsEnabled() {
			t.Fatal("parameter edit exceeded workspace budget")
		}
		for _, remake := range tt.Remakes()[mark:] {
			if remake.Remade() {
				t.Errorf("%s remade %d nodes (%s)", remake.At, remake.Made, remake.Cause)
			}
		}
	}
}

func TestRequestLibraryUpdateBudget(t *testing.T) {
	single, _ := requestLibraryWindow(t, 1)
	baseline := len(single.updates.fields)
	for _, size := range []int{100, 1000} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			a, tt := requestLibraryWindow(t, size)
			if len(a.updates.fields) != baseline {
				t.Fatalf("saved rows added workspace subscriptions: %d vs %d", len(a.updates.fields), baseline)
			}
			before := tt.Stats()
			allocs := testing.AllocsPerRun(5, func() { step(tt) })
			if made := tt.Stats().Made - before.Made; made != 0 || allocs > 1000 {
				t.Fatalf("empty publication remounted %d nodes, %.0f allocations per step", made, allocs)
			}
		})
	}
}

func BenchmarkRequestLibraryUpdate(b *testing.B) {
	for _, size := range []int{1, 100, 1000} {
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			_, tt := requestLibraryWindow(b, size)
			b.ReportAllocs()
			for b.Loop() {
				step(tt)
			}
		})
	}
}

func TestRequestEditSkipsDialogAndSiblingUpdates(t *testing.T) {
	a := workspaceApp()
	a.addDocument(savedRequest{Name: "Other", Method: "POST", URL: "https://example.test", Body: strings.Repeat("x", 1<<20)}, "saved:other")
	other := a.requestDocument
	r := a.requests[0]
	r.Body, r.BodyMode = "original", "Raw"
	a.addDocument(r, r.key())
	d := a.requestDocument
	d.composeTab = composeTabBody
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	step(tt)
	otherProblems := a.problems.docKeys[problemResource(other)]
	trace := &updateTrace{}
	a.updates.trace = trace
	replaceDocument(d.bodyEditor.Buffer, "{{missing}}")
	tt.Frame()
	if !a.dirtyRequests.PeekHas(r.key()) || a.problemCount() != 1 || trace.scans != 0 || a.problems.docKeys[problemResource(other)] != otherProblems {
		t.Fatalf("edit: dirty=%v problems=%d scans=%d", d.dirty(), a.problemCount(), trace.scans)
	}
	if !d.bodyEditor.Buffer.Undo() {
		t.Fatal("edit was not undoable")
	}
	tt.Frame()
	if a.dirtyRequests.PeekHas(r.key()) || a.problemCount() != 0 || trace.scans != 0 {
		t.Fatal("undo did not settle only the edited document")
	}
	step(tt)
	if trace.syncs == 0 {
		t.Fatal("workspace commands stopped reaching dialog bindings")
	}
}

func TestModelRevBudget(t *testing.T) {
	// Upper bounds per action, not per tick: a single key can tick twice.
	for _, budget := range []struct {
		name                                   string
		ticks, bindings, made, painted, allocs int
	}{
		{"Idle", 0, 0, 0, 0, 16},
		{"Paint", 0, 0, 0, 1500, 128},
		{"Tick", 1, 30, 0, 150, 2000},
		{"Append", 2, 900, 1250, 1200, 17500},
		{"Select", 2, 300, 250, 400, 8000},
		{"Query", 1, 90, 100, 300, 8000},
	} {
		t.Run(budget.name, func(t *testing.T) {
			const rows = 1000
			a := benchApp(rows)
			a.flowLimit = rows
			tt := newTester(t, a.view, 1280, 800)
			switch budget.name {
			case "Select":
				tt.Key(ui.Cmd, ui.KeyF)
				tt.Key(0, ui.KeyEnter)
				tt.Key(0, ui.KeyHome)
			case "Query":
				tt.Key(ui.Cmd, ui.KeyF)
				tt.Type("items/")
			}
			tt.Advance(time.Second)

			next := rows + 1
			run := func() {
				for i := range 2 {
					switch budget.name {
					case "Idle":
						tt.Frame()
					case "Paint":
						// Same scale: MyGo marks paint dirty without resizing.
						tt.SetScale(1)
					case "Tick":
						step(tt)
					case "Append":
						a.pending = newFlows(next, 10)
						next += 10
						step(tt)
						if len(a.flows) != rows || a.flows[rows-1].id != next-1 {
							t.Fatal("batch did not reach the rolling capture")
						}
					case "Select":
						tt.Key(0, [2]ui.Key{ui.KeyDown, ui.KeyUp}[i])
						if a.picked != 1-i {
							t.Fatalf("picked row %d, want %d", a.picked, 1-i)
						}
					case "Query":
						if i == 0 {
							tt.Type("9")
						} else {
							tt.Key(0, ui.KeyBackspace)
						}
						if want := [2]int{111, rows}[i]; len(a.visible) != want {
							t.Fatalf("got %d matches, want %d", len(a.visible), want)
						}
					default:
						t.Fatalf("unknown action %q", budget.name)
					}
				}
			}
			run() // Settle the first change before counting steady-state work.
			const pairs = 10
			before, rev := tt.Stats(), a.builds
			// Stats include AllocsPerRun's extra warm-up pair; allocations don't.
			allocs := testing.AllocsPerRun(pairs-1, run) / 2
			after := tt.Stats()
			const actions = 2 * pairs
			ticks := int(a.builds - rev)
			bindings := after.Bindings - before.Bindings
			made := after.Made - before.Made
			painted := after.Painted - before.Painted
			frames := after.Frames - before.Frames
			t.Logf("per action: ticks=%.2f bindings=%.2f made=%.2f painted=%.2f frames=%.2f allocs=%.1f",
				float64(ticks)/actions, float64(bindings)/actions, float64(made)/actions, float64(painted)/actions, float64(frames)/actions, allocs)
			if ticks > actions*budget.ticks || bindings > actions*budget.bindings || made > actions*budget.made ||
				painted > actions*budget.painted || allocs > float64(budget.allocs) {
				t.Errorf("exceeded per-action budget: %+v", budget)
			}
			if budget.name == "Idle" && frames != 0 {
				t.Error("idle window still laid out or painted frames")
			}
			if budget.name == "Paint" && (frames != actions || painted == 0) {
				t.Error("SetScale no longer forces a repaint each frame")
			}
			if budget.name == "Tick" && ticks != actions {
				t.Error("step did not publish once per action")
			}
		})
	}
}
