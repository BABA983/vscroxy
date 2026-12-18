package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// responseRefStage is the one section the suggestions view shows: the
// analysis has no suggestions, the suggestions are offered, a plan is under
// review, or the plan was applied.
type responseRefStage int

const (
	responseRefsEmpty responseRefStage = iota
	responseRefsOffered
	responseRefsReviewing
	responseRefsApplied
)

// responseRefSourceName names the saved source request by its current label.
// The label is only how the reference is written; resolution settles it to
// the request ID before reading a response.
func (a *app) responseRefSourceName(flowID int, w *tokenLinkPreview) string {
	at := slices.IndexFunc(w.flows, func(f flow) bool { return f.id == flowID })
	if at < 0 {
		return fmt.Sprintf("#%d", flowID)
	}
	matches := a.matchingRequestsWithVars(w.flows[at], a.activeVars())
	if len(matches) == 1 {
		return matches[0].Name
	}
	return fmt.Sprintf("#%d", flowID)
}

// responseRefsView is the response reference part of the token link dialog.
// The analysis, a plan and its application arrive while the dialog stays
// open, so the part it shows is keyed on the stage and the texts follow the
// model; the analysis itself is fixed once it is shown.
func (a *app) responseRefsView(t *ui.Theme, w *tokenLinkPreview) {
	uikit.Body(locales.ResponseReferenceSuggestions()).Style(s.FontWeight(uikit.WeightMedium))
	uikit.Hint(locales.ResponseReferencePreviewHint())
	ui.Show(observeValue(func() bool { return w.refError != "" }).Get, func() {
		uikit.ErrorText(observeField(&w.refError).Get).Style(s.MaxHeight(64))
	})
	ui.DynamicOn(derive(func() responseRefStage {
		switch {
		case w.refApplied:
			return responseRefsApplied
		case w.refPlan != nil:
			return responseRefsReviewing
		case len(w.refAnalysis.Suggestions) == 0:
			return responseRefsEmpty
		default:
			return responseRefsOffered
		}
	}).Get, func(stage responseRefStage) {
		switch stage {
		case responseRefsApplied:
			uikit.Body(locales.ResponseReferenceApplied()).Style(s.FontWeight(uikit.WeightMedium))
		case responseRefsReviewing:
			a.responseRefPlanView(w)
		case responseRefsEmpty:
			uikit.Body(locales.NoResponseReferencesFound())
		default:
			a.responseRefSuggestions(t, w)
		}
	})
}

// responseRefPlanView reviews one plan: what it will write and to which
// requests, and the one confirmation that applies it.
func (a *app) responseRefPlanView(w *tokenLinkPreview) {
	p := w.refPlan
	uikit.Body(locales.ReviewResponseReferences()).Style(s.FontWeight(uikit.WeightMedium))
	uikit.Body(locales.ResponseReferenceExpression(p.Expression)).Style(s.Wrap(true))
	names := make([]string, len(p.Consumers))
	for i, id := range p.Consumers {
		names[i] = id
		if at := slices.IndexFunc(a.requests, func(r savedRequest) bool { return r.ID == id }); at >= 0 {
			names[i] = a.requests[at].Name
		}
	}
	uikit.Body(locales.ConsumerRequestsLabel(strings.Join(names, ", "))).Style(s.Wrap(true))
	uikit.Hint(locales.ExistingScriptsAreKeptClear())
	uikit.Checkbox(bindField(&w.refReviewed), locales.ReviewedResponseReferences())
	uikit.SecondaryButton(locales.BackToResponseReferences()).OnClick(act(func() {
		w.refPlan, w.refReviewed, w.refError = nil, false, ""
	}))
	uikit.PrimaryButton(locales.ApplyResponseReferences()).Disabled(observeValue(func() bool { return !w.refReviewed }).Get).OnClick(act(func() {
		if err := a.applyResponseRefs(w.refPlan); err != nil {
			w.refError = err.Error()
			return
		}
		w.refApplied, w.refPlan, w.refError = true, nil, ""
		a.done(locales.ResponseReferenceApplied())
	}))
}

// responseRefSuggestions offers each masked response value the analysis found,
// one card each, and previews the changes it would make.
func (a *app) responseRefSuggestions(t *ui.Theme, w *tokenLinkPreview) {
	for i, suggestion := range w.refAnalysis.Suggestions {
		name := a.responseRefSourceName(suggestion.Source, w)
		ui.Column().Key("ref-"+strconv.Itoa(i)).Style(
			s.Padding(t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)),
			s.BorderWidth(1), s.BorderColor(uikit.P.Border), s.Radius(uikit.RadiusPanel),
		).Children(func() {
			uikit.Body(locales.ResponseReferenceSourceLabel(suggestion.Source, len(suggestion.Consumers))).Style(s.FontWeight(uikit.WeightMedium))
			uikit.Mono(responseRefExpression(name, suggestion.Path)).Style(s.Wrap(true))
			uikit.Meta(locales.MaskedResponseValue(len(suggestion.token)))
			uikit.Meta(locales.ExactValueMatchTokenCapture())
			uikit.SecondaryButton(locales.PreviewResponseReference()).OnClick(act(func() {
				p, err := a.planResponseRefs(w, i)
				if err != nil {
					w.refError = err.Error()
					return
				}
				w.refPlan, w.refIndex, w.refReviewed, w.refError = p, i, false, ""
			}))
		})
	}
}
