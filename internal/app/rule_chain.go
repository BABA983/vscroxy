package app

import (
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Recordings contain action text, not rule IDs. Only use an unambiguous
// recorded key for navigation; never run today's matchers against the flow.
func (a *app) linkedRule(text string) int {
	found := -1
	for i, r := range a.rules {
		var match bool
		switch r.Type {
		case capture.RuleMapLocal, capture.RuleMapRemote:
			prefix := ruleLabel(r.Type) + " · " + r.Match + " → "
			match = r.Match != "" && strings.Count(text, " → ") == 1 && strings.HasPrefix(text, prefix) && len(text) > len(prefix)
		case capture.RuleBlock:
			match = r.Match != "" && (text == "Block · "+r.Match || text == "Block · drop connection · "+r.Match)
		case capture.RuleNetwork:
			match = r.Match != "" && text == "Network rule · "+r.Name+" · "+r.Match
		case capture.RuleScript:
			key := strings.TrimSuffix(text, " failed")
			match = r.Target != "" && (key == "Request script "+r.Target || key == "Response script "+r.Target || text == "Request script "+r.Target || text == "Response script "+r.Target)
		case capture.RuleCodeMock:
			match = r.Target != "" && (text == "Code Mock · "+r.Target || text == "Code Mock "+r.Target+" failed")
		}
		if match {
			if found >= 0 {
				return -1
			}
			found = i
		}
	}
	return found
}

func (a *app) ruleChain(t *ui.Theme, f flow) {
	open := ui.NewSignal(false)
	ui.Row().Style(style.Padding(0, t.Space(uikit.SpaceM)), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceS)), style.NoShrink(true)).Children(func() {
		uikit.LinkButton(locales.RuleChain(), rulesIcon).OnClick(func() { open.Set(true) })
		uikit.Tip(uikit.Meta(strings.Join(f.actions, " → ")).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0)), strings.Join(f.actions, "\n"))
	})
	uikit.Modal(open, locales.RuleChain(), func() {
		uikit.DialogColumn(2 * uikit.WidthWide).Children(func() {
			uikit.DialogTitle(locales.RuleChain() + " · #" + strconv.Itoa(f.id))
			uikit.Meta(locales.ChainHint())
			ui.ScrollView().ScrollbarStyle(uikit.SmallScrollbar).Style(style.Shrink(1), style.MinHeight(0), style.MaxHeight(uikit.HeightRow*12)).Children(func() {
				for i, text := range f.actions {
					if i > 0 {
						ui.Divider()
					}
					ui.Row().Style(style.Padding(t.Space(uikit.SpaceS), 0), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
						uikit.Meta(strconv.Itoa(i + 1))
						uikit.Tip(uikit.Body(text).Style(style.Grow(1), style.MinWidth(0)), text)
						if a.linkedRule(text) >= 0 {
							uikit.LinkButton(locales.ChainRule()).OnClick(act(func() {
								if idx := a.linkedRule(text); idx >= 0 {
									open.Set(false)
									a.ruleUI.filter, a.ruleUI.query = ruleFilterAll, ""
									a.editRule(idx, a.rules[idx])
									a.openTools("rules")
								}
							}))
						}
					})
				}
			})
			ui.Row().Style(style.Align(style.Center)).Children(func() {
				if a.diffBaseline && f.status > 0 {
					uikit.SecondaryButton(locales.ChainDiff()).OnClick(act(func() { open.Set(false); a.inspect.pane = inspectorDiff }))
				}
				ui.Spacer()
				uikit.PrimaryButton(locales.Close()).OnClick(func() { open.Set(false) })
			})
		})
	})
}
