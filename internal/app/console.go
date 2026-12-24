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
	b := a.bottomPanel()
	if b.tab.Peek() == bottomConsole {
		b.close()
	} else {
		b.tab.Set(bottomConsole)
	}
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
	ui.ScrollView().TrackScroll(bodyScrollState(&a.bottom.scroll[bottomConsole])).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		// The rows are the log, filtered; an empty log says why it is empty.
		ui.Show(derive(func() bool { return len(a.visibleConsoleEntries()) == 0 }), func() {
			uikit.Hint(derive(func() string {
				if p.level != "" {
					return locales.ConsoleNoLevelEntries()
				}
				return locales.ConsoleEmpty()
			}).Get).Style(s.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL)))
		})
		ui.For(collectionValues(func() []consoleEntry { return a.visibleConsoleEntries() }), func(e consoleEntry) int { return e.id }, func(entry consoleEntry) {
			if entry.request {
				a.consoleRequestRow(t, entry)
			} else {
				consoleMessageRow(t, entry)
			}
		})
	})
}

// consoleOpen reports whether one request row shows its headers.
func (a *app) consoleOpen(id int) bool {
	return a.requestConsole.expanded[id]
}

// consoleRequestRow is one sent request: its disclosure, method, URL, status
// and duration on one line, and its headers and sizes when open.
func (a *app) consoleRequestRow(t *ui.Theme, entry consoleEntry) {
	p := &a.requestConsole
	row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(uikit.HeightRow), s.Padding(0, t.Space(uikit.SpaceL)),
		s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Center), s.Hover(s.Background(uikit.WashHover)))
	toggle := func() {
		if p.expanded == nil {
			p.expanded = map[int]bool{}
		}
		p.expanded[entry.id] = !p.expanded[entry.id]
	}
	row.Children(func() {
		// The arrow turns with the row; a changed arrow is a new button.
		ui.DynamicOn(derive(func() bool { return a.consoleOpen(entry.id) }).Get, func(open bool) {
			arrow := lucide.ChevronRight()
			if open {
				arrow = lucide.ChevronDown()
			}
			uikit.RowIconButton(locales.ConsoleRequestDetails(), locales.ConsoleRequestDetails(), arrow).OnClick(act(toggle))
		})
		consoleStamp(entry.at)
		uikit.MethodLabel(entry.method).Style(s.Width(46), s.NoShrink(true))
		uikit.Mono(entry.url).Style(s.FontSize(uikit.Scaled(uikit.TextData)), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		status := strconv.Itoa(entry.status)
		ink := consoleStatusColor(entry.status, t)
		if entry.status == 0 {
			status = locales.Failed()
			ink = s.Palette.Danger
		}
		ui.Row().Style(s.Width(58), s.NoShrink(true), s.Justify(s.End)).Children(func() {
			uikit.Caption(status).Style(s.FontFeatures("tnum"), s.TextColor(ink), s.SingleLine(true))
		})
		ui.Row().Style(s.Width(88), s.NoShrink(true), s.Justify(s.End)).Children(func() {
			if entry.millis > 0 {
				uikit.Meta(fmt.Sprintf("%d ms", entry.millis)).Style(s.Font(uikit.FontMono), s.FontFeatures("tnum"), s.SingleLine(true))
			}
		})
	})
	ui.Show(derive(func() bool { return a.consoleOpen(entry.id) }), func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)),
			s.PaddingStart(t.Space(uikit.SpaceL)+20+92+t.Space(uikit.SpaceS)*2), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			consoleHeaderBlock(t, locales.ConsoleRequestHeaders(), entry.requestHeaders)
			consoleHeaderBlock(t, locales.ConsoleResponseHeaders(), entry.responseHeaders)
			ui.Row().Style(s.Gap(t.Space(uikit.SpaceL))).Children(func() {
				uikit.Meta(locales.RequestSize() + " · " + humanBytes(entry.requestSize))
				uikit.Meta(locales.ConsoleResponseSize() + " · " + humanBytes(entry.responseSize))
			})
		})
	})
}

// consoleMessageRow is one script line: time, level icon, and the message,
// which wraps rather than losing its end.
func consoleMessageRow(t *ui.Theme, entry consoleEntry) {
	ink := s.Palette.Text
	var icon *ui.SVG
	switch entry.kind {
	case "warning":
		ink, icon = s.Palette.Warning, lucide.TriangleAlert()
	case "error":
		ink, icon = s.Palette.Danger, lucide.CircleAlert()
	}
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(uikit.HeightRow), s.Padding(0, t.Space(uikit.SpaceL)),
		s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Start)).Children(func() {
		// The request row's disclosure occupies this gutter, so every row's
		// timestamp starts at the same x whether or not it expands.
		ui.Box().Style(s.Width(uikit.HeightRowAction), s.Height(uikit.HeightRowAction), s.NoShrink(true))
		consoleStamp(entry.at)
		ui.Row().Style(s.Width(14), s.NoShrink(true), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
			if icon != nil {
				ui.Icon(icon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(ink))
			}
		})
		ui.Text(entry.text).Style(s.Font(uikit.FontMono), s.FontSize(uikit.Scaled(uikit.TextData)), s.TextColor(ink),
			s.Grow(1), s.MinWidth(0)).Selectable()
	})
}

// consoleStamp is the same-width time at every row's start.
func consoleStamp(at time.Time) {
	uikit.Meta(at.Local().Format("15:04:05.000")).Style(s.Font(uikit.FontMono), s.FontFeatures("tnum"),
		s.Width(92), s.NoShrink(true), s.SingleLine(true))
}

func consoleHeaderBlock(t *ui.Theme, label, block string) {
	ui.Row().Style(s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Start)).Children(func() {
		uikit.Meta(label).Style(s.Width(112), s.NoShrink(true), s.SingleLine(true))
		if strings.TrimSpace(block) == "" {
			uikit.Meta("—")
			return
		}
		uikit.Mono(strings.TrimRight(block, "\n")).Style(s.FontSize(uikit.Scaled(uikit.TextMeta)),
			s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0)).Selectable()
	})
}

func consoleStatusColor(status int, t *ui.Theme) s.Color {
	switch {
	case status >= 200 && status < 300:
		return s.Palette.Success
	case status >= 300 && status < 500:
		return s.Palette.Warning
	case status >= 500:
		return s.Palette.Danger
	default:
		return uikit.P.MutedForeground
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
	p := &a.requestConsole
	uikit.ToolbarSelect(derive(func() string { return consoleLevelLabel(p.level) }).Get, func(m *ui.Menu) {
		for _, level := range consoleLevels {
			l := level
			m.Item(consoleLevelLabel(level)).Checked(level == p.level).OnClick(act(func() { p.level = l }))
		}
	}).Label(locales.ConsoleLevelFilter())
	uikit.Tip(uikit.CompactButton(locales.Clear()), locales.Clear()).
		Disabled(observeValue(func() bool { return len(p.entries) == 0 }).Get).
		OnClick(act(func() { p.entries, p.expanded = nil, nil }))
	copy := uikit.RowIconButton(locales.CopyAllLogs(), locales.CopyAllLogs(), lucide.Copy()).
		Disabled(observeValue(func() bool { return len(p.entries) == 0 }).Get)
	uikit.Tip(copy, locales.CopyAllLogs()).OnClick(act(func() {
		ui.Current().WriteClipboard(a.consoleText())
		a.done(locales.ConsoleCopied())
	}))
}
