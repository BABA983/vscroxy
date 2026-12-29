package uikit

import (
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ToastsAbove shows the window's toasts (c.AddToast) in the kit's look. Only
// the look is ours: MyGo owns announcements, timeouts, pause-on-hover, the
// three-toast limit, action dispatch and keyboard dismissal. A screen with
// actions of its own along the bottom, such as an editor's Save bar, asks for
// bottom points more clear.
func ToastsAbove(bottom float32) {
	c := ui.Current()
	size := c.Size()
	gap := SpaceM
	ui.ToastViewportBase(func(viewport ui.Element) {
		// The toasts stack at the window's bottom end. They keep clear of the
		// footer: its buttons and tool chips are at the window's bottom edge
		// and must stay reachable. The viewport is only as large as the
		// toasts, so the pointer pauses them only while it is over one.
		viewport.Style(s.Position(s.Absolute), s.Right(SpaceXL), s.Bottom(SpaceXL+HeightFooter+bottom),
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
		toastPanel(toast.Root).Style(s.Direction(s.Vertical), s.Width(func() float32 { return min(ToastWidth, size.Get().Width-2*WindowMargin) }),
			s.Gap(SpaceXS), s.Padding(ToastPaddingY, ToastPaddingX))
		ui.Row().Style(s.Width(s.Fill), s.Gap(gap), s.Align(s.Start)).Children(func() {
			FirstLineIcon(icon, IconLarge, TextBody, LineBody).Style(s.TextColor(color))
			Body(toast.Title).Style(s.Grow(1), s.MinWidth(0), s.TextColor(s.Palette.Text))
			firstLine := s.Of(s.AlignSelf(s.Start), s.Margin((Scaled(TextBody)*LineBody-HeightControlSmall)/2, 0, 0, 0), s.NoShrink(true))
			if toast.Action != "" {
				// The action sits on the title's line, as a link beside
				// the message rather than a second full-width button. On
				// the canvas panel it is body ink, not the inverse text a
				// tooltip uses; at rest it must read as an action, not as
				// a disabled control.
				toast.ActionButton().Style(firstLine, s.Height(HeightControlSmall), s.Padding(0, Scaled(ControlPaddingXSmall)), s.Radius(RadiusInner), s.Align(s.Center),
					s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(WeightMedium)), s.TextColor(s.Palette.Text),
					s.Hover(s.Background(P.MutedHover))).Children(func() {
					ui.Text(toast.Action).Style(s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(WeightMedium)), s.TextColor(s.Palette.Text), s.Underline(true))
				})
			}
			Tip(toast.CloseButton().Label(locales.DismissNotification()), locales.DismissNotification()).
				Style(firstLine, s.Width(HeightControlSmall), s.Height(HeightControlSmall), s.Radius(RadiusControl), s.Align(s.Center), s.Justify(s.Center), s.TextColor(s.Palette.TextMuted),
					s.Hover(s.Background(P.MutedHover)), s.Pressed(s.Background(P.MutedPressed))).
				Children(func() { ui.Icon(closeIcon).Style(s.Width(IconInline), s.Height(IconInline)) })
		})
		if toast.Description != "" {
			ui.Text(toast.Description).Style(s.Width(s.Fill), s.Padding(0, HeightControlSmall+gap, 0, IconLarge+gap), s.FontSize(Scaled(TextMeta)), s.TextColor(s.Palette.TextMuted))
		}
	})
}
