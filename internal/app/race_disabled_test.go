//go:build mygo_noinspector && !race

package app

// raceEnabled says the test binary is race-instrumented.
const raceEnabled = false
