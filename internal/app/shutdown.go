package app

import (
	"errors"
	"slices"
	"sync"

	"github.com/baba983/vscroxy/internal/applog"
	"github.com/baba983/vscroxy/internal/datadir"
	"github.com/baba983/vscroxy/internal/lifecycle"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
)

// shutdownCleanup is the work shared by the lifecycle joiners and the native
// termination hooks. Each function runs at most once, so a graceful shutdown
// followed by OnQuit does not write the same files or stop the same jobs twice.
type shutdownCleanup struct {
	flushSettings    func()
	flushCookies     func()
	stopRecording    func()
	cancelRequests   func()
	closeExperiments func()
	closeSessions    func()
}

// installShutdown registers the graceful cleanup work and returns the same
// idempotent functions for the fallback hooks. Call it on the UI thread before
// the app runs.
func (a *app) installShutdown() shutdownCleanup {
	if a.lifecycle == nil {
		a.lifecycle = &lifecycle.Lifecycle{}
	}
	if a.startupLifetime == nil {
		a.startupLifetime = lifecycle.NewDisposableStore()
	}
	c := shutdownCleanup{
		flushSettings:    sync.OnceFunc(a.flushSettings),
		flushCookies:     sync.OnceFunc(a.flushCookies),
		stopRecording:    sync.OnceFunc(func() { a.stopCollectionRecording("") }),
		cancelRequests:   sync.OnceFunc(a.cancelQuitRequests),
		closeExperiments: sync.OnceFunc(a.experiments.close),
		closeSessions:    sync.OnceFunc(a.sessions.close),
	}
	a.lifecycle.OnWillShutdown(func(e *lifecycle.WillShutdownEvent) {
		// The proxy owns an OS setting, so it releases as the default joiner.
		// If that fails, lifecycle skips the Last joiners below: capture and
		// its workspaces stay exactly as they were.
		e.Join(func() error {
			return a.systemProxy.close()
		}, lifecycle.WillShutdownEventJoiner{ID: "system-proxy", Label: locales.ReleaseSystemProxy()})
		// Stop sampling before cleanup can hold the main thread: a hang
		// during shutdown is not a fault in the window the user is leaving.
		e.Join(func() error {
			a.startupLifetime.Dispose()
			return nil
		}, lifecycle.WillShutdownEventJoiner{ID: "ui-watchdog", Label: locales.StoppingUIWatchdog()})

		joinMain := func(id, label string, fn func()) {
			e.Join(func() error {
				a.onMain(fn)
				return nil
			}, lifecycle.WillShutdownEventJoiner{ID: id, Label: label, Order: lifecycle.WillShutdownJoinerOrderLast})
		}
		joinMain("settings", "Saving settings", c.flushSettings)
		joinMain("recording", "Stopping collection recording", c.stopRecording)
		joinMain("cookies", "Saving cookies", c.flushCookies)
		joinMain("requests", "Cancelling requests", c.cancelRequests)
		joinMain("experiments", "Closing experiments", c.closeExperiments)
		joinMain("sessions", "Closing sessions", c.closeSessions)
	})
	return c
}

// cancelQuitRequests stops work that can still publish into the closing views.
func (a *app) cancelQuitRequests() {
	a.stopSearch()
	a.views.stopSearch()
	a.columnRead.stop()
	a.resetJSONReaders()
	a.protobuf.stop()
	a.socket.protobuf.stop()
	a.structured[0].stop()
	a.structured[1].stop()
	a.stopDocuments()
}

// quitting is the single guard for controls that must not run while the app is
// leaving, whether cleanup is in progress or already succeeded.
func (a *app) quitting() bool {
	return a.lifecycle != nil && (a.lifecycle.ShuttingDown() || a.lifecycle.ShutdownSucceeded())
}

// requestQuit is the OnBeforeQuit/OnClose entry. It never blocks the UI thread:
// lifecycle runs the join phase on a goroutine and reports back on the main
// thread. Once cleanup succeeded, the next quit is allowed through natively.
func (a *app) requestQuit(e *mygo.QuitEvent) {
	if e.DefaultPrevented() || (a.lifecycle != nil && a.lifecycle.ShutdownSucceeded()) {
		return
	}
	e.PreventDefault()
	if a.lifecycle == nil || a.lifecycle.ShuttingDown() {
		return
	}
	a.beginQuit()
}

// beginQuit runs the dirty-document prompts first, as closing a tab does.
// The shutdown starts only after every prompt is answered; Cancel leaves the
// documents and the active tab as they were.
func (a *app) beginQuit() {
	if a.quitAfterDocuments {
		return
	}
	if a.closingDocument == nil && len(a.dirtyDocuments()) == 0 {
		a.startQuit()
		return
	}
	// The window may be hidden in the menu bar; the prompts belong in front.
	a.showWindow()
	a.quitAfterDocuments = true
	a.quitReturnTo = a.requestDocument
	if a.closingReturnTo == nil {
		a.closingReturnTo = a.requestDocument
	}
	for _, d := range a.dirtyDocuments() {
		if d == a.closingDocument || slices.Contains(a.closingQueue, d) {
			continue
		}
		a.closingQueue = append(a.closingQueue, d)
	}
	if a.closingDocument == nil {
		a.nextDocumentClose()
	}
}

// dirtyDocuments are the open requests with unsaved edits, in tab order.
func (a *app) dirtyDocuments() []*requestDocument {
	var dirty []*requestDocument
	for _, d := range a.documents {
		if d != nil && d.dirty() {
			dirty = append(dirty, d)
		}
	}
	return dirty
}

func (a *app) startQuit() {
	if a.lifecycle == nil || a.lifecycle.ShuttingDown() {
		return
	}
	a.lifecycle.ShutdownAsync(lifecycle.ShutdownReasonQuit, func(err error) {
		a.onMain(func() { a.finishQuit(err) })
	})
}

func (a *app) finishQuit(err error) {
	if err == nil {
		a.leaveAfterQuit()
		return
	}
	if errors.Is(err, lifecycle.ErrShutdownVetoed) {
		a.abandonUpdateRelaunch()
		a.warn(err.Error())
		return
	}
	if errors.Is(err, lifecycle.ErrShutdownAborted) {
		a.fail(locales.QuitCancelledSystemProxyCleanup(), err)
		a.reportQuitError(err)
		a.abandonUpdateRelaunch()
		return
	}
	// A Last joiner ran after the proxy was released and teardown has already
	// happened: log the error through applog's default logger and still exit.
	applog.For("app").Error(locales.Failed(), "detail", err)
	a.leaveAfterQuit()
}

// leaveAfterQuit quits, or starts the installed update, once the shutdown
// lifecycle has released the system proxy and saved everything.
func (a *app) leaveAfterQuit() {
	if !a.relaunchAfterQuit {
		a.quit()
		return
	}
	a.relaunchAfterQuit = false
	if a.resetAfterQuit {
		a.resetAfterQuit = false
		if err := datadir.RequestReset(a.dataDir); err != nil {
			// Shutdown is past the point of a notice; start as before.
			applog.For("app").Error(locales.FactoryResetCancelled(), "detail", err)
		}
	}
	a.relaunch()
}

// abandonUpdateRelaunch keeps an installed update for the next launch when
// the quit that would have started it did not happen.
func (a *app) abandonUpdateRelaunch() {
	if !a.relaunchAfterQuit {
		return
	}
	a.relaunchAfterQuit = false
	if a.resetAfterQuit {
		a.resetAfterQuit = false
		a.warn(locales.FactoryResetCancelled())
		return
	}
	a.warn(locales.UpdateRunsAtNextLaunch())
}

func (a *app) onMain(fn func()) {
	if a.quitOnMain != nil {
		a.quitOnMain(fn)
		return
	}
	mygo.RunOnMain(fn)
}

func (a *app) quit() {
	if a.quitApp != nil {
		a.quitApp()
		return
	}
	mygo.App.Quit()
}

// relaunch starts this build again, after shutdown has released the system
// proxy. MyGo's Relaunch runs OnBeforeQuit again; the shutdown's success lets
// that second quit through instead of preventing it.
func (a *app) relaunch() {
	if a.relaunchApp != nil {
		a.relaunchApp()
		return
	}
	mygo.App.Relaunch()
}

func (a *app) reportQuitError(err error) {
	if a.quitError != nil {
		a.quitError(err)
		return
	}
	// MyGo owns this dialog; it has no app cleanup and cannot change the
	// proxy state, so it does not need the background goroutine guard.
	go mygo.Dialog.Error(locales.CouldNotReleaseSystemProxy(), "Capture is still running to keep your network working. Disable the system proxy in Settings and retry quitting.\n\n"+err.Error())
}
