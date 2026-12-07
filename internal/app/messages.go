package app

// The Messages tab: what a WebSocket or SSE flow carried, message by message.
//
// The capture keeps the whole of each message, spilling a long one to disk, and
// numbers the messages of a flow so a loss shows as a gap. The tab keeps a
// bounded window of them per flow, searches and filters it, and shows the
// chosen message in full. Everything here takes what it needs as an argument:
// the app, the flow and the pane's own state, never a field the app may not
// have yet.

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"github.com/baba983/vscroxy/internal/uikit"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/lifecycle"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// maxMessages is the newest messages a flow keeps inline. Older messages
	// stay in the list with their payloads spilled to the capture's disk
	// directory, so a long stream keeps more than a screenful without growing
	// memory without limit.
	maxMessages = 200
	// maxMessagesKept bounds one flow's list, inline and spilled together.
	// Past it the oldest messages leave the list and their files are removed;
	// the gap in sequence numbers still shows the loss.
	maxMessagesKept = 2000
	// maxPreview is how many characters of a message a row of the list shows.
	maxPreview = 160
	// maxMessageText bounds what the detail lays out as text: a message longer
	// than this shows its head, and the line above says so, because a pane that
	// laid out megabytes of glyphs every frame would stall the window.
	maxMessageText = 64 << 10
)

// messageView is one WebSocket message or SSE event: what the list shows, what
// the detail pane inspects and what a session saves. The capture keeps the
// whole message, so a view holds its head and the file that has the rest.
type messageView struct {
	// seq is the message's place in the flow, from 1. A gap in the sequence
	// numbers is a message the capture's queue or the window here dropped.
	seq         int
	direction   string // "out" for client to server, "in" for server to client
	kind        string // "text", "binary", a WebSocket control type, or "event"
	data        string // the message, or its head when file holds the rest
	file        string // the spill file the capture wrote for a long message
	size        int    // the message's length in bytes
	kept        int    // how many bytes of it are here, inline or in file
	contentType string // the flow's response Content-Type, for messageType
	at          time.Time
	eventID     string // SSE "id"
	eventName   string // SSE "event", "message" when it had none
}

// frame is a message as the app keeps it: the table's state holds
// map[int][]frame, one list per WebSocket or SSE flow, which is the name the
// rest of the app already gives a message.
type frame = messageView

// messageViewOf turns a message the capture published into what the pane shows.
func messageViewOf(fr capture.Frame) messageView {
	return messageView{
		seq:       fr.Seq,
		direction: fr.Direction,
		kind:      fr.Kind,
		data:      fr.Data,
		file:      fr.File,
		size:      fr.Size,
		kept:      fr.Kept,
		at:        fr.At,
		eventID:   fr.EventID,
		eventName: fr.EventName,
	}
}

// addFrame files a message the capture published under its flow.
func (a *app) addFrame(ev capture.FrameEvent) {
	if a.frames == nil {
		a.frames = make(map[int][]frame)
	}
	old := a.frames[ev.FlowID]
	memory, disk := messagesRetained(old), messagesSpilled(old) // appendMessage may reuse old
	if drop := len(old) + 1 - maxMessagesKept; drop > 0 {
		for _, m := range old[:min(drop, len(old))] {
			removeMessageFile(m.file)
		}
	}
	list := a.spillMessages(ev.FlowID, appendMessage(old, ev))
	a.frames[ev.FlowID] = list
	if _, ok := a.tally.known[ev.FlowID]; ok {
		a.tally.memory += messagesRetained(list) - memory
		a.tally.disk += messagesSpilled(list) - disk
		maxDisk := int64(cmp.Or(a.diskLimit, defaultDiskLimit)) << 30
		maxMemory := int64(cmp.Or(a.memoryLimit, defaultMemoryLimit)) << 20
		if a.tally.disk > maxDisk || a.tally.memory > maxMemory {
			a.trimFlows()
		}
	}
}

// spillMessages writes the payloads of messages older than the inline window
// to the capture's spill directory. The list keeps their metadata and a short
// preview, so a long stream stays searchable and its older messages readable
// without holding every payload in memory. A message the capture already
// spilled keeps its file; only its inline head is shortened.
func (a *app) spillMessages(flowID int, list []messageView) []messageView {
	if a.srv == nil || a.srv.BodyDir() == "" || len(list) <= maxMessages {
		return list
	}
	maxDisk := int64(cmp.Or(a.diskLimit, defaultDiskLimit)) << 30
	// Messages arrive one at a time, so only the one that just left the
	// inline window needs a file; earlier ones were handled on their turn.
	first := max(0, len(list)-maxMessages-1)
	for i := first; i < len(list)-maxMessages; i++ {
		m := &list[i]
		if m.file != "" {
			if len(m.data) > maxPreview {
				m.data = m.data[:maxPreview]
			}
			continue
		}
		if m.data == "" || m.size == 0 {
			continue
		}
		// Do not push the session past its disk budget; the flow trimmer
		// makes room by dropping the oldest flows.
		if a.tally.disk+int64(len(m.data)) > maxDisk {
			continue
		}
		path := filepath.Join(a.srv.BodyDir(), fmt.Sprintf("message-%d-%d.bin", flowID, m.seq))
		if err := os.WriteFile(path, []byte(m.data), 0o600); err != nil {
			continue
		}
		m.file, m.kept = path, len(m.data)
		if len(m.data) > maxPreview {
			m.data = m.data[:maxPreview]
		}
	}
	return list
}

func removeMessageFile(file string) {
	if file != "" {
		_ = os.Remove(file)
	}
}

// appendMessage adds a message to a flow's window, keeping the newest
// maxMessages: the ones it drops stay counted, because their sequence numbers
// are gone from the list and the gap says how many.
func appendMessage(list []messageView, ev capture.FrameEvent) []messageView {
	list = append(list, messageViewOf(ev.Frame))
	if over := len(list) - maxMessagesKept; over > 0 {
		list = slices.Delete(list, 0, over)
	}
	return list
}

// messagesDropped counts the messages of a flow that are not in its window: a
// full queue in the capture and the end of the window here both leave gaps in
// the sequence numbers, and a session keeps them.
func messagesDropped(list []messageView) int {
	dropped, prev := 0, 0
	for _, m := range list {
		if m.seq <= 0 {
			continue // a message from a session that numbered none
		}
		if prev == 0 {
			dropped += m.seq - 1
		} else if m.seq > prev+1 {
			dropped += m.seq - prev - 1
		}
		prev = m.seq
	}
	return dropped
}

// messagesNote says what a flow's window holds and what it does not, so a
// bounded capture never hides a loss.
func messagesNote(list []messageView) string {
	if len(list) == 0 {
		return ""
	}
	note := locales.MessagesCount(len(list))
	if len(list) == 1 {
		note = locales.N1Message()
	}
	if dropped := messagesDropped(list); dropped > 0 {
		note += locales.DroppedSuffix(dropped)
	}
	return note
}

// note is the header's line about the list: how many of the kept messages the
// search and the filter show, and how many the window does not hold at all.
func (p *messagePanel) note(list, visible []messageView) string {
	note := messagesNote(list)
	if len(visible) == len(list) {
		return note
	}
	return locales.CountOfTotal(len(visible), note)
}

// payload is the whole retained message: what the capture kept inline, or what
// it wrote to the spill file when the message was longer than the preview.
func (m messageView) payload() string {
	if m.file == "" {
		return m.data
	}
	data, err := os.ReadFile(m.file)
	if err != nil {
		// The capture is gone and took its spill directory with it: the head
		// is all that is left.
		return m.data
	}
	return string(data)
}

// cut is how many bytes of the message are not here, 0 when all of it is.
func (m messageView) cut() int {
	return max(m.size-max(m.kept, len(m.data)), 0)
}

// binary reports whether the message reads better as bytes than as text.
func (m messageView) binary() bool {
	return strings.HasSuffix(m.kind, "binary") || !utf8.ValidString(m.data) || strings.ContainsRune(m.data, 0)
}

// label names the message in the list: its kind, or the name of the SSE event
// it is, which the row's tooltip spells out with the event's id.
func (m messageView) label() string {
	if m.kind == "event" {
		return cmp.Or(m.eventName, "event")
	}
	return m.kind
}

// kindLine names the message for a tooltip: what it is, and the name and id an
// SSE event carries.
func (m messageView) kindLine() string {
	parts := []string{m.kind}
	if m.eventName != "" {
		parts = append(parts, "event "+m.eventName)
	}
	if m.eventID != "" {
		parts = append(parts, "id "+m.eventID)
	}
	return strings.Join(parts, " · ")
}

// arrow points the way the message went.
func (m messageView) arrow() string {
	if m.direction == "in" {
		return "←"
	}
	return "→"
}

// directionLabel says the way the message went in words.
func (m messageView) directionLabel() string {
	if m.direction == "in" {
		return "server → client"
	}
	return "client → server"
}

// stamp is when the message crossed the proxy, to the millisecond.
func (m messageView) stamp() string {
	if m.at.IsZero() {
		return ""
	}
	return m.at.Format("15:04:05.000")
}

// headline is the first line of the detail: which message, which way, how long.
func (m messageView) headline() string {
	place := "message"
	if m.seq > 0 {
		place = fmt.Sprintf("#%d", m.seq)
	}
	parts := []string{place, m.arrow(), m.label(), humanBytes(m.size)}
	if stamp := m.stamp(); stamp != "" {
		parts = append(parts, stamp)
	}
	return strings.Join(parts, " · ")
}

// meta is the line under the headline: the direction, what an SSE event says
// about itself, and how much of a long message is here.
func (m messageView) meta() string {
	parts := []string{m.directionLabel()}
	if m.eventName != "" {
		parts = append(parts, "event "+m.eventName)
	}
	if m.eventID != "" {
		parts = append(parts, "id "+m.eventID)
	}
	if cut := m.cut(); cut > 0 {
		parts = append(parts, fmt.Sprintf("%s kept of %s", humanBytes(m.kept), humanBytes(m.size)))
	}
	if m.file != "" {
		parts = append(parts, "spilled to "+shortenHome(m.file))
	}
	return strings.Join(parts, " · ")
}

// preview is the message on one line, as a row of the list shows it: its text,
// cut at maxPreview characters, or its first bytes in hex when it is binary.
func (m messageView) preview() string {
	if m.binary() {
		return hexPreview(m.data, 32)
	}
	line := strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(m.data)
	if runes := []rune(line); len(runes) > maxPreview {
		return string(runes[:maxPreview]) + "…"
	}
	return line
}

// searchText is what a search reads: the head of the message, which is all of
// it unless it was spilled, and the names an SSE event carries.
func (m messageView) searchText() string {
	return m.direction + " " + m.kind + " " + m.eventName + " " + m.eventID + " " + m.data
}

// row draws one message in the list.
func (m messageView) row() {
	c := ui.Current()
	t := c.Theme()
	// Direction is a hue, not a verdict: what went out is blue, what came
	// back is the socket's teal. Green stays for a pass or a recording.
	color := uikit.Colors(t).Info
	if m.direction == "in" {
		color = uikit.Colors(t).Socket
	}
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceM)), s.MinHeight(uikit.HeightRow), s.Align(s.Center)).Children(func() {
		uikit.Body(m.arrow()).TextColor(color).Width(uikit.IconInline)
		muted := s.Palette.TextMuted
		uikit.Caption(m.stamp()).FontFeatures("tnum").TextColor(muted).Width(80).SingleLine()
		label := uikit.Caption(m.label()).TextColor(muted).Width(52).SingleLine()
		uikit.Tip(label, m.kindLine())
		preview := uikit.DataBody(m.preview()).
			TextColor(s.Palette.Text).SingleLine().Grow(1)
		uikit.Tip(preview, m.preview())
		uikit.Caption(humanBytes(m.size)).FontFeatures("tnum").TextColor(muted).Width(48).SingleLine()
	})
}

// detail draws the chosen message in full: what it is, how much of it the
// capture kept, and the message itself as text or as bytes. It takes the app
// and the flow it belongs to, so nothing here reads a field of the app that
// the caller did not pass.
func (m messageView) detail(a *app, f flow, p *messagePanel) {
	c := ui.Current()
	t := c.Theme()
	payload := p.payload(f, m)
	if p.modeFor != m.seq {
		// The mode follows the message: bytes open as hex, text as text.
		p.modeFor = m.seq
		if m.binary() {
			p.mode = 1
		} else {
			p.mode = 0
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.MinHeight(uikit.HeightControl), s.Align(s.Center)).Children(func() {
			uikit.Tip(uikit.DataBody(m.headline()).FontFeatures("tnum").TextColor(s.Palette.Text).
				SingleLine().Grow(1), m.headline())
			if uikit.SecondaryButton(locales.Copy()).Clicked() {
				// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
				c.Services().WriteClipboard(payload)
				a.done(locales.CopiedMessage(m.label(), humanBytes(len(payload))))
			}
		})
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
			modes := []string{optionLabel("Text"), optionLabel("Hex")}
			if kind := strings.TrimPrefix(m.kind, "dropped "); f.kind == "ws" && (kind == "text" || kind == "binary") {
				modes = append(modes, "Protobuf")
			}
			uikit.Segmented(&p.mode, modes...).Label(locales.ShowAs())
			uikit.Tip(uikit.Meta(m.meta()).SingleLine().Grow(1), m.meta())
		})
		ui.Divider()
		if p.loadedError != "" {
			uikit.Callout(uikit.CalloutDanger, locales.PayloadUnavailable(p.loadedError), nil).
				Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL))
		}
		if p.mode == 2 {
			a.protobuf.url = f.url
			m.contentType = f.bodyContentType(true)
			a.protobuf.message(a, fmt.Sprintf("capture:%d:%d", f.id, m.seq), m)
			return
		}
		if len(payload) == 0 {
			uikit.Hint(locales.EmptyMessage()).Padding(t.Space(uikit.SpaceL))
			return
		}
		if p.mode == 1 {
			m.hexView(payload)
			return
		}
		m.textView(payload)
	})
}

// textView shows the message as text, indented when it is JSON, cut at
// maxMessageText so a huge message cannot stall the window.
func (m messageView) textView(payload string) {
	c := ui.Current()
	t := c.Theme()
	text, ok := indentJSON(payload)
	if !ok {
		text = payload
	}
	if len(text) > maxMessageText {
		cut := text[:maxMessageText]
		// Cut at a line, so no character is split and no half line shows.
		if i := strings.LastIndexByte(cut, '\n'); i > 0 {
			cut = cut[:i]
		}
		text = cut + "\n\n" + locales.ShowingFirstOf(humanBytes(maxMessageText), humanBytes(len(text)))
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(t.Space(uikit.SpaceL))).Children(func() {
		uikit.DataBody(text).TextColor(s.Palette.Text)
	})
}

// hexView shows the message as bytes, so a binary message reads without being
// mangled into text.
func (m messageView) hexView(payload string) {
	c := ui.Current()
	t := c.Theme()
	ui.List(nil, (len(payload)+15)/16, func(i int) {
		uikit.DataMeta(hexLine(payload, i)).
			TextColor(s.Palette.Text).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)).SingleLine()
	}).Style(s.Grow(1))
}

// hexPreview is the first bytes of a binary message as hex, as a row shows it.
func hexPreview(data string, limit int) string {
	n := min(len(data), limit)
	parts := make([]string, 0, n+1)
	for i := range n {
		parts = append(parts, fmt.Sprintf("%02x", data[i]))
	}
	if len(data) > n {
		parts = append(parts, "…")
	}
	return strings.Join(parts, " ")
}

// indentJSON indents a message that is JSON, so a payload sent on one line
// reads; it reports false for text that is not JSON.
func indentJSON(text string) (string, bool) {
	out, err := jsontext.AppendFormat(nil, []byte(text), jsontext.WithIndent("  "))
	if err != nil {
		return "", false
	}
	return string(out), true
}

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// messagePanel is the Messages tab's state: the search, the direction filter,
// the chosen message and the mode its detail reads in. The app holds one and
// passes it to the pane, so the pane keeps its place without the message
// methods reaching into the app.
type messagePanel struct {
	// flowID is the flow the state belongs to; a new flow starts clean.
	flowID     int
	query      string
	direction  int // 0 all, 1 server to client, 2 client to server
	selected   int // the row chosen, an index into the filtered list
	follow     bool
	mode       int // 0 text, 1 hex
	modeFor    int
	split      float32
	rowHeight  float32
	panes      ui.Handle
	list       ui.ListState
	paused     bool
	frozen     []messageView
	exportOpen bool

	// loaded caches the chosen message's payload, so a spilled one is read
	// once rather than every frame.
	loadedFlow  int
	loadedSeq   int
	loaded      string
	loadedError string

	searchCache   bodyCache
	searchPending map[int]bool
	searchResults chan bodyResult
	searchContext context.Context
	searchCancel  context.CancelFunc
	// searchStop holds the current search. Starting another one cancels the
	// earlier context before any worker for the new query begins.
	searchStop lifecycle.MutableDisposable
}

// view draws the Messages tab for one flow: the search and direction filter,
// the messages kept, and the chosen one in full.
func (p *messagePanel) view(a *app, f flow, list []messageView) {
	c := ui.Current()
	t := c.Theme()
	// The search stops with the view that started it, rather than the window
	// guessing from the inspector's state which view is showing.
	// TODO(mygo 1.0): OnUnmount is gone: call ui.OnCleanup(fn) in the component
	defer ui.Box().Size(0, 0).OnUnmount(p.stopSearch)
	if p.flowID != f.id {
		p.stopSearch()
		p.flowID = f.id
		p.query = ""
		p.direction = 0
		p.follow = true
		p.modeFor = 0
		p.loadedSeq = 0
		p.paused, p.frozen, p.exportOpen = false, nil, false
	}
	if p.split <= 0 {
		p.split = 360
	}
	f.streamEnd = a.streamEnd(f)
	if f.live && f.streamEnd.At.IsZero() && a.srv != nil {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(250 * time.Millisecond)
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL), 0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
		state := locales.EndNotObserved()
		if !f.live {
			state = locales.HistoricalNoEnd()
		}
		if !f.streamEnd.At.IsZero() {
			state = locales.EndedAt(f.streamEnd.At.Format("15:04:05.000"))
		}
		if !f.at.IsZero() {
			state = locales.StartedAt(f.at.Format("15:04:05.000"), state)
		}
		uikit.Tip(uikit.Meta(state).FontFeatures("tnum").Grow(1).SingleLine(), locales.EngineNoCloseCodes(state))
		pauseLabel := locales.PauseView()
		if p.paused {
			pauseLabel = locales.ResumeView()
		}
		if uikit.SecondaryButton(pauseLabel).Clicked() {
			p.paused = !p.paused
			if p.paused {
				p.frozen = slices.Clone(list)
				p.follow = false
			} else {
				p.frozen = nil
				p.follow = true
			}
		}
		if uikit.SecondaryButton(locales.ExportMessages()).Clicked() {
			p.exportOpen = true
		}
	})
	if p.paused {
		newer := 0
		if len(list) > 0 {
			newer = list[len(list)-1].seq
		}
		if len(p.frozen) > 0 {
			newer -= p.frozen[len(p.frozen)-1].seq
		}
		note := locales.PausedViewNote(max(newer, 0))
		uikit.Tip(uikit.Meta(note).FontFeatures("tnum").
			Background(uikit.Colors(t).Window).Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)).SingleLine(), note)
		list = p.frozen
	}
	// The search and the direction filter are built first: they change what
	// the list shows, and the line after them reads it.
	var visible []messageView
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceM)), s.Align(s.Center)).Children(func() {
		// Bare: the search reads Changed() on its input to follow the stream, which uikit.SearchField's row does not expose.
		// TODO(mygo 1.0): ui.SearchField takes a signal in 1.0, not a pointer: keep p.query in a *ui.Signal and pass it
		search := ui.SearchField(&p.query).Placeholder(locales.SearchMessagesPlaceholder()).Label(locales.SearchMessages()).
			Style(s.Width(180), s.Height(uikit.HeightRow), s.Radius(uikit.RadiusControl))
		uikit.Tip(search, locales.SearchesMetadataAndTheFull())
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		if search.Changed() {
			p.follow = true
		}
		if uikit.Segmented(&p.direction, locales.All(), locales.InText(), locales.Out()).Label(locales.Direction()).Changed() {
			p.follow = true
		}
		p.searchMessages(a, list)
		visible = p.matching(list)
		note := p.note(list, visible)
		if !p.paused {
			last := 0
			if len(list) > 0 {
				last = list[len(list)-1].seq
			}
			if lost := f.streamEnd.Messages - last; lost > 0 {
				note += locales.LostAtEnd(lost)
			}
		}
		if len(p.searchPending) > 0 {
			note = locales.SearchingIn(note)
			// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
			c.After(100 * time.Millisecond)
		}
		if n := len(p.searchCache.errs); n > 0 {
			note += locales.PayloadsUnreadable(n)
		}
		uikit.Tip(uikit.Meta(note).FontFeatures("tnum").SingleLine(), note)
		ui.Spacer()
		if !p.follow && uikit.SecondaryButton(locales.Latest()).Clicked() {
			p.follow = true
		}
	})
	ui.Divider()
	if p.follow && len(visible) > 0 {
		p.selected = len(visible) - 1
	}
	p.selected = min(max(p.selected, 0), max(len(visible)-1, 0))
	panes, position := uikit.Split, &p.split
	if width := p.panes.Bounds().W; width > 0 && width < 640 {
		panes, position = uikit.SplitVertical, &p.rowHeight
		if p.rowHeight == 0 {
			p.rowHeight = 120
		}
	}
	panes(position, func() {
		p.list.Key = func(i int) any {
			if seq := visible[i].seq; seq > 0 {
				return seq
			}
			return i
		}
		p.list.Selected = &p.selected
		p.list.FollowEnd = p.follow
		p.list.Label = func(i int) string { return visible[i].label() + ": " + visible[i].preview() }
		rows := uikit.DataListIndexed(&p.list, len(visible), func(i int) {
			visible[i].row()
		}).Grow(1)
		if rows.Changed() {
			// A row was chosen: the list stays where the person put it.
			p.follow = false
		}
		rows.Children(func() {
			if len(visible) == 0 {
				text := locales.NoMessageMatches()
				if len(list) == 0 {
					text = locales.NoMessagesRetained()
				}
				uikit.Hint(text).Padding(t.Space(uikit.SpaceXL))
			}
		})
	}, func() {
		if len(visible) == 0 {
			uikit.Hint(locales.ChooseAMessageToSee()).Padding(t.Space(uikit.SpaceXL))
			return
		}
		// List remaps a disappeared selected key to -1 during filtering.
		if p.selected < 0 || p.selected >= len(visible) {
			p.selected = len(visible) - 1
		}
		visible[p.selected].detail(a, f, p)
	}).Bind(&p.panes).Grow(1)
	if p.exportOpen {
		p.exportModal(a, f, list, visible)
	}
}

func (a *app) streamEnd(f flow) capture.StreamEnd {
	if f.live && a.srv != nil && (f.kind == "ws" || f.kind == "sse") {
		return a.srv.StreamEnd(f.id)
	}
	return f.streamEnd
}

type messageExport struct {
	Version     int               `json:"version"`
	URL         string            `json:"url"`
	Protocol    string            `json:"protocol"`
	StartedAt   time.Time         `json:"startedAt,omitzero"`
	End         capture.StreamEnd `json:"end,omitzero"`
	Paused      bool              `json:"paused"`
	Query       string            `json:"query"`
	Direction   string            `json:"direction"`
	Retained    int               `json:"retained"`
	NotRetained int               `json:"notRetained"`
	Messages    []exportMessage   `json:"messages"`
}

type exportMessage struct {
	sessionFrameData
	Kept  int    `json:"kept"`
	Error string `json:"error,omitempty"`
}

// write reads spill files off the UI thread. Missing bytes remain explicit,
// and binary payloads use the same lossless representation as saved sessions.
func (e messageExport) write(path string, list []messageView) error {
	e.Version = 1
	e.Messages = make([]exportMessage, 0, len(list))
	for _, m := range list {
		data, problem := m.data, ""
		if m.file != "" {
			payload, err := os.ReadFile(m.file)
			if err != nil {
				problem = err.Error()
			} else {
				data = string(payload)
			}
		}
		if len(data) < m.size && problem == "" {
			problem = "payload retention limit or incomplete spill file"
		}
		saved := exportMessage{
			Seq: m.seq, Direction: m.direction, Kind: m.kind,
			Data: data, Size: m.size, At: m.at, EventID: m.eventID, EventName: m.eventName,
			Kept: len(data), Error: problem,
		}
		if !utf8.ValidString(data) {
			saved.Payload, saved.Data = []byte(data), ""
		}
		e.Messages = append(e.Messages, saved)
	}
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return store.WriteFile(path, append(data, '\n'))
}

func (p *messagePanel) exportModal(a *app, f flow, list, visible []messageView) {
	c := ui.Current()
	uikit.Modal(&p.exportOpen, locales.ExportRetainedMessages(), func() {
		// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(470), s.Gap(c.Theme().Space(uikit.SpaceL))).Children(func() {
			uikit.DialogTitle(locales.ExportRetainedMessages())
			uikit.Body(locales.ExportMessagesNote(len(visible), len(list)))
			uikit.Callout(uikit.CalloutDanger, locales.PayloadsAndUrlsCanContain(), nil)
			// TODO(mygo 1.0): .Gap(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Gap(c.Theme().Space(uikit.SpaceM)), s.Justify(s.End)).Children(func() {
				if uikit.SecondaryButton(locales.Cancel()).Clicked() {
					p.exportOpen = false
				}
				if uikit.PrimaryButton(locales.SaveMessagesJson()).Disabled(len(p.searchPending) > 0).Clicked() {
					archive := messageExport{
						URL: f.url, Protocol: f.kind, StartedAt: f.at, End: f.streamEnd,
						Paused: p.paused, Query: p.query, Direction: []string{"all", "in", "out"}[p.direction],
						Retained: len(list), NotRetained: messagesDropped(list),
					}
					if !p.paused {
						last := 0
						if len(list) > 0 {
							last = list[len(list)-1].seq
						}
						archive.NotRetained += max(f.streamEnd.Messages-last, 0)
					}
					chosen := slices.Clone(visible)
					p.exportOpen = false
					go guarded(func() {
						path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
							Title: locales.ExportRetainedMessages(), DefaultPath: brand.Name + "-messages.json",
							Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
						})
						if err != nil || path == "" {
							return
						}
						if err := archive.write(path, chosen); err != nil {
							a.fail(locales.MessageExport(), err)
							return
						}
						a.done(locales.ExportedMessages(len(chosen)))
					})
				}
			})
		})
	})
}

// matching lists the messages the search and the direction filter keep, in the
// order they arrived.
func (p *messagePanel) matching(list []messageView) []messageView {
	query := strings.ToLower(strings.TrimSpace(p.query))
	out := make([]messageView, 0, len(list))
	for _, m := range list {
		switch p.direction {
		case 1:
			if m.direction != "in" {
				continue
			}
		case 2:
			if m.direction != "out" {
				continue
			}
		}
		if query != "" && !strings.Contains(strings.ToLower(m.searchText()), query) && !(p.searchCache.query == query && p.searchCache.matches[m.seq]) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// payload reads the chosen message once: a long one lives in the spill file
// the capture wrote, and reading it every frame would work the disk for a
// still window.
func (p *messagePanel) payload(f flow, m messageView) string {
	if p.loadedFlow != f.id || p.loadedSeq != m.seq {
		p.loadedFlow, p.loadedSeq, p.loaded = f.id, m.seq, m.payload()
		p.loadedError = ""
		if m.file != "" && len(p.loaded) < m.kept {
			p.loadedError = "the spill file is missing or incomplete"
		}
	}
	return p.loaded
}

func (p *messagePanel) stopSearch() {
	p.searchStop.Clear()
	if p.searchCancel != nil {
		p.searchCancel()
	}
	p.searchCancel, p.searchResults, p.searchPending = nil, nil, nil
}

// Search spill files lazily with at most four outstanding reads. Caches stay
// bounded to the visible retention window even on a long-running live stream.
func (p *messagePanel) searchMessages(a *app, list []messageView) {
	query := strings.ToLower(strings.TrimSpace(p.query))
	if p.searchCache.query != query || p.searchResults == nil {
		p.stopSearch()
		p.searchCache = bodyCache{query: query, matches: make(map[int]bool), errs: make(map[int]string)}
		p.searchContext, p.searchCancel = context.WithCancel(context.Background())
		p.searchStop.Set(lifecycle.ToDisposable(p.searchCancel))
		p.searchResults = make(chan bodyResult, bodyWorkers)
		p.searchPending = make(map[int]bool)
	}
	for len(p.searchResults) > 0 {
		r := <-p.searchResults
		delete(p.searchPending, r.id)
		p.searchCache.matches[r.id] = r.matched
		if r.err != "" {
			p.searchCache.errs[r.id] = r.err
		}
	}
	live := make(map[int]bool, len(list))
	for _, m := range list {
		live[m.seq] = true
	}
	maps.DeleteFunc(p.searchCache.matches, func(id int, _ bool) bool { return !live[id] })
	maps.DeleteFunc(p.searchCache.errs, func(id int, _ string) bool { return !live[id] })
	if query == "" {
		return
	}
	for _, m := range list {
		if len(p.searchPending) >= bodyWorkers {
			break
		}
		_, known := p.searchCache.matches[m.seq]
		if m.file == "" || known || p.searchPending[m.seq] || strings.Contains(strings.ToLower(m.searchText()), query) {
			continue
		}
		p.searchPending[m.seq] = true
		ctx, results := p.searchContext, p.searchResults
		go guarded(func() {
			matched, err := bodySideContains(ctx, m.data, m.file, m.kept, query, bodyChunk)
			if ctx.Err() != nil {
				return
			}
			r := bodyResult{id: m.seq, matched: matched}
			if err != nil {
				r.err = err.Error()
			}
			results <- r
			a.invalidate()
		})
	}
}
