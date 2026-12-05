package app

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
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

func (a *app) diffWorkspaceView(c *ui.Context, t *ui.Theme) {
	s := &a.analysis
	flows := a.poolFlows()
	col := ui.Column(c).Fill().MinHeight(0).Focusable().Label(locales.Diff())
	col.Bind(&s.diffFocus)
	col.OnShortcut(0, ui.KeyEscape, func() { s.diffFocus.Focus(c) })
	col.OnShortcut(ui.Cmd, ui.KeyW, func() { a.closeTab(diffWorkspaceTabID(), false) })
	col.Children(func() {
		if len(flows) < 2 {
			a.diffWorkspaceEmpty(c, t, flows)
			return
		}
		ui.Column(c).Fill().MinHeight(0).Children(func() {
			ui.Column(c).Padding(0, t.Space(uikit.SpaceL)).Height(a.diffPoolTableHeight(c, len(flows))).Children(func() {
				a.diffPoolTable(c, t, flows)
			})
			a.diffWorkspace(c, t, flows)
		})
	})
}

// diffWorkspaceEmpty is the two numbered steps from the capture table to a
// comparison. The button is the shortcut for the rows already chosen.
func (a *app) diffWorkspaceEmpty(c *ui.Context, t *ui.Theme, flows []flow) {
	s := &a.analysis
	ui.Column(c).Fill().Center().Padding(t.Space(uikit.Space2XL)).Gap(t.Space(uikit.SpaceM)).Children(func() {
		ui.Icon(c, lucide.Diff()).Size(uikit.IconLarge, uikit.IconLarge).TextColor(t.TextMuted)
		uikit.Heading(c, locales.Diff())
		uikit.Body(c, locales.DiffEmptyStepOne())
		uikit.Body(c, locales.DiffEmptyStepTwo())
		selected := a.selectedFlows()
		if len(selected) > 0 {
			if uikit.PrimaryButton(c, locales.AddSelectedRows()).Clicked() {
				s.addToPool(selected)
				ts := a.poolFlows()
				if len(ts) >= 2 {
					s.ensurePoolSides(ts)
				}
			}
		}
		uikit.Hint(c, locales.DiffPoolCount(len(flows)))
		if len(flows) > 0 {
			if uikit.SecondaryButton(c, locales.ClearPool()).Clicked() {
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
		{Title: locales.Status(), Width: 62, Align: ui.End},
		{Title: locales.Duration(), Width: 76, Align: ui.End},
		{Title: locales.LeftShort(), Width: 20, Align: ui.Center},
		{Title: locales.RightShort(), Width: 20, Align: ui.Center},
	}
}

// diffPoolTable is the pool, with one button per side on every row. It is
// drawn here rather than as a ui.Table because the pane's 12-point inset and
// the table's cell padding would otherwise put #, Part and Left side on three
// different edges.
func (a *app) diffPoolTable(c *ui.Context, t *ui.Theme, flows []flow) {
	s := &a.analysis
	cols := diffPoolColumns()
	ui.Row(c).Height(t.Space(8)).FillWidth().AlignItems(ui.Center).Children(func() {
		for _, col := range cols {
			a.diffPoolCell(c, t, col, func() {
				uikit.Meta(c, col.Title).FontWeight(uikit.WeightMedium).SingleLine().TextColor(t.TextMuted)
			})
		}
	})
	ui.Divider(c)
	s.diffTable.Key = func(i int) any { return flows[i].id }
	ui.List(c, &s.diffTable, len(flows), func(i int) {
		f := flows[i]
		ui.Row(c).Height(uikit.HeightRow).FillWidth().AlignItems(ui.Center).Children(func() {
			for j, col := range cols {
				a.diffPoolCell(c, t, col, func() { a.diffPoolCellValue(c, t, f, j) })
			}
		})
	}).Grow(1).MinHeight(0)
}

// diffPoolCell places one cell on the row grid. A column without a width
// takes the room the others leave.
func (a *app) diffPoolCell(c *ui.Context, t *ui.Theme, col ui.TableColumn, build func()) {
	cell := ui.Row(c).AlignItems(ui.Center).Shrink(0)
	if col.Width == 0 {
		cell.Grow(1).Shrink(1).MinWidth(0)
	} else {
		cell.Width(col.Width)
	}
	switch col.Align {
	case ui.Center:
		cell.Justify(ui.Center)
	case ui.End:
		cell.Justify(ui.End)
	}
	cell.Children(build)
}

func (a *app) diffPoolCellValue(c *ui.Context, t *ui.Theme, f flow, col int) {
	switch col {
	case 0:
		uikit.DataMeta(c, strconv.Itoa(f.id)).TextColor(t.TextMuted)
	case 1:
		uikit.DataBody(c, f.method).SingleLine()
	case 2:
		uikit.Body(c, f.host).SingleLine()
	case 3:
		uikit.Body(c, f.path).SingleLine()
	case 4:
		status := locales.None()
		if f.status != 0 {
			status = strconv.Itoa(f.status)
		}
		uikit.DataMeta(c, status).SingleLine()
	case 5:
		uikit.DataMeta(c, locales.Millis(f.millis)).SingleLine()
	case 6:
		a.diffSideButton(c, f, true)
	case 7:
		a.diffSideButton(c, f, false)
	}
}

func (a *app) diffSideButton(c *ui.Context, f flow, left bool) {
	s := &a.analysis
	label, accessible := locales.RightShort(), locales.RightSide()
	on := s.poolRight == poolLabel(f)
	if left {
		label, accessible = locales.LeftShort(), locales.LeftSide()
		on = s.poolLeft == poolLabel(f)
	}
	b := uikit.FilterChip(c, label, on).Width(20)
	b.Label(accessible + " " + locales.CaptureNumber(f.id))
	uikit.Tip(c, b, accessible)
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
func (a *app) diffPoolTableHeight(c *ui.Context, rows int) float32 {
	_, height := c.Size()
	return min(float32(rows)*uikit.HeightRow+40, height*0.3)
}

// diffWorkspace is the full-width editor: the part controls above, the two
// sides' labels, and the same editor.DiffState the inspector uses.
func (a *app) diffWorkspace(c *ui.Context, t *ui.Theme, flows []flow) {
	s := &a.analysis
	if !s.diffReady {
		s.diffSide, s.diffSection, s.diffReady = 1, 1, true // Response body
	}
	_, li, ri := s.ensurePoolSides(flows)
	left, right := flows[li], flows[ri]
	ui.Column(c).Fill().MinHeight(0).Background(t.Background).Children(func() {
		ui.Row(c).Padding(t.Space(uikit.SpaceS), t.Space(uikit.SpaceL)).Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).Wrap().Children(func() {
			uikit.Label(c, locales.Part())
			ui.Segmented(c, &s.diffSide, locales.Request(), locales.Response()).Label(locales.Part())
			ui.Segmented(c, &s.diffSection, locales.Headers(), locales.Body(), locales.Both()).Label(locales.CompareContent())
			uikit.Label(c, locales.View())
			view := s.diffView
			if !s.diffViewManual && a.workspaceWidth(c) < diffWorkspaceSplitWidth {
				view = 1
			}
			layout := ui.Segmented(c, &view, locales.SideBySide(), locales.Unified()).Label(locales.View())
			if layout.Changed() || layout.Clicked() {
				s.diffView, s.diffViewManual = view, true
			}
			if uikit.SecondaryButton(c, locales.SwapSides()).Clicked() {
				s.poolLeft, s.poolRight = s.poolRight, s.poolLeft
				s.swapped = false
				s.diffTextKey = ""
				_, li, ri = s.ensurePoolSides(flows)
				left, right = flows[li], flows[ri]
			}
			if uikit.SecondaryButton(c, locales.ExportUnifiedDiff()).Clicked() {
				a.exportWorkspaceDiff(left, right)
			}
		})
		ui.Row(c).Padding(0, t.Space(uikit.SpaceL)).Gap(t.Space(uikit.SpaceL)).Children(func() {
			for i, f := range []flow{left, right} {
				side := locales.LeftSide()
				if i == 1 {
					side = locales.RightSide()
				}
				uikit.Tip(c, uikit.Caption(c, locales.AnalysisLine(side, fmt.Sprintf("#%d", f.id), f.method, f.path,
					strconv.Itoa(f.status), strconv.Itoa(f.millis))).FontFeatures("tnum").SingleLine().Grow(1), f.url)
			}
		})
		syncWorkspaceDiff(a, c, t, left, right)
		ui.Column(c).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)).Grow(1).MinHeight(0).FillWidth().Children(func() {
			editor.DiffView(c, s.diffText).Grow(1).MinHeight(0).FillWidth()
		})
	})
}

// syncWorkspaceDiff builds the editor state only when the pair, part or view
// changes, so scrolling and expanded separators survive incoming traffic.
func syncWorkspaceDiff(a *app, c *ui.Context, t *ui.Theme, left, right flow) {
	s := &a.analysis
	part := s.diffWorkspacePart()
	view := s.diffView
	if !s.diffViewManual && a.workspaceWidth(c) < diffWorkspaceSplitWidth {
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
