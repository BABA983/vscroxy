package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// consoleEntry is one row of the request workspace's Console: a sent request,
// or a line its pre-request or post-response script printed. A request row
// keeps the headers and sizes its disclosure shows, never a body.
type consoleEntry struct {
	id int
	at time.Time
	// request marks the one row per send; the rest carry kind and text.
	request         bool
	method, url     string
	status, millis  int
	outcome         string
	kind, text      string
	requestHeaders  string
	responseHeaders string
	requestSize     int
	responseSize    int
}

// consolePanel is the Console's place in the window. It is memory only: open,
// the divider's share and the chosen level last for this run, and the entries
// are capped so a long session cannot grow without bound.
type consolePanel struct {
	level    string
	seq      int
	entries  []consoleEntry
	expanded map[int]bool
}

const consoleEntryLimit = 1000

// consoleLevels are the level filter's values in menu order. An empty value is
// All logs.
var consoleLevels = []string{"", "log", "info", "warning", "error"}

func consoleLevelLabel(level string) string {
	switch level {
	case "":
		return locales.AllLogs()
	case "log":
		return locales.LogLevelLog()
	case "info":
		return locales.LogLevelInfo()
	case "warning":
		return locales.LogLevelWarning()
	default:
		return locales.LogLevelError()
	}
}

// toggleConsole opens the window's bottom panel on Console, or closes it when
// Console is already the tab in front. The footer item and the view.console
// command both come here.
func (a *app) toggleConsole() {
	b := &a.bottom
	if b.open && b.tab == bottomConsole {
		b.open = false
	} else {
		b.open, b.tab = true, bottomConsole
	}
	a.invalidate()
}

// consoleSend adds one send to the Console: its pre-request lines, the request
// row, then its post-response lines, in that order. Script variables are not
// console lines; the request row and its messages are all that is kept.
func (a *app) consoleSend(d *requestDocument, result requestResult) {
	if d == nil {
		return
	}
	p := &a.requestConsole
	now := time.Now()
	start := d.sentAt
	if start.IsZero() {
		start = now
	}
	// Script lines are stamped by when they ran around the request, not when
	// the UI happened to drain the result: a pre-request line comes at the
	// send's start, and a post-response line once the response has elapsed.
	completed := now
	if r := result.response; r != nil {
		completed = start.Add(time.Duration(max(r.Millis, 0)) * time.Millisecond)
	}
	appendMessage := func(m request.ConsoleMessage, at time.Time) {
		if m.Kind == "variable" || m.Kind == "" {
			return
		}
		p.seq++
		p.entries = append(p.entries, consoleEntry{id: p.seq, at: at, kind: m.Kind, text: m.Text})
	}
	var post []request.ConsoleMessage
	for _, m := range result.console {
		if strings.HasPrefix(m.Phase, "pre-request") {
			appendMessage(m, start)
		} else {
			post = append(post, m)
		}
	}
	entry := consoleEntry{request: true, at: d.sentAt, method: d.sent.Method, url: d.sent.URL, outcome: result.outcome}
	if entry.at.IsZero() {
		entry.at = now
	}
	if r := result.response; r != nil {
		entry.status, entry.millis = r.Status, r.Millis
		entry.requestHeaders = request.HeaderBlock(r.RequestHeader)
		entry.responseHeaders = request.HeaderBlock(r.ResponseHeader)
		entry.requestSize, entry.responseSize = r.RequestBodySize, max(r.Bytes, r.ResponseBodySize)
	} else {
		entry.requestHeaders = request.HeaderBlock(request.ParseHeaderBlock(d.sent.Headers))
		entry.requestSize = len(d.sent.Body)
	}
	p.seq++
	entry.id = p.seq
	p.entries = append(p.entries, entry)
	for _, m := range post {
		appendMessage(m, completed)
	}
	if len(p.entries) > consoleEntryLimit {
		p.entries = slices.Delete(p.entries, 0, len(p.entries)-consoleEntryLimit)
	}
}

// visibleConsoleEntries applies the level filter. Request rows are part of All
// logs; a level shows only the messages that level names.
func (a *app) visibleConsoleEntries() []consoleEntry {
	p := &a.requestConsole
	if p.level == "" {
		return p.entries
	}
	out := make([]consoleEntry, 0, len(p.entries))
	for _, e := range p.entries {
		if !e.request && e.kind == p.level {
			out = append(out, e)
		}
	}
	return out
}

// consoleView is the Console tab's rows. Its level filter, Clear, Copy and
// the panel's close live in the bottom panel's tab row.
func (a *app) consoleView(t *ui.Theme) {
	p := &a.requestConsole
	entries := a.visibleConsoleEntries()
	// TODO(mygo 1.0): .Background(t.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Background(t.Background)).Children(func() {
		if len(entries) == 0 {
			message := locales.ConsoleEmpty()
			if p.level != "" {
				message = locales.ConsoleNoLevelEntries()
			}
			uikit.Hint(message).Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL))
			return
		}
		for _, entry := range entries {
			if entry.request {
				a.consoleRequestRow(t, entry)
			} else {
				consoleMessageRow(t, entry)
			}
		}
	})
}

// consoleRequestRow is one sent request: its disclosure, method, URL, status
// and duration on one line, and its headers and sizes when open.
func (a *app) consoleRequestRow(t *ui.Theme, entry consoleEntry) {
	p := &a.requestConsole
	open := p.expanded[entry.id]
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Key(fmt.Sprintf("console-request-%d", entry.id)).Style(s.Width(s.Fill), s.MinHeight(uikit.HeightRow), s.Padding(0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Center))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if row.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Background(t.SurfaceHover)
	}
	toggle := func() {
		if p.expanded == nil {
			p.expanded = map[int]bool{}
		}
		p.expanded[entry.id] = !open
	}
	arrow := lucide.ChevronRight()
	if open {
		arrow = lucide.ChevronDown()
	}
	row.Children(func() {
		if uikit.RowIconButton(locales.ConsoleRequestDetails(),
			locales.ConsoleRequestDetails(), arrow).Clicked() {
			toggle()
		}
		consoleStamp(entry.at)
		uikit.MethodLabel(entry.method).Width(46).Shrink(0)
		uikit.Mono(entry.url).FontSize(uikit.Scaled(uikit.TextData)).Grow(1).MinWidth(0).SingleLine()
		status := strconv.Itoa(entry.status)
		ink := consoleStatusColor(entry.status, t)
		if entry.status == 0 {
			status = locales.Failed()
			ink = t.Danger
		}
		ui.Row().Style(s.Width(58), s.NoShrink(true), s.Justify(s.End)).Children(func() {
			uikit.Caption(status).FontFeatures("tnum").TextColor(ink).SingleLine()
		})
		ui.Row().Style(s.Width(88), s.NoShrink(true), s.Justify(s.End)).Children(func() {
			if entry.millis > 0 {
				uikit.Meta(fmt.Sprintf("%d ms", entry.millis)).Font(uikit.FontMono).FontFeatures("tnum").SingleLine()
			}
		})
	})
	if !open {
		return
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .PaddingStart(t.Space(uikit.SpaceL) + 20 + 92 + t.Space(uikit.SpaceS)*2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.PaddingStart(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), s.PaddingStart(t.Space(uikit.SpaceL)+20+92+t.Space(uikit.SpaceS)*2), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
		consoleHeaderBlock(t, locales.ConsoleRequestHeaders(), entry.requestHeaders)
		consoleHeaderBlock(t, locales.ConsoleResponseHeaders(), entry.responseHeaders)
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Gap(t.Space(uikit.SpaceL))).Children(func() {
			uikit.Meta(locales.RequestSize() + " · " + humanBytes(entry.requestSize))
			uikit.Meta(locales.ConsoleResponseSize() + " · " + humanBytes(entry.responseSize))
		})
	})
}

// consoleMessageRow is one script line: time, level icon, and the message,
// which wraps rather than losing its end.
func consoleMessageRow(t *ui.Theme, entry consoleEntry) {
	ink := t.Text
	var icon *ui.SVG
	switch entry.kind {
	case "warning":
		ink, icon = t.Warning, lucide.TriangleAlert()
	case "error":
		ink, icon = t.Danger, lucide.CircleAlert()
	}
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(uikit.HeightRow), s.Padding(0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Start)).Children(func() {
		// The request row's disclosure occupies this gutter, so every row's
		// timestamp starts at the same x whether or not it expands.
		ui.Box().Size(uikit.HeightRowAction, uikit.HeightRowAction).Style(s.NoShrink(true))
		consoleStamp(entry.at)
		ui.Row().Style(s.Width(14), s.NoShrink(true), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
			if icon != nil {
				// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(icon).Size(uikit.IconInline, uikit.IconInline).Style(s.TextColor(ink))
			}
		})
		// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(entry.text).Style(s.Font(uikit.FontMono), s.FontSize(uikit.Scaled(uikit.TextData)), s.TextColor(ink), s.Grow(1), s.MinWidth(0)).Selectable()
	})
}

// consoleStamp is the same-width time at every row's start.
func consoleStamp(at time.Time) {
	uikit.Meta(at.Local().Format("15:04:05.000")).Font(uikit.FontMono).FontFeatures("tnum").
		Width(92).Shrink(0).SingleLine()
}

func consoleHeaderBlock(t *ui.Theme, label, block string) {
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Start)).Children(func() {
		uikit.Meta(label).Width(112).Shrink(0).SingleLine()
		if strings.TrimSpace(block) == "" {
			uikit.Meta("—")
			return
		}
		uikit.Mono(strings.TrimRight(block, "\n")).FontSize(uikit.Scaled(uikit.TextMeta)).
			TextColor(t.TextMuted).Selectable().Grow(1).MinWidth(0)
	})
}

func consoleStatusColor(status int, t *ui.Theme) s.Color {
	switch {
	case status >= 200 && status < 300:
		return t.Success
	case status >= 300 && status < 500:
		return t.Warning
	case status >= 500:
		return t.Danger
	default:
		return uikit.Colors(t).MutedForeground
	}
}

// consoleText is the copy-all text: every entry, not only the filtered ones.
func (a *app) consoleText() string {
	var b strings.Builder
	for _, e := range a.requestConsole.entries {
		stamp := e.at.Local().Format("15:04:05.000")
		if e.request {
			status := strconv.Itoa(e.status)
			if e.status == 0 {
				status = "—"
			}
			fmt.Fprintf(&b, "%s %s %s %s %d ms\n", stamp, e.method, e.url, status, e.millis)
			continue
		}
		fmt.Fprintf(&b, "%s [%s] %s\n", stamp, e.kind, e.text)
	}
	return b.String()
}

// consolePanelActions are the Console tab's controls, at the panel tab row's
// end: the level filter, Clear and Copy all. Closing the panel is the row's
// shared action.
func (a *app) consolePanelActions() {
	c := ui.Current()
	p := &a.requestConsole
	uikit.ToolbarSelect(consoleLevelLabel(p.level), func(m *ui.Menu) {
		for _, level := range consoleLevels {
			if m.Item(consoleLevelLabel(level)).Checked(level == p.level).Chosen() {
				p.level = level
			}
		}
	}).Label(locales.ConsoleLevelFilter())
	if uikit.Tip(uikit.CompactButton(locales.Clear()).Disabled(len(p.entries) == 0), locales.Clear()).Clicked() {
		p.entries, p.expanded = nil, nil
	}
	copy := uikit.RowIconButton(locales.CopyAllLogs(), locales.CopyAllLogs(), lucide.Copy()).
		Disabled(len(p.entries) == 0)
	if uikit.Tip(copy, locales.CopyAllLogs()).Clicked() {
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		c.Services().WriteClipboard(a.consoleText())
		a.done(locales.ConsoleCopied())
	}
}
