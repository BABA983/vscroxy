package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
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
	diffTable      ui.ListState
	diffText       *editor.DiffState
	diffTextKey    string
	diffFocus      ui.Handle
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
	a.chosen.Clear()
	a.chosen.Add(id)
	a.pickedID = id
	a.openPageTab(pageLive, tabOpen{})
	a.restoreSelection()
	if view := a.views.activeView(); view != nil {
		// Show the row without centering it: a centered offset can leave a
		// sliver of the row above cut by the header.
		view.list.ScrollIntoView(a.picked)
	}
}

func (a *app) replayLinks(c *ui.Context, f flow) {
	replays := a.tally.replays[f.id]
	if f.replayOf == 0 && len(replays) == 0 {
		return
	}
	t := c.Theme()
	ui.Row(c).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)).Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).Wrap().Children(func() {
		if f.replayOf != 0 {
			_, present := a.tally.known[f.replayOf]
			if uikit.Tip(c, uikit.SecondaryButton(c, locales.ReplayOf(f.replayOf)).Disabled(!present),
				locales.InspectSourceCaptureUnavailableIf()).Clicked() {
				a.inspectCapture(f.replayOf)
			}
			if uikit.SecondaryButton(c, locales.CompareWithSource()).Disabled(!present).Clicked() {
				a.inspectCapture(f.replayOf)
				a.chosen.Add(f.id)
				a.analysis = captureAnalysis{tab: 1}
			}
		}
		if len(replays) > 0 {
			uikit.MenuSelect(c, locales.ReplaysCount(len(replays)), func(m *ui.Menu) {
				for _, replay := range replays {
					if m.Item(fmt.Sprintf("#%d · %s · %d · %d ms", replay.id, replay.path, replay.status, replay.millis)).Chosen() {
						a.inspectCapture(replay.id)
					}
				}
			})
		}
	})
}

func (a *app) analysisDetail(c *ui.Context, selected []flow) {
	t := c.Theme()
	s := &a.analysis
	ui.Column(c).Fill().Background(t.Background).Children(func() {
		ui.Row(c).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)).Gap(t.Space(uikit.SpaceM)).MinHeight(uikit.HeightControl).AlignItems(ui.Center).Wrap().Children(func() {
			uikit.Body(c, locales.RequestsSelected(len(selected))).FontFeatures("tnum").FontWeight(500).NoWrap().Grow(1)
			before := s.tab
			if uikit.Tabs(c, &s.tab, "", locales.Summary(), locales.CompareTwo(), locales.DiffPool()).Changed() {
				switch {
				case s.tab == 1 && len(selected) != 2:
					s.tab = before
					a.inform(locales.ChooseExactlyTwoRowsWith())
				case s.tab == 2 && len(selected) >= 2:
					s.openPool(selected)
				}
			}
			if uikit.PrimaryButton(c, locales.InspectFocused()).Disabled(len(selected) == 0).Clicked() {
				if f, ok := a.current(); ok {
					a.inspectCapture(f.id)
				}
			}
		})
		ui.Divider(c)
		if s.tab == 1 {
			if len(selected) != 2 {
				uikit.EmptyState(c, locales.CompareTwo(), locales.ChooseExactlyTwoRowsWith(), nil)
				return
			}
			a.compareCaptures(c, selected[0], selected[1])
			return
		}
		if s.tab == 2 {
			a.diffPool(c, selected)
			return
		}
		ui.Scroll(c).Grow(1).MinHeight(0).Padding(t.Space(uikit.SpaceL)).Gap(t.Space(uikit.SpaceL)).Children(func() {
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
			ui.Row(c).Gap(t.Space(uikit.SpaceXL)).Wrap().Children(func() {
				uikit.Body(c, locales.ResponseBytes(int(bytes))).FontFeatures("tnum").FontWeight(500)
				uikit.Body(c, locales.ErrorsCount(errors)).FontFeatures("tnum").TextColor(t.Danger)
				uikit.Hint(c, locales.IncompleteBodies(incomplete)).FontFeatures("tnum")
			})
			uikit.Body(c, locales.AverageTiming(fmt.Sprintf("%.1f", float64(duration)/float64(len(selected))), times[(len(times)-1)/2], times[len(times)-1])).FontFeatures("tnum")
			ui.Divider(c)
			uikit.Body(c, locales.SlowestRequests()).FontWeight(500)
			slowest := slices.Clone(selected)
			slices.SortStableFunc(slowest, func(a, b flow) int { return cmp.Compare(b.millis, a.millis) })
			for _, f := range slowest[:min(5, len(slowest))] {
				ui.Row(c).Gap(t.Space(uikit.SpaceM)).MinHeight(uikit.HeightRow).AlignItems(ui.Center).Children(func() {
					if uikit.SecondaryButton(c, locales.InspectNumbered(f.id)).Clicked() {
						a.inspectCapture(f.id)
					}
					uikit.Tip(c, uikit.Body(c, f.method+" "+f.host+f.path).SingleLine().Grow(1), f.url)
					uikit.Caption(c, locales.Millis(f.millis)).FontFeatures("tnum").FontWeight(500).Width(65)
				})
			}
			// The numbers come first; how they were recorded is one line,
			// with the full method in its tip.
			note := locales.RecordedPerCaptureDurationsNot()
			uikit.Tip(c, uikit.Meta(c, note).SingleLine(), note)
		})
	})
}

func (a *app) compareCaptures(c *ui.Context, left, right flow) {
	a.compareCapturesWith(c, left, right, func() {
		a.openDiffTabPair(left, right)
	})
}

// compareCapturesWith draws the inspector's compact comparison. open is nil
// when the view already has its own Open in Diff button, as the pool does.
func (a *app) compareCapturesWith(c *ui.Context, left, right flow, open func()) {
	s := &a.analysis
	s.compare(c, left, right, [2]string{fmt.Sprintf("#%d", left.id), fmt.Sprintf("#%d", right.id)}, &a.diffSplit, open, func() {
		a.exportCaptureDiff(left, right)
	})
}

// Each reader owns its diff buffers and position, including request documents.
func (s *captureAnalysis) compare(c *ui.Context, left, right flow, labels [2]string, split *float32, open, export func()) {
	t := c.Theme()
	if s.swapped {
		left, right = right, left
		labels[0], labels[1] = labels[1], labels[0]
	}
	if s.part == "" {
		s.part = "Response body"
	}
	ui.Row(c).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)).Gap(t.Space(uikit.SpaceM)).AlignItems(ui.Center).Wrap().Children(func() {
		uikit.SelectLabels(c, &s.part, []string{"Response body", "Response headers", "Request body", "Request headers"}, optionLabel).
			Label(locales.CompareContent()).Width(165).Height(uikit.HeightRow).Radius(uikit.RadiusControl)
		if open != nil && uikit.SecondaryButton(c, locales.OpenInDiff()).Clicked() {
			open()
		}
		if uikit.SecondaryButton(c, locales.SwapSides()).Clicked() {
			s.swapped = !s.swapped
			left, right = right, left
			labels[0], labels[1] = labels[1], labels[0]
		}
		if uikit.SecondaryButton(c, locales.Split()).Clicked() && s.diff != nil {
			s.diff.Layout = editor.DiffSplit
		}
		if uikit.SecondaryButton(c, locales.Unified()).Clicked() && s.diff != nil {
			s.diff.Layout = editor.DiffUnified
		}
		if export != nil && uikit.SecondaryButton(c, locales.ExportUnifiedDiff()).Clicked() {
			export()
		}
	})
	pair := [2]int{left.id, right.id}
	if s.diff == nil || s.pair != pair || s.diffPart != s.part {
		layout := editor.DiffSplit
		if s.diff != nil {
			layout = s.diff.Layout
		}
		s.diff = &editor.DiffState{Old: editor.NewBuffer(diffContent(left, s.part)), New: editor.NewBuffer(diffContent(right, s.part)), Layout: layout, SplitPercent: *split}
		s.pair, s.diffPart = pair, s.part
	}
	ui.Row(c).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)).Gap(t.Space(uikit.SpaceL)).Children(func() {
		for i, f := range []flow{left, right} {
			label := "Left"
			if i == 1 {
				label = "Right"
			}
			uikit.Tip(c, uikit.Caption(c, locales.AnalysisLine(label, labels[i], f.method, f.path, fmt.Sprint(f.status), fmt.Sprint(f.millis))).FontFeatures("tnum").SingleLine().Grow(1), f.url)
		}
	})
	uikit.Meta(c, locales.ReadOnlyComparisonBodiesLimited()).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL))
	s.diff.Font = ui.Font{Family: uikit.FontMono, Size: uikit.TextBody}
	s.diff.Theme = uikit.EditorThemeFor(t, false)
	editor.DiffView(c, s.diff).Grow(1).FillWidth()
	*split = s.diff.SplitPercent
}
