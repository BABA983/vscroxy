package app

import (
	"slices"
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

func (a *app) quickRewrite(t *ui.Theme) {
	uikit.Meta(locales.RewriteExamples())
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		for i, label := range []string{locales.RewriteHeader(), locales.RewriteJSON(), locales.Delay(), "YAML"} {
			uikit.SecondaryButton(label).OnClick(act(func() {
				a.editRule(-1, capture.Rule{Type: capture.RuleRewrite})
				d := &a.ruleUI.rewrite
				switch i {
				case 1:
					d.rows[0] = rewriteRow{action: "replace", path: "response.json."}
				case 2:
					d.rows[0] = rewriteRow{action: "delay", value: "2s"}
				case 3:
					d.raw = true
				}
			}))
		}
	})
}

func (a *app) rewriteForm(t *ui.Theme) {
	e := &a.ruleUI
	d := &e.rewrite
	preview, run := a.newRewritePreview()
	field := func(value *string) *ui.Signal[string] {
		text := ui.NewSignal(*value)
		ui.Watch(text.Get, func(next, _ string) {
			*value = next
			run(false)
		})
		return text
	}
	row := func(draw func()) {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceS))).Children(draw)
	}
	input := func(value *ui.Signal[string], step *rewriteRow, target bool) {
		ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			in := a.rewriteInput(t, value, step, target)
			if !target {
				in.Placeholder(locales.RewritePlaceholder())
			}
		})
	}
	lines := func(list *capture.Conditions, step *rewriteRow) {
		global := step == nil
		for i, line := range *list {
			row(func() {
				if !global {
					uikit.Meta("if")
				}
				input(field(&(*list)[i]), step, false)
				remove := act(func() { *list = slices.Delete(*list, i, i+1); e.draftRev++ })
				if global && len(*list) > 1 && strings.HasPrefix(line, "request.path = ") && !strings.ContainsAny(strings.TrimPrefix(line, "request.path = "), " \t") {
					uikit.LinkButton(locales.RewriteHost()).OnClick(remove)
				} else if !global || len(*list) > 1 {
					uikit.RowIconButton(locales.RemoveCondition(), locales.RemoveCondition(), closeIcon).OnClick(remove)
				}
			})
		}
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		row(func() {
			if d.raw {
				uikit.BodyStrong("YAML")
				ui.Spacer()
				uikit.LinkButton(locales.Copy()).OnClick(act(func() { text := d.text; a.copyText("YAML", func() (string, error) { return text, nil }) }))
				uikit.LinkButton(locales.RewriteForm()).OnClick(act(func() {
					r := capture.Rule{Type: capture.RuleRewrite, Target: d.text}
					if err := capture.ValidateRules([]capture.Rule{r}); err != nil {
						e.problem = rewriteProblem(err)
						return
					}
					source := d.source
					*d = newRewriteDraft(r)
					d.source = source
					e.problem = ""
					e.draftRev++
				}))
				return
			}
			uikit.Tip(uikit.BodyStrong(locales.RewriteAll()), locales.RewriteScopeHint())
			ui.Spacer()
			uikit.LinkButton("+ " + locales.RewriteIf()).OnClick(act(func() { d.when = append(d.when, ""); e.draftRev++ }))
			uikit.LinkButton("YAML").OnClick(act(func() {
				text, err := d.document()
				if err != nil {
					e.problem = err.Error()
					return
				}
				d.text, d.raw = text, true
				e.draftRev++
			}))
		})
		if d.raw {
			a.rewriteYAML(t, field(&d.text))
		} else {
			lines(&d.when, nil)
			uikit.Meta(locales.RewriteHelp())
			ui.Divider()
			row(func() {
				uikit.BodyStrong(locales.RewriteThen())
				ui.Spacer()
				uikit.LinkButton("+ " + locales.Add()).OnClick(act(func() { d.rows = append(d.rows, rewriteRow{action: "set", path: "request.header."}); e.draftRev++ }))
			})
			for i := range d.rows {
				step := &d.rows[i]
				path := field(&step.path)
				row(func() {
					uikit.MenuSelect(map[string]string{"set": locales.RewriteSet(), "replace": locales.Replace(), "delay": locales.Delay()}[step.action], func(m *ui.Menu) {
						for j, op := range []string{"set", "replace", "delay"} {
							m.Item([]string{locales.RewriteSet(), locales.Replace(), locales.Delay()}[j]).OnClick(act(func() {
								if op == "delay" {
									step.path, step.value = "", "2s"
								} else if step.action == "delay" {
									step.path, step.value = "request.header.", ""
								}
								step.action = op
								e.draftRev++
							}))
						}
					})
					if step.action != "delay" {
						input(path, step, true)
						uikit.Meta("→")
					}
					v := uikit.Input(field(&step.value))
					v.Placeholder(locales.RewriteValue()).Label(locales.RewriteValue()).Style(style.Width(uikit.WidthField), style.MinWidth(0), style.Font(uikit.FontMono))
					v.OnSubmit(act(a.saveRule))
					if i == 0 && len(d.when) > 1 && step.value == "" {
						v.AutoFocus()
					}
					uikit.LinkButton("+ if").OnClick(act(func() { step.guard = append(step.guard, ""); e.draftRev++ }))
					if len(d.rows) > 1 {
						uikit.RowIconButton(locales.Remove(), locales.Remove(), closeIcon).OnClick(act(func() { d.rows = slices.Delete(d.rows, i, i+1); e.draftRev++ }))
					}
				})
				lines(&step.guard, step)
				switch step.action {
				case "set":
					uikit.Meta(locales.RewriteAdded())
				case "replace":
					uikit.Meta(func() string {
						if strings.Contains(path.Get(), ".header.") {
							return locales.RewriteExisting()
						}
						return locales.RewriteSkip()
					})
				}
			}
		}
		ui.Divider()
		previewPanel(t, preview, run)
	})
}
