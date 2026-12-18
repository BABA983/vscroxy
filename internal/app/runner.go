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
		if t.Pass && !t.Skipped {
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
	key       string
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

// Only the redacted report survives a restart. Inputs and detailed rows are session-local.
type pastRun struct {
	collection, status          string
	label                       string
	restored                    bool
	cancelled, stoppedOnFailure bool
	rows                        []runnerRow
	report                      runner.Report
	inputs                      runnerInputs
}

const defaultPastRuns = 10
const maxRunnerRows = 1000

// runOutcome is written by the run goroutine before it closes events, so
// drainRunner can read it once the channel is closed.
type runOutcome struct {
	summary runner.Summary
	err     error
}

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
	progress                    *ui.Signal[int]
	picked, completed, failures int
	stopAfterFailure            bool
	stopOnFailure               bool
	// report is the shown run's attempts; history holds finished runs, and
	// viewKey is the index of the shown one, as a picker key.
	report      runner.Report
	history     []pastRun
	reportLimit int
	reportsPath string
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
			r.steps = append(r.steps, runnerStep{request: req, enabled: req.Runnable()})
		}
	}
	slices.SortStableFunc(r.steps, func(a, b runnerStep) int { return strings.Compare(a.request.Collection, b.request.Collection) })
}

func (a *app) startRunner() {
	r := &a.runner
	if r.running || a.loadRunner.running || a.remoteRunActive() || r.dataProblem != "" {
		return
	}
	n, err := strconv.Atoi(r.iterations)
	if err != nil || n < 1 || n > request.MaxDataRows {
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
	if i, err := strconv.Atoi(r.viewKey); err == nil && i >= 0 && i < len(r.history) && r.history[i].collection != r.collection {
		r.status = locales.RunnerDifferentCollection()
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
	if r.progress != nil {
		r.progress.Set(0)
	}
	r.stopAfterFailure = plan.stopOnFailure
	r.report = runner.Report{Version: 1, StartedAt: time.Now().UTC()}
	r.viewKey = strconv.Itoa(len(r.history))
	r.shown = cloneRunnerInputs(plan.inputs)
	outcome := &runOutcome{}
	r.outcome = outcome
	r.environment, r.status = plan.inputs.environment, locales.RunningStatus()
	events := make(chan runnerEvent, 16)
	r.events = events
	wake := a.runnerProgress(events)
	for i := range plan.steps {
		plan.steps[i].Context.Environment = plan.inputs.environment
		plan.steps[i].Context.EnvironmentInitial = maps.Clone(plan.inputs.initial)
	}
	vars, srv, env := maps.Clone(plan.inputs.vars), a.srv, plan.inputs.environment
	jar := a.requestCookies()
	release := a.sleep.holdRun()
	applog.For("runner").Debug("collection run started", "requests", len(plan.steps), "iterations", plan.iterations)
	go guarded(func() {
		// Completion changes commands and report history even if an earlier
		// progress callback has already drained the last row and the close.
		defer a.workerReady(runnerReady)
		defer close(events)
		defer cancel()
		defer release()
		opts := runner.Options{Iterations: plan.iterations, Delay: time.Duration(plan.delayMillis) * time.Millisecond,
			StopOnFailure: plan.stopOnFailure, Data: plan.data, Vars: vars, Cookies: jar}
		outcome.summary, outcome.err = runner.Run(ctx, srv, plan.steps, opts, func(result runner.Result) error {
			req, got := plan.requests[result.Index], result.Execution
			record := snapshotExperiment(0, req, env, got)
			record.RunKey = result.RunKey
			dataRow := maps.Clone(plan.steps[result.Index].Context.Data)
			if len(plan.data) > 0 {
				// The runner repeats the final row beyond the file's end.
				dataRow = maps.Clone(plan.data[min(result.Iteration, len(plan.data))-1])
			}
			event := runnerEvent{row: runnerRow{key: result.RunKey, name: req.Name, iteration: result.Iteration, summary: runSummary(got), failed: got.Failed(), failure: classifyRunnerFailure(got), tests: got.Tests, console: result.Console, requestKey: req.key(), dataRow: dataRow}, before: result.Before, vars: maps.Clone(got.Vars), writes: got.Writes, record: record, request: req.Request, attempt: result}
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
			wake()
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

func (a *app) runnerProgress(events chan runnerEvent) func() {
	return a.progressWake(runnerReady, func() {
		if a.runner.events == events && a.drainRunner() {
			changed()
		}
	})
}

// drainRunner reports whether progress needs a workspace update. Completion
// has its own wakeup; ordinary progress belongs only to the results pane.
func (a *app) drainRunner() bool {
	r := &a.runner
	workspace := false
	for r.events != nil {
		select {
		case event, ok := <-r.events:
			if !ok {
				r.events, r.cancel, r.running = nil, nil, false
				switch {
				case r.cancelled:
					r.status = locales.CancelledStatus()
				case r.outcome.err != nil:
					r.status = locales.RunnerInterrupted()
				case r.outcome.summary.Stopped:
					r.status = locales.Stopped()
				case r.stopAfterFailure && r.failures > 0:
					r.status = locales.StoppedFirstFailure()
				default:
					r.status = locales.FinishedStatus()
				}
				a.finishRunner()
				return false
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
			if len(r.rows) > maxRunnerRows {
				r.rows = slices.Delete(r.rows, 0, 1)
			}
			if !r.discardVars {
				if !maps.Equal(event.before, event.vars) {
					workspace = true
					a.applyVars(r.environment, event.before, event.vars, event.writes...)
				}
				workspace = workspace || len(event.writes) > 0
				a.applyWrites(event.writes)
			}
		default:
			if r.progress != nil {
				r.progress.Set(r.completed)
			}
			return workspace || a.experiments.open || a.page == pageRunReport
		}
	}
	return false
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
	r.remember(pastRun{collection: r.collection, status: r.status, rows: r.rows, report: r.report, inputs: cloneRunnerInputs(r.shown),
		cancelled: r.cancelled, stoppedOnFailure: r.stopAfterFailure && r.report.Failed > 0})
	r.showRun(len(r.history) - 1)
	if err := r.saveReports(); err != nil {
		a.fail(locales.ReportSaveFailed(), err)
	}
}

// showRun makes history entry i the run whose rows and report are shown.
func (r *collectionRunner) showRun(i int) {
	past := r.history[i]
	r.status = past.status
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

// exportRunReport saves the shown run as a JSON, HTML or JUnit report. Assertion
// names and error text stay out, as with the CLI's default.
func (a *app) exportRunReport(title, ext string, encode func() ([]byte, error)) {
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

// runnerResultItem is one row of the shown run: its place among the rows
// and the key its row is kept by. The run keeps a bounded history, so the
// oldest row goes as a new one arrives and the places shift.
type runnerResultItem struct {
	index int
	key   string
}

func (row runnerRow) matches(query string) bool {
	if query == "" || strings.Contains(strings.ToLower(row.name), query) || strings.Contains(strings.ToLower(row.summary), query) {
		return true
	}
	return slices.ContainsFunc(row.tests, func(test request.TestResult) bool {
		return strings.Contains(strings.ToLower(test.Name), query)
	})
}

func (a *app) inspectRunnerRow(row runnerRow) {
	a.experiments.scope, a.experiments.draftKey, a.experiments.assetID = nil, "", ""
	a.experiments.resetFilters()
	a.experiments.pick(row.recordID)
	a.experiments.open, a.runner.open = true, false
}

func (a *app) runnerModal(t *ui.Theme) {
	c := ui.Current()
	r := &a.runner
	size := c.Size()
	uikit.Modal(bindField(&r.open), locales.CollectionRunner(), func() {
		progress := ui.NewSignal(r.completed)
		r.progress = progress
		ui.OnCleanup(func() { r.progress = nil })
		results := derive(func() string {
			progress.Get()
			return locales.RunnerResults(r.completed, r.failures)
		})
		search := ui.NewSignal("")
		needle := ui.NewMemo(func() string { return strings.ToLower(strings.TrimSpace(search.Get())) })
		matches := func(req savedRequest) bool {
			q := needle.Get()
			return q == "" || strings.Contains(strings.ToLower(cmp.Or(req.Protocol, req.Method)+" "+req.Collection+"/"+req.Name), q)
		}
		type counts struct{ selected, runnable, visible, checked int }
		selection := derive(func() counts {
			var n counts
			for _, step := range r.steps {
				if step.request.Runnable() {
					n.runnable++
					if matches(step.request) {
						n.visible++
						if step.enabled {
							n.checked++
						}
					}
				}
				if step.enabled {
					n.selected++
				}
			}
			return n
		})

		ui.Column().Style(
			style.Width(func() float32 { return min(840, size.Get().Width-80) }),
			style.Height(func() float32 { return min(560, size.Get().Height-100) }),
			style.Gap(t.Space(uikit.SpaceM)),
		).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
				uikit.DialogTitle(locales.CollectionRunner())
				ui.Spacer()
				uikit.Meta(derive(func() string {
					n, _ := strconv.Atoi(r.iterations)
					if n < 1 || n > request.MaxDataRows {
						return locales.IterationsRange()
					}
					count := selection.Get().selected
					return locales.RunnerPlan(strconv.Itoa(count), strconv.Itoa(n), strconv.Itoa(count*n))
				}).Get)
			})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Start)).Children(func() {
				uikit.FormRow(locales.RunnerCollection(), "", "", func() {
					names := runnableCollections(a.requests)
					if len(names) == 0 {
						names = []string{""}
					}
					collection := ui.NewSignal(r.collection)
					ui.Watch(collection.Get, func(path, _ string) {
						search.Set("")
						r.collection = path
						r.load(a.requests)
						changed()
					})
					uikit.SelectLabels(collection, names, func(path string) string {
						if path == "" && !slices.Contains(names, "") {
							return locales.Choose()
						}
						return cmp.Or(path, locales.Unfiled())
					}).Label(locales.RunnerCollection()).Style(style.Width(style.Fill)).Disabled(observeField(&r.running).Get)
				}).Style(style.Grow(1))
				uikit.FormRow(locales.Iterations(), "", "", func() {
					uikit.Input(bindField(&r.iterations)).Style(style.Width(style.Fill)).Disabled(observeField(&r.running).Get)
				}).Style(style.Width(uikit.WidthNarrow))
				uikit.FormRow(locales.DelayMs(), "", "", func() {
					uikit.Tip(uikit.Input(bindField(&r.delay)).Style(style.Width(style.Fill)).Disabled(observeField(&r.running).Get), locales.RunnerDelay())
				}).Style(style.Width(uikit.WidthNarrow))
			})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceL)), style.Align(style.Center)).Children(func() {
				uikit.Checkbox(bindField(&r.stopOnFailure), locales.StopOnFailure()).Disabled(observeField(&r.running).Get)
				keep := ui.NewSignal(!r.discardVars)
				uikit.Checkbox(keep, locales.KeepVariableValues()).Disabled(observeField(&r.running).Get).
					OnChange(act(func() { r.discardVars = !keep.Peek() }))
			})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
				text := derive(func() string {
					switch {
					case r.dataProblem != "":
						return r.dataProblem
					case len(r.data) > 0:
						summary := locales.DataRunSummary(r.dataName, len(r.data), strings.Join(request.DataColumns(r.data), ", "))
						n, _ := strconv.Atoi(r.iterations)
						if n > len(r.data) {
							return locales.RunnerRepeatLast() + " · " + summary
						}
						if n > 0 && n < len(r.data) {
							return locales.RunnerUnusedRows(strconv.Itoa(n)) + " · " + summary
						}
						return summary
					}
					return locales.NoDataFile()
				}).Get

				ink := derive(func() style.Color {
					switch {
					case r.dataProblem != "":
						return style.Palette.Danger
					case len(r.data) > 0:
						return style.Palette.Text
					}
					return style.Palette.TextMuted
				}).Get

				caption := uikit.Caption(text).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.TextColor(ink))
				uikit.Tip(caption, text)
				ui.Show(observeValue(func() bool { return len(r.data) > 0 || r.dataProblem != "" }).Get, func() {
					uikit.SecondaryButton(locales.Remove()).Label(locales.RemoveDataFile()).Disabled(observeField(&r.running).Get).OnClick(act(func() {
						r.data, r.dataName, r.iterations, r.dataProblem = nil, "", "1", ""
					}))
				})
				uikit.Tip(uikit.SecondaryButton(locales.DataFile()), locales.CsvWithAHeaderRow()).Disabled(observeField(&r.running).Get).OnClick(act(func() { a.chooseRunnerData() }))
			})
			ui.Row().Style(style.Grow(1), style.MinHeight(0), style.BorderWidth(1), style.BorderColor(uikit.P.Border), style.Radius(uikit.RadiusControl), style.Align(style.Stretch)).Children(func() {
				ui.Column().Style(style.Width(300)).Children(func() {
					// The header row centres its label: a text given the height
					// alone sits at the top of it.
					ui.Row().Style(style.Width(style.Fill), style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceM)), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(uikit.P.Border)).Children(func() {
						uikit.Label(locales.ExecutionOrder()).Style(style.Grow(1))
						ui.Show(func() bool { return selection.Get().runnable > 0 }, func() {
							uikit.Meta(func() string {
								n := selection.Get()
								return fmt.Sprintf("%d/%d", n.selected, n.runnable)
							}).Style(style.Padding(0, t.Space(uikit.SpaceS)), style.FontFeatures("tnum"))
							uikit.CompactButton(func() string {
								n := selection.Get()
								if needle.Get() != "" {
									if n.checked == n.visible && n.visible > 0 {
										return locales.RunnerClearMatches()
									}
									return locales.RunnerSelectMatches()
								}
								if n.selected == n.runnable {
									return locales.ClearSelection()
								}
								return locales.SelectRunnable()
							}).Disabled(derive(func() bool { return r.running || selection.Get().visible == 0 }).Get).OnClick(act(func() {
								n := selection.Get()
								for i := range r.steps {
									if matches(r.steps[i].request) {
										r.steps[i].enabled = n.checked < n.visible && r.steps[i].request.Runnable()
									}
								}
							}))
						})
					})
					uikit.PaneSearchField(search, locales.RunnerSearchSteps(), locales.RunnerSearchSteps(), false).Style(style.Margin(t.Space(uikit.SpaceM)))
					ui.ScrollView().ScrollbarStyle(uikit.OverlayScrollbar(t)).Style(style.Grow(1), style.MinHeight(0)).Children(func() {
						visible := collectionValues(func() []int {
							var steps []int
							for i, step := range r.steps {
								if matches(step.request) {
									steps = append(steps, i)
								}
							}
							return steps
						})
						ui.Show(derive(func() bool { return len(r.steps) > 0 && len(visible()) == 0 }), func() {
							uikit.Hint(locales.NoMatches()).Style(style.Padding(t.Space(uikit.SpaceM)))
						})
						ui.For(visible, func(i int) string { return strconv.Itoa(i) + "\x00" + r.collection + "\x00" + r.steps[i].request.key() }, func(i int) {
							step := &r.steps[i]
							ui.Row().Style(style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(uikit.P.Border)).Children(func() {
								req := step.request
								method := cmp.Or(req.Protocol, req.Method)
								tip := method + " · " + strings.TrimPrefix(req.Collection+"/"+req.Name, "/")
								if !req.Runnable() {
									tip += "\n" + locales.InteractiveOnly()
								}
								uikit.Tip(uikit.Checkbox(bindField(&step.enabled), req.Name), tip).Label(locales.RunRequest(i+1)).
									Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).Disabled(derive(func() bool { return r.running || !req.Runnable() }).Get)
								uikit.MethodTag(treeMethodTag(method))
								uikit.RowIconButton(locales.MoveRequestUp(i+1), locales.MoveRequestUp(i+1), lucide.ArrowUp()).Disabled(derive(func() bool { return r.running || needle.Get() != "" || i == 0 }).Get).OnClick(act(func() {
									r.steps[i], r.steps[i-1] = r.steps[i-1], r.steps[i]
								}))
								uikit.RowIconButton(locales.MoveRequestDown(i+1), locales.MoveRequestDown(i+1), lucide.ArrowDown()).Disabled(derive(func() bool { return r.running || needle.Get() != "" || i == len(r.steps)-1 }).Get).OnClick(act(func() {
									r.steps[i], r.steps[i+1] = r.steps[i+1], r.steps[i]
								}))
							})
						})
						ui.Show(observeValue(func() bool { return len(r.steps) == 0 }).Get, func() {
							uikit.EmptyState(locales.NoSavedRequests(), locales.ChooseACollectionWithSaved(), func() {
								uikit.SecondaryButton(locales.OpenPlayground()).OnClick(act(func() { a.openPlayground() }))
							})
						})
					})
				})
				ui.Divider()
				ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Height(uikit.HeightTabs), style.Padding(0, t.Space(uikit.SpaceM)), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(uikit.P.Border)).Children(func() {
						label := uikit.Label(results.Get).Style(style.FontFeatures("tnum"))
						uikit.Tip(label, derive(func() string {
							progress.Get()
							return runnerFailureBreakdown(r.rows)
						}).Get)
						ui.Spacer()
						uikit.Meta(derive(func() string {
							if r.running || r.report.StartedAt.IsZero() {
								return ""
							}
							return locales.SkippedChecks(r.report.Skipped) + " · " + uikit.FormatTiming(time.Duration(r.report.DurationMillis)*time.Millisecond, false)
						}).Get)
					})
					ui.Show(observeField(&r.running).Get, func() {
						// A run cannot be switched while it runs, so its name is
						// status, not a picker that reads as a control.
						ui.Row().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
							uikit.Spinner(locales.RunningCollection())
							uikit.Body(locales.RunningCollection()).Style(style.TextColor(style.Palette.TextMuted))
						})
					}, func() {
						ui.Show(observeValue(func() bool { return len(r.history) > 0 }).Get, func() {
							r.historyPicker()
						})
					})
					query := ui.NewSignal("")
					failedOnly := ui.NewSignal(false)
					ui.Watch(observeValue(func() time.Time { return r.report.StartedAt }).Get, func(_, _ time.Time) {
						query.Set("")
						failedOnly.Set(false)
					})
					ui.Row().Style(style.Align(style.Center), style.Padding(t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
						uikit.PaneSearchField(query, locales.RunnerSearchResults(), locales.RunnerSearchResults(), false).Style(style.Grow(1), style.MinWidth(0))
						uikit.Checkbox(failedOnly, locales.RunnerOnlyFailed())
					})
					items := projection(func() []runnerResultItem {
						progress.Get()
						q, failures := strings.ToLower(strings.TrimSpace(query.Get())), failedOnly.Get()
						rows := make([]runnerResultItem, 0, len(r.rows))
						for i, row := range r.rows {
							if failures && !row.failed || !row.matches(q) {
								continue
							}
							key := row.key
							if key == "" {
								key = r.viewKey + ":" + strconv.Itoa(i)
							}
							rows = append(rows, runnerResultItem{index: i, key: key})
						}
						return rows
					}, slices.Equal[[]runnerResultItem])

					var initialKey string
					if rows := items.Peek(); r.picked < len(rows) && r.picked >= 0 {
						initialKey = rows[r.picked].key
					}
					picked := ui.NewSignal(initialKey)
					selected := ui.NewMemo(func() runnerResultItem {
						key, rows := picked.Get(), items.Get()
						for _, item := range rows {
							if item.key == key {
								return item
							}
						}
						if len(rows) > 0 {
							return rows[0]
						}
						return runnerResultItem{index: -1}
					})
					ui.Watch(selected.Get, func(item, _ runnerResultItem) {
						r.picked = item.index
						picked.Set(item.key)
					})
					list := uikit.DataList(items, func(it runnerResultItem) string { return it.key }, func(it runnerResultItem, _ ui.ListRow) {
						row := r.rows[it.index]
						color := style.Palette.Success
						if row.failed {
							color = style.Palette.Danger
						}
						content := ui.Row().Style(style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(uikit.P.Border))
						content.Children(func() {
							uikit.Body(locales.IterationName(row.iteration, row.name)).Style(style.FontFeatures("tnum"), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
							uikit.Caption(observeField(&row.summary).Get).Style(style.FontFeatures("tnum"), style.SingleLine(true), style.MaxWidth(uikit.WidthWide), style.TextColor(color))
							if row.failed && row.failure.label() != "" {
								uikit.Caption(row.failure.label()).Style(style.TextColor(style.Palette.Danger), style.SingleLine(true), style.NoShrink(true))
							}
						})
						uikit.Tip(content, row.summary)
					}).Select(picked).Label(results.Get).Style(style.Grow(1), style.MinHeight(0))
					list.Children(func() {
						ui.Show(func() bool { return len(items.Get()) == 0 }, func() {
							ui.Show(derive(func() bool { progress.Get(); return len(r.rows) > 0 }).Get, func() {
								uikit.Hint(locales.NoMatches()).Style(style.Padding(t.Space(uikit.SpaceM)))
							}, func() {
								ui.Show(observeField(&r.running).Get, func() {
									uikit.EmptyState(locales.RunningCollection(), locales.CompletedRequestsWillAppearHere(), nil)
								}, func() {
									uikit.EmptyState(locales.NoResultsYet(), locales.RunTheSelectedRequestsTo(), nil)
								})
							})
						})
					})
					ui.Divider()
					ui.DynamicOn(selected.Get, func(item runnerResultItem) {
						picked := item.index
						if picked < 0 || picked >= len(r.rows) {
							return
						}
						row := r.rows[picked]
						color := style.Palette.Success
						if row.failed {
							color = style.Palette.Danger
						}
						ui.Row().Style(style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceM), 0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
							uikit.Label(locales.IterationName(row.iteration, row.name)).Style(style.FontFeatures("tnum"), style.Grow(1), style.SingleLine(true))
							uikit.CompactButton(locales.InspectRetainedRun()).Disabled(row.recordID == 0).OnClick(act(func() { a.inspectRunnerRow(row) }))
						})
						detail := row.summary
						if row.failed && row.failure.label() != "" {
							detail += " · " + row.failure.label()
						}
						uikit.Meta(detail).Style(style.TextColor(color), style.Padding(0, t.Space(uikit.SpaceM)), style.SingleLine(true))
						ui.ScrollView().ScrollbarStyle(uikit.OverlayScrollbar(t)).Style(style.MaxHeight(3*uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
							for _, test := range row.tests {
								testResultRow(test, a.openTestDiff)
							}
							for _, entry := range row.console {
								uikit.Body(entry.Phase + " · " + entry.Kind + " · " + entry.Text).Selectable()
							}
						})
					})
				})
			})
			uikit.Tip(uikit.Meta(derive(func() string {
				if r.status != "" {
					return r.status
				}
				return locales.RequestsSelected(selection.Get().selected)
			}).Get), locales.RunResultsLimitTip())
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.Justify(style.End)).Children(func() {
				uikit.SecondaryButton(locales.RunReport()).Disabled(observeValue(func() bool { return r.running || len(r.history) == 0 }).Get).OnClick(act(a.openRunReport))
				ui.Spacer()
				uikit.SecondaryButton(locales.LoadTest()).Disabled(derive(func() bool { return r.running || a.remoteRunActive() }).Get).OnClick(act(func() { a.openLoadRunner() }))
				ui.Show(observeValue(func() bool { return !r.running }).Get, func() {
					uikit.Tip(uikit.SecondaryButton(locales.RerunFailed()).Disabled(derive(func() bool {
						return !slices.ContainsFunc(r.rows, func(row runnerRow) bool { return row.failed && row.requestKey != "" }) || a.loadRunner.running || a.remoteRunActive()
					}).Get), locales.RerunFailedRunnerTip()).OnClick(act(func() { a.rerunFailedRequests() }))
				})
				uikit.SecondaryButton(locales.Close()).OnClick(act(func() { r.open = false }))
				ui.Show(observeField(&r.running).Get, func() {
					uikit.PrimaryButton(locales.CancelRun()).OnClick(act(func() {
						r.cancelled = true
						r.cancel()
						r.status = locales.StoppingStatus()
					}))
				}, func() {
					uikit.PrimaryButton(locales.RunCollection()).Disabled(derive(func() bool {
						return r.dataProblem != "" || a.loadRunner.running || a.remoteRunActive() || selection.Get().selected == 0
					}).Get).OnClick(act(func() { a.startRunner() }))
				})
			})
		})
	})
}
