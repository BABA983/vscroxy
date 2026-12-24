package app

import (
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/internal/unicodechars"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// unicodeMarkerText is a data symbol, not prose: it marks a value whose raw
// bytes contain a hidden or look-alike code point. The tip names each one.
const unicodeMarkerText = "⟨!⟩"

const unicodeTipLimit = 4

var (
	unicodeLocales  = sync.OnceValue(unicodeLocaleSet)
	unicodeOptCache sync.Map
)

func unicodeLocaleSet() map[string]bool {
	set := make(map[string]bool)
	for _, locale := range unicodechars.GetLocales() {
		set[locale] = true
	}
	return set
}

// unicodeOptions picks the confusable table from the app's language. VS Code's
// tables use lower-case tags; an app language outside those tables falls back
// to their default, as VS Code does. The result is cached by language: frames
// build many markers, and none of them write to the options.
func (a *app) unicodeOptions() unicodechars.UnicodeHighlighterOptions {
	var key, tag string
	if a.language == "" {
		tag = i18n.Locale()
		key = "locale:" + tag
	} else {
		tag = a.language
		key = "tag:" + tag
	}
	if cached, ok := unicodeOptCache.Load(key); ok {
		return cached.(unicodechars.UnicodeHighlighterOptions)
	}

	tag = strings.ToLower(tag)
	switch {
	case strings.Contains(tag, "hant"):
		tag = "zh-hant"
	case strings.HasPrefix(tag, "zh"):
		tag = "zh-hans"
	case !unicodeLocales()[tag]:
		tag = ""
	}
	var allowed []string
	if tag != "" {
		allowed = []string{tag}
	}
	options := unicodechars.UnicodeHighlighterOptions{
		AmbiguousCharacters: true,
		InvisibleCharacters: true,
		AllowedLocales:      allowed,
	}
	actual, _ := unicodeOptCache.LoadOrStore(key, options)
	return actual.(unicodechars.UnicodeHighlighterOptions)
}

// unicodeMarker flags raw wire data without changing it. Callers pass the
// model's string, never a tooltip or a wrapped display string: uikit.breakLong
// inserts U+200B for display wrapping, which is not part of the value. A
// masked value is still scanned, but its tip never repeats any of its text.
func (a *app) unicodeMarker(key, raw string, masked bool) bool {
	if raw == "" || unicodechars.IsBasicASCII(raw) {
		return false
	}
	highlights := unicodechars.ComputeUnicodeHighlights(raw, a.unicodeOptions())
	if len(highlights) == 0 {
		return false
	}

	marker := ui.Icon(warningIcon).Key(key).
		Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.Warning)).
		Label(unicodeMarkerText + " " + locales.UnicodeHint())
	a.unicodeTip(marker, raw, highlights, masked)
	return true
}

// unicodeTip uses the kit's tooltip face. Unmasked values show a RichText
// reveal view whose flagged runes are warning-tinted chips, with no bracket
// glyphs that could be mistaken for parentheses in the value. A masked value
// gets only code points, kinds and positions.
func (a *app) unicodeTip(marker ui.Element, raw string, highlights []unicodechars.Highlight, masked bool) {
	// Bare: the tip reveals the masked characters as rich text, which uikit.TipSurface styles but no uikit tip wrapper builds.
	ui.TooltipBase(marker, locales.UnicodeHint(), func(tip ui.Element) {
		unicodeTipBody(tip, raw, highlights, masked)
	})
	marker.Description(unicodeTipDescription(raw, highlights, masked))
}

// unicodeTipBody fills a tip with what the flagged characters are and, for a
// value that is not masked, the value with each of them shown as a chip.
func unicodeTipBody(tip ui.Element, raw string, highlights []unicodechars.Highlight, masked bool) {
	t := ui.Untrack(ui.Current().Theme)
	details := unicodeTipDetails(raw, highlights, masked)
	uikit.TipSurface(tip)
	tip.Children(func() {
		ui.Column().Style(s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			for _, line := range details {
				uikit.Small(line).Style(s.TextColor(s.Palette.Text))
			}
			if !masked {
				ui.Row().Style(s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Center)).Children(func() {
					uikit.Small(locales.Reveal())
					ui.Spans(unicodeRevealSpans(raw, highlights, t)).
						Label(unicodechars.Reveal(raw)).
						Style(s.LineHeight(uikit.LineSmall), s.Shrink(1), s.MinWidth(0))
				})
			}
		})
	})
}

// unicodeTipDescription is the tip's text for assistive technology.
func unicodeTipDescription(raw string, highlights []unicodechars.Highlight, masked bool) string {
	description := strings.Join(unicodeTipDetails(raw, highlights, masked), ". ")
	if !masked {
		description += ". " + locales.Reveal() + " " + unicodechars.Reveal(raw)
	}
	return description
}

// unicodeRevealSpans keeps the value's own bytes visible and replaces each
// flagged code point with a small chip labelled only U+XXXX. No bracket glyph
// is drawn, so a chip cannot be mistaken for parentheses in the value.
func unicodeRevealSpans(raw string, highlights []unicodechars.Highlight, t *ui.Theme) []ui.Span {
	plain := func(text string) ui.Span {
		return ui.Span{Text: text, Style: s.Of(s.Font(uikit.FontMono), s.FontSize(uikit.Scaled(uikit.TextSmall)), s.TextColor(s.Palette.Text))}
	}
	spans := make([]ui.Span, 0, len(highlights)*2+1)
	at := 0
	for _, highlight := range highlights {
		if highlight.Start > at {
			spans = append(spans, plain(raw[at:highlight.Start]))
		}
		chip := make([]byte, 0, 10)
		chip = fmt.Appendf(chip, "%c+%04X", 'U', highlight.CodePoint)
		spans = append(spans, ui.Span{
			Text:  string(chip),
			Style: s.Of(s.Font(uikit.FontMono), s.FontSize(uikit.Scaled(uikit.TextMeta)), s.TextColor(s.Palette.Warning), s.Background(uikit.WashStatus(s.Palette.Warning)), s.Radius(uikit.RadiusInner), s.Padding(uikit.Scaled(2), uikit.Scaled(4))),
		})
		at = highlight.End
	}
	if at < len(raw) {
		spans = append(spans, plain(raw[at:]))
	}
	return spans
}

func unicodeTipDetails(raw string, highlights []unicodechars.Highlight, masked bool) []string {
	lines := make([]string, 0, min(len(highlights), unicodeTipLimit)+1)
	for _, highlight := range highlights[:min(len(highlights), unicodeTipLimit)] {
		detail := make([]byte, 0, 64)
		detail = fmt.Appendf(detail, "%c+%04X %s", 'U', highlight.CodePoint, unicodeKindName(highlight.Kind))
		if highlight.Kind == unicodechars.HighlightAmbiguous && !masked {
			detail = fmt.Appendf(detail, " → %c+%04X", 'U', highlight.Confusable)
		}
		if masked {
			position := utf8.RuneCountInString(raw[:highlight.Start]) + 1
			detail = append(detail, ' ')
			detail = append(detail, locales.UnicodeAtCharacter(position)...)
		}
		lines = append(lines, string(detail))
	}
	if len(highlights) > unicodeTipLimit {
		lines = append(lines, "…")
	}
	return lines
}

func unicodeKindName(kind unicodechars.HighlightKind) string {
	switch kind {
	case unicodechars.HighlightInvisible:
		return locales.UnicodeInvisible()
	case unicodechars.HighlightAmbiguous:
		return locales.UnicodeAmbiguous()
	case unicodechars.HighlightNonBasicASCII:
		return locales.UnicodeNonBasicASCII()
	default:
		return ""
	}
}
