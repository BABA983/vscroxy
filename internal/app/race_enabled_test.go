//go:build mygo_noinspector && race

package app

// raceEnabled says the test binary is race-instrumented. Heap snapshots of a
// 10,000-row capture take minutes of GC under the detector, so the tests that
// sample them skip there; their behavior runs without -race.
const raceEnabled = true
