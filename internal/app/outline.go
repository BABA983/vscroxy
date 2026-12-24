package app

import (
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/fuzzy"
	"github.com/baba983/vscroxy/internal/jsonc"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// outlineUI is shared by the body editors; each editor keeps its own panel.
// The panel keys its symbols by buffer and version, as the JSON breadcrumbs
// do. Symbol work is bounded by the breadcrumbs' scan limit and runs in the
// build pass that sees the new version.
type outlineUI struct {
	open   bool
	panels map[*editor.State]*outlinePanel
	active *outlinePanel
	// parse is a seam for tests: a parse of an unchanged buffer is a bug the
	// contract tests count here.
	parse func(outlineParseInput) []*outlineSymbol
}

type outlineTarget struct {
	key    string
	kind   outlineKind
	crumbs *jsonBreadcrumbs
	crumb  jsonCrumbSource
	focus  func()
}

// The body pane reserves a share of itself for the outline. Below the
// compact width the outline drops value hints so labels keep the room the
// indent and icon leave them. Below the collapse width even that is too
// narrow: the outline steps aside and the editor takes the whole pane until
// it grows again, as a narrow sidebar does.
const (
	outlineCompactWidth  = 800
	outlineCollapseWidth = 560
)

type outlinePanel struct {
	key, query string
	kind       outlineKind
	focus      func()
	crumbs     *jsonBreadcrumbs
	crumb      jsonCrumbSource
	split      float32
	pane       ui.Element
	input      ui.Element
	// expanded is the tree's open rows: the user's own arrows and the path
	// to the symbol under the caret both change it.
	expanded  *ui.Set[string]
	followKey string

	compact        bool
	collapsed      bool
	expandedNarrow bool

	buf      *editor.Buffer
	version  uint64
	ready    bool
	tooLarge bool
	roots    []*outlineSymbol
	all      []*outlineSymbol
	byKey    map[string]*outlineSymbol

	filterQuery string
	filterFor   uint64
	filterRoots []string
	filterKids  map[string][]string
	// filterOpen holds the ancestors of the filter's matches, which the
	// next tree opens.
	filterOpen []string
	matches    map[string][]fuzzy.Match
}

func (a *app) outlinePanelFor(view *editor.State) *outlinePanel {
	if a.outline.panels == nil {
		a.outline.panels = make(map[*editor.State]*outlinePanel)
	}
	p := a.outline.panels[view]
	if p == nil {
		p = &outlinePanel{split: 73, expanded: ui.NewSet[string]()}
		a.outline.panels[view] = p
	}
	return p
}

// outlineLoad returns the symbols for one editor. Only a changed key, buffer
// or buffer version recomputes them. JSON uses the tree the breadcrumb cache
// already parsed for the same text; it never parses the body a second time.
func (a *app) outlineLoad(view *editor.State, target outlineTarget) *outlinePanel {
	p := a.outlinePanelFor(view)
	p.key, p.kind, p.focus, p.crumbs, p.crumb = target.key, target.kind, target.focus, target.crumbs, target.crumb
	version := view.Buffer.Version()
	if p.ready && p.buf == view.Buffer && p.version == version && p.key == target.key && p.kind == target.kind {
		return p
	}
	p.buf, p.version, p.ready = view.Buffer, version, false
	text := view.Buffer.String()
	// The outline applies to every body kind, so it uses the same scan cap as
	// the JSON breadcrumbs. Above it no symbols are computed at all: a big
	// body would either parse twice or need a worker whose answer could race
	// an edit. The section says why instead of showing a stale tree.
	if len(text) > jsonBreadcrumbScanLimit {
		p.tooLarge, p.roots = true, nil
		p.setSymbols(nil)
		return p
	}
	p.tooLarge = false
	var tree *jsonc.Node
	if target.kind == outlineJSON {
		crumbs := target.crumbs
		if crumbs == nil {
			crumbs = &jsonBreadcrumbs{}
		}
		tree, text = crumbs.treeFor(target.key, view, target.crumb)
		if tree == nil {
			p.setSymbols(nil)
			return p
		}
	}
	p.setSymbols(a.computeOutline(outlineParseInput{kind: target.kind, text: text, tree: tree}))
	return p
}

func (a *app) computeOutline(in outlineParseInput) []*outlineSymbol {
	if a.outline.parse != nil {
		return a.outline.parse(in)
	}
	return parseOutlineSymbols(in)
}

func (p *outlinePanel) setSymbols(symbols []*outlineSymbol) {
	p.roots, p.byKey = symbols, make(map[string]*outlineSymbol)
	p.all = nil
	p.filterQuery, p.filterFor, p.filterRoots, p.filterKids, p.matches = "", 0, nil, nil, nil
	var walk func([]*outlineSymbol)
	walk = func(nodes []*outlineSymbol) {
		for _, sym := range nodes {
			p.all = append(p.all, sym)
			p.byKey[sym.key] = sym
			walk(sym.children)
			if len(sym.children) > outlineChildLimit {
				more := &outlineSymbol{key: sym.key + "/more", parent: sym.key,
					label: locales.OutlineMore(len(sym.children) - outlineChildLimit)}
				p.byKey[more.key] = more
			}
		}
	}
	walk(p.roots)
	if len(p.roots) > outlineChildLimit {
		p.byKey["@more"] = &outlineSymbol{key: "@more", label: locales.OutlineMore(len(p.roots) - outlineChildLimit)}
	}
	p.ready = true
}

// outlineMode is the shape the outline takes for the pane width: full beside
// the editor, compact without value hints, or a button in the breadcrumb row
// while the pane is too narrow for a column.
type outlineMode struct {
	open      bool
	compact   bool
	collapsed bool
}

// outlineView places the outline beside the editor rather than in a separate
// panel: the body already has one pane per side and its own header row, so a
// split keeps the caret, breadcrumbs and find bar with the text they describe.
func (a *app) outlineView(view *editor.State, target outlineTarget, draw func()) {
	p := a.outlineLoad(view, target)
	a.outline.active = p
	// A closed outline takes no room and no pane: the editor is drawn where
	// the pane would be, as it was before the outline could be pinned.
	ui.DynamicOn(observeValue(func() bool { return a.outline.open }).Get, func(open bool) {
		if !open {
			draw()
			return
		}
		a.outlinePane(p, view, draw)
	})
}

// outlinePane is the editor beside the outline, or the way back to it while
// the pane is too narrow for both.
func (a *app) outlinePane(p *outlinePanel, view *editor.State, draw func()) {
	ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Align(s.Stretch)).Ref(&p.pane).Children(func() {
		// The pane's width decides the shape. A zero width means the pane is
		// not laid out yet, so the full one shows until it is. Expanding the
		// outline by hand in a narrow pane lasts until the pane is wide
		// enough again.
		paneSize := a.workbench.layoutSize(p.pane.Size())
		// A pane wide enough again forgets that the outline was opened by
		// hand: the next narrowing collapses it again.
		ui.Watch(func() bool { return paneSize.Get().Width >= outlineCollapseWidth }, func(wide, _ bool) {
			if wide && p.expandedNarrow {
				p.expandedNarrow = false
				changed()
			}
		})
		mode := derive(func() outlineMode {
			width := paneSize.Get().Width
			if width == 0 {

				width = outlineCompactWidth
			}
			return outlineMode{
				open:      a.outline.open,
				compact:   a.outline.open && width > 0 && width < outlineCompactWidth,
				collapsed: a.outline.open && width > 0 && width < outlineCollapseWidth && !p.expandedNarrow,
			}
		})

		// The shape's own values are read by the section below; the watch
		// keeps them in step without making the editor anew for a hint.
		width := paneSize.Peek().Width
		p.compact, p.collapsed = width < outlineCompactWidth, width > 0 && width < outlineCollapseWidth && !p.expandedNarrow
		ui.Watch(mode.Get, func(m outlineMode, _ outlineMode) {
			if p.compact != m.compact || p.collapsed != m.collapsed {
				p.compact, p.collapsed = m.compact, m.collapsed
				changed()
			}
		})
		// Show makes the new branch after the old one is gone, so the
		// editor remounts cleanly when the pane crosses a threshold: its own
		// parts, such as the find bar, keep working.
		ui.Show(func() bool {
			m := mode.Get()
			return m.open && m.collapsed
		}, func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(draw)
			// The collapsed outline keeps a way back in without taking a
			// column from the editor: the same icon and tip as the section.
			t := ui.Untrack(ui.Current().Theme)
			// It sits in the breadcrumb row, left of Copy path. The editor's
			// find bar and scrollbar both start below that row.
			ui.Box().Style(s.Position(s.Absolute), s.Top(-uikit.Scaled(uikit.HeightControl)),
				s.Right(t.Space(uikit.SpaceM)+uikit.Scaled(uikit.WidthNumber))).Children(func() {
				uikit.IconButton(locales.Outline(), locales.ToggleOutline(), lucide.List()).OnClick(act(func() {
					p.expandedNarrow = true
				}))
			})
		}, func() {
			ui.Show(func() bool { return mode.Get().open }, func() {
				t := ui.Untrack(ui.Current().Theme)
				uikit.SplitPercent(bindField(&p.split), draw, func() {
					a.outlineSection(p, view, t)
				}).Reset(73).Style(s.Width(s.Fill))
			}, draw)
		})
	})
}

func (a *app) outlineSection(p *outlinePanel, view *editor.State, t *ui.Theme) {
	ui.Column().Style(s.MinWidth(0), s.Width(s.Fill), s.Height(s.Fill), s.Background(uikit.P.Window)).Children(func() {
		ui.Row().Style(s.Height(uikit.HeightControl), s.Padding(0, t.Space(uikit.SpaceM)), s.Gap(t.Space(uikit.SpaceXS)), s.Align(s.Center)).Children(func() {
			ui.Icon(lucide.List()).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			uikit.BodyStrong(locales.Outline()).Style(s.Shrink(0))
			ui.Box().Style(s.Grow(1))
			uikit.IconButton(locales.HideOutline(), locales.ToggleOutline(), lucide.PanelRightClose()).OnClick(act(func() {
				a.outline.open = false
			}))
		})
		ui.Row().Style(s.Padding(0, t.Space(uikit.SpaceM), t.Space(uikit.SpaceXS))).Children(func() {
			uikit.Input(bindField(&p.query)).Placeholder(locales.FilterOutline()).
				Ref(&p.input).Label(locales.FilterOutline()).Style(s.Height(uikit.HeightRow), s.Grow(1), s.MinWidth(0))
		})
		ui.Divider()
		// The symbols follow the buffer and the filter: a new version or a
		// typed query makes the rows anew, while the field itself stays.
		ui.DynamicOn(derive(func() string {
			return strconv.FormatUint(view.Buffer.Version(), 10) + "\x00" + p.query + "\x00" + strconv.FormatBool(p.compact)
		}).Get,

			func(version string) {
				loaded := a.outlineLoad(view, outlineTarget{key: p.key, kind: p.kind, crumbs: p.crumbs, crumb: p.crumb, focus: p.focus})
				if loaded.tooLarge {
					uikit.Hint(locales.OutlineTooLarge()).Style(s.Padding(t.Space(uikit.SpaceM)))
					return
				}
				if len(loaded.roots) == 0 {
					uikit.Hint(locales.NoOutlineSymbols()).Style(s.Padding(t.Space(uikit.SpaceM)))
					return
				}
				p.refreshFilter(a, view)
				follow := p.symbolAtCursor(view.Cursor())
				p.followKey = follow
				// The tree's open rows are made with it: those the reader
				// opened, the filter's ancestors of each match, and the
				// caret's symbol's ancestors.
				p.expanded = ui.NewSet(slices.Concat(p.expanded.PeekKeys(), p.filterOpen, p.ancestors(follow))...)
				p.filterOpen = nil
				selected := ui.NewSignal(follow)
				// The caret moves the choice with it; a row the user picks moves
				// the caret to the symbol it names.
				ui.Watch(derive(func() string { return p.symbolAtCursor(view.Cursor()) }).Get, func(key, _ string) {
					if key != selected.Peek() {
						p.openAncestors(key)
						selected.Set(key)
					}
				})
				ui.Watch(selected.Get, func(key, _ string) {
					if key == "" || key == p.symbolAtCursor(view.Cursor()) {
						return
					}
					p.reveal(view, key)
				})
				var tree *ui.TreeElement[string, string]
				// The outline is a list: its rows' selection fill and arrows come
				// from the list theme, so a chosen row is the kit's 7% wash with
				// ordinary text, never the primary ink.
				ui.Themed(func() *ui.Theme {
					focused := tree != nil && tree.FocusWithin()
					return uikit.ListTheme(ui.Current().Theme(), focused)
				}).Style(s.Background(s.Transparent), s.Grow(1), s.MinHeight(0)).Children(func() {
					tree = ui.Tree(p.rootKeys(), func(key string) string { return key }, p.childKeys, func(key string, _ ui.TreeRow) {
						sym := p.symbol(key)
						if sym == nil {
							return
						}
						row := ui.Row().Label(sym.label).Style(s.Gap(t.Space(uikit.SpaceXS)), s.Align(s.Center), s.Width(s.Fill),
							s.Padding(0, t.Space(uikit.SpaceS)), s.MinHeight(uikit.HeightRow), s.Overflow(s.Clip))
						row.Children(func() {
							ui.Icon(outlineIconSVG(p.kind, sym)).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline),
								s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							if sym.key != "" && strings.HasSuffix(sym.key, "/more") {
								uikit.Tip(uikit.Hint(sym.label).Style(s.TextColor(s.Palette.Text), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)), sym.label)
							} else {
								uikit.Tip(fuzzyListBody(sym.label, p.matches[key]).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1)), sym.label)
							}
							// Hints are useful context at full width, but a label must
							// not lose what is left of its row to a value preview. The
							// narrow mode is part of what made this tree, so it reads
							// plainly here.
							if sym.hint != "" && !p.compact {
								ui.Box().Style(s.Grow(1))
								uikit.DataMeta(sym.hint).Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(0))
							}
							// A label that shrinks to its minimum still ends inside the
							// row's padding, not against the section's edge.
							ui.Box().Style(s.Width(t.Space(uikit.SpaceS)), s.NoShrink(true))
						})
					})
					if p.compact {
						tree.Indent(t.Space(uikit.SpaceL))
					}
					tree.Expanded(p.expanded).Select(selected)
				})
			})
	})
}

func (p *outlinePanel) symbol(key string) *outlineSymbol {
	if sym := p.byKey[key]; sym != nil {
		return sym
	}
	return nil
}

func (p *outlinePanel) rootKeys() []string {
	roots := p.roots
	if p.query != "" {
		roots = nil
		all := make([]*outlineSymbol, 0, len(p.filterRoots))
		for _, key := range p.filterRoots {
			all = append(all, p.symbol(key))
		}
		roots = all
	}
	keys := make([]string, 0, min(len(roots)+1, outlineChildLimit+1))
	for _, sym := range roots[:min(len(roots), outlineChildLimit)] {
		keys = append(keys, sym.key)
	}
	if len(roots) > outlineChildLimit {
		keys = append(keys, "@more")
	}
	return keys
}

func (p *outlinePanel) childKeys(key string) []string {
	var keys []string
	if p.query == "" {
		sym := p.symbol(key)
		if sym == nil {
			return nil
		}
		for _, child := range sym.children[:min(len(sym.children), outlineChildLimit)] {
			keys = append(keys, child.key)
		}
		if len(sym.children) > outlineChildLimit {
			keys = append(keys, key+"/more")
		}
		return keys
	}
	all := p.filterKids[key]
	keys = append(keys, all[:min(len(all), outlineChildLimit)]...)
	if len(all) > outlineChildLimit {
		keys = append(keys, key+"/more")
		p.byKey[key+"/more"] = &outlineSymbol{key: key + "/more", parent: key,
			label: locales.OutlineMore(len(all) - outlineChildLimit)}
	}
	return keys
}

// refreshFilter uses the app's fuzzy list filter, keeping source order and
// highlighting the runes of each label that matched. An ancestor stays in the
// tree when a descendant matches, as it does in VS Code's outline find.
func (p *outlinePanel) refreshFilter(a *app, view *editor.State) {
	query := strings.TrimSpace(p.query)
	version := view.Buffer.Version()
	if p.filterQuery == query && p.filterFor == version {
		return
	}
	p.filterQuery, p.filterFor = query, version
	p.filterRoots, p.filterKids, p.matches, p.filterOpen = nil, make(map[string][]string), make(map[string][]fuzzy.Match), nil
	if query == "" {
		return
	}
	hits := a.fuzzyList(query, "outline", p.key+":"+strconv.FormatUint(version, 10), len(p.all),
		func(i int) fuzzyListItem {
			sym := p.all[i]
			return fuzzyListItem{label: sym.label, detail: sym.hint}
		}, false)
	included := make(map[string]bool)
	for _, hit := range hits {
		sym := p.all[hit.index]
		included[sym.key] = true
		for _, match := range hit.matches {
			p.matches[sym.key] = append(p.matches[sym.key], fuzzy.Match{Start: match.Start, End: match.End})
		}
		// A hit deep in the tree brings its path with it.
		for parent := sym.parent; parent != ""; {
			included[parent] = true
			ancestor := p.symbol(parent)
			if ancestor == nil {
				break
			}
			parent = ancestor.parent
		}
	}
	for _, sym := range p.all {
		if !included[sym.key] {
			continue
		}
		if sym.parent != "" && included[sym.parent] {
			p.filterKids[sym.parent] = append(p.filterKids[sym.parent], sym.key)
		} else {
			p.filterRoots = append(p.filterRoots, sym.key)
		}
		if sym.parent != "" {
			p.filterOpen = append(p.filterOpen, sym.parent)
		}
	}
}

// symbolAtCursor follows the caret with the innermost symbol containing it,
// so a caret in an array's object highlights that object, not the array.
func (p *outlinePanel) symbolAtCursor(cursor int) string {
	var best *outlineSymbol
	var walk func([]*outlineSymbol)
	walk = func(nodes []*outlineSymbol) {
		for _, sym := range nodes {
			if sym.key == "" || sym.start > cursor || cursor > sym.end {
				continue
			}
			if best == nil || sym.end-sym.start < best.end-best.start {
				best = sym
			}
			walk(sym.children)
		}
	}
	walk(p.roots)
	if best == nil {
		return ""
	}
	return best.key
}

func (p *outlinePanel) openAncestors(key string) {
	for _, k := range p.ancestors(key) {
		p.expanded.Add(k)
	}
}

// ancestors returns the keys of the symbols that contain key.
func (p *outlinePanel) ancestors(key string) []string {
	var keys []string
	for parent := p.symbol(key); parent != nil && parent.parent != ""; {
		keys = append(keys, parent.parent)
		parent = p.symbol(parent.parent)
	}
	return keys
}

func (p *outlinePanel) reveal(view *editor.State, key string) {
	sym := p.symbol(key)
	if sym == nil || sym.key == "" {
		return
	}
	// More rows are counts, not places in the text.
	if strings.HasSuffix(sym.key, "/more") || sym.start < 0 || sym.end > view.Buffer.Len() || sym.end <= sym.start {
		return
	}
	at := min(max(sym.start, 0), view.Buffer.Len())
	view.Select(at, at)
	if p.focus != nil {
		p.focus()
	}
}

// outlineEditor wraps the editor a view already draws. The outline's split
// only appears when the user toggles it, so the normal body view keeps its
// space and its committed focus.
func (a *app) outlineEditor(view *editor.State, target outlineTarget, draw func()) {
	a.outlineView(view, target, draw)
}
