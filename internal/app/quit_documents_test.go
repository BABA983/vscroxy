package app

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/lifecycle"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
)

// TestQuitAsksForDirtyDocumentsBeforeShutdown covers Cmd+Q, the app menu and
// the tray Quit: a dirty draft must get its Save / Don't Save / Cancel prompt
// before the shutdown starts. Cancel leaves unanswered drafts open.
func TestQuitAsksForDirtyDocumentsBeforeShutdown(t *testing.T) {
	a := workspaceApp()
	path := filepath.Join(t.TempDir(), "experiments.json")
	a.loadExperiments(path)
	defer a.experiments.close()
	clean := openCleanTab(a, "Clean", "https://example.test/clean")
	first := openCleanTab(a, "Dirty one", "https://example.test/one")
	first.composeBody = "first edit"
	second := openCleanTab(a, "Dirty two", "https://example.test/two")
	second.composeBody = "second edit"

	tt := newTester(t, a.view, 1280, 800)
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
	step(tt)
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

	// Discard one document, then cancel at the next prompt.
	a.requestQuit(&mygo.QuitEvent{})
	step(tt)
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
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	step(tt)
	if slices.Contains(a.documents, first) || a.requestDocument != second || second.composeBody != "second edit" {
		t.Fatal("Cancel should keep only the remaining draft and its edits")
	}
	a.requestQuit(&mygo.QuitEvent{})
	step(tt)
	if err := tt.Click(locales.DontSave()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	select {
	case <-quits:
	case <-time.After(5 * time.Second):
		t.Fatal("the quit did not finish after the last answer")
	}
	a.experiments.close()
	restarted := workspaceApp()
	restarted.loadExperiments(path)
	defer restarted.experiments.close()
	if len(restarted.documents) != 1 || restarted.documents[0].composeURL != clean.composeURL {
		t.Fatal("restart should restore only the clean request")
	}
}
