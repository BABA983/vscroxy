package app

import (
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) captureRewriteModal(t *ui.Theme) {
	open := observeField(&a.rewriteOpen)
	e := &a.ruleUI
	// Escape and outside clicks dismiss the modal through its signal. Save
	// and handoff close it from the model and own the draft's lifetime.
	ui.Watch(open.Get, func(on, before bool) {
		if before && !on && a.rewriteOpen {
			a.rewriteOpen = false
			e.finishRewrite()
			changed()
		}
	})
	uikit.Modal(open, locales.QuickRewrite(), func() {
		d := &e.rewrite
		step := &d.rows[0]
		preview, run := a.newRewritePreview()
		filled := ui.NewSignal(step.value != "")
		problem := ui.NewSignal("")
		refresh := func() {
			problem.Set("")
			filled.Set(step.value != "")
			run(false)
		}
		field := func(p *string) *ui.Signal[string] {
			s := ui.NewSignal(*p)
			ui.Watch(s.Get, func(v, _ string) {
				*p = v
				refresh()
			})
			return s
		}
		save := act(func() {
			a.saveRewrite()
			a.rewriteOpen = e.open
			problem.Set(e.problem)
		})
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(locales.QuickRewrite())
			ui.ScrollView().Style(style.Width(style.Fill), style.MinHeight(0), style.Grow(1), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
				uikit.BodyStrong(locales.CaptureRewriteScope())
				for i := range d.when {
					if i == 2 {
						show := ui.NewSignal(true)
						ui.Show(show.Get, func() {
							ui.Row().Style(style.Align(style.Center)).Children(func() {
								uikit.BodyStrong(locales.CaptureRewriteOld())
								ui.Spacer()
								uikit.LinkButton(locales.RemoveCondition()).OnClick(func() {
									d.when = d.when[:i]
									show.Set(false)
									refresh()
								})
							})
							a.rewriteInput(t, field(&d.when[i]), nil, false).Label(locales.CaptureRewriteOld())
						})
					} else {
						a.rewriteInput(t, field(&d.when[i]), nil, false).Label(locales.CaptureRewriteScope())
					}
				}
				ui.Divider()
				uikit.BodyStrong(locales.CaptureRewriteTarget())
				path := field(&step.path)
				target := a.rewriteInput(t, path, step, true)
				target.Label(locales.CaptureRewriteTarget())
				uikit.Meta(func() string {
					if rewriteJSONTarget(path.Get()) {
						return locales.RewriteSkip()
					}
					return locales.RewriteExisting()
				})
				value := uikit.Input(field(&step.value))
				value.Label(locales.RewriteValue()).Placeholder(locales.RewriteValue()).Style(style.Width(style.Fill), style.Font(uikit.FontMono))
				value.OnSubmit(save)
				if d.source == nil || step.path == "request.header." {
					target.AutoFocus()
				} else {
					value.AutoFocus()
				}
				ui.Show(func() bool { return problem.Get() != "" }, func() { uikit.ErrorText(problem.Get) }, func() {
					ui.Show(filled.Get, func() { previewPanel(t, preview, run) })
				})
			})
			uikit.DialogFooter().Children(func() {
				uikit.LinkButton(locales.CaptureRewriteFull()).OnClick(act(func() {
					a.rewriteOpen = false
					a.openRules()
				}))
				ui.Spacer()
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
				uikit.PrimaryButton(locales.SaveRule()).OnClick(save)
			})
		})
	})
}
