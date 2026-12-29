package app

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"github.com/baba983/vscroxy/internal/uikit"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type experimentWorkbench struct {
	// limits are the configured history caps, shared by the writer.
	limits                           experimentLimits
	log                              experimentLog
	path, problem                    string
	open, clearing, readOnly, closed bool
	picked, left, tab                int
	note, ignore                     string
	reader                           *editor.State
	comparison                       captureAnalysis
	sourceComparison                 captureAnalysis
	scope                            *debugSource
	draftKey                         string
	assetID, status, sourceFilter    string
	query                            string
	favorites                        bool
	wire                             int
	revealVars                       bool
	// selected is the list's chosen run, keyed by its number so a new record
	// leaves the reader where it was.
	selected *ui.Signal[int]
	changed  time.Time
	jobs     chan experimentLog
	results  chan error
	writer   sync.WaitGroup
	notify   func()
}

func (a *app) loadExperiments(path string) {
	s := &a.experiments
	s.path = path
	s.notify = a.invalidate
	s.limits = a.experimentLimits()
	log, err := loadExperiments(path, a.experimentLimits())
	if err != nil {
		s.problem, s.readOnly = locales.ExperimentsProblem(err.Error()), true
		return
	}
	s.log = log
	var active *requestDocument
	activeIndex := min(max(log.Active, 0), len(log.Drafts)-1)
	for i, draft := range log.Drafts {
		d := a.restoreWorkingCopy(restoreExperimentDraft(draft))
		if i == activeIndex {
			active = d
		}
	}
	if active != nil {
		a.activateDocument(active)
	}
}

// restoreTabs may already have opened the asset in a pinned tab. Keep its
// position and current library contents unless the checkpoint has edits.
func (a *app) restoreWorkingCopy(draft experimentDraft) *requestDocument {
	open := a.findWorkingCopy(draft.Key, draft.SavedKey)
	if open != nil {
		if open.matchesDraft(draft.Key) {
			return open
		}
		if reflect.DeepEqual(draft.Value, draft.Baseline) {
			if draft.Key != "" && !open.dirty() {
				open.debugKey = draft.Key
			}
			return open
		}
	}
	d := open
	if d == nil || d.dirty() {
		d = a.newDocument(draft.Value, draft.SavedKey)
		if open != nil {
			// Two different edits must not both write to the same asset.
			d.detachAsset()
		}
	} else {
		d.replaceDraft(a, draft.Value)
	}
	d.baseline = draft.Baseline
	d.setDebugSource(draft.Source)
	d.debugKey = cmp.Or(draft.Key, d.debugKey)
	if d == open {
		a.syncRequestTab(a.tabsGroup(), d)
	} else {
		a.openRequestTab(d, tabOpen{})
	}
	return d
}

// One ordered writer prevents an older checkpoint from replacing a newer one.
// Record payloads are immutable; callers replace notes and copy the outer slices.
func (s *experimentWorkbench) persist() {
	if s.path == "" || s.readOnly || s.closed {
		return
	}
	if s.jobs == nil {
		s.jobs, s.results = make(chan experimentLog, 1), make(chan error, 1)
		s.writer.Go(func() {
			for state := range s.jobs {
				err := os.MkdirAll(filepath.Dir(s.path), 0o700)
				if err == nil {
					err = saveExperiments(s.path, state, s.limits)
				}
				select {
				case <-s.results:
				default:
				}
				s.results <- err
				if s.notify != nil {
					s.notify()
				}
			}
		})
	}
	state := s.log
	state.Records, state.Drafts = slices.Clone(state.Records), slices.Clone(state.Drafts)
	select {
	case <-s.jobs:
	default:
	}
	s.jobs <- state
}

func (s *experimentWorkbench) close() {
	if s.closed {
		return
	}
	s.persist()
	s.closed = true
	if s.jobs != nil {
		close(s.jobs)
		s.writer.Wait()
	}
}

func (a *app) checkpointExperiments() {
	// It runs before a tick, also one a test starts outside the window.
	c := a.uiContext.Load()
	if c == nil {
		return
	}
	s := &a.experiments
	if s.path == "" || s.readOnly || s.closed {
		return
	}
	select {
	case err := <-s.results:
		if err != nil {
			s.problem = locales.ExperimentCheckpointFailed(err.Error())
		} else {
			s.problem = ""
		}
	default:
	}
	drafts := a.experimentDrafts()
	active := max(0, slices.Index(a.documents, a.requestDocument))
	if !reflect.DeepEqual(s.log.Drafts, drafts) || s.log.Active != active {
		s.log.Drafts, s.log.Active = drafts, active
		s.changed = c.Now()
	}
	if !s.changed.IsZero() {
		if c.Now().Sub(s.changed) >= 500*time.Millisecond {
			s.persist()
			s.changed = time.Time{}
		} else {
			// The draft is saved once it has been stable for half a second.
			c.After(500*time.Millisecond, func() { changed() })
		}
	}
}

// experimentDrafts snapshots the open documents for the log. A schema that
// the draft and its baseline share is stored once, in Value; SchemaShared
// tells loadExperiments to put it back into the baseline.
func (a *app) experimentDrafts() []experimentDraft {
	var drafts []experimentDraft
	for _, d := range a.documents {
		value := d.value()
		baseline := d.baseline
		baseline.Form = slices.Clone(baseline.Form)
		shared := value.GraphQL.Schema != "" &&
			baseline.GraphQL.Schema == value.GraphQL.Schema &&
			baseline.GraphQL.SchemaSource == value.GraphQL.SchemaSource
		if shared {
			baseline.GraphQL.Schema, baseline.GraphQL.SchemaSource = "", ""
		}
		drafts = append(drafts, experimentDraft{Key: d.debugKey, Source: d.origin, Value: value, Baseline: baseline, SavedKey: d.savedKey, SchemaShared: shared})
	}
	return drafts
}

func restoreExperimentDraft(draft experimentDraft) experimentDraft {
	if draft.SchemaShared {
		draft.Baseline.GraphQL.Schema = draft.Value.GraphQL.Schema
		draft.Baseline.GraphQL.SchemaSource = draft.Value.GraphQL.SchemaSource
	}
	return draft
}

func (s *experimentWorkbench) record(id int) *experimentRecord {
	for i := range s.log.Records {
		if s.log.Records[i].ID == id {
			return &s.log.Records[i]
		}
	}
	return nil
}

func (s *experimentWorkbench) setBaseline(id int) {
	s.log.Baseline, s.left = id, id
	s.persist()
}

func (s *experimentWorkbench) pick(id int) {
	s.picked, s.reader, s.comparison.diff = id, nil, nil
	s.revealVars = false
	s.sourceComparison, s.wire = captureAnalysis{}, 0
	if r := s.record(id); r != nil {
		s.note = r.Note
	}
}

// openRecord opens a retained attempt as a new draft with its result,
// never sending it again.
func (a *app) openRecord(r experimentRecord) {
	draft := r.Draft
	draft.ID = "" // Restoring an attempt creates a copy, not a library update.
	a.addDocument(draft, "")
	a.setDebugSource(r.Source)
	a.experimentID, a.response, a.composeTests, a.composeResult = r.ID, r.response(), slices.Clone(r.Tests), r.displaySummary()
	a.composeReplies = slices.Clone(r.Replies)
	a.console = slices.Clone(r.Console)
	a.sent, a.sentAt, a.sentSet, a.sentRun = a.draft(), r.At, true, r.RunKey
	a.sendOutcome = cmp.Or(r.Outcome, locales.RetainedAttempt())
	if a.response != nil {
		a.responseArrived()
	}
}

// payloadText is a retained run's response as one read-only text: its headers
// and body. The checks are rows of their own in the detail, not lines here.
func (r experimentRecord) payloadText() string {
	f := r.compared("")
	return f.resHeaders + "\n\n" + f.body(true)
}

// resultText is payloadText plus the checks, for the compact history reader.
func (r experimentRecord) resultText() string {
	var text strings.Builder
	text.WriteString(r.payloadText())
	for _, check := range r.Tests {
		text.WriteString(fmt.Sprintf("\nCheck %t: %s", check.Pass, check.Name))
		if check.Error != "" {
			text.WriteString(" — " + check.Error)
		}
	}
	if len(r.Replies) > 0 {
		text.WriteString("\nWebSocket replies:\n" + strings.Join(r.Replies, "\n"))
	}
	return text.String()
}

func (r experimentRecord) compared(ignore string) flow {
	f := flow{id: r.ID, method: r.Draft.Method, url: r.Draft.URL, path: r.Draft.URL}
	// Bodies may have been spilled to disk when the history size cap was hit.
	f.reqBody, f.resBody = string(r.requestBody()), string(r.responseBody())
	if reply := r.Exchange; reply != nil {
		f.method, f.url, f.path, f.status, f.millis = reply.Method, reply.URL, reply.URL, reply.Status, reply.Millis
		f.reqSize, f.reqError, f.reqHeaders = reply.RequestBodySize, reply.RequestBodyError, request.HeaderBlock(reply.RequestHeader)
		f.resSize, f.resError, f.resHeaders = reply.ResponseBodySize, reply.ResponseBodyError, request.HeaderBlock(reply.ResponseHeader)
		f.resBinary = reply.ResponseBodyBinary
	} else {
		f.reqSize, f.resSize = len(f.reqBody), len(f.resBody)
	}
	if (r.Exchange == nil || r.Exchange.Status == 0) && f.resBody == "" {
		f.resError = locales.NoHTTPResponseWith(r.Summary)
	}
	if strings.TrimSpace(ignore) != "" {
		var object map[string]jsontext.Value
		if json.Unmarshal([]byte(f.resBody), &object) == nil && object != nil && f.resError == "" {
			for key := range strings.SplitSeq(ignore, ",") {
				delete(object, strings.TrimSpace(key))
			}
			if data, err := json.Marshal(object, json.Deterministic(true)); err == nil {
				f.resBody = string(data)
				f.resSize = len(data)
			}
		} else {
			f.resError += locales.IgnoreKeysNotApplied()
		}
	}
	return f
}

func (a *app) experimentsModal() {
	s := &a.experiments
	uikit.Modal(bindField(&s.open), derive(func() string { return a.experimentsTitle() }).Get, func() {
		a.experimentsView(false)
	})
}

// experimentsTitle names the runs page: the whole history, one source's, or
// one draft's.
func (a *app) experimentsTitle() string {
	s := &a.experiments
	title := locales.RunsPage()
	if s.scope != nil {
		title = locales.TitleSource(title)
	} else if s.draftKey != "" {
		title = locales.TitleDraft(title)
	}
	return title
}

// experimentSelection is the run list's choice, keyed by run number; it is
// made on first use, so a command that moves the choice and the page that
// shows it share it.
func (s *experimentWorkbench) selection() *ui.Signal[int] {
	if s.selected == nil {
		s.selected = ui.NewSignal(s.picked)
	}
	return s.selected
}

// experimentRuns are the retained runs the page lists: the history, filtered
// by the source it belongs to and by the status and source filters.
func (a *app) experimentRuns() []experimentRecord {
	s := &a.experiments
	visible := make([]experimentRecord, 0, len(s.log.Records))
	for _, r := range s.log.Records {
		if s.includes(r) {
			visible = append(visible, r)
		}
	}
	return visible
}

// syncExperimentSelection keeps the reader on a run the list shows: the
// filters can hide the picked one, and nothing is picked before the first
// look. It settles with the model, before the view, so the page is not made
// and remade around a choice changed while it was being built.
func (a *app) syncExperimentSelection() {
	s := &a.experiments
	if r := s.record(s.picked); r != nil && s.includes(*r) {
		return
	}
	for _, r := range s.log.Records {
		if s.includes(r) {
			s.pick(r.ID)
			return
		}
	}
}

// The retained-run reader is shared by the resource page and scoped history.
func (a *app) experimentsView(inline bool) {
	c := ui.Current()
	s := &a.experiments
	runs := projection(a.experimentRuns, func(a, b []experimentRecord) bool {
		return slices.EqualFunc(a, b, func(x, y experimentRecord) bool { return x.ID == y.ID })
	}).Get
	filtered := observeValue(func() bool { return s.query != "" || s.favorites || s.status != "" || s.sourceFilter != "" }).Get
	sel := s.selection()
	ui.Watch(sel.Get, func(id, _ int) {
		if r := s.record(id); r != nil && id != s.picked && s.includes(*r) {
			s.pick(id)
			changed()
		}
	})
	ui.Watch(observeField(&s.picked).Get, func(id, _ int) {
		if id != sel.Peek() {
			sel.Set(id)
		}
	})
	size := c.Size()
	panel := ui.Column().Style(style.Gap(uikit.SpaceM))
	if inline {
		panel.Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0), style.Padding(uikit.SpaceL))
	} else {
		panel.Style(style.Width(func() float32 { return min(1200, size.Get().Width-80) }), style.Height(func() float32 { return size.Get().Height - 100 }))
	}
	panel.Children(func() {
		ui.Row().Style(style.Height(uikit.HeightTabs), style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
			uikit.DialogTitle(a.experimentsTitle()).Style(style.Grow(1))
			uikit.Tip(uikit.Glyph(infoIcon).Style(style.TextColor(style.Palette.TextMuted)), locales.PrivateLocalSnapshotsMayContain())
			uikit.SecondaryButton(locales.ClearHistory(), clearIcon).
				Disabled(observeValue(func() bool { return s.readOnly || len(s.log.Records) == 0 }).Get).
				OnClick(act(func() { s.clearing = true }))
			// The page closes with its tab; only the dialog needs a button.
			if !inline {
				uikit.IconButton(locales.Close(), locales.Close(), closeIcon).OnClick(act(func() { s.open = false }))
			}
		})
		ui.Show(observeValue(func() bool { return s.problem != "" }), func() {
			uikit.Callout(uikit.CalloutDanger, observeField(&s.problem).Get, nil)
		})
		if !inline {
			uikit.DialogNotice()
		}
		ui.Row().Style(style.Gap(uikit.SpaceM), style.Align(style.Center)).Children(func() {
			uikit.PaneSearchField(bindField(&s.query), locales.HistoryFind(), locales.HistoryFind()).Style(style.Grow(1), style.MinWidth(0))
			ui.Row().Style(style.Width(2*uikit.WidthFieldWide), style.Gap(uikit.SpaceM)).Children(func() {
				historyFilters(bindField(&s.status), bindField(&s.sourceFilter))
			})
			uikit.Checkbox(bindField(&s.favorites), locales.HistoryFavorites())
			uikit.Meta(derive(func() string { return fmt.Sprintf("%d / %d", len(runs()), len(s.log.Records)) }).Get)
		})
		ui.Row().Style(style.Grow(1), style.MinHeight(0), style.BorderWidth(1), style.BorderColor(uikit.P.Border), style.Radius(uikit.RadiusControl), style.Align(style.Stretch)).Children(func() {
			ui.ScrollView().Style(style.Width(uikit.WidthFieldWide+uikit.WidthNumber), style.MinHeight(0), style.Padding(uikit.SpaceXS), style.Gap(uikit.SpaceS)).Children(func() {
				a.debugDrafts()
				ui.Show(derive(func() bool { return len(runs()) == 0 }), func() {
					ui.Show(filtered, func() {
						uikit.Hint(locales.NoRunsMatchFilters())
						uikit.CompactButton(locales.ClearFilters(), resetIcon).OnClick(act(s.resetFilters))
					}, func() { uikit.Hint(locales.SendARequestToRecord()) })
				})
				uikit.DataList(runs, func(r experimentRecord) int { return r.ID }, func(r experimentRecord, row ui.ListRow) {
					label := fmt.Sprintf("#%d · %s", r.ID, r.At.Local().Format("01-02 15:04:05"))
					uikit.ContextMenu(uikit.Tip(ui.Column().Style(style.Padding(uikit.SpaceXS, uikit.SpaceM)).Children(func() {
						ui.Row().Style(style.Gap(uikit.SpaceS), style.Align(style.Center)).Children(func() {
							ui.Show(derive(func() bool { return s.isFavorite(r.ID) }).Get, func() { uikit.BodyStrong("★").Style(style.TextColor(style.Palette.Warning)) })
							uikit.MethodLabel(cmp.Or(r.Draft.Protocol, r.Draft.Method))
							uikit.BodyStrong(cmp.Or(r.Draft.Name, r.Draft.URL, locales.Request())).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0))
						})
						uikit.Caption(derive(func() string {
							if r.ID == s.log.Baseline {
								return label + " · " + locales.Baseline()
							}
							return label
						}).Get).Style(style.FontFeatures("tnum"), style.SingleLine(true))
						uikit.Meta(derive(func() string { return a.experimentSummary(r.ID) }).Get).Style(style.SingleLine(true))
					}), derive(func() string { return a.experimentSummary(r.ID) }).Get),
						func(m *ui.Menu) { actionMenu(m, a.runCompareActions(runTarget(r))) })
				}).Select(sel).RowLabel(func(r experimentRecord) string { return locales.ExperimentNumber(r.ID) }).Style(style.Width(style.Fill)).
					Hidden(func() bool { return len(runs()) == 0 }) // An empty list has nothing to show the focus on.
			})
			ui.Divider()
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Padding(uikit.SpaceM)).Children(func() {
				uikit.FillScroll(uikit.PaneScroll(), uikit.SpaceM, func() {
					ui.Show(func() bool { return len(runs()) == 0 && filtered() }, func() {
						uikit.EmptyState(locales.NoMatches(), locales.NoRunsMatchFilters(), nil)
					}, func() { a.experimentDetail() })
				})
			})
		})
	})
	confirm := bindField(&s.clearing)
	uikit.ConfirmDialog(confirm, func() uikit.ConfirmOptions {
		return uikit.ConfirmOptions{
			Title:         locales.ClearHistory2(),
			Message:       locales.ThisRemovesTheRetainedRuns(),
			Severity:      uikit.SeverityDanger,
			Primary:       locales.ClearRecords(),
			Cancel:        locales.Cancel(),
			PrimaryDanger: true,
			OnPrimary: act(func() {
				confirm.Set(false)
				s.log.clearSpill()
				s.log.Records = nil
				s.log.Baseline = 0
				s.resetFilters()
				s.picked = 0
				s.left = 0
				s.reader = nil
				if a.compare.selected.kind == "run" {
					a.compare.selected = compareTarget{}
				}
				s.persist()
			}),
		}
	})
}

// Reformat retained response counts in the current language. Error summaries
// can contain details that aren't recoverable from the exchange.
func (r experimentRecord) displaySummary() string {
	switch r.Outcome {
	case "Response received", "HTTP error response", "Checks failed":
		// Restricted runs store a warning followed by the raw outcome.
		if strings.HasSuffix(r.Summary, " · "+r.Outcome) {
			return locales.ScriptsSkippedRestrictedMode() + " · " + stateLabel(r.Outcome)
		}
		if r.Exchange != nil && r.Exchange.Status != 0 {
			return runSummary(request.Execution{Response: r.Exchange, Tests: r.Tests})
		}
	}
	return r.Summary
}

// experimentSummary is the one-line result of a run, or "" once it is gone.
func (a *app) experimentSummary(id int) string {
	if r := a.experiments.record(id); r != nil {
		return r.displaySummary()
	}
	return ""
}

// experimentDetail is the chosen run: what it sent, what it got and the
// comparisons it can be put in.
func (a *app) experimentDetail() {
	s := &a.experiments
	ui.Show(derive(func() bool { return s.record(s.picked) == nil }), func() {
		message := locales.SendRequestForExperiment()
		if s.scope != nil {
			message = locales.ExperimentsNoRetainedSource()
		} else if s.draftKey != "" {
			message = locales.ExperimentsNoRetainedDraft()
		}
		if s.scope == nil {
			uikit.EmptyState(locales.NoRetainedRuns(), message, nil)
		} else {
			uikit.Body(message)
			f := s.scope.Exchange.flow()
			uikit.Tip(uikit.Body(locales.SourceNumber(f.id, f.method, f.url, f.status)).Style(style.FontFeatures("tnum"), style.SingleLine(true)), f.url)
			if s.reader == nil {
				s.reader = &editor.State{Buffer: editor.NewBuffer(f.body(true)), ReadOnly: true, Label: locales.SourceSnapshotLabel(), NoScrollPastEnd: true}
			}
			requestCodeEditor(s.reader).Style(uikit.FillHeight(fillTextHeight))
		}
	}, func() {
		// The run and the tab are the detail's shape: a new one is a new
		// reader, and nothing there is typed in.
		ui.DynamicOn(derive(func() string { return fmt.Sprintf("%d|%d", s.picked, s.tab) }).Get, func(string) {
			r := s.record(s.picked)
			if r == nil {
				return
			}
			a.experimentRunDetail(r)
		})
	})
}

func (s *experimentWorkbench) isFavorite(id int) bool {
	r := s.record(id)
	return r != nil && r.Favorite
}

func (s *experimentWorkbench) favoriteButton(id int) {
	ui.DynamicOn(derive(func() bool { return s.isFavorite(id) }).Get, func(starred bool) {
		label := locales.HistoryStar()
		if starred {
			label = locales.HistoryUnstar()
		}
		starButton(label, label+"\n"+locales.HistoryStarHint(), starred).Disabled(s.readOnly).OnClick(act(func() {
			if record := s.record(id); record != nil {
				record.Favorite = !record.Favorite
				s.persist()
			}
		}))
	})
}

func (a *app) saveRunCopy(r experimentRecord) {
	draft := r.Draft
	draft.ID = ""
	draft.Name = uniqueRequestName(a.requests, cmp.Or(draft.Name, locales.UntitledRequest()))
	a.experiments.open = false
	a.addDocument(draft, "")
	a.renameOpen, a.saveAfterRename = true, true
}

// experimentRunDetail is one retained run's card, tabs and content.
func (a *app) experimentRunDetail(r *experimentRecord) {
	s := &a.experiments
	uikit.Tip(uikit.Body(locales.RunDraft(r.ID, r.Draft.Method, r.Draft.URL)).Style(style.FontFeatures("tnum"), style.FontWeight(style.Weight(500)), style.SingleLine(true)), r.Draft.URL)
	uikit.Meta(locales.ExperimentEnvironment(r.displaySummary(), cmp.Or(r.Environment, locales.NoneLower()))).Style(style.FontFeatures("tnum"))
	ui.Show(derive(func() bool { return a.experimentRecordOutcome(r.ID) != "" }), func() {
		uikit.Meta(derive(func() string { return a.experimentRecordOutcome(r.ID) }).Get)
	})
	ui.Row().Style(style.Gap(uikit.SpaceXS), style.Wrap(true), style.Align(style.Center)).Children(func() {
		uikit.PrimaryButton(locales.OpenAsDraft(), requestIcon).OnClick(act(func() {
			a.openRecord(*r)
			s.open = false
		}))
		uikit.SecondaryButton(locales.SaveToCollection(), saveIcon).OnClick(act(func() { a.saveRunCopy(*r) }))
		s.favoriteButton(r.ID)
		uikit.SecondaryButton(locales.SetBaseline(), pinIcon).OnClick(act(func() {
			s.setBaseline(r.ID)
		}))
		uikit.MoreMenu(locales.RunActions(), func(m *ui.Menu) {
			origin := a.findWorkingCopy(r.DraftKey, "")
			var items []action
			items = append(items,
				do("run.trace", locales.TraceSource(), func() { a.openDebugHistory(r.Source) }).
					when(r.Source != nil, locales.NoSource()).in("open"),
				do("run.origin", locales.OpenOriginatingDraft(), func() {
					a.activateDocument(origin)
					s.open = false
					origin.urlInput.Focus()
				}).when(origin != nil, locales.OriginTabClosed()).in("open"),
				do("run.left", locales.UseAsLeft(), func() {
					s.left = r.ID
					s.comparison.diff = nil
				}).in("compare"),
			)
			other := s.record(cmp.Or(s.left, s.log.Baseline))
			items = append(items, do("run.compare", locales.CompareWithLeft(), func() {
				s.tab = 1
				s.comparison.diff = nil
			}).when(other != nil && cmp.Or(s.left, s.log.Baseline) != r.ID, locales.ChooseAnotherRunAsLeft()).in("compare"))
			actionMenu(m, items)
		})
	})
	ui.Row().Style(style.Gap(uikit.SpaceM)).Children(func() {
		uikit.Input(bindField(&s.note)).Placeholder(locales.WhatDidThisAttemptTest()).Label(locales.ExperimentNote()).Style(style.Grow(1))
		uikit.SecondaryButton(locales.SaveNote(), saveIcon).OnClick(act(func() {
			if rec := s.record(r.ID); rec != nil {
				rec.Note = s.note
			}
			s.persist()
		}))
	})
	a.debugWire(*r)
	tab := bindField(&s.tab)
	ui.Watch(tab.Get, func(v, _ int) {
		s.reader = nil
		s.ignore = ""
	})
	uikit.TabStrip(func() {
		uikit.Tabs(tab, "", locales.RecordedResult(), locales.CompareRuns(), locales.CompareSource(), locales.SentRequest(), locales.Console(), locales.Variables()).Style(style.Gap(0))
	}).Style(style.Height(uikit.HeightTabs), style.Width(style.Fill))
	switch s.tab {
	case 5:
		uikit.Meta(locales.ReferencedValuesAfterPreScript())
		if r.Variables == nil {
			uikit.Caption(locales.NoVariableSnapshotRetainedOlder())
		}
		a.variableRows(r.Variables, &s.revealVars, nil)
	case 4:
		runConsole(r.Console)
	case 3:
		uikit.Meta(locales.InitialClientRequestAfterVariables())
		if s.reader == nil {
			text := "Request was not prepared. The editable draft snapshot is retained."
			if f := r.Exchange; f != nil {
				text = f.Method + " " + f.URL + "\n" + request.HeaderBlock(f.RequestHeader) + "\n\n" + string(r.RequestBody)
				if f.RequestBodyError != "" {
					text += "\n\n" + f.RequestBodyError
				}
			}
			s.reader = &editor.State{Buffer: editor.NewBuffer(text), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.SentRequestSnapshot()}
		}
		requestCodeEditor(s.reader).Style(uikit.FillHeight(fillTextHeight))
	case 2:
		s.compareSource(*r, &a.diffSplit)
	case 1:
		uikit.Input(bindField(&s.ignore)).Placeholder(locales.IgnoreTopLevelResponseJson()).Label(locales.IgnoreJsonKeys()).
			OnChange(act(func() { s.comparison.diffPart = "" }))
		uikit.Meta(locales.ComparisonOnlyOriginalSnapshotsRemain())
		// The keys to ignore filter the comparison as they are typed: the
		// tab is made once, so the panes follow the field below it.
		ui.DynamicOn(observeField(&s.ignore).Get, func(ignore string) {
			if left := s.record(cmp.Or(s.left, s.log.Baseline)); left != nil && left.ID != r.ID {
				s.comparison.compareRows(left.compared(ignore), r.compared(ignore), [2]string{fmt.Sprintf("Run #%d", left.ID), fmt.Sprintf("Run #%d", r.ID)}, &a.diffSplit, nil, nil)
			} else {
				uikit.EmptyState(locales.ChooseABaseline(), locales.ChooseAnotherRunAsLeft(), nil)
			}
		})
	default:
		if s.reader == nil {
			s.reader = &editor.State{Buffer: editor.NewBuffer(r.payloadText()), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.ExperimentResult()}
		}
		if len(r.Tests) > 0 {
			// The checks read as the runner's rows: a mark and the
			// assertion, with a failure's reason beneath it.
			ui.ScrollView().ScrollbarStyle(uikit.SmallScrollbar).Style(style.NoShrink(true), style.MaxHeight(160), style.Padding(uikit.SpaceM, uikit.SpaceL), style.Gap(uikit.SpaceS)).Children(func() {
				for _, result := range r.Tests {
					testResultRow(result, a.openTestDiff)
				}
			})
		}
		requestCodeEditor(s.reader).Style(uikit.FillHeight(fillTextHeight))
	}
}

// experimentRecordOutcome is a run's outcome line, or "" once it is gone.
func (a *app) experimentRecordOutcome(id int) string {
	if r := a.experiments.record(id); r != nil {
		return stateLabel(r.Outcome)
	}
	return ""
}
