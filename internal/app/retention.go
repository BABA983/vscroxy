package app

// Retention: how much of a long capture the table keeps. Three limits, set in
// Settings → Capture, bound it: a number of requests, the memory their texts
// and messages take, and the disk their spill files take. Past any, the oldest
// requests go first; pinned ones stay. A request that goes takes its spill
// files with it, so a capture left running fills neither memory nor the disk.

import (
	"cmp"
	"net/http"
	"unsafe"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/graphql"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
)

const (
	defaultFlowLimit   = 5000
	defaultMemoryLimit = 512 // MB
	defaultDiskLimit   = 5   // GB
)

var (
	flowLimits   = []int{1000, 5000, 20000, 50000}
	memoryLimits = []int{128, 256, 512, 1024, 2048} // MB
	diskLimits   = []int{1, 2, 5, 10, 20}           // GB
)

// retained estimates the memory a flow keeps: its struct, the backing arrays
// of its strings, its parsed header maps and trailers, form and path rows,
// derived column cells, its timing trace and its WebSocket or SSE messages.
// It is called when a flow arrives or changes, never for every flow on a
// limit check, so the estimate can afford to walk one flow's headers.
func (f *flow) retained() int64 {
	n := int64(unsafe.Sizeof(flow{}))
	n += textBytes(
		f.debugKey, f.debugRun, f.method, f.scheme, f.host, f.path, f.url,
		f.reqHeaders, f.resHeaders, f.reqBody, f.reqFile, f.bodyFile,
		f.reqError, f.resBody, f.resFile, f.resError, f.resProto,
		f.kind, f.process, f.processPath, f.dns, f.hostProfile, f.color,
		f.note, f.conn.proto, f.conn.client, f.conn.proxy, f.conn.server,
		f.conn.remote, f.conn.resolved, f.conn.tls, f.conn.cipher,
		f.conn.certCN, f.conn.issuer, f.conn.certUntil, f.conn.log,
		f.conn.error, f.conn.errorStage,
	)
	n += headerMapBytes(f.reqHeader) + headerMapBytes(f.respHeader)
	if e := f.conn.security; e != nil {
		n += int64(unsafe.Sizeof(*e))
		for _, leg := range []*capture.TLSLeg{e.Client, e.Server, e.Direct} {
			if leg == nil {
				continue
			}
			n += int64(unsafe.Sizeof(*leg)) + textBytes(leg.Name, leg.Version, leg.Cipher, leg.ALPN)
			for _, cert := range leg.Chain {
				n += int64(unsafe.Sizeof(cert)) + textBytes(cert.Subject, cert.Issuer, cert.Until)
			}
		}
	}
	if h := f.conn.hello(); h != nil {
		n += int64(unsafe.Sizeof(*h)) + textBytes(h.Name, h.Protocols)
	}
	n += headerMapBytes(f.reqTrailer) + headerMapBytes(f.resTrailer)
	n += fieldRowsBytes(f.form)
	n += actionStringsBytes(f.actions)
	for path, before := range f.originals {
		n += textBytes(path, before) + 48
	}
	n += columnCellsBytes(f.columnData)
	n += timingBytes(f.timing)
	return n
}

// textBytes is the backing array of each non-empty string, as Go holds it.
func textBytes(texts ...string) int64 {
	var n int64
	for _, text := range texts {
		n += int64(len(text))
	}
	return n
}

// headerMapBytes estimates one parsed header map: its table, one entry per
// name and value, and their strings. The raw header text is counted apart.
func headerMapBytes(h http.Header) int64 {
	if len(h) == 0 {
		return 0
	}
	// A map entry holds the name string and its value slice; each value is a
	// separately allocated string. Count the entry tables, not just the text.
	n := int64(unsafe.Sizeof(http.Header{})) + 96
	for name, values := range h {
		n += int64(len(name)) + 96
		n += int64(cap(values)) * int64(unsafe.Sizeof(""))
		for _, value := range values {
			n += int64(len(value)) + 48
		}
	}
	return n
}

// fieldRowsBytes estimates a table of request rows.
func fieldRowsBytes(rows []request.Field) int64 {
	if len(rows) == 0 {
		return 0
	}
	n := int64(len(rows)) * int64(unsafe.Sizeof(request.Field{}))
	for i := range rows {
		n += textBytes(rows[i].Name, rows[i].Value, rows[i].Description, rows[i].ContentType)
	}
	return n
}

// actionStringsBytes estimates a flow's action labels.
func actionStringsBytes(actions []string) int64 {
	if len(actions) == 0 {
		return 0
	}
	n := int64(len(actions)) * int64(unsafe.Sizeof(""))
	for _, action := range actions {
		n += int64(len(action))
	}
	return n
}

// columnCellsBytes estimates the UI-derived custom column values a row keeps.
func columnCellsBytes(cells map[string]*columnCell) int64 {
	if len(cells) == 0 {
		return 0
	}
	n := int64(unsafe.Sizeof(cells)) + 64
	for name, cell := range cells {
		n += int64(len(name)) + 64
		if cell == nil {
			continue
		}
		n += int64(unsafe.Sizeof(columnCell{}))
		n += textBytes(cell.value, cell.problem)
		n += int64(cap(cell.operations)) * int64(unsafe.Sizeof(graphql.Operation{}))
	}
	return n
}

// timingBytes estimates a captured timing trace and its phase names.
func timingBytes(t *capture.Timing) int64 {
	if t == nil {
		return 0
	}
	n := int64(unsafe.Sizeof(capture.Timing{}))
	n += int64(cap(t.Phases)) * int64(unsafe.Sizeof(capture.TimingPhase{}))
	for _, phase := range t.Phases {
		n += textBytes(phase.Name, phase.Detail)
	}
	return n
}

// spilled is what a flow's bodies take in the capture's spill files: a
// spilled body's file holds all of it.
func (f *flow) spilled() int64 {
	var n int64
	if f.reqFile != "" {
		n += int64(f.reqSize)
	}
	if f.resFile != "" {
		n += int64(f.resSize)
	}
	return n
}

// messagesRetained estimates the memory a flow's kept messages take: the
// slice, one struct per message and the strings each keeps, with the payload
// it holds inline. A message's spilled file counts against the disk instead.
func messagesRetained(ms []frame) int64 {
	if len(ms) == 0 {
		return 0
	}
	n := int64(cap(ms)) * int64(unsafe.Sizeof(messageView{}))
	for i := range ms {
		m := &ms[i]
		n += textBytes(m.direction, m.kind, m.data, m.file, m.contentType, m.eventID, m.eventName)
	}
	return n
}

func messagesSpilled(ms []frame) int64 {
	var n int64
	for _, m := range ms {
		if m.file != "" {
			n += int64(m.kept)
		}
	}
	return n
}

// retainedTotal is the memory every kept flow takes, and the disk their spill
// files take.
func (a *app) retainedTotal() (memory, disk int64) {
	return a.tally.memory, a.tally.disk
}

// trimFlows drops the oldest unpinned flows while the table holds more than
// any limit and deletes their spill files. The flows before past are gone
// but for the pinned ones, and every later flow moved down by from: rows
// that point into a.flows are remapped here, and callers holding others map
// them the same way.
func (a *app) trimFlows() (from, past int) {
	defer func() {
		if past > 0 {
			a.noticeRetention()
		}
	}()
	if a.tallyStale() {
		a.recount()
	}
	maxCount := cmp.Or(a.flowLimit, defaultFlowLimit)
	maxMemory := int64(cmp.Or(a.memoryLimit, defaultMemoryLimit)) << 20
	maxDisk := int64(cmp.Or(a.diskLimit, defaultDiskLimit)) << 30
	t := &a.tally
	// The last bulk deletion's Undo keeps its rows, so they count against the
	// same limits as the live ones. Undo goes first: the rows a person is
	// reading now matter more than a snapshot of the rows they cleared.
	count := len(a.flows) + a.bulkUndo.count
	undoMemory, undoDisk := a.bulkUndo.memory, a.bulkUndo.disk
	over := func() bool {
		return count > maxCount || t.memory+undoMemory > maxMemory || t.disk+undoDisk > maxDisk
	}
	if !over() {
		return 0, 0
	}
	if a.bulkUndo.handle != nil {
		a.releaseBulkUndo()
		count, undoMemory, undoDisk = len(a.flows), 0, 0
		if !over() {
			return 0, 0
		}
	}
	var files []string
	var pinned []flow
	moved := make(map[int]int) // a kept pinned flow's old index to its new
	for ; past < len(a.flows) && over(); past++ {
		f := &a.flows[past]
		if f.pinned {
			moved[past] = len(pinned)
			pinned = append(pinned, *f)
			continue
		}
		a.count(f, -1)
		count--
		files = append(files, f.reqFile, f.resFile)
		for _, m := range a.frames[f.id] {
			files = append(files, m.file)
		}
		delete(a.frames, f.id)
	}
	// The pinned flows of the dropped stretch close it, in their order, and
	// the slice starts at them: the flows after them never move in memory.
	from = past - len(pinned)
	copy(a.flows[from:past], pinned)
	clear(a.flows[:from]) // let the dropped bodies be collected
	a.flows = a.flows[from:]
	t.base += from
	for i := range pinned {
		t.known[a.flows[i].id] = t.base + i
	}
	a.recomputeDecryptedHTTPS()
	remap := func(rows []int) []int {
		kept := rows[:0]
		for _, at := range rows {
			if at >= past {
				kept = append(kept, at-from)
			} else if n, ok := moved[at]; ok {
				kept = append(kept, n)
			}
		}
		return kept
	}
	a.visible, a.activityRows = remap(a.visible), remap(a.activityRows)
	a.rowOrderVersion++
	a.activityCounts.valid = false
	a.views.rows = len(a.visible)
	a.restoreSelection()
	a.listCounts()
	a.discardCaptureFiles(files)
	return from, past
}

// noticeRetention tells the reader once in this run that old rows left for
// the capture limits, and offers the Capture settings that change them.
func (a *app) noticeRetention() {
	if a.retentionNoticed {
		return
	}
	a.retentionNoticed = true
	a.notify(notice{level: noticeInfo,
		text: locales.RetentionTrimmedTitle(), detail: locales.RetentionTrimmedDetail(),
		action: locales.RetentionSettingsAction(),
		run: func() {
			if a.openCaptureSettings != nil {
				a.openCaptureSettings()
				return
			}
			a.openSettings(int(settingsCapture))
			a.invalidate()
		},
	})
}
