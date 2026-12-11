package app

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/fuzzy"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// treeRow gives one row of the sidebar's tree the rows' metrics: a control
// high, inset like the sidebar's other rows, indented by its depth, with the
// quiet face under the pointer. A branch puts its arrow in the row's slot; a
// leaf starts with what it holds, so a request's name follows its method with
// no empty slot between them.
func treeRow(depth int) ui.Element {
	t := ui.Current().Theme()
	return ui.Row().Group().Role(ui.RoleTreeItem).Level(depth+1).Focusable().Style(
		s.Height(uikit.HeightRow), s.Margin(0, t.Space(uikit.SpaceS)),
		s.Padding(0, t.Space(uikit.SpaceS)),
		s.PaddingStart(t.Space(uikit.SpaceS)+float32(depth)*t.Space(uikit.SpaceM)),
		s.Gap(t.Space(uikit.SpaceM)), s.Radius(uikit.RadiusControl), s.Align(s.Center),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		// TreeBase leaves the keyboard's ring to the row it builds; without
		// it a Tab into the collection tree moves the focus with nothing on
		// screen.
		s.FocusVisible(s.BorderWidth(max(float32(2), t.FocusRingWidth)), s.BorderColor(s.Palette.Accent)),
	)
}

// treeRowShortcuts gives a focused collection-tree row the desktop's rename
// and delete gestures. They are scoped to the row, so F2 still renames a
// variable while the caret is in the editor and only acts on the tree when
// the tree itself has the keyboard.
func treeRowShortcuts(row ui.Element, rename, remove func()) ui.Element {
	del := flowDeleteShortcut()
	return row.OnShortcut(0, ui.KeyF2, rename).OnShortcut(del.mods, del.key, remove)
}

// methodCell is a request row's method, right-aligned in the tree's column: the
// name that follows starts at the same place on every row, and the gap between
// the two is the row's gap alone. A method longer than the column uses the
// tree's short tag, as Postman's sidebar does.
func methodCell(method string, slot float32) {
	ui.Row().Style(s.Width(slot), s.NoShrink(true), s.Justify(s.End)).Children(func() {
		uikit.MethodTag(treeMethodTag(method))
	})
}

// treeMethodTag is the method as the sidebar's short column names it. The full
// name stays in the row's tip and its accessible label.
func treeMethodTag(method string) string {
	switch method {
	case "DELETE":
		return "DEL"
	case "OPTIONS":
		return "OPT"
	case "Socket.IO":
		return "SIO"
	case "WebSocket":
		return "WS"
	}
	if runes := []rune(method); len(runes) > 6 {
		return string(runes[:6])
	}
	return method
}

// methodAdvance is how wide one character of a method tag is in the
// monospace face, which advances every character the same.
const methodAdvance = uikit.MethodTagSize * 0.68

// treeMethodSlot is the width of the tree's method column: six characters at
// most, so one long protocol name never pushes every request's name right.
func (a *app) treeMethodSlot() float32 {
	longest := 3 // GET, the shortest method there is
	for _, r := range a.requests {
		longest = max(longest, utf8.RuneCountInString(treeMethodTag(cmp.Or(r.Protocol, r.Method))))
	}
	for _, d := range a.documents {
		if d.savedKey == "" {
			longest = max(longest, utf8.RuneCountInString(treeMethodTag(cmp.Or(d.protocol, d.composeMethod))))
		}
	}
	return float32(min(longest, 6))*methodAdvance + 2
}

// branchArrow is a branch row's disclosure: it says whether the row is open
// and toggles it. A leaf has none, so its own content starts the row.
func branchArrow(open *ui.Signal[bool], focus ...func()) {
	icon := statusMoreIcon
	if open.Peek() {
		icon = chevronIcon
	}
	arrow := ui.Box().Style(s.Width(uikit.HeightRow-8), s.Height(uikit.HeightRow-8), s.NoShrink(true)).OnClick(func() {
		open.Set(!open.Peek())
		// The arrow belongs to its row: clicking it leaves the keyboard on
		// the row, so the tree's keys act on what the pointer chose. The
		// rows are remade with the fold, so the row is named first.
		for _, f := range focus {
			f()
		}
		changed()
	})
	arrow.Children(func() {
		ui.Icon(icon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted))
	})
}

// folderRenameState is a collection or folder's name being edited in the
// tree: the path says which row, and focus asks the input to take the
// keyboard in the frame it appears.
type folderRenameState struct {
	path, name string
	focus      bool
}

// startFolderRename turns a folder row's name into an input in place, as
// Postman renames a collection. Another row being edited is committed first,
// so a click on a second name does not silently discard the first.
func (a *app) startFolderRename(path string) {
	if a.folderRename.path != "" && a.folderRename.path != path {
		a.commitFolderRename(a.folderRename.path)
	}
	name := path
	if _, last, found := strings.CutLast(path, "/"); found {
		name = last
	}
	a.folderRename = folderRenameState{path: path, name: name, focus: true}
	a.invalidate()
}

// cancelFolderRename leaves the saved name untouched.
func (a *app) cancelFolderRename(path string) {
	if a.folderRename.path != path {
		return
	}
	a.folderRename = folderRenameState{}
	a.invalidate()
}

// commitFolderRename writes the name typed in the tree. An empty or unchanged
// name closes the editor; a refused rename warns and leaves the input open so
// the reader can correct it. path keeps a late blur from committing another
// row's draft after the reader has started editing it.
func (a *app) commitFolderRename(path string) {
	st := &a.folderRename
	if st.path != path {
		return
	}
	from, name := st.path, strings.TrimSpace(st.name)
	if name == "" {
		a.cancelFolderRename(path)
		return
	}
	if _, last, found := strings.CutLast(from, "/"); found && name == last || !found && name == from {
		*st = folderRenameState{}
		a.invalidate()
		return
	}
	if err := a.renameFolder(from, name); err != nil {
		a.warn(locales.NotRenamedWith(err.Error()))
		a.invalidate()
		return
	}
	*st = folderRenameState{}
	a.invalidate()
}

// folderName edits a collection's or folder's name in place when its menu's
// Rename starts it; Enter or leaving it commits, and Escape leaves the saved
// name alone. A plain click still belongs to the tree row, not to renaming.
func (a *app) folderName(path, name string, matches []fuzzy.Match) {
	t := ui.Untrack(ui.Current().Theme)
	if a.folderRename.path == path {
		// Bare: the inline rename is the tree row itself, at row height and with the accent edge, not the kit's field face.
		input := ui.TextInput(bound(&a.folderRename.name)).
			OnSubmit(act(func() { a.commitFolderRename(path) })).
			OnKey(func(ev ui.KeyEvent) bool {
				if ev.Key == ui.KeyEscape {
					a.cancelFolderRename(path)
					return true
				}
				return false
			}).
			// Leaving the field commits, as it did when the view noticed the
			// focus had gone.
			OnFocusLeave(func() { a.commitFolderRename(path) }).
			Label(locales.RenameNamed(name)).
			Style(s.Height(uikit.HeightRow), s.Grow(1), s.MinWidth(0), s.FontSize(uikit.Scaled(uikit.TextBody)), s.Padding(0, t.Space(uikit.SpaceS)), s.Radius(uikit.RadiusInner), s.Background(s.Palette.
				Background), s.BorderWidth(uikit.HairlineWidth), s.BorderColor(s.Palette.
				Accent))

		if a.folderRename.focus {
			input.AutoFocus()
			a.folderRename.focus = false
		}
		return
	}
	fuzzyListBody(name, matches).Style(s.SingleLine(true), s.Grow(1))
}

// newRequestIn opens an empty request already filed under collection, as a
// New Request on that collection's menu does.
func (a *app) newRequestIn(collection string) {
	a.openCompose()
	if d := a.requestDocument; d != nil {
		d.composeCollection = collection
	}
}

// newFolderIn opens the folder editor on a new path under parent. Saving it
// creates the folder; Cancel leaves the tree as it was.
func (a *app) newFolderIn(parent string) {
	base := locales.NewFolder()
	for n := 1; ; n++ {
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s %d", base, n)
		}
		path := name
		if parent != "" {
			path = parent + "/" + name
		}
		exists := false
		for _, f := range a.folders {
			if f.Path == path {
				exists = true
				break
			}
		}
		if !exists {
			a.openFolder(path)
			return
		}
	}
}

// duplicateSaved opens a copy of a saved request as a new unsaved draft.
func (a *app) duplicateSaved(r savedRequest) {
	before := a.snapshotDraftsUndo()
	duplicate := r
	duplicate.ID, duplicate.Name = "", uniqueRequestName(a.requests, r.Name+" copy")
	a.addDocument(duplicate, "")
	after := a.snapshotDraftsUndo()
	a.recordUndo(undoRecord{code: "draft.duplicate", label: locales.DuplicateAsNewRequest(),
		before: before, after: after})
}

// treeNav is the collection tree's keyboard order: the rows that show, in
// reading order, and what each does with the tree's keys. The rows register
// as they are made, so one handler serves them all, as MyGo's TreeBase did
// before the tree was drawn here row by row.
type treeNav struct {
	rows []*treeNavRow
	byID map[string]*treeNavRow
	// keep names the row a change is about to remake, so the next build can
	// put the keyboard back on it.
	keep func(string)
}

// treeNavRow is one row the keys can reach. A row with children opens and
// closes them; parent names the row Left returns to.
type treeNavRow struct {
	id     string
	depth  int
	el     ui.Element
	parent string
	open   func() bool
	toggle func()
	enter  func()
}

func newTreeNav(keep func(string)) *treeNav {
	return &treeNav{byID: map[string]*treeNavRow{}, keep: keep}
}

func (n *treeNav) add(row *treeNavRow) {
	n.rows = append(n.rows, row)
	if row.id != "" {
		n.byID[row.id] = row
	}
}

func (n *treeNav) keepFocus(row *treeNavRow) {
	if n.keep != nil && row.id != "" {
		n.keep(row.id)
	}
}

func (n *treeNav) focus(row *treeNavRow) {
	if row != nil {
		row.el.Focus()
	}
}

// keys is a row's one handler: Up and Down walk the visible rows, Left and
// Right close and open a branch, or walk out to the parent and in to the
// first child, and Enter opens what the row names.
func (n *treeNav) keys(row *treeNavRow) func(ui.KeyEvent) bool {
	return func(ev ui.KeyEvent) bool {
		i := slices.Index(n.rows, row)
		if i < 0 {
			return false
		}
		switch ev.Key {
		case ui.KeyUp:
			if i > 0 {
				n.focus(n.rows[i-1])
			}
			return true
		case ui.KeyDown:
			if i+1 < len(n.rows) {
				n.focus(n.rows[i+1])
			}
			return true
		case ui.KeyHome:
			if len(n.rows) > 0 {
				n.focus(n.rows[0])
			}
			return true
		case ui.KeyEnd:
			if len(n.rows) > 0 {
				n.focus(n.rows[len(n.rows)-1])
			}
			return true
		case ui.KeyRight:
			if row.open != nil && !row.open() {
				n.keepFocus(row)
				row.toggle()
				return true
			}
			if i+1 < len(n.rows) && n.rows[i+1].depth > row.depth {
				n.focus(n.rows[i+1])
			}
			return true
		case ui.KeyLeft:
			if row.open != nil && row.open() {
				n.keepFocus(row)
				row.toggle()
				return true
			}
			n.focus(n.byID[row.parent])
			return true
		case ui.KeyEnter, ui.KeySpace:
			if row.enter != nil {
				row.enter()
				return true
			}
			return false
		}
		return false
	}
}

// addTreeRow registers a row for the tree's keys and gives it the keyboard
// back when a fold or an unfold has just remade it.
func (a *app) addTreeRow(nav *treeNav, row *treeNavRow) {
	nav.add(row)
	if a.treeFocusID == row.id {
		a.treeFocusID = ""
		row.el.Focus()
	}
}

func folderNavID(path string) string { return "folder:" + path }
func requestNavID(key string) string { return "request:" + key }
func exampleNavID(key, id string) string {
	return "example:" + key + "/" + id
}

// collectionTree uses full paths for identity and short names for presentation.
// Search opens matching ancestors without rewriting the user's collapsed state.
// VS Code's tree FindFilter (src/vs/base/browser/ui/tree/abstractTree.ts)
// scores in place, so matching requests and folders stay in their path order
// and only the label's matched runes are highlighted.
func (a *app) collectionTree() {
	// The tree is a snapshot of the library: it is made again when the
	// library, the search, the folds or the choice change, and holds the
	// only field in it, a folder's name being renamed, through a binding
	// that leaves the row alone while it is typed in.
	ui.DynamicOn(see(a.collectionTreeKey), func(string) {
		a.collectionTreeRows()
	})
}

// collectionTreeKey changes when the tree's rows do. A name being typed in
// the rename field is not part of it: that field must keep the focus.
func (a *app) collectionTreeKey() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%d|%d|%s|%t|%s|", strings.TrimSpace(a.requestQuery), a.requestGen, a.page, a.requestChoice, a.windowBehind, a.folderRename.path)
	// A collection root has no folder settings of its own: its fold is part
	// of the key too, or collapsing it would leave the rows as they were.
	for _, name := range a.collectionNames() {
		fmt.Fprintf(&b, "c:%s:%t;", name, a.collectionShown(name).Get())
	}
	for _, f := range a.folders {
		fmt.Fprintf(&b, "f:%s:%t;", f.Path, a.collectionShown(f.Path).Get())
	}
	for _, r := range a.requests {
		open := ""
		if len(r.Examples) > 0 {
			open = strconv.FormatBool(a.exampleShown(r.key()).Get())
		}
		fmt.Fprintf(&b, "r:%s:%s:%s:%s:%d:%s;", r.key(), r.Name, r.Collection, cmp.Or(r.Protocol, r.Method), len(r.Examples), open)
	}
	for _, d := range a.documents {
		if d.savedKey == "" {
			fmt.Fprintf(&b, "d:%s:%s;", d.title(), cmp.Or(d.protocol, d.composeMethod))
		}
	}
	fmt.Fprintf(&b, "u:%t", a.collectionShown(unsavedGroup).Get())
	return b.String()
}

func (a *app) collectionTreeRows() {
	c := ui.Current()
	// The rows register in reading order as they are made: one key handler
	// then walks what shows, the way TreeBase did.
	nav := newTreeNav(func(id string) { a.treeFocusID = id })
	query := strings.TrimSpace(a.requestQuery)
	source := strconv.Itoa(a.requestGen)
	requests := a.fuzzyList(query, "collection-tree-request", source, len(a.requests), func(i int) fuzzyListItem {
		r := a.requests[i]
		return fuzzyListItem{label: r.Name, detail: r.Collection + " " + r.URL + " " + cmp.Or(r.Protocol, r.Method)}
	}, false)
	folders := a.fuzzyList(query, "collection-tree-folder", source, len(a.folders), func(i int) fuzzyListItem {
		path := a.folders[i].Path
		_, name, found := strings.CutLast(path, "/")
		if !found {
			name = path
		}
		return fuzzyListItem{label: name, detail: path}
	}, false)
	requestMatches := make(map[string][]fuzzy.Match, len(requests))
	folderMatches := make(map[string][]fuzzy.Match, len(folders))
	paths := map[string]bool{}
	addPath := func(path string) {
		for path != "" {
			paths[path] = true
			parent, _, found := strings.CutLast(path, "/")
			if !found {
				break
			}
			path = parent
		}
	}
	for _, hit := range requests {
		requestMatches[a.requests[hit.index].key()] = hit.matches
		addPath(a.requests[hit.index].Collection)
	}
	for _, hit := range folders {
		path := a.folders[hit.index].Path
		folderMatches[path] = hit.matches
		addPath(path)
	}
	var branch func(string, int)
	branch = func(parent string, depth int) {
		for _, path := range folderOrder(parent, paths, a.library.folderOrder) {
			_, name, found := strings.CutLast(path, "/")
			if !found {
				name = path
			}
			open := a.collectionShown(path)
			if query != "" {
				open = ui.NewSignal(true)
			}
			folderDrag := libraryDrag{kind: folderItem, id: path}
			menu := func(m *ui.Menu) {
				mock := locales.MockFromExamples(path)
				if slices.ContainsFunc(a.rules, func(r capture.Rule) bool { return r.Scenario == path }) {
					mock = locales.RebuildScenarioFromExamples(path)
				}
				actions := append([]action{
					do("collection.run", locales.RunEllipsis(), func() { a.openRunnerFor(path) }).in("run"),
					do("collection.new-request", locales.NewRequest(), func() { a.newRequestIn(path) }).in("create"),
					do("collection.new-folder", locales.NewFolder(), func() { a.newFolderIn(path) }).in("create"),
					do("collection.rename", locales.RenameNamed(name), func() { a.startFolderRename(path) }).in("edit"),
					do("collection.docs", locales.ViewDocumentation(), func() { a.openDocs(path) }).in("open"),
					do("collection.history", locales.LocalHistoryEllipsis(), func() { a.openFolderHistory(path) }).in("open"),
				}, a.folderSettingsActions(path)...)
				serve := do("collection.mockserve", locales.StartMockServer(), func() { a.startCollectionMock(path) }).
					when(a.examplesUnder(path), locales.SaveAResponseAsAn()).in("edit")
				if running := a.mocks[path]; running != nil {
					serve = do("collection.mockstop", locales.StopMockServerAt(running.url), func() { a.stopCollectionMock(path) }).in("edit")
				}
				actionMenu(m, append(actions,
					serve,
					do("collection.mock", mock, func() { a.scenarioFromExamples(path) }).
						when(a.examplesUnder(path), locales.SaveAResponseAsAn()).in("edit"),
					do("library.move", locales.MoveToEllipsis(), func() { a.openMoveTo(folderDrag) }).in("edit"),
					do("collection.delete", locales.DeletePathEllipsis(path), func() { a.confirmDeleteFolder(path) }).in("danger")))
			}
			base := treeRow(depth).Label(locales.CollectionPath(path)).Drag(folderDrag)
			base = treeRowShortcuts(base, func() { a.startFolderRename(path) }, func() { a.confirmDeleteFolder(path) })
			row := uikit.ContextMenu(base, menu)
			folder := &treeNavRow{id: folderNavID(path), depth: depth, el: row, parent: folderNavID(parent), open: open.Peek, toggle: func() {
				open.Set(!open.Peek())
				changed()
			}}
			folder.enter = folder.toggle
			a.addTreeRow(nav, folder)
			row.OnKey(nav.keys(folder))
			hovered, dragging := ui.NewSignal(false), ui.NewSignal(false)
			row.OnHover(hovered.Set)
			row.OnDragging(dragging.Set)
			row.Style(s.Dynamic(func() s.Attr {
				if dragging.Get() {
					return s.Opacity(0.5)
				}
				return s.Attr{}
			}))
			a.queueTreeDrop(row, folderDrag, true, parent, paths)
			row.Children(func() {
				branchArrow(open, func() { a.treeFocusID = folderNavID(path) })
				a.folderName(path, name, folderMatches[path])
				if a.folderRename.path == path {
					return
				}
				// The folder's actions sit at the row's end as one cluster: a
				// new request in this folder, then the folder's menu, 2 points
				// apart. While they show, the name gives them their room and
				// ends in an ellipsis before them, as Postman's tree does, so
				// the cluster needs no face of its own over the row's wash.
				clusterWidth := uikit.HeightRowAction*2 + ui.Untrack(c.Theme).Space(uikit.SpaceHair)
				shown := func() bool { return hovered.Get() || row.FocusWithin() }
				// Always built, so the menu after it keeps its identity (and
				// an open menu stays open) as the row's hover changes.
				room := ui.Box().Style(s.Width(func() float32 {
					if shown() {
						return clusterWidth
					}
					return 0
				}), s.NoShrink(true))
				_ = room
				actions := ui.Row().Style(s.Position(s.Absolute), s.Right(uikit.RowActionInset), s.Top(uikit.RowActionInset),
					s.Gap(ui.Untrack(c.Theme).Space(uikit.SpaceHair)), s.Width(clusterWidth), s.Height(uikit.HeightRowAction),
					s.Dynamic(func() s.Attr {
						if shown() {
							return s.Attr{}
						}
						return s.Opacity(0)
					}))
				actions.Children(func() {
					uikit.RowIconButton(locales.NewRequest(), locales.NewRequest(), plusIcon).OnClick(act(func() {
						a.newRequestIn(path)
					}))
					uikit.MoreMenu(locales.CollectionActionsPrefix(path), menu)
				})
			})
			if open.Peek() {
				branch(path, depth+1)
			}
		}
		for _, r := range a.requests {
			requestMatch, shown := requestMatches[r.key()]
			method := cmp.Or(r.Protocol, r.Method)
			if r.Collection != parent || !shown {
				continue
			}
			requestDrag := libraryDrag{kind: requestItem, id: r.key()}
			menu := func(m *ui.Menu) {
				actionMenu(m, append(append([]action{
					do("request.send", locales.SendRequest(), func() {
						a.openSaved(r.key())
						a.sendComposed()
					}).in("run"),
					do("request.copy-curl", locales.CopyAsCurl(), func() {
						// Copying does not open a tab. A transient document gives
						// the saved request the same preparation as the editor's
						// own Copy as cURL action.
						a.copyRequest(flow{}, a.newDocument(r, r.key()), "cURL")
					}).in("run"),
					do("request.code", locales.GenerateCode(), func() {
						a.openSaved(r.key())
						a.openCode()
					}).in("run"),
					do("request.open", locales.Open(), func() { a.openSaved(r.key()) }).in("open"),
					do("request.history", locales.LocalHistoryEllipsis(), func() { a.openRequestHistory(r.key()) }).in("open"),
					do("request.rename", locales.RenameRequest(), func() {
						a.openSaved(r.key())
						a.startRequestRename(a.requestDocument)
					}).in("edit"),
					do("request.duplicate", locales.DuplicateAsNewRequest(), func() { a.duplicateSaved(r) }).in("edit"),
				}, a.folderSettingsActions(r.Collection)...),
					do("library.move", locales.MoveToEllipsis(), func() { a.openMoveTo(requestDrag) }).in("edit"),
					do("request.delete", locales.DeleteRequest(), func() { a.confirmDeleteRequest(r.key(), r.Name) }).in("danger")))
			}
			// The sidebar has one choice: a request only while it is shown.
			chosen := a.page == pageRequest && a.requestChoice == r.key()
			// Search filters request rows as before; it never opens their
			// example groups.
			var examplesOpen *ui.Signal[bool]
			if len(r.Examples) > 0 {
				examplesOpen = a.exampleShown(r.key())
			}
			label := r.Name
			if len(r.Examples) > 0 {
				label += " · " + locales.ExamplesCountLabel(len(r.Examples))
			}
			base := treeRow(depth).Label(label).Drag(requestDrag)
			base = treeRowShortcuts(base, func() {
				a.openSaved(r.key())
				a.startRequestRename(a.requestDocument)
			}, func() { a.confirmDeleteRequest(r.key(), r.Name) })
			if a.treeFocus == r.key() {
				// The row already exists, so it takes the keyboard now rather
				// than through AutoFocus, which is for new elements. Opening
				// the tab moved the focus to the editor; this puts it back.
				base.Focus()
				a.treeFocus, a.treeFocusPending = "", false
			}
			dragging := ui.NewSignal(false)
			base.OnDragging(dragging.Set)
			base.Style(s.Dynamic(func() s.Attr {
				if dragging.Get() {
					return s.Opacity(0.5)
				}
				return s.Attr{}
			}))
			a.queueTreeDrop(base, requestDrag, false, parent, paths)
			// The row shows the name and method; the card carries the whole
			// address and where the request lives.
			card := uikit.HoverCard{Title: r.Name, Meta: method, Rows: []uikit.HoverCardRow{{Key: "URL", Value: r.URL}}}
			if r.Collection != "" {
				card.Meta = method + " · " + r.Collection
			}
			// A menu acts on the row under the pointer. Marking that row as
			// the open one as the menu opens keeps it identifiable after the
			// pointer leaves it for the menu, as VS Code keeps the row it
			// right-clicked.
			mark := func() {
				if a.requestChoice != r.key() {
					a.previewSaved(r.key())
				}
			}
			request := &treeNavRow{id: requestNavID(r.key()), depth: depth, el: base,
				enter: func() { a.openSaved(r.key()) }}
			if r.Collection != "" {
				request.parent = folderNavID(r.Collection)
			}
			if examplesOpen != nil {
				request.open = examplesOpen.Peek
				request.toggle = func() {
					examplesOpen.Set(!examplesOpen.Peek())
					changed()
				}
			}
			a.addTreeRow(nav, request)
			base.OnKey(nav.keys(request))
			row := uikit.ContextMenuOn(uikit.CardTipBeside(base, card).
				OnClick(act(func() {
					a.previewSaved(r.key())
					// The row keeps the keyboard: choosing a request in the
					// tree must not move the caret into the document it shows.
					base.Focus()
					// Opening an unopened saved request assigns its ID, so read
					// the key back from the active choice rather than the row's
					// pre-open copy.
					a.treeFocus, a.treeFocusPending = a.requestChoice, true
				})), mark, menu)
			// A single click browses in the preview tab; a double click pins
			// it, as opening the request from its menu does.
			row.OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
					a.openSaved(r.key())
				}
			})
			if chosen {
				uikit.Selected(row, see(func() bool { return !a.windowBehind }))
			}
			hovered := ui.NewSignal(false)
			row.OnHover(hovered.Set)
			row.Children(func() {
				// The arrow's slot is empty for a leaf, so a request's method
				// and name start where a folder's name does, at every depth.
				if examplesOpen != nil {
					branchArrow(examplesOpen, func() { a.treeFocusID = requestNavID(r.key()) })
				} else {
					ui.Box().Style(s.Width(uikit.IconLarge), s.Height(uikit.IconLarge), s.NoShrink(true))
				}
				ui.Row().Style(s.Grow(1), s.Height(s.Fill), s.Gap(ui.Untrack(c.Theme).Space(uikit.SpaceM)), s.Align(s.Center)).Label(method + "  " + r.Name).Children(func() {
					// The tag is smaller than the name, so the two share a
					// baseline rather than a box centre: the name decides
					// where the line sits, and the tag follows it down.
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(ui.Untrack(c.Theme).Space(uikit.SpaceM)), s.Align(s.Baseline)).Children(func() {
						methodCell(method, a.treeMethodSlot())
						fuzzyListBody(r.Name, requestMatch).Style(s.SingleLine(true), s.Grow(1))
					})
					// The dot follows the edited state per tick, not the
					// tree's structural key: editing a request does not
					// rebuild the tree, so a captured flag would leave
					// the dot absent (or stale) until the next fold.
					ui.Show(see(func() bool {
						return slices.ContainsFunc(a.documents, func(d *requestDocument) bool { return d.savedKey == r.key() && d.dirty() })
					}), unsavedDot)
					if chosen {
						// The row being edited reserves the action slot in its
						// flow: the name ends at an ellipsis before ⋯, and the
						// unsaved dot never sits under the menu.
						uikit.MoreMenu(locales.RequestActionsPrefix(r.Name), menu).Style(s.Shrink(0))
						return
					}
					// As on a folder row: while the actions show, the name
					// gives them their room and ends in an ellipsis before
					// them, so the menu needs no face of its own over the
					// row's wash and never sits on the text.
					shown := func() bool { return hovered.Get() || row.FocusWithin() }
					ui.Box().Style(s.Width(func() float32 {
						if shown() {
							return uikit.HeightRowAction
						}
						return 0
					}), s.NoShrink(true))
					action := uikit.MoreMenu(locales.RequestActionsPrefix(r.Name), menu).
						Style(s.Position(s.Absolute), s.Right(uikit.RowActionInset), s.Top(uikit.RowActionInset))
					// The other requests wait for the pointer or for focus to
					// enter the row.
					action.Style(s.Dynamic(func() s.Attr {
						if shown() {
							return s.Attr{}
						}
						return s.Opacity(0)
					}))
				})
			})
			if examplesOpen != nil && examplesOpen.Peek() {
				a.treeExamples(r, depth+1, nav)
			}
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
		a.unsavedRequests(query, nav)
		branch("", 0)
		// Nothing saved yet: the tree offers the one thing a collection
		// needs, a request, instead of a sentence about where one would go.
		if len(a.requests) == 0 && len(paths) == 0 {
			row := treeRow(0).Label(locales.NewRequest()).OnClick(act(a.openCompose))
			newRow := &treeNavRow{id: "new-request", depth: 0, el: row, enter: a.openCompose}
			a.addTreeRow(nav, newRow)
			row.OnKey(nav.keys(newRow))
			row.Children(func() {
				ui.Row().Style(s.Width(uikit.IconLarge), s.NoShrink(true), s.Justify(s.Center)).Children(func() {
					ui.Icon(plusIcon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted))
				})
				uikit.Body(locales.NewRequest()).Style(s.SingleLine(true), s.Grow(1))
			})
		}
	})
}

// treeExamples lists one saved request's examples under its expanded row.
// Choosing one opens the request on that example, exactly as the sidebar's
// Examples panel does.
func (a *app) treeExamples(r savedRequest, depth int, nav *treeNav) {
	t := ui.Current().Theme()
	for i, e := range r.Examples {
		row := treeRow(depth).Label(locales.OpenExampleNamed(e.Name))
		openExample := &treeNavRow{id: exampleNavID(r.key(), e.ID), depth: depth, el: row,
			parent: requestNavID(r.key()),
			enter:  func() { a.openSavedExample(r, i) }}
		a.addTreeRow(nav, openExample)
		row.OnKey(nav.keys(openExample))
		row.Children(func() {
			// Examples are leaves in a request's branch, one level in; the
			// empty slot keeps their status under the parent's method.
			ui.Box().Style(s.Width(uikit.IconLarge), s.Height(uikit.IconLarge), s.NoShrink(true))
			uikit.DataMeta(strconv.Itoa(e.Status)).Style(s.TextColor(uikit.StatusColor(e.Status, t)), s.Width(28))
			uikit.Body(e.Name).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		})
		row.OnClick(act(func() {
			a.openSavedExample(r, i)
		}))
	}
}

// unsavedGroup keys the Unsaved group's open state among the collections'.
const unsavedGroup = "\x00unsaved"

// unsavedRequests lists the open requests no collection holds yet, above the
// collections: with one request on screen at a time, this is where a new
// one waits while another is shown.
func (a *app) unsavedRequests(query string, nav *treeNav) {
	c := ui.Current()
	hits := a.fuzzyList(query, "collection-tree-unsaved", strconv.Itoa(len(a.documents))+":"+strconv.Itoa(a.requestGen), len(a.documents), func(i int) fuzzyListItem {
		d := a.documents[i]
		return fuzzyListItem{label: d.title(), detail: d.composeURL + " " + cmp.Or(d.protocol, d.composeMethod)}
	}, false)
	unsaved := make([]*requestDocument, 0, len(hits))
	matches := make(map[*requestDocument][]fuzzy.Match, len(hits))
	for _, hit := range hits {
		d := a.documents[hit.index]
		if d.savedKey != "" {
			continue
		}
		unsaved = append(unsaved, d)
		matches[d] = hit.matches
	}
	if len(unsaved) == 0 {
		return
	}
	open := a.collectionShown(unsavedGroup)
	group := treeRow(0).Label(locales.UnsavedRequests())
	groupRow := &treeNavRow{id: folderNavID(unsavedGroup), depth: 0, el: group, open: open.Peek, toggle: func() {
		open.Set(!open.Peek())
		changed()
	}}
	groupRow.enter = groupRow.toggle
	a.addTreeRow(nav, groupRow)
	group.OnKey(nav.keys(groupRow))
	group.Children(func() {
		branchArrow(open, func() { a.treeFocusID = folderNavID(unsavedGroup) })
		uikit.Body(locales.Unsaved()).Style(s.SingleLine(true), s.Grow(1))
		uikit.Meta(fmt.Sprint(len(unsaved))).Style(s.FontFeatures("tnum"))
	})
	group.OnClick(act(func() {
		open.Set(!open.Peek())
	}))
	if !open.Peek() {
		return
	}
	for _, d := range unsaved {
		method := cmp.Or(d.protocol, d.composeMethod)
		chosen := a.page == pageRequest && a.requestDocument == d
		item := uikit.Tip(treeRow(1).Label(locales.UnsavedPrefix(d.title())),
			method+" "+d.composeURL).
			OnClick(act(func() { a.activateDocument(d) }))
		unsavedRow := &treeNavRow{id: requestNavID("draft:" + d.title()), depth: 1, el: item,
			parent: folderNavID(unsavedGroup),
			enter:  func() { a.activateDocument(d) }}
		a.addTreeRow(nav, unsavedRow)
		item.OnKey(nav.keys(unsavedRow))
		if chosen {
			uikit.Selected(item, see(func() bool { return !a.windowBehind }))
		}
		item.Children(func() {
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(ui.Untrack(c.Theme).Space(uikit.SpaceM)), s.Align(s.Baseline)).Children(func() {
				methodCell(method, a.treeMethodSlot())
				fuzzyListBody(d.title(), matches[d]).Style(s.SingleLine(true), s.Grow(1))
			})
		})
	}
}

// unsavedDot marks a request whose open document has changes to save.
// NoShrink keeps it whole: beside a growing name it would otherwise
// be squeezed to nothing on long-named rows, into the menu's corner.
func unsavedDot() {
	ui.Box().Style(s.Width(6), s.Height(6), s.NoShrink(true), s.Radius(uikit.RadiusControl), s.Background(s.Palette.Accent)).Label(locales.UnsavedChanges())
}
