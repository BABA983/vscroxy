package app

import (
	"slices"
	"testing"

	"github.com/baba983/vscroxy/locales"
)

func TestCaptureClearWaitsForNewTrafficAfterPauseAndRedo(t *testing.T) {
	a := workspaceApp()
	a.srv = requestProxy(t)
	a.guide, a.systemProxy.checked, a.certificate.checked = true, true, true
	a.clearCaptured()
	tt := newTester(t, a.view, 1280, 800)
	checkCleared := func() {
		t.Helper()
		step(tt)
		if !tt.HasText(locales.WaitingAfterClear()) || !tt.HasText(locales.ListeningAddr(a.srv.Addr())) || !tt.HasText(locales.DiagnoseCapture()) || tt.HasText(locales.SkipGuide()) {
			t.Fatalf("clear restarted onboarding or lost the listener: %v", tt.Texts())
		}
	}
	checkCleared()
	a.setRecordingPaused(true)
	step(tt)
	if !tt.HasText(locales.PausedCaptureHint()) || tt.HasText(locales.WaitingAfterClear()) || tt.HasText(locales.SetUpAClient()) {
		t.Fatal("pause must take precedence over waiting for the next request")
	}
	if err := tt.Click(locales.ResumeCapture()); err != nil {
		t.Fatal(err)
	}
	checkCleared()
	a.undo()
	step(tt)
	if len(a.visible) != 2 || tt.HasText(locales.WaitingAfterClear()) {
		t.Fatal("undo did not restore the capture list")
	}
	a.redo()
	checkCleared()
	a.replaceSession(nil, nil)
	step(tt)
	if !tt.HasText(locales.CaptureOneAppOnly()) || !tt.HasText(locales.DiagnoseCapture()) || tt.HasText(locales.WaitingAfterClear()) {
		t.Fatal("the replacement session inherited the old clear")
	}
	if err := tt.Click(locales.CaptureOneAppOnly()); err != nil {
		t.Fatal(err)
	}
	if !a.clientUI.open || a.systemProxy.applying {
		t.Fatal("single-app setup should open without applying system changes")
	}
}

func TestCaptureRestoreMatchOnlyChangesTheEmptyGroup(t *testing.T) {
	a := splitTestApp(t)
	groupFilter(a, 0, "errors", "")
	groupFilter(a, 0, "errors", "absent")
	groupFilter(a, 1, "all", "health")
	tt := newTester(t, a.view, 960, 600)
	tt.Frame()
	if !tt.HasText(locales.HiddenByFilters(4)) || !tt.HasText(locales.ShowAllRequests()) {
		t.Fatal("missing count or reset action in filtered group")
	}
	if err := tt.Click(locales.RestoreMatchingFilters()); err != nil {
		t.Fatal(err)
	}
	step(tt)
	if !slices.Equal(groupIDs(a, 0), []int{2, 3}) || !slices.Equal(groupIDs(a, 1), []int{4}) {
		t.Fatalf("restore changed the wrong group: %v / %v", groupIDs(a, 0), groupIDs(a, 1))
	}
}

func TestCaptureInvalidSearchKeepsQueryForCorrection(t *testing.T) {
	a := workspaceApp()
	a.views.init(a, "")
	a.query = "/[/"
	a.views.applyFilter(a)
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if err := tt.Click(locales.EditCaptureSearch()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused(locales.SearchHostOrPath()) || a.query != "/[/" || tt.HasText(locales.NoMatchingRequests()) {
		t.Fatal("correcting a search must preserve the invalid pattern and focus its input")
	}
}
