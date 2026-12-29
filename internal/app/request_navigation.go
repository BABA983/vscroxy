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
//
// The row is read as one item, so the buttons in it are the pointer's
// (TabStop(false)): the keyboard finds what they do in the row's own menu.
func treeRow(depth int) ui.Element {
	return ui.Row().Group().Role(ui.RoleTreeItem).Level(depth+1).Focusable().Style(
		s.Height(uikit.HeightRow), s.Margin(0, uikit.SpaceS),
		s.Padding(0, uikit.SpaceS),
		s.PaddingStart(uikit.SpaceS+float32(depth)*uikit.SpaceM),
		s.Gap(uikit.SpaceM), s.Radius(uikit.RadiusControl), s.Align(s.Center),
		s.Hover(s.Background(uikit.WashHover)),
		// TreeBase leaves the keyboard's ring to the row it builds; without
		// it a Tab into the collection tree moves the focus with nothing on
		// screen.
		s.FocusVisible(uikit.InnerRing),
	)
}

// treeRowShortcuts gives a focused collection-tree row the desktop's rename
// and delete gestures. They are scoped to the row, so F2 still renames a
// variable while the caret is in the editor and only acts on the tree when
// the tree itself has the keyboard.
func treeRowShortcuts(row ui.Element, rename, remove func()) ui.Element {
	del := flowDeleteShortcut()
	return row.OnShortcut(0, ui.KeyF2, rename).OnShortcut(del.mods, del.key, act(remove)).
		// Deleting moves the keyboard to the next row, so a held key would
		// take the rest of the folder with it. ShortcutRepeated is only set
		// for the window's shortcuts, not an element's.
		OnKey(func(k ui.KeyEvent) bool {
			return k.Repeat && k.Mods == del.mods && k.Key == del.key && row.Focused()
		})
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
	methodAdvance := uikit.Scaled(uikit.MethodTagSize) * 0.68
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
	if a.folderRename.path == path {
		// Bare: the inline rename is the tree row itself, at row height and with a focused field's edge, not the kit's field face.
		input := ui.TextInput(bindField(&a.folderRename.name)).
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
			Style(s.Height(uikit.HeightRow), s.Grow(1), s.MinWidth(0), s.FontSize(uikit.Scaled(uikit.TextBody)), s.Padding(0, uikit.SpaceS), s.Radius(uikit.RadiusInner), s.Background(s.Palette.Background),
				s.BorderWidth(uikit.HairlineWidth), s.BorderColor(uikit.P.Ring), s.Focused(s.BorderColor(uikit.P.Ring)))

		if a.folderRename.focus {
			input.AutoFocus()
			a.folderRename.focus = false
		}
		return
	}
	uikit.Tip(treeName(name, matches), path)
}

func treeName(name string, matches []fuzzy.Match) ui.Element {
	return fuzzyListBody(name, matches).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.Ellipsis("…")).TruncateMiddle()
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
	if parent == "" {
		base = locales.NewCollectionMenu()
	}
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
		if ev.Mods != 0 {
			return false
		}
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
	if a.treeRevealID == row.id {
		a.treeRevealID = ""
		row.el.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center, NearestContainer: true})
	}
	if a.treeFocusID == row.id {
		a.treeFocusID = ""
		row.el.Focus()
	}
}

func folderNavID(path string) string       { return "folder:" + path }
func requestNavID(key string) string       { return "request:" + key }
func draftNavID(d *requestDocument) string { return requestNavID("draft:" + strconv.Itoa(d.id)) }
func exampleNavID(key, id string) string {
	return "example:" + key + "/" + id
}

type collectionTreeInput struct {
	generation, reveal, contracts int
	page                          page
	choice, rename, drafts, folds string
}

// Saved rows change with the library generation. Only unsaved documents
// contribute labels outside the library; the rename input owns its text.
func (a *app) collectionTreeState() collectionTreeInput {
	var b strings.Builder
	for _, d := range a.documents {
		if d.savedKey == "" {
			d.observeMethod().Get()
			if d.usesCaptureName() || strings.TrimSpace(a.requestQuery) != "" {
				d.observeURL().Get()
			}
			fmt.Fprintf(&b, "d:%d:%t:%s:%s;", d.id, d == a.requestDocument, d.title(), cmp.Or(d.protocol, d.composeMethod))
			if strings.TrimSpace(a.requestQuery) != "" {
				b.WriteString(d.composeURL)
			}
		}
	}
	return collectionTreeInput{generation: a.requestGen, reveal: a.treeRevealGen, page: a.page, choice: a.requestChoice, rename: a.folderRename.path, drafts: b.String()}
}

func (a *app) collectionFoldKey(folds collectionFolds) string {
	var b strings.Builder
	for _, name := range a.collectionPaths() {
		b.WriteString(strconv.FormatBool(folds.shown(name).Get()))
	}
	for i := range a.requests {
		r := &a.requests[i]
		if len(r.Examples) > 0 {
			b.WriteString(strconv.FormatBool(a.exampleShown(r.key()).Get()))
		}
	}
	b.WriteString(strconv.FormatBool(folds.shown(unsavedGroup).Get()))
	return b.String()
}

func (a *app) collectionTreeRows(contracts int, folds collectionFolds) *treeNav {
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
			open := folds.shown(path)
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
			if a.folderRename.path == path {
				// An item is read as one: the name being typed would not be.
				base.Role(ui.RoleGroup)
			}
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
				clusterWidth := uikit.HeightRowAction*2 + uikit.SpaceHair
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
					s.Gap(uikit.SpaceHair), s.Width(clusterWidth), s.Height(uikit.HeightRowAction),
					s.Dynamic(func() s.Attr {
						if shown() {
							return s.Attr{}
						}
						return s.Opacity(0)
					}))
				actions.Children(func() {
					uikit.RowIconButton(locales.NewRequest(), locales.NewRequest(), plusIcon).TabStop(false).OnClick(act(func() {
						a.newRequestIn(path)
					}))
					uikit.MoreMenu(locales.CollectionActionsPrefix(path), menu).TabStop(false)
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
			index := len(nav.rows)
			remove := func() {
				if !a.deleteRequest(r.key(), r.Name) {
					return
				}
				// Closing the last request can reveal Live. Its traffic list
				// must not take the keyboard back from the neighboring row.
				if a.page == pageLive {
					a.workbench.listFocusAsked = true
				}
				// Skip the deleted row's examples when returning keyboard focus.
				for _, next := range nav.rows[index+1:] {
					if next.depth <= depth {
						nav.keepFocus(next)
						return
					}
				}
				if index > 0 {
					nav.keepFocus(nav.rows[index-1])
				}
			}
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
					do("request.delete", locales.DeleteRequest(), remove).in("danger")))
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
			}, remove)
			if a.treeFocus == r.key() {
				// The row already exists, so it takes the keyboard now rather
				// than through AutoFocus, which is for new elements. Opening
				// the tab moved the focus to the editor; this puts it back.
				base.Focus()
				a.treeFocus = ""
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
			// The active request already shows its URL in the editor. A card
			// on the newly focused row would cover that editor after a click.
			if chosen {
				uikit.Tip(base, r.Name)
			} else {
				card := uikit.HoverCard{Title: r.Name, Meta: method, Rows: []uikit.HoverCardRow{{Key: "URL", Value: r.URL}}}
				if r.Collection != "" {
					card.Meta = method + " · " + r.Collection
				}
				uikit.CardTip(base, card)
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
				enter: act(func() { a.openSaved(r.key()) })}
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
			row := uikit.ContextMenuOn(base.OnClick(act(func() {
				a.previewSaved(r.key())
				// The row keeps the keyboard: choosing a request in the
				// tree must not move the caret into the document it shows.
				base.Focus()
				// Opening an unopened saved request assigns its ID, so read
				// the key back from the active choice rather than the row's
				// pre-open copy.
				a.treeFocus = a.requestChoice
			})), mark, menu)
			// A single click browses in the preview tab; a double click pins
			// it, as opening the request from its menu does.
			row.OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
					a.openSaved(r.key())
				}
			})
			if chosen {
				uikit.Selected(row, observeValue(func() bool { return !a.windowBehind }).Get)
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
				ui.Row().Style(s.Grow(1), s.Height(s.Fill), s.Gap(uikit.SpaceM), s.Align(s.Center)).Label(method + "  " + r.Name).Children(func() {
					// The tag is smaller than the name, so the two share a
					// baseline rather than a box centre: the name decides
					// where the line sits, and the tag follows it down.
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(uikit.SpaceM), s.Align(s.Baseline)).Children(func() {
						methodCell(method, a.treeMethodSlot())
						treeName(r.Name, requestMatch)
					})
					key := r.key()
					ui.Show(func() bool { return a.dirtyRequests.Has(key) }, unsavedDot)
					if chosen {
						// The row being edited reserves the action slot in its
						// flow: the name ends at an ellipsis before ⋯, and the
						// unsaved dot never sits under the menu.
						uikit.MoreMenu(locales.RequestActionsPrefix(r.Name), menu).TabStop(false).Style(s.Shrink(0))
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
					action := uikit.MoreMenu(locales.RequestActionsPrefix(r.Name), menu).TabStop(false).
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
		drafts := a.matchingDrafts(query)
		if query != "" {
			count := len(requests) + len(folders) + contracts + len(drafts)
			label := locales.SearchResultCount(count)
			if count == 0 {
				label = locales.NoMatches()
			}
			uikit.Meta(label).Style(s.Margin(0, uikit.SpaceL, uikit.SpaceXS))
		}
		a.unsavedRequests(drafts, nav, folds.shown(unsavedGroup))
		branch("", 0)
	})
	return nav
}

// treeExamples lists one saved request's examples under its expanded row.
// Choosing one opens the request on that example, exactly as the sidebar's
// Examples panel does.
func (a *app) treeExamples(r savedRequest, depth int, nav *treeNav) {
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
			uikit.DataMeta(strconv.Itoa(e.Status)).Style(s.TextColor(uikit.P.StatusColor(e.Status)), s.Width(28))
			uikit.Body(e.Name).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		})
		row.OnClick(act(func() {
			a.openSavedExample(r, i)
		}))
	}
}

// unsavedGroup keys the Unsaved group's open state among the collections'.
const unsavedGroup = "\x00unsaved"

// Drafts can change without a library generation change. Score the open
// documents directly so edits and same-sized tab swaps never reuse old hits.
func (a *app) matchingDrafts(query string) []fuzzyListHit {
	indices := make([]int, 0, len(a.documents))
	for i, d := range a.documents {
		if d.savedKey == "" {
			indices = append(indices, i)
		}
	}
	seq := func(i int) int { return indices[i] }
	if query == "" {
		return fuzzyAllHits(len(indices), seq)
	}
	return fuzzyScoreHits(query, len(indices), func(i int) fuzzyListItem {
		d := a.documents[indices[i]]
		return fuzzyListItem{label: d.title(), detail: d.composeURL + " " + cmp.Or(d.protocol, d.composeMethod)}
	}, seq, false)
}

func (a *app) unsavedRequests(hits []fuzzyListHit, nav *treeNav, open *ui.Signal[bool]) {
	if len(hits) == 0 {
		return
	}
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
		uikit.Meta(fmt.Sprint(len(hits))).Style(s.FontFeatures("tnum"))
	})
	group.OnClick(act(func() {
		open.Set(!open.Peek())
	}))
	if !open.Peek() {
		return
	}
	for _, hit := range hits {
		d := a.documents[hit.seq]
		method := cmp.Or(d.protocol, d.composeMethod)
		chosen := a.page == pageRequest && a.requestDocument == d
		item := uikit.Tip(treeRow(1).Label(locales.UnsavedPrefix(d.title())),
			d.title()+" · "+method+" "+d.composeURL).
			OnClick(act(func() { a.activateDocument(d) }))
		unsavedRow := &treeNavRow{id: draftNavID(d), depth: 1, el: item,
			parent: folderNavID(unsavedGroup),
			enter:  func() { a.activateDocument(d) }}
		a.addTreeRow(nav, unsavedRow)
		item.OnKey(nav.keys(unsavedRow))
		if chosen {
			uikit.Selected(item, observeValue(func() bool { return !a.windowBehind }).Get)
		}
		item.Children(func() {
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(uikit.SpaceM), s.Align(s.Baseline)).Children(func() {
				methodCell(method, a.treeMethodSlot())
				treeName(d.title(), hit.matches)
			})
		})
	}
}

// unsavedDot marks a request whose open document has changes to save.
// NoShrink keeps it whole: beside a growing name it would otherwise
// be squeezed to nothing on long-named rows, into the menu's corner.
func unsavedDot() {
	ui.Box().Style(s.Width(6), s.Height(6), s.NoShrink(true), s.Radius(uikit.RadiusRound), s.Background(s.Palette.Accent)).Label(locales.UnsavedChanges())
}
