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

type diffWorkspaceInputs struct {
	flows                            []flow
	selected                         bool
	left, right, side, section, view int
}

func (a *app) workspaceDiffView() int {
	if !a.analysis.diffViewManual && a.workspaceWidth() < diffWorkspaceSplitWidth {
		return 1
	}
	return a.analysis.diffView
}

func (a *app) diffWorkspaceInputs() diffWorkspaceInputs {
	in := diffWorkspaceInputs{flows: a.poolFlows()}
	if len(in.flows) < 2 {
		in.selected = len(a.selectedFlows()) > 0
		return in
	}
	s := &a.analysis
	_, in.left, in.right = s.poolSides(in.flows)
	in.side, in.section, in.view = s.diffSide, s.diffSection, a.workspaceDiffView()
	if !s.diffReady {
		in.side, in.section = 1, 1
	}
	return in
}

// Compare content sources without opening spilled bodies on a tick.
type diffSource struct {
	url, headers, body, file, problem string
	size                              int
}

func (in diffWorkspaceInputs) source(f flow) diffSource {
	src := diffSource{url: f.url}
	if in.section != 1 {
		src.headers = f.reqHeaders
		if in.side == 1 {
			src.headers = f.resHeaders
		}
	}
	if in.section != 0 {
		src.body, src.file, src.problem, src.size = f.reqBody, f.reqFile, f.reqError, f.reqSize
		if in.side == 1 {
			src.body, src.file, src.problem, src.size = f.resBody, f.resFile, f.resError, f.resSize
		}
	}
	return src
}

func sameDiffWorkspaceInputs(x, y diffWorkspaceInputs) bool {
	if x.selected != y.selected || x.left != y.left || x.right != y.right ||
		x.side != y.side || x.section != y.section || x.view != y.view || len(x.flows) != len(y.flows) {
		return false
	}
	if len(x.flows) < 2 {
		return true
	}
	for i, f := range x.flows {
		g := y.flows[i]
		if f.id != g.id || f.method != g.method || f.host != g.host || f.path != g.path || f.status != g.status || f.millis != g.millis {
			return false
		}
		if (i == x.left || i == x.right) && x.source(f) != y.source(g) {
			return false
		}
	}
	return true
}

func (a *app) diffWorkspaceView(t *ui.Theme) {
	inputs := projection(a.diffWorkspaceInputs, sameDiffWorkspaceInputs)
	ui.Dynamic(func() {
		in := inputs.Get()
		flows := in.flows
		workspace := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0)).Focusable().Label(locales.Diff())
		workspace.Ref(&workspace)
		workspace.OnShortcut(0, ui.KeyEscape, func() { workspace.Focus() })
		workspace.OnShortcut(ui.Cmd, ui.KeyW, func() { a.closeTab(diffWorkspaceTabID(), false) })
		workspace.Children(func() {
			if len(flows) < 2 {
				a.diffWorkspaceEmpty(t, flows, in.selected)
				return
			}
			s := &a.analysis
			s.poolLeft, s.poolRight = poolLabel(flows[in.left]), poolLabel(flows[in.right])
			s.diffSide, s.diffSection, s.diffReady = in.side, in.section, true
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0)).Children(func() {
				ui.Column().Style(style.Padding(0, t.Space(uikit.SpaceL)), style.Height(a.diffPoolTableHeight(len(flows)))).Children(func() {
					a.diffPoolTable(t, flows)
				})
				a.diffWorkspace(t, flows[in.left], flows[in.right])
			})
		})
	})
}

// diffWorkspaceEmpty is the two numbered steps from the capture table to a
// comparison. The button is the shortcut for the rows already chosen.
func (a *app) diffWorkspaceEmpty(t *ui.Theme, flows []flow, selected bool) {
	s := &a.analysis
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(t.Space(uikit.Space2XL)), style.Gap(t.Space(uikit.SpaceM))).Children(func() {
		ui.Icon(lucide.Diff()).Style(style.Width(uikit.IconLarge), style.Height(uikit.IconLarge), style.TextColor(style.Palette.TextMuted))
		uikit.Heading(locales.Diff())
		uikit.Body(locales.DiffEmptyStepOne())
		uikit.Body(locales.DiffEmptyStepTwo())
		if selected {
			uikit.PrimaryButton(locales.AddSelectedRows()).OnClick(act(func() {
				s.addToPool(a.selectedFlows())
				ts := a.poolFlows()
				if len(ts) >= 2 {
					s.ensurePoolSides(ts)
				}
			}))
		}
		uikit.Hint(locales.DiffPoolCount(len(flows)))
		if len(flows) > 0 {
			uikit.SecondaryButton(locales.ClearPool()).OnClick(act(func() {
				s.pool, s.poolLeft, s.poolRight = nil, "", ""
				s.diffTextKey = ""
			}))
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
	cols := diffPoolColumns()
	ui.Row().Style(style.Height(t.Space(8)), style.Width(style.Fill), style.Align(style.Center)).Children(func() {
		for _, col := range cols {
			a.diffPoolCell(t, col, func() {
				uikit.Meta(col.Title).Style(style.FontWeight(style.Weight(uikit.WeightMedium)), style.SingleLine(true), style.TextColor(style.Palette.TextMuted))
			})
		}
	})
	ui.Divider()
	uikit.DataList(flows, func(f flow) int { return f.id }, func(f flow, r ui.ListRow) {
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
		cell.Style(style.Grow(1), style.Shrink(1), style.MinWidth(0))
	} else {
		cell.Style(style.Width(col.Width))
	}
	switch col.Align {
	case style.Center:
		cell.Style(style.Justify(style.Center))
	case style.End:
		cell.Style(style.Justify(style.End))
	}
	cell.Children(build)
}

func (a *app) diffPoolCellValue(t *ui.Theme, f flow, col int) {
	switch col {
	case 0:
		uikit.DataMeta(strconv.Itoa(f.id)).Style(style.TextColor(style.Palette.TextMuted))
	case 1:
		uikit.DataBody(f.method).Style(style.SingleLine(true))
	case 2:
		uikit.Body(f.host).Style(style.SingleLine(true))
	case 3:
		uikit.Body(f.path).Style(style.SingleLine(true))
	case 4:
		status := locales.None()
		if f.status != 0 {
			status = strconv.Itoa(f.status)
		}
		uikit.DataMeta(status).Style(style.SingleLine(true))
	case 5:
		uikit.DataMeta(locales.Millis(f.millis)).Style(style.SingleLine(true))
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
	b := uikit.FilterChip(label, on).Style(style.Width(20))
	b.Label(accessible + " " + locales.CaptureNumber(f.id))
	uikit.Tip(b, accessible)
	b.OnClick(act(func() {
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
	}))
}

// diffPoolTableHeight is the table's own height: as tall as its rows, up to
// 30 percent of the tab. A bigger pool scrolls under the header.
func (a *app) diffPoolTableHeight(rows int) func() float32 {
	height := ui.Current().Size()
	return func() float32 {
		return min(float32(rows)*uikit.HeightRow+40, height.Get().Height*0.3)
	}
}

// diffWorkspace is the full-width editor: the part controls above, the two
// sides' labels, and the same editor.DiffState the inspector uses.
func (a *app) diffWorkspace(t *ui.Theme, left, right flow) {
	s := &a.analysis
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0), style.Background(uikit.P.Background)).Children(func() {
		ui.Row().Style(style.Padding(t.Space(uikit.SpaceS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Wrap(true)).Children(func() {
			uikit.Label(locales.Part())
			side := ui.NewSignal(s.diffSide)
			ui.Watch(side.Get, func(v, _ int) {
				if v != s.diffSide {
					s.diffSide = v
					changed()
				}
			})
			ui.Segmented(side, locales.Request(), locales.Response()).Label(locales.Part())
			section := ui.NewSignal(s.diffSection)
			ui.Watch(section.Get, func(v, _ int) {
				if v != s.diffSection {
					s.diffSection = v
					changed()
				}
			})
			ui.Segmented(section, locales.Headers(), locales.Body(), locales.Both()).Label(locales.CompareContent())
			uikit.Label(locales.View())
			view := a.workspaceDiffView()
			layoutSignal := ui.NewSignal(view)
			ui.Watch(layoutSignal.Get, func(v, _ int) {
				if v != view {
					s.diffView, s.diffViewManual = v, true
					changed()
				}
			})
			ui.Segmented(layoutSignal, locales.SideBySide(), locales.Unified()).Label(locales.View())
			uikit.SecondaryButton(locales.SwapSides()).OnClick(act(func() {
				s.poolLeft, s.poolRight = s.poolRight, s.poolLeft
				s.swapped = false
				s.diffTextKey = ""
			}))
			uikit.SecondaryButton(locales.ExportUnifiedDiff()).OnClick(func() {
				a.exportWorkspaceDiff(left, right)
			})
		})
		ui.Row().Style(style.Padding(0, t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
			for i, f := range []flow{left, right} {
				side := locales.LeftSide()
				if i == 1 {
					side = locales.RightSide()
				}
				uikit.Tip(uikit.Caption(locales.AnalysisLine(side, fmt.Sprintf("#%d", f.id), f.method, f.path,
					strconv.Itoa(f.status), strconv.Itoa(f.millis))).Style(style.FontFeatures("tnum"), style.SingleLine(true), style.Grow(1)), f.url)
			}
		})
		syncWorkspaceDiff(a, t, left, right)
		ui.Column().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			editor.DiffView(s.diffText).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill))
		})
	})
}

// syncWorkspaceDiff builds the editor state only when the pair, part or view
// changes, so scrolling and expanded separators survive incoming traffic.
func syncWorkspaceDiff(a *app, t *ui.Theme, left, right flow) {
	s := &a.analysis
	part := s.diffWorkspacePart()
	view := a.workspaceDiffView()
	layout := editor.DiffSplit
	if view == 1 {
		layout = editor.DiffUnified
	}
	key := fmt.Sprintf("%d|%d|%s|%d", left.id, right.id, part, view)
	old, next := diffContent(left, part), diffContent(right, part)
	if s.diffText == nil || s.diffTextKey != key || s.diffText.Old.String() != old || s.diffText.New.String() != next {
		s.diffText = &editor.DiffState{
			Old:          editor.NewBuffer(old),
			New:          editor.NewBuffer(next),
			Layout:       layout,
			SplitPercent: a.diffSplit,
		}
		s.diffTextKey = key
	}
	s.diffText.Wrap = true
	s.diffText.Font = editor.Font{Family: uikit.FontMono, Size: uikit.TextBody}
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
	labels, li, ri := s.poolSides(flows)
	if len(labels) > 0 {
		s.poolLeft, s.poolRight = labels[li], labels[ri]
	}
	return labels, li, ri
}

func (s *captureAnalysis) poolSides(flows []flow) ([]string, int, int) {
	labels := make([]string, len(flows))
	for i, f := range flows {
		labels[i] = poolLabel(f)
	}
	if len(labels) == 0 {
		return labels, 0, 0
	}
	li := max(slices.Index(labels, s.poolLeft), 0)
	ri := slices.Index(labels, s.poolRight)
	if ri < 0 || ri == li {
		ri = 1
		if ri >= len(labels) || ri == li {
			ri = 0
		}
	}
	return labels, li, ri
}
