package uikit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DialogHost is what a window does for the dialogs over it.
type DialogHost struct {
	// Changed reports when the first dialog opens and the last closes. Focus
	// alone cannot distinguish a dialog from a menu or a toast action.
	Changed func(open bool)
	// Opened runs as each dialog is made, before its content.
	Opened func()
	// Notice draws what happened while the dialog is open, in the dialog.
	// The style is for the row that shows it, if there is one. A plain one has
	// no icon: a confirmation already has its own.
	Notice func(style s.Attr, plain bool)
}

// HostDialogs serves the current window's dialogs until the view goes.
func HostDialogs(host DialogHost) {
	c := ui.Current()
	dialogs[c] = &dialogHost{DialogHost: host}
	ui.OnCleanup(func() { delete(dialogs, c) })
}

type dialogHost struct {
	DialogHost
	count int
}

var dialogs = make(map[*ui.Context]*dialogHost)

func dialogMounted() {
	c := ui.Current()
	host := dialogs[c]
	if host == nil {
		return
	}
	// Publish after the view settles: a dialog can replace another in the
	// same update, and a builder must not change other views.
	track := func(delta int) {
		host.count += delta
		c.Post(func() { host.Changed(host.count > 0) })
	}
	track(1)
	ui.OnCleanup(func() { track(-1) })
	host.Opened()
}

// DialogNotice is where a dialog shows what its own actions report, as toasts
// wait until it closes. DialogColumn and ConfirmDialog have one above their
// buttons; a dialog with its own layout places one there.
func DialogNotice() {
	if host := dialogs[ui.Current()]; host != nil {
		host.Notice(s.Of(), false)
	}
}

// DialogColumn holds a dialog's content in one of three width tiers inside
// Modal's shared padding, and keeps it inside the window as the window
// resizes. Callers choose the height; long content scrolls without moving the
// footer.
func DialogColumn(width float32) ui.Element {
	size := ui.Current().Size()
	// The panel keeps 16 points at each edge, then its own 24-point inset.
	column := ui.Column().Style(
		s.Width(func() float32 { return min(width, max(0, size.Get().Width-2*DialogPadding-2*WindowMargin)) }),
		s.MaxHeight(func() float32 { return max(0, size.Get().Height-2*DialogPadding-2*WindowMargin) }),
		s.MinHeight(0), s.Gap(DialogGap))
	if host := dialogs[ui.Current()]; host != nil {
		// The callers' content comes later; the order puts this below it and
		// above the footer.
		column.Children(func() { host.Notice(s.Order(1), false) })
	}
	return column
}

// PaneScroll is the scroll area of a pane or dialog that pads its sides by
// SpaceL or more. Its content keeps the pane's full width and the bar runs in
// that padding, so a bar that always shows never covers a field's end. Leave
// the width to it: a Width would hold it to the content's edge.
func PaneScroll() ui.Element {
	return ui.ScrollView().Style(s.MarginEnd(-ScrollGutter), s.PaddingEnd(ScrollGutter))
}

// FillScroll is the body of a pane whose fixed rows stand above a part that
// takes the room left, as a form over a list or an editor. scroll is the area
// that holds it: PaneScroll, or ui.ScrollView in a pane with no side padding.
// Its whole height is the room, so a rule above it goes on a column around it.
// The part that takes the room asks for FillHeight.
//
// Without it, a part with Grow(1) and MinHeight(0) is squeezed to nothing as
// the rows above it use the pane up, and a scroll area inside that part has no
// height left to scroll in.
func FillScroll(scroll ui.Element, gap float32, content func()) ui.Element {
	scroll.Style(s.Grow(1), s.MinHeight(0))
	room := scroll.Size()
	return scroll.Children(func() {
		ui.Column().Style(s.MinHeight(func() float32 { return room.Get().Height }), s.Shrink(0), s.Gap(gap)).Children(content)
	})
}

// FillHeight is the height of the part of a FillScroll that takes the room
// left: all of it, and never less than least, where the pane scrolls instead.
func FillHeight(least float32) s.Attr {
	return s.Of(s.Grow(1), s.Shrink(0), s.Height(least))
}

// DialogFooter holds a dialog's actions at its end. It has no rule above it:
// the dialog's own gap and the actions' inset carry the separation, as they do
// between every other pair of groups on the surface.
func DialogFooter() ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.Gap(SpaceM), s.Wrap(true), s.Align(s.Center), s.Justify(s.End), s.Padding(SpaceL, 0, 0, 0), s.Order(2))
}

// ModalFlush is a modal with no inset: its content owns the whole panel.
// It is for a command palette, whose input and rows run to the panel's edge;
// the panel hangs near the window's top as VS Code's quick open does, rather
// than sitting in the middle of the window. The title, a string or a binding,
// still names the dialog for assistive technology. It shows while open is
// true; Escape and a press outside the panel set open to false.
func ModalFlush[T ui.StringValue](open *ui.Signal[bool], title T, content func()) {
	size := ui.Current().Size()
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		dialogMounted()
		// The library centers a dialog's panel. A palette is a search that
		// opens where the eye starts reading, so its backdrop puts the panel
		// at the top edge with room to grow down.
		backdrop.Style(s.Background(P.Scrim), s.Justify(s.Start), s.Align(s.Center),
			s.Padding(func() s.Edges { return s.Pad(max(WindowMargin*2, size.Get().Height*0.08), 0, 0, 0) }))
		panel.Label(title).Style(s.Padding(0), s.Radius(RadiusCard), s.Background(P.Background), s.Overflow(s.Clip),
			ShadowPopover.Attr(),
			s.MaxWidth(func() float32 { return max(0, size.Get().Width-2*WindowMargin) }),
			s.MaxHeight(func() float32 { return max(0, size.Get().Height*0.5) }))
		content()
	})
}

// Modal is a dialog in the kit's desktop chrome over the dimmed window while
// open is true: DialogBase keeps the library's modal focus and dismissal
// rules, and gives the focus back to the opener as it closes; only the
// chrome is ours. title, a string or a binding, names the panel. content is
// made each time the dialog opens, and goes as it closes.
func Modal[T ui.StringValue](open *ui.Signal[bool], title T, content func()) {
	size := ui.Current().Size()
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		dialogMounted()
		backdrop.Style(s.Background(P.Scrim))
		panel.Label(title).Style(s.Padding(DialogPadding), s.Gap(DialogGap), s.Radius(RadiusDialog), s.Background(P.Background),
			ShadowDialog.Attr(hairline),
			s.MaxWidth(func() float32 { return max(0, size.Get().Width-2*WindowMargin) }),
			s.MaxHeight(func() float32 { return max(0, size.Get().Height-2*WindowMargin) }))
		content()
	})
}

// hairline is a dialog's edge, one Border point inside it: ShadowDialog has
// no ring of its own, as the popover and menu shadows do.
var hairline = s.BoxShadow{Spread: HairlineWidth, Color: P.Border, Inset: true}

// DialogTitle names a dialog: the heading role in the body text color.
func DialogTitle(title string) ui.Element {
	return Heading(title).Style(s.TextColor(s.Palette.Text))
}

// ConfirmSeverity is what a confirmation's icon, if any, says about the
// question: nothing (Info), a choice that needs care (Warning), or one that
// destroys something (Danger).
type ConfirmSeverity int

const (
	SeverityInfo ConfirmSeverity = iota
	SeverityWarning
	SeverityDanger
)

// ConfirmOptions is one question. Title is the question; Message explains it
// in body text and Detail adds a quiet line under that. Severity chooses the
// icon beside the title, and PrimaryDanger paints the primary action with the
// danger role. Primary is required; Secondary and Cancel are left out when
// empty. OnPrimary, OnSecondary and OnCancel run as their button is chosen,
// and OnCancel for Escape too. Each closes the dialog by setting its open
// signal to false, so one whose action fails can leave the question up; a
// choice without a function only closes the dialog.
type ConfirmOptions struct {
	Title         string
	Message       string
	Detail        string
	Severity      ConfirmSeverity
	Primary       string
	Secondary     string
	Cancel        string
	PrimaryDanger bool
	OnPrimary     func()
	OnSecondary   func()
	OnCancel      func()
}

// ConfirmDialog asks a question over the window while open is true, as
// macOS's and VS Code's message dialogs do. options gives the question as the
// dialog opens, so it reads the state it asks about then. The dialog is role
// alertdialog, named by the title and described by the message and detail,
// and its focus is trapped inside it. The buttons sit at its end in the order
// Secondary, Cancel, Primary: Primary is filled, Secondary outlined and Cancel
// a quiet text button. A destructive primary leaves the focus on Cancel, as
// macOS does, so Enter cancels; otherwise the focus starts on Primary and
// Enter chooses it. Escape cancels and a press outside does nothing. As it
// closes, the focus goes back to the control that opened it.
func ConfirmDialog(open *ui.Signal[bool], options func() ConfirmOptions) {
	c := ui.Current()
	size := c.Size()
	ui.Show(open, func() {
		dialogMounted()
		o := ui.Untrack(options)
		choose := func(fn func()) func() {
			if fn != nil {
				return fn
			}
			return func() { open.Set(false) }
		}
		var target ui.Element
		ui.Overlay(func() {
			backdrop := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center), s.Background(P.Scrim)).Modal()
			backdrop.OverlayShortcut(0, ui.KeyEscape, choose(o.OnCancel))
			backdrop.Children(func() {
				panel := ui.Column().Role(ui.RoleAlertDialog).Label(o.Title).Description(confirmDescription(o)).
					Style(s.Width(func() float32 { return min(DialogConfirm, max(0, size.Get().Width-2*WindowMargin)) }),
						s.MaxHeight(func() float32 { return max(0, size.Get().Height-2*WindowMargin) }),
						s.Overflow(s.Clip), s.Padding(SpaceL, SpaceXL), s.Gap(SpaceM), s.Radius(RadiusDialog), s.Background(P.Background),
						ShadowDialog.Attr(hairline))
				panel.Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(SpaceM), s.Align(s.Start)).Children(func() {
						if icon, ink, ok := confirmIcon(o.Severity); ok {
							FirstLineIcon(icon, IconLarge, TextBody, LineSmall).Style(s.TextColor(ink))
						}
						// All the text shares the title's left edge.
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(SpaceS)).Children(func() {
							// Tighter than prose, so a wrapped title reads as one.
							BodyStrong(o.Title).Style(s.LineHeight(LineSmall))
							if o.Message != "" {
								Body(o.Message).Style(s.TextColor(s.Palette.Text))
							}
							if o.Detail != "" {
								Hint(o.Detail)
							}
							if host := dialogs[c]; host != nil {
								host.Notice(s.Of(s.PaddingTop(SpaceS)), true)
							}
						})
					})
					ui.Row().Style(s.Width(s.Fill), s.Gap(SpaceM), s.Wrap(true), s.Align(s.Center), s.Justify(s.End), s.Padding(SpaceS, 0, 0, 0)).Children(func() {
						if o.Secondary != "" {
							// The three answers are one size.
							secondary(o.Secondary, HeightControl, RadiusControl, TextBody).OnClick(choose(o.OnSecondary))
						}
						if o.Cancel != "" {
							cancel := confirmCancelButton(o.Cancel).OnClick(choose(o.OnCancel))
							if o.PrimaryDanger {
								target = cancel
							}
						}
						if o.Primary != "" {
							// Build one button: a MyGo constructor already adds the
							// element to the footer, so making a second to replace
							// it would leave both in the dialog.
							var primary ui.Element
							if o.PrimaryDanger {
								primary = DestructiveButton(o.Primary)
							} else {
								primary = PrimaryButton(o.Primary)
								target = primary
							}
							primary.OnClick(func() {
								choose(o.OnPrimary)()
								// A question an action refused to close, as a save
								// that failed, keeps the keyboard on its default
								// answer for the retry.
								if open.Peek() {
									primary.Focus()
								}
							})
						}
					})
				})
			})
		})
		// The focus starts on the default button as the question opens. Given
		// after the overlay is made, it leaves MyGo's note of the element
		// that opened it intact, which gets it back as the overlay goes.
		if target != (ui.Element{}) {
			target.Focus()
		}
	})
}

// confirmDescription is what assistive technology reads after the title.
func confirmDescription(o ConfirmOptions) string {
	switch {
	case o.Message != "" && o.Detail != "":
		return o.Message + " " + o.Detail
	case o.Message != "":
		return o.Message
	default:
		return o.Detail
	}
}

// confirmIcon is the signal an icon carries, if the severity has one: info is
// the dialog's own question and needs no mark.
func confirmIcon(severity ConfirmSeverity) (*ui.SVG, s.Color, bool) {
	switch severity {
	case SeverityWarning:
		return warningIcon, s.Palette.Warning, true
	case SeverityDanger:
		return errorIcon, s.Palette.Danger, true
	}
	return nil, s.Color{}, false
}

// confirmCancelButton is a confirmation's quiet third choice: ink text with a
// wash under the pointer, lighter than the outlined secondary action. It is
// how Cancel stays distinct from a secondary such as "Don't Save". A disabled
// one keeps no face: MyGo dims it.
func confirmCancelButton(label string) ui.Element {
	b := ui.ButtonBase().Label(label).Style(s.Height(HeightControl), s.Padding(0, Scaled(ControlPaddingX)), s.Radius(RadiusControl), s.Align(s.Center), s.TextColor(s.Palette.Text),
		s.Hover(s.Background(P.MutedHover)), s.Pressed(s.Background(P.MutedPressed)), s.Disabled(s.Background(s.Transparent)))
	b.Children(func() { ui.Text(label).Style(s.FontSize(Scaled(TextBody)), s.FontWeight(s.Weight(WeightMedium))) })
	return b
}
