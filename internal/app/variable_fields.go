package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// completionKind is the list one open completion offers: the variables, a
// header's name, or a value its name suggests.
type completionKind int

const (
	completeVariable completionKind = iota
	completeHeaderName
	completeHeaderValue
)

// headerCompletion asks a field for header suggestions. header points at the
// row's own name for a value cell, nil for a name cell: the name is read as
// it is now, so a value cell learns the name the key cell just took.
type headerCompletion struct {
	kind   completionKind
	header *string
}

// name is the row's header name, or "" for a name cell.
func (h *headerCompletion) name() string {
	if h == nil || h.header == nil {
		return ""
	}
	return *h.header
}

// variableCompletion is the one completion open in the window: a variable, a
// header name or a header value. Only the focused field can own it, so one
// state serves every input.
type variableCompletion struct {
	field     string
	kind      completionKind
	header    string // the row's header name for a value completion
	open      bool
	selected  int
	start     int // byte offset of "{{" or of the header text
	caret     int // byte offset after the typed prefix
	dismissed string
	// pending is an Enter or Tab choice: a key handler runs between frames,
	// where its element is already gone, so the field applies the edit as it
	// is built again.
	pending *completionInsert
}

// completionInsert is the edit a chosen completion makes when the field is
// next built.
type completionInsert struct {
	field        string
	start, caret int
	text         string
}

// completionItem is one row of the popup: the text it inserts and the quiet
// fact shown after it, as a variable's scope or a header's explanation.
type completionItem struct {
	text, detail string
}

// variableInput is uikit.Input with {{}} highlighting, a hover preview and
// completion. key names the field for the one open completion.
func (a *app) variableInput(key string, value *string, label, collection string) ui.Element {
	sig := observeField(value)
	in := uikit.InputControl(sig)
	a.attachVariables(in, sig, key, value, collection, false, nil, nil)
	return uikit.FieldFace(in.Label(label))
}

// variablePasswordInput is variableInput for a field that hides its text. The
// hover preview masks every value, not only credential-like names.
func (a *app) variablePasswordInput(key string, value *string, label, collection string) ui.Element {
	sig := observeField(value)
	in := uikit.InputControl(sig).Password(true)
	a.attachVariables(in, sig, key, value, collection, true, nil, nil)
	return uikit.FieldFace(in.Label(label))
}

// variableTextArea is ui.TextArea with the same variable help.
func (a *app) variableTextArea(key string, value *string, label, collection string) ui.Element {
	sig := bindField(value)
	in := uikit.TextArea(sig, label)
	a.attachVariablesArea(in, value, sig, collection, false)
	return in.Element
}

// variableGridInput is requestGridInput with the same variable help, for the
// Params, Headers and form tables. mask hides every hover value. A header
// cell passes its header completion as the last argument.
func (a *app) variableGridInput(key string, value *string, placeholder, label, collection string, mask, mono bool, headers ...headerCompletion) ui.Element {
	sig := observeField(value)
	in := uikit.GridInput(sig).Placeholder(placeholder)
	if mono {
		in.Style(s.Font(uikit.FontMono))
	}
	in.Style(s.MinWidth(0))
	var header *headerCompletion
	if len(headers) > 0 {
		header = &headers[0]
	}
	a.attachVariables(in, sig, key, value, collection, mask, header, nil)
	return in.Label(label)
}

// attachVariables paints defined references in the accent color and undefined
// ones in danger, then adds the hover preview and completion. It builds the
// hint set once for the field. header adds header suggestions to a table cell
// that has no open {{token.
func (a *app) attachVariables(in *ui.TextInputElement, sig *ui.Signal[string], key string, value *string, collection string, mask bool, header *headerCompletion, commit func(), owner ...*requestDocument) {
	a.bindVariableInput(value, variableTextInput(in))
	var document *requestDocument
	if len(owner) > 0 {
		document = owner[0]
	} else if commit != nil {
		document = a.requestDocument
	}
	// MyGo has already updated the signal. Commit the row and its derived
	// URL/header block before completion or any other observer can read it.
	in.OnChange(func() {
		next := sig.Peek()
		if next == *value {
			return
		}
		*value = next
		if commit != nil {
			commit()
		}
		a.syncVariableCompletion(in, key, value, header)
		currentUpdates().publishChange(document)
	})
	a.applyPendingCompletion(in, key, value)
	in.OnKey(func(ui.KeyEvent) bool {
		a.syncFieldCompletion(in, key, value, header)
		return false
	})
	in.OnFocusLeave(act(func() {
		if a.varsComplete.field == key {
			a.varsComplete.open, a.varsComplete.dismissed = false, ""
		}
	}))
	a.fieldMarks(func(r func() []ui.TextRange) { in.TextRanges(r) }, in.Element, sig.Get, func() string { return collection }, mask)
	set := a.variableHintSet(collection)
	a.syncVariableCompletion(in, key, value, header)
	a.variablePopover(in, key, value, set, nil, header)
	a.trackInputQuickFix(a.requestDocument, quickFixFieldCode(key), value, in)
	a.quickFixContextMenu(in.Element, value)
}

// attachVariablesArea gives a text area the same variable painting and hover
// preview as a field, without the completion only a one-line field has.
func (a *app) attachVariablesArea(in *ui.TextAreaElement, value *string, sig ui.Reader[string], collection string, mask bool) {
	a.bindVariableInput(value, &variableInput{element: in.Element,
		selectRange: func(start, end int) { in.SetTextSelection(start, end) },
		replace:     func(start, end int, text string) { in.ReplaceText(start, end, text) }})
	a.fieldMarks(func(r func() []ui.TextRange) { in.TextRanges(r) }, in.Element, sig.Get, func() string { return collection }, mask)
}

// variableTipBody lists the field's references, each with its resolved value
// and scope. Text inputs have no per-run hover in MyGo, so the preview covers
// the field rather than the rune under the pointer; editor hovers are exact.
// mask hides every value, for a password or private-key field. An unresolved
// name also carries the quick fixes offered by the Problems panel.
func (a *app) variableTipBody(tip ui.Element, marks []variableMark, mask bool, set variableSet, collection string, closeCard func()) {
	t := ui.Untrack(ui.Current().Theme)
	uikit.TipSurface(tip)
	tip.Style(s.Width(360)).Children(func() {
		ui.ScrollView().ScrollbarStyle(uikit.SmallScrollbar).Style(s.Width(s.Fill), s.MaxHeight(400), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			seen := map[string]bool{}
			for i, mark := range marks {
				if seen[mark.Ref.Name] {
					continue
				}
				seen[mark.Ref.Name] = true
				if i > 0 {
					ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(uikit.Colors(t).Border))
				}
				ui.Row().Style(s.Gap(t.Space(uikit.SpaceXS)), s.Align(s.Center)).Children(func() {
					uikit.DataMeta("{{" + mark.Ref.Name + "}}").Style(s.TextColor(s.Palette.Text))
					if mark.Defined {
						uikit.Meta(mark.Hint.source()).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
					} else {
						uikit.ErrorText(locales.VariableUndefined()).Style(s.Grow(1))
					}
				})
				value := locales.StaysLiteralWhenSent()
				if mark.Defined {
					if mask {
						value = "••••••"
					} else {
						value = mark.Hint.display()
					}
				}
				uikit.DataMeta(value).Style(s.TextColor(s.Palette.Text), s.SingleLine(true), s.Ellipsis("…"))
				if mark.Hint.Chain != "" {
					uikit.Meta(locales.VariableOverrides(mark.Hint.Chain))
				}
				a.variableLinks(collection, mark.Ref.Name, set, closeCard)
			}
		})
	})
}

func (a *app) variableLinks(collection, name string, set variableSet, closeCard func()) {
	h, known := set.hint(name)
	target := variableTarget{Name: name, Collection: collection, Scope: scopeFromString(h.Scope), Defined: known}
	link := func(label string, run func()) { uikit.LinkButton(label).OnClick(act(func() { closeCard(); run() })) }
	ui.Row().Style(s.Gap(ui.Untrack(ui.Current().Theme).Space(uikit.SpaceM))).Children(func() {
		if edit := a.scopeEditor(h.Scope, name); edit != nil {
			link(locales.Definition(), edit)
		}
		link(locales.FindAllReferences(), func() { a.openVariableReferences(target) })
		if known && !h.Dynamic && !h.Vault {
			link(locales.VariableImpact(), func() { a.openVariableImpact(target) })
		}
	})
	if !known && !strings.HasPrefix(name, "vault:") {
		for _, p := range a.variableFixProposals(set, collection, name) {
			if p.add == nil {
				uikit.Meta(p.label)
				continue
			}
			link(p.label, func() {
				if _, exists := a.variableHint(collection, name); exists {
					return
				}
				if err := p.add(name); err != nil {
					a.fail(locales.Variables(), err)
					return
				}
				if created, ok := a.variableHint(collection, name); ok {
					if edit := a.scopeEditor(created.Scope, name); edit != nil {
						edit()
					}
				}
			})
		}
	}
}

func (a *app) variableHover(state *editor.State, collection, name string, start, end int) {
	state.ShowHover(start, end, a.variablePreview(collection, name), func() { a.variableLinks(collection, name, a.variableHintSet(collection), func() {}) })
}

// variableCompletionToken names one unterminated {{token in one field, so an
// Escape can dismiss it without closing completions in other fields.
func variableCompletionToken(field string, start int) string {
	return fmt.Sprintf("%s\x00%d", field, start)
}

// syncVariableCompletion reads the caret and opens or closes the completion
// for this field. An open {{token always offers variables; a header cell with
// no such token offers header names or values instead.
func (a *app) syncVariableCompletion(in *ui.TextInputElement, key string, value *string, header *headerCompletion) {
	if !in.Focused() {
		// Views build more than once per frame; a pass without the focus must
		// not close a completion the focused pass opened. Leaving the field
		// ends an Escape dismissal, so coming back can offer the list again.
		if a.varsComplete.field == key {
			a.varsComplete.dismissed = ""
		}
		return
	}
	caretRune, _ := in.TextSelection()
	caret := runeToByte(*value, caretRune)
	kind := completeVariable
	start, _, ok := openVariableToken(*value, caret)
	if !ok {
		if caret == 0 && strings.HasPrefix(*value, "{{") && a.varsComplete.field == key && a.varsComplete.open {
			// A measurement pass can report the start of the text before the
			// editor's selection is set; keep the completion the focused pass
			// opened. Escape and outside presses still close it.
			return
		}
		if header == nil {
			a.closeCompletion(key)
			return
		}
		kind = header.kind
		var prefix string
		start, prefix, ok = openHeaderToken(*value, caret)
		if !ok || len(headerSuggestions(header, prefix)) == 0 {
			a.closeCompletion(key)
			return
		}
	}
	// Escape dismisses the whole completion session, not just the prefix typed
	// when it was pressed: continuing to type must not bring the list back.
	token := variableCompletionToken(key, start)
	if a.varsComplete.dismissed == token {
		return
	}
	row := ""
	if header != nil {
		row = header.name()
	}
	if a.varsComplete.field != key || a.varsComplete.kind != kind || a.varsComplete.header != row ||
		a.varsComplete.start != start || a.varsComplete.caret != caret {
		a.varsComplete.selected = 0
	}
	a.varsComplete.field, a.varsComplete.kind, a.varsComplete.header = key, kind, row
	a.varsComplete.start, a.varsComplete.caret = start, caret
	a.varsComplete.open = true
}

// closeCompletion closes the completion this field owns, leaving another
// field's in place.
func (a *app) closeCompletion(key string) {
	if a.varsComplete.field == key {
		a.varsComplete.open, a.varsComplete.dismissed = false, ""
	}
}

// openHeaderToken finds the text a header completion replaces: what was typed
// before the caret, without leading spaces. A {{token anywhere in the cell
// keeps the field on variables.
func openHeaderToken(text string, caret int) (start int, prefix string, ok bool) {
	if caret < 0 || caret > len(text) || strings.Contains(text, "{{") {
		return 0, "", false
	}
	before := text[:caret]
	start = len(before) - len(strings.TrimLeft(before, " \t"))
	prefix = before[start:]
	if prefix == "" || strings.ContainsAny(prefix, "\r\n") {
		return 0, "", false
	}
	return start, prefix, true
}

// headerSuggestions is the list a header cell offers: names for its Key cell,
// values the row's header name knows for its Value cell.
func headerSuggestions(header *headerCompletion, prefix string) []string {
	if header == nil {
		return nil
	}
	if header.kind == completeHeaderValue {
		return headerValueSuggestions(header.name(), prefix, variableCompletionLimit)
	}
	return headerNameSuggestions(prefix, variableCompletionLimit)
}

func (a *app) publishCompletion() {
	if a.completionState != nil {
		a.completionState.Set(a.varsComplete)
	}
}

// variablePopover shows filtered completions while the field keeps focus.
func (a *app) variablePopover(anchor *ui.TextInputElement, key string, value *string, set variableSet, next func(ui.TextKey) bool, header *headerCompletion) {
	if a.completionState == nil {
		a.completionState = ui.NewSignal(a.varsComplete)
	}
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	token := variableCompletionToken(key, a.varsComplete.start)
	anchor.OnTextKey(func(k ui.TextKey) bool {
		if !a.varsComplete.open || a.varsComplete.field != key {
			return next != nil && next(k)
		}
		items, ok := a.completionItems(value, set, header)
		if !ok || len(items) == 0 {
			return next != nil && next(k)
		}
		if a.varsComplete.selected >= len(items) {
			a.varsComplete.selected = len(items) - 1
		}
		switch k.Key {
		case ui.KeyUp:
			a.varsComplete.selected = (a.varsComplete.selected - 1 + len(items)) % len(items)
			changed()
			return true
		case ui.KeyDown:
			a.varsComplete.selected = (a.varsComplete.selected + 1) % len(items)
			changed()
			return true
		case ui.KeyEnter, ui.KeyTab:
			// The field is here as the key arrives, so the choice replaces
			// the typed prefix now: a cell is not remade after the key, and
			// a queued edit would never reach it.
			a.acceptCompletion(anchor, value, items[a.varsComplete.selected].text)
			changed()
			return true
		case ui.KeyEscape:
			a.varsComplete.open, a.varsComplete.dismissed = false, token
			changed()
			return true
		}
		// A key the completion does not use belongs to the field, such as
		// Up/Down walking the request URL history once {{ is closed.
		return next != nil && next(k)
	})
	// The popover is installed for the field's whole life; its open signal
	// shows it as the caret enters and leaves a token. Its rows follow the
	// query as it is typed and the key that highlights one.
	// Only the field the completion belongs to opens its popover: another
	// field's empty panel would sit above it and take the press meant for
	// its rows.
	open := ui.NewSignal(a.varsComplete.open && a.varsComplete.field == key)
	ui.Watch(derive(func() bool {
		a.completionState.Get()
		return a.varsComplete.open && a.varsComplete.field == key
	}).Get, func(v, _ bool) {
		if open.Peek() != v {
			open.Set(v)
		}
	})
	ui.Watch(open.Get, func(v, _ bool) {
		if !v && a.varsComplete.open && a.varsComplete.field == key {
			a.varsComplete.open = false
			changed()
		}
	})
	ui.PopoverBase(anchor.Element, open, func(panel ui.Element) {
		surface := uikit.PopoverPanel(panel).Style(s.Width(320), s.Padding(t.Space(uikit.SpaceXS)), s.Height(derive(func() float32 {
			a.completionState.Get()
			items, _ := a.completionItems(value, set, header)
			return min(float32(len(items))*uikit.HeightControl, 300)
		}).Get))
		if header != nil {
			// A grid's cell gives the focus away on a press: keep it while the
			// press is on the field's own completion row.
			surface.KeepFocus()
		}
		ui.ScrollView().ScrollbarStyle(uikit.SmallScrollbar).Style(s.Height(s.Fill)).Children(func() {
			ui.For(collectionValues(func() []completionItem {
				a.completionState.Get()
				items, _ := a.completionItems(value, set, header)
				return items
			}), func(item completionItem) string { return item.text }, func(item completionItem) {
				row := uikit.RowButton(a.completionLabel(item))
				if header != nil {
					row.KeepFocus()
				}
				row.Style(s.Justify(s.Start), s.Gap(t.Space(uikit.SpaceXS)), s.Align(s.Center),
					// The keyboard's row takes the menus' 7% ink wash, not the
					// primary fill: a suggestion list is a menu, and a solid
					// ink row reads as a pressed button.
					s.Hover(s.Background(uikit.P.MutedHover)),
					s.When(derive(func() bool {
						a.completionState.Get()
						items, _ := a.completionItems(value, set, header)
						at := slices.IndexFunc(items, func(candidate completionItem) bool { return candidate.text == item.text })
						return at >= 0 && at == a.varsComplete.selected
					}).Get,

						s.Background(uikit.P.Accent)))
				row.Children(func() {
					uikit.DataBody(item.text).Style(s.TextColor(s.Palette.Text))
					if item.detail != "" {
						uikit.Meta(item.detail).Style(s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
					}
				})
				choice := item.text
				row.OnClick(act(func() { a.acceptCompletion(anchor, value, choice) }))
			})
		})
	})
}

// syncFieldCompletion re-reads a field's caret after an edit or a move and
// opens, moves or closes its completion. A key is applied after its handler,
// so the re-read waits a turn on the window's queue.
func (a *app) syncFieldCompletion(in *ui.TextInputElement, key string, value *string, header *headerCompletion) {
	c := ui.Current()
	c.Post(func() {
		if !in.Focused() {
			return
		}
		a.syncVariableCompletion(in, key, value, header)
		a.publishCompletion()
	})
}

// completionItems is what the open completion offers now: variables for an
// open {{token, or header names or values for a header cell.
func (a *app) completionItems(value *string, set variableSet, header *headerCompletion) ([]completionItem, bool) {
	if a.varsComplete.kind == completeVariable {
		start, prefix, ok := openVariableToken(*value, a.varsComplete.caret)
		if !ok || start != a.varsComplete.start {
			return nil, false
		}
		hints := rankVariableHints(prefix, set.list, variableCompletionLimit)
		items := make([]completionItem, len(hints))
		for i, hint := range hints {
			items[i] = completionItem{text: hint.Name, detail: hint.source()}
		}
		return items, true
	}
	if a.varsComplete.caret < a.varsComplete.start || a.varsComplete.caret > len(*value) {
		return nil, false
	}
	prefix := (*value)[a.varsComplete.start:a.varsComplete.caret]
	names := headerSuggestions(header, prefix)
	items := make([]completionItem, len(names))
	for i, name := range names {
		detail := ""
		if a.varsComplete.kind == completeHeaderName {
			detail = headerDoc(name)
		}
		items[i] = completionItem{text: name, detail: detail}
	}
	return items, true
}

// completionLabel is a completion row's accessible name: the variable action
// keeps the word Insert, while a header row is named by its own value.
func (a *app) completionLabel(item completionItem) string {
	if a.varsComplete.kind == completeVariable {
		return locales.InsertVariable(item.text)
	}
	return item.text
}

// acceptCompletion inserts a clicked row.
func (a *app) acceptCompletion(field *ui.TextInputElement, value *string, text string) {
	if a.varsComplete.kind == completeVariable {
		a.acceptVariableCompletion(field, value, text)
		return
	}
	if !a.replaceCompletionPrefix(field, *value, text) {
		return
	}
	a.varsComplete.open, a.varsComplete.dismissed = false, ""
}

// applyPendingCompletion makes the queued edit on the field being built now.
func (a *app) applyPendingCompletion(in *ui.TextInputElement, key string, value *string) {
	pending := a.varsComplete.pending
	if pending == nil || pending.field != key {
		return
	}
	a.varsComplete.pending = nil
	start, caret := min(pending.start, len(*value)), min(pending.caret, len(*value))
	if caret < start {
		return
	}
	in.ReplaceText(utf8.RuneCountInString((*value)[:start]), utf8.RuneCountInString((*value)[:caret]), pending.text)
}

// replaceCompletionPrefix replaces the typed header text before the caret with
// insert, as an edit of its own so Undo brings back the typed prefix.
func (a *app) replaceCompletionPrefix(field *ui.TextInputElement, text, insert string) bool {
	caret, _ := field.TextSelection()
	start := min(a.varsComplete.start, len(text))
	startRune := utf8.RuneCountInString(text[:start])
	if caret < startRune {
		return false
	}
	field.ReplaceText(startRune, caret, insert)
	return true
}

// acceptVariableCompletion replaces the open {{prefix with {{name}}, as an
// edit of its own: Undo brings back what the user typed before it, and the caret
// lands after the reference without a frame putting it there.
func (a *app) acceptVariableCompletion(field *ui.TextInputElement, value *string, name string) {
	if !a.replaceVariableToken(field, *value, name) {
		return
	}
	a.varsComplete.open, a.varsComplete.dismissed = false, ""
}

// replaceVariableToken replaces the unterminated {{prefix ending at the caret
// with {{name}}, keeping a closing brace pair the text already has.
func (a *app) replaceVariableToken(field *ui.TextInputElement, text, name string) bool {
	caret, _ := field.TextSelection()
	start, end, ok := variableTokenRunes(text, caret)
	if !ok {
		return false
	}
	field.ReplaceText(start, end, "{{"+name+"}}")
	return true
}

// variableTokenRunes is the rune range of the {{prefix ending at caret, which
// reaches past the caret when the text closes the reference already.
func variableTokenRunes(text string, caret int) (start, end int, ok bool) {
	startByte, _, ok := openVariableToken(text, runeToByte(text, caret))
	if !ok {
		return 0, 0, false
	}
	start = utf8.RuneCountInString(text[:startByte])
	end = caret
	if strings.HasPrefix(text[runeToByte(text, caret):], "}}") {
		end += 2
	}
	return start, end, true
}

// replaceVariableToken replaces the unterminated {{prefix ending at caret with
// {{name}}, keeping an existing closing brace pair. after is the rune offset
// just past the inserted reference.
func replaceVariableToken(text, name string, caret int) (string, int, bool) {
	start, _, ok := openVariableToken(text, caret)
	if !ok {
		return "", 0, false
	}
	insert := "{{" + name
	closed := strings.HasPrefix(text[caret:], "}}")
	if !closed {
		insert += "}}"
	}
	after := utf8.RuneCountInString(text[:start]) + utf8.RuneCountInString(insert)
	if closed {
		after += 2 // the closing braces already in the text follow the caret
	}
	return text[:start] + insert + text[caret:], after, true
}

// openVariableToken finds an unterminated {{prefix that ends at caret.
func openVariableToken(text string, caret int) (start int, prefix string, ok bool) {
	if caret < 0 || caret > len(text) {
		return 0, "", false
	}
	before := text[:caret]
	start = strings.LastIndex(before, "{{")
	if start < 0 {
		return 0, "", false
	}
	prefix = before[start+2:]
	if strings.Contains(prefix, "}}") || strings.ContainsAny(prefix, "{}") || strings.ContainsAny(prefix, "\r\n") {
		return 0, "", false
	}
	return start, prefix, true
}

// runeToByte converts a rune offset into a byte offset.
func runeToByte(text string, runes int) int {
	if runes <= 0 {
		return 0
	}
	count := 0
	for i := range text {
		if count == runes {
			return i
		}
		count++
	}
	return len(text)
}

// wireVariableEditor gives a code editor completions and exact-token hovers.
// In script editors the name inside pm.environment.get("…") is a variable
// too, so both reference forms share the one resolver and the same hover.
func (a *app) wireVariableEditor(state *editor.State, collection string) {
	a.installUnicodeHover(state)
	state.OnCompletion = func(r editor.CompletionRequest) {
		text := state.Buffer.String()
		if start, prefix, ok := openVariableToken(text, r.Offset); ok {
			suffix := ""
			if !strings.HasPrefix(text[r.Offset:], "}}") {
				suffix = "}}"
			}
			state.ShowCompletions(start+2, a.variableCompletionItems(collection, prefix, suffix))
			return
		}
		if ref, ok := scriptVariableAt(text, r.Offset); ok {
			// The literal can still be empty, and a caret in the middle of
			// a name must rank what was typed before it, not the whole name.
			prefix := text[ref.Start:min(r.Offset, ref.End)]
			state.ShowCompletions(ref.Start, a.variableCompletionItems(collection, prefix, ""))
		}
	}
	state.OnHover = func(r editor.HoverRequest) {
		text := state.Buffer.String()
		if ref, ok := request.VariableAt(text, r.Offset); ok {
			a.variableHover(state, collection, ref.Name, ref.Start, ref.End)
			return
		}
		if ref, ok := scriptVariableAt(text, r.Offset); ok && ref.Start < ref.End {
			a.variableHover(state, collection, ref.Name, ref.Start, ref.End)
		}
	}
}

// setVariableDiagnostics underlines undefined references and flagged
// characters in a code editor, so both problems show in one diagnostic set.
func (a *app) setVariableDiagnostics(state *editor.State, collection string) {
	text := state.Buffer.String() // Diagnostics use the editor's LF byte offsets.
	var diagnostics []editor.Diagnostic
	if strings.Contains(text, "{{") {
		set := a.variableHintSet(collection)
		for _, ref := range request.VariableRefs(text) {
			if _, ok := set.hint(ref.Name); !ok {
				diagnostics = append(diagnostics, editor.Diagnostic{
					Start: ref.Start, End: ref.End, Severity: editor.SeverityError,
					Message: "Undefined variable: " + ref.Name, Source: "variables",
				})
			}
		}
	}
	diagnostics = append(diagnostics, a.cachedUnicodeDiagnostics(state, text)...)
	state.SetDiagnostics(state.Buffer.Version(), diagnostics)
}
