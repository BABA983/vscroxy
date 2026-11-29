package app

// The four live session lists — WebSocket, SSE, Socket.IO and MQTT — read as
// one message log: a direction mark, the payload's first line, then the
// sequence, time and facts the protocol keeps for the event.

import (
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/fuzzy"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// eventDirection is where one stream event came from, which chooses its mark.
type eventDirection int

const (
	eventLifecycle eventDirection = iota
	eventIn
	eventOut
	eventError
)

// eventPayloadWidth is the most runes of a payload a row's first line carries
// before the line's own ellipsis takes over.
const eventPayloadWidth = 160

// eventIconOffset centers the 14-point mark on the preview's 20-point line.
const eventIconOffset = (uikit.LineBody*uikit.TextBody - uikit.IconInline) / 2

// eventMark is the leading icon and its ink for one direction.
func eventMark(t *ui.Theme, dir eventDirection) (*ui.SVG, ui.Color) {
	switch dir {
	case eventIn:
		return lucide.ArrowDownLeft(), t.Success
	case eventOut:
		// Info rather than Accent: a list may restyle Accent for its own
		// selection, which left the sent mark nearly invisible.
		return lucide.ArrowUpRight(), uikit.Colors(t).Info
	case eventError:
		return lucide.CircleAlert(), t.Danger
	default:
		return lucide.Plug(), t.TextMuted
	}
}

// eventText is a payload as a row reads it: valid UTF-8 with whitespace
// collapsed, or the first bytes in hex when the payload is binary.
func eventText(payload []byte) string {
	if utf8.Valid(payload) && !strings.ContainsRune(string(payload), 0) {
		return string(payload)
	}
	return hexPreview(string(payload), 32)
}

// eventPreview is the first line's text: the payload when there is one, the
// event's own words otherwise, with whitespace collapsed and cut at 160 runes.
func eventPreview(payload, fallback string) string {
	text := strings.Join(strings.Fields(payload), " ")
	if text == "" {
		text = strings.Join(strings.Fields(fallback), " ")
	}
	return clamp(text, eventPayloadWidth)
}

// eventRow draws one event: its direction mark, the payload's first line in
// mono, and the event's sequence, time and protocol facts in the meta line.
func eventRow(c *ui.Context, dir eventDirection, payload, fallback, meta, query string) {
	t := c.Theme()
	icon, ink := eventMark(t, dir)
	title := eventPreview(payload, fallback)
	row := ui.Row(c).FillWidth().Padding(t.Space(uikit.SpaceS), t.Space(uikit.SpaceM)).
		Gap(t.Space(uikit.SpaceM)).Radius(uikit.RadiusControl).AlignItems(ui.Start)
	row.Children(func() {
		ui.Icon(c, icon).Size(uikit.IconInline, uikit.IconInline).TextColor(ink).Shrink(0).
			Margin(eventIconOffset, 0, 0, 0)
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			eventPreviewText(c, title, fuzzyRowMatches(query, title))
			uikit.Meta(c, meta).TextColor(t.TextMuted).SingleLine()
		})
	})
}

// eventPreviewText is the row's first line: body-sized mono so payloads line
// up with the data the rest of the app shows, one line, cut at the row's end.
func eventPreviewText(c *ui.Context, text string, matches []fuzzy.Match) {
	e := ui.Text(c, text)
	if len(matches) > 0 {
		spans := paletteSpans(text, matches, paletteHighlightInk(c, true), uikit.Scaled(uikit.TextBody))
		e = ui.RichText(c, spans...).Label(text)
	}
	e.Font(uikit.FontMono).FontSize(uikit.Scaled(uikit.TextBody)).SingleLine().Ellipsis("…").
		TextColor(c.Theme().Text).MinWidth(0)
}
