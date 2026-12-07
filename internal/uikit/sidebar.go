package uikit

// The sidebar's own list. MyGo's ui.Sidebar is a scroll that owns its items, so
// a tree inside it cannot scroll on its own, and its rows take only an SVG, so
// an app's own icon had no slot. This list is the same source list without the
// scroll: the region that holds it scrolls, or the tree inside it does, and a
// row's icon is either a glyph or a bitmap.

import (
	"cmp"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// splitterHandle is the hit height of the divider between two panes: a grab
// area a few points taller than its one-point line.
const splitterHandle = 7

// sidebarList is one list's state across frames: the rows it holds, the one the
// keyboard is on, and the letters typed to find a row.
type sidebarList struct {
	chosen *string
	ids    []string
	labels []string
	// changed tells the next build that a click or the keys moved the choice,
	// and pending is the id they chose: the app may have put its own choice
	// back in the meantime, as a region synced from its filter does.
	changed bool
	pending string
	typed   string
	typedAt time.Time
	// focusVisible says the list took the keyboard focus since the pointer
	// last moved it: the chosen row then draws the theme's ring, while a
	// click keeps the source list's plain tint.
	focusVisible bool
}

// sidebarCurrent is the list being built, for the rows to add themselves to,
// and where the chosen row goes for assistive technology: the row is an element
// of this pass, so it is handed to the build that made it, never kept.
type sidebarCurrent struct {
	list   *sidebarList
	active func(ui.Element)
}

func currentSidebarList() *sidebarCurrent {
	c := ui.Current()
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	return ui.Local(c.Root(), "sidebar-list", func() sidebarCurrent { return sidebarCurrent{} })
}

// SidebarList is a sidebar region's list: rows that choose one id, moved with
// the arrows, Home, End and the first letters of a row, and read as a tree. It
// does not scroll: give it a Scroll, or a tree that scrolls inside it. label
// names the list for assistive technology. rows builds the rows, and onChoose
// runs once, with the id chosen, after the choice moved by a click or the keys.
func SidebarList(key, label string, chosen *string, onChoose func(id string), rows func()) ui.Element {
	c := ui.Current()
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	list := ui.Local(c.Root(), "sidebar:"+key, func() sidebarList { return sidebarList{} })
	list.chosen = chosen
	list.ids, list.labels = nil, nil
	var active ui.Element
	cur := currentSidebarList()
	savedList, savedActive := cur.list, cur.active
	cur.list, cur.active = list, func(row ui.Element) { active = row }
	// The choice is the row's tint, as a source list's is; the list itself
	// draws no ring around the whole region. The chosen row shows the ring
	// while the list has the keyboard, so Tab into it is visible.
	el := ui.Column().Key(key).Focusable().FocusRing(false).Role(ui.RoleTree).Label(label).Style(s.NoShrink(true), s.Gap(0))
	list.focusVisible = el.FocusVisible()
	// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
	el.HandleInput(func(ev ui.InputEvent) bool {
		// TODO(mygo 1.0): .key is not in 1.0: see docs/ui/migration.md
		return list.key(ev)
	})
	el.Children(rows)
	cur.list, cur.active = savedList, savedActive
	if active.Valid() {
		el.ActiveDescendant(active)
	} else if list.focusVisible {
		// A region with no chosen row of its own, as the Collections tree
		// region before a contract row is chosen, rings the whole region
		// while the keyboard is in it. It is drawn over the region: the
		// rows and the search fill its box.
		ring := Colors(c.Theme()).Primary
		width := max(float32(2), c.Theme().FocusRingWidth)
		el.DrawOver(func(p *ui.Painter, r ui.Rect) {
			p.Border(ui.Rect{X: r.X + width/2, Y: r.Y + width/2, W: r.W - width, H: r.H - width}, ring, width, 0)
		})
	}
	if list.changed {
		list.changed = false
		onChoose(list.pending)
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
	return el
}

// key moves the choice as a source list does, and reports whether it took the
// key: the arrows never scroll the region around the list.
func (l *sidebarList) key(ev ui.InputEvent) bool {
	if ev.Kind != ui.InputKeyDown || ev.Mods != 0 || len(l.ids) == 0 {
		return false
	}
	at := slices.Index(l.ids, *l.chosen)
	switch ev.Key {
	case ui.KeyDown:
		l.choose(min(at+1, len(l.ids)-1))
		return true
	case ui.KeyUp:
		if at < 0 {
			l.choose(0)
		} else {
			l.choose(max(at-1, 0))
		}
		return true
	case ui.KeyHome:
		l.choose(0)
		return true
	case ui.KeyEnd:
		l.choose(len(l.ids) - 1)
		return true
	}
	r, ok := typedRune(ev.Key)
	if !ok {
		return false
	}
	// The first letters of a row choose it, and the same letter again goes on
	// to the next row starting with it.
	now := time.Now()
	if now.Sub(l.typedAt) > time.Second {
		l.typed = ""
	}
	l.typed += string(r)
	l.typedAt = now
	text, from := l.typed, at
	if strings.Count(text, text[:1]) == len(text) {
		text = text[:1]
		if at >= 0 {
			from = at + 1
		}
	}
	for k := range len(l.ids) {
		j := (max(from, 0) + k) % len(l.ids)
		if strings.HasPrefix(strings.ToLower(l.labels[j]), strings.ToLower(text)) {
			l.choose(j)
			return true
		}
	}
	return false
}

// choose makes row at the choice, and says whether it moved.
func (l *sidebarList) choose(at int) bool {
	if at < 0 || at >= len(l.ids) || l.ids[at] == *l.chosen {
		return false
	}
	*l.chosen, l.pending, l.changed = l.ids[at], l.ids[at], true
	return true
}

// typedRune is the letter, digit or space a key types without modifiers.
func typedRune(key ui.Key) (rune, bool) {
	switch {
	case key >= ui.KeyA && key <= ui.KeyZ:
		return 'a' + rune(key-ui.KeyA), true
	case key >= ui.Key0 && key <= ui.Key9:
		return '0' + rune(key-ui.Key0), true
	case key == ui.KeySpace:
		return ' ', true
	}
	return 0, false
}

// SidebarItem is a row of a SidebarList that chooses id: 24 high, inset from the
// edge, a fixed icon slot, the label, and whatever the caller adds after it, as
// a count.
func SidebarItem(id string, icon *ui.SVG, label string, chosen, active bool) ui.Element {
	return sidebarRow(id, label, chosen, active, func(ink s.Color) {
		ui.Icon(cmp.Or(icon, SidebarDot)).Size(IconLarge, IconLarge).Style(s.TextColor(ink))
	})
}

// SidebarItemImage is SidebarItem whose icon is a bitmap, as an app's own icon
// is.
func SidebarItemImage(id string, src ui.ImageSource, label string, chosen, active bool) ui.Element {
	return sidebarRow(id, label, chosen, active, func(s.Color) {
		ui.Image(src).Size(IconLarge, IconLarge)
	})
}

// LetterSquare is a name's first letter in a neutral block, where an icon
// would sit: the control face, not a color of its own, so an app the system
// cannot picture and a host without a favicon look alike. size is the block's
// edge; ink colors the letter.
func LetterSquare(label string, size float32, ink s.Color) ui.Element {
	c := ui.Current()
	t := c.Theme()
	letter := "?"
	if r := []rune(strings.TrimSpace(label)); len(r) > 0 {
		letter = strings.ToUpper(string(r[0]))
	}
	// TODO(mygo 1.0): .Background(Colors(t).Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Size(size, size).Style(s.NoShrink(true), s.Justify(s.Center), s.Align(s.Center), s.Radius(RadiusControl), s.Background(Colors(t).Muted)).Children(func() {
		ui.Text(letter).Style(s.FontSize(Scaled(TextMeta)), s.FontWeight(s.Weight(WeightMedium)), s.TextColor(ink), s.SingleLine(true))
	})
}

// sidebarRow draws one row and adds it to the list being built. The ink is taken
// as the row is built, so the row keeps the pointer it had the frame before and
// asks for one more frame to catch up: a hover is a color change, not a layout
// change.
func sidebarRow(id, label string, chosen, active bool, icon func(ink s.Color)) ui.Element {
	return sidebarRowSized(id, label, chosen, active, icon,
		HeightRow, RadiusControl, SpaceS, TextBody, false)
}

// SettingsSidebarItem is the settings navigation row: 32 points tall,
// 8-point corners, 12-point text and a raised canvas face when selected.
func SettingsSidebarItem(id string, icon *ui.SVG, label string, chosen, active bool) ui.Element {
	return sidebarRowSized(id, label, chosen, active, func(ink s.Color) {
		ui.Icon(cmp.Or(icon, SidebarDot)).Size(IconLarge, IconLarge).Style(s.TextColor(ink))
	}, HeightSidebarRow, RadiusPanel, SpaceCompact, TextSmall, true)
}

func sidebarRowSized(id, label string, chosen, active bool, icon func(ink s.Color), height, radius, padX, textSize float32, nav bool) ui.Element {
	c := ui.Current()
	t, p := c.Theme(), Colors(c.Theme())
	key := id
	if nav {
		key = "settings-" + id
	}
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	hovered := ui.Local(c.Root(), "sidebar-hover:"+key, func() bool { return false })
	ink, iconInk := s.Palette.TextMuted, p.Faint
	if chosen || *hovered {
		ink, iconInk = s.Palette.Text, s.Palette.TextMuted
	}
	// TODO(mygo 1.0): .Gap(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(padX)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Margin(t.Space(SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Key(id).Style(s.Height(height), s.NoShrink(true), s.Align(s.Center), s.Gap(t.Space(SpaceS)), s.Padding(0, t.Space(padX)), s.Margin(0, t.Space(SpaceS)), s.Radius(radius), s.TextColor(ink)).Role(ui.RoleTreeItem).Level(1)
	if chosen {
		// A chosen row takes the same wash in either list: Settings draws
		// its categories on the page's own surface, so a lighter face would
		// not show there.
		Selected(row, active)
		// The keyboard's visit to the list is the theme's focus ring on the
		// row. A click keeps the tint alone, as a source list's does.
		if cur := currentSidebarList(); cur.list != nil && cur.list.focusVisible {
			// TODO(mygo 1.0): .Border is an attribute now: put s.Border(…) in the element's Style, given a signal or a function of the state
			row.Border(max(float32(2), t.FocusRingWidth), Colors(t).Primary)
		}
	}
	row.Children(func() {
		ui.Row().Style(s.Width(IconLarge), s.NoShrink(true), s.Justify(s.Center), s.Align(s.Center)).Children(func() { icon(iconInk) })
		ui.Text(label).Style(s.FontSize(Scaled(textSize)), s.TextColor(ink), s.SingleLine(true), s.Grow(1))
	})
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if row.Hovered() != *hovered {
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		*hovered = row.Hovered()
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
	if cur := currentSidebarList(); cur.list != nil {
		list := cur.list
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		if row.Clicked() && *list.chosen != id {
			*list.chosen, list.pending, list.changed = id, id, true
		}
		list.ids = append(list.ids, id)
		list.labels = append(list.labels, label)
		if chosen && cur.active != nil {
			cur.active(row)
		}
	}
	return row
}

// SidebarPane is one region of a SidebarPanes stack: a heading that stays,
// a body that folds away, and the body's height while it is not the last
// open region.
type SidebarPane struct {
	ID    string
	Title string
	// Open folds the body away. A nil Open is a region that cannot fold.
	Open *bool
	// Height is the body's height in DIPs while another open region below
	// it grows; Default is what a double click on a divider restores. The
	// app keeps Height across frames and launches.
	Height  *float32
	Default float32
	// Min is the smallest body height while the region is open, in DIPs.
	Min float32
	// Trailing draws what the heading offers at its far end, as the Sources
	// switch or the Collections menu.
	Trailing func()
	Body     func()
}

// SidebarPanes stacks foldable regions under fixed chrome, as VS Code's
// PaneView does. A heading stays while its body folds away, so a folded
// region costs one row. The last open region takes the room the others
// leave, which is why the collections list grows to the bottom once the
// regions above it fold; the regions above it keep their own heights, so a
// short list does not stretch into blank space. A divider between two open
// bodies drags: it changes the heights above it in DIPs, and the last open
// body gives or takes the difference. A double click puts both sides back to
// their defaults.
//
// available is the height the fixed chrome leaves. The stack fills it while
// the regions' minimums fit; when they do not, every body goes to its
// minimum and the whole middle scrolls, rather than a body being cut off by
// the window. Each body also scrolls inside itself, so a list longer than
// its region keeps its heading and the regions below it.
func SidebarPanes(key string, available float32, panes []SidebarPane) ui.Element {
	c := ui.Current()
	t := c.Theme()
	last := -1
	for i, pane := range panes {
		if pane.Open == nil || *pane.Open {
			last = i
		}
	}
	// The minimum is every heading plus every open body's least height and
	// the dividers between open bodies: the point where the middle stops
	// compressing and starts scrolling.
	least, compactLeast := float32(0), float32(0)
	open := 0
	for _, pane := range panes {
		least += HeightStatus + t.Space(SpaceM)
		compactLeast += HeightStatus
		if pane.Open == nil || *pane.Open {
			least += max(pane.Min, HeightRow)
			compactLeast += max(pane.Min, HeightRow)
			if open > 0 {
				least += 7
				compactLeast += 7
			}
			open++
		}
	}
	// A short middle drops the headings' breathing room before it scrolls:
	// the regions keep their rows, and Collections keeps its few.
	compact := available > 0 && available < least
	minimum := least
	if compact {
		minimum = compactLeast
	}
	stackH := max(available, minimum)
	scroll := ui.ScrollView().Key(key).Style(s.Grow(1), s.MinHeight(0))
	scroll.Children(func() {
		// TODO(mygo 1.0): .Height(stackH) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		stack := ui.Column().Key(key+"-stack").Style(s.Width(s.Fill), s.Height(stackH))
		var handles, lines []ui.Element
		var gaps [][2]int
		bodies := make([]ui.Element, len(panes))
		stack.Children(func() {
			previous := -1
			for i, pane := range panes {
				open := pane.Open == nil || *pane.Open
				// A folded region between two open ones keeps its heading,
				// but the divider belongs to the two bodies it resizes, so
				// it sits just above the next open heading.
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if open && previous >= 0 {
					handle := ui.Column().Key("divider:"+panes[previous].ID).Style(s.Height(splitterHandle), s.NoShrink(true), s.Width(s.Fill), s.Justify(s.Center), s.Cursor(s.CursorResizeNS))
					var line ui.Element
					handle.Children(func() {
						// The boundary is a drag handle, not a rule: the regions
						// are told apart by their space, and the line appears
						// under the pointer or while dragging.
						line = ui.Box().Style(s.Height(HairlineWidth), s.Background(s.Transparent))
					})
					handles, lines = append(handles, handle), append(lines, line)
					gaps = append(gaps, [2]int{previous, i})
				}
				SidebarHeading(pane.Title, pane.Open, pane.Trailing, compact)
				if !open {
					continue
				}
				// TODO(mygo 1.0): .MinHeight(max(pane.Min, HeightRow)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				body := ui.Column().Key(pane.ID+"-body").Style(s.MinHeight(max(pane.Min, HeightRow)), s.Overflow(s.Clip))
				if i == last {
					// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
					body.Grow(1)
				} else {
					// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
					// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
					body.Height(heightOf(pane)).Shrink(1)
				}
				body.Children(pane.Body)
				bodies[i] = body
				previous = i
			}
		})
		for i, handle := range handles {
			a, b := panes[gaps[i][0]], panes[gaps[i][1]]
			_, dy, held := handle.Dragged()
			if held || handle.Hovered() {
				lines[i].Background(s.Palette.Text.Alpha(0.14))
			}
			if handle.DoubleClicked() {
				if a.Height != nil && a.Default > 0 {
					*a.Height = a.Default
				}
				if b.Height != nil && b.Default > 0 {
					*b.Height = b.Default
				}
				// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
				c.Invalidate()
				continue
			}
			if !held || dy == 0 || !bodies[gaps[i][0]].Valid() || !bodies[gaps[i][1]].Valid() {
				continue
			}
			ha, hb := bodies[gaps[i][0]].Bounds().H, bodies[gaps[i][1]].Bounds().H
			if ha+hb <= 0 {
				continue
			}
			dy = max(dy, a.Min-ha)
			dy = min(dy, hb-b.Min)
			if dy == 0 {
				continue
			}
			if gaps[i][1] == last {
				// The growing body below takes the difference; only the body
				// above changes its own height.
				if a.Height != nil {
					*a.Height = max(ha+dy, a.Min)
				}
			} else {
				if a.Height != nil {
					*a.Height = max(ha+dy, a.Min)
				}
				if b.Height != nil {
					*b.Height = max(hb-dy, b.Min)
				}
			}
			c.Invalidate()
		}
	})
	return scroll
}

// heightOf is a pane's body height: what the app kept, its default, or a
// control row's room.
func heightOf(p SidebarPane) float32 {
	switch {
	case p.Height != nil && *p.Height > 0:
		return *p.Height
	case p.Default > 0:
		return p.Default
	}
	return HeightRow * 3
}
