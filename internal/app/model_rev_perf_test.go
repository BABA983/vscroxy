package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestModelRevBudget(t *testing.T) {
	// Upper bounds per action, not per tick: a single key can tick twice.
	// See docs/engineering/performance.md for the measured baseline.
	for _, budget := range []struct {
		name                                   string
		ticks, bindings, made, painted, allocs int
	}{
		{"Idle", 0, 0, 0, 0, 16},
		{"Paint", 0, 0, 0, 1500, 128},
		{"Tick", 1, 500, 400, 1000, 7500},
		{"Append", 2, 1550, 1250, 1200, 17500},
		{"Select", 2, 1150, 1000, 1100, 16000},
		{"Query", 1, 520, 420, 1050, 12000},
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
			before, rev := tt.Stats(), modelRev.Peek()
			// Stats include AllocsPerRun's extra warm-up pair; allocations don't.
			allocs := testing.AllocsPerRun(pairs-1, run) / 2
			after := tt.Stats()
			const actions = 2 * pairs
			ticks := int(modelRev.Peek() - rev)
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
				t.Error("step did not advance modelRev once per action")
			}
		})
	}
}
