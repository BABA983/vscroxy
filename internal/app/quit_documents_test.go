package app

import (
	"slices"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/lifecycle"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// TestQuitAsksForDirtyDocumentsBeforeShutdown covers Cmd+Q, the app menu and
// the tray Quit: a dirty draft must get its Save / Don't Save / Cancel prompt
// before the shutdown starts. Cancel leaves every document and the active tab
// where they were; answering the prompts starts the shutdown.
func TestQuitAsksForDirtyDocumentsBeforeShutdown(t *testing.T) {
	a := workspaceApp()
	first := openCleanTab(a, "Dirty one", "https://example.test/one")
	first.composeBody = "first edit"
	second := openCleanTab(a, "Dirty two", "https://example.test/two")
	second.composeBody = "second edit"

	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	a.lifecycle = &lifecycle.Lifecycle{}
	a.quitOnMain = func(fn func()) { fn() }
	quits := make(chan struct{}, 1)
	a.quitApp = func() { quits <- struct{}{} }
	event := &mygo.QuitEvent{}
	a.requestQuit(event)
	if !event.DefaultPrevented() {
		t.Fatal("quit was not postponed for the dirty documents")
	}
	tt.Frame()
	if a.closingDocument != first || !tt.HasText(locales.DraftUnsavedTitle(first.title())) {
		t.Fatalf("first quit prompt = %v, want %q: %v", a.closingDocument, first.title(), tt.Texts())
	}
	select {
	case <-quits:
		t.Fatal("shutdown started before the dirty documents were answered")
	default:
	}

	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.closingDocument != nil || a.quitAfterDocuments {
		t.Fatal("Cancel left the quit prompt running")
	}
	if !slices.Contains(a.documents, first) || !slices.Contains(a.documents, second) {
		t.Fatal("Cancel discarded a dirty document")
	}
	if a.requestDocument != second {
		t.Fatalf("Cancel left %q active, want %q", a.requestDocument.title(), second.title())
	}
	select {
	case <-quits:
		t.Fatal("shutdown started after Cancel")
	default:
	}

	// Answer both prompts on a second attempt.
	a.requestQuit(&mygo.QuitEvent{})
	tt.Frame()
	if a.closingDocument != first {
		t.Fatalf("second quit prompt = %v, want %q", a.closingDocument, first.title())
	}
	if err := tt.Click(locales.DontSave()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.closingDocument != second {
		t.Fatalf("second quit prompt = %v, want %q", a.closingDocument, second.title())
	}
	if err := tt.Click(locales.DontSave()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	select {
	case <-quits:
	case <-time.After(5 * time.Second):
		t.Fatal("the quit did not finish after the last answer")
	}
}
