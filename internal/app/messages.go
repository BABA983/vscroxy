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
		return locales.DirectionIn()
	}
	return locales.DirectionOut()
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
	parts := []string{place, m.arrow(), m.label(), messageBytes(m.size)}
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
	// Direction is a hue, not a verdict: what went out is blue, what came
	// back is the socket's teal. Green stays for a pass or a recording.
	color := uikit.P.Info
	if m.direction == "in" {
		color = uikit.P.Socket
	}
	ui.Row().Style(s.Gap(uikit.SpaceM), s.Padding(uikit.SpaceXS, uikit.SpaceM), s.MinHeight(uikit.HeightRow), s.Align(s.Center)).Children(func() {
		uikit.Body(m.arrow()).Style(s.TextColor(color), s.Width(uikit.IconInline))
		uikit.Caption(m.stamp()).Style(s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted), s.Width(80), s.SingleLine(true))
		label := uikit.Caption(m.label()).Style(s.TextColor(s.Palette.TextMuted), s.Width(52), s.SingleLine(true))
		uikit.Tip(label, m.kindLine())
		preview := uikit.DataBody(m.preview()).Style(s.TextColor(s.Palette.Text), s.SingleLine(true), s.Grow(1))
		uikit.Tip(preview, m.preview())
		uikit.Caption(messageBytes(m.size)).Style(s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted), s.Width(48), s.SingleLine(true))
	})
}

// detail draws the chosen message in full: what it is, how much of it the
// capture kept, and the message itself as text or as bytes. It takes the app
// and the flow it belongs to, so nothing here reads a field of the app that
// the caller did not pass.
func (m messageView) detail(a *app, f flow, p *messagePanel) {
	c := ui.Current()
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
	mode := bindField(&p.mode)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(s.Padding(uikit.SpaceXS, uikit.SpaceL), s.Gap(uikit.SpaceM), s.MinHeight(uikit.HeightControl), s.Align(s.Center)).Children(func() {
			uikit.Tip(uikit.DataBody(m.headline()).Style(s.FontFeatures("tnum"), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Grow(1)), m.headline())
			uikit.IconButton(locales.Copy(), locales.Copy(), copyIcon).OnClick(act(func() {
				c.WriteClipboard(payload)
				a.done(locales.CopiedMessage(m.label(), humanBytes(len(payload))))
			}))
		})
		ui.Row().Style(s.Padding(0, uikit.SpaceL, uikit.SpaceM, uikit.SpaceL), s.Gap(uikit.SpaceM), s.Align(s.Center)).Children(func() {
			modes := []string{optionLabel("Text"), optionLabel("Hex")}
			if kind := strings.TrimPrefix(m.kind, "dropped "); f.kind == "ws" && (kind == "text" || kind == "binary") {
				modes = append(modes, "Protobuf")
			}
			uikit.Segmented(mode, modes...).Label(locales.ShowAs())
			uikit.Tip(uikit.Meta(m.meta()).Style(s.SingleLine(true), s.Grow(1)), m.meta())
		})
		ui.Divider()
		if p.loadedError != "" {
			uikit.Callout(uikit.CalloutDanger, locales.PayloadUnavailable(p.loadedError), nil).
				Style(s.Padding(uikit.SpaceXS, uikit.SpaceL))
		}
		ui.DynamicOn(observeField(&p.mode).Get, func(mode int) {
			if mode == 2 {
				a.protobuf.url = f.url
				m.contentType = f.bodyContentType(true)
				a.protobuf.message(a, fmt.Sprintf("capture:%d:%d", f.id, m.seq), m)
				return
			}
			if len(payload) == 0 {
				uikit.Hint(locales.EmptyMessage()).Style(s.Padding(uikit.SpaceL))
				return
			}
			if mode == 1 {
				m.hexView(payload)
				return
			}
			m.textView(payload)
		})
	})
}

// textView shows the message as text, indented when it is JSON, cut at
// maxMessageText so a huge message cannot stall the window.
func (m messageView) textView(payload string) {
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
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(uikit.SpaceL)).Children(func() {
		uikit.DataBody(text).Style(s.TextColor(s.Palette.Text))
	})
}

// hexView shows the message as bytes, so a binary message reads without being
// mangled into text.
func (m messageView) hexView(payload string) {
	uikit.DataListIndexed((len(payload)+15)/16, func(i int) {
		uikit.DataMeta(hexLine(payload, i)).
			Style(s.TextColor(s.Palette.Text), s.Padding(uikit.SpaceXS, uikit.SpaceL), s.SingleLine(true))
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

// messagePanel is the Messages tab's state: the search, the direction filter,
// the chosen message and the mode its detail reads in. The app holds one and
// passes it to the pane, so the pane keeps its place without the message
// methods reaching into the app.
type messagePanel struct {
	// flowID is the flow the state belongs to; a new flow starts clean.
	flowID    int
	query     string
	direction int // 0 all, 1 server to client, 2 client to server
	selected  int // the row chosen, an index into the filtered list
	follow    bool
	mode      int // 0 text, 1 hex
	modeFor   int
	split     float32
	rowHeight float32
	// vertical says the two panes stack because the pane is narrow; the
	// split's own width sets it after a layout.
	vertical   bool
	panes      ui.Element
	paused     bool
	frozen     []messageView
	frozenEnd  capture.StreamEnd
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
}

// view draws the Messages tab for one flow: the search and direction filter,
// the messages kept, and the chosen one in full. Its caller makes it again
// when the flow or its messages change, so the list it is given is current.
func (p *messagePanel) view(a *app, f flow, list []messageView) {
	// The table stores completion time. The panel and its export label the
	// start, including when a finished SSE row is reopened.
	if f.kind == "sse" {
		f.at = f.waterfallStart()
	}
	// The search stops with the view that started it, rather than the window
	// guessing from the inspector's state which view is showing.
	ui.OnCleanup(p.stopSearch)
	if p.flowID != f.id {
		p.stopSearch()
		p.flowID = f.id
		p.query = ""
		p.direction = 0
		p.follow = true
		p.modeFor = 0
		p.loadedSeq = 0
		p.paused, p.frozen, p.exportOpen = false, nil, false
		p.vertical = false
	}
	if p.split <= 0 {
		p.split = 360
	}
	if p.rowHeight <= 0 {
		p.rowHeight = 120
	}
	bar := ui.Row().Style(s.Padding(uikit.SpaceXS, uikit.SpaceL, 0, uikit.SpaceL), s.Gap(uikit.SpaceM), s.Align(s.Center))
	barSize := a.workbench.layoutSize(bar.Size())
	bar.Children(func() {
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
		uikit.Tip(uikit.Meta(state).Style(s.FontFeatures("tnum"), s.Grow(1), s.SingleLine(true)), locales.EngineNoCloseCodes(state))
		ui.DynamicOn(observeField(&p.paused).Get, func(paused bool) {
			pauseLabel, icon := locales.PauseView(), pauseIcon
			if paused {
				pauseLabel, icon = locales.ResumeView(), resumeIcon
			}
			uikit.SecondaryButton(pauseLabel, icon).OnClick(act(func() {
				p.paused = !p.paused
				if p.paused {
					p.frozen = slices.Clone(list)
					p.frozenEnd = f.streamEnd
					p.follow = false
				} else {
					p.frozen = nil
					p.follow = true
				}
			}))
		})
		paneAction(func() bool { return barSize.Get().Width < uikit.Scaled(480) }, locales.ExportMessages(), exportIcon, func() {
			p.exportOpen = true
		})
	})
	ui.Show(observeField(&p.paused), func() {
		note := derive(func() string {
			newer := 0
			if len(list) > 0 {
				newer = list[len(list)-1].seq
			}
			if len(p.frozen) > 0 {
				newer -= p.frozen[len(p.frozen)-1].seq
			}
			return locales.PausedViewNote(max(newer, 0))
		}).Get

		uikit.Tip(uikit.Meta(note).Style(s.FontFeatures("tnum"), s.Background(uikit.P.Window), s.SingleLine(true), s.Padding(uikit.SpaceXS, uikit.SpaceL)), note)
	})
	// The search and the direction filter are built first: they change what
	// the list shows, and the line after them reads it.
	query := bindField(&p.query)
	ui.Watch(query.Get, func(value, before string) {
		if value != before {
			p.follow = true
		}
	})
	direction := bindField(&p.direction)
	ui.Watch(direction.Get, func(value, before int) {
		if value != before {
			p.follow = true
			changed()
		}
	})
	ui.Row().Style(s.Padding(uikit.SpaceM, uikit.SpaceL), s.Gap(uikit.SpaceM), s.Align(s.Center)).Children(func() {
		search := uikit.SearchField(query, locales.SearchMessages(), locales.SearchMessagesPlaceholder()).
			Style(s.Width(180), s.Height(uikit.HeightRow), s.Radius(uikit.RadiusControl))
		uikit.Tip(search, locales.SearchesMetadataAndTheFull())
		uikit.Segmented(direction, locales.All(), locales.InText(), locales.Out()).Label(locales.Direction())
	})
	// The body is made again when the filters, the pause or the messages
	// change, never when the chosen message does: the search keeps its focus
	// while the list and the detail follow it.
	type messageBody struct {
		flow      int
		count     int
		last      int
		query     string
		direction int
		paused    bool
		// found counts the search's answers, so a reply that arrives while
		// the query is unchanged makes the body again and shows it.
		found int
	}
	shape := derive(func() messageBody {
		body := messageBody{flow: p.flowID, count: len(list), query: p.query, direction: p.direction, paused: p.paused,
			found: len(p.searchCache.matches) + len(p.searchCache.errs)}
		if len(list) > 0 {
			body.last = list[len(list)-1].seq
		}
		return body
	})

	// The frame around the split keeps its size across a remake of what it
	// holds, so a narrow pane's orientation is decided once.
	frame := ui.Column().Style(s.Grow(1), s.Shrink(0), s.Width(s.Fill)).Ref(&p.panes)
	frameSize := p.panes.Size()
	ui.Watch(frameSize.Get, func(size, before ui.Size) {
		vertical := size.Width > 0 && size.Width < 640
		if vertical != p.vertical {
			p.vertical = vertical
			changed()
		}
	})
	frame.Children(func() {
		ui.DynamicOn(shape.Get, func(shape messageBody) {
			current := list
			end := f.streamEnd
			if p.paused {
				current = p.frozen
				end = p.frozenEnd
			}
			stats := streamSummary(current, end)
			if id := f.reqHeader.Get("Last-Event-ID"); f.kind == "sse" && id != "" {
				stats.controls = strings.TrimPrefix(stats.controls+" · Last-Event-ID: "+clamp(id, 40), " · ")
			}
			streamChart(stats, f.kind == "sse")
			visible := p.matching(current)
			p.searchMessages(a, current)
			if p.follow && len(visible) > 0 {
				p.selected = len(visible) - 1
			}
			p.selected = min(max(p.selected, 0), max(len(visible)-1, 0))
			note := p.note(current, visible)
			if !p.paused {
				last := 0
				if len(current) > 0 {
					last = current[len(current)-1].seq
				}
				if lost := f.streamEnd.Messages - last; lost > 0 {
					note += locales.LostAtEnd(lost)
				}
			}
			if len(p.searchPending) > 0 {
				note = locales.SearchingIn(note)
			}
			if n := len(p.searchCache.errs); n > 0 {
				note += locales.PayloadsUnreadable(n)
			}
			ui.Row().Style(s.MinHeight(uikit.HeightRow), s.Padding(0, uikit.SpaceL), s.Gap(uikit.SpaceM), s.Align(s.Center)).Children(func() {
				uikit.Tip(uikit.Meta(note).Style(s.FontFeatures("tnum"), s.SingleLine(true)), note)
				ui.Spacer()
				ui.Show(observeValue(func() bool { return !p.follow }), func() {
					uikit.CompactButton(locales.Latest(), followIcon).OnClick(act(func() {
						p.follow = true
					}))
				})
			})
			ui.Divider()
			vertical := observeField(&p.vertical)
			ui.DynamicOn(vertical.Get, func(vertical bool) {
				first := func() {
					if len(visible) == 0 {
						text := locales.NoMessageMatches()
						if len(current) == 0 {
							text = locales.NoMessagesRetained()
						}
						uikit.Hint(text).Style(s.Padding(uikit.SpaceXL))
						return
					}
					selected := ui.NewSignal(p.selected)
					ui.Watch(selected.Get, func(value, before int) {
						if value == before {
							return
						}
						p.selected = value
						p.follow = false
						changed()
					})
					rows := uikit.DataListIndexed(len(visible), func(i int) {
						visible[i].row()
					}).Select(selected).RowLabel(func(i int) string {
						return visible[i].label() + ": " + visible[i].preview()
					}).Style(s.Grow(1))
					if p.follow {
						rows.FollowEnd()
					}
				}
				second := func() {
					ui.DynamicOn(observeField(&p.selected).Get, func(i int) {
						if i < 0 || i >= len(visible) {
							uikit.Hint(locales.ChooseAMessageToSee()).Style(s.Padding(uikit.SpaceXL))
							return
						}
						visible[i].detail(a, f, p)
					})
				}
				if vertical {
					uikit.SplitVertical(bindField(&p.rowHeight), first, second).Style(uikit.FillHeight(2 * fillListHeight))
				} else {
					uikit.Split(bindField(&p.split), first, second).Style(uikit.FillHeight(fillListHeight))
				}
			})
		})
	})
	p.exportModal(a, f, list)
}

// The initial SSE row ends at header publication. Move its end forward
// exactly once, preserving the original start and time to first byte.
func (a *app) finishSSE(f *flow) bool {
	if f.kind != "sse" || !f.live || !f.streamEnd.At.IsZero() {
		return false
	}
	end := a.streamEnd(*f)
	if end.At.IsZero() || f.at.IsZero() {
		return false
	}
	f.millis += max(0, int(end.At.Sub(f.at).Milliseconds()))
	f.download = max(0, f.millis-f.wait)
	f.at, f.streamEnd = end.At, end
	return true
}

func (a *app) streamEnd(f flow) capture.StreamEnd {
	if f.streamEnd.At.IsZero() && f.live && a.srv != nil && (f.kind == "ws" || f.kind == "sse") {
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

func (p *messagePanel) exportModal(a *app, f flow, list []messageView) {
	// A paused panel exports the window it shows, as the dialog says.
	if p.paused {
		list = p.frozen
	}
	open := bindField(&p.exportOpen)
	uikit.Modal(open, locales.ExportRetainedMessages(), func() {
		visible := p.matching(list)
		ui.Column().Style(s.Width(470), s.Gap(uikit.SpaceL)).Children(func() {
			uikit.DialogTitle(locales.ExportRetainedMessages())
			uikit.Body(locales.ExportMessagesNote(len(visible), len(list)))
			uikit.Callout(uikit.CalloutDanger, locales.PayloadsAndUrlsCanContain(), nil)
			uikit.DialogNotice()
			ui.Row().Style(s.Gap(uikit.SpaceM), s.Justify(s.End)).Children(func() {
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
				uikit.PrimaryButton(locales.SaveMessagesJson(), saveIcon).Disabled(observeValue(func() bool { return len(p.searchPending) > 0 }).Get).OnClick(act(func() {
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
					open.Set(false)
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
				}))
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
	if p.searchCancel != nil {
		p.searchCancel()
	}
	p.searchCancel, p.searchResults, p.searchPending = nil, nil, nil
}

// drainSearch takes what the search's workers read. It runs before each tick
// the tab schedules, and at the top of searchMessages for a request body that
// changed under its tab.
func (p *messagePanel) drainSearch() {
	for p.searchResults != nil && len(p.searchResults) > 0 {
		r := <-p.searchResults
		delete(p.searchPending, r.id)
		p.searchCache.matches[r.id] = r.matched
		if r.err != "" {
			p.searchCache.errs[r.id] = r.err
		}
	}
}

// Search spill files lazily with at most four outstanding reads. Caches stay
// bounded to the visible retention window even on a long-running live stream.
func (p *messagePanel) searchMessages(a *app, list []messageView) {
	query := strings.ToLower(strings.TrimSpace(p.query))
	if p.searchCache.query != query || p.searchResults == nil {
		p.stopSearch()
		p.searchCache = bodyCache{query: query, matches: make(map[int]bool), errs: make(map[int]string)}
		p.searchContext, p.searchCancel = context.WithCancel(context.Background())
		p.searchResults = make(chan bodyResult, bodyWorkers)
		p.searchPending = make(map[int]bool)
	}
	p.drainSearch()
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
			a.workerReady(messageSearchReady)
		})
	}
}

// messageCount is how many messages a live session shows. What it no longer
// keeps joins the count only once something is gone.
func messageCount(kept, evicted int) string {
	if evicted == 0 {
		return locales.MessagesCount(kept)
	}
	return locales.RetainedEvicted(kept, evicted)
}
