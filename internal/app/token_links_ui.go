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

// tokenLinkStage is what the token-link dialog shows: the analysis still
// running, a failure, the plan applied, the plan to review, or the evidence
// to choose a link from. The dialog remakes its body only as the stage
// changes, so the fields it holds keep the focus while the reader fills them.
type tokenLinkStage int

const (
	tokenLinksBusy tokenLinkStage = iota
	tokenLinksFailed
	tokenLinksApplied
	tokenLinksReview
	tokenLinksEvidence
)

func (w *tokenLinkPreview) stage() tokenLinkStage {
	switch {
	case w.busy:
		return tokenLinksBusy
	case w.problem != "":
		return tokenLinksFailed
	case w.applied && !w.refApplied:
		return tokenLinksApplied
	case w.plan != nil:
		return tokenLinksReview
	default:
		return tokenLinksEvidence
	}
}

func (a *app) tokenLinksModal(t *ui.Theme) {
	size := ui.Current().Size()
	ui.DynamicOn(observeValue(func() *tokenLinkPreview { return a.tokenLinks }).Get, func(w *tokenLinkPreview) {
		if w == nil {
			return
		}
		open := bindField(&w.open)
		// Dismissing the dialog drops the preview's captures with it.
		ui.Watch(open.Get, func(v, prev bool) {
			if prev && !v {
				w.close()
			}
		})
		// The evidence outlives a dialog nobody closed: it goes at its
		// expiry, as the next analysis takes its place.
		ui.Current().After(time.Until(w.expires), func() {
			w.close()
			changed()
		})
		uikit.Modal(open, locales.TokenLinks(), func() {
			uikit.DialogColumn(820).Style(style.Height(func() float32 { return min(560, size.Get().Height-80) })).Children(func() {
				uikit.DialogTitle(locales.TokenLinks())
				uikit.Hint(locales.TokenLinksSelected(len(w.flows)))
				uikit.Hint(locales.EvidenceNotProofOfAuthentication())
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Gap(t.Space(uikit.SpaceL)), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
					ui.DynamicOn(derive(w.stage).Get, func(stage tokenLinkStage) {
						switch stage {
						case tokenLinksBusy:
							uikit.Spinner(locales.AnalyzingCompleteJsonResponses())
							uikit.Body(locales.AnalyzingCompleteJsonResponses())
						case tokenLinksFailed:
							uikit.Callout(uikit.CalloutDanger, w.problem, nil)
						case tokenLinksApplied:
							uikit.Body(locales.TokenLinkApplied()).Style(style.FontWeight(uikit.WeightMedium))
							uikit.Hint(locales.SelectTheTargetEnvironmentThen())
						case tokenLinksReview:
							a.tokenLinkReview(w)
						case tokenLinksEvidence:
							a.tokenLinkEvidence(t, w)
						}
					})
				})
				ui.Show(observeValue(func() bool { return w.applyError != "" }).Get, func() {
					uikit.ErrorText(observeField(&w.applyError).Get).Style(style.MaxHeight(64))
				})
				uikit.DialogFooter().Children(func() {
					uikit.Meta(derive(func() string {
						state := locales.PreviewOnlyNothingChanged()
						if w.applied || w.refApplied {
							state = locales.SavedNoRequestsSent()
						} else if w.plan != nil && w.plan.reserved {
							state = locales.PrivateSlotSavedReview()
						}
						return state
					}).Get).Style(style.Grow(1), style.MinWidth(0))
					uikit.SecondaryButton(locales.CloseTokenLinks()).OnClick(act(w.close))
					ui.Show(observeValue(func() bool { return !w.busy && w.problem == "" && !w.applied && len(w.analysis.Links) > 0 }).Get, func() {
						ui.Show(observeValue(func() bool { return w.plan == nil }).Get, func() {
							uikit.PrimaryButton(locales.ReviewTokenLinkChanges()).OnClick(act(func() {
								p, err := a.planTokenLink(w, w.active, w.config)
								if err != nil {
									w.applyError = err.Error()
								} else {
									w.plan, w.applyError, w.reviewed = p, "", false
								}
							}))
						}, func() {
							uikit.SecondaryButton(locales.BackToTokenEvidence()).OnClick(act(func() { w.plan, w.applyError, w.reviewed = nil, "", false }))
							uikit.PrimaryButton(locales.ApplyTokenLink()).Disabled(observeValue(func() bool { return !w.reviewed }).Get).OnClick(act(func() {
								if err := a.applyTokenLink(w.plan); err != nil {
									w.applyError = err.Error()
									return
								}
								w.applied, w.plan, w.applyError = true, nil, ""
								a.done(locales.TokenLinkSavedRunThe())
							}))
						})
					})
				})
			})
		})
	})
}

// tokenLinkReview shows the plan the dialog is about to apply.
func (a *app) tokenLinkReview(w *tokenLinkPreview) {
	p := w.plan
	if p == nil {
		return
	}
	uikit.Body(locales.ReviewGeneratedChanges()).Style(style.FontWeight(uikit.WeightMedium))
	uikit.Body(locales.SourceRequestLabel(p.Source))
	uikit.Body(locales.ConsumerRequestsLabel(strings.Join(p.Consumers, ", "))).Style(style.Wrap(true))
	uikit.Body(locales.EnvironmentNewCurrent(p.Environment, p.Variable))
	uikit.Hint(locales.ExistingScriptsAreKeptClear())
	uikit.Hint(locales.NativeSourceBindingClearsThe())
	uikit.Hint(locales.CurrentIsPlaintextLocalStorage())
	for _, script := range []struct{ label, text string }{{"Source · pre-request", p.SourcePre}, {"Source · post-response", p.SourcePost}, {"Consumers · pre-request", p.ConsumerPre}} {
		uikit.Body(script.label).Style(style.FontWeight(uikit.WeightMedium))
		uikit.Mono(script.text).Style(style.Wrap(true))
	}
	uikit.Checkbox(bindField(&w.reviewed), locales.ReviewedScriptAndCredentialChanges())
}

// tokenLinkEvidence lists the links found and, once one is chosen, the saved
// requests it would change.
func (a *app) tokenLinkEvidence(t *ui.Theme, w *tokenLinkPreview) {
	if len(w.analysis.Links) == 0 {
		uikit.Body(locales.NoUnambiguousTokenLinksFound())
		uikit.Hint(locales.SelectALoginResponseAnd())
	}
	for i, link := range w.analysis.Links {
		ui.Column().Key(i).Style(style.Padding(t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.BorderWidth(1), style.BorderColor(t.Border), style.Radius(uikit.RadiusPanel)).Children(func() {
			uikit.Body(locales.TokenLinkRow(link.Source, len(link.Consumers))).Style(style.FontWeight(uikit.WeightMedium))
			path, _ := json.Marshal(link.Path)
			uikit.Mono(locales.JsonPathSegments(string(path))).Style(style.Wrap(true))
			ids := make([]string, len(link.Consumers))
			for j, id := range link.Consumers {
				ids[j] = "#" + strconv.Itoa(id)
			}
			uikit.Body(locales.ConsumersLabel(strings.Join(ids, ", "))).Style(style.Wrap(true))
			uikit.Meta(locales.ExactValueMatchTokenCapture())
			if len(w.analysis.Links) > 1 {
				uikit.SecondaryButton(locales.SelectTokenLink(i + 1)).Disabled(observeValue(func() bool { return w.active == i }).Get).
					OnClick(act(func() { w.active = i }))
			}
		})
	}
	if w.analysis.Skipped > 0 {
		uikit.Hint(locales.TokenLinksSkipped(w.analysis.Skipped))
	}
	a.responseRefsView(t, w)
	if len(w.analysis.Links) > 0 {
		uikit.Body(locales.ApplyToSavedRequests()).Style(style.FontWeight(uikit.WeightMedium))
		uikit.Hint(locales.SaveTheSourceAndConsumers())
		ui.Field(locales.CollectionFolder(), func() {
			uikit.Select(bindField(&w.config.Collection), a.collectionNames()).Label(locales.TokenLinkCollection())
		})
		ui.Field(locales.Environment(), func() {
			uikit.Select(bindField(&w.config.Environment), a.envNames()).Label(locales.TokenLinkEnvironment())
		})
		ui.Field(locales.NewLocalCurrentVariable(), func() {
			uikit.Input(bindField(&w.config.Variable)).Label(locales.TokenLinkVariable())
		})
	}
}
