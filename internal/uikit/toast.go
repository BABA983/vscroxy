package uikit

import (
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Toasts shows the window's toasts (c.AddToast) in the kit's look. Only the
// look is ours: MyGo owns announcements, timeouts, pause-on-hover, the
// three-toast limit, action dispatch and keyboard dismissal.
func Toasts() { ToastsAbove(0) }

// ToastsAbove is Toasts for a screen with actions of its own along the bottom,
// such as an editor's Save bar: the toasts keep bottom points more clear.
func ToastsAbove(bottom float32) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	size := c.Size()
	gap := t.Space(SpaceM)
	ui.ToastViewportBase(func(viewport ui.Element) {
		// The toasts stack at the window's bottom end. They keep clear of the
		// footer: its buttons and tool chips are at the window's bottom edge
		// and must stay reachable. The viewport is only as large as the
		// toasts, so the pointer pauses them only while it is over one.
		viewport.Style(s.Position(s.Absolute), s.Right(t.Space(SpaceXL)), s.Bottom(t.Space(SpaceXL)+HeightFooter+bottom),
			s.Align(s.End), s.Gap(gap))
	}, func(toast ui.ToastParts) {
		icon, color := infoIcon, s.Palette.TextMuted
		switch toast.Type {
		case "success":
			icon, color = successIcon, s.Palette.Success
		case "warning":
			icon, color = warningIcon, s.Palette.Warning
		case "error":
			icon, color = errorIcon, s.Palette.Danger
		}
		// The icon, the title, the action and the close button share the
		// first line, so the icon stays beside the title however long the
		// description below runs; the description lines up with the title.
		ToastPanel(toast.Root).Style(s.Direction(s.Vertical), s.Width(func() float32 { return min(ToastWidth, size.Get().Width-2*WindowMargin) }),
			s.Gap(t.Space(SpaceXS)), s.Padding(ToastPaddingY, ToastPaddingX))
		ui.Row().Style(s.Width(s.Fill), s.Gap(gap), s.Align(s.Center)).Children(func() {
			ui.Icon(icon).Style(s.Width(IconLarge), s.Height(IconLarge), s.TextColor(color))
			ui.Text(toast.Title).Style(s.Grow(1), s.MinWidth(0), s.FontSize(Scaled(TextBody)), s.TextColor(s.Palette.Text))
			if toast.Action != "" {
				// The action sits on the title's line, as a link beside
				// the message rather than a second full-width button. On
				// the canvas panel it is body ink, not the inverse text a
				// tooltip uses; at rest it must read as an action, not as
				// a disabled control.
				toast.ActionButton().Style(s.Height(HeightControlSmall), s.Padding(0, Scaled(ControlPaddingXSmall)), s.Radius(RadiusInner), s.Align(s.Center),
					s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(WeightMedium)), s.TextColor(s.Palette.Text),
					s.Hover(s.Background(P.MutedHover))).Children(func() {
					ui.Text(toast.Action).Style(s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(WeightMedium)), s.TextColor(s.Palette.Text), s.Underline(true))
				})
			}
			Tip(toast.CloseButton().Label(locales.DismissNotification()), locales.DismissNotification()).
				Style(s.Width(HeightControlSmall), s.Height(HeightControlSmall), s.Radius(RadiusControl), s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Palette.TextMuted),
					s.Hover(s.Background(P.MutedHover)), s.Pressed(s.Background(P.MutedPressed))).
				Children(func() { ui.Icon(closeIcon).Style(s.Width(IconInline), s.Height(IconInline)) })
		})
		if toast.Description != "" {
			ui.Text(toast.Description).Style(s.Width(s.Fill), s.Padding(0, HeightControlSmall+gap, 0, IconLarge+gap), s.FontSize(Scaled(TextMeta)), s.TextColor(s.Palette.TextMuted))
		}
	})
}
