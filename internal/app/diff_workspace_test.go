package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func diffWorkspaceOpenFromRows(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click("api.example.com/projects"); err != nil {
		t.Fatal(err)
	}
	tt.HoldModifiers(ui.Cmd)
	err := tt.Click("api.example.com/login")
	tt.HoldModifiers(0)
	if err != nil {
		t.Fatal(err)
	}
	if err := tt.RightClick("api.example.com/projects"); err != nil {
		t.Fatal(err)
	}
	if err := pickMenu(tt, locales.CompareInDiff()+" (2)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
}

func diffWorkspaceTabs(g *tabGroup) int {
	n := 0
	for _, e := range g.tabs() {
		if e.kind == pageDiff {
			n++
		}
	}
	return n
}

func TestDiffWorkspaceOpensFromTwoSelectedRows(t *testing.T) {
	a := workspaceApp()
	a.flows[0].resBody = "first response"
	a.flows[1].resBody = "second response"
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	diffWorkspaceOpenFromRows(t, tt)

	if a.page != pageDiff || diffWorkspaceTabs(a.tabsGroup()) != 1 {
		t.Fatalf("page=%v tabs=%d, want one Diff workspace", a.page, diffWorkspaceTabs(a.tabsGroup()))
	}
	if got, want := a.analysis.poolLeft, poolLabel(a.flows[0]); got != want {
		t.Fatalf("left = %q, want %q", got, want)
	}
	if got, want := a.analysis.poolRight, poolLabel(a.flows[1]); got != want {
		t.Fatalf("right = %q, want %q", got, want)
	}
	if a.analysis.diffText == nil {
		t.Fatal("the workspace has no diff state")
	}
	if got := a.analysis.diffWorkspacePart(); got != "Response body" {
		t.Fatalf("default part = %q, want Response body", got)
	}
	if got := a.analysis.diffText.Old.String(); got != "first response" {
		t.Fatalf("left text = %q", got)
	}
	if got := a.analysis.diffText.New.String(); got != "second response" {
		t.Fatalf("right text = %q", got)
	}
	if !tt.HasText("Left side #1") || !tt.HasText("Right side #2") {
		t.Fatalf("the sides are not named: %q", tt.Texts())
	}
}

func TestDiffWorkspaceTracksOnlyDisplayedContent(t *testing.T) {
	a := workspaceApp()
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	diffWorkspaceOpenFromRows(t, tt)
	before := a.diffWorkspaceInputs()
	a.flows[0].reqHeaders = "X-Changed: true"
	if !sameDiffWorkspaceInputs(before, a.diffWorkspaceInputs()) {
		t.Fatal("request headers invalidated the response body view")
	}
	a.flows[0].resBody = "updated response"
	a.flows[0].resSize = len(a.flows[0].resBody)
	step(tt)
	if a.analysis.diffText.Old.String() != "updated response" {
		t.Fatal("same-ID body update did not reach the diff editor")
	}
}

func TestDiffWorkspaceSwapsSides(t *testing.T) {
	a := workspaceApp()
	a.flows[0].resBody = "first response"
	a.flows[1].resBody = "second response"
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	diffWorkspaceOpenFromRows(t, tt)

	if err := tt.Click(locales.SwapSides()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, want := a.analysis.poolLeft, poolLabel(a.flows[1]); got != want {
		t.Fatalf("left = %q, want the old right %q", got, want)
	}
	if got, want := a.analysis.poolRight, poolLabel(a.flows[0]); got != want {
		t.Fatalf("right = %q, want the old left %q", got, want)
	}
	if a.analysis.diffText == nil || a.analysis.diffText.Old.String() != "second response" ||
		a.analysis.diffText.New.String() != "first response" {
		t.Fatalf("the diff did not follow the swap: %+v", a.analysis.diffText)
	}
	if err := tt.Click(locales.LeftSide() + " " + locales.CaptureNumber(1)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, want := a.analysis.poolLeft, poolLabel(a.flows[0]); got != want {
		t.Fatalf("L assigned %q, want %q", got, want)
	}
	if err := tt.Click(locales.RightSide() + " " + locales.CaptureNumber(1)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, want := a.analysis.poolRight, poolLabel(a.flows[0]); got != want {
		t.Fatalf("R assigned %q, want %q", got, want)
	}
	if got, want := a.analysis.poolLeft, poolLabel(a.flows[1]); got != want {
		t.Fatalf("R did not swap the old left to %q: %q", want, got)
	}
}

func TestDiffWorkspaceRequestHeadersPart(t *testing.T) {
	a := workspaceApp()
	a.flows[0].reqHeaders = "X-Case: first\nAccept: application/json"
	a.flows[1].reqHeaders = "X-Case: second\nAccept: text/plain"
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	diffWorkspaceOpenFromRows(t, tt)

	if err := tt.Click(locales.Request()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.RequestHeadersLabel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.analysis.diffWorkspacePart(); got != "Request headers" {
		t.Fatalf("part = %q, want Request headers", got)
	}
	if a.analysis.diffText == nil || a.analysis.diffText.Old.String() != a.flows[0].reqHeaders ||
		a.analysis.diffText.New.String() != a.flows[1].reqHeaders {
		t.Fatalf("request header diff = %+v", a.analysis.diffText)
	}
}

func TestDiffWorkspaceLayoutFollowsWidthUntilChosen(t *testing.T) {
	a := workspaceApp()
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	diffWorkspaceOpenFromRows(t, tt)
	if a.analysis.diffText == nil || a.analysis.diffText.Layout != editor.DiffSplit {
		t.Fatalf("wide layout = %v, want side by side", a.analysis.diffText)
	}
	tt.Resize(900, 800)
	tt.Frame()
	if a.analysis.diffText == nil || a.analysis.diffText.Layout != editor.DiffUnified {
		t.Fatalf("narrow layout = %v, want unified", a.analysis.diffText)
	}
	if err := tt.Click(locales.SideBySide()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.analysis.diffText == nil || a.analysis.diffText.Layout != editor.DiffSplit {
		t.Fatalf("chosen layout = %v, want side by side", a.analysis.diffText)
	}
}

func TestDiffWorkspaceReopeningFocusesTheOneTab(t *testing.T) {
	a := workspaceApp()
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	diffWorkspaceOpenFromRows(t, tt)
	first := a.tabsGroup().active()
	before := diffWorkspaceTabs(a.tabsGroup())

	if err := tt.Click(locales.Live()); err != nil {
		t.Fatal(err)
	}
	if a.page != pageLive {
		t.Fatalf("page = %v, want Live", a.page)
	}
	diffWorkspaceOpenFromRows(t, tt)

	if got := diffWorkspaceTabs(a.tabsGroup()); got != before || got != 1 {
		t.Fatalf("Diff tabs = %d, want the existing one", got)
	}
	if got := a.tabsGroup().active(); got != first || got.kind != pageDiff {
		t.Fatalf("active tab = %+v, want the existing Diff tab %+v", got, first)
	}
}

func TestDiffWorkspaceKeyboardKeepsFocusAndCloses(t *testing.T) {
	a := workspaceApp()
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	diffWorkspaceOpenFromRows(t, tt)

	if err := tt.Click("Old text"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.page != pageDiff {
		t.Fatalf("Escape left the Diff tab for %v", a.page)
	}
	if !tt.Focused(locales.Diff()) && !tt.Focused("Old text") && !tt.Focused("New text") {
		var focused []string
		for _, a := range tt.AccessAll() {
			if a.Focused {
				focused = append(focused, fmt.Sprintf("%v %s", a.Role, a.Name))
			}
		}
		t.Fatalf("Escape took the keyboard out of the Diff tab: %v", focused)
	}
	if err := tt.Click("Old text"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if a.page == pageDiff || diffWorkspaceTabs(a.tabsGroup()) != 0 {
		t.Fatalf("Cmd+W did not close the Diff tab")
	}
}

func TestDiffWorkspaceTableInsetAndSideCenters(t *testing.T) {
	a := workspaceApp()
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	diffWorkspaceOpenFromRows(t, tt)
	for _, width := range []int{1280, 960} {
		tt.Resize(float32(width), 800)
		tt.Frame()
		number, ok := tt.Find(locales.DiffNumber())
		if !ok {
			t.Fatalf("%d: the # header is missing", width)
		}
		part, ok := tt.Find(locales.Part())
		if !ok {
			t.Fatalf("%d: the Part label is missing", width)
		}
		if number.X != part.X {
			t.Fatalf("%d: # starts at %.1f, Part at %.1f", width, number.X, part.X)
		}
		var captionX float32 = -1
		for _, info := range tt.AccessAll() {
			if strings.HasPrefix(info.Name, locales.LeftSide()+" #1 ") {
				captionX = info.Bounds.X
				break
			}
		}
		if captionX != part.X {
			t.Fatalf("%d: the Left side caption starts at %.1f, Part at %.1f", width, captionX, part.X)
		}
		leftHeader, _ := tt.Find(locales.LeftShort())
		leftButton, ok := tt.AccessNamed(locales.LeftSide() + " " + locales.CaptureNumber(1))
		if !ok {
			t.Fatalf("%d: the left side button is missing", width)
		}
		rightHeader, _ := tt.Find(locales.RightShort())
		rightButton, ok := tt.AccessNamed(locales.RightSide() + " " + locales.CaptureNumber(1))
		if !ok {
			t.Fatalf("%d: the right side button is missing", width)
		}
		for _, pair := range []struct {
			name           string
			header, button ui.Rect
		}{
			{"L", leftHeader, leftButton.Bounds},
			{"R", rightHeader, rightButton.Bounds},
		} {
			hc := pair.header.X + pair.header.W/2
			bc := pair.button.X + pair.button.W/2
			if hc != bc {
				t.Fatalf("%d: %s header center %.1f, button center %.1f", width, pair.name, hc, bc)
			}
		}
		if got, want := rightButton.Bounds.X+rightButton.Bounds.W, float32(width-12); got != want {
			t.Fatalf("%d: R ends at %.1f, want %.1f", width, got, want)
		}
	}
}

func TestDiffWorkspaceEmptyStateSteps(t *testing.T) {
	a := workspaceApp()
	a.applyFilter()
	tt := newTester(t, a.view, 1280, 800)
	if err := tt.Click("api.example.com/projects"); err != nil {
		t.Fatal(err)
	}
	tt.HoldModifiers(ui.Cmd)
	err := tt.Click("api.example.com/login")
	tt.HoldModifiers(0)
	if err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.DiffPool()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.ClearPool()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.OpenInDiff()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.page != pageDiff {
		t.Fatalf("page = %v, want Diff", a.page)
	}
	if !tt.HasText(locales.DiffEmptyStepOne()) || !tt.HasText(locales.DiffEmptyStepTwo()) {
		t.Fatalf("empty state steps missing: %q", tt.Texts())
	}
	if tt.HasText(locales.LeftSide() + " #1") {
		t.Fatalf("an empty pool drew a comparison: %q", tt.Texts())
	}
	if err := tt.Click(locales.AddSelectedRows()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.analysis.pool) != 2 || a.analysis.diffText == nil {
		t.Fatalf("Add selected rows left pool=%v diff=%v", a.analysis.pool, a.analysis.diffText)
	}
}

// In Chinese the two sides' headers have different names, so the control names
// the side it shows.
func TestDiffWorkspaceNamesTheSidesHeaders(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	diffWorkspaceOpenFromRows(t, tt)
	setLocale(t, tt, "zh-Hans")

	for _, step := range []struct{ side, headers, part string }{
		{"响应", "响应头", "Response headers"},
		{"请求", "请求头", "Request headers"},
	} {
		for _, name := range []string{step.side, step.headers} {
			if err := tt.Click(name); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
		}
		if got := a.analysis.diffWorkspacePart(); got != step.part {
			t.Fatalf("part = %q, want %q", got, step.part)
		}
	}
}
