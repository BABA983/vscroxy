package uikit

import (
	"time"

	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// copyFlashFor is how long a copy button shows its check before returning to
// the copy icon.
const copyFlashFor = 1500 * time.Millisecond

// CopyFlash is a copy button's confirmation state: whether the check shows,
// for a moment after the last copy. It belongs to the screen, as MyGo's other
// widget state does; its zero value shows no check.
type CopyFlash struct {
	on     *ui.Signal[bool]
	cancel func()
}

// shown is the signal of whether the check shows, made as it is first asked
// for.
func (f *CopyFlash) shown() *ui.Signal[bool] {
	if f.on == nil {
		f.on = ui.NewSignal(false)
	}
	return f.on
}

// Copied shows the check now, and takes it away copyFlashFor later. A copy
// while it shows starts the moment again.
func (f *CopyFlash) Copied() {
	c := ui.Current()
	if f.cancel != nil {
		f.cancel()
	}
	f.shown().Set(true)
	f.cancel = c.After(copyFlashFor, func() {
		f.cancel = nil
		f.shown().Set(false)
	})
}

// Showing reports whether the check still shows. Read in a binding, it
// follows it.
func (f *CopyFlash) Showing() bool {
	return f.shown().Get()
}

// CodeBlock is a copyable snippet on the field surface: a hairline edge,
// control corners and inner padding, with an optional Copy at the top-right
// of the code's own row. The code stays selectable and wraps beside the
// action. flash, when given, shows a check for a moment after a click.
func CodeBlock(code string, action func(), flash *CopyFlash) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	block := ui.Column().Style(s.Width(s.Fill), s.Overflow(s.Clip), s.Radius(RadiusControl), s.Background(P.Input), s.BorderWidth(HairlineWidth), s.BorderColor(P.Border), s.Padding(t.Space(SpaceL)))
	block.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(t.Space(SpaceM))).Children(func() {
			Code(code).Selectable().Style(s.Width(s.Fill), s.MinWidth(0))
			if action == nil {
				return
			}
			copy := ToolbarButton(locales.Copy(), locales.Copy(), false).
				Style(s.Width(HeightControl), s.Height(HeightControl), s.Padding(0), s.Justify(s.Center))
			icon := func() { ui.Icon(lucide.Copy()).Style(s.Width(IconInline), s.Height(IconInline)) }
			copy.Children(func() {
				if flash == nil {
					icon()
					return
				}
				ui.Show(flash.Showing, func() {
					ui.Icon(lucide.Check()).Style(s.Width(IconInline), s.Height(IconInline), s.TextColor(P.Success))
				}, icon)
			})
			copy.OnClick(func() {
				action()
				if flash != nil {
					flash.Copied()
				}
			})
		})
	})
	return block
}
