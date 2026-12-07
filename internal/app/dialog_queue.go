package app

import (
	"slices"
	"sync"

	"github.com/egoist/mygo/ui"
)

// The self-opening dialogs that share the queue. Every other modal keeps its
// own place in view(), including the link confirmation that follows a click.
const (
	dialogBreakpoint     = "breakpoint"
	dialogDeviceAsk      = "device-ask"
	dialogMCPConsent     = "mcp-consent"
	dialogSaveConflict   = "save-conflict"
	dialogImportReport   = "import-report"
	dialogWorkspaceTrust = "workspace-trust"
)

// autoDialog is one self-opening modal: what tells the queue it is open, and
// the view function that draws it. The function owns its flag, focus, answers
// and dismissal, so the queue never copies dialog state.
type autoDialog struct {
	id   string
	open func() bool
	draw func()
}

type queuedDialog struct {
	id string
}

// dialogQueue lets one self-opening dialog draw at a time. Callers record an
// arrival where the state changes (some from a worker), and the view asks it
// which dialog to show as the model ticks.
type dialogQueue struct {
	mu      sync.Mutex
	waiting []queuedDialog
}

// arrive records when a dialog asked to be shown. Repeated arrivals while it
// is already waiting do not move it back in the order.
func (q *dialogQueue) arrive(id string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !slices.ContainsFunc(q.waiting, func(d queuedDialog) bool { return d.id == id }) {
		q.waiting = append(q.waiting, queuedDialog{id: id})
	}
}

// front names the dialog the queue shows: the oldest arrival whose flag is
// still open. A dialog closed by an answer or Escape drops out here, so the
// next one takes its place. Precedence is ordering alone, with no second list
// of user-modal flags to keep in sync. The view draws the queue last: an
// event-driven prompt is never hidden beneath a modal the reader opened.
func (q *dialogQueue) front(candidates []autoDialog) string {
	q.mu.Lock()
	defer q.mu.Unlock()
	open := make(map[string]bool, len(candidates))
	for _, d := range candidates {
		open[d.id] = d.open != nil && d.open()
	}
	q.waiting = slices.DeleteFunc(q.waiting, func(d queuedDialog) bool { return !open[d.id] })
	for _, d := range candidates {
		if !open[d.id] || slices.ContainsFunc(q.waiting, func(w queuedDialog) bool { return w.id == d.id }) {
			continue
		}
		q.waiting = append(q.waiting, queuedDialog{id: d.id})
	}
	if len(q.waiting) == 0 {
		return ""
	}
	return q.waiting[0].id
}

// autoDialogs is the queue's only render call: it draws the one dialog the
// queue picks, and the next as that one closes. The modal functions stay as
// they are; they still own their flags, focus, answers and dismissal.
func (a *app) autoDialogs() {
	queue := seeing(func() string { return a.dialogs.front(a.autoDialogCandidates()) })
	ui.DynamicOn(queue.Get, func(id string) {
		for _, d := range a.autoDialogCandidates() {
			if d.id == id {
				d.draw()
				return
			}
		}
	})
}

// autoDialogCandidates is every self-opening dialog and what says whether it
// is open. The device ask has no flag of its own until its prompt is drawn:
// the request waiting off the UI thread is what opens it.
func (a *app) autoDialogCandidates() []autoDialog {
	return []autoDialog{
		{id: dialogBreakpoint, open: func() bool { return a.bpOpen }, draw: func() { a.breakpointModal(ui.Current().Theme()) }},
		{id: dialogDeviceAsk, open: func() bool { return a.deviceAskWaiting() }, draw: func() { a.deviceAskModal(ui.Current().Theme()) }},
		{id: dialogMCPConsent, open: func() bool { return a.mcpConsent.open }, draw: func() { a.mcpConsentModal(ui.Current().Theme()) }},
		{id: dialogSaveConflict, open: func() bool { return a.conflict != nil && a.conflict.open }, draw: func() { a.saveConflictModal(ui.Current().Theme()) }},
		{id: dialogImportReport, open: func() bool { return a.importReport.open }, draw: func() { a.importReportModal(ui.Current().Theme()) }},
		{id: dialogWorkspaceTrust, open: func() bool { return a.trustAskOpen }, draw: func() { a.trustPromptModal(ui.Current().Theme()) }},
	}
}
