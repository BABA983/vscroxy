package app

import (
	"cmp"
	"slices"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The resolver picks the winner, including an explicit None. Show only
// paths and types here, never the credentials of a shadowed parent.
func (a *app) authSources(d *requestDocument, from string) {
	if d.composeCollection == "" {
		return
	}
	ui.Column().Style(s.Align(s.Start), s.Width(s.Fill)).Children(func() {
		uikit.BodyStrong(locales.Request() + " · " + optionLabel(d.auth.Type))
		folders := request.Chain(a.folders, d.composeCollection)
		for _, f := range slices.Backward(folders) {
			label := f.Path + " · " + optionLabel(cmp.Or(f.Auth.Type, request.AuthInherit))
			winner := d.auth.Type == request.AuthInherit && from == f.Path
			if winner {
				label = "✓ " + label
			}
			link := uikit.LinkButton(label, openIcon).Style(s.MaxWidth(s.Fill), s.SingleLine(true), s.Ellipsis("…"))
			if winner {
				link.Label(settingsLabel(f.Path))
			}
			uikit.Tip(link, label).OnClick(act(func() { a.openFolder(f.Path) }))
		}
		if len(folders) == 0 {
			uikit.LinkButton(settingsLabel(d.composeCollection), settingsIcon).OnClick(act(func() { a.openFolder(d.composeCollection) }))
		}
	})
}
