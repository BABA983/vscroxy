package app

import (
	"cmp"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// tabBar draws the window's document strip. The model supplies order, active,
// preview and dirty state; this maps each descriptor to the label, method and
// icon its page shows.
func (a *app) tabBar(t *ui.Theme) {
	tabs := see(func() []uikit.DocumentTab {
		g := a.tabsGroup()
		entries := g.tabs()
		active := g.active()
		items := make([]uikit.DocumentTab, len(entries))
		for i, e := range entries {
			id := e.id()
			item := uikit.DocumentTab{
				Title:    cmp.Or(e.title, locales.UntitledRequest()),
				Dirty:    e.dirty,
				Preview:  e.preview,
				Active:   id == active,
				Fixed:    e.fixed,
				Closable: !e.fixed && !e.busy,
				Pinned:   e.pinned,
				// The active tab is made anew as it becomes active, and that
				// is when it scrolls into view.
				Reveal: id == active,
			}
			if id.kind == pageRequest {
				if d := a.documentForTab(id); d != nil {
					item.Method = cmp.Or(d.protocol, d.composeMethod)
				}
			} else {
				item.Icon = tabIcon(id.kind)
			}
			items[i] = item
		}
		return items
	})
	tabAt := func(i int) (tabID, bool) {
		entries := a.tabsGroup().tabs()
		if i < 0 || i >= len(entries) {
			return tabID{}, false
		}
		return entries[i].id(), true
	}
	opts := uikit.DocumentTabsOptions{
		Tabs:          tabs,
		NewLabel:      locales.NewRequest(),
		OverflowLabel: locales.SearchOpenTabs(),
		OnActivate: act1(func(i int) {
			id, ok := tabAt(i)
			if !ok {
				return
			}
			// Choosing Live is choosing the traffic; Live after a close is not.
			if id.kind == pageLive {
				a.sidebarMode = sidebarTraffic
			}
			// A picker opened for one request does not reopen on another tab.
			if id.kind != pageRequest {
				a.envSelectOpen, a.envPickerFocus = false, false
			}
			a.activateTab(id)
		}),
		OnClose: act1(func(i int) {
			if id, ok := tabAt(i); ok {
				a.closeTab(id, false)
			}
		}),
		OnPin: act1(func(i int) {
			if id, ok := tabAt(i); ok {
				a.promoteTab(id)
			}
		}),
		OnNew:      act(a.openCompose),
		OnOverflow: func(anchor ui.Element) { a.openTabsPicker(t, anchor) },
		HasHistory: see(func() bool { return a.tabsGroup().canReopen() }),
		TabMenu: func(i int) func(*ui.Menu) {
			if id, ok := tabAt(i); ok {
				return a.tabContextMenu(id)
			}
			return nil
		},
		OnMove: func(from, to int) {
			act(func() {
				if id, ok := tabAt(from); ok {
					a.tabsGroup().move(id, to)
				}
			})()
		},
		// The environment belongs to the request being edited, so it appears
		// with a request tab and steps aside for Live, a session or a contract.
		Trailing: func() {
			ui.Show(see(func() bool { return a.tabsGroup().active().kind == pageRequest }), func() {
				a.environmentSelect(t)
			})
		},
	}
	uikit.DocumentTabs(opts)
	// The strip takes room from the list. When LIVE becomes active, a list
	// that follows traffic scrolls to its new end, as it would after a resize.
	ui.Watch(see(func() tabID { return a.tabsGroup().active() }), func(id, prev tabID) {
		if id == prev || id.kind != pageLive || !a.autoSelect {
			return
		}
		if view := a.views.activeView(); view != nil {
			view.list.ScrollTo(0, math.MaxFloat32)
		}
	})
}

// environmentSelect is the environment a request resolves its variables in,
// at the document strip's right end, with the eye that shows what the next
// send reads. It reads as chrome rather than a field: the name and chevron
// take a face only under the pointer, as Postman's environment switcher does.
func (a *app) environmentSelect(t *ui.Theme) {
	ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS)), style.Align(style.Center)).Children(func() {
		a.environmentControl(t)
		a.envQuickLookButton(t)
	})
}

// environmentControl is the environment name itself: the select, or the way
// to make one when none exists.
func (a *app) environmentControl(t *ui.Theme) {
	ui.Show(see(func() bool { return len(a.envs) > 0 }), func() {
		active := bound(&a.activeEnv)
		open := bound(&a.envSelectOpen)
		ui.Watch(active.Get, func(name, prev string) {
			if name == prev {
				return
			}
			if err := a.saveLocalEnvs(); err != nil {
				a.activeEnv = prev
				changed()
				a.fail(locales.Variables(), err)
			}
		})
		env := uikit.SelectBaseOpen(active, open)
		// The shortcut opens the picker as a click would: the trigger keeps
		// the keyboard, so the arrows move among the environments.
		ui.Watch(open.Get, func(v, prev bool) {
			if v && !prev && a.envPickerFocus {
				a.envPickerFocus = false
				// The trigger takes the keyboard once the picker it opened
				// is on screen, in the frame that draws it.
				if c := a.uiContext.Load(); c != nil {
					c.Post(func() { env.Trigger.Focus() })
				}
			}
		})
		trigger := uikit.Tip(env.Trigger.Key("active-environment").Label(locales.ActiveEnvironment()), locales.ActiveEnvironment())
		trigger.Style(
			style.MaxWidth(uikit.WidthWide), style.Height(uikit.HeightControlSmall),
			style.Padding(0, t.Space(uikit.SpaceS), 0, t.Space(uikit.SpaceCompact)),
			style.Gap(t.Space(uikit.SpaceXS)), style.Radius(uikit.RadiusControl),
			style.Align(style.Center), style.Background(style.Transparent),
			// The selector is chrome, not a field: its face appears under the
			// pointer, as Postman's environment switcher does.
			style.Hover(style.Background(t.Border)),
		)
		trigger.Children(func() {
			uikit.Caption(see(func() string { return cmp.Or(a.activeEnv, locales.NoEnvironment()) })).
				Style(style.TextColor(t.TextMuted), style.SingleLine(true), style.MinWidth(0), style.Grow(1))
			ui.Icon(chevronIcon).Style(style.Width(uikit.IconLarge), style.Height(uikit.IconLarge), style.TextColor(t.TextMuted))
		})
		uikit.SelectPopup(env, func(panel ui.Element) {
			panel.Style(style.MinWidth(uikit.WidthField), style.Padding(t.Space(uikit.SpaceXS)))
			for _, name := range append([]string{""}, a.envNames()...) {
				label := cmp.Or(name, locales.NoEnvironment())
				item := env.Item(name).Label(label).Style(
					style.Height(uikit.HeightRow), style.Padding(0, t.Space(uikit.SpaceM)),
					style.Gap(t.Space(uikit.SpaceM)), style.Radius(uikit.RadiusInner), style.Align(style.Center),
					style.Checked(style.TextColor(style.Palette.Text)),
					style.Focused(style.Background(uikit.P.Accent), style.TextColor(style.Palette.Text)))
				item.Children(func() {
					uikit.Small(label).Style(style.Grow(1), style.MinWidth(0), style.MaxWidth(uikit.WidthWide), style.SingleLine(true))
					if name == a.activeEnv {
						ui.Icon(checkIcon).Style(style.Width(uikit.IconInline), style.Height(uikit.IconInline), style.NoShrink(true))
					}
				})
			}
			ui.Box().Style(style.Height(uikit.HairlineWidth), style.Background(uikit.P.Border), style.Margin(t.Space(uikit.SpaceXS), 0))
			uikit.LinkButton(locales.ManageEnvironments()).OnClick(act(func() {
				open.Set(false)
				a.openVars()
			}))
		})
	}, func() {
		uikit.ToolbarButton(locales.ManageEnvironments2(), locales.AddAnEnvironmentForRequest(), false).
			Style(style.Height(uikit.HeightControlSmall), style.TextColor(t.TextMuted)).Children(func() {
			uikit.Caption(locales.NoEnvironment())
		}).OnClick(act(a.openVars))
	})
}

func tabIcon(kind page) *ui.SVG {
	switch kind {
	case pageLive:
		return captureIcon
	case pageSession:
		return clockIcon
	case pageRuns:
		return resumeIcon
	case pageRunReport:
		return lucide.ChartColumn()
	case pageDiagnostics:
		return lucide.ShieldCheck()
	case pageOverview:
		return overviewIcon
	case pageAPI:
		return apiIcon
	case pageDiff:
		return lucide.Diff()
	case pageSettings:
		return settingsIcon
	default:
		return requestIcon
	}
}

// tabPickerState is the strip's searchable list: its popover, query and
// highlighted row. It is small, in-memory state, like the palette's.
type tabPickerState struct {
	open  bool
	state *uikit.QuickPickState
}

// tabPickPrefix tells the two groups' ids apart: an open tab is activated,
// a closed one is restored.
const (
	tabPickOpen   = "open:"
	tabPickClosed = "closed:"
)

func tabPickID(prefix string, id tabID) string {
	return prefix + strconv.Itoa(int(id.kind)) + "\x00" + id.key
}

func parseTabPickID(value string) (tabID, bool) {
	prefix, rest, ok := strings.Cut(value, ":")
	if !ok || prefix != "open" && prefix != "closed" {
		return tabID{}, false
	}
	kind, key, ok := strings.Cut(rest, "\x00")
	if !ok {
		return tabID{}, false
	}
	n, err := strconv.Atoi(kind)
	if err != nil {
		return tabID{}, false
	}
	return tabID{kind: page(n), key: key}, true
}

// openTabsPicker is the strip's ⌄: a searchable list of the open tabs in
// recency order and the tabs closed before, as VS Code's open-editor quick
// pick. The popover is anchored to the strip's own button.
func (a *app) openTabsPicker(t *ui.Theme, anchor ui.Element) {
	s := &a.tabPicker
	if s.state == nil {
		s.state = uikit.NewQuickPickState()
	}
	uikit.QuickPick(anchor, uikit.QuickPickOptions{
		Open:        bound(&s.open),
		State:       s.state,
		Placeholder: locales.SearchTabs(),
		Empty:       locales.NoMatchingTabs(),
		Groups:      see(a.tabPickGroups),
		OnActivate: act1(func(value string) {
			id, ok := parseTabPickID(value)
			if !ok {
				return
			}
			if strings.HasPrefix(value, tabPickClosed) {
				a.reopenClosedDocumentID(id)
				return
			}
			if id.kind == pageLive {
				a.sidebarMode = sidebarTraffic
			}
			a.activateTab(id)
		}),
		OnClose: act1(func(value string) {
			if id, ok := parseTabPickID(value); ok && strings.HasPrefix(value, tabPickOpen) {
				a.closeTab(id, false)
			}
		}),
	})
}

// tabPickGroups lists all open tabs by recency, then the closed tabs newest
// first. A request row carries its method, unsaved mark and collection; the
// picker highlights the query on the title.
func (a *app) tabPickGroups() []uikit.QuickPickGroup {
	g := a.tabsGroup()
	entries := g.tabs()
	active := g.active()
	open := uikit.QuickPickGroup{Title: locales.OpenTabsGroup()}
	for _, id := range g.mru() {
		at := slices.IndexFunc(entries, func(e tabEntry) bool { return e.id() == id })
		if at < 0 {
			continue
		}
		e := entries[at]
		item := uikit.QuickPickItem{
			ID: tabPickID(tabPickOpen, id), Label: cmp.Or(e.title, locales.UntitledRequest()),
			Dirty: e.dirty, Closable: !e.fixed && !e.busy, Current: id == active,
		}
		a.fillTabPickItem(&item, id)
		open.Items = append(open.Items, item)
	}
	groups := []uikit.QuickPickGroup{open}
	closed := uikit.QuickPickGroup{Title: locales.RecentlyClosedGroup()}
	for _, c := range g.recentlyClosed() {
		id := c.tab.id()
		item := uikit.QuickPickItem{ID: tabPickID(tabPickClosed, id), Label: cmp.Or(c.tab.title, locales.UntitledRequest())}
		a.fillTabPickItem(&item, id)
		closed.Items = append(closed.Items, item)
	}
	if len(closed.Items) > 0 {
		groups = append(groups, closed)
	}
	return slices.DeleteFunc(groups, func(group uikit.QuickPickGroup) bool { return len(group.Items) == 0 })
}

// Open and recently closed requests match the same fields as the sidebar.
func (a *app) fillTabPickItem(item *uikit.QuickPickItem, id tabID) {
	if id.kind == pageRequest {
		d := a.documentForTab(id)
		if d == nil {
			d = a.closedDocs[id].doc
		}
		if d != nil {
			item.Method = cmp.Or(d.protocol, d.composeMethod)
			item.Detail = d.composeCollection
			if item.Detail == "" {
				if u, err := url.Parse(d.composeURL); err == nil {
					item.Detail = u.Host
				}
			}
			if d.composeWaiting {
				item.Detail = locales.Sending()
			}
			item.Search = item.Detail + " " + d.composeURL + " " + item.Method
			return
		}
	}
	item.Icon = tabIcon(id.kind)
}

// tabContextMenu is a tab's own right-click menu, as VS Code's editor tab
// menu: closes, the pin, and the request's address and place in the sidebar.
// Fixed tabs such as Live get only the closes that keep them.
func (a *app) tabContextMenu(id tabID) func(*ui.Menu) {
	return func(m *ui.Menu) {
		g := a.tabsGroup()
		e, ok := g.find(id)
		if !ok {
			return
		}
		entries := g.tabs()
		at := g.indexOf(id)
		closable, right := 0, 0
		for i, other := range entries {
			if other.id() == id || other.fixed || other.pinned || other.busy {
				continue
			}
			closable++
			if i > at {
				right++
			}
		}
		commands := a.actions()
		var items []action
		if id.kind == pageRequest {
			if d := a.documentForTab(id); d != nil {
				items = append(items, do("tab.duplicate", locales.DuplicateAsNewRequest(), func() { a.duplicateDocument(d) }).
					when(!d.composeWaiting, "").keys(ui.Cmd, ui.KeyD).in("edit"))
			}
		}
		if !e.fixed {
			items = append(items, do("tab.close", locales.Close(), func() { a.closeTab(id, false) }).
				when(!e.busy, "").keys(ui.Cmd, ui.KeyW).in("close"))
		}
		items = append(items,
			do("tab.close-others", locales.CloseOtherTabs(), func() { a.closeOtherTabs(id) }).
				when(closable > 0, "").in("close"),
			do("tab.close-right", locales.CloseTabsToTheRight(), func() { a.closeTabsToRight(id) }).
				when(right > 0, "").in("close"),
			pick(commands, "request.close-saved").in("close"),
			do("tab.close-all", locales.CloseAllTabs(), a.closeAllDocuments).
				when(closable > 0 || !e.fixed && !e.pinned && !e.busy, "").in("close"),
			pick(commands, "request.reopen-closed").in("restore"),
		)
		if !e.fixed {
			label := locales.PinTab()
			if e.pinned {
				label = locales.UnpinTab()
			}
			items = append(items, do("tab.pin", label, func() { a.toggleTabPin(id) }).in("pin"))
		}
		if id.kind == pageRequest {
			if d := a.documentForTab(id); d != nil {
				if !requestURLNeedsHost(d.composeURL) {
					items = append(items, do("tab.copy-url", locales.CopyUrl(), func() {
						ui.Current().WriteClipboard(d.composeURL)
						a.done(locales.CopiedUrl())
					}).in("nav"))
				}
				items = append(items, do("tab.reveal", locales.RevealInSidebar(), func() {
					a.revealDocumentInSidebar(d)
				}).in("nav"))
			}
		}
		actionMenu(m, items)
	}
}
