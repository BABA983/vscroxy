package lifecycle

import (
	"maps"
	"testing"

	"github.com/baba983/vscroxy/internal/leakcheck"
)

func TestMain(m *testing.M) { leakcheck.Run(m) }

// Keep the probes outside the ownership tree: an empty store cannot tell
// whether a detached resource was adopted or forgotten.
type disposalChecks map[string]*disposeCounter

func (checks disposalChecks) unexpectedCounts() map[string]int32 {
	counts := make(map[string]int32)
	for name, probe := range checks {
		if n := probe.calls(); n != 1 {
			counts[name] = n
		}
	}
	return counts
}

func TestDisposableOwnershipTransfer(t *testing.T) {
	for _, scenario := range []string{"adopted", "forgotten"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			checks := disposalChecks{"previous": {}, "current": {}, "detached": {}}
			t.Cleanup(func() {
				if got := checks.unexpectedCounts(); len(got) != 0 {
					t.Errorf("expected exactly one disposal per resource, exceptions: %v", got)
				}
			})

			owner := NewDisposableStore()
			var slot MutableDisposable
			owner.Add(&slot)
			slot.Set(checks["previous"])
			slot.Set(checks["current"])
			d := owner.Add(checks["detached"])
			owner.DeleteAndLeak(d)
			owner.Dispose()
			if scenario == "adopted" {
				next := NewDisposableStore()
				next.Add(d)
				next.Dispose()
			} else {
				if got := checks.unexpectedCounts(); !maps.Equal(got, map[string]int32{"detached": 0}) {
					t.Fatalf("unexpected disposal counts = %v, want only detached:0", got)
				}
				d.Dispose()
			}
		})
	}
}
