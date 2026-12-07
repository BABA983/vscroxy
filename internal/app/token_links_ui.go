package app

import (
	"context"
	"encoding/json/v2"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A preview owns immutable capture snapshots. Neither closing it nor a newer
// analysis may let an older worker publish into the current view.
type tokenLinkPreview struct {
	open, busy bool
	id         string
	expires    time.Time
	valid      bool
	visible    bool
	cancel     context.CancelFunc
	flows      []flow
	analysis   tokenAnalysis
	problem    string
	config     tokenLinkConfig
	active     int
	plan       *tokenLinkPlan
	applyError string
	reviewed   bool
	applied    bool
	// Response reference suggestions are read-only until a reviewed plan is
	// applied. They never hold a value the UI paints or persists.
	refAnalysis responseRefAnalysis
	refIndex    int
	refPlan     *responseRefPlan
	refReviewed bool
	refApplied  bool
	refError    string
}

func (a *app) tokenLinkScope() []flow {
	if a.chosen.Len() > 1 {
		return a.selectedFlows()
	}
	flows := slices.DeleteFunc(slices.Clone(a.flows), func(f flow) bool { return f.kind != "" })
	slices.SortFunc(flows, func(x, y flow) int { return y.id - x.id })
	return flows[:min(len(flows), 200)]
}

func (a *app) openTokenLinks(flows []flow) {
	a.startTokenLinks(flows, true)
}

func (a *app) startTokenLinks(flows []flow, visible bool) *tokenLinkPreview {
	if old := a.tokenLinks; old != nil && old.cancel != nil {
		old.close()
	}
	w := &tokenLinkPreview{id: uuid.New().String(), expires: time.Now().Add(10 * time.Minute), valid: true, visible: visible, open: visible, busy: true, flows: slices.Clone(flows), config: tokenLinkConfig{Environment: a.activeEnv, Variable: "linked_token"}}
	if s := a.collectionRecording; s != nil {
		w.config.Collection, w.config.Environment = s.Collection, s.Environment
	}
	a.tokenLinks = w
	for i := range w.flows {
		f := &w.flows[i]
		f.reqHeader, f.respHeader = f.reqHeader.Clone(), f.respHeader.Clone()
		// The detectors read the body under a byte budget; examples and
		// trailers are not evidence for a response reference.
		f.reqTrailer, f.resTrailer = nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	w.cancel = cancel
	win := a.win
	snapshots := w.flows
	work := func() {
		result, err := recognizeTokenLinks(ctx, snapshots)
		refs, refErr := recognizeResponseRefs(ctx, snapshots)
		cancel()
		finish := func() {
			if a.tokenLinks != w || !w.valid {
				return
			}
			w.busy, w.analysis, w.refAnalysis = false, result, refs
			if err != nil {
				w.problem = err.Error()
			}
			if refErr != nil {
				w.refError = refErr.Error()
			}
		}
		if win == nil {
			finish()
		} else {
			win.Update(finish)
		}
	}
	if win == nil {
		work()
	} else {
		go guarded(func() { work() })
	}
	return w
}

func (w *tokenLinkPreview) close() {
	w.open, w.valid = false, false
	w.cancel()
	w.flows, w.analysis, w.plan = nil, tokenAnalysis{}, nil
	w.refAnalysis, w.refPlan = responseRefAnalysis{}, nil
}

func (a *app) tokenLinksModal(t *ui.Theme) {
	c := ui.Current()
	w := a.tokenLinks
	if w == nil || !w.open {
		return
	}
	if !time.Now().Before(w.expires) {
		w.close()
		return
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	uikit.Modal(&w.open, locales.TokenLinks(), func() {
		uikit.DialogColumn(820).Height(min(560, height-80)).Children(func() {
			uikit.DialogTitle(locales.TokenLinks())
			uikit.Hint(locales.TokenLinksSelected(len(w.flows)))
			uikit.Hint(locales.EvidenceNotProofOfAuthentication())
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceL)), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
				if w.busy {
					uikit.Spinner(locales.AnalyzingCompleteJsonResponses())
					uikit.Body(locales.AnalyzingCompleteJsonResponses())
					return
				}
				if w.problem != "" {
					uikit.Callout(uikit.CalloutDanger, w.problem, nil)
					return
				}
				if w.applied && !w.refApplied {
					uikit.Body(locales.TokenLinkApplied()).FontWeight(500)
					uikit.Hint(locales.SelectTheTargetEnvironmentThen())
					return
				}
				if p := w.plan; p != nil {
					uikit.Body(locales.ReviewGeneratedChanges()).FontWeight(500)
					uikit.Body(locales.SourceRequestLabel(p.Source))
					uikit.Body(locales.ConsumerRequestsLabel(strings.Join(p.Consumers, ", "))).Wrap()
					uikit.Body(locales.EnvironmentNewCurrent(p.Environment, p.Variable))
					uikit.Hint(locales.ExistingScriptsAreKeptClear())
					uikit.Hint(locales.NativeSourceBindingClearsThe())
					uikit.Hint(locales.CurrentIsPlaintextLocalStorage())
					for _, script := range []struct{ label, text string }{{"Source · pre-request", p.SourcePre}, {"Source · post-response", p.SourcePost}, {"Consumers · pre-request", p.ConsumerPre}} {
						uikit.Body(script.label).FontWeight(500)
						uikit.Mono(script.text).Wrap()
					}
					uikit.Checkbox(&w.reviewed, locales.ReviewedScriptAndCredentialChanges())
					return
				}
				if len(w.analysis.Links) == 0 {
					uikit.Body(locales.NoUnambiguousTokenLinksFound())
					uikit.Hint(locales.SelectALoginResponseAnd())
				}
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i, link := range w.analysis.Links {
					// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Key(i).Style(style.Padding(t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.BorderWidth(1), style.BorderColor(t.Border), style.Radius(uikit.RadiusPanel)).Children(func() {
						uikit.Body(locales.TokenLinkRow(link.Source, len(link.Consumers))).FontWeight(500)
						path, _ := json.Marshal(link.Path)
						uikit.Mono(locales.JsonPathSegments(string(path))).Wrap()
						ids := make([]string, len(link.Consumers))
						for j, id := range link.Consumers {
							ids[j] = "#" + strconv.Itoa(id)
						}
						uikit.Body(locales.ConsumersLabel(strings.Join(ids, ", "))).Wrap()
						uikit.Meta(locales.ExactValueMatchTokenCapture())
						if len(w.analysis.Links) > 1 {
							uikit.SecondaryButton(locales.SelectTokenLink(i + 1)).Disabled(w.active == i).OnClick(func() { w.active = i })
						}
					})
				}
				if w.analysis.Skipped > 0 {
					uikit.Hint(locales.TokenLinksSkipped(w.analysis.Skipped))
				}
				a.responseRefsView(t, w)
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if len(w.analysis.Links) > 0 {
					uikit.Body(locales.ApplyToSavedRequests()).FontWeight(500)
					uikit.Hint(locales.SaveTheSourceAndConsumers())
					ui.Field(locales.CollectionFolder(), func() {
						uikit.Select(&w.config.Collection, a.collectionNames()).Label(locales.TokenLinkCollection())
					})
					ui.Field(locales.Environment(), func() { uikit.Select(&w.config.Environment, a.envNames()).Label(locales.TokenLinkEnvironment()) })
					ui.Field(locales.NewLocalCurrentVariable(), func() { uikit.Input(&w.config.Variable).Label(locales.TokenLinkVariable()) })
				}
			})
			if w.applyError != "" {
				uikit.ErrorText(w.applyError).MaxHeight(64)
			}
			uikit.DialogFooter().Children(func() {
				state := locales.PreviewOnlyNothingChanged()
				if w.applied || w.refApplied {
					state = locales.SavedNoRequestsSent()
				} else if w.plan != nil && w.plan.reserved {
					state = locales.PrivateSlotSavedReview()
				}
				uikit.Meta(state).Grow(1).MinWidth(0)
				uikit.SecondaryButton(locales.CloseTokenLinks()).OnClick(w.close)
				if !w.busy && w.problem == "" && !w.applied && len(w.analysis.Links) > 0 {
					if w.plan == nil {
						uikit.PrimaryButton(locales.ReviewTokenLinkChanges()).OnClick(func() {
							p, err := a.planTokenLink(w, w.active, w.config)
							if err != nil {
								w.applyError = err.Error()
							} else {
								w.plan, w.applyError, w.reviewed = p, "", false
							}
						})
					} else {
						uikit.SecondaryButton(locales.BackToTokenEvidence()).OnClick(func() { w.plan, w.applyError, w.reviewed = nil, "", false })
						uikit.PrimaryButton(locales.ApplyTokenLink()).Disabled(!w.reviewed).OnClick(func() {
							if err := a.applyTokenLink(w.plan); err != nil {
								w.applyError = err.Error()
								return
							}
							w.applied, w.plan, w.applyError = true, nil, ""
							a.done(locales.TokenLinkSavedRunThe())
						})
					}
				}
			})
		})
	})
	if !w.open {
		w.close()
	}
}
