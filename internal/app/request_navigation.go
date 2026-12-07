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

// TODO(mygo 1.0): ui.TreeItemParts is gone: ui.TreeBase(roots, key, children, row) is a Tree without its look
// treeRow gives one row of the sidebar's tree the rows' metrics: a control
// high, inset like the sidebar's other rows, indented by its depth, with the
// quiet face under the pointer. A branch puts its arrow in the row's slot; a
// leaf starts with what it holds, so a request's name follows its method with
// no empty slot between them.
func treeRow(item ui.TreeItemParts, depth int) ui.Element {
	c := ui.Current()
	t := c.Theme()
	row := item.Row.Height(uikit.HeightRow).Margin(0, t.Space(uikit.SpaceS)).Padding(0, t.Space(uikit.SpaceS)).
		PaddingStart(t.Space(uikit.SpaceS) + float32(depth)*t.Space(uikit.SpaceM)).Gap(t.Space(uikit.SpaceM)).Radius(uikit.RadiusControl).AlignItems(s.Center)
	if row.Hovered() {
		row.Background(s.Palette.SurfaceHover)
	}
	// TreeBase leaves the keyboard's ring to the row it builds; without it a
	// Tab into the collection tree moves the focus with nothing on screen.
	if row.FocusVisible() {
		row.Border(max(float32(2), t.FocusRingWidth), uikit.Colors(t).Primary)
	}
	return row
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
func branchArrow(open *bool) {
	icon := statusMoreIcon
	if *open {
		icon = chevronIcon
	}
	arrow := ui.Box().Size(uikit.HeightRow-8, uikit.HeightRow-8).Style(s.NoShrink(true)).OnClick(func() { *open = !*open })
	arrow.Children(func() {
		ui.Icon(icon).Size(uikit.IconInline, uikit.IconInline).Style(s.TextColor(s.Palette.TextMuted))
	})
}

// folderRenameState is a collection or folder's name being edited in the
// tree: the path says which row, and focus asks the input to take the
// keyboard in the frame it appears.
type folderRenameState struct {
	path, name     string
	focus, focused bool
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
	c := ui.Current()
	t := c.Theme()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.folderRename.path == path {
		// Bare: the inline rename is the tree row itself, at row height and with the accent edge, not the kit's field face.
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep a.folderRename.name in a *ui.Signal and pass it
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		input := ui.TextInput(&a.folderRename.name).
			Label(locales.RenameNamed(name)).
			Style(s.Height(uikit.HeightRow), s.Grow(1), s.MinWidth(0), s.FontSize(uikit.Scaled(uikit.TextBody)), s.Padding(0, t.Space(uikit.SpaceS)), s.Radius(uikit.RadiusInner), s.Background(s.Palette.
				Background), s.BorderWidth(uikit.HairlineWidth), s.BorderColor(s.Palette.
				Accent)).FocusRing(false)

		if a.folderRename.focus {
			input.AutoFocus()
			a.folderRename.focus = false
		}
		// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
		input.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape {
				a.cancelFolderRename(path)
				return true
			}
			return false
		})
		// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
		switch {
		case input.Submitted():
			a.commitFolderRename(path)
		case input.Focused() || input.FocusWithin():
			a.folderRename.focused = true
		case a.folderRename.focused:
			a.commitFolderRename(path)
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

// collectionTree uses full paths for identity and short names for presentation.
// Search opens matching ancestors without rewriting the user's collapsed state.
// VS Code's tree FindFilter (src/vs/base/browser/ui/tree/abstractTree.ts)
// scores in place, so matching requests and folders stay in their path order
// and only the label's matched runes are highlighted.
func (a *app) collectionTree() {
	c := ui.Current()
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
	tree := ui.TreeBase()
	var branch func(string, int)
	branch = func(parent string, depth int) {
		children := folderOrder(parent, paths, a.library.folderOrder)
		for _, path := range children {
			_, name, found := strings.CutLast(path, "/")
			if !found {
				name = path
			}
			open := a.collectionShown(path)
			if query != "" {
				open = new(true)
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
			parts := tree.Item(open)
			treeRowShortcuts(parts.Row, func() { a.startFolderRename(path) }, func() { a.confirmDeleteFolder(path) })
			row := uikit.ContextMenu(treeRow(parts, depth).Label(locales.CollectionPath(path)).
				Drag(folderDrag), menu)
			if row.Dragging() {
				row.Style(ui.LiveOpacity(0.5))
			}
			a.queueTreeDrop(row, folderDrag, true, parent, paths)
			row.Children(func() {
				branchArrow(open)
				a.folderName(path, name, folderMatches[path])
				if a.folderRename.path == path {
					return
				}
				// The folder's actions sit at the row's end as one cluster: a
				// new request in this folder, then the folder's menu, 2 points
				// apart. While they show, the name gives them their room and
				// ends in an ellipsis before them, as Postman's tree does, so
				// the cluster needs no face of its own over the row's wash.
				clusterWidth := uikit.HeightRowAction*2 + c.Theme().Space(uikit.SpaceHair)
				shown := row.Hovered() || row.FocusWithin()
				// Always built, so the menu after it keeps its identity (and
				// an open menu stays open) as the row's hover changes.
				room := ui.Box().Style(s.Width(0), s.NoShrink(true))
				if shown {
					// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
					room.Width(clusterWidth)
				}
				// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceHair)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				actions := ui.Row().Style(s.Position(s.Absolute), s.Right(uikit.RowActionInset), s.Top(uikit.RowActionInset), s.Gap(c.Theme().Space(uikit.SpaceHair))).Size(clusterWidth, uikit.HeightRowAction)
				if !shown {
					// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
					actions.Style(ui.LiveOpacity(0))
				}
				actions.Children(func() {
					if uikit.RowIconButton(locales.NewRequest(), locales.NewRequest(), plusIcon).Clicked() {
						a.newRequestIn(path)
					}
					uikit.MoreMenu(locales.CollectionActionsPrefix(path), menu)
				})
			})
			parts.Group(func() { branch(path, depth+1) })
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
			edited := slices.ContainsFunc(a.documents, func(d *requestDocument) bool { return d.savedKey == r.key() && d.dirty() })
			// Search filters request rows as before; it never opens their
			// example groups.
			var examplesOpen *bool
			if len(r.Examples) > 0 {
				examplesOpen = a.exampleShown(r.key())
			}
			item := tree.Item(examplesOpen)
			treeRowShortcuts(item.Row, func() {
				a.openSaved(r.key())
				a.startRequestRename(a.requestDocument)
			}, func() { a.confirmDeleteRequest(r.key(), r.Name) })
			if a.treeFocus == r.key() {
				if a.treeFocusPending {
					a.treeFocusPending = false
					// TODO(mygo 1.0): c.AnimationFrame is gone: an animated value (ui.NewAnimated, ui.Spring) or ui.OnFrame asks for frames while it moves; in a Draw, p.RepaintNext()
					c.AnimationFrame()
				} else {
					// The row already exists, so AutoFocus (new elements
					// only) would do nothing. Give it the keyboard now, a
					// frame after the preview's editor focus has run.
					item.Row.Focus()
					a.treeFocus = ""
				}
			}
			label := r.Name
			if len(r.Examples) > 0 {
				label += " · " + locales.ExamplesCountLabel(len(r.Examples))
			}
			base := treeRow(item, depth).Label(label).Selected(chosen).
				Drag(requestDrag)
			// TODO(mygo 1.0): Dragging() is gone: use .OnDragging(func(bool) { … })
			if base.Dragging() {
				// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
				base.Style(ui.LiveOpacity(0.5))
			}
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
			// The row keeps the keyboard after opening a preview: a click
			// selects the tree item, and its F2/Delete gestures act on it
			// rather than on the editor that preview opened. The focus is
			// applied on the next tree build, after opening the tab has
			// moved it to the editor.
			row := uikit.ContextMenuOn(uikit.CardTipBeside(base, card).
				OnClick(func() {
					a.previewSaved(r.key())
					// Opening an unopened saved request assigns its ID, so read
					// the key back from the active choice rather than the row's
					// pre-open copy.
					a.treeFocus, a.treeFocusPending = a.requestChoice, true
				}), mark, menu)
			// A single click browses in the preview tab; a double click pins
			// it, as opening the request from its menu does.
			if row.DoubleClicked() {
				a.openSaved(r.key())
			}
			if chosen {
				uikit.Selected(row, !a.windowBehind)
			}
			row.Children(func() {
				// The arrow's slot is empty for a leaf, so a request's method
				// and name start where a folder's name does, at every depth.
				if examplesOpen != nil {
					branchArrow(examplesOpen)
				} else {
					ui.Box().Size(uikit.IconLarge, uikit.IconLarge).Style(s.NoShrink(true))
				}
				// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(s.Grow(1), s.Height(s.Fill), s.Gap(c.Theme().Space(uikit.SpaceM)), s.Align(s.Center)).Label(method + "  " + r.Name).Children(func() {
					// The tag is smaller than the name, so the two share a
					// baseline rather than a box centre: the name decides
					// where the line sits, and the tag follows it down.
					// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(c.Theme().Space(uikit.SpaceM)), s.Align(s.Baseline)).Children(func() {
						methodCell(method, a.treeMethodSlot())
						fuzzyListBody(r.Name, requestMatch).Style(s.SingleLine(true), s.Grow(1))
					})
					if edited {
						unsavedDot()
					}
					if chosen {
						// The row being edited reserves the action slot in its
						// flow: the name ends at an ellipsis before ⋯, and the
						// unsaved dot never sits under the menu.
						uikit.MoreMenu(locales.RequestActionsPrefix(r.Name), menu).Shrink(0)
						return
					}
					action := uikit.MoreMenu(locales.RequestActionsPrefix(r.Name), menu).
						Absolute().Right(uikit.RowActionInset).Top(uikit.RowActionInset).Background(uikit.Colors(c.Theme()).Window)
					// The other requests wait for the pointer or for focus to
					// enter the row.
					// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
					if !base.Hovered() && !row.FocusWithin() {
						action.Style(ui.LiveOpacity(0))
					}
				})
			})
			if examplesOpen != nil {
				item.Group(func() { a.treeExamples(tree, r, depth+1) })
			}
		}
	}
	tree.Root.Gap(0).Children(func() {
		a.unsavedRequests(tree, query)
		branch("", 0)
		// Nothing saved yet: the tree offers the one thing a collection
		// needs, a request, instead of a sentence about where one would go.
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(a.requests) == 0 && len(paths) == 0 {
			item := tree.Item(nil)
			row := treeRow(item, 0).Label(locales.NewRequest()).OnClick(a.openCompose)
			row.Children(func() {
				ui.Row().Style(s.Width(uikit.IconLarge), s.NoShrink(true), s.Justify(s.Center)).Children(func() {
					ui.Icon(plusIcon).Size(uikit.IconInline, uikit.IconInline).Style(s.TextColor(s.Palette.TextMuted))
				})
				uikit.Body(locales.NewRequest()).SingleLine().Grow(1)
			})
		}
	})
}

// TODO(mygo 1.0): ui.TreeParts is gone: ui.TreeBase(roots, key, children, row) is a Tree without its look
// treeExamples lists one saved request's examples under its expanded row.
// Choosing one opens the request on that example, exactly as the sidebar's
// Examples panel does.
func (a *app) treeExamples(tree ui.TreeParts, r savedRequest, depth int) {
	c := ui.Current()
	t := c.Theme()
	for i, e := range r.Examples {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		c.Key("example:" + r.key() + ":" + e.ID)
		row := treeRow(tree.Item(nil), depth).Label(locales.OpenExampleNamed(e.Name))
		row.Children(func() {
			// Examples are leaves in a request's branch, one level in; the
			// empty slot keeps their status under the parent's method.
			ui.Box().Size(uikit.IconLarge, uikit.IconLarge).Style(s.NoShrink(true))
			uikit.DataMeta(strconv.Itoa(e.Status)).TextColor(uikit.StatusColor(e.Status, t)).Width(28)
			uikit.Body(e.Name).SingleLine().Grow(1).MinWidth(0)
		})
		row.OnClick(func() {
			a.openSavedExample(r, i)
		})
	}
}

// unsavedGroup keys the Unsaved group's open state among the collections'.
const unsavedGroup = "\x00unsaved"

// TODO(mygo 1.0): ui.TreeParts is gone: ui.TreeBase(roots, key, children, row) is a Tree without its look
// unsavedRequests lists the open requests no collection holds yet, above the
// collections: with one request on screen at a time, this is where a new
// one waits while another is shown.
func (a *app) unsavedRequests(tree ui.TreeParts, query string) {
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
	group := tree.Item(open)
	row := treeRow(group, 0).Label(locales.UnsavedRequests())
	row.Children(func() {
		branchArrow(open)
		uikit.Body(locales.Unsaved()).SingleLine().Grow(1)
		uikit.Meta(fmt.Sprint(len(unsaved))).FontFeatures("tnum")
	})
	group.Group(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, d := range unsaved {
			method := cmp.Or(d.protocol, d.composeMethod)
			chosen := a.page == pageRequest && a.requestDocument == d
			item := uikit.Tip(treeRow(tree.Item(nil), 1).Label(locales.UnsavedPrefix(d.title())).
				Selected(chosen), method+" "+d.composeURL).
				OnClick(func() { a.activateDocument(d) })
			if chosen {
				uikit.Selected(item, !a.windowBehind)
			}
			item.Children(func() {
				// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(c.Theme().Space(uikit.SpaceM)), s.Align(s.Baseline)).Children(func() {
					methodCell(method, a.treeMethodSlot())
					fuzzyListBody(d.title(), matches[d]).Style(s.SingleLine(true), s.Grow(1))
				})
			})
		}
	})
}

// unsavedDot marks a request whose open document has changes to save.
func unsavedDot() {
	ui.Box().Size(6, 6).Style(s.Radius(uikit.RadiusControl), s.Background(s.Palette.Accent)).Label(locales.UnsavedChanges())
}
