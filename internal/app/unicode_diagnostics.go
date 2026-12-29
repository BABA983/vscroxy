package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/internal/unicodechars"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

const unicodeDiagnosticSource = "unicode"

// unicodeHighlights is the app's flag set for editable and wire text. VS Code's
// confusable decision already follows allowedLocales and suppresses a look-alike
// inside a word made only of other non-ASCII characters; separate invisible
// pass keeps a zero-width or format character visible as a problem even inside
// such a word, where VS Code's shared word rule would otherwise hide it.
func (a *app) unicodeHighlights(text string) []unicodechars.Highlight {
	if text == "" || unicodechars.IsBasicASCII(text) {
		return nil
	}
	options := a.unicodeOptions()
	confusables := unicodechars.ComputeUnicodeHighlights(text, unicodechars.UnicodeHighlighterOptions{
		AmbiguousCharacters: true,
		AllowedLocales:      options.AllowedLocales,
	})
	invisibles := unicodechars.InvisibleCharacters{}
	var highlights []unicodechars.Highlight
	for index, codePoint := range text {
		if codePoint == ' ' || codePoint == '\t' || codePoint == '\n' || !invisibles.IsInvisibleCharacter(codePoint) {
			continue
		}
		highlights = append(highlights, unicodechars.Highlight{
			Start: index, End: index + utf8.RuneLen(codePoint),
			Kind: unicodechars.HighlightInvisible, CodePoint: codePoint,
		})
	}
	for _, highlight := range confusables {
		if !slices.ContainsFunc(highlights, func(flagged unicodechars.Highlight) bool {
			return flagged.Start == highlight.Start
		}) {
			highlights = append(highlights, highlight)
		}
	}
	slices.SortFunc(highlights, func(left, right unicodechars.Highlight) int { return left.Start - right.Start })
	return highlights
}

// unicodeCodePointLabel names the character the way a diagnostic should:
// its code point followed by its Unicode name, when Unicode has one.
func unicodeCodePointLabel(codePoint rune, kind unicodechars.HighlightKind) string {
	label := fmt.Sprintf("U+%04X", codePoint)
	if name := unicodechars.CodePointName(codePoint); name != "" {
		return label + " " + name
	}
	return label + " " + unicodeKindName(kind)
}

// unicodeDiagnostics describes the flagged characters in text. Offsets are
// byte offsets, as editor.Diagnostic and unicodechars.Highlight both use.
func (a *app) unicodeDiagnostics(text string) []editor.Diagnostic {
	highlights := a.unicodeHighlights(text)
	diagnostics := make([]editor.Diagnostic, 0, len(highlights))
	for _, highlight := range highlights {
		diagnostics = append(diagnostics, editor.Diagnostic{
			Start: highlight.Start, End: highlight.End, Severity: editor.SeverityWarning,
			Message: unicodeCodePointLabel(highlight.CodePoint, highlight.Kind), Source: unicodeDiagnosticSource,
		})
	}
	return diagnostics
}

// appendUnicodeDiagnostics adds character warnings to a state whose diagnostics
// another provider, such as the GraphQL validator, already owns.
func (a *app) appendUnicodeDiagnostics(state *editor.State, text string) {
	if state == nil {
		return
	}
	diagnostics := slices.DeleteFunc(state.Diagnostics(), func(d editor.Diagnostic) bool {
		return d.Source == unicodeDiagnosticSource
	})
	diagnostics = append(diagnostics, a.cachedUnicodeDiagnostics(state, text)...)
	state.SetDiagnostics(state.Buffer.Version(), diagnostics)
}

// fieldMarks paints a field's variable references and its invisible or
// look-alike characters, and gives it the one tip that explains them, all
// following value as it is typed. ranges adds a TextRanges binding to the
// field (a text input or a text area); el is the field's element. A masked
// field gets the same ranges and code points but never a reveal of the value.
// The unicode tip wins over the variables' when a value has both, as it did.
func (a *app) fieldMarks(ranges func(func() []ui.TextRange), el ui.Element, value, collection func() string, masked bool) {
	marks := func() ([]variableMark, variableSet) {
		raw := value()
		if !strings.Contains(raw, "{{") {
			return nil, variableSet{}
		}
		set := a.variableHintSet(collection())
		return variableMarksWith(set, raw), set
	}
	highlights := func() []unicodechars.Highlight {
		h := a.unicodeHighlights(value())
		return h[:min(len(h), 64)]
	}
	ranges(func() []ui.TextRange {
		raw := value()
		var out []ui.TextRange
		found, _ := marks()
		for _, mark := range found {
			color := s.Palette.Accent
			if !mark.Defined {
				color = s.Palette.Danger
			}
			out = append(out, ui.TextRange{Start: mark.Start, End: mark.End, Color: color, Weight: 500})
		}
		for _, h := range highlights() {
			out = append(out, ui.TextRange{
				Start: utf8.RuneCountInString(raw[:h.Start]),
				End:   utf8.RuneCountInString(raw[:h.End]),
				Color: s.Palette.Warning, Weight: 600,
			})
		}
		return out
	})
	text := func() string {
		raw := value()
		if h := highlights(); len(h) > 0 {
			return unicodeTipDescription(raw, h, masked)
		}
		return ""
	}
	// The tip's text names it, and an empty text hides it; its body is made
	// as it shows, from the value then.
	// Bare: the tip's text and body follow the live value; uikit.Tip takes a fixed body.
	ui.TooltipBase(el, derive(text).Get, func(tip ui.Element) {
		raw := value()
		unicodeTipBody(tip, raw, highlights(), masked)
	})
	// Unlike a tooltip the card stays open across the gap to its actions.
	open := ui.NewSignal(false)
	ui.PreviewCardBase(el, func(panel ui.Element) {
		found, set := marks()
		if len(found) == 0 || len(highlights()) != 0 || a.problems.fixMenuOpen {
			return
		}
		a.variableTipBody(panel, found, masked, set, collection(), func() {
			open.Set(false)
			// Creating a definition changes chip colors without editing the text.
			el.Repaint()
		})
	}, ui.PreviewCardOptions{Open: open})
}

// installUnicodeHover offers a fix on a diagnostic's hover. MyGo's editor has
// no code-action provider, but its hover card can carry the same one-click edit:
// remove an invisible character, or replace a confusable with its ASCII primary.
func (a *app) installUnicodeHover(state *editor.State) {
	if state == nil || state.RenderHover != nil {
		return
	}
	state.RenderHover = func(panel ui.Element, hover *editor.HoverCard) {
		editor.DefaultHover(panel, hover)
		for _, diagnostic := range hover.Diagnostics() {
			if diagnostic.Source != unicodeDiagnosticSource || diagnostic.Start >= diagnostic.End {
				continue
			}
			start, end := diagnostic.Start, diagnostic.End
			if end > state.Buffer.Len() {
				continue
			}
			codePoint, size := utf8.DecodeRuneInString(state.Buffer.Slice(start, end))
			if size != end-start {
				continue
			}
			replacement, label, ok := a.unicodeFix(codePoint)
			if !ok {
				continue
			}
			panel.Children(func() {
				uikit.SecondaryButton(label, lucide.Replace()).OnClick(act(func() {
					state.Buffer.Edit(editor.Edit{Start: start, End: end, Text: replacement})
				}))
			})
		}
	}
}

func (a *app) unicodeFix(codePoint rune) (string, string, bool) {
	options := a.unicodeOptions()
	if codePoint != ' ' && codePoint != '\t' && codePoint != '\n' &&
		(unicodechars.InvisibleCharacters{}).IsInvisibleCharacter(codePoint) {
		return "", locales.UnicodeRemoveCharacter(), true
	}
	primary, ok := unicodechars.GetInstance(options.AllowedLocales).GetPrimaryConfusable(codePoint)
	if !ok {
		return "", "", false
	}
	return string(primary), locales.UnicodeReplaceWithAscii(), true
}

// unicodeField is one field of a draft a send warning can open. Name is shown
// in the warning; key names its focus handle, and tab is where the field lives.
type unicodeField struct {
	name string
	key  string
	tab  int
}

// unicodeHandle keeps the element of one field, so a send warning can focus
// it. Fields make their element once; a field whose tab is not shown has none
// to focus until it is made.
func (d *requestDocument) unicodeHandle(key string) *ui.Element {
	if d.unicodeFocus == nil {
		d.unicodeFocus = make(map[string]*ui.Element)
	}
	el := d.unicodeFocus["compose:"+key]
	if el == nil {
		el = new(ui.Element)
		d.unicodeFocus["compose:"+key] = el
	}
	return el
}

// openUnicodeField selects the tab and asks the field to take focus.
func (a *app) openUnicodeField(d *requestDocument, field unicodeField) {
	if a.requestDocument != d || d == nil {
		return
	}
	if field.key == "" {
		return
	}
	if field.key == "url" {
		d.composeTab = field.tab
		d.urlInput.Focus()
		return
	}
	d.composeTab = field.tab
	key := field.key
	if d.headerBulk && strings.HasPrefix(key, "header-") {
		// Rows are not on screen in bulk mode; open the block instead.
		key = "header-bulk"
	}
	if el := d.unicodeFocus["compose:"+key]; el != nil {
		el.Focus()
	}
}

// unicodeSendWarning is the one notice a send with flagged characters raises.
type unicodeSendWarning struct {
	field unicodeField
	label string
}

// warnUnicodeBeforeSend checks the expanded URL, headers and auth. A body is
// not checked: it already has editor diagnostics, and ordinary language text
// in a body must not warn on every send. It never blocks the send, never
// prints a value into the notice, and warns once for several flagged fields.
func (a *app) warnUnicodeBeforeSend(r savedRequest, d *requestDocument, vars map[string]string) {
	warning := a.firstUnicodeSendWarning(r, vars)
	if warning == nil {
		return
	}
	target := *warning
	a.notify(notice{
		level:  noticeWarning,
		text:   locales.UnicodeSendWarning(target.field.name, target.label),
		action: locales.UnicodeOpenField(),
		run:    func() { a.openUnicodeField(d, target.field) },
		valid:  func() bool { return a.requestDocument == d },
	})
}

// unicodeSendField pairs the expanded value with the authored field it came
// from. Only the field's name and the flagged code point reach a notice.
type unicodeSendField struct {
	field unicodeField
	value string
}

// firstUnicodeSendWarning returns the first URL, header or auth field with a
// flagged character, in the order the request is built. The body's editor
// diagnostics are the place for body text.
func (a *app) firstUnicodeSendWarning(r savedRequest, vars map[string]string) *unicodeSendWarning {
	for _, candidate := range a.unicodeSendFields(r, vars) {
		highlights := a.unicodeHighlights(candidate.value)
		if len(highlights) == 0 {
			continue
		}
		return &unicodeSendWarning{field: candidate.field,
			label: unicodeCodePointLabel(highlights[0].CodePoint, highlights[0].Kind)}
	}
	return nil
}

func (a *app) unicodeSendFields(r savedRequest, vars map[string]string) []unicodeSendField {
	expand := func(text string) string { return request.ExpandVars(text, vars) }
	fields := []unicodeSendField{{
		field: unicodeField{name: locales.Url(), key: "url", tab: composeTabHeaders},
		value: expand(request.FillPath(r.URL, r.PathVariables)),
	}}
	noun := locales.NounHeader()
	for i, row := range parseHeaderRows(r.Headers) {
		fields = append(fields,
			unicodeSendField{field: unicodeField{name: locales.KeyOfRow(noun, i+1),
				key: fmt.Sprintf("header-key-%d", i+1), tab: composeTabHeaders}, value: expand(row.Name)},
			unicodeSendField{field: unicodeField{name: locales.ValueOfRow(noun, i+1),
				key: fmt.Sprintf("header-value-%d", i+1), tab: composeTabHeaders}, value: expand(row.Value)},
		)
	}
	for _, auth := range unicodeAuthStrings(r.Auth) {
		fields = append(fields, unicodeSendField{
			field: unicodeField{name: locales.AuthorizationType() + " · " + auth.label,
				key: auth.key, tab: composeTabAuth},
			value: expand(auth.value),
		})
	}
	return fields
}
