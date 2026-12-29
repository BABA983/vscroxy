package app

// The last session is a VS Code-style restart: the live capture is saved in
// the sessions folder with the ordinary session format, and settings keep
// only the small state that says which session to open and where the person
// left the workbench. The capture file is read on a worker after startup, so
// a long capture does not hold the first frame while its bodies are decoded.

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

const (
	lastSessionFile = "last-session.json"
	lastPageLive    = "live"
	lastPageSession = "session"
)

// lastSessionState is the UI state around the capture snapshot. Filters and
// the split's layout also live in the regular settings fields; these are the
// parts that follow a particular session: its rows' identity, its open
// session tabs and the inspector's window.
type lastSessionState struct {
	Capture           string            `json:"capture,omitempty"`
	Captures          []string          `json:"captures,omitempty"`
	Active            string            `json:"active,omitempty"`
	Page              string            `json:"page,omitempty"`
	Views             []lastSessionView `json:"views,omitempty"`
	Focus             int               `json:"focus,omitzero"`
	InspectorDetached bool              `json:"inspectorDetached,omitzero"`
	InspectorFlowID   int               `json:"inspectorFlowID,omitzero"`
}

type lastSessionView struct {
	ID         int                `json:"id,omitzero"`
	Name       string             `json:"name,omitempty"`
	Preset     string             `json:"preset,omitempty"`
	Conditions savedCaptureFilter `json:"conditions"`
	PickedID   int                `json:"pickedID,omitzero"`
	Chosen     []int              `json:"chosen,omitempty"`
}

// lastSessionReader is the worker's read. Tests replace it to hold the read
// open and show that the table starts before the capture bodies are parsed.
var lastSessionReader = readSessionFile

// lastSessionRestore is one pending read. The worker writes file and err,
// then closes done; checkpoint runs on the UI thread and applies them once.
type lastSessionRestore struct {
	state lastSessionState
	done  chan struct{}
	file  sessionFile
	err   error
}

func sameRestoreChoice(x, y *bool) bool {
	if x == nil || y == nil {
		return x == nil && y == nil
	}
	return *x == *y
}

func sameLastSession(x, y lastSessionState) bool {
	if x.Capture != y.Capture || x.Active != y.Active || x.Page != y.Page ||
		x.Focus != y.Focus || x.InspectorDetached != y.InspectorDetached ||
		x.InspectorFlowID != y.InspectorFlowID || !slices.Equal(x.Captures, y.Captures) ||
		len(x.Views) != len(y.Views) {
		return false
	}
	for i := range x.Views {
		v, w := x.Views[i], y.Views[i]
		if v.ID != w.ID || v.Name != w.Name || v.Preset != w.Preset ||
			v.PickedID != w.PickedID || v.Conditions != w.Conditions || !slices.Equal(v.Chosen, w.Chosen) {
			return false
		}
	}
	return true
}

func (a *app) lastSessionPath() string {
	if a.sessions.dir == "" {
		return ""
	}
	return filepath.Join(a.sessions.dir, lastSessionFile)
}

// lastSessionState reads the small part of the state from the app itself.
// currentSettings calls it on every layout write, so the snapshot's name
// stays the one the last save chose rather than changing underneath it.
func (a *app) lastSessionState() lastSessionState {
	state := lastSessionState{
		Capture:           a.lastCapture,
		Active:            a.sessions.active,
		Focus:             a.views.focus,
		InspectorDetached: a.inspectorDetached,
		Page:              lastPageLive,
	}
	if a.page == pageSession {
		state.Page = lastPageSession
	}
	for _, item := range a.sessions.items {
		if item.open {
			state.Captures = append(state.Captures, item.key)
		}
	}
	for _, view := range a.views.groupViews() {
		if view == nil {
			continue
		}
		conditions := view.savedFilter()
		var chosen []int
		if view.chosen != nil {
			chosen = view.chosen.Keys()
		}
		state.Views = append(state.Views, lastSessionView{
			ID: view.id, Name: view.name, Preset: view.preset,
			Conditions: conditions, PickedID: view.pickedID, Chosen: chosen,
		})
	}
	if f, ok := a.current(); ok {
		state.InspectorFlowID = f.id
	}
	return state
}

// setRestoreLastSession is the one place the switch changes the setting.
// Opting out discards the snapshot at once, so the captured traffic does not
// stay on disk until the next launch.
func (a *app) setRestoreLastSession(on bool) {
	a.restoreLastSession = on
	if !on {
		a.clearLastSession()
	}
}

// clearLastSession removes the snapshot after an opt-out and clears the small
// state that pointed at it. A file this version refuses to read is left for
// its owner: neither corruption nor a newer version makes it disposable.
func (a *app) clearLastSession() {
	path := a.lastSessionPath()
	a.lastCapture = ""
	if path == "" {
		return
	}
	if _, err := readSessionFile(path); err != nil {
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		a.fail(locales.LastSessionNotSaved(), err)
	}
}

// saveLastSession uses the ordinary session format without keeping backup
// copies of bodies, headers and cookies on every quit.
func (a *app) saveLastSession() {
	if !a.restoreLastSession {
		a.clearLastSession()
		return
	}
	// A quit before the first restore finishes must not replace the saved
	// capture with the still-empty table.
	if a.lastSessionPath() == "" || a.lastSessionRestore != nil {
		return
	}
	flows, frames := a.snapshot()
	file, err := restartSnapshot(flows, frames, maxSessionBytes)
	if err == nil {
		err = writeSessionFile(a.lastSessionPath(), file)
	}
	if err != nil {
		a.fail(locales.LastSessionNotSaved(), err)
		a.lastCapture = ""
		return
	}
	a.lastCapture = lastSessionFile
}

// Count encoded exchanges, including escaped text, binary data and frames.
// Read one exchange at a time so a large spill directory never has to fit in
// memory. Selection is by priority, but restoration stays in capture order.
func restartSnapshot(flows []flow, frames map[int][]frame, limit int) (sessionFile, error) {
	file := sessionFile{Version: store.Version, Title: locales.RestoreLastSession(), Created: time.Now(), Frames: map[int][]sessionFrameData{}}
	remaining := limit - 1024 // title, timestamp, optional notice and JSON delimiters
	kept := make(map[int]sessionFlow)
	for _, priority := range []bool{true, false} {
		for i := len(flows) - 1; i >= 0 && remaining > 0; i-- {
			f := &flows[i]
			if (f.pinned || f.note != "" || f.color != "" || f.strike) != priority {
				continue
			}
			if f.spilled()+messagesSpilled(frames[f.id]) > int64(remaining) {
				continue
			}
			one, err := sessionForSave(context.Background(), flows[i:i+1], map[int][]frame{f.id: frames[f.id]}, false)
			if err != nil {
				continue
			}
			data, err := json.Marshal(one)
			if err != nil {
				return sessionFile{}, err
			}
			if len(data) <= remaining {
				remaining -= len(data)
				kept[i] = one.Flows[0]
				if messages := one.Frames[f.id]; len(messages) != 0 {
					file.Frames[f.id] = messages
				}
			}
		}
	}
	for i := range flows {
		if row, ok := kept[i]; ok {
			file.Flows = append(file.Flows, row)
		}
	}
	if len(file.Flows) < len(flows) {
		file.Notes = locales.LastSessionShortened(fmt.Sprint(len(file.Flows)), fmt.Sprint(len(flows)))
	}
	return file, nil
}

// prepareLastSessionRestore starts the capture read after the session folder
// has been indexed. Nothing here touches the table: the worker keeps the
// decoded file until the UI applies it.
func (a *app) prepareLastSessionRestore() {
	state := a.saved.LastSession
	a.lastCapture = state.Capture
	if !a.restoreLastSession || a.settingsLoadErr != nil {
		return
	}
	// A previous failed save may already have cleared the pointer. Check
	// that file for damage too, without restoring stale traffic.
	if state.Capture == "" {
		if _, err := os.Stat(a.lastSessionPath()); err != nil {
			return
		}
	}
	r := &lastSessionRestore{state: state, done: make(chan struct{})}
	a.lastSessionRestore = r
	a.captureIDsReady = make(chan struct{})
	if state.Capture != "" && state.Capture != lastSessionFile {
		r.err = errors.New(locales.ProblemLastSessionFile(state.Capture))
		close(r.done)
		return
	}
	path, read := a.lastSessionPath(), lastSessionReader
	go guarded(func() {
		r.file, r.err = read(path)
		close(r.done)
		a.invalidate()
	})
}

// Older builds could write snapshots larger than the reader accepts. For
// these, recognize only our writer's leading version marker without loading
// the entire file. Leave unknown and future formats in place.
func canMoveSnapshot(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if info.Size() <= maxSessionBytes {
		return true
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	const prefix = `{"version":1,`
	var buf [len(prefix)]byte
	_, err = io.ReadFull(f, buf[:])
	return err == nil && string(buf[:]) == prefix
}

// checkpointLastSession applies a finished read on the UI thread, once.
func (a *app) checkpointLastSession() {
	r := a.lastSessionRestore
	if r == nil {
		return
	}
	select {
	case <-r.done:
	default:
		return
	}
	a.lastSessionRestore = nil
	defer close(a.captureIDsReady)
	if r.err != nil {
		path := a.lastSessionPath()
		var pathErr *os.PathError
		if (r.state.Capture == lastSessionFile || r.state.Capture == "") &&
			!errors.Is(r.err, store.ErrNewer) && !errors.As(r.err, &pathErr) && canMoveSnapshot(path) {
			aside := path + ".damaged-" + time.Now().Format("20060102-150405.000000000")
			if err := os.Rename(path, aside); err != nil {
				r.err = errors.Join(r.err, err)
			} else {
				r.err = fmt.Errorf("%w. %s", r.err, locales.LastSessionMoved(aside))
			}
		}
		a.fail(locales.LastSessionNotRestored(), r.err)
		return
	}
	if r.state.Capture == "" || !a.restoreLastSession {
		return
	}
	high := 0
	for _, f := range r.file.Flows {
		high = max(high, f.ID, f.ReplayOf)
	}
	a.srv.ReserveIDs(high)
	a.applyLastSession(r.state, r.file)
	if r.file.Notes != "" {
		a.warn(r.file.Notes)
	}
}

func (a *app) applyLastSession(state lastSessionState, file sessionFile) {
	flows, frames := file.tables()
	for i := range flows {
		flows[i].restored = true
	}
	a.replaceSession(flows, frames)
	a.restoreSessionTabs(state)
	a.restoreLastSessionViews(state)
	// Reopening a workspace replaces the empty first-run guide with the
	// table, even when the saved capture had no rows.
	a.guide = false
	if state.Page == lastPageSession && a.sessions.active != "" && a.sessions.current() != nil {
		a.openPageTab(pageSession, tabOpen{})
		a.regionOpen("sessions").Set(true)
	} else if k := a.tabsGroup().active().kind; k != pageRequest && k != pageAPI && k != pageSettings {
		// A request or contract the open tabs brought back stays in front,
		// as does Settings opened while the session loaded; the capture
		// loads behind it.
		a.openPageTab(pageLive, tabOpen{})
	}
	a.restoreInspector(state)
	a.invalidate()
}

// restoreSessionTabs reopens the saved captures that were tabs at quit. The
// files keep loading through the normal session worker, so the live table
// never waits for another session's payload.
func (a *app) restoreSessionTabs(state lastSessionState) {
	s := &a.sessions
	for _, key := range state.Captures {
		i := sliceIndexSession(s.items, key)
		if i < 0 {
			continue
		}
		item := s.items[i]
		item.open = true
		a.loadSessionTab(item)
	}
	if i := sliceIndexSession(s.items, state.Active); i >= 0 && state.Active != "" {
		item := s.items[i]
		item.open, s.active = true, state.Active
		a.loadSessionTab(item)
	}
}

func sliceIndexSession(items []*savedSession, key string) int {
	for i, item := range items {
		if item.key == key {
			return i
		}
	}
	return -1
}

// restoreLastSessionViews applies the conditions, rows and picked exchange
// saved for each open group. A saved group's id may differ from the id the new
// session generated, so state.Views is matched by group order, not by label.
func (a *app) restoreLastSessionViews(state lastSessionState) {
	if len(state.Views) == 0 {
		return
	}
	filters := make([]savedCaptureFilter, 0, len(state.Views))
	for _, saved := range state.Views {
		filter := saved.Conditions
		filter.Name = fmt.Sprint(saved.ID)
		filters = append(filters, filter)
	}
	// Settings already restored the same split on a normal launch. Reuse
	// those groups instead of making another view for the second slot.
	if len(a.views.groupViews()) != len(filters) {
		a.views.restoreWorkbench(a, filters, state.Focus)
	} else {
		for i, view := range a.views.groupViews() {
			view.captureConditions = conditionsFromFilter(filters[i], view.captureConditions.sort)
			view.body, view.dirty = filters[i].Body, true
		}
		focus := min(max(state.Focus, 0), len(filters)-1)
		a.views.focus = focus
		a.views.active = a.views.index(a.views.viewByID(a.views.groups[focus]))
		a.views.bindGroupFields(a, a.views.activeView())
	}
	views := a.views.groupViews()
	available := make(map[int]bool, len(a.flows))
	for _, f := range a.flows {
		available[f.id] = true
	}
	for i, saved := range state.Views {
		if i >= len(views) || views[i] == nil {
			continue
		}
		view := views[i]
		// Rebuild this group's rows from its own conditions before mapping
		// the saved id to a row: the app mirrors one group at a time. Give
		// each group its own array so a rebuild cannot write through a
		// slice the other group still holds.
		view.visible = slices.Clone(view.visible)
		a.views.rebuildOne(a, view)
		if a.views.activeView() == view {
			// The focused group owns the app's mirrored fields after the
			// rebuild; write them back to the group before saving its pick.
			a.views.captureGroupFields(a, view)
		}
		view.picked, view.pickedID = -1, saved.PickedID
		for row, at := range view.visible {
			if a.flows[at].id == saved.PickedID {
				view.picked = row
				break
			}
		}
		if view.picked < 0 {
			view.pickedID = 0
		}
		chosen := ui.NewSet[int]()
		for _, id := range saved.Chosen {
			if available[id] {
				chosen.Add(id)
			}
		}
		if view.pickedID != 0 && chosen.Len() == 0 {
			chosen.Add(view.pickedID)
		}
		view.chosen = chosen
	}
	focus := min(max(state.Focus, 0), len(a.views.groups)-1)
	if view := a.views.viewByID(a.views.groups[focus]); view != nil {
		a.views.bindGroupFields(a, view)
		a.visible, a.chosen = slices.Clone(view.visible), cloneSelection(view.chosen)
		a.picked, a.pickedID = view.picked, view.pickedID
	}
}

// restoreInspector opens a detached inspector only when the exchange it was
// showing is still here. Saved captures can still be loading, so that part
// is decided once they have landed (see checkpointInspectorRestore).
func (a *app) restoreInspector(state lastSessionState) {
	if !state.InspectorDetached {
		return
	}
	if a.exchangeRestored(state.InspectorFlowID) {
		a.openInspectorWindow()
		return
	}
	if a.savedSessionLoading() {
		a.pendingInspector = &state
		return
	}
	a.warn(locales.InspectorNotRestored())
}

func (a *app) exchangeRestored(id int) bool {
	if id == 0 {
		return false
	}
	if slices.ContainsFunc(a.flows, func(f flow) bool { return f.id == id }) {
		return true
	}
	for _, item := range a.sessions.items {
		if !item.open || !item.loaded {
			continue
		}
		if slices.ContainsFunc(item.data.Flows, func(f sessionFlow) bool { return f.ID == id }) {
			return true
		}
	}
	return false
}

func (a *app) savedSessionLoading() bool {
	for _, item := range a.sessions.items {
		if item.open && item.path != "" && !item.loaded && item.saveErr == "" {
			return true
		}
	}
	return false
}

// checkpointInspectorRestore finishes the part of the restore that depends
// on background session loads. It runs after checkpointSessions in each
// frame, when loaded flags are current.
func (a *app) checkpointInspectorRestore() {
	state := a.pendingInspector
	if state == nil || a.savedSessionLoading() {
		return
	}
	a.pendingInspector = nil
	if a.exchangeRestored(state.InspectorFlowID) {
		a.openInspectorWindow()
		return
	}
	a.warn(locales.InspectorNotRestored())
}
