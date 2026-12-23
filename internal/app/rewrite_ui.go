package app

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/condition"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func needsResponse(lines capture.Conditions) bool {
	for _, line := range lines {
		if expr, err := condition.Parse(line); err == nil && expr.NeedsResponse() {
			return true
		}
	}
	return false
}

func (d *rewriteDraft) completionScope(step *rewriteRow, target bool) completionScope {
	if target {
		return completionScope{target: step.action, responseOnly: needsResponse(d.when) || needsResponse(step.guard)}
	}
	request := func(row rewriteRow) bool { return strings.HasPrefix(row.path, "request.") }
	if step != nil {
		return completionScope{rule: true, requestOnly: request(*step)}
	}
	return completionScope{rule: true, requestOnly: slices.ContainsFunc(d.rows, request)}
}

func (a *app) rewriteInput(t *ui.Theme, text *ui.Signal[string], step *rewriteRow, target bool) *ui.TextInputElement {
	cb := uikit.ComboboxBase(text)
	in := cb.Input
	in.Label(locales.QuickRewrite()).FocusRing(false).Style(style.Width(style.Fill), style.Height(uikit.HeightControl), style.Font(uikit.FontMono), style.Radius(uikit.RadiusControl))
	uikit.TextInset(in.Element, uikit.Scaled(uikit.ControlPaddingX))
	uikit.FieldFace(in.Element)
	in.AutoComplete(ui.AutoCompleteList)
	queryPopup(t, cb, text, func(q string, r queryRange) []queryChoice {
		scope := a.ruleUI.rewrite.completionScope(step, target)
		return r.choices(q, a.scopedSuggestions(r.prefix, true, scope), nil)
	}, func(c queryChoice) func() {
		return func() {
			in.SetTextSelection(c.caret, c.caret)
			if queryNeedsValue(c.text) {
				cb.Suggest()
			}
		}
	})
	return in
}

// changeKinds are what a rewrite can change, as the rule paths that start it.
func changeKinds() []struct {
	label string
	row   rewriteRow
} {
	return []struct {
		label string
		row   rewriteRow
	}{
		{locales.PlaceQuery(), rewriteRow{action: "set", path: "request.query.", naming: true}},
		{locales.PlaceRequestHeader(), rewriteRow{action: "set", path: "request.header.", naming: true}},
		{locales.PlaceRequestBody(), rewriteRow{action: "replace", path: "request.json.", naming: true}},
		{locales.PlaceStatus(), rewriteRow{action: "set", path: "response.status"}},
		{locales.PlaceResponseHeader(), rewriteRow{action: "set", path: "response.header.", naming: true}},
		{locales.PlaceResponseBody(), rewriteRow{action: "replace", path: "response.json.", naming: true}},
		{locales.Delay(), rewriteRow{action: "delay", value: "2s"}},
	}
}

// rewriteForm edits a rewrite: the requests, and each changed value under
// what it was.
func (a *app) rewriteForm(t *ui.Theme) {
	e := &a.ruleUI
	d := &e.rewrite
	run := func(bool) {} // the preview's, while it shows
	field := func(value *string) *ui.Signal[string] {
		text := ui.NewSignal(*value)
		ui.Watch(text.Get, func(next, _ string) {
			*value = next
			run(false)
		})
		return text
	}
	try := func() {
		trying := ui.NewSignal(false)
		ui.Show(trying.Get, func() {
			preview, again := a.newRewritePreview()
			run = again
			ui.OnCleanup(func() { run = func(bool) {} })
			ui.Column().Style(style.Width(style.Fill), style.NoShrink(true), style.Gap(t.Space(uikit.SpaceM))).Children(func() { previewPanel(t, preview, again) })
		}, func() {
			ui.Row().Children(func() { addButton(locales.RuleTry()).OnClick(func() { trying.Set(true) }) })
		})
	}
	if d.raw {
		ruleSection(t, "YAML", func() {
			a.rewriteYAML(t, field(&d.text))
			ui.Row().Children(func() {
				addButton(locales.Copy()).OnClick(act(func() {
					text := d.text
					a.copyText("YAML", func() (string, error) { return text, nil })
				}))
			})
		})
		try()
		return
	}
	line := func(list *capture.Conditions, i int, step *rewriteRow) {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				in := a.rewriteInput(t, field(&(*list)[i]), step, false)
				in.Placeholder(locales.RewritePlaceholder())
				if (*list)[i] == "" {
					in.AutoFocus()
				}
			})
			uikit.RowIconButton(locales.RemoveCondition(), locales.RemoveCondition(), closeIcon).OnClick(act(func() {
				*list = slices.Delete(*list, i, i+1)
				e.draftRev++
			}))
		})
	}
	ruleSection(t, locales.RuleRequests(), func() {
		scope, rest := splitScope(d.when)
		used := len(d.when) - len(rest)
		text := ui.NewSignal(scope)
		ui.Watch(text.Get, func(next, _ string) {
			lines := scopeConditions(next)
			d.when = slices.Concat(lines, d.when[used:])
			used = len(lines)
			run(false)
		})
		in := a.rewriteInput(t, text, nil, false)
		in.Label(locales.MatchUrl()).Placeholder("api.example.com/v1/users")
		if e.index < 0 && scope == "" {
			in.AutoFocus()
		}
		// The address takes one or two conditions as it is typed, so a line
		// finds its own from the end.
		for i := range rest {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceS))).Children(func() {
				value := ui.NewSignal(rest[i])
				at := func() int { return len(d.when) - len(rest) + i }
				ui.Watch(value.Get, func(next, _ string) {
					d.when[at()] = next
					run(false)
				})
				ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					in := a.rewriteInput(t, value, nil, false)
					in.Placeholder(locales.RewritePlaceholder())
					if rest[i] == "" {
						in.AutoFocus()
					}
				})
				uikit.RowIconButton(locales.RemoveCondition(), locales.RemoveCondition(), closeIcon).OnClick(act(func() {
					d.when = slices.Delete(slices.Clone(d.when), at(), at()+1)
					e.draftRev++
				}))
			})
		}
		ui.Row().Children(func() {
			addButton(locales.RewriteIf(), plusIcon).OnClick(act(func() {
				if len(d.when) == 0 {
					d.when = capture.Conditions{""}
				}
				d.when = append(d.when, "")
				e.draftRev++
			}))
		})
	})
	ruleSection(t, locales.RuleChangeTo(), func() {
		for i := range d.rows {
			step := &d.rows[i]
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceXS)), style.Padding(0, 0, t.Space(uikit.SpaceS), 0)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.MinHeight(uikit.HeightRowAction), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
					if step.naming {
						ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
							in := a.rewriteInput(t, field(&step.path), step, true)
							in.Label(locales.CaptureRewriteTarget())
							if i == len(d.rows)-1 && step.value == "" {
								in.AutoFocus()
							}
						})
					} else {
						name, place := changePlace(step.path)
						uikit.Tip(uikit.DataBody(name).Style(style.SingleLine(true), style.MinWidth(0), style.Shrink(1)), cmp.Or(step.path, name))
						uikit.Meta(place).Style(style.SingleLine(true), style.NoShrink(true))
						ui.Spacer()
					}
					uikit.MoreMenu(locales.CaptureRewriteTarget(), func(m *ui.Menu) {
						if !step.naming && step.action != "delay" {
							m.Item(locales.Rename()).OnClick(act(func() { step.naming = true; e.draftRev++ }))
						}
						m.Item(locales.RewriteIf()).OnClick(act(func() { step.guard = append(step.guard, ""); e.draftRev++ }))
						m.Item(locales.Remove()).Danger().OnClick(act(func() { d.rows = slices.Delete(d.rows, i, i+1); e.draftRev++ }))
					})
				})
				for j, guard := range step.guard {
					was, ok := strings.CutPrefix(guard, step.path+" = ")
					if !ok || step.path == "" {
						line(&step.guard, j, step)
						continue
					}
					ui.Row().Style(style.Width(style.Fill), style.Height(uikit.HeightRow), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center)).Children(func() {
						uikit.Tip(uikit.DataBody("− "+plainText(was)).Style(style.TextColor(uikit.Colors(t).DiffRemoved), style.Grow(1), style.MinWidth(0), style.SingleLine(true)), locales.RuleOnlyWas())
						uikit.RowIconButton(locales.RuleAnyValue(), locales.RuleAnyValue(), closeIcon).OnClick(act(func() {
							step.guard = slices.Delete(step.guard, j, j+1)
							e.draftRev++
						}))
					})
				}
				value := uikit.Input(field(&step.value))
				value.Label(locales.RewriteValue()).Placeholder(locales.RewriteValue()).Style(style.Width(style.Fill), style.Font(uikit.FontMono), style.TextColor(uikit.Colors(t).DiffAdded))
				value.OnSubmit(act(a.saveRule))
				if step.value == "" && !step.naming && i == len(d.rows)-1 {
					value.AutoFocus()
				}
			})
		}
		more := locales.RuleChangeMore()
		if len(d.rows) == 0 {
			more = locales.RuleChangeFirst()
		}
		ui.Row().Children(func() {
			uikit.PopoverMenuButton(addButton(more, plusIcon), func(m *ui.Menu) {
				for _, kind := range changeKinds() {
					m.Item(kind.label).OnClick(act(func() { d.rows = append(d.rows, kind.row); e.draftRev++ }))
				}
			})
		})
	})
	if len(d.rows) > 0 {
		try()
	}
}

// plainText is a value of a condition as people type it, without quotes.
func plainText(value string) string {
	if text, err := strconv.Unquote(value); err == nil {
		return text
	}
	return value
}
