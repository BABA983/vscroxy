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

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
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
	wire                             int
	revealVars                       bool
	records                          ui.ListState
	changed                          time.Time
	jobs                             chan experimentLog
	results                          chan error
	writer                           sync.WaitGroup
	notify                           func()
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
	for _, draft := range log.Drafts {
		draft = restoreExperimentDraft(draft)
		a.addDocument(draft.Value, draft.SavedKey)
		a.baseline = draft.Baseline
		if draft.Key != "" {
			a.debugKey = draft.Key
		}
		a.setDebugSource(draft.Source)
	}
	if len(a.documents) > 0 {
		a.activateDocument(a.documents[min(max(log.Active, 0), len(a.documents)-1)])
	}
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
	c := ui.Current()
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
			// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
			c.After(500 * time.Millisecond)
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
	a.experimentID, a.response, a.composeTests, a.composeResult = r.ID, r.response(), slices.Clone(r.Tests), r.Summary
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

func (a *app) experimentsModal(t *ui.Theme) {
	s := &a.experiments
	if !s.open {
		return
	}
	title := locales.RunsPage()
	if s.scope != nil {
		title = locales.TitleSource(title)
	} else if s.draftKey != "" {
		title = locales.TitleDraft(title)
	}
	uikit.Modal(&s.open, title, func() { a.experimentsView(t, false) })
}

// The retained-run reader is shared by the resource page and scoped history.
func (a *app) experimentsView(t *ui.Theme, inline bool) {
	c := ui.Current()
	s := &a.experiments
	if selected := s.record(s.picked); selected == nil || !s.includes(*selected) {
		s.picked = 0
		for _, r := range s.log.Records {
			if s.includes(r) {
				s.pick(r.ID)
				break
			}
		}
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width, height := c.Size()
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	panel := ui.Column().Style(style.Gap(t.Space(uikit.SpaceM)))
	if inline {
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .FillWidth is an attribute now: put s.FillWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
		panel.Grow(1).FillWidth().MinHeight(0).Padding(t.Space(uikit.SpaceL))
	} else {
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Width(min(1200, width-80)).Height(height - 100)
	}
	panel.Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Height(uikit.HeightTabs), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
			title := locales.RunsPage()
			if s.scope != nil {
				title = locales.TitleSource(title)
			} else if s.draftKey != "" {
				title = locales.TitleDraft(title)
			}
			uikit.DialogTitle(title).Grow(1)
			uikit.Tip(uikit.Glyph(infoIcon).TextColor(t.TextMuted), locales.PrivateLocalSnapshotsMayContain())
			if uikit.SecondaryButton(locales.ClearHistory()).Disabled(s.readOnly || len(s.log.Records) == 0).Clicked() {
				s.clearing = true
			}
			if uikit.SecondaryButton(locales.Close()).Clicked() {
				s.open = false
				if inline {
					a.showRequestWorkspace()
				}
			}
		})
		if s.problem != "" {
			uikit.Callout(uikit.CalloutDanger, s.problem, nil)
		}
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
			historyFilters(&s.status, &s.sourceFilter)
		})
		visible := make([]experimentRecord, 0, len(s.log.Records))
		for _, r := range s.log.Records {
			if s.includes(r) {
				visible = append(visible, r)
			}
		}
		selected := 0
		for i, r := range visible {
			if r.ID == s.picked {
				selected = i
				break
			}
		}
		s.records.Selected = &selected
		s.records.Key = func(i int) any { return visible[i].ID }
		s.records.Label = func(i int) string { return locales.ExperimentNumber(visible[i].ID) }
		// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Grow(1), style.MinHeight(0), style.BorderWidth(1), style.BorderColor(t.Border), style.Radius(uikit.RadiusControl), style.Align(style.Stretch)).Children(func() {
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(style.Width(220), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceXS)), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
				a.debugDrafts()
				if len(visible) == 0 {
					uikit.Hint(locales.SendARequestToRecord())
				}
				uikit.DataList(&s.records, len(visible), func(row ui.ListRow) {
					r := visible[row.Index]
					label := fmt.Sprintf("#%d · %s", r.ID, r.At.Local().Format("01-02 15:04:05"))
					if r.ID == s.log.Baseline {
						label += " · " + locales.Baseline()
					}
					// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					uikit.ContextMenu(uikit.Tip(ui.Column().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM))).Children(func() {
						uikit.Caption(label).FontFeatures("tnum").SingleLine()
						uikit.Meta(r.Summary).SingleLine()
					}), r.Draft.Method+" "+r.Draft.URL+"\n"+r.Summary),
						func(m *ui.Menu) { actionMenu(m, a.runCompareActions(runTarget(r))) })
				}).FillWidth()
				if selected >= 0 && selected < len(visible) && visible[selected].ID != s.picked {
					s.pick(visible[selected].ID)
				}
			})
			ui.Divider()
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Padding(t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				r := s.record(s.picked)
				if r == nil {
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
					}
					if s.scope != nil {
						f := s.scope.Exchange.flow()
						uikit.Tip(uikit.Body(locales.SourceNumber(f.id, f.method, f.url, f.status)).FontFeatures("tnum").SingleLine(), f.url)
						if s.reader == nil {
							s.reader = &editor.State{Buffer: editor.NewBuffer(f.body(true)), ReadOnly: true, Label: locales.SourceSnapshotLabel(), NoScrollPastEnd: true}
						}
						requestCodeEditor(s.reader)
					}
					return
				}
				uikit.Tip(uikit.Body(locales.RunDraft(r.ID, r.Draft.Method, r.Draft.URL)).FontFeatures("tnum").FontWeight(500).SingleLine(), r.Draft.URL)
				uikit.Meta(locales.ExperimentEnvironment(r.Summary, cmp.Or(r.Environment, locales.NoneLower()))).FontFeatures("tnum")
				if r.Outcome != "" {
					uikit.Meta(r.Outcome)
				}
				origin := slices.IndexFunc(a.documents, func(d *requestDocument) bool { return r.DraftKey != "" && d.debugKey == r.DraftKey })
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Wrap(true), style.Align(style.Center)).Children(func() {
					if uikit.PrimaryButton(locales.OpenAsDraft()).Clicked() {
						a.openRecord(*r)
						s.open = false
					}
					if uikit.SecondaryButton(locales.SetBaseline()).Clicked() {
						s.log.Baseline, s.left = r.ID, r.ID
						s.persist()
					}
					uikit.MoreMenu(locales.RunActions(), func(m *ui.Menu) {
						var items []action
						items = append(items,
							do("run.trace", locales.TraceSource(), func() { a.openDebugHistory(r.Source) }).
								when(r.Source != nil, locales.NoSource()).in("open"),
							do("run.origin", locales.OpenOriginatingDraft(), func() {
								d := a.documents[origin]
								a.activateDocument(d)
								s.open = false
								d.urlInput.Focus()
							}).when(origin >= 0, locales.OriginTabClosed()).in("open"),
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
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
					uikit.Input(&s.note).Label(locales.ExperimentNote()).Placeholder(locales.WhatDidThisAttemptTest()).Grow(1)
					if uikit.SecondaryButton(locales.SaveNote()).Clicked() {
						r.Note = s.note
						s.persist()
					}
				})
				a.debugWire(*r)
				uikit.TabStrip(func() {
					if uikit.Tabs(&s.tab, "", locales.RecordedResult(), locales.CompareRuns(), locales.CompareSource(), locales.SentRequest(), locales.Console(), locales.Variables()).Gap(0).Changed() {
						s.reader = nil
					}
				}).Height(uikit.HeightTabs).FillWidth()
				if s.tab == 5 {
					uikit.Meta(locales.ReferencedValuesAfterPreScript())
					if r.Variables == nil {
						uikit.Caption(locales.NoVariableSnapshotRetainedOlder())
					}
					a.variableRows(r.Variables, &s.revealVars, nil)
					return
				}
				if s.tab == 4 {
					runConsole(r.Console)
					return
				}
				if s.tab == 3 {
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
					requestCodeEditor(s.reader)
					return
				}
				if s.tab == 2 {
					s.compareSource(*r, &a.diffSplit)
					return
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if s.tab == 1 {
					if uikit.Input(&s.ignore).Label(locales.IgnoreJsonKeys()).Placeholder(locales.IgnoreTopLevelResponseJson()).Changed() {
						s.comparison.diffPart = ""
					}
					uikit.Meta(locales.ComparisonOnlyOriginalSnapshotsRemain())
					if left := s.record(cmp.Or(s.left, s.log.Baseline)); left != nil && left.ID != r.ID {
						s.comparison.compare(left.compared(s.ignore), r.compared(s.ignore), [2]string{fmt.Sprintf("Run #%d", left.ID), fmt.Sprintf("Run #%d", r.ID)}, &a.diffSplit, nil, nil)
					} else {
						uikit.EmptyState(locales.ChooseABaseline(), locales.ChooseAnotherRunAsLeft(), nil)
					}
				} else {
					if s.reader == nil {
						s.reader = &editor.State{Buffer: editor.NewBuffer(r.payloadText()), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.ExperimentResult()}
					}
					if len(r.Tests) > 0 {
						// The checks read as the runner's rows: a mark and the
						// assertion, with a failure's reason beneath it.
						// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.ScrollView().Style(style.NoShrink(true), style.MaxHeight(160), style.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
							for _, result := range r.Tests {
								testResultRow(result, a.openTestDiff)
							}
						})
					}
					requestCodeEditor(s.reader)
				}
			})
		})
	})
	if result := uikit.ConfirmDialog(&s.clearing, uikit.ConfirmOptions{
		Title:         locales.ClearHistory2(),
		Message:       locales.ThisRemovesTheRetainedRuns(),
		Severity:      uikit.SeverityDanger,
		Primary:       locales.ClearRecords(),
		Cancel:        locales.Cancel(),
		PrimaryDanger: true,
	}); result != uikit.ConfirmNone {
		s.clearing = false
		if result == uikit.ConfirmPrimary {
			s.log.clearSpill()
			s.log.Records = nil
			s.log.Baseline = 0
			s.picked = 0
			s.left = 0
			s.reader = nil
			if a.compare.selected.kind == "run" {
				a.compare.selected = compareTarget{}
			}
			s.persist()
		}
	}
}
