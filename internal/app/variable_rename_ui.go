package app

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/fuzzy"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// renameModal is VS Code's rename box followed by its bulk-edit preview. The
// preview is built from a snapshot of the library: unchecking a row is enough
// to leave that byte alone when Apply runs.
func (a *app) renameModal(t *ui.Theme) {
	s := &a.variableRename
	uikit.Modal(bindField(&s.open), locales.RenameVariable(), func() {
		ui.Show(observeField(&s.preview).Get, func() {
			a.bulkPreviewDialog(t, &s.bulkPreviewState, locales.RenameVariable(),
				locales.RenameVariableIn(s.target.Name, s.target.Scope.label()),
				func() {
					uikit.Hint(locales.VariableScopeExplanation())
					if s.target.Scope.Kind == "Environment" {
						uikit.Hint(locales.OtherEnvironmentDefinitions())
					}
				},
				func(checked int) {
					uikit.DialogFooter().Children(func() {
						uikit.SecondaryButton(locales.Back()).OnClick(act(func() {
							s.preview, s.problem, s.warning = false, "", ""
						}))
						ui.Spacer()
						uikit.SecondaryButton(locales.Cancel()).OnClick(act(func() { s.open = false }))
						uikit.PrimaryButton(locales.ApplyRename()).
							Disabled(s.warning != "" || checked == 0).
							OnClick(act(func() { a.applyVariableRename() }))
					})
				})
		}, func() {
			uikit.DialogColumn(uikit.DialogSmall).Children(func() {
				uikit.DialogTitle(locales.RenameVariable())
				uikit.Meta(derive(func() string { return locales.RenameVariableIn(s.target.Name, s.target.Scope.label()) }).Get)
				ui.Form(func() {
					uikit.FormRow(locales.NewVariableName(), "", observeField(&s.problem).Get, func() {
						uikit.Input(bindField(&s.input)).Label(locales.NewVariableName()).Style(style.Width(style.Fill))
					})
				})
				uikit.Hint(locales.VariableScopeExplanation())
				uikit.DialogFooter().Children(func() {
					uikit.SecondaryButton(locales.Cancel()).OnClick(act(func() { s.open = false }))
					uikit.PrimaryButton(locales.ReviewRename()).OnClick(act(a.prepareVariableRename))
				})
			})
		})
	})
}

// referencesModal is the References view: one group per request or scope,
// one group per field within it, with the matching line shown in place.
func (a *app) referencesModal(t *ui.Theme) {
	c := ui.Current()
	s := &a.variableRefs
	height := c.Size()
	uikit.Modal(bindField(&s.open), locales.FindAllReferences(), func() {
		uikit.DialogColumn(uikit.DialogLarge).Style(style.Height(func() float32 { return min(620, height.Get().Height-80) })).Children(func() {
			if s.impact {
				uikit.DialogTitle(locales.VariableImpact())
			} else {
				uikit.DialogTitle(locales.FindAllReferences())
			}
			uikit.Meta(locales.ReferencesOf(s.target.Name, s.target.Scope.label()))
			if s.impact {
				uikit.Hint(locales.VariableImpactHint())
			}
			uikit.Caption(locales.ReferenceCount(len(s.matches)))
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
				if len(s.matches) == 0 {
					uikit.Meta(locales.NoVariableUses())
					return
				}
				resource, field := "", ""
				// The matches are the snapshot the view opened with; they do
				// not change while it shows.
				for i := range s.matches {
					m := s.matches[i]
					if m.Resource != resource {
						resource, field = m.Resource, ""
						ui.Row().Key("ref-resource-"+resource).Style(style.Height(uikit.HeightRow), style.Width(style.Fill), style.Align(style.Center)).Children(func() {
							uikit.BodyStrong(m.Resource).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
						})
					}
					if m.Field != field {
						field = m.Field
						ui.Row().Key(fmt.Sprintf("ref-field-%s-%s", resource, field)).Style(style.Height(uikit.HeightControlSmall), style.Width(style.Fill)).Children(func() {
							uikit.Meta(field).Style(style.SingleLine(true))
						})
					}
					a.variableReferenceRow(t, i, m)
				}
			})
			uikit.DialogFooter().Children(func() {
				uikit.SecondaryButton(locales.Close()).OnClick(act(func() { s.open = false }))
			})
		})
	})
}

func (a *app) variableReferenceRow(t *ui.Theme, i int, m variableMatch) {
	open := func() { a.openVariableMatch(m) }
	row := ui.Row().Key(fmt.Sprintf("variable-reference-%d", i)).Style(style.Height(uikit.HeightRow), style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Padding(0, t.Space(uikit.SpaceM)), style.Align(style.Center),
		style.Hover(style.Background(uikit.WashHover)),
		style.When(observeValue(func() bool { return i == a.variableRefs.current }).Get, style.Background(uikit.WashChosen), style.Hover(style.Background(uikit.WashChosen)))).Role(ui.RoleButton)
	row.OnClick(act(open))
	row.Children(func() {
		ui.Row().Style(style.Width(40), style.NoShrink(true), style.Justify(style.End)).Children(func() {
			if m.Line > 0 {
				uikit.Meta(strconv.Itoa(m.Line)).Style(style.FontFeatures("tnum"))
			}
		})
		ui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() { variableMatchLine(m) })
		uikit.Meta(m.ScopeLabel).Style(style.Width(160), style.SingleLine(true), style.Ellipsis("…"), style.Shrink(0))
	})
}

// variableMatchLine draws the matching line around the variable, with the
// name highlighted as a Search result highlights its match. Two matches on a
// long script line show different windows instead of the same clipped head.
func variableMatchLine(m variableMatch) ui.Element {
	c := ui.Current()
	size := uikit.Scaled(uikit.TextData)
	label := locales.OpenVariableReference(m.Field)
	if m.Kind == "definition" || m.LineText == "" {
		return ui.Row().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			uikit.DataMeta("{{"+m.Text+"}}").Style(style.Font(uikit.FontMono), style.FontSize(size), style.SingleLine(true))
		})
	}
	lineStart := strings.LastIndexAny(m.Text[:min(m.Start, len(m.Text))], "\r\n") + 1
	start := utf8.RuneCountInString(m.Text[lineStart:m.Start])
	end := start + utf8.RuneCountInString(m.Text[m.Start:m.End])
	runes := []rune(m.LineText)
	from := max(0, start-24)
	to := min(len(runes), end+24)
	spans := make([]ui.Span, 0, 4)
	if from > 0 {
		spans = append(spans, ui.Span{Text: "…", Style: style.Of(style.FontSize(size), style.TextColor(uikit.Colors(ui.Untrack(c.Theme)).Faint))})
	}
	spans = append(spans, paletteSpans(string(runes[from:to]), []fuzzy.Match{{Start: start - from, End: end - from}},
		paletteHighlightInk(true), size)...)
	if to < len(runes) {
		spans = append(spans, ui.Span{Text: "…", Style: style.Of(style.FontSize(size), style.TextColor(uikit.Colors(ui.Untrack(c.Theme)).Faint))})
	}
	return ui.Spans(spans).Style(style.Font(uikit.FontMono), style.FontSize(size), style.Grow(1), style.MinWidth(0), style.SingleLine(true)).Label(label)
}

// revealVariableMatch asks the editor built for a click to select the range.
// It runs at the end of the frame, after a tab switch has built its editors.
func (a *app) revealVariableMatch() {
	r := a.variableRefs.reveal
	if r.owner == "" {
		return
	}
	switch r.owner {
	case "saved", "document":
		d := a.requestDocument
		if d == nil || r.owner == "saved" && d.savedKey != r.key || r.owner == "document" && d.debugKey != r.key {
			a.variableRefs.reveal = variableReveal{}
			return
		}
		ref, found := variableDocumentField(d, r.code)
		start, end, ok := editorRange(r.name, r.start, r.end)
		if !found || !ok || !r.revision.matches(d, r.code, ref, r.name) {
			break
		}
		if ref.state != nil {
			ref.state.Select(start, end)
			if el := d.unicodeHandle(r.code); el.Valid() {
				el.Focus()
			}
		} else if input := a.fieldInput(d, ref.text); input != nil {
			input.element.Focus()
			input.selectRange(utf8.RuneCountInString(r.name[:r.start]), utf8.RuneCountInString(r.name[:r.end]))
		} else if field := d.unicodeHandle(r.code); field.Valid() {
			field.Focus()
		} else if !r.posted && ui.Current() != nil {
			// A newly opened tab builds its dynamic fields after this pass.
			a.variableRefs.reveal.posted = true
			ui.Current().Post(a.revealVariableMatch)
			return
		}
	case "folder", folderDefinitionOwner:
		if a.folderUI.draft.Path != r.key {
			return
		}
		if r.code == "row" {
			a.folderUI.tab = 2
		} else {
			a.folderUI.tab = variableFolderTabForCode(r.code)
		}
	case "env-initial", "env-current", "global-initial", "global-current":
		a.varsGlobals = strings.HasPrefix(r.owner, "global")
	}
	a.variableRefs.reveal = variableReveal{}
	a.invalidate()
}

func variableTabForCode(code string) int {
	switch {
	case code == problemFieldBody, code == "graphql-query", code == "graphql-vars",
		code == "body-file", strings.HasPrefix(code, "form-"):
		return composeTabBody
	case code == problemFieldPre, code == problemFieldPost:
		return composeTabScripts
	case code == problemFieldHeaderRaw || strings.HasPrefix(code, "header-"):
		return composeTabHeaders
	case strings.HasPrefix(code, "auth:"):
		return composeTabAuth
	case code == problemFieldDescription:
		return composeTabDocs
	case strings.HasPrefix(code, "path-"), code == problemFieldURL:
		return composeTabParams
	default:
		return composeTabHeaders
	}
}

func variableFolderTabForCode(code string) int {
	switch {
	case code == problemFieldDescription:
		return 3
	case code == problemFieldPre, code == problemFieldPost:
		return 1
	default:
		return 0
	}
}
