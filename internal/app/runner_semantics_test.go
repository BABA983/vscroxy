package app

import (
	"errors"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/runner"
	"github.com/baba983/vscroxy/locales"
)

func TestRunnerStepsShareLibraryNotSendContext(t *testing.T) {
	for _, mode := range []string{"full", "failed-only"} {
		t.Run(mode, func(t *testing.T) {
			a := vaultApp(t, &fakeCredentials{keys: map[string][]byte{}})
			a.requests = []savedRequest{{Name: "first", Collection: "A"},
				{Name: "second", Collection: "B", Auth: request.Auth{Type: request.AuthInherit}, Headers: "X-Key: {{vault:key}}"}}
			a.folders = []request.Folder{{Path: "A", Variables: []request.Variable{{Name: "version", Initial: "before"}}},
				{Path: "B", Auth: request.Auth{Type: request.AuthOAuth2}}}
			a.certificates.RootCAs = []string{"root.pem"}
			plan := runPlan{requests: a.requests, inputs: runnerInputs{environment: "original"}}
			if mode == "failed-only" {
				plan.retryData = []map[string]string{{"id": "1"}, {"id": "2"}}
			}
			steps := a.runnerSteps(plan)
			first, second := steps[0].Context, steps[1].Context
			if first.Vault != nil || second.Vault == nil || !a.oauthTokens.loaded || second.Tokens != &a.tokens {
				t.Fatal("second step did not independently prepare vault and inherited OAuth")
			}
			first.Certificates.RootCAs[0] = "changed"
			if second.Certificates.RootCAs[0] != "root.pem" || a.certificates.RootCAs[0] != "root.pem" {
				t.Fatal("certificate settings were shared")
			}
			if second.Environment != "original" || mode == "failed-only" && second.Data["id"] != "2" {
				t.Fatal("lost run inputs")
			}
			// runResolver clones each folder's variables. Resolving the same
			// callee must return that very same clone, not merely equal values.
			a.folders[0].Variables[0].Initial = "after"
			var shared *request.Variable
			for _, step := range steps {
				callee, err := step.Context.Resolve("first")
				if err != nil {
					t.Fatal(err)
				}
				v := &callee.Folders[0].Variables[0]
				if v.Initial != "before" || shared != nil && v != shared {
					t.Fatal("steps did not resolve against one frozen library")
				}
				shared = v
			}
		})
	}
}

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

func TestRunnerFiltersKeepSelectionAndDetailsInSync(t *testing.T) {
	a := workspaceApp()
	snapshotRunner(a)
	a.requests = []savedRequest{{Name: "List", Method: "GET", Collection: "Workspace"}, {Name: "Create", Method: "POST", Collection: "Workspace"}}
	a.runner.load(a.requests)
	tt := newTester(t, a.view, 960, 640)
	setLocale(t, tt, "en-US")
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click(locales.RunnerSearchSteps())
	tt.Type("post")
	tt.Frame()
	click(locales.RunnerClearMatches())
	if !a.runner.steps[0].enabled || a.runner.steps[1].enabled || !tt.HasText(locales.RunnerPlan("1", "2", "2")) {
		t.Fatal("clearing matches changed hidden steps or left a stale plan")
	}
	click(locales.RunnerOnlyFailed())
	if a.runner.picked != 1 || !tt.HasText("Available") {
		t.Fatalf("failure detail missing: %v", tt.Texts())
	}
	click(locales.RunnerSearchResults())
	tt.Type("created")
	tt.Frame()
	if !tt.HasText(locales.NoMatches()) || tt.HasText("Available") {
		t.Fatal("empty results kept stale details")
	}
	click(locales.RunnerOnlyFailed())
	if a.runner.picked != 0 || !tt.HasText("Created") {
		t.Fatal("assertion search did not restore the matching result")
	}
}

func TestRunnerHistoryReplacesDetailAtSameIndex(t *testing.T) {
	a := workspaceApp()
	snapshotRunHistory(a)
	r := &a.runner
	previous := r.rows[0]
	previous.tests = []request.TestResult{{Name: "Previous check", Pass: true}}
	r.history[0].rows = []runnerRow{previous}
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if !tt.HasText("Created") {
		t.Fatal("missing initial result")
	}
	r.showRun(0)
	step(tt)
	if !tt.HasText("Previous check") || tt.HasText("Created") {
		t.Fatal("same request and summary retained another run's assertions")
	}
}

func TestRunReportTab(t *testing.T) {
	a := workspaceApp()
	snapshotRunHistory(a)
	r := &a.runner
	r.history[1].report = runner.Report{StartedAt: time.Now(), Completed: 3, Failed: 1, Skipped: 1, Results: []runner.Attempt{
		{Name: "Skipped", Iteration: 1, Skipped: true, DurationMillis: 900},
		{Name: "Create project", Iteration: 1, DurationMillis: 40, Tests: []runner.Assertion{{Pass: true}, {Pass: true, Skipped: true}}},
		{Name: "Check project", Iteration: 2, DurationMillis: 130, Failed: true, Status: 503},
	}}
	r.showRun(1)
	tt := newTester(t, a.view, mainWindowMinWidth, mainWindowMinHeight)
	setLocale(t, tt, "en-US")
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click(locales.RunReport())
	if r.open || a.page != pageRunReport || a.sidebarShown() || !tt.HasText("50.0%") || !tt.HasText("85 ms") || !tt.HasText(locales.ReportNoDetails()) {
		t.Fatalf("unexpected report: %v", tt.Texts())
	}
	click(locales.ReportSlowFirst())
	if !tt.HasText("Available") || !tt.HasText("3 / 3") {
		t.Fatal("slowest first should select the longest executed request, ignoring skipped rows")
	}
	click(locales.RunnerOnlyFailed())
	if !tt.HasText("Available") || !tt.HasText("1 / 3") || !tt.HasText("50.0%") {
		t.Fatal("filter lost run totals or mapped the wrong detail")
	}
	click(locales.RunnerSearchResults())
	tt.Type("missing")
	tt.Frame()
	if !tt.HasText(locales.NoMatches()) || tt.HasText("Available") {
		t.Fatal("empty report search retained stale details")
	}
	click(r.history[1].label)
	click(r.history[0].label)
	if !tt.HasText(locales.NoResultsYet()) || tt.HasText("50.0%") {
		t.Fatal("history picker changed its label without replacing the report")
	}
	click(locales.CollectionRunner())
	if !r.open || r.viewKey != "0" {
		t.Fatal("returning to runner changed the selected run")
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
