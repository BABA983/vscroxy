package app

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/condition"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) rewriteSuggestions(input string, target bool) []string {
	var out []string
	prefix, partial := "", input
	for _, op := range []string{" AND ", " OR ", "NOT ", "("} {
		if i := strings.LastIndex(partial, op); i >= 0 {
			prefix += partial[:i+len(op)]
			partial = partial[i+len(op):]
		}
	}
	needle := strings.ToLower(partial)
	add := func(v string) {
		candidate := strings.ToLower(v)
		if len(out) < 8 && partial != v && (strings.HasPrefix(candidate, needle) || strings.Contains(candidate, "."+needle) || strings.Contains(candidate, " = "+needle) || strings.Contains(candidate, ":"+needle)) && !slices.Contains(out, prefix+v) {
			out = append(out, prefix+v)
		}
	}
	field := func(path string) {
		if !target && !strings.HasSuffix(path, ".") {
			path += " = "
		}
		add(path)
	}
	if !target {
		if host, ok := strings.CutPrefix(partial, "request.host = "); ok && host != "" && !strings.ContainsAny(host, " *\t\"") {
			out = append(out, prefix+"request.host = *."+host, prefix+partial+" OR request.host = *."+host)
		}
		for i := len(a.flows) - 1; i >= max(0, len(a.flows)-100) && len(out) < 5; i-- {
			if u, err := url.Parse(a.flows[i].url); err == nil && u.Hostname() != "" {
				add("request.host = " + u.Hostname())
				add("request.path = " + u.EscapedPath())
			}
		}
		for _, f := range condition.Fields {
			field(f.Path)
			if strings.HasPrefix(partial, f.Path) {
				for _, v := range f.Values {
					add(f.Path + " = " + v)
				}
				if f.Numeric {
					add(f.Path + " >= ")
					add(f.Path + " < ")
				}
			}
		}
		for _, v := range condition.ContentTypes {
			add("response.header.Content-Type:" + v)
		}
	} else {
		field("request.header.")
		field("response.header.")
		field("response.json.")
	}
	if f, ok := a.rewriteSample(); ok {
		for i, h := range []http.Header{f.reqHeader, f.respHeader} {
			for _, name := range slices.Sorted(maps.Keys(h)) {
				field([]string{"request.header.", "response.header."}[i] + name)
			}
		}
		if len(partial) >= 2 && !strings.ContainsAny(partial, " =:") && len(out) < 8 && len(f.resBody) <= 256<<10 && !f.resBinary {
			var visit func(*jsonNode)
			visit = func(n *jsonNode) {
				if len(out) >= 8 {
					return
				}
				if path := rewriteJSONPath(n); path != "" {
					field(path)
				}
				for _, child := range n.children {
					visit(child)
				}
			}
			for _, root := range parseJSON(f.resBody).roots {
				visit(root)
			}
		}
	}
	for _, name := range condition.HeaderNames {
		field("request.header." + name)
		field("response.header." + name)
	}
	return out
}

func (a *app) rewriteInput(t *ui.Theme, text *ui.Signal[string], target bool) *ui.TextInputElement {
	cb := uikit.ComboboxBase(text)
	in := cb.Input
	in.Label(locales.QuickRewrite()).FocusRing(false).Style(style.Width(style.Fill), style.Height(uikit.HeightControl), style.Font(uikit.FontMono), style.Radius(uikit.RadiusControl))
	uikit.TextInset(in.Element, uikit.Scaled(uikit.ControlPaddingX))
	uikit.FieldFace(in.Element)
	in.AutoComplete(ui.AutoCompleteList)
	in.OnKey(func(k ui.KeyEvent) bool {
		if k.Mods == 0 && k.Key == ui.KeyTab && cb.Open() {
			if s, ok := cb.Highlighted(); ok {
				in.ReplaceText(0, len(text.Peek()), s)
				cb.Suggest()
				return true
			}
		}
		return false
	})
	uikit.ComboboxPopup(cb, func(panel ui.Element) {
		ui.For(func() []string { return a.rewriteSuggestions(text.Get(), target) }, func(s string) string { return s }, func(s string) {
			cb.Item(s).Label(s).Style(style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceM)), style.Align(style.Center), style.Radius(uikit.RadiusInner), style.Checked(style.Background(uikit.P.Accent)), style.Hover(style.Background(style.Palette.SurfaceHover))).OnClick(cb.Suggest).Children(func() { uikit.Body(s).Style(style.Font(uikit.FontMono), style.SingleLine(true)) })
		})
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
	preview := ui.NewSignal(a.rewritePreview())
	field := func(value *string) *ui.Signal[string] {
		text := ui.NewSignal(*value)
		ui.Watch(text.Get, func(next, _ string) {
			*value = next
			preview.Set(a.rewritePreview())
		})
		return text
	}
	row := func(draw func()) {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceS))).Children(draw)
	}
	input := func(value *ui.Signal[string], target bool) {
		ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			in := a.rewriteInput(t, value, target)
			if !target {
				in.Placeholder(locales.RewritePlaceholder())
			}
		})
	}
	lines := func(list *capture.Conditions, global bool) {
		for i, line := range *list {
			row(func() {
				if !global {
					uikit.Meta("if")
				}
				input(field(&(*list)[i]), false)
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
			uikit.TextArea(field(&d.text), "YAML").Style(style.Width(style.Fill), style.Height(uikit.HeightRow*9), style.Font(uikit.FontMono))
		} else {
			lines(&d.when, true)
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
						input(path, true)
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
				lines(&step.guard, false)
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
		uikit.Body(preview.Get)
	})
}
