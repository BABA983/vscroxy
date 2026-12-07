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

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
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

func (a *app) replayLinks(f flow) {
	c := ui.Current()
	replays := a.tally.replays[f.id]
	if f.replayOf == 0 && len(replays) == 0 {
		return
	}
	t := c.Theme()
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Wrap(true)).Children(func() {
		if f.replayOf != 0 {
			_, present := a.tally.known[f.replayOf]
			if uikit.Tip(uikit.SecondaryButton(locales.ReplayOf(f.replayOf)).Disabled(!present),
				locales.InspectSourceCaptureUnavailableIf()).Clicked() {
				a.inspectCapture(f.replayOf)
			}
			if uikit.SecondaryButton(locales.CompareWithSource()).Disabled(!present).Clicked() {
				a.inspectCapture(f.replayOf)
				a.chosen.Add(f.id)
				a.analysis = captureAnalysis{tab: 1}
			}
		}
		if len(replays) > 0 {
			uikit.MenuSelect(locales.ReplaysCount(len(replays)), func(m *ui.Menu) {
				for _, replay := range replays {
					if m.Item(fmt.Sprintf("#%d · %s · %d · %d ms", replay.id, replay.path, replay.status, replay.millis)).Chosen() {
						a.inspectCapture(replay.id)
					}
				}
			})
		}
	})
}

func (a *app) analysisDetail(selected []flow) {
	c := ui.Current()
	t := c.Theme()
	s := &a.analysis
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background)).Children(func() {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.MinHeight(uikit.HeightControl), style.Align(style.Center), style.Wrap(true)).Children(func() {
			uikit.Body(locales.RequestsSelected(len(selected))).FontFeatures("tnum").FontWeight(500).NoWrap().Grow(1)
			before := s.tab
			if uikit.Tabs(&s.tab, "", locales.Summary(), locales.CompareTwo(), locales.DiffPool()).Changed() {
				switch {
				case s.tab == 1 && len(selected) != 2:
					s.tab = before
					a.inform(locales.ChooseExactlyTwoRowsWith())
				case s.tab == 2 && len(selected) >= 2:
					s.openPool(selected)
				}
			}
			if uikit.PrimaryButton(locales.InspectFocused()).Disabled(len(selected) == 0).Clicked() {
				if f, ok := a.current(); ok {
					a.inspectCapture(f.id)
				}
			}
		})
		ui.Divider()
		if s.tab == 1 {
			if len(selected) != 2 {
				uikit.EmptyState(locales.CompareTwo(), locales.ChooseExactlyTwoRowsWith(), nil)
				return
			}
			a.compareCaptures(selected[0], selected[1])
			return
		}
		if s.tab == 2 {
			a.diffPool(selected)
			return
		}
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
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
			// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(style.Gap(t.Space(uikit.SpaceXL)), style.Wrap(true)).Children(func() {
				uikit.Body(locales.ResponseBytes(int(bytes))).FontFeatures("tnum").FontWeight(500)
				uikit.Body(locales.ErrorsCount(errors)).FontFeatures("tnum").TextColor(style.Palette.Danger)
				uikit.Hint(locales.IncompleteBodies(incomplete)).FontFeatures("tnum")
			})
			uikit.Body(locales.AverageTiming(fmt.Sprintf("%.1f", float64(duration)/float64(len(selected))), times[(len(times)-1)/2], times[len(times)-1])).FontFeatures("tnum")
			ui.Divider()
			uikit.Body(locales.SlowestRequests()).FontWeight(500)
			slowest := slices.Clone(selected)
			slices.SortStableFunc(slowest, func(a, b flow) int { return cmp.Compare(b.millis, a.millis) })
			for _, f := range slowest[:min(5, len(slowest))] {
				// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(style.Gap(t.Space(uikit.SpaceM)), style.MinHeight(uikit.HeightRow), style.Align(style.Center)).Children(func() {
					if uikit.SecondaryButton(locales.InspectNumbered(f.id)).Clicked() {
						a.inspectCapture(f.id)
					}
					uikit.Tip(uikit.Body(f.method+" "+f.host+f.path).SingleLine().Grow(1), f.url)
					uikit.Caption(locales.Millis(f.millis)).FontFeatures("tnum").FontWeight(500).Width(65)
				})
			}
			// The numbers come first; how they were recorded is one line,
			// with the full method in its tip.
			note := locales.RecordedPerCaptureDurationsNot()
			uikit.Tip(uikit.Meta(note).SingleLine(), note)
		})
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
	s.compare(left, right, [2]string{fmt.Sprintf("#%d", left.id), fmt.Sprintf("#%d", right.id)}, &a.diffSplit, open, func() {
		a.exportCaptureDiff(left, right)
	})
}

// Each reader owns its diff buffers and position, including request documents.
func (s *captureAnalysis) compare(left, right flow, labels [2]string, split *float32, open, export func()) {
	c := ui.Current()
	t := c.Theme()
	if s.swapped {
		left, right = right, left
		labels[0], labels[1] = labels[1], labels[0]
	}
	if s.part == "" {
		s.part = "Response body"
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Wrap(true)).Children(func() {
		uikit.SelectLabels(&s.part, []string{"Response body", "Response headers", "Request body", "Request headers"}, optionLabel).
			Label(locales.CompareContent()).Width(165).Height(uikit.HeightRow).Radius(uikit.RadiusControl)
		if open != nil && uikit.SecondaryButton(locales.OpenInDiff()).Clicked() {
			open()
		}
		if uikit.SecondaryButton(locales.SwapSides()).Clicked() {
			s.swapped = !s.swapped
			left, right = right, left
			labels[0], labels[1] = labels[1], labels[0]
		}
		if uikit.SecondaryButton(locales.Split()).Clicked() && s.diff != nil {
			s.diff.Layout = editor.DiffSplit
		}
		if uikit.SecondaryButton(locales.Unified()).Clicked() && s.diff != nil {
			s.diff.Layout = editor.DiffUnified
		}
		if export != nil && uikit.SecondaryButton(locales.ExportUnifiedDiff()).Clicked() {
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
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), style.Gap(t.Space(uikit.SpaceL))).Children(func() {
		for i, f := range []flow{left, right} {
			label := "Left"
			if i == 1 {
				label = "Right"
			}
			uikit.Tip(uikit.Caption(locales.AnalysisLine(label, labels[i], f.method, f.path, fmt.Sprint(f.status), fmt.Sprint(f.millis))).FontFeatures("tnum").SingleLine().Grow(1), f.url)
		}
	})
	uikit.Meta(locales.ReadOnlyComparisonBodiesLimited()).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL))
	s.diff.Font = ui.Font{Family: uikit.FontMono, Size: uikit.TextBody}
	s.diff.Theme = uikit.EditorThemeFor(t, false)
	editor.DiffView(s.diff).Grow(1).FillWidth()
	*split = s.diff.SplitPercent
}
