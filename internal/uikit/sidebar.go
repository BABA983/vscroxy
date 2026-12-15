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

// sidebarList is one list's state: the rows it holds, the choice, and the
// letters typed to find a row.
type sidebarList struct {
	el       ui.Element
	chosen   *ui.Signal[string]
	onChoose func(id string)
	rows     []*sidebarRowRec
	typed    string
	typedAt  time.Time
}

// sidebarRowRec is a row as its list knows it.
type sidebarRowRec struct {
	id, label string
	el        ui.Element
	list      *sidebarList
}

// The lists made, the one whose rows are being made, and the rows made while
// no list's were, as rows a ui.For inside a list adds later: such a row joins
// the list whose box holds it as the list next needs its rows.
var (
	sidebarLists   = map[*sidebarList]struct{}{}
	sidebarBuild   []*sidebarList
	sidebarOrphans = map[*sidebarRowRec]struct{}{}
)

// SidebarList is a sidebar region's list: rows that choose one id, moved with
// the arrows, Home, End and the first letters of a row, and read as a tree. It
// does not scroll: give it a Scroll, or a tree that scrolls inside it. label
// names the list for assistive technology. rows builds the rows, and onChoose
// runs, with the id chosen, as a click or the keys move the choice.
func SidebarList(key, label string, chosen *ui.Signal[string], onChoose func(id string), rows func()) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	list := &sidebarList{chosen: chosen, onChoose: onChoose}
	sidebarLists[list] = struct{}{}
	ui.OnCleanup(func() { delete(sidebarLists, list) })
	// The choice is the row's tint, as a source list's is; the list itself
	// draws no ring around the whole region. The chosen row shows the ring
	// while the list has the keyboard, so Tab into it is visible.
	el := ui.Column().Key(key).Focusable().FocusRing(false).Role(ui.RoleTree).Label(label).Style(s.NoShrink(true), s.Gap(0))
	list.el = el
	el.OnKey(list.key)
	sidebarBuild = append(sidebarBuild, list)
	el.Children(rows)
	sidebarBuild = sidebarBuild[:len(sidebarBuild)-1]
	// Assistive technology reads the chosen row as the list's active one.
	ui.Effect(func() {
		if row := list.row(chosen.Get()); row != nil {
			el.ActiveDescendant(row.el)
		}
	})
	// A region with no chosen row of its own, as the Collections tree
	// region before a contract row is chosen, rings the whole region while
	// the keyboard is in it. It is drawn over the region: the rows and the
	// search fill its box.
	width := max(float32(2), t.FocusRingWidth)
	el.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !el.FocusVisible() || list.row(chosen.Peek()) != nil {
			return
		}
		p.Border(ui.Rect{X: r.X + width/2, Y: r.Y + width/2, W: r.W - width, H: r.H - width}, P.Primary, width, 0)
	})
	ui.Effect(func() {
		el.FocusVisible()
		chosen.Get()
		el.Repaint()
	})
	return el
}

// add takes row into the list being made, or keeps it until a list's box
// holds it.
func addSidebarRow(row *sidebarRowRec) {
	if n := len(sidebarBuild); n > 0 {
		row.list = sidebarBuild[n-1]
		row.list.rows = append(row.list.rows, row)
	} else {
		sidebarOrphans[row] = struct{}{}
	}
	ui.OnCleanup(func() {
		delete(sidebarOrphans, row)
		if l := row.list; l != nil {
			l.rows = slices.DeleteFunc(l.rows, func(r *sidebarRowRec) bool { return r == row })
		}
	})
}

// listOf returns the list row belongs to, taking it into the list whose box
// holds it if it has none yet.
func (row *sidebarRowRec) listOf() *sidebarList {
	if row.list != nil {
		return row.list
	}
	b := row.el.LayoutBounds()
	x, y := b.X+b.W/2, b.Y+b.H/2
	for l := range sidebarLists {
		r := l.el.LayoutBounds()
		if l.el.Valid() && x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H {
			delete(sidebarOrphans, row)
			row.list = l
			l.rows = append(l.rows, row)
			return l
		}
	}
	return nil
}

// ordered returns the list's rows in the order they show, top to bottom,
// after taking in the rows made since that its box holds.
func (l *sidebarList) ordered() []*sidebarRowRec {
	for row := range sidebarOrphans {
		row.listOf()
	}
	rows := slices.DeleteFunc(slices.Clone(l.rows), func(r *sidebarRowRec) bool { return !r.el.Valid() })
	slices.SortStableFunc(rows, func(a, b *sidebarRowRec) int {
		return cmp.Compare(a.el.LayoutBounds().Y, b.el.LayoutBounds().Y)
	})
	return rows
}

// row returns the list's row of id, nil for none.
func (l *sidebarList) row(id string) *sidebarRowRec {
	for _, r := range l.rows {
		if r.id == id && r.el.Valid() {
			return r
		}
	}
	return nil
}

// key moves the choice as a source list does, and reports whether it took the
// key: the arrows never scroll the region around the list.
func (l *sidebarList) key(ev ui.KeyEvent) bool {
	rows := l.ordered()
	if ev.Mods != 0 || len(rows) == 0 {
		return false
	}
	at := slices.IndexFunc(rows, func(r *sidebarRowRec) bool { return r.id == l.chosen.Peek() })
	switch ev.Key {
	case ui.KeyDown:
		l.choose(rows, min(at+1, len(rows)-1))
		return true
	case ui.KeyUp:
		if at < 0 {
			l.choose(rows, 0)
		} else {
			l.choose(rows, max(at-1, 0))
		}
		return true
	case ui.KeyHome:
		l.choose(rows, 0)
		return true
	case ui.KeyEnd:
		l.choose(rows, len(rows)-1)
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
	for k := range len(rows) {
		j := (max(from, 0) + k) % len(rows)
		if strings.HasPrefix(strings.ToLower(rows[j].label), strings.ToLower(text)) {
			l.choose(rows, j)
			return true
		}
	}
	return false
}

// choose makes row at the choice, and says whether it moved.
func (l *sidebarList) choose(rows []*sidebarRowRec, at int) bool {
	if at < 0 || at >= len(rows) {
		return false
	}
	return l.chooseID(rows[at].id)
}

// chooseID makes id the choice and tells the app, and says whether it moved.
func (l *sidebarList) chooseID(id string) bool {
	if l.chosen.Peek() == id {
		return false
	}
	l.chosen.Set(id)
	if l.onChoose != nil {
		l.onChoose(id)
	}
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
// a count. chosen and active (the window drawn as active) are bools or
// bindings.
func SidebarItem[C, A ui.BoolValue](id string, icon *ui.SVG, label string, chosen C, active A) ui.Element {
	return sidebarRow(id, label, chosen, active, func(ink s.Attr) {
		ui.Icon(cmp.Or(icon, SidebarDot)).Style(s.Width(IconLarge), s.Height(IconLarge), ink)
	})
}

// SidebarPath leaves both ends of a path visible, with no leading icon.
func SidebarPath[C, A ui.BoolValue](id, label string, chosen C, active A) ui.Element {
	return sidebarRow(id, label, chosen, active, nil)
}

// SidebarItemImage is SidebarItem whose icon is a bitmap, as an app's own icon
// is.
func SidebarItemImage[C, A ui.BoolValue](id string, src ui.ImageSource, label string, chosen C, active A) ui.Element {
	return sidebarRow(id, label, chosen, active, func(s.Attr) {
		ui.Image(func() ui.ImageSource { return src }).Style(s.Width(IconLarge), s.Height(IconLarge))
	})
}

// LetterSquare is a name's first letter in a neutral block, where an icon
// would sit: the control face, not a color of its own, so an app the system
// cannot picture and a host without a favicon look alike. size is the block's
// edge; ink colors the letter.
func LetterSquare(label string, size float32, ink s.Color) ui.Element {
	letter := "?"
	if r := []rune(strings.TrimSpace(label)); len(r) > 0 {
		letter = strings.ToUpper(string(r[0]))
	}
	return ui.Row().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Justify(s.Center), s.Align(s.Center), s.Radius(RadiusControl), s.Background(P.Muted)).Children(func() {
		ui.Text(letter).Style(s.FontSize(Scaled(TextMeta)), s.FontWeight(s.Weight(WeightMedium)), s.TextColor(ink), s.SingleLine(true))
	})
}

// sidebarRow draws one row and adds it to its list. Its ink follows the
// pointer as a style state, so a hover is a color change, not a build.
func sidebarRow[C, A ui.BoolValue](id, label string, chosen C, active A, icon func(ink s.Attr)) ui.Element {
	return sidebarRowSized(id, label, Bool(chosen), Bool(active), icon,
		HeightRow, RadiusControl, SpaceS, TextBody)
}

// SettingsSidebarItem is the settings navigation row: 32 points tall,
// 8-point corners, 12-point text and a raised canvas face when selected.
func SettingsSidebarItem[C, A ui.BoolValue](id string, icon *ui.SVG, label string, chosen C, active A) ui.Element {
	return sidebarRowSized(id, label, Bool(chosen), Bool(active), func(ink s.Attr) {
		ui.Icon(cmp.Or(icon, SidebarDot)).Style(s.Width(IconLarge), s.Height(IconLarge), ink)
	}, HeightSidebarRow, RadiusPanel, SpaceCompact, TextSmall)
}

func sidebarRowSized(id, label string, chosen, active func() bool, icon func(ink s.Attr), height, radius, padX, textSize float32) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	rec := &sidebarRowRec{id: id, label: label}
	// The label is muted at rest and ink under the pointer or while chosen;
	// the icon one step quieter than the label.
	row := ui.Row().Key(id).Group().Role(ui.RoleTreeItem).Level(1).AccessSelected(chosen).Style(
		s.Height(height), s.NoShrink(true), s.Align(s.Center), s.Gap(t.Space(SpaceS)), s.Padding(0, t.Space(padX)), s.Margin(0, t.Space(SpaceS)), s.Radius(radius),
		s.TextColor(s.Palette.TextMuted), s.Hover(s.TextColor(s.Palette.Text)),
		// A chosen row takes the same wash in either list: Settings draws
		// its categories on the page's own surface, so a lighter face
		// would not show there.
		s.When(chosen, s.TextColor(s.Palette.Text), s.Background(selectedDim)),
		s.When(func() bool { return chosen() && active() }, s.Background(selectedFocused)),
		// The keyboard's visit to the list is the theme's focus ring on the
		// row. A click keeps the tint alone, as a source list's does.
		s.When(func() bool { return chosen() && rec.list != nil && rec.list.el.FocusVisible() },
			s.BorderWidth(max(float32(2), t.FocusRingWidth)), s.BorderColor(P.Primary)),
	)
	rec.el = row
	iconInk := s.Of(s.TextColor(P.Faint), s.GroupHover(s.TextColor(s.Palette.TextMuted)), s.When(chosen, s.TextColor(s.Palette.TextMuted)))
	row.Children(func() {
		if icon != nil {
			ui.Row().Style(s.Width(IconLarge), s.NoShrink(true), s.Justify(s.Center), s.Align(s.Center)).Children(func() { icon(iconInk) })
		}
		text := ui.Text(label).Style(s.FontSize(Scaled(textSize)), s.SingleLine(true), s.Grow(1))
		if icon == nil {
			text.Style(s.MinWidth(0), s.Ellipsis("…")).TruncateMiddle()
		} else if strings.HasPrefix(label, "/") {
			text.TruncateStart()
		}
	})
	row.OnClick(func() {
		if list := rec.listOf(); list != nil {
			list.chooseID(id)
		}
	})
	addSidebarRow(rec)
	return row
}

// SidebarPane is one region of a SidebarPanes stack: a heading that stays,
// a body that folds away, and the body's height while it is not the last
// open region.
type SidebarPane struct {
	ID    string
	Title string
	// Open folds the body away. A nil Open is a region that cannot fold.
	Open *ui.Signal[bool]
	// Height is the body's height in DIPs while another open region below
	// it grows; Default is what a double click on a divider restores. The
	// app keeps Height across launches.
	Height  *ui.Signal[float32]
	Default float32
	// Min is the smallest body height while the region is open, in DIPs.
	Min float32
	// Trailing draws what the heading offers at its far end, as the Sources
	// switch or the Collections menu.
	Trailing func()
	Body     func()
}

// open reports whether the pane's body shows, following Open.
func (p SidebarPane) open() bool { return p.Open == nil || p.Open.Get() }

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
// available is the height the fixed chrome leaves, which the stack follows.
// The stack fills it while the regions' minimums fit; when they do not,
// every body goes to its minimum and the whole middle scrolls, rather than a
// body being cut off by the window. Each body also scrolls inside itself, so
// a list longer than its region keeps its heading and the regions below it.
func SidebarPanes(key string, available func() float32, panes []SidebarPane) ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	// The minimum is every heading plus every open body's least height and
	// the dividers between open bodies: the point where the middle stops
	// compressing and starts scrolling.
	least := func(compact bool) float32 {
		h, open := float32(0), 0
		for _, pane := range panes {
			h += HeightStatus
			if !compact {
				h += t.Space(SpaceM)
			}
			if pane.open() {
				h += max(pane.Min, HeightRow)
				if open > 0 {
					h += splitterHandle
				}
				open++
			}
		}
		return h
	}
	// A short middle drops the headings' breathing room before it scrolls:
	// the regions keep their rows, and Collections keeps its few.
	compact := func() bool {
		room := available()
		return room > 0 && room < least(false)
	}
	stackH := func() float32 {
		if compact() {
			return max(available(), least(true))
		}
		return max(available(), least(false))
	}
	// Which bodies are open decides the stack's shape; everything else
	// follows in bindings, so a body is made anew only as a region folds.
	openMask := func() uint64 {
		var m uint64
		for i, pane := range panes {
			if pane.open() {
				m |= 1 << i
			}
		}
		return m
	}
	scroll := ui.ScrollView().Key(key).Style(s.Grow(1), s.MinHeight(0))
	scroll.Children(func() {
		stack := ui.Column().Key(key+"-stack").Style(s.Width(s.Fill), s.Height(stackH))
		stack.Children(func() {
			ui.DynamicOn(openMask, func(mask uint64) {
				last := -1
				for i := range panes {
					if mask&(1<<i) != 0 {
						last = i
					}
				}
				bodies := make([]ui.Element, len(panes))
				previous := -1
				for i, pane := range panes {
					open := mask&(1<<i) != 0
					// A folded region between two open ones keeps its heading,
					// but the divider belongs to the two bodies it resizes, so
					// it sits just above the next open heading.
					if open && previous >= 0 {
						sidebarDivider(panes, bodies, previous, i, i == last)
					}
					SidebarHeading(pane.Title, pane.Open, pane.Trailing).
						Style(s.Margin(func() s.Edges {
							if compact() {
								return s.Pad(0, 0, 0, 0)
							}
							return s.Pad(t.Space(SpaceM), 0, 0, 0)
						}))
					if !open {
						continue
					}
					body := ui.Column().Key(pane.ID+"-body").Style(s.MinHeight(max(pane.Min, HeightRow)), s.Overflow(s.Clip))
					if i == last {
						body.Style(s.Grow(1))
					} else {
						body.Style(s.Height(func() float32 { return heightOf(pane) }), s.Shrink(1))
					}
					body.Children(pane.Body)
					bodies[i] = body
					previous = i
				}
			})
		})
	})
	return scroll
}

// sidebarDivider is the drag handle between the bodies of panes a and b.
// bodies holds the bodies made, which the drag measures as it starts.
func sidebarDivider(panes []SidebarPane, bodies []ui.Element, a, b int, bLast bool) {
	pa, pb := panes[a], panes[b]
	hovered, held := ui.NewSignal(false), ui.NewSignal(false)
	var fromY, ha, hb float32
	handle := ui.Column().Key("divider:"+pa.ID).Style(s.Height(splitterHandle), s.NoShrink(true), s.Width(s.Fill), s.Justify(s.Center), s.Cursor(s.CursorResizeNS))
	handle.OnHover(hovered.Set)
	handle.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			if ev.Clicks == 2 {
				if pa.Height != nil && pa.Default > 0 {
					pa.Height.Set(pa.Default)
				}
				if pb.Height != nil && pb.Default > 0 {
					pb.Height.Set(pb.Default)
				}
				return
			}
			if !bodies[a].Valid() || !bodies[b].Valid() {
				return
			}
			fromY, ha, hb = ev.Window.Y, bodies[a].Bounds().H, bodies[b].Bounds().H
			held.Set(true)
		case ui.PointerMove:
			if !held.Peek() || ha+hb <= 0 {
				return
			}
			dy := ev.Window.Y - fromY
			dy = max(dy, pa.Min-ha)
			dy = min(dy, hb-pb.Min)
			// The growing body below takes the difference when it is the
			// last; otherwise both sides keep their own heights.
			if pa.Height != nil {
				pa.Height.Set(max(ha+dy, pa.Min))
			}
			if !bLast && pb.Height != nil {
				pb.Height.Set(max(hb-dy, pb.Min))
			}
		case ui.PointerRelease, ui.PointerCancel:
			held.Set(false)
		}
	})
	handle.Children(func() {
		// The boundary is a drag handle, not a rule: the regions are told
		// apart by their space, and the line appears under the pointer or
		// while dragging.
		ui.Box().Style(s.Height(HairlineWidth), s.Background(s.Transparent),
			s.When(func() bool { return hovered.Get() || held.Get() }, s.Background(s.Palette.Text.Alpha(0.14))))
	})
}

// heightOf is a pane's body height: what the app kept, its default, or a
// control row's room.
func heightOf(p SidebarPane) float32 {
	if p.Height != nil {
		if h := p.Height.Get(); h > 0 {
			return h
		}
	}
	if p.Default > 0 {
		return p.Default
	}
	return HeightRow * 3
}
