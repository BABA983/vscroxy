package app

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	yaml "github.com/oasdiff/yaml3"
)

// Mark the caret before parsing so even an empty list item or an unfinished
// target has a scalar. Only inspect condition scalars and action keys, never
// comments or replacement values. No part of the document is reserialized.
func (a *app) yamlChoices(text string, lo, hi int) (queryRange, []queryChoice) {
	const marker = "__rewrite_completion_caret__"
	at, until := runeToByte(text, lo), runeToByte(text, hi)
	var doc struct {
		When yaml.Node
		Then []struct{ If, Set, Replace yaml.Node }
	}
	if strings.Contains(text, marker) || yaml.Unmarshal([]byte(text[:at]+marker+text[at:]), &doc) != nil {
		return queryRange{}, nil
	}
	var draft rewriteDraft
	var active *rewriteRow
	var scalar *yaml.Node
	conditions := func(n *yaml.Node, row *rewriteRow) capture.Conditions {
		nodes := []*yaml.Node{n}
		if n.Kind == yaml.SequenceNode {
			nodes = n.Content
		}
		var lines capture.Conditions
		for _, v := range nodes {
			if strings.Contains(v.Value, marker) {
				scalar, active = v, row
			}
			lines = append(lines, v.Value)
		}
		return lines
	}
	draft.when = conditions(&doc.When, nil)
	draft.rows = make([]rewriteRow, len(doc.Then))
	target, missingColon := false, false
	for i, step := range doc.Then {
		row := &draft.rows[i]
		row.guard = conditions(&step.If, row)
		for _, n := range []*yaml.Node{&step.Set, &step.Replace} {
			if n.Kind == 0 {
				continue
			}
			row.action = "set"
			if n == &step.Replace {
				row.action = "replace"
			}
			key := n
			if n.Kind == yaml.MappingNode && len(n.Content) != 0 {
				key = n.Content[0]
			}
			row.path = key.Value
			if strings.Contains(key.Value, marker) {
				scalar, active, target, missingColon = key, row, true, key == n
			}
		}
	}
	if scalar == nil {
		return queryRange{}, nil
	}
	left, right, _ := strings.Cut(scalar.Value, marker)
	if until-at > len(right) {
		return queryRange{}, nil
	}
	r := comparisonAt(left+right, len(left), len(left)+until-at)
	escape := func(s string) string {
		switch scalar.Style {
		case yaml.SingleQuotedStyle:
			return strings.ReplaceAll(s, "'", "''")
		case yaml.DoubleQuotedStyle:
			return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
		}
		return s
	}
	before, after := escape(left[r.start:]), escape(right[:max(0, r.end-len(left))])
	if !strings.HasSuffix(text[:at], before) || !strings.HasPrefix(text[at:], after) {
		return queryRange{}, nil
	}
	r.start, r.end = at-len(before), at+len(after)+min(0, r.end-len(left))
	items := a.scopedSuggestions(r.prefix, true, draft.completionScope(active, target))
	for i := range items {
		items[i].text = escape(items[i].text)
		if missingColon && !queryNeedsValue(items[i].text) {
			items[i].text += ": "
		}
	}
	return r, r.choices(text, items, nil)
}

func (a *app) rewriteYAML(t *ui.Theme, text *ui.Signal[string]) {
	area := uikit.TextArea(text, "YAML · "+locales.QuickRewrite())
	area.Style(style.Width(style.Fill), style.Height(uikit.HeightRow*9), style.Font(uikit.FontMono))
	uikit.Meta(locales.CompleteYAML())
	open := ui.NewSignal(false)
	items := ui.NewSignalFunc([]queryChoice(nil), slices.Equal[[]queryChoice])
	index := ui.NewSignal(0)
	var edit queryRange
	navigated := false
	refresh := func() {
		lo, hi := area.TextSelection()
		r, rows := a.yamlChoices(text.Peek(), lo, hi)
		edit = r
		navigated = false
		index.Set(0)
		items.Set(rows)
		open.Set(len(rows) > 0 && !area.Composing())
	}
	accept := func(c queryChoice) {
		q := text.Peek()
		area.ReplaceText(utf8.RuneCountInString(q[:edit.start]), utf8.RuneCountInString(q[:edit.end]), c.text)
		if queryNeedsValue(c.text) {
			refresh()
		} else {
			open.Set(false)
		}
	}
	area.OnChange(refresh)
	area.OnFocusLeave(func() { open.Set(false) })
	area.OnTextKey(func(k ui.TextKey) bool {
		if k.Mods != 0 || !open.Peek() {
			return false
		}
		n := len(items.Peek())
		switch k.Key {
		case ui.KeyDown:
			navigated = true
			index.Set((index.Peek() + 1) % n)
		case ui.KeyUp:
			navigated = true
			index.Set((index.Peek() + n - 1) % n)
		case ui.KeyEscape:
			open.Set(false)
		case ui.KeyTab, ui.KeyEnter:
			// A newline after an exact host must not accept a wildcard.
			if k.Key == ui.KeyEnter && !navigated {
				return false
			}
			accept(items.Peek()[index.Peek()])
		default:
			return false
		}
		return true
	})
	area.OnKeyUp(func(k ui.KeyEvent) bool {
		if k.Key == ui.KeyLeft || k.Key == ui.KeyRight || k.Key == ui.KeyHome || k.Key == ui.KeyEnd {
			refresh()
		}
		return false
	})
	area.OnClick(refresh)
	ui.PopoverBase(area.Element, open, func(panel ui.Element) {
		uikit.PopoverPanel(panel).KeepFocus().Style(style.Width(uikit.SettingsHintWidth), style.Padding(t.Space(uikit.SpaceXS)))
		ui.For(items.Get, func(c queryChoice) queryChoice { return c }, func(c queryChoice) {
			row := uikit.RowButton(c.text).KeepFocus().Checked(func() bool { return slices.Index(items.Get(), c) == index.Get() }).OnClick(func() { accept(c) })
			queryRow(t, row, c)
		})
	})
}
