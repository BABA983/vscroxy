package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/baba983/vscroxy/internal/async"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Advanced replay is deliberately bounded: a mistaken repeat count or a
// whole-session selection must not send thousands of requests.
const (
	replayMaxSends       = 500
	replayMaxRepeat      = 100
	replayMaxConcurrency = 8
	replayMaxIntervalMS  = 60_000
	// replayOnceTimeout matches the advanced dialog's default per request.
	replayOnceTimeout = 30 * time.Second
)

type replaySettings struct {
	repeat      int
	concurrency int
	interval    time.Duration
}

// problem says why these settings cannot be sent. It is pure, so the limits
// are tested without a window, a listener or a real request.
func (s replaySettings) problem(flows int) string {
	switch {
	case flows <= 0:
		return locales.SelectAtLeastOneHttp()
	case s.repeat < 1 || s.repeat > replayMaxRepeat:
		return locales.EnterRepeatRange(replayMaxRepeat)
	case s.concurrency < 1 || s.concurrency > replayMaxConcurrency:
		return locales.EnterConcurrencyRange(replayMaxConcurrency)
	case s.interval < 0 || s.interval > replayMaxIntervalMS*time.Millisecond:
		return locales.EnterIntervalRange(replayMaxIntervalMS)
	case flows*s.repeat > replayMaxSends:
		return locales.BatchLimitExceeded(flows*s.repeat, replayMaxSends)
	}
	return ""
}

type replayOutcome struct {
	err      error
	status   int
	millis   int
	canceled bool
	final    bool
	elapsed  time.Duration
}

type replaySetup struct {
	open        bool
	flows       []flow
	timeout     string
	repeat      string
	concurrency string
	interval    string
	done        int
	failed      int
	canceled    int
	total       int
	elapsed     time.Duration
	statuses    map[int]int
	latencySum  int64
	latencyN    int
	stopped     bool
	finished    bool
	problem     string
	cancel      context.CancelFunc
	updates     chan replayOutcome
}

// replayOnce sends the selected HTTP exchanges once, with no dialog. Advanced
// replay stays the place for repeats, concurrency, intervals and a summary.
func (a *app) replayOnce(flows []flow) {
	flows = slices.DeleteFunc(slices.Clone(flows), func(f flow) bool { return f.url == "" || f.kind != "" })
	if len(flows) == 0 {
		a.warn(locales.SelectAtLeastOneHttp())
		return
	}
	if a.srv == nil || !a.srv.Running() {
		a.warn(locales.CaptureIsNotRunning())
		return
	}
	go guarded(func() {
		for _, f := range flows {
			ctx, cancel := context.WithTimeout(context.Background(), replayOnceTimeout)
			_, err := a.replayFlow(ctx, f, true)
			cancel()
			if err != nil {
				a.fail(locales.Replay(), err)
			}
		}
	})
}

func (a *app) openReplay(flows []flow) {
	r := &a.replayUI
	if r.updates != nil {
		r.open = true
		return
	}
	r.flows = slices.DeleteFunc(slices.Clone(flows), func(f flow) bool { return f.url == "" || f.kind != "" })
	if r.timeout == "" {
		r.timeout = "30"
	}
	if r.repeat == "" {
		r.repeat = "1"
	}
	if r.concurrency == "" {
		r.concurrency = "1"
	}
	if r.interval == "" {
		r.interval = "0"
	}
	r.done, r.failed, r.canceled, r.problem, r.open = 0, 0, 0, "", true
	r.total, r.elapsed, r.finished, r.stopped = 0, 0, false, false
	r.statuses, r.latencySum, r.latencyN = nil, 0, 0
}

func (r *replaySetup) settings() (replaySettings, string) {
	number := func(text string) (int, bool) {
		value, err := strconv.Atoi(strings.TrimSpace(text))
		return value, err == nil
	}
	repeat, repeatOK := number(r.repeat)
	concurrency, concurrencyOK := number(r.concurrency)
	interval, intervalOK := number(r.interval)
	if !repeatOK {
		repeat = 0
	}
	if !concurrencyOK {
		concurrency = 0
	}
	// Validate the integer before converting to a Duration: a huge value must
	// not wrap around into a valid-looking interval.
	if !intervalOK || interval < 0 || interval > replayMaxIntervalMS {
		interval = -1
	}
	s := replaySettings{repeat: repeat, concurrency: concurrency, interval: time.Duration(interval) * time.Millisecond}
	return s, s.problem(len(r.flows))
}

func (a *app) startReplay(seconds int) {
	r := &a.replayUI
	settings, problem := r.settings()
	if problem != "" {
		r.problem = problem
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	flows := slices.Clone(r.flows)
	r.total = len(flows) * settings.repeat
	r.done, r.failed, r.canceled, r.problem = 0, 0, 0, ""
	r.elapsed, r.stopped, r.finished = 0, false, false
	r.statuses, r.latencySum, r.latencyN = map[int]int{}, 0, 0
	// One extra slot carries the final elapsed time, so it is measured when
	// the last send finishes rather than when the UI next drains the channel.
	updates := make(chan replayOutcome, r.total+1)
	r.updates = updates
	replayCtx, replayFlows, replaySettings := ctx, flows, settings
	replaySeconds, replayUpdates := seconds, updates
	go guarded(func() { a.runReplay(replayCtx, replayFlows, replaySettings, replaySeconds, replayUpdates) })
}

// runReplay dispatches in capture order and repeats. Workers overlap sends;
// interval spaces successive starts. A one-request, one-repeat batch records
// its result like a single Replay. Cancellation stops new work and cancels
// in-flight requests; only errors.Is(context.Canceled) is counted as canceled.
func (a *app) runReplay(ctx context.Context, flows []flow, settings replaySettings, seconds int, updates chan<- replayOutcome) {
	clock := a.timerClock()
	started := time.Now()
	record := settings.repeat == 1 && len(flows) == 1
	jobs := make(chan flow)
	var workers sync.WaitGroup
	for range settings.concurrency {
		workers.Add(1)
		go guarded(func() {
			defer workers.Done()
			for f := range jobs {
				if ctx.Err() != nil {
					continue
				}
				var requestCtx context.Context
				var finish context.CancelFunc
				if seconds > 0 {
					requestCtx, finish = context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
				} else {
					requestCtx, finish = context.WithCancel(ctx)
				}
				reply, err := a.replayFlow(requestCtx, f, record)
				finish()
				updates <- replayOutcome{
					err:      err,
					status:   reply.Status,
					millis:   reply.Millis,
					canceled: errors.Is(err, context.Canceled),
				}
				a.invalidate()
			}
		})
	}
	pace := async.NewRunOnceScheduler(func() error { return nil }, settings.interval, async.WithClock(clock))
	defer pace.Dispose()
	next := clock.Now()
scheduler:
	for range settings.repeat {
		for _, f := range flows {
			if ctx.Err() != nil {
				break scheduler
			}
			if wait := next.Sub(clock.Now()); wait > 0 {
				fired := pace.Schedule(wait)
				select {
				case <-fired:
				case <-ctx.Done():
					pace.Cancel()
					break scheduler
				}
			}
			select {
			case jobs <- f:
				next = clock.Now().Add(settings.interval)
			case <-ctx.Done():
				break scheduler
			}
		}
	}
	close(jobs)
	workers.Wait()
	updates <- replayOutcome{final: true, elapsed: time.Since(started)}
	a.invalidate()
	close(updates)
	a.invalidate()
}

func (r *replaySetup) summary() string {
	succeeded := r.done - r.failed - r.canceled
	parts := []string{
		fmt.Sprintf("%d/%d started", r.done, r.total),
		fmt.Sprintf("%d succeeded", succeeded),
		fmt.Sprintf("%d failed", r.failed),
	}
	if r.canceled > 0 {
		parts = append(parts, fmt.Sprintf("%d canceled", r.canceled))
	}
	if len(r.statuses) > 0 {
		codes := make([]int, 0, len(r.statuses))
		for code := range r.statuses {
			codes = append(codes, code)
		}
		slices.Sort(codes)
		distribution := make([]string, 0, len(codes))
		for _, code := range codes {
			distribution = append(distribution, fmt.Sprintf("%d × %d", code, r.statuses[code]))
		}
		parts = append(parts, strings.Join(distribution, ", "))
	}
	if r.elapsed > 0 {
		parts = append(parts, fmt.Sprintf("%.1f s total", r.elapsed.Seconds()))
	}
	if r.latencyN > 0 {
		parts = append(parts, fmt.Sprintf("%d ms average", r.latencySum/int64(r.latencyN)))
	}
	return strings.Join(parts, " · ")
}

func (a *app) replayModal(t *ui.Theme) {
	c := ui.Current()
	r := &a.replayUI
	open := bound(&r.open)
	// The replay's reports arrive on its workers' channel; while it runs, the
	// dialog drains them ten times a second and redraws, as the frame it
	// replaced did.
	var poll func()
	poll = func() {
		if !r.open {
			return
		}
		a.drainReplay()
		changed()
		if r.updates != nil {
			c.After(100*time.Millisecond, poll)
		}
	}
	if r.updates != nil {
		c.After(100*time.Millisecond, poll)
	}
	timeoutProblem := see(func() string {
		seconds, err := strconv.Atoi(strings.TrimSpace(r.timeout))
		if err == nil && seconds >= 0 && seconds <= 86400 {
			return ""
		}
		return locales.Enter086400Seconds()
	})
	inputProblem := see(func() string {
		_, problem := r.settings()
		return problem
	})
	running := see(func() bool { return r.updates != nil })
	uikit.Modal(open, see(func() string { return locales.ReplayRequests(len(r.flows)) }), func() {
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(locales.ReplayRequests(len(r.flows)))
			// Leave room for the input's focus ring: a scroll clips what
			// reaches past its content edge.
			ui.ScrollView().Style(style.MinHeight(0), style.Shrink(1), style.Gap(t.Space(uikit.SpaceXL)), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
				uikit.Hint(locales.SendsInCaptureOrderThrough())
				uikit.FormRow(locales.TimeoutPerRequestSeconds0(), "", timeoutProblem, func() {
					uikit.InputState(bound(&r.timeout), see(func() bool { return timeoutProblem() != "" })).
						Label(locales.ReplayTimeout()).Disabled(running)
				})
				uikit.FormRow(locales.RepeatEachRequest(), locales.RepeatDescription(replayMaxRepeat), "", func() {
					uikit.Input(bound(&r.repeat)).Label(locales.ReplayRepeats()).Disabled(running)
				})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceL))).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						uikit.FormRow(locales.Concurrency(), locales.ConcurrencyDescription(replayMaxConcurrency), "", func() {
							uikit.Input(bound(&r.concurrency)).Label(locales.ReplayConcurrency()).Disabled(running)
						})
					})
					ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						uikit.FormRow(locales.IntervalBetweenStartsMs(), locales.IntervalDescription(replayMaxIntervalMS), "", func() {
							uikit.Input(bound(&r.interval)).Label(locales.ReplayInterval()).Disabled(running)
						})
					})
				})
				ui.Show(seeing(func() bool { return inputProblem() != "" }), func() {
					uikit.Callout(uikit.CalloutDanger, inputProblem, nil)
				}, func() {
					uikit.Meta(see(func() string {
						settings, _ := r.settings()
						total := len(r.flows) * settings.repeat
						if r.total > 0 {
							total = r.total
						}
						return locales.TotalSends(total)
					}))
				})
				ui.Show(seeing(func() bool { return a.srv != nil && a.srv.NoCaching() }), func() {
					uikit.Body(locales.NoCachingIsOnConditional()).Style(style.TextColor(uikit.P.Accent))
				})
				ui.Show(seeing(func() bool { return r.updates != nil || r.finished }), func() {
					uikit.ProgressBar(see(func() float64 {
						if r.total <= 0 {
							return 0
						}
						return float64(r.done) / float64(r.total)
					}), locales.ReplayProgress())
					ui.Show(running, func() {
						uikit.Body(see(func() string {
							line := locales.StartedFailed(r.done, r.total, r.failed)
							if r.canceled > 0 {
								line += locales.CanceledCount(r.canceled)
							}
							return line
						}))
						ui.Show(seeing(func() bool { return r.stopped }), func() {
							uikit.Hint(locales.StoppingNoNewSendsIn())
						})
					})
				})
				ui.Show(seeing(func() bool { return r.finished }), func() {
					uikit.Body(see(func() string { return r.summary() }))
				})
				ui.Show(seeing(func() bool { return r.problem != "" }), func() {
					uikit.Tip(uikit.ErrorText(see(func() string { return r.problem })).Style(style.MaxLines(3)), see(func() string { return r.problem }))
				})
			})
			uikit.DialogFooter().Children(func() {
				ui.Show(seeing(func() bool { return r.cancel != nil }), func() {
					uikit.SecondaryButton(locales.StopReplay()).OnClick(act(func() {
						r.stopped = true
						r.cancel()
					}))
				})
				uikit.SecondaryButton(locales.Close()).OnClick(act(func() {
					r.open = false
				}))
				uikit.PrimaryButton(locales.SendReplays()).
					Disabled(see(func() bool {
						_, problem := r.settings()
						valid := problem == "" && timeoutProblem() == ""
						return !valid || len(r.flows) == 0 || r.updates != nil || r.finished || r.done > 0 || a.srv == nil
					})).
					OnClick(act(func() {
						seconds, _ := strconv.Atoi(strings.TrimSpace(r.timeout))
						a.startReplay(seconds)
					}))
			})
		})
	})
}

// drainReplay takes every report the running replay has posted, on the UI
// thread, and settles the dialog's state from them.
func (a *app) drainReplay() {
	r := &a.replayUI
	for r.updates != nil {
		select {
		case outcome, ok := <-r.updates:
			if !ok {
				r.updates, r.cancel = nil, nil
				r.finished = true
				state := "finished"
				if r.stopped {
					state = "stopped"
				}
				a.inform(locales.ReplayState(state, r.summary()))
				return
			}
			if outcome.final {
				r.elapsed = outcome.elapsed
				continue
			}
			r.done++
			switch {
			case outcome.canceled:
				r.canceled++
			case outcome.err != nil:
				r.failed++
				r.problem = outcome.err.Error()
			default:
				if outcome.status != 0 {
					if r.statuses == nil {
						r.statuses = map[int]int{}
					}
					r.statuses[outcome.status]++
				}
				r.latencySum += int64(outcome.millis)
				r.latencyN++
			}
		default:
			return
		}
	}
}
