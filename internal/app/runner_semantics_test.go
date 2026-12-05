package app

import (
	"errors"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
)

// A failed attempt has one reason, in the order Error, Checks failed, HTTP
// error. A pass has none, and a 500 with a failing check is still a check
// failure; an execution error wins over both.
func TestRunnerFailureReason(t *testing.T) {
	for _, tt := range []struct {
		name string
		got  request.Execution
		want runnerFailure
	}{
		{name: "pass", got: request.Execution{Response: &capture.Flow{Status: 200}}, want: runnerFailureNone},
		{name: "http", got: request.Execution{Response: &capture.Flow{Status: 500}}, want: runnerFailureHTTP},
		{
			name: "checks before HTTP",
			got: request.Execution{Response: &capture.Flow{Status: 500}, Tests: []request.TestResult{
				{Name: "passed", Pass: true}, {Name: "failed", Pass: false},
			}},
			want: runnerFailureChecks,
		},
		{
			name: "error before checks",
			got: request.Execution{Err: errors.New("transport"), Response: &capture.Flow{Status: 500}, Tests: []request.TestResult{
				{Name: "failed", Pass: false},
			}},
			want: runnerFailureError,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := classifyRunnerFailure(tt.got)
			if got != tt.want {
				t.Fatalf("classifyRunnerFailure() = %v, want %v", got, tt.want)
			}
			wantLabel := map[runnerFailure]string{
				runnerFailureNone:   "",
				runnerFailureError:  locales.RunnerFailureError(),
				runnerFailureChecks: locales.RunnerFailureChecks(),
				runnerFailureHTTP:   locales.RunnerFailureHTTP(),
			}[tt.want]
			if label := got.label(); label != wantLabel {
				t.Errorf("label() = %q, want %q", label, wantLabel)
			}
		})
	}
}

// Opening the Runner does not reset Stop on failure, either way: a fresh
// Runner starts off, and a choice the person made survives reopening.
func TestRunnerKeepsStopOnFailureChoice(t *testing.T) {
	a := workspaceApp()
	a.openRunner()
	if a.runner.stopOnFailure {
		t.Fatal("opening the Runner turned Stop on failure on")
	}
	a.runner.stopOnFailure = true
	a.runner.open = false
	a.openRunner()
	if !a.runner.stopOnFailure {
		t.Fatal("reopening the Runner reset the person's Stop on failure choice")
	}
	a.runner.stopOnFailure = false
	a.runner.open = false
	a.openRunner()
	if a.runner.stopOnFailure {
		t.Fatal("reopening the Runner turned Stop on failure back on")
	}
}
