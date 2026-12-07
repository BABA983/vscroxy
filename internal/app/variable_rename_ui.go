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
	"github.com/egoist/mygo/ui/editor"
)

// renameModal is VS Code's rename box followed by its bulk-edit preview. The
// preview is built from a snapshot of the library: unchecking a row is enough
// to leave that byte alone when Apply runs.
func (a *app) renameModal(t *ui.Theme) {
	s := &a.variableRename
	if !s.open {
		return
	}
	uikit.Modal(&s.open, locales.RenameVariable(), func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !s.preview {
			uikit.DialogColumn(uikit.DialogSmall).Children(func() {
				uikit.DialogTitle(locales.RenameVariable())
				uikit.Meta(locales.RenameVariableIn(s.target.Name, s.target.Scope.label()))
				ui.Form(func() {
					uikit.FormRow(locales.NewVariableName(), "", s.problem, func() {
						uikit.Input(&s.input).Label(locales.NewVariableName()).FillWidth()
					})
				})
				uikit.Hint(locales.VariableScopeExplanation())
				uikit.DialogFooter().Children(func() {
					if uikit.SecondaryButton(locales.Cancel()).Clicked() {
						s.open = false
					}
					if uikit.PrimaryButton(locales.ReviewRename()).Clicked() {
						a.prepareVariableRename()
					}
				})
			})
			return
		}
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
					if uikit.SecondaryButton(locales.Back()).Clicked() {
						s.preview, s.problem, s.warning = false, "", ""
					}
					ui.Spacer()
					if uikit.SecondaryButton(locales.Cancel()).Clicked() {
						s.open = false
					}
					if uikit.PrimaryButton(locales.ApplyRename()).Disabled(s.warning != "" || checked == 0).Clicked() {
						a.applyVariableRename()
					}
				})
			})
	})
}

// referencesModal is the References view: one group per request or scope,
// one group per field within it, with the matching line shown in place.
func (a *app) referencesModal(t *ui.Theme) {
	c := ui.Current()
	s := &a.variableRefs
	if !s.open {
		return
	}
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	uikit.Modal(&s.open, locales.FindAllReferences(), func() {
		uikit.DialogColumn(uikit.DialogLarge).Height(min(620, height-80)).Children(func() {
			uikit.DialogTitle(locales.FindAllReferences())
			uikit.Meta(locales.ReferencesOf(s.target.Name, s.target.Scope.label()))
			uikit.Hint(locales.VariableScopeExplanation())
			uikit.Caption(locales.ReferenceCount(len(s.matches)))
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
				if len(s.matches) == 0 {
					uikit.Meta(locales.NoVariableUses())
					return
				}
				resource, field := "", ""
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i := range s.matches {
					m := s.matches[i]
					if m.Resource != resource {
						resource, field = m.Resource, ""
						ui.Row().Key("ref-resource-"+resource).Style(style.Height(uikit.HeightRow), style.Width(style.Fill), style.Align(style.Center)).Children(func() {
							uikit.BodyStrong(resource).Grow(1).MinWidth(0).SingleLine()
						})
					}
					if m.Field != field {
						field = m.Field
						ui.Row().Key(fmt.Sprintf("ref-field-%s-%s", resource, field)).Style(style.Height(uikit.HeightControlSmall), style.Width(style.Fill)).Children(func() {
							uikit.Meta(field).SingleLine()
						})
					}
					a.variableReferenceRow(t, i, m)
				}
			})
			uikit.DialogFooter().Children(func() {
				if uikit.SecondaryButton(locales.Close()).Clicked() {
					s.open = false
				}
			})
		})
	})
}

func (a *app) variableReferenceRow(t *ui.Theme, i int, m variableMatch) {
	open := func() { a.openVariableMatch(m) }
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Key(fmt.Sprintf("variable-reference-%d", i)).Style(style.Height(uikit.HeightRow), style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Padding(0, t.Space(uikit.SpaceM)), style.Align(style.Center)).Role(ui.RoleButton)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if i == a.variableRefs.current {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Background(t.SurfaceHover)
	} else if row.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Background(t.SurfaceHover)
	}
	row.OnClick(open)
	row.Children(func() {
		ui.Row().Style(style.Width(40), style.NoShrink(true), style.Justify(style.End)).Children(func() {
			if m.Line > 0 {
				uikit.Meta(strconv.Itoa(m.Line)).FontFeatures("tnum")
			}
		})
		ui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() { variableMatchLine(m) })
		uikit.Meta(m.ScopeLabel).Width(160).SingleLine().Ellipsis("…").Shrink(0)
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
			uikit.DataMeta("{{" + m.Text + "}}").Font(uikit.FontMono).FontSize(size).SingleLine()
		})
	}
	lineStart := strings.LastIndex(m.Text[:min(m.Start, len(m.Text))], "\n") + 1
	start := utf8.RuneCountInString(m.Text[lineStart:m.Start])
	end := start + utf8.RuneCountInString(m.Text[m.Start:m.End])
	runes := []rune(m.LineText)
	from := max(0, start-24)
	to := min(len(runes), end+24)
	spans := make([]ui.Span, 0, 4)
	if from > 0 {
		spans = append(spans, ui.Span{Text: "…", Style: style.Of(style.FontSize(size), style.TextColor(uikit.Colors(c.Theme()).Faint))})
	}
	spans = append(spans, paletteSpans(string(runes[from:to]), []fuzzy.Match{{Start: start - from, End: end - from}},
		paletteHighlightInk(true), size)...)
	if to < len(runes) {
		spans = append(spans, ui.Span{Text: "…", Style: style.Of(style.FontSize(size), style.TextColor(uikit.Colors(c.Theme()).Faint))})
	}
	return ui.Spans(spans).Style(style.Font(uikit.FontMono), style.FontSize(size), style.Grow(1), style.MinWidth(0), style.SingleLine(true)).Label(label)
}

// revealVariableMatch asks the editor built for a click to select the range.
// It runs at the end of the frame, after a tab switch has built its editors.
func (a *app) revealVariableMatch() {
	c := ui.Current()
	r := a.variableRefs.reveal
	if r.owner == "" {
		return
	}
	switch r.owner {
	case "saved":
		d := a.requestDocument
		if d == nil || d.savedKey != r.key {
			return
		}
		d.composeTab = variableTabForCode(r.code)
		if r.code == problemFieldPost {
			d.scriptTab = 1
		} else if r.code == problemFieldPre {
			d.scriptTab = 0
		}
		// TODO(mygo 1.0): c.Resolve(h) is gone: keep the ui.Element itself (.Ref(&el))
		if state := variableEditorFor(d, r.code); state != nil {
			if state.Buffer.String() != "" {
				state.Select(min(r.start, state.Buffer.Len()), min(r.end, state.Buffer.Len()))
				d.unicodeHandle(r.code).Focus()
			}
		} else if handle := variableInputHandle(d, r.code); handle != nil && c.Resolve(*handle).Valid() {
			text := variableInputText(d, r.code)
			from := utf8.RuneCountInString(text[:min(r.start, len(text))])
			to := utf8.RuneCountInString(text[:min(r.end, len(text))])
			c.Resolve(*handle).SetTextSelection(from, to).Focus()
		} else {
			return // the field has not been built yet
		}
	case "folder":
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

func variableEditorFor(d *requestDocument, code string) *editor.State {
	switch code {
	case problemFieldBody:
		return d.bodyEditor
	case problemFieldPre:
		return d.preEditor
	case problemFieldPost:
		return d.postEditor
	case problemFieldHeaderRaw:
		return d.bulkEditor
	}
	return nil
}

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
func variableInputHandle(d *requestDocument, code string) *ui.Handle {
	switch code {
	case problemFieldURL:
		return &d.urlInput
	default:
		return d.unicodeHandle(code)
	}
}

func variableInputText(d *requestDocument, code string) string {
	switch code {
	case problemFieldURL:
		return d.composeURL
	case problemFieldDescription:
		return d.description
	case problemFieldBody:
		return d.composeBody
	case problemFieldPre:
		return d.composePre
	case problemFieldPost:
		return d.composePost
	case problemFieldHeaderRaw:
		return d.composeHeaders
	}
	if _, text, _, _, _, ok := d.quickFixField(code); ok {
		return *text
	}
	return ""
}
