package app

import (
	"cmp"
	"context"
	"fmt"
	"github.com/baba983/vscroxy/internal/uikit"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/applog"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/runner"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
	"google.golang.org/grpc/codes"
)

// runSummary is one line for a run: its error, or status, size, time and checks.
func runSummary(r request.Execution) string {
	if r.Skipped {
		return locales.SkippedByItsPreRequest()
	}
	// The request still went out; say plainly that its scripts did not.
	if r.ScriptsSkipped {
		return locales.ScriptsSkippedRestrictedMode() + " · " + executionOutcome(r)
	}
	if r.Response == nil {
		if r.Err != nil {
			return executionErrorText(r.Err)
		}
		return locales.WebSocketReplies(len(r.Replies))
	}
	passed := 0
	for _, t := range r.Tests {
		if t.Pass {
			passed++
		}
	}
	// A gRPC call carries its result in grpc-status, not the HTTP status.
	if code := r.Response.ResponseHeader.Get("Grpc-Status"); code != "" {
		name := grpcCodeName(code)
		if r.Err != nil {
			return "gRPC " + name + " · " + executionErrorText(r.Err)
		}
		return locales.GrpcRunSummary(name, r.Response.Millis, passed, len(r.Tests))
	}
	if r.Err != nil {
		return executionErrorText(r.Err)
	}
	return locales.RunResponseSummary(r.Response.Status, humanBytes(r.Response.Bytes), r.Response.Millis, passed, len(r.Tests))
}

// runnerFailure is why a failed attempt failed. Exactly one reason applies,
// in the order Error, Checks failed, HTTP error.
type runnerFailure uint8

const (
	runnerFailureNone runnerFailure = iota
	runnerFailureError
	runnerFailureChecks
	runnerFailureHTTP
)

// classifyRunnerFailure names the first reason that applies. It does not
// change when an attempt failed; Execution.Failed keeps that rule.
func classifyRunnerFailure(got request.Execution) runnerFailure {
	switch {
	case !got.Failed():
		return runnerFailureNone
	case got.Err != nil:
		return runnerFailureError
	case slices.ContainsFunc(got.Tests, func(t request.TestResult) bool { return !t.Pass && !t.Skipped }):
		return runnerFailureChecks
	default:
		return runnerFailureHTTP
	}
}

func (f runnerFailure) label() string {
	switch f {
	case runnerFailureError:
		return locales.RunnerFailureError()
	case runnerFailureChecks:
		return locales.RunnerFailureChecks()
	case runnerFailureHTTP:
		return locales.RunnerFailureHTTP()
	}
	return ""
}

// runnerFailureBreakdown counts a run's failed rows by reason, in the same
// order as the labels, and lists only the reasons that occurred.
func runnerFailureBreakdown(rows []runnerRow) string {
	var counts [3]int
	for _, row := range rows {
		if row.failed && row.failure >= runnerFailureError && row.failure <= runnerFailureHTTP {
			counts[row.failure-runnerFailureError]++
		}
	}
	var parts []string
	for i, count := range counts {
		if count > 0 {
			reason := runnerFailure(i + int(runnerFailureError))
			parts = append(parts, locales.RunnerFailureBreakdown(reason.label(), count))
		}
	}
	return strings.Join(parts, " · ")
}

// grpcCodeName names a grpc-status value, or keeps the text when it is not a
// known code.
func grpcCodeName(text string) string {
	code, err := strconv.Atoi(text)
	if err != nil {
		return text
	}
	return codes.Code(code).String()
}

type runnerStep struct {
	request savedRequest
	enabled bool
}
type runnerRow struct {
	name      string
	iteration int
	summary   string
	failed    bool
	failure   runnerFailure
	tests     []request.TestResult
	console   []request.ConsoleMessage
	recordID  int
	// requestKey and dataRow are what a failed-only rerun repeats: the saved
	// request and the exact data row this attempt used.
	requestKey string
	dataRow    map[string]string
}
type runnerEvent struct {
	row          runnerRow
	before, vars map[string]string
	writes       []request.Write
	record       experimentRecord
	request      request.Request
	attempt      runner.Result
}

// runnerInputs are the variables, environment and data rows a run started
// with. Scripts change variables as they go, so a failed-only rerun must use
// the snapshot, not whatever those scopes hold afterwards.
type runnerInputs struct {
	environment string
	vars        map[string]string
	initial     map[string]string
	data        []map[string]string
}

func cloneRunnerInputs(in runnerInputs) runnerInputs {
	return runnerInputs{environment: in.environment, vars: maps.Clone(in.vars), initial: maps.Clone(in.initial), data: slices.Clone(in.data)}
}

// runPlan is the work of one run, shared by a full run and a failed-only
// rerun. Data is passed to the engine only when it chooses the rows itself;
// a rerun puts its row in each step's context instead.
type runPlan struct {
	requests                []savedRequest
	steps                   []runner.Step
	inputs                  runnerInputs
	data                    []map[string]string
	iterations, delayMillis int
	stopOnFailure           bool
}

// pastRun is a finished run kept for the session: its rows, its report for
// export, and a one-line label for the picker.
type pastRun struct {
	label  string
	rows   []runnerRow
	report runner.Report
	inputs runnerInputs
}

// maxPastRuns bounds the session's history; each run keeps its full report.
const maxPastRuns = 10

// runOutcome is written by the run goroutine before it closes events, so
// drainRunner can read it once the channel is closed.
type runOutcome struct {
	summary runner.Summary
	err     error
}

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
type collectionRunner struct {
	open, running, cancelled                    bool
	collection, iterations, environment, status string
	// delay is the wait between requests in milliseconds. discardVars drops
	// the run's variable writes instead of saving them to the environment,
	// globals and collection.
	delay                       string
	discardVars                 bool
	steps                       []runnerStep
	rows                        []runnerRow
	picked, completed, failures int
	results                     ui.ListState
	stopOnFailure               bool
	// report is the shown run's attempts; history holds finished runs, and
	// viewKey is the index of the shown one, as a picker key.
	report  runner.Report
	history []pastRun
	// shown are the inputs of the run whose rows the picker displays, so a
	// rerun recovers the data row and starting variables of that run.
	shown   runnerInputs
	viewKey string
	outcome *runOutcome
	// data are the data file's rows, one per iteration; dataName names it.
	data                  []map[string]string
	dataName, dataProblem string
	cancel                context.CancelFunc
	events                chan runnerEvent
}

func (a *app) openRunner() {
	r := &a.runner
	r.open = true
	if r.running {
		return
	}
	// A saved request picks the collection it belongs to. A draft has no
	// collection of its own, and no open request says nothing, so the Runner
	// keeps the last collection chosen.
	if a.requestDocument != nil && a.composeCollection != "" {
		r.collection = a.composeCollection
	}
	r.prepare(a.requests)
}

// openRunnerFor opens the Runner on path, the collection or folder a row's
// Run… names.
func (a *app) openRunnerFor(path string) {
	r := &a.runner
	r.open = true
	if r.running {
		return
	}
	r.collection = path
	r.prepare(a.requests)
}

// prepare seeds the Run form and lists the requests under the chosen
// collection.
func (r *collectionRunner) prepare(requests []savedRequest) {
	r.iterations = cmp.Or(r.iterations, "1")
	r.delay = cmp.Or(r.delay, "0")
	r.load(requests)
}

func (r *collectionRunner) load(requests []savedRequest) {
	r.steps = nil
	for _, req := range requests {
		if req.Collection == r.collection || r.collection != "" && strings.HasPrefix(req.Collection, r.collection+"/") {
			req.Form = slices.Clone(req.Form)
			// A document only its interactive client opens starts
			// unchecked, so running a mixed collection does not fail on it.
			r.steps = append(r.steps, runnerStep{request: req, enabled: req.Runnable()})
		}
	}
	slices.SortStableFunc(r.steps, func(a, b runnerStep) int { return strings.Compare(a.request.Collection, b.request.Collection) })
}

func (a *app) startRunner() {
	r := &a.runner
	if r.running || a.loadRunner.running || a.remoteRunActive() {
		return
	}
	n, err := strconv.Atoi(r.iterations)
	if err != nil || n < 1 || n > 1000 {
		r.status = locales.IterationsRange()
		return
	}
	delay, err := strconv.Atoi(cmp.Or(r.delay, "0"))
	if err != nil || delay < 0 || delay > 3600000 {
		r.status = locales.RunnerDelayRange()
		return
	}
	if a.srv == nil || !a.srv.Running() {
		r.status = locales.StartLocalProxyFirst()
		return
	}
	var requests []savedRequest
	var steps []runner.Step
	for _, step := range r.steps {
		if step.enabled {
			requests = append(requests, step.request)
			steps = append(steps, runner.Step{Request: step.request.Request, Context: a.sendContext(step.request.Request)})
		}
	}
	if len(requests) == 0 {
		r.status = locales.ChooseSavedRequest()
		return
	}
	a.startRun(runPlan{requests: requests, steps: steps,
		inputs: runnerInputs{environment: a.activeEnv, vars: a.activeVars(),
			initial: maps.Clone(a.activeEnvironment().Vars), data: r.data},
		data: r.data, iterations: n, delayMillis: delay, stopOnFailure: r.stopOnFailure})
}

// rerunFailedRequests repeats each failed (request, iteration) pair of the
// shown run. Each retry carries that iteration's data row and the run's
// starting variables, and runs in isolation: earlier requests are not sent.
func (a *app) rerunFailedRequests() {
	r := &a.runner
	if r.running || a.loadRunner.running || a.remoteRunActive() {
		return
	}
	if a.srv == nil || !a.srv.Running() {
		r.status = locales.StartLocalProxyFirst()
		return
	}
	plan := runPlan{inputs: cloneRunnerInputs(r.shown), iterations: 1}
	for _, row := range r.rows {
		if !row.failed || row.requestKey == "" {
			continue
		}
		step := slices.IndexFunc(r.steps, func(s runnerStep) bool { return s.request.key() == row.requestKey })
		if step < 0 {
			continue
		}
		req := r.steps[step].request
		in := a.sendContext(req.Request)
		in.Environment, in.EnvironmentInitial = plan.inputs.environment, maps.Clone(plan.inputs.initial)
		if row.dataRow != nil {
			in.Data = maps.Clone(row.dataRow)
		} else if row.iteration >= 1 && row.iteration <= len(plan.inputs.data) {
			in.Data = maps.Clone(plan.inputs.data[row.iteration-1])
		}
		plan.requests = append(plan.requests, req)
		plan.steps = append(plan.steps, runner.Step{Request: req.Request, Context: in})
	}
	if len(plan.requests) == 0 {
		r.status = locales.ChooseSavedRequest()
		return
	}
	a.startRun(plan)
}

// startRun owns the shared lifecycle of a full run and a failed-only rerun.
// plan.requests[index] and plan.steps[index] always describe the same send.
func (a *app) startRun(plan runPlan) {
	r := &a.runner
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel, r.running, r.cancelled = cancel, true, false
	r.rows, r.completed, r.failures, r.picked = nil, 0, 0, 0
	r.report = runner.Report{Version: 1, StartedAt: time.Now().UTC()}
	r.viewKey = strconv.Itoa(len(r.history))
	r.shown = cloneRunnerInputs(plan.inputs)
	outcome := &runOutcome{}
	r.outcome = outcome
	r.environment, r.status = plan.inputs.environment, locales.RunningStatus()
	events := make(chan runnerEvent, 16)
	r.events = events
	for i := range plan.steps {
		plan.steps[i].Context.Environment = plan.inputs.environment
		plan.steps[i].Context.EnvironmentInitial = maps.Clone(plan.inputs.initial)
	}
	vars, srv, env := maps.Clone(plan.inputs.vars), a.srv, plan.inputs.environment
	jar := a.requestCookies()
	release := a.sleep.holdRun()
	applog.For("runner").Debug("collection run started", "requests", len(plan.steps), "iterations", plan.iterations)
	go guarded(func() {
		defer close(events)
		defer cancel()
		defer a.invalidate()
		defer release()
		opts := runner.Options{Iterations: plan.iterations, Delay: time.Duration(plan.delayMillis) * time.Millisecond,
			StopOnFailure: plan.stopOnFailure, Data: plan.data, Vars: vars, Cookies: jar}
		outcome.summary, outcome.err = runner.Run(ctx, srv, plan.steps, opts, func(result runner.Result) error {
			req, got := plan.requests[result.Index], result.Execution
			record := snapshotExperiment(0, req, env, got)
			record.RunKey = result.RunKey
			dataRow := maps.Clone(plan.steps[result.Index].Context.Data)
			if result.Iteration >= 1 && result.Iteration <= len(plan.data) {
				dataRow = maps.Clone(plan.data[result.Iteration-1])
			}
			event := runnerEvent{row: runnerRow{name: req.Name, iteration: result.Iteration, summary: runSummary(got), failed: got.Failed(), failure: classifyRunnerFailure(got), tests: got.Tests, console: result.Console, requestKey: req.key(), dataRow: dataRow}, before: result.Before, vars: maps.Clone(got.Vars), writes: got.Writes, record: record, request: req.Request, attempt: result}
			select {
			case events <- event:
			default:
				// Prefer retaining an already completed/cancelled attempt. Only
				// abandon delivery on cancellation if the UI is not draining.
				select {
				case events <- event:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			a.invalidate()
			return nil
		})
	})
}

// runnableCollections are the paths a run can start from: every collection
// and folder that holds requests, directly or below it.
func runnableCollections(requests []savedRequest) []string {
	seen := map[string]bool{}
	for _, r := range requests {
		path := ""
		for part := range strings.SplitSeq(r.Collection, "/") {
			path = strings.TrimPrefix(path+"/"+part, "/")
			seen[path] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// chooseRunnerData reads a data file the user picks; its rows set the
// iteration count.
func (a *app) chooseRunnerData() {
	go guarded(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: locales.RunnerDataFile(),
			Filters: []mygo.FileFilter{{Name: locales.CsvOrJSON(), Extensions: []string{"csv", "json"}}}})
		if err != nil || len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		var rows []map[string]string
		if err == nil {
			rows, err = request.ReadIterationData(paths[0], data)
		}
		a.win.Update(func() { a.runner.useData(filepath.Base(paths[0]), rows, err) })
	})
}

func (r *collectionRunner) useData(name string, rows []map[string]string, err error) {
	if err != nil {
		r.dataProblem = name + ": " + err.Error()
		return
	}
	r.data, r.dataName, r.dataProblem = rows, name, ""
	r.iterations = strconv.Itoa(len(rows))
}

func (a *app) drainRunner() {
	r := &a.runner
	for r.events != nil {
		select {
		case event, ok := <-r.events:
			if !ok {
				r.events, r.cancel, r.running = nil, nil, false
				r.status = locales.FinishedStatus()
				if r.cancelled {
					r.status = locales.CancelledStatus()
				}
				a.finishRunner()
				return
			}
			r.completed++
			for _, f := range a.flows {
				if f.live {
					event.record.keepWire(f)
				}
			}
			if err := a.experiments.log.retain(event.record, a.experimentLimits()); err != nil {
				a.experiments.problem = locales.RunnerRecordNotRetainedWith(err.Error())
			} else {
				event.row.recordID = a.experiments.log.NextID
				a.experiments.persist()
			}
			if event.row.failed {
				r.failures++
			}
			r.report.Append(event.request, event.attempt, false)
			r.rows = append(r.rows, event.row)
			if len(r.rows) > 1000 {
				r.rows = slices.Delete(r.rows, 0, 1)
				r.picked = max(0, r.picked-1)
			}
			if !r.discardVars {
				if !maps.Equal(event.before, event.vars) {
					a.applyVars(r.environment, event.before, event.vars, event.writes...)
				}
				a.applyWrites(event.writes)
			}
		default:
			return
		}
	}
}

// finishRunner keeps the finished run in the session history and shows it.
func (a *app) finishRunner() {
	r := &a.runner
	r.report.Finish(r.outcome.summary, r.outcome.err, time.Since(r.report.StartedAt))
	applog.For("runner").Debug("collection run finished", "completed", r.report.Completed, "failed", r.report.Failed)
	if a.attention != nil {
		failed := r.outcome.err != nil || r.report.Failed > 0
		a.attention.play(runAttention(failed, r.report.Completed, r.report.Failed))
	}
	label := fmt.Sprintf("%s · %s · %s · %d completed · %d failed", r.report.StartedAt.Local().Format("15:04:05"), cmp.Or(r.collection, "/"), r.status, r.report.Completed, r.report.Failed)
	r.history = append(r.history, pastRun{label: label, rows: r.rows, report: r.report, inputs: cloneRunnerInputs(r.shown)})
	r.history = r.history[max(0, len(r.history)-maxPastRuns):]
	r.showRun(len(r.history) - 1)
}

// showRun makes history entry i the run whose rows and report are shown.
func (r *collectionRunner) showRun(i int) {
	past := r.history[i]
	r.rows, r.report = past.rows, past.report
	r.completed, r.failures = past.report.Completed, past.report.Failed
	r.shown = cloneRunnerInputs(past.inputs)
	r.viewKey = strconv.Itoa(i)
}

// runLabel names a picker key: a history entry, or the live run after the last.
func (r *collectionRunner) runLabel(key string) string {
	i, _ := strconv.Atoi(key)
	if i >= len(r.history) {
		return locales.RunningCollection()
	}
	return r.history[i].label
}

// exportRunReport saves the shown run as a JSON or JUnit report. Assertion
// names and error text stay out, as with the CLI's default.
func (a *app) exportRunReport(junit bool) {
	report := a.runner.report
	title, ext, encode := locales.ExportRunJSON(), "json", report.JSON
	if junit {
		title, ext, encode = locales.ExportRunJUnit(), "xml", report.JUnit
	}
	go guarded(func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: title, DefaultPath: "run." + ext, Filters: []mygo.FileFilter{{Name: ext, Extensions: []string{ext}}}})
		if err != nil || path == "" {
			if err != nil {
				a.fail(title, err)
			}
			return
		}
		data, err := encode()
		if err == nil {
			err = store.WriteFile(path, data)
		}
		if err != nil {
			a.fail(title, err)
			return
		}
		a.done(locales.ExportedTo(path))
	})
}

func (a *app) runnerModal(t *ui.Theme) {
	c := ui.Current()
	r := &a.runner
	if r.running {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(100 * time.Millisecond)
	}
	if !r.open {
		return
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width, height := c.Size()
	uikit.Modal(&r.open, locales.CollectionRunner(), func() {
		// TODO(mygo 1.0): .Width(min(840, width-80)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Height(min(560, height-100)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Width(min(840, width-80)), style.Height(min(560, height-100)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.DialogTitle(locales.CollectionRunner())
			uikit.Meta(locales.RunsSavedRequestsInOrder())
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Start)).Children(func() {
				uikit.FormRow(locales.RunnerCollection(), "", "", func() {
					names := runnableCollections(a.requests)
					if len(names) == 0 {
						names = []string{""}
					}
					if uikit.Select(&r.collection, names).Label(locales.RunnerCollection()).FillWidth().Disabled(r.running).Changed() {
						r.load(a.requests)
					}
				}).Grow(1)
				uikit.FormRow(locales.Iterations(), "", "", func() {
					uikit.Input(&r.iterations).FillWidth().Disabled(r.running)
				}).Width(uikit.WidthNarrow)
				uikit.FormRow(locales.DelayMs(), "", "", func() {
					uikit.Tip(uikit.Input(&r.delay).FillWidth().Disabled(r.running), locales.RunnerDelay())
				}).Width(uikit.WidthNarrow)
			})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
				uikit.Checkbox(&r.stopOnFailure, locales.StopOnFailure()).Disabled(r.running)
				keep := !r.discardVars
				uikit.Checkbox(&keep, locales.KeepVariableValues()).Disabled(r.running)
				r.discardVars = !keep
			})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				text, color := locales.NoDataFile(), t.TextMuted
				switch {
				case r.dataProblem != "":
					text, color = r.dataProblem, t.Danger
				case len(r.data) > 0:
					text, color = locales.DataRunSummary(r.dataName, len(r.data), strings.Join(request.DataColumns(r.data), ", ")), t.Text
				}
				uikit.Tip(uikit.Caption(text).TextColor(color).Grow(1).MinWidth(0).SingleLine(), text)
				if len(r.data) > 0 && uikit.SecondaryButton(locales.Remove()).Label(locales.RemoveDataFile()).Disabled(r.running).Clicked() {
					r.data, r.dataName, r.iterations = nil, "", "1"
				}
				if uikit.Tip(uikit.SecondaryButton(locales.DataFile()), locales.CsvWithAHeaderRow()).Disabled(r.running).Clicked() {
					a.chooseRunnerData()
				}
			})
			// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Grow(1), style.MinHeight(0), style.BorderWidth(1), style.BorderColor(t.Border), style.Radius(uikit.RadiusControl), style.Align(style.Stretch)).Children(func() {
				ui.Column().Style(style.Width(300)).Children(func() {
					// The header row centres its label: a text given the height
					// alone sits at the top of it.
					// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Width(style.Fill), style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceM)), style.Align(style.Center), style.BorderWidth(0), style.BorderWidth(0, 0, 1, 0), style.BorderColor(t.Border)).Children(func() {
						uikit.Label(locales.ExecutionOrder())
					})
					move, delta := -1, 0
					ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
						if len(r.steps) == 0 {
							uikit.EmptyState(locales.NoSavedRequests(), locales.ChooseACollectionWithSaved(), func() {
								if uikit.SecondaryButton(locales.OpenPlayground()).Clicked() {
									a.openPlayground()
								}
							})
						}
						// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						for i := range r.steps {
							step := &r.steps[i]
							// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Row().Key(i).Style(style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center), style.BorderWidth(0), style.BorderWidth(0, 0, 1, 0), style.BorderColor(t.Border)).Children(func() {
								uikit.Checkbox(&step.enabled, step.request.Name).Label(locales.RunRequest(i + 1)).Grow(1).Disabled(r.running)
								if uikit.RowIconButton(locales.MoveRequestUp(i+1), locales.MoveRequestUp(i+1), lucide.ArrowUp()).Disabled(r.running || i == 0).Clicked() {
									move, delta = i, -1
								}
								if uikit.RowIconButton(locales.MoveRequestDown(i+1), locales.MoveRequestDown(i+1), lucide.ArrowDown()).Disabled(r.running || i == len(r.steps)-1).Clicked() {
									move, delta = i, 1
								}
							})
						}
					})
					if move >= 0 {
						r.steps[move], r.steps[move+delta] = r.steps[move+delta], r.steps[move]
					}
				})
				ui.Divider()
				ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Width(style.Fill), style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceM)), style.Align(style.Center), style.BorderWidth(0), style.BorderWidth(0, 0, 1, 0), style.BorderColor(t.Border)).Children(func() {
						label := uikit.Label(locales.RunnerResults(r.completed, r.failures)).FontFeatures("tnum")
						if tip := runnerFailureBreakdown(r.rows); tip != "" {
							uikit.Tip(label, tip)
						}
					})
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if r.running {
						// A run cannot be switched while it runs, so its name is
						// status, not a picker that reads as a control.
						// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Row().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
							uikit.Spinner(locales.RunningCollection())
							uikit.Body(locales.RunningCollection()).TextColor(t.TextMuted)
						})
					} else if len(r.history) > 0 {
						keys := make([]string, 0, len(r.history))
						for i := range r.history {
							keys = append(keys, strconv.Itoa(i))
						}
						if uikit.SelectLabels(&r.viewKey, keys, r.runLabel).Label(locales.PastRuns()).FillWidth().Changed() {
							if i, err := strconv.Atoi(r.viewKey); err == nil && i < len(r.history) {
								r.showRun(i)
								r.picked = 0
							}
						}
					}
					r.results.Selected = &r.picked
					uikit.DataList(&r.results, len(r.rows), func(item ui.ListRow) {
						c := item.Context
						row := r.rows[item.Index]
						color := t.Success
						if row.failed {
							color = t.Danger
						}
						// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						uikit.Tip(c, ui.Row(c).Style(style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.BorderWidth(0), style.BorderWidth(0, 0, 1, 0), style.BorderColor(t.Border)), row.summary).Children(func() {
							uikit.Body(c, locales.IterationName(row.iteration, row.name)).FontFeatures("tnum").Grow(1).MinWidth(0).SingleLine()
							summary := uikit.Caption(c, row.summary).FontFeatures("tnum").SingleLine().MaxWidth(uikit.WidthWide)
							summary.TextColor(color)
							if row.failed && row.failure.label() != "" {
								uikit.Caption(c, row.failure.label()).TextColor(t.Danger).SingleLine().Shrink(0)
							}
						})
					}).Grow(1).Label(locales.RunnerResults(r.completed, r.failures)).Children(func() {
						if len(r.rows) == 0 {
							if r.running {
								uikit.EmptyState(locales.RunningCollection(), locales.CompletedRequestsWillAppearHere(), nil)
							} else {
								uikit.EmptyState(locales.NoResultsYet(), locales.RunTheSelectedRequestsTo(), nil)
							}
						}
					})
					ui.Divider()
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if r.picked >= 0 && r.picked < len(r.rows) {
						row := r.rows[r.picked]
						color := t.Success
						if row.failed {
							color = t.Danger
						}
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
						ui.Row().Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceM), 0).Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
							uikit.Label(locales.IterationName(row.iteration, row.name)).FontFeatures("tnum").Grow(1).SingleLine()
							if uikit.SecondaryButton(locales.InspectRetainedRun()).Disabled(row.recordID == 0).Clicked() {
								a.experiments.scope, a.experiments.draftKey = nil, ""
								a.experiments.pick(row.recordID)
								a.experiments.open, r.open = true, false
							}
						})
						detail := row.summary
						if row.failed && row.failure.label() != "" {
							detail += " · " + row.failure.label()
						}
						uikit.Meta(detail).TextColor(color).Padding(0, t.Space(uikit.SpaceM)).SingleLine()
						// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.ScrollView().Style(style.MaxHeight(150), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
							for _, test := range row.tests {
								testResultRow(test, a.openTestDiff)
							}
							for _, entry := range row.console {
								uikit.Body(entry.Phase + " · " + entry.Kind + " · " + entry.Text).Selectable()
							}
						})
					}
					// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.Padding(t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
						disabled := r.running || r.report.StartedAt.IsZero()
						if uikit.SecondaryButton(locales.ExportRunJSON()).Disabled(disabled).Clicked() {
							a.exportRunReport(false)
						}
						if uikit.SecondaryButton(locales.ExportRunJUnit()).Disabled(disabled).Clicked() {
							a.exportRunReport(true)
						}
					})
				})
			})
			status := r.status
			if status == "" {
				selected := 0
				for _, step := range r.steps {
					if step.enabled {
						selected++
					}
				}
				status = locales.RequestsSelected(selected)
			}
			uikit.Tip(uikit.Meta(status), locales.RunResultsLimitTip())
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Justify(style.End)).Children(func() {
				uikit.SecondaryButton(locales.LoadTest()).Disabled(r.running || a.remoteRunActive()).OnClick(a.openLoadRunner)
				if !r.running {
					hasFailed := slices.ContainsFunc(r.rows, func(row runnerRow) bool { return row.failed })
					if uikit.Tip(uikit.SecondaryButton(locales.RerunFailed()).Disabled(!hasFailed || a.loadRunner.running || a.remoteRunActive()), locales.RerunFailedRunnerTip()).Clicked() {
						a.rerunFailedRequests()
					}
				}
				if uikit.SecondaryButton(locales.Close()).Clicked() {
					r.open = false
				}
				if r.running {
					if uikit.PrimaryButton(locales.CancelRun()).Clicked() {
						r.cancelled = true
						r.cancel()
						r.status = locales.StoppingStatus()
					}
					return
				}
				if uikit.PrimaryButton(locales.RunCollection()).Disabled(a.loadRunner.running || a.remoteRunActive() || len(r.steps) == 0).Clicked() {
					a.startRunner()
				}
			})
		})
	})
}
