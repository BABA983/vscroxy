package app

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// diffWorkspaceSplitWidth is where the workspace stops guessing: a tab this
// wide has room for both sides, a narrower one reads better as one column.
const diffWorkspaceSplitWidth = 1000

// openDiffTabPair makes left and right the current comparison and opens the
// workspace. A pool that has no room for both starts again from the pair.
func (a *app) openDiffTabPair(left, right flow) {
	if left.id == 0 || right.id == 0 || left.id == right.id {
		return
	}
	s := &a.analysis
	missing := 0
	for _, id := range []int{left.id, right.id} {
		if !slices.Contains(s.pool, id) {
			missing++
		}
	}
	if len(s.pool)+missing > diffPoolLimit {
		s.pool = nil
	}
	for _, id := range []int{left.id, right.id} {
		if !slices.Contains(s.pool, id) {
			s.pool = append(s.pool, id)
		}
	}
	s.poolLeft, s.poolRight = poolLabel(left), poolLabel(right)
	s.swapped = false
	s.diffTextKey = ""
	a.openPageTab(pageDiff, tabOpen{})
}

// openDiffTabPool opens the workspace on the pool as the inspector left it.
func (a *app) openDiffTabPool() {
	s := &a.analysis
	flows := a.poolFlows()
	if len(flows) >= 2 {
		s.ensurePoolSides(flows)
		if s.swapped {
			s.poolLeft, s.poolRight = s.poolRight, s.poolLeft
			s.swapped = false
			s.diffTextKey = ""
		}
	}
	a.openPageTab(pageDiff, tabOpen{})
}

// diffWorkspaceTabID is the one Diff tab's identity.
func diffWorkspaceTabID() tabID { return tabID{kind: pageDiff, key: "diff"} }

func (a *app) diffWorkspaceView(t *ui.Theme) {
	s := &a.analysis
	flows := a.poolFlows()
	col := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0)).Focusable().Label(locales.Diff())
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	col.Bind(&s.diffFocus)
	col.OnShortcut(0, ui.KeyEscape, func() { s.diffFocus.Focus() })
	col.OnShortcut(ui.Cmd, ui.KeyW, func() { a.closeTab(diffWorkspaceTabID(), false) })
	col.Children(func() {
		if len(flows) < 2 {
			a.diffWorkspaceEmpty(t, flows)
			return
		}
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0)).Children(func() {
			// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Height(a.diffPoolTableHeight(len(flows))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(style.Padding(0, t.Space(uikit.SpaceL)), style.Height(a.diffPoolTableHeight(len(flows)))).Children(func() {
				a.diffPoolTable(t, flows)
			})
			a.diffWorkspace(t, flows)
		})
	})
}

// diffWorkspaceEmpty is the two numbered steps from the capture table to a
// comparison. The button is the shortcut for the rows already chosen.
func (a *app) diffWorkspaceEmpty(t *ui.Theme, flows []flow) {
	s := &a.analysis
	// TODO(mygo 1.0): .Padding(t.Space(uikit.Space2XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(t.Space(uikit.Space2XL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		// TODO(mygo 1.0): .TextColor(t.TextMuted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(lucide.Diff()).Size(uikit.IconLarge, uikit.IconLarge).Style(style.TextColor(t.TextMuted))
		uikit.Heading(locales.Diff())
		uikit.Body(locales.DiffEmptyStepOne())
		uikit.Body(locales.DiffEmptyStepTwo())
		selected := a.selectedFlows()
		if len(selected) > 0 {
			if uikit.PrimaryButton(locales.AddSelectedRows()).Clicked() {
				s.addToPool(selected)
				ts := a.poolFlows()
				if len(ts) >= 2 {
					s.ensurePoolSides(ts)
				}
			}
		}
		uikit.Hint(locales.DiffPoolCount(len(flows)))
		if len(flows) > 0 {
			if uikit.SecondaryButton(locales.ClearPool()).Clicked() {
				s.pool, s.poolLeft, s.poolRight = nil, "", ""
				s.diffTextKey = ""
			}
		}
	})
}

// diffPoolColumns are the pool's columns. The side columns hold a single
// 20-point button, so their centered content reaches the table's edge.
func diffPoolColumns() []ui.TableColumn {
	return []ui.TableColumn{
		{Title: locales.DiffNumber(), Width: 30},
		{Title: locales.Method(), Width: 76},
		{Title: locales.Host(), Width: 190},
		{Title: locales.Path()},
		{Title: locales.Status(), Width: 62, Align: style.End},
		{Title: locales.Duration(), Width: 76, Align: style.End},
		{Title: locales.LeftShort(), Width: 20, Align: style.Center},
		{Title: locales.RightShort(), Width: 20, Align: style.Center},
	}
}

// diffPoolTable is the pool, with one button per side on every row. It is
// drawn here rather than as a ui.Table because the pane's 12-point inset and
// the table's cell padding would otherwise put #, Part and Left side on three
// different edges.
func (a *app) diffPoolTable(t *ui.Theme, flows []flow) {
	s := &a.analysis
	cols := diffPoolColumns()
	// TODO(mygo 1.0): .Height(t.Space(8)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Height(t.Space(8)), style.Width(style.Fill), style.Align(style.Center)).Children(func() {
		for _, col := range cols {
			a.diffPoolCell(t, col, func() {
				uikit.Meta(col.Title).FontWeight(uikit.WeightMedium).SingleLine().TextColor(t.TextMuted)
			})
		}
	})
	ui.Divider()
	s.diffTable.Key = func(i int) any { return flows[i].id }
	// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
	ui.List(&s.diffTable, len(flows), func(i int) {
		f := flows[i]
		ui.Row().Style(style.Height(uikit.HeightRow), style.Width(style.Fill), style.Align(style.Center)).Children(func() {
			for j, col := range cols {
				a.diffPoolCell(t, col, func() { a.diffPoolCellValue(t, f, j) })
			}
		})
	}).Style(style.Grow(1), style.MinHeight(0))
}

// diffPoolCell places one cell on the row grid. A column without a width
// takes the room the others leave.
func (a *app) diffPoolCell(t *ui.Theme, col ui.TableColumn, build func()) {
	cell := ui.Row().Style(style.Align(style.Center), style.NoShrink(true))
	if col.Width == 0 {
		// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
		cell.Grow(1).Shrink(1).MinWidth(0)
	} else {
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		cell.Width(col.Width)
	}
	switch col.Align {
	case style.Center:
		// TODO(mygo 1.0): .Justify is an attribute now: put s.Justify(…) in the element's Style, given a signal or a function of the state
		cell.Justify(style.Center)
	case style.End:
		// TODO(mygo 1.0): .Justify is an attribute now: put s.Justify(…) in the element's Style, given a signal or a function of the state
		cell.Justify(style.End)
	}
	cell.Children(build)
}

func (a *app) diffPoolCellValue(t *ui.Theme, f flow, col int) {
	switch col {
	case 0:
		uikit.DataMeta(strconv.Itoa(f.id)).TextColor(t.TextMuted)
	case 1:
		uikit.DataBody(f.method).SingleLine()
	case 2:
		uikit.Body(f.host).SingleLine()
	case 3:
		uikit.Body(f.path).SingleLine()
	case 4:
		status := locales.None()
		if f.status != 0 {
			status = strconv.Itoa(f.status)
		}
		uikit.DataMeta(status).SingleLine()
	case 5:
		uikit.DataMeta(locales.Millis(f.millis)).SingleLine()
	case 6:
		a.diffSideButton(f, true)
	case 7:
		a.diffSideButton(f, false)
	}
}

func (a *app) diffSideButton(f flow, left bool) {
	s := &a.analysis
	label, accessible := locales.RightShort(), locales.RightSide()
	on := s.poolRight == poolLabel(f)
	if left {
		label, accessible = locales.LeftShort(), locales.LeftSide()
		on = s.poolLeft == poolLabel(f)
	}
	b := uikit.FilterChip(label, on).Width(20)
	b.Label(accessible + " " + locales.CaptureNumber(f.id))
	uikit.Tip(b, accessible)
	if b.Clicked() {
		if s.poolRight == poolLabel(f) && !left {
			return
		}
		if left {
			if s.poolRight == poolLabel(f) {
				s.poolRight = s.poolLeft
			}
			s.poolLeft = poolLabel(f)
		} else {
			if s.poolLeft == poolLabel(f) {
				s.poolLeft = s.poolRight
			}
			s.poolRight = poolLabel(f)
		}
		s.swapped = false
		s.diffTextKey = ""
	}
}

// diffPoolTableHeight is the table's own height: as tall as its rows, up to
// 30 percent of the tab. A bigger pool scrolls under the header.
func (a *app) diffPoolTableHeight(rows int) float32 {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	return min(float32(rows)*uikit.HeightRow+40, height*0.3)
}

// diffWorkspace is the full-width editor: the part controls above, the two
// sides' labels, and the same editor.DiffState the inspector uses.
func (a *app) diffWorkspace(t *ui.Theme, flows []flow) {
	s := &a.analysis
	if !s.diffReady {
		s.diffSide, s.diffSection, s.diffReady = 1, 1, true // Response body
	}
	_, li, ri := s.ensurePoolSides(flows)
	left, right := flows[li], flows[ri]
	// TODO(mygo 1.0): .Background(t.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0), style.Background(t.Background)).Children(func() {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Padding(t.Space(uikit.SpaceS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Wrap(true)).Children(func() {
			uikit.Label(locales.Part())
			// TODO(mygo 1.0): ui.Segmented takes a signal in 1.0, not a pointer: keep s.diffSide in a *ui.Signal and pass it
			ui.Segmented(&s.diffSide, locales.Request(), locales.Response()).Label(locales.Part())
			// TODO(mygo 1.0): ui.Segmented takes a signal in 1.0, not a pointer: keep s.diffSection in a *ui.Signal and pass it
			ui.Segmented(&s.diffSection, locales.Headers(), locales.Body(), locales.Both()).Label(locales.CompareContent())
			uikit.Label(locales.View())
			view := s.diffView
			if !s.diffViewManual && a.workspaceWidth() < diffWorkspaceSplitWidth {
				view = 1
			}
			// TODO(mygo 1.0): ui.Segmented takes a signal in 1.0, not a pointer: keep view in a *ui.Signal and pass it
			layout := ui.Segmented(&view, locales.SideBySide(), locales.Unified()).Label(locales.View())
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			if layout.Changed() || layout.Clicked() {
				s.diffView, s.diffViewManual = view, true
			}
			if uikit.SecondaryButton(locales.SwapSides()).Clicked() {
				s.poolLeft, s.poolRight = s.poolRight, s.poolLeft
				s.swapped = false
				s.diffTextKey = ""
				_, li, ri = s.ensurePoolSides(flows)
				left, right = flows[li], flows[ri]
			}
			if uikit.SecondaryButton(locales.ExportUnifiedDiff()).Clicked() {
				a.exportWorkspaceDiff(left, right)
			}
		})
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
			for i, f := range []flow{left, right} {
				side := locales.LeftSide()
				if i == 1 {
					side = locales.RightSide()
				}
				uikit.Tip(uikit.Caption(locales.AnalysisLine(side, fmt.Sprintf("#%d", f.id), f.method, f.path,
					strconv.Itoa(f.status), strconv.Itoa(f.millis))).FontFeatures("tnum").SingleLine().Grow(1), f.url)
			}
		})
		syncWorkspaceDiff(a, t, left, right)
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			editor.DiffView(s.diffText).Grow(1).MinHeight(0).FillWidth()
		})
	})
}

// syncWorkspaceDiff builds the editor state only when the pair, part or view
// changes, so scrolling and expanded separators survive incoming traffic.
func syncWorkspaceDiff(a *app, t *ui.Theme, left, right flow) {
	s := &a.analysis
	part := s.diffWorkspacePart()
	view := s.diffView
	if !s.diffViewManual && a.workspaceWidth() < diffWorkspaceSplitWidth {
		view = 1
	}
	layout := editor.DiffSplit
	if view == 1 {
		layout = editor.DiffUnified
	}
	key := fmt.Sprintf("%d|%d|%s|%d", left.id, right.id, part, view)
	if s.diffText == nil || s.diffTextKey != key {
		s.diffText = &editor.DiffState{
			Old:          editor.NewBuffer(diffContent(left, part)),
			New:          editor.NewBuffer(diffContent(right, part)),
			Layout:       layout,
			SplitPercent: a.diffSplit,
		}
		s.diffTextKey = key
	}
	s.diffText.Wrap = true
	s.diffText.Font = ui.Font{Family: uikit.FontMono, Size: uikit.TextBody}
	s.diffText.Theme = uikit.EditorThemeFor(t, false)
	a.diffSplit = s.diffText.SplitPercent
}

// diffWorkspacePart maps the two controls onto the named part diffContent
// reads. The default zero pair is initialized to Response body.
func (s *captureAnalysis) diffWorkspacePart() string {
	side := "Response"
	if s.diffSide == 0 {
		side = "Request"
	}
	switch s.diffSection {
	case 0:
		return side + " headers"
	case 2:
		return side + " both"
	default:
		return side + " body"
	}
}

func (a *app) exportWorkspaceDiff(left, right flow) {
	part := a.analysis.diffWorkspacePart()
	a.exportDiff(left, right, part, diffContent(left, part), diffContent(right, part))
}

// ensurePoolSides keeps the inspector's and the workspace's side labels
// pointing at captures the pool still holds. Two sides are the pool's first
// two rows until the reader chooses otherwise.
func (s *captureAnalysis) ensurePoolSides(flows []flow) ([]string, int, int) {
	labels := make([]string, len(flows))
	for i, f := range flows {
		labels[i] = poolLabel(f)
	}
	if len(labels) == 0 {
		return labels, 0, 0
	}
	li := slices.Index(labels, s.poolLeft)
	if li < 0 {
		li = 0
		s.poolLeft = labels[li]
	}
	ri := slices.Index(labels, s.poolRight)
	if ri < 0 || ri == li {
		ri = 1
		if ri >= len(labels) || ri == li {
			ri = 0
		}
		s.poolRight = labels[ri]
	}
	return labels, li, ri
}
