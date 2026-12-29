package app

import (
	"cmp"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/baba983/vscroxy/internal/applog"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// noticeLevel is how much a notice matters. Info and success fade after a
// few seconds; warnings and errors stay until closed (UX guidelines §8).
type noticeLevel int

const (
	noticeInfo noticeLevel = iota
	noticeSuccess
	noticeWarning
	noticeError
	// noticeCancelled is the end of a cancellable task, not a failure.
	noticeCancelled
)

// notice is feedback on what just happened: one sentence, the raw error or
// other detail under it, and at most one action such as Undo or Inspect.
type notice struct {
	id     uint64
	at     time.Time
	level  noticeLevel
	text   string
	detail string
	action string
	read   bool
	// alternate is a second choice in the notification center, as
	// a save conflict's Overwrite beside Compare. The toast keeps the
	// primary action; the center offers both.
	alternate    string
	alternateRun func()
	// persistent keeps the choices after one was opened: comparing a
	// conflict does not resolve it. source ties those choices to the one
	// refused save, so a successful overwrite spends all of them.
	persistent bool
	source     *libraryConflictError
	// sticky keeps an info notice until it is closed, for something worth
	// acting on that did not just happen, such as an available update.
	sticky bool
	// progress is set on a long task's one notice. Reports edit that notice
	// in place, using its id as the toast's identity.
	progress *progressState
	// neverShowAgain is a stable id: once suppressed under this id, the
	// notice is not shown again in any language.
	neverShowAgain string
	run            func() // runs on the UI thread
	// openURL is the destination of a link action, such as a what's-new
	// notice's release page. The window's services open it when the action
	// is chosen, from a toast or from the notification center.
	openURL string
	// valid says whether the action still has a target. A notice whose
	// target went away stays in the history, but its action is hidden.
	valid func() bool
	// spent is set once the action has been used, in a toast or in the
	// center: Undo and Reload are one-shot and must not run a second time.
	spent bool
}

// line is the notice as one line, as it was shown before levels existed.
func (n notice) line() string {
	if n.detail == "" {
		return n.text
	}
	return n.text + ": " + n.detail
}

// notify queues n for the window in front, from any goroutine, and keeps it
// in the in-memory notification history. Errors also go to the log, which
// never holds request contents: only the text and detail.
func (a *app) notify(n notice) {
	if n.neverShowAgain != "" && a.noticeDismissed(n.neverShowAgain) {
		return
	}
	if n.level == noticeError {
		applog.For("app").Error(n.text, "detail", n.detail)
	}
	center := a.noticeCenter()
	a.mu.Lock()
	n.at = time.Now()
	n.id = center.nextID
	center.nextID++
	if n.progress != nil {
		n.progress.id = n.id
	}
	a.notices = append(a.notices, n)
	// A task still running keeps its notice: dropping it would make its
	// reports and its final state invisible. Trim the oldest notice that
	// is not attached to a running task instead.
	for len(a.notices) > noticeHistoryLimit {
		oldest := max(slices.IndexFunc(a.notices, func(old notice) bool {
			return old.progress == nil || old.progress.phase != progressRunning
		}),
			// all tasks are running; the oldest one has to go
			0)
		a.notices = slices.Delete(a.notices, oldest, oldest+1)
	}
	a.message = n.line()
	center.pending = append(center.pending, n)
	a.mu.Unlock()
	a.invalidate()
}

// Run installs fail as the error handler, so a recovered panic reaches the
// same notice as any other error in the running app.
var unexpectedError struct {
	sync.RWMutex
	handler func(string, error)
}

func setUnexpectedErrorHandler(handler func(string, error)) {
	unexpectedError.Lock()
	unexpectedError.handler = handler
	unexpectedError.Unlock()
}

func onUnexpectedError(err error) {
	unexpectedError.RLock()
	handler := unexpectedError.handler
	unexpectedError.RUnlock()
	if handler != nil {
		handler(locales.UnexpectedBackgroundError(), err)
	}
}

// inform, done and warn are notify at one level, for the common case.
func (a *app) inform(text string) { a.notify(notice{level: noticeInfo, text: text}) }
func (a *app) done(text string)   { a.notify(notice{level: noticeSuccess, text: text}) }
func (a *app) warn(text string)   { a.notify(notice{level: noticeWarning, text: text}) }

// fail says what could not be done; the error itself is the detail.
// A file changed on disk offers to read it again.
func (a *app) fail(what string, err error) {
	n := notice{level: noticeError, text: what, detail: failureDetail(err)}
	var conflict *libraryConflictError
	if errors.As(err, &conflict) && conflict.resolve != nil {
		// Both versions stay in the conflict view until the reader
		// explicitly overwrites; neither choice reloads the draft away.
		n.action, n.run = locales.CompareWithDisk(), func() { a.reviewSaveConflict(conflict) }
		n.alternate, n.alternateRun = locales.OverwriteWithDraft(), func() { a.offerSaveOverwrite(conflict) }
		n.persistent, n.source = true, conflict
	} else if errors.Is(err, store.ErrChanged) {
		n.action, n.run = locales.ReloadAction(), a.reloadFromDisk
	}
	a.notify(n)
}

// failureDetail is err's text, with the two file errors a reader can fix said
// in plain words: a folder that refuses the app, and a full disk.
func failureDetail(err error) string {
	text := err.Error()
	var file *fs.PathError
	if !errors.As(err, &file) {
		return text
	}
	plain := ""
	switch {
	case needsPrivilege(file.Err):
		path := file.Path
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			// The folder refused a new file, whose own name says nothing.
			path = filepath.Dir(path)
		}
		plain = locales.NoAccessToPath(shortenHome(path))
	case errors.Is(file.Err, syscall.ENOSPC):
		plain = locales.DiskIsFull()
	default:
		return text
	}
	return strings.Replace(text, file.Error(), plain, 1)
}

// spendConflictNotices removes the Compare and Overwrite choices once the
// conflict has been resolved. An unresolved conflict keeps both, even after
// one was opened for inspection.
func (a *app) spendConflictNotices(source *libraryConflictError) {
	a.mu.Lock()
	for i := range a.notices {
		if a.notices[i].source == source {
			a.notices[i].spent = true
		}
	}
	a.mu.Unlock()
	a.invalidate()
}

// A modal owns the whole window. Put live toasts back ahead of new notices
// so even a long confirmation leaves time to use Undo after it closes.
func (a *app) deferToasts(open bool) {
	center := a.noticeCenter()
	if center.deferred == open {
		return
	}
	center.deferred = open
	if !open {
		a.mu.Lock()
		center.pending = slices.DeleteFunc(center.pending, func(n notice) bool {
			// One that came as the dialog closed had no time to be read.
			return center.read[n.id] && n.action == "" && time.Since(n.at) > time.Second
		})
		a.mu.Unlock()
		center.read = nil
		a.showNotices()
		return
	}
	active := slices.SortedFunc(maps.Values(center.active), func(x, y notice) int { return cmp.Compare(x.id, y.id) })
	// Plain news has been seen; back after the dialog it only covers the page.
	active = slices.DeleteFunc(active, func(n notice) bool {
		return n.level <= noticeSuccess && n.action == "" && n.progress == nil && !n.sticky
	})
	a.mu.Lock()
	center.pending = append(active, center.pending...)
	a.mu.Unlock()
	ui.Current().CloseToast("")
}

// dialogOpened starts a dialog with none of the earlier notices.
func (a *app) dialogOpened() {
	center := a.noticeCenter()
	a.mu.Lock()
	center.since = center.nextID
	a.mu.Unlock()
}

// dialogNotice draws the latest notice since the dialog opened. Toasts wait
// for the dialog to close, too late for a save that failed in it.
func (a *app) dialogNotice(place s.Attr, plain bool) {
	center := a.noticeCenter()
	latest := func() (found notice, ok bool) {
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, n := range slices.Backward(a.notices) {
			// One action can report a failure and then what it did manage;
			// the failure is the one to read.
			if n.id < center.since || ok && found.at.Sub(n.at) > 100*time.Millisecond {
				break
			}
			if n.progress == nil && !n.spent && (!ok || n.level == noticeError) {
				found, ok = n, true
			}
			if ok && found.level == noticeError {
				break
			}
		}
		return found, ok
	}
	type shown struct {
		id uint64
		ok bool
	}
	ui.DynamicOn(observeValue(func() shown { n, ok := latest(); return shown{n.id, ok} }).Get, func(shown) {
		n, ok := latest()
		if !ok {
			return
		}
		if center.read == nil {
			center.read = make(map[uint64]bool)
		}
		center.read[n.id] = true
		kind := uikit.CalloutInfo
		switch n.level {
		case noticeSuccess:
			kind = uikit.CalloutSuccess
		case noticeWarning:
			kind = uikit.CalloutWarning
		case noticeError:
			kind = uikit.CalloutDanger
		}
		var actions func()
		if n.action != "" && (n.valid == nil || n.valid()) {
			actions = func() {
				uikit.LinkButton(n.action, statusMoreIcon).OnClick(act(func() { a.notificationAction(n.id) }))
			}
		}
		role := ui.RoleStatus
		if n.level == noticeError {
			role = ui.RoleAlert
		}
		if !plain {
			uikit.Callout(kind, n.line(), actions).Role(role).Label(n.line()).Style(s.NoShrink(true), place)
			return
		}
		ui.Column().Role(role).Label(n.line()).Style(s.NoShrink(true), s.Align(s.Start), place).Children(func() {
			text := uikit.Body(n.text).Selectable()
			if n.level == noticeError || n.level == noticeWarning {
				text.Style(s.TextColor(s.Palette.Danger))
			}
			if n.detail != "" {
				uikit.Hint(n.detail).Selectable()
			}
			if actions != nil {
				actions()
			}
		})
	})
}

// showNotices hands queued notices to c as toasts. The notices stay in the
// in-memory history: a toast goes away, the notification center does not.
// The Settings window shows them while it has the focus; otherwise the main
// window does.
func (a *app) showNotices() {
	// It runs before a tick, also one a test starts outside the window.
	c := a.uiContext.Load()
	if c == nil {
		return
	}
	center := a.noticeCenter()
	if center.deferred {
		return
	}
	a.mu.Lock()
	queued := center.pending
	center.pending = nil
	a.mu.Unlock()
	// An Undo that a later change or Ctrl-Z overtook would do nothing, so its
	// toast goes. The notification center keeps the notice.
	for id, n := range center.active {
		if n.level == noticeSuccess && n.valid != nil && !n.valid() {
			c.CloseToast(id)
		}
	}
	for _, n := range queued {
		if n.progress != nil && n.progress.location != progressNotification {
			// Window lives in the status bar and Dialog in its modal; a
			// toast there would be a second place for the same task.
			continue
		}
		if n.valid != nil && !n.valid() {
			continue
		}
		id := n.id
		toastID := n.line()
		if n.progress != nil {
			// A report changes the text, but it must replace the same
			// toast, not open a second one beside it.
			toastID = "progress-" + strconv.FormatUint(id, 10)
		}
		t := ui.Toast{ID: toastID, Title: n.text, Description: n.detail, Action: n.action,
			OnAction: func() {
				if !n.persistent {
					a.markNoticeSpent(id)
				}
				if n.run != nil {
					n.run()
				}
				if n.openURL != "" {
					c.OpenURL(n.openURL)
				}
			}}
		if n.action != "" {
			t.Timeout = 10 * time.Second // time to read it and decide
		}
		if n.sticky {
			t.Timeout = -1
		}
		switch n.level {
		case noticeSuccess:
			t.Type = "success"
		case noticeWarning:
			t.Type, t.Timeout = "warning", -1
		case noticeError:
			t.Type, t.Timeout = "error", -1
		case noticeCancelled:
			t.Timeout = 6 * time.Second
		}
		if center.active == nil {
			center.active = make(map[string]notice)
		}
		center.active[toastID] = n
		t.OnClose = func() { delete(center.active, toastID) }
		c.AddToast(t)
	}
}
