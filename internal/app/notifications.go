package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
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
// own UI state. Its fields are guarded by the app's mu except expanded, whose
// signals are made and read on the UI thread.
type noticeCenter struct {
	open     bool
	pending  []notice
	nextID   uint64
	expanded map[uint64]*ui.Signal[bool]
}

// noticeCenter is the app's own notification state. Its fields are read and
// written under a.mu, except expanded, which the notice rows own on the UI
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
		c.OpenURL(n.openURL)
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
	open := bindField(&center.open)
	b := uikit.ToolbarButton(locales.Notifications(), locales.Notifications(), false).
		Style(s.Gap(t.Space(uikit.SpaceXS)), s.Padding(0, t.Space(uikit.SpaceS)))
	b.Children(func() {
		ui.Icon(notificationIcon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline))
		// The badge alone follows the history; the button and its list stay
		// mounted, so a notice arriving does not close an open list.
		ui.DynamicOn(derive(func() string {
			errors, warnings := a.noticeUnread()
			return strconv.Itoa(errors) + ":" + strconv.Itoa(warnings)
		}).Get,

			func(count string) {
				n, ink := a.noticeUnreadTotal()
				if n == 0 {
					return
				}
				ui.Row().Style(s.NoShrink(true), s.Height(uikit.HeightStatus-6), s.Radius(uikit.RadiusControl), s.Background(uikit.WashStatus(ink)), s.Align(s.Center), s.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
					uikit.Caption(strconv.Itoa(n)).Style(s.TextColor(ink), s.FontFeatures("tnum"), s.SingleLine(true))
				})
			})
	})
	b.OnClick(act(func() {
		if a.notificationOpen() {
			a.closeNotifications()
		} else {
			a.openNotifications()
		}
	}))
	// The bell is at the footer's end, so the list opens above it.
	ui.PopoverBase(b, open, func(panel ui.Element) {
		a.notificationList(t, b, panel)
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: t.Space(uikit.SpaceS)})
}

// noticeUnreadTotal is the badge's number and the ink of the worse level in
// it.
func (a *app) noticeUnreadTotal() (int, s.Color) {
	errors, warnings := a.noticeUnread()
	if errors > 0 {
		t := ui.Untrack(ui.Current().Theme)
		return errors + warnings, uikit.Colors(t).Danger
	}
	return warnings, uikit.Colors(ui.Untrack(ui.Current().Theme)).Warning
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
	size := c.Size()
	uikit.PopoverPanel(panel).Style(
		s.Margin(0, 0, t.Space(uikit.SpaceS), 0), s.Padding(0),
		s.Width(func() float32 { return min(420, size.Get().Width-32) }),
		s.MaxHeight(func() float32 { return min(520, size.Get().Height-80) }),
		s.Gap(0),
	)
	ui.Row().Style(s.Width(s.Fill), s.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceS))).Children(func() {
		uikit.BodyStrong(locales.Notifications()).Style(s.Grow(1))
		uikit.RowIconButton(locales.ClearAllNotifications(), locales.ClearAllNotifications(), lucide.BrushCleaning()).
			Disabled(derive(func() bool { return len(a.notificationItems()) == 0 }).Get).OnClick(act(a.clearNotifications))
		uikit.RowIconButton(locales.HideNotifications(), locales.HideNotifications(), lucide.ChevronDown()).
			OnClick(act(a.closeNotifications))
	})
	ui.Show(derive(func() bool { return len(a.notificationItems()) == 0 }), func() {
		uikit.Hint(locales.NoNewNotifications()).Style(s.Width(s.Fill), s.Padding(t.Space(uikit.SpaceL), t.Space(uikit.SpaceL)))
	})
	ui.ScrollView().ScrollbarStyle(uikit.SmallScrollbar).Style(s.Width(s.Fill), s.MinHeight(0), s.MaxHeight(func() float32 { return min(440, size.Get().Height-160) })).Children(func() {
		// A notice is acted on or spent in place; its row follows that and
		// the history, and the folds keep their own signals.
		ui.DynamicOn(derive(a.noticeListKey).Get, func(string) {
			center := a.noticeCenter()
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				for _, item := range slices.Backward(a.notificationItems()) {
					a.noticeRow(t, center, item)
				}
			})
		})
	})
}

// noticeListKey changes when the history or a notice's choices do; the
// panel's rows are made again then.
func (a *app) noticeListKey() string {
	var b strings.Builder
	for _, n := range a.notificationItems() {
		fmt.Fprintf(&b, "%d|%d|%t|%t|%s|%s|%s|%s|%s|%t;", n.id, n.level, n.read, n.spent, n.text, n.detail, n.action, n.alternate, n.neverShowAgain, n.valid == nil || n.valid())
	}
	return b.String()
}

// noticeRow draws one notice as a row of a flat list: the level icon, the
// message with its time and a one-line detail, then its choices as quiet links
// at the right. The disclosure and dismiss marks wait for the pointer, keeping
// their room so nothing moves when they appear.
func (a *app) noticeRow(t *ui.Theme, center *noticeCenter, n notice) {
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
	expanded := center.expandedSignal(n.id)
	pad := t.Space(uikit.SpaceM)
	// The title starts after the level icon; the detail and the action row
	// start on that same edge, not one panel inset further right.
	inset := uikit.IconInline + t.Space(uikit.SpaceS)
	// The dismiss mark keeps its slot on the row's first line whether or not
	// the pointer shows it, so the time and the chevron do not move on hover.
	markSlot := float32(uikit.HeightRowAction)
	hovered := ui.NewSignal(false)
	row := ui.Column().Key("notification-"+strconv.FormatUint(n.id, 10)).Style(s.Width(s.Fill), s.Padding(pad, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceXS)), s.BorderColor(p.Border), s.BorderWidth(0, 0, 1, 0))
	row.OnHover(hovered.Set)
	// The marks appear for the pointer or the keyboard focus, as before.
	marksShown := func() s.Attr {
		if hovered.Get() || row.FocusWithin() {
			return s.Attr{}
		}
		return s.Opacity(0)
	}
	row.Children(func() {
		summary := func() {
			ui.Icon(icon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(ink), s.NoShrink(true), s.Margin(t.Space(uikit.SpaceXS), 0, 0, 0))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(0)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Center)).Children(func() {
					uikit.Body(n.text).Style(s.Grow(1), s.MinWidth(0))
					uikit.Meta(noticeTime(n.at)).Style(s.TextColor(s.Palette.TextMuted), s.Shrink(0), s.SingleLine(true))
				})
				ui.Show(derive(func() bool { return n.detail != "" && !expanded.Get() }), func() {
					uikit.Small(n.detail).Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			})
			if n.detail != "" {
				slot := ui.Box().Style(s.Width(markSlot), s.Height(uikit.HeightRowAction), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Dynamic(marksShown))
				slot.Children(func() {
					ui.Icon(chevronIcon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline),
						s.TextColor(p.Faint), s.NoShrink(true), s.Rotate(func() float32 {
							if expanded.Get() {
								return 180
							}
							return 0
						}))
				})
			}
		}
		if n.detail != "" {
			col := ui.CollapsibleBase(expanded)
			col.Trigger.Style(s.Width(s.Fill), s.MinWidth(0), s.PaddingEnd(markSlot), s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Start)).
				Children(summary)
			col.Panel(func(panel ui.Element) {
				panel.Children(func() {
					uikit.Small(n.detail).Style(s.TextColor(s.Palette.TextMuted), s.Width(s.Fill), s.MinWidth(0), s.Padding(0, markSlot, 0, inset)).Selectable()
				})
			})
		} else {
			ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.PaddingEnd(markSlot), s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Start)).Children(summary)
		}
		a.noticeActions(n, inset)
		// Absolute children are placed from the row's border edge, so the
		// inner padding puts the mark on the first line's center.
		dismiss := uikit.RowIconButton(locales.DismissNotification(), locales.DismissNotification(), closeIcon)
		dismiss.Style(s.Position(s.Absolute), s.Top(pad), s.Right(t.Space(uikit.SpaceL)), s.Dynamic(marksShown))
		dismiss.OnClick(act(func() { a.dismissNotice(n.id) }))
	})
}

// expandedSignal is one notice's disclosure, kept for as long as the center
// holds it, so a new notice does not fold the others.
func (c *noticeCenter) expandedSignal(id uint64) *ui.Signal[bool] {
	if c.expanded == nil {
		c.expanded = make(map[uint64]*ui.Signal[bool])
	}
	if c.expanded[id] == nil {
		c.expanded[id] = ui.NewSignal(false)
	}
	return c.expanded[id]
}

// noticeActions draws the notice's choices as quiet links at the row's end,
// as VS Code ends a notification: the main choice last, in the row's own ink,
// so it reads as the one the notice is for without a filled button inside the
// list.
func (a *app) noticeActions(n notice, inset float32) {
	hasAction := n.action != "" && (n.run != nil || n.openURL != "") && !n.spent && (n.valid == nil || n.valid())
	hasAlternate := n.alternate != "" && n.alternateRun != nil && !n.spent && (n.valid == nil || n.valid())
	if !hasAction && !hasAlternate && n.neverShowAgain == "" {
		return
	}
	t := ui.Untrack(ui.Current().Theme)
	markSlot := float32(uikit.HeightRowAction)
	ui.Row().Style(s.Width(s.Fill), s.PaddingStart(inset), s.PaddingEnd(markSlot), s.Justify(s.End), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceS))).Children(func() {
		if hasAlternate {
			uikit.LinkButton(n.alternate).OnClick(act(func() { a.notificationAlternate(n.id) }))
		}
		if n.neverShowAgain != "" {
			uikit.LinkButton(locales.DontShowAgain()).OnClick(act(func() { a.suppressNotice(n.id) }))
		}
		if hasAction {
			uikit.LinkButton(n.action).Style(s.TextColor(s.Palette.Text)).OnClick(act(func() { a.notificationAction(n.id) }))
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
