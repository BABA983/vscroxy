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

// CopyFlash is a copy button's confirmation state: the moment the last copy
// ran, so the button can show a check for a moment. It belongs to the screen,
// as MyGo's other widget state does.
type CopyFlash struct {
	at time.Time
}

// Copied records a copy now and asks for the frame that takes the check away.
func (f *CopyFlash) Copied() {
	c := ui.Current()
	f.at = c.Now()
	// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
	c.After(copyFlashFor)
	// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
	c.Invalidate()
}

// Showing reports whether the check still shows.
func (f *CopyFlash) Showing() bool {
	c := ui.Current()
	return !f.at.IsZero() && c.Now().Sub(f.at) < copyFlashFor
}

// CodeBlock is a copyable snippet on the field surface: a hairline edge,
// control corners and inner padding, with an optional Copy at the top-right
// of the code's own row. The code stays selectable and wraps beside the
// action. flash, when given, shows a check for a moment after a click.
func CodeBlock(code string, action func(), flash *CopyFlash) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): .Background(p.Input) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	block := ui.Column().Style(s.Width(s.Fill), s.Overflow(s.Clip), s.Radius(RadiusControl), s.Background(p.Input), s.BorderWidth(HairlineWidth), s.BorderColor(p.Border), s.Padding(t.Space(SpaceL)))
	block.Children(func() {
		// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(t.Space(SpaceM))).Children(func() {
			Code(code).Selectable().Style(s.Width(s.Fill), s.MinWidth(0))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if action != nil {
				copy := ToolbarButton(locales.Copy(), locales.Copy(), false).
					Size(HeightControl, HeightControl).Style(s.Padding(0), s.Justify(s.Center))
				copy.Children(func() {
					if flash != nil && flash.Showing() {
						// TODO(mygo 1.0): .TextColor(p.Success) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Icon(lucide.Check()).Size(IconInline, IconInline).Style(s.TextColor(p.Success))
						return
					}
					ui.Icon(lucide.Copy()).Size(IconInline, IconInline)
				})
				copy.OnClick(func() {
					action()
					if flash != nil {
						flash.Copied()
					}
				})
			}
		})
	})
	return block
}
