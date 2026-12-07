package app

import (
	"slices"
	"strconv"
	"time"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// noticeHistoryLimit is how many notices the center keeps. Like VS Code's
// notification list, it holds the recent past in memory only: a notice older
// than the last fifty is gone, and none of it is written to disk.
const noticeHistoryLimit = 50

var notificationIcon = lucide.Bell()

// noticeCenter holds the queue of notices waiting for a toast, and the list's
// own UI state. Its fields are guarded by the app's mu except expanded,
// which belongs to the UI thread like MyGo's other widget state.
type noticeCenter struct {
	open     bool
	pending  []notice
	nextID   uint64
	expanded map[uint64]*bool
}

// noticeCenter is the app's own notification state. Its fields are read and
// written under a.mu, except expanded, which MyGo's disclosure owns on the UI
// thread.
func (a *app) noticeCenter() *noticeCenter { return &a.noticeUI }

// notificationItems is the history as the list sees it: a copy, so the UI
// never walks a slice a background notice can append to.
func (a *app) notificationItems() []notice {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.notices)
}

func (a *app) notificationOpen() bool {
	center := a.noticeCenter()
	a.mu.Lock()
	defer a.mu.Unlock()
	return center.open
}

// noticeUnread counts errors and warnings not yet seen in the center. Info
// and success notices never make a badge: they are news, not something to
// act on later.
func (a *app) noticeUnread() (errors, warnings int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, n := range a.notices {
		if n.read || n.level < noticeWarning || n.level == noticeCancelled {
			continue
		}
		if n.level == noticeError {
			errors++
		} else {
			warnings++
		}
	}
	return errors, warnings
}

// openNotifications shows the list and marks everything in it read. Opening
// the list is what acknowledges a background error, not closing its toast.
func (a *app) openNotifications() {
	center := a.noticeCenter()
	a.mu.Lock()
	for i := range a.notices {
		a.notices[i].read = true
	}
	center.open = true
	a.mu.Unlock()
	a.invalidate()
}

// clearNotifications empties the history and any notices still waiting to be
// shown as toasts. It leaves the last status line intact.
func (a *app) clearNotifications() {
	center := a.noticeCenter()
	a.mu.Lock()
	a.notices = nil
	center.pending = nil
	a.mu.Unlock()
	clear(center.expanded)
	a.invalidate()
}

// dismissNotice removes one entry, and with it anything left to act on.
func (a *app) dismissNotice(id uint64) {
	center := a.noticeCenter()
	a.mu.Lock()
	if i := a.noticeIndex(id); i >= 0 {
		a.notices = slices.Delete(a.notices, i, i+1)
	}
	a.mu.Unlock()
	delete(center.expanded, id)
	a.invalidate()
}

// noticeDismissed reports whether the stable id of a neverShowAgain notice
// was suppressed. The saved value is an id, never the localized text.
func (a *app) noticeDismissed(id string) bool {
	if id == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Contains(a.dismissedNotices, id)
}

// suppressNotice removes one notice forever, under its stable id, and saves
// that id for the next launch. Settings can reset the choice later.
func (a *app) suppressNotice(id uint64) {
	a.mu.Lock()
	i := a.noticeIndex(id)
	if i < 0 || a.notices[i].neverShowAgain == "" {
		a.mu.Unlock()
		return
	}
	key := a.notices[i].neverShowAgain
	a.notices = slices.Delete(a.notices, i, i+1)
	if !slices.Contains(a.dismissedNotices, key) {
		a.dismissedNotices = append(slices.Clone(a.dismissedNotices), key)
		slices.Sort(a.dismissedNotices)
	}
	center := a.noticeCenter()
	center.pending = slices.DeleteFunc(center.pending, func(n notice) bool { return n.id == id })
	delete(center.expanded, id)
	a.mu.Unlock()
	a.bypassSettingsSave()
	_ = a.persistSettings()
	a.invalidate()
}

// resetDismissedNotices makes every neverShowAgain notice available again.
func (a *app) resetDismissedNotices() {
	a.mu.Lock()
	if len(a.dismissedNotices) == 0 {
		a.mu.Unlock()
		return
	}
	a.dismissedNotices = nil
	a.mu.Unlock()
	a.bypassSettingsSave()
	_ = a.persistSettings()
	a.invalidate()
}

// markNoticeSpent records that a notice's action has been used. The center
// then stops offering it: replaying Undo on the next deletion would undo
// something the person never chose.
func (a *app) markNoticeSpent(id uint64) {
	a.mu.Lock()
	if i := a.noticeIndex(id); i >= 0 {
		a.notices[i].spent = true
	}
	a.mu.Unlock()
	a.invalidate()
}

// notificationAction runs a notice's action from the center, once. The run,
// the link and the history write happen on the UI thread, as a toast's action
// does.
func (a *app) notificationAction(id uint64) {
	c := ui.Current()
	a.mu.Lock()
	i := a.noticeIndex(id)
	if i < 0 || a.notices[i].spent || a.notices[i].action == "" ||
		(a.notices[i].run == nil && a.notices[i].openURL == "") ||
		a.notices[i].valid != nil && !a.notices[i].valid() {
		a.mu.Unlock()
		return
	}
	n := a.notices[i]
	if !n.persistent {
		a.notices[i].spent = true
	}
	a.mu.Unlock()
	if n.run != nil {
		n.run()
	}
	if n.openURL != "" {
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		c.Services().OpenURL(n.openURL)
	}
	a.invalidate()
}

// notificationAlternate runs a notice's second choice, as Overwrite beside
// Compare on a save conflict. Like the primary action it runs on the UI
// thread, and the conflict's choices stay until the save is resolved.
func (a *app) notificationAlternate(id uint64) {
	a.mu.Lock()
	i := a.noticeIndex(id)
	if i < 0 || a.notices[i].spent || a.notices[i].alternateRun == nil || a.notices[i].valid != nil && !a.notices[i].valid() {
		a.mu.Unlock()
		return
	}
	n := a.notices[i]
	if !n.persistent {
		a.notices[i].spent = true
	}
	a.mu.Unlock()
	n.alternateRun()
	a.invalidate()
}

// noticeIndex finds a notice by its in-memory id. The caller holds a.mu.
func (a *app) noticeIndex(id uint64) int {
	return slices.IndexFunc(a.notices, func(n notice) bool { return n.id == id })
}

// notificationButton is the status bar's entry to the list. The count is the
// unread errors and warnings, tinted by the worse of the two.
func (a *app) notificationButton(t *ui.Theme) {
	center := a.noticeCenter()
	open := a.notificationOpen()
	errors, warnings := a.noticeUnread()
	ink := t.Warning
	if errors > 0 {
		ink = uikit.Colors(t).Danger
	}
	b := uikit.ToolbarButton(locales.Notifications(), locales.Notifications(), false).
		Gap(t.Space(uikit.SpaceXS)).Padding(0, t.Space(uikit.SpaceS))
	b.Children(func() {
		ui.Icon(notificationIcon).Size(uikit.IconInline, uikit.IconInline)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if n := errors + warnings; n > 0 {
			// TODO(mygo 1.0): .Background(ink.Alpha(0.14)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.NoShrink(true), s.Height(uikit.HeightStatus-6), s.Radius(uikit.RadiusControl), s.Background(ink.Alpha(0.14)), s.Align(s.Center), s.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
				uikit.Caption(strconv.Itoa(n)).TextColor(ink).FontFeatures("tnum").SingleLine()
			})
		}
	})
	if b.Clicked() {
		if open {
			a.closeNotifications()
		} else {
			a.openNotifications()
		}
	}
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep center.open in a *ui.Signal and pass it
	ui.PopoverBase(b, &center.open, func(panel ui.Element) {
		a.notificationList(t, b, panel)
	})
}

func (a *app) closeNotifications() {
	a.noticeCenter().open = false
	a.invalidate()
}

// notificationList is the list itself, after VS Code's notification center:
// a title with icon-only Clear all and Hide, then one flat row per notice,
// separated by hairlines. Nothing inside the panel is a card of its own.
func (a *app) notificationList(t *ui.Theme, anchor, panel ui.Element) {
	c := ui.Current()
	items := a.notificationItems()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width, height := c.Size()
	// The bell is at the footer's end, so the list opens above it.
	panelWidth := min(420, width-32)
	uikit.PopoverPanel(panel).AttachTo(anchor, s.AnchorTopRight, s.AnchorBottomRight).
		Margin(0, 0, t.Space(uikit.SpaceS), 0).Padding(0).
		Width(panelWidth).MaxHeight(min(520, height-80)).
		Gap(0)

	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Width(s.Fill), s.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceS))).Children(func() {
		uikit.BodyStrong(locales.Notifications()).Grow(1)
		uikit.RowIconButton(locales.ClearAllNotifications(), locales.ClearAllNotifications(), lucide.BrushCleaning()).
			Disabled(len(items) == 0).OnClick(a.clearNotifications)
		uikit.RowIconButton(locales.HideNotifications(), locales.HideNotifications(), lucide.ChevronDown()).
			OnClick(a.closeNotifications)
	})
	center := a.noticeCenter()
	if len(items) == 0 {
		uikit.Hint(locales.NoNewNotifications()).FillWidth().Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceL))
		return
	}
	// TODO(mygo 1.0): .MaxHeight(min(440, height-160)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(s.Width(s.Fill), s.MinHeight(0), s.MaxHeight(min(440, height-160))).Children(func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			for _, item := range slices.Backward(items) {
				a.noticeRow(t, center, item)
			}
		})
	})
}

// noticeRow draws one notice as a row of a flat list: the level icon, the
// message with its time and a one-line detail, then its choices as quiet links
// at the right. The disclosure and dismiss marks wait for the pointer, keeping
// their room so nothing moves when they appear.
func (a *app) noticeRow(t *ui.Theme, center *noticeCenter, n notice) {
	if center.expanded == nil {
		center.expanded = make(map[uint64]*bool)
	}
	p := uikit.Colors(t)
	icon, ink := infoIcon, p.Info
	switch n.level {
	case noticeSuccess:
		icon, ink = successIcon, p.Success
	case noticeWarning:
		icon, ink = warningIcon, p.Warning
	case noticeError:
		icon, ink = errorIcon, p.Danger
	case noticeCancelled:
		icon, ink = infoIcon, p.Faint
	}
	expanded := center.expanded[n.id]
	if expanded == nil {
		expanded = new(false)
		center.expanded[n.id] = expanded
	}
	pad := t.Space(uikit.SpaceM)
	// The title starts after the level icon; the detail and the action row
	// start on that same edge, not one panel inset further right.
	inset := uikit.IconInline + t.Space(uikit.SpaceS)
	// The dismiss mark keeps its slot on the row's first line whether or not
	// the pointer shows it, so the time and the chevron do not move on hover.
	markSlot := float32(uikit.HeightRowAction)
	// TODO(mygo 1.0): .Padding(pad) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .BorderColor(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Column().Key("notification-"+strconv.FormatUint(n.id, 10)).Style(s.Width(s.Fill), s.Padding(pad, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceXS)), s.BorderColor(p.Border), s.BorderWidth(0, 0, 1, 0))
	row.Children(func() {
		summary := func(chevron float32) {
			// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Margin(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(icon).Size(uikit.IconInline, uikit.IconInline).Style(s.TextColor(ink), s.NoShrink(true), s.Margin(t.Space(uikit.SpaceXS), 0, 0, 0))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(0)).Children(func() {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Center)).Children(func() {
					uikit.Body(n.text).Grow(1).MinWidth(0)
					uikit.Meta(noticeTime(n.at)).TextColor(t.TextMuted).Shrink(0).SingleLine()
				})
				if n.detail != "" && !*expanded {
					uikit.Small(n.detail).TextColor(t.TextMuted).SingleLine()
				}
			})
			if n.detail != "" {
				slot := ui.Box().Size(markSlot, uikit.HeightRowAction).Style(s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
				slot.Children(func() {
					// TODO(mygo 1.0): .TextColor(p.Faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
					ui.Icon(chevronIcon).Size(uikit.IconInline, uikit.IconInline).
						Style(s.TextColor(p.Faint), s.NoShrink(true)).Rotate(180 * chevron)
				})
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if !row.Hovered() && !row.FocusWithin() {
					// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
					slot.Style(ui.LiveOpacity(0))
				}
			}
		}
		if n.detail != "" {
			col := ui.CollapsibleBase(expanded)
			col.Trigger.FillWidth().MinWidth(0).PaddingEnd(markSlot).Gap(t.Space(uikit.SpaceS)).
				AlignItems(s.Start).Children(func() {
				// TODO(mygo 1.0): .Progress is not in 1.0: see docs/ui/migration.md
				summary(col.Progress())
			})
			col.Panel(func() {
				uikit.Small(n.detail).TextColor(t.TextMuted).FillWidth().MinWidth(0).Selectable().
					Padding(0, markSlot, 0, inset)
			})
		} else {
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.PaddingEnd(markSlot), s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Start)).Children(func() {
				summary(-1)
			})
		}
		a.noticeActions(n, inset)
		// Absolute children are placed from the row's border edge, so the
		// inner padding puts the mark on the first line's center.
		dismiss := uikit.RowIconButton(locales.DismissNotification(), locales.DismissNotification(), closeIcon)
		dismiss.Absolute().Top(pad).Right(t.Space(uikit.SpaceL))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if !row.Hovered() && !row.FocusWithin() {
			dismiss.Style(ui.LiveOpacity(0))
		}
		dismiss.OnClick(func() { a.dismissNotice(n.id) })
	})
}

// noticeActions draws the notice's choices as quiet links at the row's end,
// as VS Code ends a notification: the main choice last, in the row's own ink,
// so it reads as the one the notice is for without a filled button inside the
// list.
func (a *app) noticeActions(n notice, inset float32) {
	c := ui.Current()
	hasAction := n.action != "" && (n.run != nil || n.openURL != "") && !n.spent && (n.valid == nil || n.valid())
	hasAlternate := n.alternate != "" && n.alternateRun != nil && !n.spent && (n.valid == nil || n.valid())
	if !hasAction && !hasAlternate && n.neverShowAgain == "" {
		return
	}
	t := c.Theme()
	markSlot := float32(uikit.HeightRowAction)
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Width(s.Fill), s.PaddingStart(inset), s.PaddingEnd(markSlot), s.Justify(s.End), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceS))).Children(func() {
		if hasAlternate {
			uikit.LinkButton(n.alternate).OnClick(func() { a.notificationAlternate(n.id) })
		}
		if n.neverShowAgain != "" {
			uikit.LinkButton(locales.DontShowAgain()).OnClick(func() { a.suppressNotice(n.id) })
		}
		if hasAction {
			uikit.LinkButton(n.action).TextColor(s.Palette.Text).OnClick(func() { a.notificationAction(n.id) })
		}
	})
}

// noticeTime is the timestamp beside a notice: a clock time today, and the
// date as well once the notice is older.
func noticeTime(at time.Time) string {
	if time.Since(at) < 24*time.Hour {
		return at.Format("15:04")
	}
	return at.Format("2006-01-02 15:04")
}
