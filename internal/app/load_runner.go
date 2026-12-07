package app

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/runner"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const loadMaxAttempts = 100000

type loadRunnerEvent struct {
	generation uint64
	report     runner.LoadReport
}

// Only the UI thread touches this state. The worker owns immutable inputs and
// a one-slot mailbox, never request results or references to editor state.
type collectionLoadRunner struct {
	open, running, stopping bool
	collection, environment string
	users, duration         string
	stopOnFailure           bool
	status                  string
	report                  runner.LoadReport
	generation              uint64
	cancel                  context.CancelFunc
	done                    <-chan struct{}
	events                  chan loadRunnerEvent
}

func (a *app) openLoadRunner() {
	if a.runner.running || a.remoteRunActive() {
		return
	}
	r := &a.loadRunner
	a.runner.open, r.open = false, true
	if r.running {
		return
	}
	r.users, r.duration = cmp.Or(r.users, "1"), cmp.Or(r.duration, "30s")
	r.environment = a.activeEnv
	names := runnableCollections(a.requests)
	if slices.Contains(names, a.runner.collection) {
		r.collection = a.runner.collection
	} else if !slices.Contains(names, r.collection) && len(names) > 0 {
		r.collection = names[0]
	}
}

// loadRunnerSteps snapshots the saved library, not the editor or ordinary
// Runner's reordered/enabled draft. Vault access never prompts for an unlock.
func (a *app) loadRunnerSteps(collection, environmentName string) []runner.Step {
	var steps []runner.Step
	for _, saved := range a.requests {
		r := saved.Request
		if r.Collection != collection && (collection == "" || !strings.HasPrefix(r.Collection, collection+"/")) {
			continue
		}
		r.Form, r.HeaderList = slices.Clone(r.Form), slices.Clone(r.HeaderList)
		r.TokenSources, r.Examples = slices.Clone(r.TokenSources), slices.Clone(r.Examples)
		in := a.inheritance(r.Collection)
		in.Globals = maps.Clone(in.Globals)
		in.Environment = environmentName
		if at := slices.IndexFunc(a.envs, func(e environment) bool { return e.Name == environmentName }); at >= 0 {
			in.EnvironmentInitial = maps.Clone(a.envs[at].Vars)
		}
		for i := range in.Folders {
			in.Folders[i].Variables = slices.Clone(in.Folders[i].Variables)
		}
		if a.vault.loaded {
			secrets := slices.Clone(a.vault.secrets)
			for i := range secrets {
				secrets[i].Domains = slices.Clone(secrets[i].Domains)
			}
			in.Vault = secrets.Lookup
		}
		steps = append(steps, runner.Step{Request: r, Context: in})
	}
	slices.SortStableFunc(steps, func(a, b runner.Step) int { return strings.Compare(a.Request.Collection, b.Request.Collection) })
	return steps
}

func (a *app) startLoadRunner() {
	r := &a.loadRunner
	if r.running || a.runner.running || a.remoteRunActive() {
		return
	}
	users, err := strconv.Atoi(strings.TrimSpace(r.users))
	if err != nil || users < 1 || users > 64 {
		r.status = locales.UsersMustBeBetween1()
		return
	}
	duration, err := time.ParseDuration(strings.TrimSpace(r.duration))
	if err != nil || duration < time.Second || duration > 10*time.Minute {
		r.status = locales.DurationMustBeBetween1s()
		return
	}
	if a.srv == nil || !a.srv.Running() {
		r.status = locales.StartLocalProxyFirst()
		return
	}
	var vars map[string]string
	if r.environment != "" {
		at := slices.IndexFunc(a.envs, func(e environment) bool { return e.Name == r.environment })
		if at < 0 {
			r.status = locales.ChooseAnAvailableEnvironment()
			return
		}
		vars = maps.Clone(a.envs[at].values())
	}
	steps := a.loadRunnerSteps(r.collection, r.environment)
	if len(steps) < 1 || len(steps) > 200 {
		r.status = locales.ChooseASavedCollectionWith()
		return
	}
	for _, step := range steps {
		method, url := strings.ToUpper(step.Request.Method), strings.ToLower(strings.TrimSpace(step.Request.URL))
		if method == "WS" || method == "WSS" || strings.HasPrefix(url, "ws:") || strings.HasPrefix(url, "wss:") {
			r.status = locales.LoadTestsSupportHttpS()
			return
		}
	}
	opts := runner.LoadOptions{Users: users, Duration: duration, Timeout: 30 * time.Second, MaxAttempts: loadMaxAttempts, StopOnFailure: r.stopOnFailure, Vars: vars}
	ctx, cancel := context.WithCancel(context.Background())
	r.generation++
	generation := r.generation
	events, done := make(chan loadRunnerEvent, 1), make(chan struct{})
	r.cancel, r.events, r.done = cancel, events, done
	r.running, r.stopping, r.status, r.report = true, false, locales.RunningStatus(), runner.LoadReport{}
	// Capture the window, never app/UI state, in the worker. Invalidate is
	// asynchronous; neither progress nor shutdown depends on UI draining.
	srv, win := a.srv, a.win
	release := a.sleep.holdRun()
	go guarded(func() {
		defer func() {
			cancel()
			close(events)
			// The final publish can wake a frame before events closes. Wake
			// once more after closure so that frame releases the busy state.
			if win != nil {
				win.Invalidate()
			}
			close(done)
		}()
		defer release()
		publish := func(report runner.LoadReport) {
			event := loadRunnerEvent{generation: generation, report: report}
			select {
			case events <- event:
			default:
				select {
				case <-events:
				default:
				}
				select {
				case events <- event:
				default:
				}
			}
			if win != nil {
				win.Invalidate()
			}
		}
		report, _ := runner.RunLoad(ctx, srv, steps, opts, publish)
		if !report.Done {
			// Only possible for an engine validation error. Do not expose
			// arbitrary errors/request contents in this aggregate-only panel.
			publish(runner.LoadReport{Done: true, Reason: "execution-error"})
		}
	})
}

func (a *app) stopLoadRunner() {
	r := &a.loadRunner
	if r.running && r.cancel != nil {
		r.stopping, r.status = true, locales.StoppingStatus()
		r.cancel()
	}
}

// closeLoadRunner is an App Quit hook, not the modal's Close action.
func (a *app) closeLoadRunner() {
	a.stopLoadRunner()
	if a.loadRunner.done != nil {
		<-a.loadRunner.done
	}
}

func (a *app) drainLoadRunner() {
	r := &a.loadRunner
	for r.events != nil {
		select {
		case event, ok := <-r.events:
			if !ok {
				r.events, r.cancel, r.running, r.stopping = nil, nil, false, false
				return
			}
			if event.generation != r.generation {
				continue
			}
			r.report = event.report
			if event.report.Done {
				r.status = loadRunnerReason(event.report.Reason)
			}
		default:
			return
		}
	}
}

func loadRunnerReason(reason string) string {
	switch reason {
	case "duration":
		return locales.FinishedDurationReached()
	case "failure":
		return locales.StoppedFirstFailure()
	case "attempt-limit":
		return locales.StoppedAttemptBudgetReached()
	case "cancelled":
		return locales.StoppedCancelled()
	case "timed-out":
		return locales.StoppedTimedOut()
	case "finished":
		return locales.FinishedAllUsersEndedTheir()
	default:
		return locales.StoppedExecutionError()
	}
}

func (a *app) loadRunnerModal(t *ui.Theme) {
	c := ui.Current()
	r := &a.loadRunner
	if !r.open {
		return
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width, height := c.Size()
	uikit.Modal(&r.open, locales.CollectionLoadTest(), func() {
		// TODO(mygo 1.0): .Width(min(820, width-100)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Height(min(570, height-100)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(min(820, width-100)), s.Height(min(570, height-100)), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.DialogTitle(locales.CollectionLoadTest())
			uikit.Meta(locales.FixedConcurrentUsersClosedModel())
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(t.Space(uikit.SpaceL)), s.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(s.Gap(t.Space(uikit.SpaceL))).Children(func() {
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
						uikit.Label(locales.SavedCollection())
						names := runnableCollections(a.requests)
						if len(names) == 0 {
							names = []string{""}
						}
						uikit.Select(&r.collection, names).Label(locales.LoadCollection()).FillWidth().Disabled(r.running)
					})
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Style(s.Width(220), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
						uikit.Label(locales.Environment())
						names := append([]string{""}, a.envNames()...)
						uikit.Select(&r.environment, names).Label(locales.LoadEnvironment()).FillWidth().Disabled(r.running)
					})
				})
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(s.Gap(t.Space(uikit.SpaceL)), s.Align(s.End)).Children(func() {
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Style(s.Width(110), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
						uikit.Label(locales.Users164())
						uikit.Input(&r.users).Label(locales.LoadUsers()).FillWidth().Disabled(r.running)
					})
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Style(s.Width(uikit.WidthField), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
						uikit.Label(locales.Duration1s10m())
						uikit.Input(&r.duration).Label(locales.LoadDuration()).FillWidth().Disabled(r.running)
					})
					uikit.Checkbox(&r.stopOnFailure, locales.StopOnFailure()).Disabled(r.running)
				})
				uikit.Meta(locales.Budget30SPerExecution())
				// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Padding(t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.BorderWidth(1), s.BorderColor(t.Border), s.Radius(uikit.RadiusControl)).Children(func() {
					uikit.Label(locales.VolatileAggregatesExecutionTimeIn())
					m := r.report.Total
					loadMetricRow(t, [][2]string{{"Completed", fmt.Sprint(m.Completed)}, {"Failed", fmt.Sprint(m.Failed)}, {"Skipped", fmt.Sprint(m.Skipped)}, {"Interrupted", fmt.Sprint(m.Interrupted)}, {"Executions/s", fmt.Sprintf("%.1f", m.RequestsPerSec)}})
					loadMetricRow(t, [][2]string{{"Mean ms", fmt.Sprintf("%.2f", m.MeanMillis)}, {"P50 ms", fmt.Sprintf("%.2f", m.P50Millis)}, {"P95 ms", fmt.Sprintf("%.2f", m.P95Millis)}, {"P99 ms", fmt.Sprintf("%.2f", m.P99Millis)}, {"Max ms", fmt.Sprintf("%.2f", m.MaxMillis)}})
				})
				uikit.Prose(locales.RealRequestsMayHaveSide())
				uikit.Meta(locales.EachUserHasIsolatedVariables())
			})
			status := cmp.Or(r.status, locales.ReadyClosingKeepsLoad())
			uikit.Tip(uikit.Body(status).TextColor(t.Text).SingleLine(), status)
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
				uikit.Meta(locales.CloseKeepsRunningQuitCancels()).Grow(1)
				uikit.SecondaryButton(locales.Close()).OnClick(func() { r.open = false })
				uikit.SecondaryButton(locales.Stop()).Disabled(!r.running || r.stopping).OnClick(a.stopLoadRunner)
				uikit.PrimaryButtonBusy(locales.StartLoadTest(), r.running).Disabled(r.running || a.runner.running || a.remoteRunActive() || len(a.requests) == 0).OnClick(a.startLoadRunner)
			})
		})
	})
}

func loadMetricRow(t *ui.Theme, metrics [][2]string) {
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceM))).Children(func() {
		for _, metric := range metrics {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
				uikit.Meta(metric[0])
				uikit.Heading(metric[1]).FontFeatures("tnum").SingleLine()
			})
		}
	})
}
