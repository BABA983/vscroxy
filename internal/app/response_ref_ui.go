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

func (a *app) responseRefsView(t *ui.Theme, w *tokenLinkPreview) {
	uikit.Body(locales.ResponseReferenceSuggestions()).FontWeight(500)
	uikit.Hint(locales.ResponseReferencePreviewHint())
	if w.refError != "" {
		uikit.ErrorText(w.refError).MaxHeight(64)
	}
	if w.refApplied {
		uikit.Body(locales.ResponseReferenceApplied()).FontWeight(500)
		return
	}
	if p := w.refPlan; p != nil {
		uikit.Body(locales.ReviewResponseReferences()).FontWeight(500)
		uikit.Body(locales.ResponseReferenceExpression(p.Expression)).Wrap()
		names := make([]string, len(p.Consumers))
		for i, id := range p.Consumers {
			names[i] = id
			if at := slices.IndexFunc(a.requests, func(r savedRequest) bool { return r.ID == id }); at >= 0 {
				names[i] = a.requests[at].Name
			}
		}
		uikit.Body(locales.ConsumerRequestsLabel(strings.Join(names, ", "))).Wrap()
		uikit.Hint(locales.ExistingScriptsAreKeptClear())
		uikit.Checkbox(&w.refReviewed, locales.ReviewedResponseReferences())
		uikit.SecondaryButton(locales.BackToResponseReferences()).OnClick(func() {
			w.refPlan, w.refReviewed, w.refError = nil, false, ""
		})
		uikit.PrimaryButton(locales.ApplyResponseReferences()).Disabled(!w.refReviewed).OnClick(func() {
			if err := a.applyResponseRefs(w.refPlan); err != nil {
				w.refError = err.Error()
				return
			}
			w.refApplied, w.refPlan, w.refError = true, nil, ""
			a.done(locales.ResponseReferenceApplied())
		})
		return
	}
	if len(w.refAnalysis.Suggestions) == 0 {
		uikit.Body(locales.NoResponseReferencesFound())
		return
	}
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for i, suggestion := range w.refAnalysis.Suggestions {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(t.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Key("ref-"+strconv.Itoa(i)).Style(s.Padding(t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.BorderWidth(1), s.BorderColor(t.Border), s.Radius(uikit.RadiusPanel)).Children(func() {
			name := a.responseRefSourceName(suggestion.Source, w)
			uikit.Body(locales.ResponseReferenceSourceLabel(suggestion.Source, len(suggestion.Consumers))).FontWeight(500)
			uikit.Mono(responseRefExpression(name, suggestion.Path)).Wrap()
			uikit.Meta(locales.MaskedResponseValue(len(suggestion.token)))
			uikit.Meta(locales.ExactValueMatchTokenCapture())
			uikit.SecondaryButton(locales.PreviewResponseReference()).OnClick(func() {
				p, err := a.planResponseRefs(w, i)
				if err != nil {
					w.refError = err.Error()
					return
				}
				w.refPlan, w.refIndex, w.refReviewed, w.refError = p, i, false, ""
			})
		})
	}
}
