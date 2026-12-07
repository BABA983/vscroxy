package uikit

import (
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Only the look is ours: MyGo owns announcements, timeouts, pause-on-hover,
// the three-toast limit, action dispatch and keyboard dismissal.
func Toasts() { ToastsAbove(0) }

// ToastsAbove is Toasts for a screen with actions of its own along the bottom,
// such as an editor's Save bar: the toasts keep bottom points more clear.
func ToastsAbove(bottom float32) {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width, _ := c.Size()
	ui.ToastViewportBase(func(viewport ui.Element, toasts []ui.Toast) {
		// Toasts keep clear of the footer: its buttons and tool chips are
		// at the window's bottom edge and must stay reachable.
		viewport.Padding(t.Space(SpaceXL), t.Space(SpaceXL), t.Space(SpaceXL)+HeightFooter+bottom, t.Space(SpaceXL)).AlignItems(s.End).Gap(t.Space(SpaceM))
		for _, toast := range toasts {
			icon, color := infoIcon, s.Palette.TextMuted
			switch toast.Type {
			case "success":
				icon, color = successIcon, s.Palette.Success
			case "warning":
				icon, color = warningIcon, s.Palette.Warning
			case "error":
				icon, color = errorIcon, s.Palette.Danger
			}
			// TODO(mygo 1.0): ui.ToastBase is gone: ToastViewportBase's toast function gets each toast's ToastParts, and c.AddToast adds one
			parts := ui.ToastBase(toast)
			gap := t.Space(SpaceM)
			// The icon, the title, the action and the close button share the
			// first line, so the icon stays beside the title however long the
			// description below runs; the description lines up with the title.
			// TODO(mygo 1.0): .Width(min(ToastWidth, width-2*WindowMargin)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ToastPanel(parts.Root).Style(s.Direction(s.Vertical), s.Width(min(ToastWidth, width-2*WindowMargin)), s.Gap(t.Space(SpaceXS)), s.Padding(ToastPaddingY, ToastPaddingX)).
				Children(func() {
					// TODO(mygo 1.0): .Gap(gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(s.Width(s.Fill), s.Gap(gap), s.Align(s.Center)).Children(func() {
						ui.Icon(icon).Size(IconLarge, IconLarge).Style(s.TextColor(color))
						ui.Text(toast.Title).Style(s.Grow(1), s.MinWidth(0), s.FontSize(Scaled(TextBody)), s.TextColor(s.Palette.Text))
						if toast.Action != "" {
							// The action sits on the title's line, as a link beside
							// the message rather than a second full-width button. On
							// the canvas panel it is body ink, not the inverse text a
							// tooltip uses; at rest it must read as an action, not as
							// a disabled control.
							// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .AlignItems is an attribute now: put s.AlignItems(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
							b := parts.ActionButton().Label(toast.Action).Height(HeightControlSmall).
								Padding(0, Scaled(ControlPaddingXSmall)).Radius(RadiusInner).AlignItems(s.Center).
								FontSize(Scaled(TextBody)).FontWeight(WeightMedium).TextColor(s.Palette.Text)
							b.Children(func() {
								ui.Text(toast.Action).Style(s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(WeightMedium)), s.TextColor(s.Palette.Text), s.Underline(true))
							})
							if b.Hovered() {
								b.Background(p.MutedHover).TextColor(s.Palette.Text)
							}
						}
						close := Tip(parts.CloseButton().Label(locales.DismissNotification()), locales.DismissNotification()).
							Size(HeightControlSmall, HeightControlSmall).Style(s.Radius(RadiusControl), s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Palette.TextMuted))
						// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						if close.Pressed() {
							// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
							close.Background(p.MutedPressed)
						} else if close.Hovered() {
							// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
							close.Background(p.MutedHover)
						}
						close.Children(func() { ui.Icon(closeIcon).Size(IconInline, IconInline) })
					})
					if toast.Description != "" {
						// TODO(mygo 1.0): .Padding(HeightControlSmall + gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(toast.Description).Style(s.Width(s.Fill), s.Padding(0, HeightControlSmall+gap, 0, IconLarge+gap), s.FontSize(Scaled(TextMeta)), s.TextColor(s.Palette.
							TextMuted))
					}
				})
		}
	})
}
