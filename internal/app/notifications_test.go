package app

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestNoticeHistoryKeepsTheNewestFifty(t *testing.T) {
	a := &app{chosen: ui.NewSet[int]()}
	for i := range 60 {
		a.notify(notice{level: noticeInfo, text: fmt.Sprintf("notice %d", i)})
	}
	if len(a.notices) != noticeHistoryLimit {
		t.Fatalf("history has %d notices, want %d", len(a.notices), noticeHistoryLimit)
	}
	if got := a.notices[0].text; got != "notice 10" {
		t.Errorf("oldest kept = %q, want notice 10", got)
	}
	if got := a.notices[len(a.notices)-1].text; got != "notice 59" {
		t.Errorf("newest kept = %q, want notice 59", got)
	}
	// Showing the toasts must not empty the history: the notifications
	// center has the notices after their toasts are gone.
	tt := newTester(t, func() { a.showNotices() }, 800, 600)
	tt.Frame()
	if len(a.notices) != noticeHistoryLimit {
		t.Errorf("history after toasts = %d, want %d", len(a.notices), noticeHistoryLimit)
	}
}

func TestFailureNamesTheFolderThatRefusedTheFile(t *testing.T) {
	dir := t.TempDir()
	err := fmt.Errorf("save: %w", &fs.PathError{Op: "open", Path: filepath.Join(dir, ".tmp-123"), Err: syscall.EACCES})
	if got, want := failureDetail(err), "save: "+locales.NoAccessToPath(shortenHome(dir)); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDeleteUndoWaitsForConfirmation(t *testing.T) {
	a := playgroundApp(t)
	a.openPlayground()
	r := a.playgroundRequests()[0]
	tt := newTester(t, a.view, 1024, 800)
	tt.Frame()
	if !a.deleteRequest(r.key(), r.Name) {
		t.Fatal(a.message)
	}
	a.done("Settings saved")
	step(tt)
	if !tt.HasText(locales.Undo()) || !tt.HasText("Settings saved") {
		t.Fatal("missing notices after deletion")
	}
	a.confirmDeleteFolder(r.Collection)
	step(tt)
	if tt.HasText(locales.Undo()) || !tt.HasText(locales.Cancel()) {
		t.Fatal("confirmation must have the window to itself")
	}
	tt.Advance(12 * time.Second)
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Settings saved") {
		t.Error("a success already seen came back after the dialog")
	}
	if err := tt.Click(locales.Undo()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	playgroundRequestByID(t, a, r.ID)
}

func TestOpeningNotificationsClearsUnread(t *testing.T) {
	a := &app{chosen: ui.NewSet[int]()}
	a.inform("Saved the collection")
	a.warn("Project changed on disk")
	a.fail("Import", errors.New("unsupported format"))
	if errs, warns := a.noticeUnread(); errs != 1 || warns != 1 {
		t.Fatalf("unread = %d errors, %d warnings; want 1 of each", errs, warns)
	}
	a.openNotifications()
	if errs, warns := a.noticeUnread(); errs != 0 || warns != 0 {
		t.Errorf("unread after opening = %d errors, %d warnings; want none", errs, warns)
	}
	if !a.noticeCenter().open || len(a.notices) != 3 {
		t.Errorf("center open = %t, history = %d; want an open list of three", a.noticeCenter().open, len(a.notices))
	}
}

func TestNotificationsActionRunsFromTheCenter(t *testing.T) {
	a := &app{chosen: ui.NewSet[int]()}
	runs := 0
	a.notify(notice{text: "Import failed", detail: "unsupported format", action: "Retry", run: func() { runs++ }})
	a.openNotifications()
	tt := notificationTester(t, a, false)
	row, ok := tt.AccessByRole(ui.RoleDisclosure, "")
	if !ok {
		t.Fatalf("notice not listed: %v", tt.Texts())
	}
	box := row.Bounds
	tt.ClickAt(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2}) // expand the detail and action
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.DismissNotification()); !ok {
		t.Error("the icon-only dismiss has no accessible name")
	}
	if err := tt.Click("Retry"); err != nil {
		t.Fatalf("click Retry: %v (texts %v)", err, tt.Texts())
	}
	if runs != 1 {
		t.Errorf("action ran %d times, want 1", runs)
	}
	tt.Frame()
	if tt.HasText("Retry") {
		t.Error("a used one-shot action is still offered")
	}
}

func TestStaleDeleteUndoIsRefusedUntilItIsNewestAgain(t *testing.T) {
	a := deleteTestApp()
	a.deleteFlows([]flow{a.flows[0]}) // delete A
	a.deleteFlows([]flow{a.flows[0]}) // delete B
	if got := flowIDs(a); !slices.Equal(got, []int{3}) {
		t.Fatalf("flows after two deletes = %v, want [3]", got)
	}
	a.openNotifications()
	if len(a.notices) != 2 || a.notices[0].run == nil || a.notices[1].run == nil {
		t.Fatalf("two deletes should leave two Undo actions: %+v", a.notices)
	}
	if a.notices[0].valid == nil || a.notices[0].valid() || !a.notices[1].valid() {
		t.Fatal("an older capture toast should be stale while a newer delete is applied")
	}
	a.notices[0].run() // A is no longer the newest change on the capture
	if got := flowIDs(a); !slices.Equal(got, []int{3}) {
		t.Fatalf("stale toast undid A: %v", got)
	}
	a.notices[1].run() // B's own undo still works
	if got := flowIDs(a); !slices.Equal(got, []int{2, 3}) {
		t.Fatalf("flows after undoing B = %v, want [2 3]", got)
	}
	a.notices[0].run() // A is newest again and its toast works
	if got := flowIDs(a); !slices.Equal(got, []int{1, 2, 3}) {
		t.Fatalf("flows after undoing A = %v, want all three", got)
	}

	// A session replace discards the old capture's undo stack. The notice
	// stays, but its action no-ops and is no longer offered in the list.
	a.clearNotifications()
	a.deleteFlows([]flow{a.flows[0]})
	a.replaceSession([]flow{{id: 9, method: "GET", url: "https://session-b.example/test"}}, nil)
	if a.undoHistory().CanUndo() {
		t.Fatal("a capture undo survived a session replace")
	}
	a.notices[0].run()
	if got := flowIDs(a); !slices.Equal(got, []int{9}) {
		t.Fatalf("flows after a stale session undo = %v, want only session B", got)
	}
	a.openNotifications()
	tt := notificationTester(t, a, false)
	if tt.HasText(locales.Undo()) {
		t.Errorf("a stale session undo is still offered: %v", tt.Texts())
	}
}

// A disclosure appears only when there is a detail to open. The message
// itself wraps across the card and is never cut, so a long one needs no
// chevron and opening nothing is never offered.
func TestNotificationCenterChevronOnlyWhenThereIsMore(t *testing.T) {
	a := &app{chosen: ui.NewSet[int]()}
	a.inform("Saved the collection")
	a.notify(notice{level: noticeError, text: "Import failed", detail: "unsupported export format"})
	long := strings.Repeat("A long message about a task that cannot finish. ", 4)
	a.warn(long)
	a.openNotifications()
	tt := notificationTester(t, a, false)
	disclosures := 0
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleDisclosure {
			disclosures++
		}
	}
	if disclosures != 1 {
		t.Fatalf("disclosures = %d, want only the notice with a detail: %v", disclosures, tt.Texts())
	}
	if !tt.HasText(strings.TrimSpace(long)) {
		t.Error("a long message is cut instead of wrapping across the card")
	}
}

func TestClearNotificationsEmptiesTheCenter(t *testing.T) {
	a := &app{chosen: ui.NewSet[int]()}
	a.warn("Project changed on disk")
	a.fail("Import", errors.New("unsupported format"))
	a.openNotifications()
	tt := notificationTester(t, a, false)
	if !tt.HasText("Import") || !tt.HasText("Project changed on disk") {
		t.Fatalf("notices missing before clear: %v", tt.Texts())
	}
	if err := tt.Click(locales.ClearAllNotifications()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.notices) != 0 || len(a.noticeCenter().pending) != 0 {
		t.Errorf("history = %d, pending = %d; want both empty", len(a.notices), len(a.noticeCenter().pending))
	}
	if errs, warns := a.noticeUnread(); errs != 0 || warns != 0 {
		t.Errorf("unread after clear = %d errors, %d warnings; want none", errs, warns)
	}
	if !tt.HasText(locales.NoNewNotifications()) {
		t.Errorf("empty state not shown: %v", tt.Texts())
	}
}

// notificationTester draws the status bar and its list without the rest of
// the workbench, at the same theme the app gives that chrome.
func notificationTester(t *testing.T, a *app, dark bool) *ui.Tester {
	t.Helper()
	th := uikit.Theme(dark)
	tt := newTester(t, func() {
		c := ui.Current()
		c.SetTheme(th)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(th.Background)).Children(func() {
			ui.Spacer()
			a.footer()
		})
	}, 1200, 640)
	setLocale(t, tt, "en-US")
	tt.Frame()
	return tt
}
