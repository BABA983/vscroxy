package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// content is the compared part of a capture, in the part names the selector
// uses.
func (s *captureAnalysis) content(f flow) string {
	return diffContent(f, s.part)
}

// diffContent reads one named part of a capture. The Diff workspace adds the
// combined "both" parts; the inspector keeps the four single parts.
func diffContent(f flow, part string) string {
	switch part {
	case "Request body":
		return f.body(false)
	case "Request headers":
		return f.reqHeaders
	case "Response headers":
		return f.resHeaders
	case "Request both":
		return combinedPart(f.reqHeaders, f.body(false))
	case "Response both":
		return combinedPart(f.resHeaders, f.body(true))
	default:
		return f.body(true)
	}
}

// combinedPart joins headers and body under one blank line, the way HTTP
// writes them on the wire.
func combinedPart(headers, body string) string {
	headers = strings.TrimRight(headers, "\n")
	if headers == "" {
		return body
	}
	if body == "" {
		return headers
	}
	return headers + "\n\n" + body
}

// captureAnalysis keeps the reader's comparison and scroll position while
// unrelated traffic arrives. The pair is identified by capture IDs, not rows.
type captureAnalysis struct {
	tab       int
	part      string
	swapped   bool
	pair      [2]int
	diffPart  string
	diff      *editor.DiffState
	pool      []int
	poolLeft  string
	poolRight string

	// The Diff workspace's own controls and editor. They share the pool with
	// the inspector but keep their own part, sides and scroll position.
	diffReady      bool
	diffSide       int // 0 Request, 1 Response
	diffSection    int // 0 Headers, 1 Body, 2 Both
	diffView       int // 0 Side by side, 1 Unified
	diffViewManual bool
	diffText       *editor.DiffState
	diffTextKey    string
}

func (a *app) inspectCapture(id int) {
	if !slices.ContainsFunc(a.flows, func(f flow) bool { return f.id == id }) {
		a.warn(locales.CaptureIsNoLongerIn())
		return
	}
	// Reveal a hidden relationship in a separate view, never by erasing the
	// reader's existing search, filters and list position.
	if !slices.ContainsFunc(a.visible, func(i int) bool { return a.flows[i].id == id }) {
		a.views.capture(a)
		a.views.newView(a)
		a.views.activeView().preset = locales.CaptureNumber(id)
		a.inform(locales.OpenedLinkedCaptureInA())
	}
	// Inspecting a member must not collapse the overview's comparison set.
	if a.page != pageOverview || a.overviewScope != overviewChosen || !a.chosen.Has(id) {
		a.chosen.Clear()
		a.chosen.Add(id)
	}
	a.pickedID = id
	a.openPageTab(pageLive, tabOpen{})
	a.restoreSelection()
	if view := a.views.activeView(); view != nil && a.picked >= 0 && a.picked < len(a.visible) {
		view.traffic.expand(&a.flows[a.visible[a.picked]])
	}
	if view := a.views.activeView(); view != nil && view.list.Valid() {
		// Keep the list in sight; the chosen row is the one the table shows
		// as picked.
		view.list.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
}

func (a *app) replayLinks(f flow) {
	replays := a.tally.replays[f.id]
	if f.replayOf == 0 && len(replays) == 0 {
		return
	}
	_, present := a.tally.known[f.replayOf]
	ui.Row().Style(style.Padding(uikit.SpaceXS, uikit.SpaceL), style.Gap(uikit.SpaceM), style.Align(style.Center), style.Wrap(true)).Children(func() {
		if f.replayOf != 0 {
			uikit.Tip(uikit.SecondaryButton(locales.ReplayOf(f.replayOf), openIcon).Disabled(!present),
				locales.InspectSourceCaptureUnavailableIf()).OnClick(act(func() { a.inspectCapture(f.replayOf) }))
			uikit.SecondaryButton(locales.CompareWithSource(), compareIcon).Disabled(!present).OnClick(act(func() {
				a.inspectCapture(f.replayOf)
				a.chosen.Add(f.id)
				a.analysis = captureAnalysis{tab: 1}
			}))
		}
		if len(replays) > 0 {
			uikit.MenuSelect(derive(func() string { return locales.ReplaysCount(len(a.tally.replays[f.id])) }).Get, func(m *ui.Menu) {
				for _, replay := range a.tally.replays[f.id] {
					m.Item(fmt.Sprintf("#%d · %s · %d · %d ms", replay.id, replay.path, replay.status, replay.millis)).
						OnClick(act(func() { a.inspectCapture(replay.id) }))
				}
			})
		}
	})
}

func (a *app) analysisDetail(selected []flow) {
	s := &a.analysis
	tab := bindField(&s.tab)
	// Choosing Compare needs exactly two rows, and the Diff pool needs two
	// to open: a tab that cannot show what it names goes back.
	first := true
	ui.Watch(tab.Get, func(v, prev int) {
		if first {
			first = false
			return
		}
		switch {
		case v == 1 && len(selected) != 2:
			tab.Set(prev)
			a.inform(locales.ChooseExactlyTwoRowsWith())
		case v == 2 && len(selected) >= 2:
			s.openPool(selected)
			changed()
		}
	})
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background)).Children(func() {
		header := ui.Row().Style(style.Padding(uikit.SpaceXS, uikit.SpaceL), style.Gap(uikit.SpaceXS), style.MinHeight(uikit.HeightControl), style.Align(style.Center), style.Wrap(true))
		size := a.workbench.layoutSize(header.Size())
		header.Children(func() {
			// The selection bar already shows the count. Keep the tabs and
			// Inspect together before repeating it in the inspector.
			ui.Show(func() bool { return size.Get().Width >= uikit.Scaled(520) }, func() {
				uikit.Body(locales.RequestsSelected(len(selected))).Style(style.FontFeatures("tnum"), style.FontWeight(500), style.NoWrap(true), style.Grow(1))
			})
			uikit.Tabs(tab, "", locales.Summary(), locales.CompareTwo(), locales.DiffPool())
			uikit.SecondaryButton(locales.InspectFocused(), eyeIcon).Disabled(len(selected) == 0).OnClick(act(func() {
				if f, ok := a.current(); ok {
					a.inspectCapture(f.id)
				}
			}))
		})
		ui.Divider()
		// Each tab is its own page; the chosen one is made as the tab
		// changes, and the rows it reads are the selection it was made for.
		ui.DynamicOn(observeField(&s.tab).Get, func(tab int) {
			switch tab {
			case 1:
				if len(selected) != 2 {
					uikit.EmptyState(locales.CompareTwo(), locales.ChooseExactlyTwoRowsWith(), nil)
					return
				}
				a.compareCaptures(selected[0], selected[1])
			case 2:
				a.diffPool(selected)
			default:
				a.analysisSummary(selected)
			}
		})
	})
}

// analysisSummary is the Summary tab's numbers over the chosen rows.
func (a *app) analysisSummary(selected []flow) {
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(uikit.SpaceL), style.Gap(uikit.SpaceL)).Children(func() {
		var bytes, duration int64
		errors, incomplete := 0, 0
		times := make([]int, 0, len(selected))
		for _, f := range selected {
			bytes += int64(f.bytes)
			duration += int64(f.millis)
			times = append(times, f.millis)
			if f.status >= 400 || f.conn.error != "" || f.reqError != "" || f.resError != "" {
				errors++
			}
			if f.reqError != "" || f.resError != "" {
				incomplete++
			}
		}
		slices.Sort(times)
		ui.Row().Style(style.Gap(uikit.SpaceXL), style.Wrap(true)).Children(func() {
			uikit.Body(locales.ResponseBytes(int(bytes))).Style(style.FontFeatures("tnum"), style.FontWeight(500))
			uikit.Body(locales.ErrorsCount(errors)).Style(style.FontFeatures("tnum"), style.TextColor(style.Palette.Danger))
			uikit.Hint(locales.IncompleteBodies(incomplete)).Style(style.FontFeatures("tnum"))
		})
		uikit.Body(locales.AverageTiming(fmt.Sprintf("%.1f", float64(duration)/float64(len(selected))), times[(len(times)-1)/2], times[len(times)-1])).Style(style.FontFeatures("tnum"))
		ui.Divider()
		uikit.Body(locales.SlowestRequests()).Style(style.FontWeight(500))
		slowest := slices.Clone(selected)
		slices.SortStableFunc(slowest, func(a, b flow) int { return cmp.Compare(b.millis, a.millis) })
		for _, f := range slowest[:min(5, len(slowest))] {
			ui.Row().Style(style.Gap(uikit.SpaceM), style.MinHeight(uikit.HeightRow), style.Align(style.Center)).Children(func() {
				uikit.SecondaryButton(locales.InspectNumbered(f.id), eyeIcon).OnClick(act(func() { a.inspectCapture(f.id) }))
				uikit.Tip(uikit.Body(f.method+" "+f.host+f.path).Style(style.SingleLine(true), style.Grow(1)), f.url)
				uikit.Caption(locales.Millis(f.millis)).Style(style.FontFeatures("tnum"), style.FontWeight(500), style.Width(65))
			})
		}
		// The numbers come first; how they were recorded is one line,
		// with the full method in its tip.
		note := locales.RecordedPerCaptureDurationsNot()
		uikit.Tip(uikit.Meta(note).Style(style.SingleLine(true)), note)
	})
}

func (a *app) compareCaptures(left, right flow) {
	a.compareCapturesWith(left, right, func() {
		a.openDiffTabPair(left, right)
	})
}

// compareCapturesWith draws the inspector's compact comparison. open is nil
// when the view already has its own Open in Diff button, as the pool does.
func (a *app) compareCapturesWith(left, right flow, open func()) {
	s := &a.analysis
	if s.pair != [2]int{left.id, right.id} && s.pair != [2]int{right.id, left.id} {
		s.part = comparisonSections[firstDifference(left, right)]
	}
	s.compare(left, right, [2]string{fmt.Sprintf("#%d", left.id), fmt.Sprintf("#%d", right.id)}, &a.diffSplit, open, func() {
		a.exportCaptureDiff(left, right)
	})
}

var comparisonSections = []string{"Response body", "Response headers", "Request body", "Request headers"}

// compare fills a pane with a comparison, which scrolls in a short one.
func (s *captureAnalysis) compare(left, right flow, labels [2]string, split *float32, open, export func()) {
	uikit.FillScroll(ui.ScrollView(), 0, func() { s.compareRows(left, right, labels, split, open, export) })
}

// compareRows is the content of a comparison, for a uikit.FillScroll that holds
// more than it. Each reader owns its diff buffers and position, including
// request documents.
func (s *captureAnalysis) compareRows(left, right flow, labels [2]string, split *float32, open, export func()) {
	if s.part == "" {
		s.part = "Response body"
	}
	// The part, the sides and the layout decide what the diff holds: another
	// of either makes the toolbar and the view anew.
	type compareKey struct {
		left, right int
		part        string
		swapped     bool
		layout      editor.DiffLayout
	}
	layoutNow := func() editor.DiffLayout {
		if s.diff != nil {
			return s.diff.Layout
		}
		return editor.DiffSplit
	}
	key := func() compareKey {
		l, r := left, right
		if s.swapped {
			l, r = r, l
		}
		return compareKey{l.id, r.id, s.part, s.swapped, layoutNow()}
	}
	// The toolbar stands outside, so its controls keep the focus.
	bar := ui.Row().Style(style.Padding(uikit.SpaceXS, uikit.SpaceL), style.Gap(uikit.SpaceXS), style.Align(style.Center), style.Wrap(true))
	size := bar.Size()
	compact := func() bool { return size.Get().Width < uikit.Scaled(580) }
	bar.Children(func() {
		uikit.SelectLabels(bindField(&s.part), comparisonSections, optionLabel).
			Label(locales.CompareContent()).Style(style.Width(uikit.WidthField), style.Height(uikit.HeightControl), style.Radius(uikit.RadiusControl))
		if open != nil {
			paneAction(compact, locales.OpenInDiff(), openIcon, open)
		}
		swapSidesButton().OnClick(act(func() { s.swapped = !s.swapped }))
		diffLayoutSwitch(&s.diff)
		if export != nil {
			paneAction(compact, locales.ExportUnifiedDiff(), exportIcon, export)
		}
	})
	ui.DynamicOn(derive(key).Get, func(key compareKey) {
		left, right := left, right
		labs := labels
		if key.swapped {
			left, right = right, left
			labs[0], labs[1] = labs[1], labs[0]
		}
		oldText, newText := diffContent(left, s.part), diffContent(right, s.part)
		s.diff = &editor.DiffState{Old: editor.NewBuffer(oldText), New: editor.NewBuffer(newText),
			Layout: key.layout, SplitPercent: *split, Wrap: true}
		s.pair, s.diffPart = [2]int{key.left, key.right}, s.part
		ui.Row().Style(style.Padding(uikit.SpaceXS, uikit.SpaceL), style.Gap(uikit.SpaceL)).Children(func() {
			sides := [2]flow{left, right}
			for i, f := range sides {
				label := locales.CompareLeft()
				if i == 1 {
					label = locales.CompareRight()
				}
				path := compareAddress(f.path, sides[1-i].path)
				uikit.Tip(uikit.Caption(locales.AnalysisLine(label, labs[i], f.method, path, fmt.Sprint(f.status), fmt.Sprint(f.millis))).
					Style(style.FontFeatures("tnum"), style.SingleLine(true), style.Grow(1), style.Basis(0), style.MinWidth(0)), f.url)
			}
		})
		if oldText == newText {
			uikit.BodyStrong(locales.CompareIdentical()).Style(style.Padding(uikit.SpaceXS, uikit.SpaceL))
		} else {
			uikit.Meta(locales.ReadOnlyComparisonBodiesLimited()).Style(style.Padding(uikit.SpaceXS, uikit.SpaceL))
		}
		s.diff.Font = editor.Font{Family: uikit.FontMono, Size: uikit.TextBody}
		s.diff.Theme = uikit.EditorThemeFor(false)
		uikit.DiffView(s.diff).Style(uikit.FillHeight(fillTextHeight), style.Width(style.Fill))
		*split = s.diff.SplitPercent
	})
}

func paneAction(compact func() bool, label string, icon *ui.SVG, run func()) {
	ui.Show(compact, func() {
		uikit.IconButton(label, label, icon).OnClick(act(run))
	}, func() {
		uikit.SecondaryButton(label, icon).OnClick(act(run))
	})
}

func swapSidesButton() ui.Element {
	return uikit.IconButton(locales.SwapSides(), locales.SwapSides(), lucide.ArrowLeftRight())
}

// diffLayoutSwitch chooses how the comparison in diff is laid out.
func diffLayoutSwitch(diff **editor.DiffState) {
	layout := following(func() int {
		if *diff == nil {
			return int(editor.DiffSplit)
		}
		return int((*diff).Layout)
	}, func(layout int) {
		if *diff != nil {
			(*diff).Layout = editor.DiffLayout(layout)
		}
	})
	uikit.Segmented(layout, locales.Split(), locales.Unified()).Label(locales.View())
}
