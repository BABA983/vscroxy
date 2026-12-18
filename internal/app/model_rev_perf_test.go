package app

import (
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
