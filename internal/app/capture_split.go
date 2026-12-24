package app

// Two capture views can share the window the way VS Code shares an editor
// group: each group keeps its own conditions, rows, selection, scroll and
// inspector, while both read the same flow store. Views are the tabs the
// groups show; a group is a window slot holding one of them.

import (
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/richtext"
)

// captureInspectorState is the reader's state that belongs to one capture
// group. The detail panes build it from the group's selected flow; keeping a
// copy per group lets both inspectors stay where their reader left them.
type captureInspectorState struct {
	inspect       inspectorState
	detailFor     int
	body, reqBody string
	bodyNotice    [2]string
	diff          *editor.DiffState
	diffBaseline  bool
	tab           int
	connOpen      bool
	bodyMode      [2]int
	bodyQuery     [2]string
	// The scroll states of this group's panes, in the app's own shape: they
	// are put back on the app while the group is drawn.
	headerScroll     any
	bodyText         [2]*editor.State
	bodyDisplayCache [2]bodyDisplayCache
	bodyPrettyFor    [2]string
	bodyReader       [2]ui.Element
	bodyFind         [2]bodyFindState
	jsonCrumbs       [2]jsonBreadcrumbs
	activeJSONPath   activeJSONPath
	responseCrumbs   jsonBreadcrumbs
	outline          outlineUI
	jsonScroll       any
	hexScroll        any
	base64Scroll     any
	bodyB64          [2]base64BodyCache
	rawText          [2]string
	rawEditor        [2]*editor.State
	jsonTrees        [2]jsonTreeResult
	jsonExpanded     [2]map[nodeID]bool
	jsonReader       [2]jsonReader
	protoFor         [2]string
	protoOK          [2]bool
	protoOwner       int
	protobuf         protoInspector
	structured       [2]structuredInspector
	htmlDoc          [2]*richtext.Document
	htmlFor          [2]string
	imageBmp         [2]*ui.Bitmap
	imageFor         [2]string
	imageErr         [2]string
	formattedCode    [2]*editor.State
	codeFor          [2]string
	markdownDoc      [2]*richtext.Document
	markdownFor      [2]string
	mergedText       [2]*editor.State
	mergedFor        [2]string
	live             *requestDocument
	liveFor          int
	inlineFlow       int
	autoSelect       bool
	autoSelecting    bool
	lastPicked       int
}

// restoreScroll puts a group's scroll states back on the app's fields. The
// snapshot keeps the app's own shape, whether that is a state or a pointer
// to one.
func restoreScroll[T any](dst *T, saved any) {
	if v, ok := saved.(T); ok {
		*dst = v
	}
}

func (s *captureInspectorState) take(a *app) {
	*s = captureInspectorState{
		inspect: a.inspect, detailFor: a.detailFor,
		body: a.body, reqBody: a.reqBody, bodyNotice: a.bodyNotice,
		diff: a.diff, diffBaseline: a.diffBaseline, tab: a.tab,
		connOpen: a.connOpen, bodyMode: a.bodyMode, bodyQuery: a.bodyQuery,
		headerScroll: a.headerScroll, bodyText: a.bodyText,
		bodyDisplayCache: a.bodyDisplayCache, bodyPrettyFor: a.bodyPrettyFor,
		bodyReader: a.bodyReader, bodyFind: a.bodyFind,
		jsonCrumbs: a.jsonCrumbs, activeJSONPath: a.activeJSONPath,
		responseCrumbs: a.responseCrumbs, outline: a.outline,
		jsonScroll: a.jsonScroll, hexScroll: a.hexScroll,
		base64Scroll: a.base64Scroll, bodyB64: a.bodyB64,
		rawText: a.rawText, rawEditor: a.rawEditor,
		jsonTrees: a.jsonTrees, jsonExpanded: a.jsonExpanded,
		jsonReader: a.jsonReader, protoFor: a.protoFor, protoOK: a.protoOK,
		protoOwner: a.protoOwner, protobuf: a.protobuf, structured: a.structured,
		htmlDoc: a.htmlDoc, htmlFor: a.htmlFor,
		imageBmp: a.imageBmp, imageFor: a.imageFor, imageErr: a.imageErr,
		formattedCode: a.formattedCode, codeFor: a.codeFor,
		markdownDoc: a.markdownDoc, markdownFor: a.markdownFor,
		mergedText: a.mergedText, mergedFor: a.mergedFor,
		live: a.live, liveFor: a.liveFor, inlineFlow: a.inlineFlow,
		autoSelect:    a.autoSelect,
		autoSelecting: a.autoSelecting, lastPicked: a.lastPicked,
	}
}

func (s captureInspectorState) put(a *app) {
	a.inspect, a.detailFor = s.inspect, s.detailFor
	a.body, a.reqBody, a.bodyNotice = s.body, s.reqBody, s.bodyNotice
	a.diff, a.diffBaseline, a.tab = s.diff, s.diffBaseline, s.tab
	a.connOpen, a.bodyMode, a.bodyQuery = s.connOpen, s.bodyMode, s.bodyQuery
	restoreScroll(&a.headerScroll, s.headerScroll)
	a.bodyText = s.bodyText
	a.bodyDisplayCache, a.bodyPrettyFor = s.bodyDisplayCache, s.bodyPrettyFor
	a.bodyReader, a.bodyFind = s.bodyReader, s.bodyFind
	a.jsonCrumbs, a.activeJSONPath = s.jsonCrumbs, s.activeJSONPath
	a.responseCrumbs, a.outline = s.responseCrumbs, s.outline
	restoreScroll(&a.jsonScroll, s.jsonScroll)
	restoreScroll(&a.hexScroll, s.hexScroll)
	restoreScroll(&a.base64Scroll, s.base64Scroll)
	a.bodyB64 = s.bodyB64
	a.rawText, a.rawEditor = s.rawText, s.rawEditor
	a.jsonTrees, a.jsonExpanded, a.jsonReader = s.jsonTrees, s.jsonExpanded, s.jsonReader
	// Another group's open nodes are a change the rows must show.
	a.jsonExpandRev[0]++
	a.jsonExpandRev[1]++
	a.protoFor, a.protoOK, a.protoOwner = s.protoFor, s.protoOK, s.protoOwner
	a.protobuf, a.structured = s.protobuf, s.structured
	a.htmlDoc, a.htmlFor = s.htmlDoc, s.htmlFor
	a.imageBmp, a.imageFor, a.imageErr = s.imageBmp, s.imageFor, s.imageErr
	a.formattedCode, a.codeFor = s.formattedCode, s.codeFor
	a.markdownDoc, a.markdownFor = s.markdownDoc, s.markdownFor
	a.mergedText, a.mergedFor = s.mergedText, s.mergedFor
	a.live, a.liveFor, a.inlineFlow = s.live, s.liveFor, s.inlineFlow
	a.autoSelect, a.autoSelecting, a.lastPicked = s.autoSelect, s.autoSelecting, s.lastPicked
}

// captureGroupFields is the rest of the app state each view owns: the rows
// the filters produced, the table's choice and the search field's draft. The
// app's own fields mirror one group at a time, so every existing table,
// toolbar and inspector widget can be reused unchanged.
func (v *captureViews) captureGroupFields(a *app, view *captureView) {
	if view == nil {
		return
	}
	capture := v.wrote
	picked, chosen, sort := view.picked, view.chosen, view.sort
	v.capture(a)
	if v.drawing {
		// The table writes choice and order into the view's own fields
		// after the build pass; keep those writes, not the app's mirror.
		view.picked, view.chosen, view.sort = picked, chosen, sort
	}
	view.queryProblem, view.searchProblem = a.queryProblem, a.searchProblem
	view.queryCaret, view.queryOpen = a.queryCaret, a.queryOpen
	view.search = a.search
	view.inspector, view.inspectorReq, view.inspectorResp = a.workbench.inspector, a.inspectorReqPane, a.inspectorRespPane
	view.editorReq, view.editorResp = a.editorReqPane, a.editorRespPane
	view.visible, view.activityRows = a.visible, a.activityRows
	// The group keeps the table's own choice set: the table draws from it,
	// so it is moved, never copied.
	if a.chosen != nil {
		view.chosen = a.chosen
	}
	if v.drawing {
		view.chosen = chosen
	}
	view.sortApplied = a.sortApplied
	view.detail.take(a)
	if view.captureConditions != capture {
		view.dirty = true
		v.persistWorkbench(a)
	}
}

// cloneSelection keeps one group's choice from changing another's when the
// table later edits the app's own selection set.
func cloneSelection(from *ui.Set[int]) *ui.Set[int] {
	to := ui.NewSet[int]()
	if from == nil {
		return to
	}
	for _, id := range from.PeekKeys() {
		to.Add(id)
	}
	return to
}

func (v *captureViews) bindGroupFields(a *app, view *captureView) {
	if view == nil {
		return
	}
	v.bind(a)
	a.queryProblem, a.searchProblem = view.queryProblem, view.searchProblem
	a.queryCaret, a.queryOpen = view.queryCaret, view.queryOpen
	// Group dividers bind directly to the view. Leave single-view sizes alone.
	a.search = view.search
	a.workbench.inspector, a.inspectorReqPane, a.inspectorRespPane = view.inspector, view.inspectorReq, view.inspectorResp
	a.editorReqPane, a.editorRespPane = view.editorReq, view.editorResp
	a.visible, a.activityRows = view.visible, view.activityRows
	if view.chosen != nil {
		a.chosen = view.chosen
	}
	a.picked, a.pickedID = view.picked, view.pickedID
	a.sort, a.sortApplied = view.sort, view.sortApplied
	view.detail.put(a)
}

// groupViews returns the views currently on screen, in group order. Without a
// split both slots point at the focused view.
func (v *captureViews) groupViews() []*captureView {
	if !v.split {
		view := v.activeView()
		if view == nil {
			return nil
		}
		return []*captureView{view}
	}
	first, second := v.viewByID(v.groups[0]), v.viewByID(v.groups[1])
	if first == nil {
		first, second = second, nil
	}
	if second == nil {
		return []*captureView{first}
	}
	return []*captureView{first, second}
}

// viewByID finds a saved view by its stable id: closing another view or
// renaming it never changes which one a group holds.
func (v *captureViews) viewByID(id int) *captureView {
	if id == 0 {
		return nil
	}
	for _, view := range v.views {
		if view.id == id {
			return view
		}
	}
	return nil
}

// focusedGroup returns 0 or 1, the slot whose fields the app mirrors.
func (v *captureViews) focusedGroup() int {
	if !v.split {
		return 0
	}
	return v.focus
}

// splitRight opens the second group with a copy of the focused view's
// conditions. The copy starts with its own rows, choice and inspector.
func (v *captureViews) splitRight(a *app) {
	if v.split {
		return
	}
	current := v.activeView()
	if current == nil {
		return
	}
	v.captureGroupFields(a, current)
	saved := current.savedFilter()
	view := v.addView(a, saved, current.body)
	view.name = current.name
	view.focus, view.fixedDepth = slices.Clone(current.focus), current.fixedDepth
	v.groups[0], v.groups[1] = current.id, view.id
	v.split, v.focus = true, 1
	v.active = len(v.views) - 1
	v.bindGroupFields(a, view)
	v.applyFilter(a)
	v.persistWorkbench(a)
}

// closeGroup removes the second group, keeping its view in the saved-view
// list. Closing a group is a layout command, not a delete of the view.
func (v *captureViews) closeGroup(a *app) {
	if !v.split {
		return
	}
	current := v.activeView()
	if current != nil {
		v.captureGroupFields(a, current)
	}
	// Closing the group leaves the first one, whichever of the two had the
	// keyboard: closing a group is not a request to switch to its neighbour.
	remaining := v.viewByID(v.groups[0])
	v.groups = [2]int{}
	v.split, v.focus = false, 0
	if remaining == nil {
		remaining = current
	}
	if remaining == nil && len(v.views) > 0 {
		remaining = v.views[0]
	}
	v.active = v.index(remaining)
	v.bindGroupFields(a, remaining)
	if remaining != nil && remaining.dirty {
		v.applyFilter(a)
	}
	v.persistWorkbench(a)
}

// focusCaptureGroup moves the app's mirrored state to another group. No rows
// are recomputed here: both groups keep their own result from the last filter
// pass, so switching focus is a bind.
func (v *captureViews) focusCaptureGroup(a *app, group int) {
	if group < 0 || group > 1 || !v.split || group == v.focus {
		return
	}
	current := v.activeView()
	if current != nil {
		v.captureGroupFields(a, current)
	}
	view := v.viewByID(v.groups[group])
	if view == nil {
		return
	}
	v.focus = group
	v.active = v.index(view)
	v.bindGroupFields(a, view)
	if view.dirty {
		v.applyFilter(a)
	}
	v.persistWorkbench(a)
}

// moveCaptureFocus transfers the keyboard as well as the model. A list
// click already moved the keyboard, so it only needs focusCaptureGroup.
func (a *app) moveCaptureFocus(group int) {
	searching := a.search.Focused()
	a.views.focusCaptureGroup(a, group)
	view := a.views.activeView()
	if searching || !view.list.Valid() || len(a.visible) == 0 {
		view.search.Focus()
	} else {
		view.list.Focus()
	}
}

func (a *app) focusCaptureView(view *captureView) {
	if a.views.split && a.views.activeView() != view {
		a.views.focusCaptureGroup(a, slices.Index(a.views.groups[:], view.id))
	}
}

// A button in the other pane can fire without first focusing its list.
func (a *app) groupAction(view *captureView, run func()) func() {
	return act(func() {
		a.focusCaptureView(view)
		run()
	})
}

func (v *captureViews) index(view *captureView) int {
	for i, candidate := range v.views {
		if candidate == view {
			return i
		}
	}
	return 0
}

// groupHeader draws the group's name, its focused state and its close action.
// Buttons name the group they act on, never a localized label.
// groupHeaderKey is which group has the focus, and whether the window is
// split: the two things the header row's face and actions follow.
type groupHeaderKey struct{ focused, split bool }

func (v *captureViews) groupHeader(t *ui.Theme, a *app, group int, view *captureView) {
	// The row's face and what it offers follow which group has the focus,
	// and whether the window is split at all.
	ui.DynamicOn(derive(func() groupHeaderKey {
		return groupHeaderKey{group == v.focusedGroup(), v.split}
	}).Get, func(key groupHeaderKey) {
		row := ui.Row().Style(style.Height(uikit.HeightControl), style.Gap(t.Space(uikit.SpaceS)), style.Padding(0, t.Space(uikit.SpaceM)),
			style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(style.Palette.Border))
		if key.focused {
			row.Style(style.Background(uikit.WashChosen))
		}
		row.Children(func() {
			uikit.Caption(locales.CaptureGroup(group + 1)).Style(style.FontWeight(500))
			uikit.Meta(derive(func() string { return v.label(v.index(view)) }).Get).Style(style.Grow(1), style.SingleLine(true))
			if !key.focused {
				uikit.LinkButton(locales.FocusCaptureGroup(group + 1)).OnClick(act(func() { v.focusCaptureGroup(a, group) }))
			}
			if key.focused && key.split {
				uikit.RowIconButton(locales.CloseCaptureGroup(), locales.CloseSecondCaptureView(), closeIcon).
					OnClick(act(func() { v.closeGroup(a) }))
			}
		})
	})
}

// restoreFocusedGroup puts the app's fields back on the focused group after a
// frame has built the other groups in turn.
func (v *captureViews) restoreFocusedGroup(a *app) {
	current := v.activeView()
	if current == nil {
		return
	}
	view := v.viewByID(v.groups[v.focusedGroup()])
	if view == nil {
		view = current
	}
	v.active = v.index(view)
	v.bindGroupFields(a, view)
}

func (v *captureViews) groupsInUse() []*captureView {
	seen := make(map[int]bool)
	var views []*captureView
	for _, view := range v.groupViews() {
		if view != nil && !seen[view.id] {
			seen[view.id] = true
			views = append(views, view)
		}
	}
	return views
}

// withView lends the app's mirrored fields to one group for the duration of
// run, then puts the focus group's fields back. This is how one table, toolbar
// and inspector implementation serves both groups.
func (v *captureViews) withView(a *app, view *captureView, run func()) {
	if view == nil {
		run()
		return
	}
	current := v.activeView()
	if current == view {
		run()
		return
	}
	v.captureGroupFields(a, current)
	v.active = v.index(view)
	v.bindGroupFields(a, view)
	run()
	v.captureGroupFields(a, view)
	v.active = v.index(current)
	v.bindGroupFields(a, current)
}

// rebuildOne refreshes one group's rows using its own conditions. It Borrows
// the app fields only for that pass and does not ask every group to refresh
// again, so a body-search answer cannot loop back into another search.
func (v *captureViews) rebuildOne(a *app, view *captureView) {
	if view == nil {
		return
	}
	v.refreshing = true
	defer func() { v.refreshing = false }()
	v.withView(a, view, func() { a.applyFilterRows(); v.narrowBorrowed(a) })
	view.dirty = false
}

// narrowBorrowed applies a body condition when the views being exercised are
// not the app's own (the isolated capture-views tests wire them that way).
// In the app, applyFilterRows already narrows the borrowed view.
func (v *captureViews) narrowBorrowed(a *app) {
	if v != &a.views {
		v.narrow(a)
		a.activityRows = append(a.activityRows[:0], a.visible...)
		a.restoreSelection()
	}
}

// refreshGroups rebuilds the groups that are not in the app's fields. A
// filter pass, new traffic or a body answer changes the shared stores all
// groups read, so each group's own rows are recomputed once, not per frame.
func (v *captureViews) refreshGroups(a *app) {
	if v.refreshing || len(v.views) == 0 {
		return
	}
	v.refreshing = true
	defer func() { v.refreshing = false }()
	focused := v.activeView()
	for _, view := range v.groupsInUse() {
		if view == focused {
			continue
		}
		v.withView(a, view, func() { a.applyFilterRows(); v.narrowBorrowed(a) })
		view.dirty = false
	}
}

// mergeArrivals offers new rows to every open group. A group keeps the rows
// its own filters already show and appends only the new ones that match.
func (v *captureViews) mergeArrivals(a *app, rows []int) {
	if v.refreshing || len(v.views) == 0 {
		return
	}
	v.refreshing = true
	defer func() { v.refreshing = false }()
	focused := v.activeView()
	for _, view := range v.groupsInUse() {
		if view == focused {
			continue
		}
		v.withView(a, view, func() { a.showArrivalRows(slices.Clone(rows)) })
	}
}

// workbenchGroups is the saved form of the open groups, in group order.
func (v *captureViews) workbenchGroups() []savedCaptureFilter {
	views := v.groupViews()
	list := make([]savedCaptureFilter, 0, len(views))
	for _, view := range views {
		if view != nil {
			list = append(list, view.savedFilter())
		}
	}
	return list
}

// persistWorkbench copies the open groups into the workbench state and saves
// it. persistSettings collapses repeated calls while a filter is being typed,
// so this is safe to call whenever a group's conditions change.
func (v *captureViews) persistWorkbench(a *app) {
	w := &a.workbench
	groups := v.workbenchGroups()
	if w.captureSplit == v.split && w.captureFocus == v.focus && slices.Equal(w.captureGroups, groups) {
		return
	}
	w.captureSplit, w.captureFocus, w.captureGroups = v.split, v.focus, groups
	a.persistSettings()
}

// restoreWorkbench rebuilds the saved groups on launch. Each saved filter is
// the conditions of one view, in group order; the second view is new to this
// session and holds the conditions the second group had.
func (v *captureViews) restoreWorkbench(a *app, state []savedCaptureFilter, focus int) {
	if len(state) == 0 {
		return
	}
	first := v.activeView()
	if first == nil {
		return
	}
	first.captureConditions = conditionsFromFilter(state[0], first.captureConditions.sort)
	first.body = state[0].Body
	v.groups[0] = first.id
	if len(state) > 1 {
		second := v.addView(a, state[1], state[1].Body)
		second.name = first.name
		v.groups[1] = second.id
		v.split = true
		v.focus = min(max(focus, 0), 1)
		v.active = v.index(second)
	}
	var chosen *captureView
	if v.split {
		chosen = v.viewByID(v.groups[v.focus])
	} else {
		chosen = first
	}
	if chosen == nil {
		chosen = first
	}
	v.active = v.index(chosen)
	v.bindGroupFields(a, chosen)
	v.applyFilter(a)
}

// conditionsFromFilter turns the workbench's saved conditions into a view's.
func conditionsFromFilter(f savedCaptureFilter, sort ui.SortOrder) captureConditions {
	mode := f.Mode
	if mode == "auto" {
		mode = ""
	} else if mode == "" && strings.ContainsAny(f.Query, "?@") && !isExpression(f.Query) {
		mode = legacySearch
	}
	return captureConditions{
		query: f.Query, mode: mode, filter: f.Filter, chip: f.Chip,
		status: f.Status, header: f.Header, triage: f.Triage,
		any: f.Any, sort: sort,
	}
}

// reconcileSelection follows a row choice MyGo made after the last build.
// The table writes into each group's own row index and selection; the stable
// id is still the group's old one until a frame reads it. Do this before a
// focus change can trigger a filter pass that maps the old id back to a row.
func (v *captureViews) reconcileSelection(a *app) {
	if !v.split {
		return
	}
	for group, id := range v.groups {
		view := v.viewByID(id)
		if view == nil || view.picked < 0 || view.picked >= len(view.visible) {
			continue
		}
		at := view.visible[view.picked]
		if at < 0 || at >= len(a.flows) {
			continue
		}
		selected := a.flows[at].id
		if selected == view.pickedID && (group != v.focusedGroup() || view.picked == a.picked) {
			continue
		}
		view.pickedID = selected
		if group == v.focusedGroup() {
			a.picked, a.pickedID = view.picked, selected
			if view.chosen != nil {
				a.chosen = view.chosen
			}
		}
	}
}

// captureTableRegion is the same bulk-action bar and table the single view
// draws. It reads the app's mirrored fields, which belong to the group being
// built at that moment.
func (a *app) captureTableRegion() {
	a.captureTableRegionFor(a.views.activeView())
}

// captureTableRegionFor draws one group's list. The view is handed in so a
// later width or focus tick rebuilds this group's table for this group, not
// for whichever group the app's mirrored fields happen to hold then.
func (a *app) captureTableRegionFor(view *captureView) {
	t := ui.Untrack(ui.Current().Theme)
	// One list draws from the app's own set, as its table does; only a
	// split group's list keeps its view's.
	chosen := a.chosen
	if a.views.split && view != nil && view.chosen != nil {
		chosen = view.chosen
	}
	region := ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0))
	region.Children(func() {
		// The bulk bar appears with the second chosen row and goes with it;
		// Compare needs exactly two.
		ui.Show(derive(func() bool { return chosen.Len() > 1 && (!a.views.split || a.views.activeView() == view) }), func() {
			ui.Row().Style(style.Height(uikit.HeightControl), style.Padding(0, t.Space(uikit.SpaceM)), style.Gap(t.Space(uikit.SpaceS)), style.Align(style.Center), style.Background(uikit.P.Muted)).Children(func() {
				uikit.Small(derive(func() string { return locales.SelectedCount(chosen.Len()) }).Get).Style(style.FontWeight(600), style.Grow(1))
				ui.Show(derive(func() bool { return chosen.Len() == 2 }), func() {
					uikit.CompactButton(selectionLabel(locales.Compare(), 2)).Disabled(derive(func() bool { return !pick(a.actions(), "compare.two").enabled }).Get).
						OnClick(act(func() { a.runAction("compare.two") }))
				})
				copyButton := uikit.CompactButton(derive(func() string { return selectionLabel(locales.Copy(), chosen.Len()) }).Get)
				uikit.PopoverMenuButton(copyButton, func(m *ui.Menu) {
					if !a.views.split || a.views.activeView() == view {
						actionMenu(m, a.captureCopyActions(a.selectedFlows()))
					}
				})
				uikit.MoreMenu(locales.CaptureSelectionActions(), func(m *ui.Menu) {
					if a.views.split && a.views.activeView() != view {
						return
					}
					actions := a.actions()
					rows := a.selectedFlows()
					actionMenu(m, selectionActions([]action{
						pick(actions, "flow.pin"), markSubmenu(actions),
						do("flow.save-chosen", locales.SaveRequestsEllipsis(len(rows)), func() { a.openCollectionSave(rows) }).in("save"),
						pick(actions, "capture.export-chosen").as(locales.ExportSelectedHar()).in("export"),
						pick(actions, "capture.export-chosen-csv").as(locales.ExportChosenCsv()).in("export"),
						pick(actions, "flow.replay-advanced").as(locales.ReplaySelected()).in("send"),
					}, len(rows)))
				})
				uikit.RowIconButton(locales.ClearSelection(), locales.ClearSelection(), closeIcon).OnClick(act(func() { chosen.Clear() }))
			})
		})
		a.tableFor(view, region.Size())
	})
}

func selectionLabel(label string, count int) string {
	base := strings.TrimSuffix(label, "…")
	return base + " (" + strconv.Itoa(count) + ")" + label[len(base):]
}

func selectionActions(actions []action, count int) []action {
	for i, x := range actions {
		if x.id != "flow.save-chosen" { // Save already names the number of requests.
			actions[i].label = selectionLabel(x.label, count)
		}
	}
	return actions
}

// MyGo collapses the measured pane. Measure the inspector while keeping
// the saved sizes and toolbar estimates in table percentages.
func inspectorPercent(table *float32) *ui.Signal[float32] {
	return following(func() float32 { return 100 - *table }, func(v float32) { *table = 100 - v })
}

// captureSplitView builds both groups in one pass. One group at a time owns
// the app's mirrored fields, so every toolbar, table and inspector widget is
// the same one the single view uses. Their widget ids carry the view id.
func (a *app) captureSplitView(available float32) {
	c := ui.Current()
	v := &a.views
	views := v.groupViews()
	if len(views) < 2 {
		v.restoreFocusedGroup(a)
		return
	}
	if a.workbench.captureGroupPercent == 0 {
		a.workbench.captureGroupPercent = 50
	}
	// Both groups are built in one pass. Keep the drawing flag up for that
	// whole pass: switching groups must not copy a stale app choice into the
	// group MyGo has just written a click into.
	v.drawing = true
	defer func() { v.drawing = false }()
	wide := splitFits(available)
	draw := func(group int, view *captureView) {
		v.useView(a, view)
		defer v.releaseView(a, view)
		key := "-" + strconv.Itoa(view.id)
		a.captureSearchKey, a.detailKeySuffix = key, key
		defer func() { a.captureSearchKey, a.detailKeySuffix = "", "" }()
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Children(func() {
			v.groupHeader(ui.Untrack(c.Theme), a, group, view)
			// The list owns the group's width, or its share while the
			// group's inspector sits beside it.
			percent := a.workbench.captureGroupPercent
			if group == 1 {
				percent = 100 - percent
			}
			groupWidth := (available - uikit.HairlineWidth) * percent / 100
			side := wide && groupWidth >= 800
			listWidth := groupWidth
			if side {
				share := view.sidePercent
				if share == 0 {
					share = 58
				}
				listWidth = groupWidth * share / 100
			}
			table := func() { a.captureTableRegionFor(view) }
			chrome := func(width float32) {
				a.captureToolbar(c.Theme(), width)
				a.guideBanner(c.Theme())
				a.certificateBanner(c.Theme())
			}
			empty := derive(func() bool { return len(view.visible) == 0 && !view.activity.active() }).Get
			switch {
			case a.inspectorDetached:
				chrome(groupWidth)
				table()
			case len(a.flows) == 0 && !a.activity.active():
				a.syncDetail()
				chrome(groupWidth)
				table()
			case side:
				// The toolbar belongs to the list: the group's inspector
				// header starts in the same row instead of under a band.
				if view.sidePercent == 0 {
					view.sidePercent = 58
				}
				list := func() { chrome(listWidth); table() }
				sp := a.panelSplit(inspectorPercent(&view.sidePercent), 42, list, a.detail, true)
				sp.Collapsed(empty)
				sp.Key("capture-group-side"+key).Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0))
			case !wide:
				// In a narrow window the group keeps the table readable and
				// its inspector collapses to the exchange it holds.
				chrome(groupWidth)
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0)).Children(func() {
					table()
					a.compactCaptureDetail(view)
				})
			default:
				chrome(groupWidth)
				if view.tablePercent == 0 {
					view.tablePercent = 44
				}
				percent, reset := &view.tablePercent, float32(44)
				if a.currentShowsProtobuf() {
					if view.protoPercent == 0 {
						view.protoPercent = 34
					}
					percent, reset = &view.protoPercent, 34
				}
				sp := uikit.SplitVerticalPercent(inspectorPercent(percent), table, a.detail)
				sp.OnDragChange = a.workbench.resizing.Set
				sp.Second().Collapsed(empty).Reset(100 - reset)
				sp.Key("capture-group-stack"+key).Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0))
			}
		})
	}
	groups := a.panelSplit(bindField(&a.workbench.captureGroupPercent), 50,
		func() { draw(0, views[0]) }, func() { draw(1, views[1]) }, false)
	groups.Key("capture-groups").Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0))
	v.restoreFocusedGroup(a)
}

// compactCaptureDetail names the flow a narrow group inspects. It is a status
// line, not a second inspector: the full panes come back with the room.
func (a *app) compactCaptureDetail(view *captureView) {
	c := ui.Current()
	ui.Row().Style(style.Height(uikit.HeightControl), style.Padding(0, ui.Untrack(c.Theme).Space(uikit.SpaceM)), style.Align(style.Center)).Children(func() {
		uikit.Meta(derive(func() string {
			if view.picked < 0 || view.picked >= len(view.visible) || view.visible[view.picked] >= len(a.flows) {
				return locales.NoRequestChosen()
			}
			f := &a.flows[view.visible[view.picked]]
			return locales.ReadExchange(f.id) + " · " + f.method + " " + f.host + f.path
		}).Get).Style(style.SingleLine(true))
	})
}

// useView and releaseView bracket the drawing of one group. They are the
// drawing counterpart of withView, which lends the fields for a row pass.
func (v *captureViews) useView(a *app, view *captureView) {
	current := v.activeView()
	if current == view {
		return
	}
	v.captureGroupFields(a, current)
	v.active = v.index(view)
	v.bindGroupFields(a, view)
}

func (v *captureViews) releaseView(a *app, view *captureView) {
	v.captureGroupFields(a, view)
	v.persistWorkbench(a)
}

// narrowWindow reports whether two columns would leave each group too little
// room for a list and its fields. The groups stack with a horizontal divider
// until there is room again, keeping both views on screen.
const splitMinWidth = 1080

func splitFits(width float32) bool { return width >= splitMinWidth }
