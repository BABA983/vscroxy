package app

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/condition"
	"github.com/baba983/vscroxy/internal/jsonc"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

var (
	editIcon    = lucide.Pencil()
	pendingIcon = lucide.Clock()
	addedIcon   = lucide.Plus()
	restoreIcon = lucide.RotateCcw()
	delayIcon   = lucide.Timer()
	jsonIcon    = lucide.Braces()
)

var menuIcons = map[*ui.SVG]ui.MenuIcon{}

// menuIcon is icon as a menu shows it, drawn once.
func menuIcon(icon *ui.SVG) ui.MenuIcon {
	drawn, ok := menuIcons[icon]
	if !ok {
		if made, err := mygo.NewMenuIconSVG(icon, true); err == nil {
			drawn = made
		}
		menuIcons[icon] = drawn
	}
	return drawn
}

// commonValues are the values the small editor offers with one click.
var commonValues = map[string][]string{
	"response.status": {"401", "403", "404", "500", "503"},
	delayPath:         {"1s", "3s", "10s"},
}

// Values changed from a capture live in one rewrite rule per host and path,
// one replace action each. An action may be limited to the value the server
// sent; a rule from the full rewrite form has that condition in its when.

// valueChange is one field of an endpoint and what later messages get there.
type valueChange struct {
	path   string
	match  string // the condition naming the server's value, empty for none
	any    bool   // change every value, not only the one match names
	value  any
	remove bool // stop changing the field
}

// valueRule reads r as changes to scope's endpoint.
func (a *app) valueRule(r capture.Rule, scope capture.Conditions) (capture.RewriteDocument, bool) {
	if r.Type != capture.RuleRewrite || r.Disabled || r.Scenario != "" && !r.ScenarioActive {
		return capture.RewriteDocument{}, false
	}
	doc, ok := a.valueRules[r.Target]
	if !ok {
		var err error
		if doc, err = capture.ReadRewrite(r.Target); err != nil {
			doc = capture.RewriteDocument{}
		}
		if a.valueRules == nil {
			a.valueRules = map[string]capture.RewriteDocument{}
		}
		a.valueRules[r.Target] = doc
	}
	n := len(scope)
	return doc, len(doc.When) >= n && len(doc.When) <= n+1 && slices.Equal(doc.When[:n], scope)
}

// delayPath stands for a rule's delay, which is no field of a message.
const delayPath = "delay"

// stepValue is the field a step changes and its value, if it is one of the
// kinds saveValueChanges writes.
func stepValue(step capture.RewriteAction) (path string, value any) {
	if step.Delay != "" {
		return delayPath, step.Delay
	}
	for path, value := range step.Replace {
		return path, value
	}
	return "", nil
}

func valueStep(guard capture.Conditions, path string, value any) capture.RewriteAction {
	if path == delayPath {
		text, _ := value.(string)
		return capture.RewriteAction{If: guard, Delay: text}
	}
	return capture.RewriteAction{If: guard, Replace: map[string]any{path: value}}
}

// coversPath reports whether pattern names path, itself or by a [*].
func coversPath(pattern, path string) bool {
	if pattern == path || !strings.Contains(pattern, "[*]") {
		return pattern == path
	}
	return slices.EqualFunc(strings.Split(pattern, "["), strings.Split(path, "["), func(p, v string) bool {
		if rest, every := strings.CutPrefix(p, "*]"); every {
			_, after, ok := strings.Cut(v, "]")
			return ok && rest == after
		}
		return p == v
	})
}

// everyPath is path with its last list index standing for every item, or
// empty when path is in no list.
func everyPath(path string) string {
	open := strings.LastIndex(path, "[")
	if open < 0 {
		return ""
	}
	return path[:open] + "[*" + path[open+strings.Index(path[open:], "]"):]
}

// itemPaths are the paths of the values pattern names in a message.
func itemPaths(read func(string) (string, bool), pattern string) []string {
	list, rest, every := strings.Cut(pattern, "[*]")
	if !every {
		return []string{pattern}
	}
	var out []string
	for i := range capture.MaxItemOriginals {
		item := list + "[" + strconv.Itoa(i) + "]"
		if _, ok := read(item); !ok {
			break
		}
		out = append(out, itemPaths(read, item+rest)...)
	}
	return out
}

// changesValue reports whether step of doc changes the field at path where
// match names the server's value.
func changesValue(doc capture.RewriteDocument, step capture.RewriteAction, scope int, path, match string) bool {
	if at, _ := stepValue(step); !coversPath(at, path) {
		return false
	}
	guard := slices.Concat(doc.When[scope:], step.If)
	return len(guard) == 0 || len(guard) == 1 && guard[0] == match
}

// valueHome is the step that changes a field: the last one, which wins, of
// the scenario that is on if it has one.
type valueHome struct {
	rule, step int
	path       string // the step's own, which may name every item of a list
	any        bool   // the step changes every value
}

// findValueChange is where the rules change the field at path of f.
func (a *app) findValueChange(f flow, path, match string) (home valueHome, found bool) {
	scope, ok := valueScope(f)
	if !ok {
		return home, false
	}
	for i, r := range a.rules {
		if found && r.Scenario != a.rules[home.rule].Scenario {
			break // the scenario's rules come first, and keep the field
		}
		if doc, ok := a.valueRule(r, scope); ok {
			for j, s := range doc.Then {
				if changesValue(doc, s, len(scope), path, match) {
					at, _ := stepValue(s)
					home, found = valueHome{i, j, at, len(doc.When) == len(scope) && len(s.If) == 0}, true
				}
			}
		}
	}
	return home, found
}

// saveValueChanges writes changes to f's endpoint into its rule.
func (a *app) saveValueChanges(f flow, changes []valueChange) error {
	scope, ok := valueScope(f)
	if !ok {
		return nil
	}
	next := slices.Clone(a.rules)
	// A new change joins the scenario that is on; one made before stays in
	// the rule that has it.
	scenario := capture.ActiveScenario(a.rules)
	home := -1
	docs := map[int]capture.RewriteDocument{}
	for i, r := range next {
		if doc, ok := a.valueRule(r, scope); ok {
			doc.When, doc.Then = slices.Clone(doc.When), slices.Clone(doc.Then)
			docs[i] = doc
			if home < 0 && len(doc.When) == len(scope) && r.Scenario == scenario {
				home = i
			}
		}
	}
	if home < 0 {
		home, next = len(next), append(next, capture.Rule{Type: capture.RuleRewrite, Scenario: scenario, ScenarioActive: scenario != ""})
		docs[home] = capture.RewriteDocument{When: scope}
	}
	touched := map[int]bool{home: true}
	for _, c := range changes {
		var guard capture.Conditions
		if !c.any && c.match != "" {
			guard = capture.Conditions{c.match}
		}
		placed := false
		for _, i := range slices.Sorted(maps.Keys(docs)) {
			if placed && next[i].Scenario != scenario {
				break // the scenario has its own; what always applies stays
			}
			doc, kept := docs[i], []capture.RewriteAction(nil)
			for _, s := range doc.Then {
				at, _ := stepValue(s)
				// A change under the replaced value, or to one item of every.
				inside := strings.HasPrefix(at, c.path+".") || strings.HasPrefix(at, c.path+"[") || at != c.path && coversPath(c.path, at)
				same := at == c.path && changesValue(doc, s, len(scope), c.path, c.match)
				if inside || same {
					touched[i] = true
				}
				if inside || same && (c.remove || placed) {
					continue
				}
				if same {
					placed = true
					s = valueStep(nil, c.path, c.value)
					if len(doc.When) == len(scope) {
						s.If = guard
					} else if guard == nil {
						doc.When = doc.When[:len(scope)]
					}
				}
				kept = append(kept, s)
			}
			doc.Then = kept
			docs[i] = doc
		}
		if !placed && !c.remove {
			doc := docs[home]
			doc.Then = append(doc.Then, valueStep(guard, c.path, c.value))
			docs[home] = doc
		}
	}
	for _, i := range slices.Backward(slices.Sorted(maps.Keys(touched))) {
		if len(docs[i].Then) == 0 {
			next = slices.Delete(next, i, i+1)
			continue
		}
		text, err := marshalRewrite(docs[i])
		if err != nil {
			return err
		}
		next[i].Target = text
		if err := capture.ValidateRules(next[i : i+1]); err != nil {
			return err
		}
	}
	if !a.applyRuleChanges(next) {
		return fmt.Errorf("%s", a.ruleUI.problem)
	}
	return nil
}

// ruleText is a value of a rule as its field shows it: JSON, or a header's text.
func ruleText(path string, value any) string {
	if rewriteJSONTarget(path) {
		raw, _ := json.Marshal(value, json.Deterministic(true))
		return string(raw)
	}
	if status, ok := value.(int); ok {
		return strconv.Itoa(status)
	}
	text, _ := value.(string)
	return text
}

func sameValue(path, a, b string) bool {
	if a == b || !rewriteJSONTarget(path) {
		return a == b
	}
	x, y := jsontext.Value(a), jsontext.Value(b)
	plain := jsontext.PreserveRawStrings(false)
	order := jsontext.ReorderRawObjects(true)
	return x.Compact(plain, order) == nil && y.Compact(plain, order) == nil && string(x) == string(y)
}

// valueReader reads a message's fields by their rule paths, each once.
func valueReader(read func(path string) (string, bool)) func(string) (string, bool) {
	type value struct {
		text string
		ok   bool
	}
	seen := map[string]value{}
	return func(path string) (string, bool) {
		v, ok := seen[path]
		if !ok {
			v.text, v.ok = read(path)
			seen[path] = v
		}
		return v.text, v.ok
	}
}

func bodyValues(body string) func(string) (string, bool) {
	valid := jsontext.Value(body).IsValid()
	return valueReader(func(path string) (string, bool) {
		if path == textPath(true) || path == textPath(false) {
			return body, true
		}
		if !valid || !rewriteJSONTarget(path) {
			return "", false
		}
		return capture.JSONField(body, path)
	})
}

// valueNote is what happened to one field, and what will.
type valueNote struct {
	was   string // what the server or client sent, when a rule changed it
	added bool   // a rule added the field
	next  string // what new messages get, when that differs
}

func (n valueNote) changed() bool { return n.was != "" || n.added }

// before draws the replaced value, struck out, ahead of the current one. text
// draws values the way the current one is drawn.
func (n valueNote) before(t *ui.Theme, text func(string) ui.Element) {
	p := uikit.Colors(t)
	if n.added {
		uikit.Tip(uikit.Glyph(addedIcon).Style(style.TextColor(p.DiffAdded), style.NoShrink(true)).Label(locales.ValueAdded()), locales.ValueAdded())
	} else if n.was != "" {
		uikit.Tip(text(n.was).Style(style.TextColor(p.DiffRemoved), style.Strikethrough(true), style.SingleLine(true), style.MinWidth(0), style.Shrink(1), style.Ellipsis("…")),
			locales.ValueOriginal()+" "+n.was)
	}
}

// after draws what new messages get, behind the current value.
func (n valueNote) after(t *ui.Theme, text func(string) ui.Element) {
	if n.next != "" {
		n.arrow(t, text).Style(style.MinWidth(0), style.Shrink(1), style.Ellipsis("…"))
		uikit.Tip(uikit.Glyph(pendingIcon).Style(style.NoShrink(true)).Label(locales.ValuePending()), locales.ValuePending())
	}
}

func (n valueNote) arrow(t *ui.Theme, text func(string) ui.Element) ui.Element {
	return uikit.Tip(text("→ "+n.next).Style(style.TextColor(uikit.Colors(t).DiffAdded), style.SingleLine(true)),
		locales.ValuePending()+" · "+n.next)
}

// changedAlpha tints a changed line, and the lines beside it, alike.
const changedAlpha = 0.14

// changedFill is the face of a value a rule put there.
func changedFill(t *ui.Theme) style.Color { return uikit.Colors(t).DiffAdded.Alpha(changedAlpha) }

// valueNotes says beside each changed field what the server or client sent,
// and what new messages will get when a rule saved since then changes it.
// show is how a field's value may be shown.
func (a *app) valueNotes(f flow, request bool, read func(path string) (string, bool), show func(path, value string) string) map[string]valueNote {
	notes := map[string]valueNote{}
	side := "response."
	if request {
		side = "request."
	}
	for path, before := range f.originals {
		now, ok := read(path)
		if !strings.HasPrefix(path, side) || !ok || sameValue(path, before, now) {
			continue
		}
		if before == "" {
			notes[path] = valueNote{added: true}
		} else {
			notes[path] = valueNote{was: show(path, before)}
		}
	}
	scope, ok := valueScope(f)
	if !ok {
		return notes
	}
	for _, r := range a.rules {
		doc, ok := a.valueRule(r, scope)
		if !ok {
			continue
		}
		for _, s := range doc.Then {
			at, v := stepValue(s)
			if !strings.HasPrefix(at, side) {
				continue
			}
			for _, path := range itemPaths(read, at) {
				now, ok := read(path)
				next := ruleText(path, v)
				if !ok || sameValue(path, next, now) {
					continue
				}
				before := now
				if original, changed := f.originals[path]; changed {
					before = original
				}
				if !changesValue(doc, s, len(scope), path, a.oldValueCondition(path, before)) {
					continue
				}
				note := notes[path]
				note.next = show(path, next)
				notes[path] = note
			}
		}
	}
	return notes
}

// shortValue is a JSON value on the one line a note has.
func shortValue(_, value string) string {
	line := jsontext.Value(value)
	_ = line.Compact()
	return clamp(string(line), 60)
}

// ruleNode is the node a rule's body path names in a parsed body.
func ruleNode(root *jsonc.Node, path string) *jsonc.Node {
	_, rest, _ := strings.Cut(path, ".json")
	if root == nil || rest == "" {
		return root
	}
	keys, err := condition.JSONPath(strings.TrimPrefix(rest, "."))
	if err != nil {
		return nil
	}
	at := make(jsonc.JSONPath, len(keys))
	for i, key := range keys {
		switch k := key.(type) {
		case int:
			at[i] = jsonc.IndexSegment(k)
		case string:
			at[i] = jsonc.KeySegment(k)
		}
	}
	return jsonc.FindNodeAtLocation(root, at)
}

// markBodyValues shows valueNotes in the body as a diff does: the line as it
// was sent above a changed one, and the line new messages get below.
func (a *app) markBodyValues(view *editor.State, root *jsonc.Node, text string, f flow, request bool) {
	t := ui.Untrack(ui.Current().Theme)
	read := bodyValues(text)
	var shown map[string]valueNote
	sync := func() {
		notes := a.valueNotes(f, request, read, shortValue)
		if shown != nil && maps.Equal(notes, shown) {
			return
		}
		shown = notes
		var blocks []editor.Block
		var lines []editor.LineBackground
		view.DiffBase = nil
		if note := notes[textPath(request)]; note != (valueNote{}) {
			// Text has no fields to mark: the gutter shows the changed lines.
			if note.changed() {
				view.DiffBase = editor.NewBuffer(f.originals[textPath(request)])
				blocks = append(blocks, valueLine(0, true, locales.BodyChanged(), locales.ChangedByRuleTip(), rulesIcon, uikit.Colors(t).DiffAdded, false))
			}
			if note.next != "" {
				blocks = append(blocks, valueLine(0, true, locales.BodyPending(), locales.ValuePending(), pendingIcon, uikit.Colors(t).DiffAdded, false))
			}
		}
		for _, path := range slices.Sorted(maps.Keys(notes)) {
			if path == textPath(request) {
				continue
			}
			node := ruleNode(root, path)
			if node == nil {
				continue
			}
			note := notes[path]
			first, last := view.Buffer.Pos(node.Offset), view.Buffer.Pos(node.Offset+node.Length)
			line := func(value string) string {
				return view.Buffer.Line(first.Line)[:first.Col] + value + view.Buffer.Line(last.Line)[last.Col:]
			}
			if note.changed() {
				lines = append(lines, editor.LineBackground{First: first.Line, Last: last.Line, Color: changedFill(t)})
				blocks = append(blocks, valueLine(first.Line, true, line(note.was), locales.ValueOriginal(), nil, uikit.Colors(t).DiffRemoved, true))
			}
			if note.next != "" {
				blocks = append(blocks, valueLine(last.Line, false, line(note.next), locales.ValuePending(), pendingIcon, uikit.Colors(t).DiffAdded, false))
			}
		}
		view.LineBackgrounds = lines
		view.SetBlocks(blocks)
		view.Refresh()
	}
	sync()
	onModelChange(sync)
}

// valueLine is a line of a body as it was, struck out, or will be, beside the
// real one. icon marks what it is, with label as its tip; a struck line needs
// none.
func valueLine(line int, above bool, text, label string, icon *ui.SVG, ink style.Color, struck bool) editor.Block {
	return editor.Block{Line: line, Above: above, Label: label + " " + strings.TrimSpace(text), Content: func(e ui.Element, _ editor.Block) {
		t := ui.Untrack(ui.Current().Theme)
		// The editor lays a block out inside the text's margins, but fills a
		// line's background across them: reach as far, and let it clip.
		e.Draw(func(p *ui.Painter, r ui.Rect) {
			pad := 2 * t.Space(uikit.SpaceXL)
			p.Fill(ui.Rect{X: r.X - t.Space(uikit.SpaceXS), Y: r.Y, W: r.W + pad, H: r.H}, ink.Alpha(changedAlpha), 0)
		})
		e.Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(t.Space(uikit.SpaceM)), style.PaddingEnd(t.Space(uikit.SpaceM))).Children(func() {
			ui.Row().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				// The indent stands apart so it is not struck out, in spaces
				// that keep their width at the end of a line.
				value := strings.TrimLeft(text, " \t")
				uikit.DataBody(strings.Repeat("\u00a0", len(text)-len(value))).Style(style.SingleLine(true), style.NoShrink(true))
				uikit.DataBody(value).Style(style.TextColor(ink), style.Strikethrough(struck), style.SingleLine(true), style.MinWidth(0), style.Shrink(1), style.Ellipsis("…"))
			})
			if icon != nil {
				uikit.Tip(uikit.Glyph(icon).Style(style.NoShrink(true)), label)
			}
		})
	}}
}

// valueEdit is the small editor a captured value's menu opens over it.
type valueEdit struct {
	open   bool
	at     ui.Rect // the value, in the window
	source flow
	path   string
	before string // what the server or client sent; empty when unknown
	match  string // the condition naming it; empty when it must not be copied
	old    string // before, as the editor shows it
	quoted bool   // the value is a JSON string, so what is typed is one too
	text   string
	any    bool
	every  bool // change the field in every item of the list
}

// valueEditItem adds the item that changes one captured value in later
// messages. now is empty for a value the capture hides. A field a rule
// cannot name keeps the item, disabled.
func (a *app) valueEditItem(m *ui.Menu, f flow, path, now string, at func() ui.Rect) {
	label, icon := locales.ValueEdit(), editIcon
	if path == delayPath {
		label, icon = locales.ValueDelay(), delayIcon
	}
	m.Item(label).Icon(menuIcon(icon)).Disabled(path == "").OnClick(act(func() {
		v := valueEdit{open: true, at: at(), source: f, path: path, before: now, quoted: rewriteJSONTarget(path) && strings.HasPrefix(now, `"`)}
		if original, changed := f.originals[path]; changed && now != "" {
			v.before = original
		}
		v.match = a.oldValueCondition(path, v.before)
		home, ok := a.findValueChange(f, path, v.match)
		v.any, v.every = home.any, ok && home.path != path
		if ok && path == delayPath {
			doc, _ := capture.ReadRewrite(a.rules[home.rule].Target)
			v.text = doc.Then[home.step].Delay
		}
		if v.match != "" {
			v.old, v.text = plainValue(path, v.before), plainValue(path, now)
		}
		a.valueEdit = v
	}))
}

func (a *app) valueEditItems(m *ui.Menu, f flow, path, now string, at func() ui.Rect) {
	a.valueEditItem(m, f, path, now, at)
	a.valueRestoreItem(m, f, path, now)
}

// valueRestoreItem offers to stop changing a field, when a rule does, and
// reports whether it did.
func (a *app) valueRestoreItem(m *ui.Menu, f flow, path, now string) bool {
	if original, changed := f.originals[path]; changed {
		now = original
	}
	match := a.oldValueCondition(path, now)
	home, ok := a.findValueChange(f, path, match)
	if ok {
		label := locales.ValueRestore()
		if path == delayPath {
			label = locales.ValueNoDelay()
		}
		m.Item(label).Icon(menuIcon(restoreIcon)).OnClick(act(func() {
			if err := a.saveValueChanges(f, []valueChange{{path: home.path, match: match, remove: true}}); err != nil {
				a.fail(locales.ValueRestore(), err)
			}
		}))
	}
	return ok
}

// plainValue is a value as people type it: a JSON string without its quotes.
func plainValue(path, value string) string {
	if text := ""; rewriteJSONTarget(path) && strings.HasPrefix(value, `"`) && json.Unmarshal([]byte(value), &text) == nil {
		return text
	}
	return value
}

// jsonValueItems adds the items that change the JSON node at path, or the
// whole body, in later messages.
func (a *app) jsonValueItems(m *ui.Menu, f flow, request bool, path, value, body string, at func() ui.Rect) {
	if value != "" && value[0] != '{' && value[0] != '[' {
		a.valueEditItem(m, f, path, value, at)
	}
	// The change may be to an object or list around the value.
	for _, around := range append(enclosingPaths(path, bodyPath(request)), textPath(request)) {
		if around != path {
			value = ""
		}
		if a.valueRestoreItem(m, f, around, value) {
			break
		}
	}
	_, scoped := valueScope(f)
	m.Item(locales.JsonEdit()).Icon(menuIcon(jsonIcon)).Disabled(!scoped || !jsontext.Value(body).IsValid()).OnClick(act(func() {
		buf := editor.NewBuffer(body)
		buf.SetLanguage(editor.LanguageNamed("json"))
		view := &editor.State{Buffer: buf, SoftWrap: true, NoScrollPastEnd: true, DiffBase: editor.NewBuffer(body), ChangeColumn: true, Label: locales.JsonEditTitle()}
		tree, _ := jsonc.ParseTree(body)
		if node := ruleNode(tree, path); path != "" && node != nil {
			view.Select(node.Offset, node.Offset)
		}
		a.jsonEdit = jsonEdit{open: true, source: f, request: request, body: body, view: view}
	}))
}

// textValueItems adds the items that change a body that is not JSON.
func (a *app) textValueItems(m *ui.Menu, f flow, request bool) {
	a.valueRestoreItem(m, f, textPath(request), "")
	_, scoped := valueScope(f)
	body, notice := f.bodyPreview(!request)
	side := 0
	if request {
		side = 1
	}
	readable := scoped && notice == "" && utf8.ValidString(body) && !f.bodyBinary(side, body) && f.kind == ""
	m.Item(locales.BodyEdit()).Icon(menuIcon(editIcon)).Disabled(!readable).OnClick(act(func() {
		buf := editor.NewBuffer(body)
		if _, kind, ok := strings.Cut(f.contentType(!request), "/"); ok {
			buf.SetLanguage(editor.LanguageNamed(kind))
		}
		view := &editor.State{Buffer: buf, SoftWrap: true, NoScrollPastEnd: true, DiffBase: editor.NewBuffer(body), ChangeColumn: true, Label: locales.BodyEditTitle()}
		a.jsonEdit = jsonEdit{open: true, source: f, request: request, text: true, body: body, view: view}
	}))
}

// textPath is a rule's name for a whole body that is not JSON.
func textPath(request bool) string {
	if request {
		return "request.body"
	}
	return "response.body"
}

// bodyPath is a rule's name for a whole JSON body.
func bodyPath(request bool) string {
	if request {
		return "request.json"
	}
	return "response.json"
}

// enclosingPaths are path and the paths of the objects and lists around it,
// out to the whole body at root.
func enclosingPaths(path, root string) []string {
	var paths []string
	for len(path) > len(root) {
		paths = append(paths, path)
		path = path[:strings.LastIndexAny(path, ".[")]
	}
	return append(paths, root)
}

// rewriteBreadcrumb is a rule's name for the node a body reader's caret is
// in, or empty for the whole body and for one a rule cannot name.
func rewriteBreadcrumb(path jsonc.BreadcrumbPath, request bool) string {
	if len(path.Segments) < 2 {
		return ""
	}
	var name strings.Builder
	name.WriteString(bodyPath(request))
	for _, part := range path.Segments[1:] {
		switch {
		case part.Segment.IsIndex:
			name.WriteString("[" + strconv.Itoa(part.Segment.Index) + "]")
		case rewriteJSONKey(part.Segment.Key):
			name.WriteString("." + part.Segment.Key)
		default:
			return ""
		}
	}
	return name.String()
}

// value is what the editor's text means in a rule.
func (v *valueEdit) value() (any, error) {
	if v.quoted {
		return v.text, nil
	}
	if v.path == delayPath {
		text := strings.TrimSpace(v.text)
		if _, err := strconv.ParseFloat(text, 64); err == nil {
			text += "s"
		}
		return text, nil
	}
	return rewriteValue(v.path, v.text)
}

func (a *app) saveValueEdit() error {
	v := &a.valueEdit
	value, err := v.value()
	if err != nil {
		return err
	}
	home, saved := a.findValueChange(v.source, v.path, v.match)
	if v.every {
		return a.closeValueEdit(valueChange{path: everyPath(v.path), any: true, value: value})
	}
	c := valueChange{path: v.path, match: v.match, any: v.any, value: value}
	if saved && home.path != v.path {
		// It was every item, and is now only this one.
		return a.closeValueEdit(valueChange{path: home.path, remove: true}, c)
	}
	if v.match != "" && !v.any && sameValue(v.path, ruleText(v.path, value), v.before) {
		// The value the server sends needs no rule.
		if !saved {
			v.open = false
			return nil
		}
		c.remove = true
	}
	return a.closeValueEdit(c)
}

func (a *app) closeValueEdit(changes ...valueChange) error {
	if err := a.saveValueChanges(a.valueEdit.source, changes); err != nil {
		return err
	}
	a.valueEdit.open = false
	return nil
}

// openFullRewrite continues in the rule that changes the value, or drafts one.
func (a *app) openFullRewrite() error {
	v := &a.valueEdit
	value, err := v.value()
	if err != nil {
		return err
	}
	v.open = false
	if home, ok := a.findValueChange(v.source, v.path, v.match); ok {
		a.editRule(home.rule, a.rules[home.rule])
		a.ruleUI.rewrite.rows[home.step].value = ruleText(v.path, value)
		a.openRules()
		return nil
	}
	a.draftValueRewrite(v.source, v.path, v.before)
	d := &a.ruleUI.rewrite
	d.rows[0].value = ruleText(v.path, value)
	if v.path == delayPath {
		d.rows[0].action, d.rows[0].path = "delay", ""
	}
	if v.every {
		d.rows[0].path = everyPath(v.path)
	}
	if v.any || v.every {
		d.when = d.when[:2]
	}
	a.rewriteOpen = true
	return nil
}

func (a *app) valueEditPopover(t *ui.Theme) {
	open := bindField(&a.valueEdit.open)
	ui.Show(open.Get, func() {
		ui.Overlay(func() {
			v := &a.valueEdit
			anchor := ui.Box().PassThrough(true).Style(style.Position(style.Absolute),
				style.Left(v.at.X), style.Top(v.at.Y), style.Width(v.at.W), style.Height(v.at.H))
			ui.PopoverBase(anchor, open, func(panel ui.Element) {
				uikit.PopoverPanel(panel).Label(locales.ValueEdit()).Style(style.Width(uikit.WidthWide), style.Padding(uikit.PopoverPadding), style.Gap(t.Space(uikit.SpaceM)))
				problem := ui.NewSignal("")
				try := func(fn func() error) func() {
					return act(func() {
						problem.Set("")
						if err := fn(); err != nil {
							problem.Set(err.Error())
						}
					})
				}
				save := try(a.saveValueEdit)
				scope, _ := valueScope(v.source)
				name, hint := v.path, locales.RewriteValue()
				if v.path == delayPath {
					name, hint = locales.Delay(), "2s"
				}
				uikit.Tip(uikit.Meta(name).Style(style.SingleLine(true), style.Font(uikit.FontMono)), strings.Join(scope, "\n"))
				in := uikit.Input(bindField(&v.text))
				in.Label(locales.RewriteValue()).Placeholder(hint).Style(style.Width(style.Fill), style.Font(uikit.FontMono))
				in.OnSubmit(save)
				in.AutoFocus()
				in.SetTextSelection(0, len([]rune(v.text)))
				if common := commonValues[v.path]; len(common) > 0 {
					ui.Row().Style(style.Gap(t.Space(uikit.SpaceXS))).Children(func() {
						for _, text := range common {
							uikit.CompactButton(text).OnClick(func() {
								v.text = text
								save()
							})
						}
					})
				}
				every := ui.NewSignal(v.every)
				ui.Watch(every.Get, func(on, _ bool) { v.every = on })
				if rewriteJSONTarget(v.path) && everyPath(v.path) != "" {
					uikit.Checkbox(every, locales.ValueEditEvery())
				}
				if v.match != "" {
					only := ui.NewSignal(!v.any && !v.every)
					ui.Watch(only.Get, func(on, _ bool) { v.any = !on })
					// Every item is changed whatever its value. The box stays, so
					// the one just clicked does not move.
					ui.Watch(every.Get, func(on, _ bool) { only.Set(!on) })
					uikit.Checkbox(only, locales.ValueEditOnly(clamp(v.old, 32))).Disabled(every.Get)
				} else if v.path != delayPath && (v.before != "" || !strings.HasPrefix(v.path, "request.query.")) {
					uikit.Meta(locales.ValueEditSecret())
				}
				ui.Show(func() bool { return problem.Get() != "" }, func() { uikit.ErrorText(problem.Get) })
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
					uikit.LinkButton(locales.ValueEditMore()).OnClick(try(a.openFullRewrite))
					ui.Spacer()
					uikit.PrimaryButton(locales.SaveRule()).OnClick(save)
				})
			})
		})
	})
}

// jsonEdit is a captured JSON body being edited for later messages.
type jsonEdit struct {
	open    bool
	source  flow
	request bool
	text    bool // the body is not JSON, so it is saved whole
	body    string
	view    *editor.State
}

// diffJSON emits the smallest values that turn before into after, by their
// rule paths. A rule cannot add or remove a field, or name every key: the
// object or list around such a change is emitted whole.
func diffJSON(path, before, after string, emit func(path, before, after string)) {
	if sameValue(path, before, after) {
		return
	}
	switch before[0] {
	case '{':
		var old, next map[string]jsontext.Value
		if after[0] != '{' || json.Unmarshal([]byte(before), &old) != nil || json.Unmarshal([]byte(after), &next) != nil || len(old) != len(next) {
			break
		}
		keys := slices.Sorted(maps.Keys(old))
		if slices.ContainsFunc(keys, func(key string) bool {
			value, ok := next[key]
			return !ok || !rewriteJSONKey(key) && !sameValue(path, string(old[key]), string(value))
		}) {
			break
		}
		for _, key := range keys {
			diffJSON(path+"."+key, string(old[key]), string(next[key]), emit)
		}
		return
	case '[':
		var old, next []jsontext.Value
		if after[0] != '[' || json.Unmarshal([]byte(before), &old) != nil || json.Unmarshal([]byte(after), &next) != nil || len(old) != len(next) {
			break
		}
		for i := range old {
			diffJSON(path+"["+strconv.Itoa(i)+"]", string(old[i]), string(next[i]), emit)
		}
		return
	}
	emit(path, before, after)
}

// changes are the fields the edited text changes, or false while it is not JSON.
func (e *jsonEdit) changes() ([]valueChange, bool) {
	if e.text {
		path, after := textPath(e.request), documentText(e.view.Buffer)
		if after == e.body {
			return nil, true
		}
		original, changed := e.source.originals[path]
		return []valueChange{{path: path, any: true, value: after, remove: changed && original == after}}, true
	}
	after := strings.TrimSpace(e.view.Buffer.String())
	if !jsontext.Value(after).IsValid() {
		return nil, false
	}
	var out []valueChange
	ok := true
	diffJSON(bodyPath(e.request), strings.TrimSpace(e.body), after, func(path, before, after string) {
		value, err := rewriteValue(path, after)
		ok = ok && err == nil
		c := valueChange{path: path, any: true, value: value}
		if original, changed := e.source.originals[path]; changed {
			before, c.remove = original, sameValue(path, original, after)
		}
		c.match = before
		out = append(out, c)
	})
	return out, ok
}

func (a *app) saveJSONEdit() error {
	changes, ok := a.jsonEdit.changes()
	if !ok || len(changes) == 0 {
		return nil
	}
	for i, c := range changes {
		changes[i].match = a.oldValueCondition(c.path, c.match)
		if home, ok := a.findValueChange(a.jsonEdit.source, c.path, changes[i].match); ok && home.path != c.path {
			// A rule for every item still changes it, so its own value is kept.
			changes[i].remove = false
		}
	}
	if err := a.saveValueChanges(a.jsonEdit.source, changes); err != nil {
		return err
	}
	a.jsonEdit = jsonEdit{}
	return nil
}

func (a *app) jsonEditModal(t *ui.Theme) {
	open := bindField(&a.jsonEdit.open)
	uikit.Modal(open, locales.JsonEditTitle(), func() {
		e := &a.jsonEdit
		title, hint := locales.JsonEditTitle(), locales.JsonEditHint()
		if e.text {
			title, hint = locales.BodyEditTitle(), locales.BodyEditHint()
		}
		view := e.view
		view.Font = editor.Font{Family: uikit.FontMono, Size: uikit.TextBody}
		view.Theme = uikit.EditorThemeFor(t, true)
		status, problem, ready := ui.NewSignal(locales.JsonEditNone()), ui.NewSignal(""), ui.NewSignal(false)
		check := func() {
			text := view.Buffer.String()
			var errs []jsonc.ParseError
			if !e.text {
				_, errs = jsonc.ParseTree(text, jsonc.ParseOptions{DisallowComments: true})
			}
			var found []editor.Diagnostic
			for _, err := range errs {
				found = append(found, editor.Diagnostic{Start: err.Offset, End: err.Offset + err.Length, Severity: editor.SeverityError, Message: jsonc.GetParseErrorMessage(err.Error)})
			}
			view.SetDiagnostics(view.Buffer.Version(), found)
			changes, ok := e.changes()
			ready.Set(ok && len(changes) > 0)
			problem.Set("")
			switch {
			case !ok:
				status.Set(locales.JsonEditInvalid())
			case len(changes) == 0:
				status.Set(locales.JsonEditNone())
			default:
				var names []string
				for _, c := range changes {
					name := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(c.path, textPath(e.request)), bodyPath(e.request)), ".")
					names = append(names, cmp.Or(name, locales.JsonEditAll()))
				}
				status.Set(locales.JsonEditFields(strings.Join(names, ", ")))
			}
		}
		ui.Watch(view.Version, func(_, _ uint64) { check() })
		uikit.DialogColumn(uikit.DialogMedium).Children(func() {
			uikit.DialogTitle(title)
			uikit.Meta(e.source.method+" "+e.source.host+e.source.path).Style(style.SingleLine(true), style.Font(uikit.FontMono))
			ui.Box().Style(style.Height(uikit.HeightRow*15), style.MinHeight(0), style.Shrink(1), style.Width(style.Fill), style.BorderWidth(1), style.BorderColor(uikit.P.Border), style.Radius(uikit.RadiusControl), style.Overflow(style.Clip)).Children(func() {
				editor.View(view).Style(style.Grow(1), style.Width(style.Fill)).FocusRing(true).Focus()
			})
			uikit.Meta(hint)
			ui.Show(func() bool { return problem.Get() != "" }, func() { uikit.ErrorText(problem.Get) })
			uikit.DialogFooter().Children(func() {
				uikit.Tip(uikit.Meta(status.Get).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)).Role(ui.RoleStatus), status.Get)
				uikit.SecondaryButton(locales.Cancel()).OnClick(func() { open.Set(false) })
				uikit.PrimaryButton(locales.SaveRule()).Disabled(func() bool { return !ready.Get() }).OnClick(act(func() {
					if err := a.saveJSONEdit(); err != nil {
						problem.Set(err.Error())
					}
				}))
			})
		})
	})
}

// headerReader reads a side's headers by their rule paths.
func headerReader(headers http.Header) func(string) (string, bool) {
	return func(path string) (string, bool) {
		_, name, ok := strings.Cut(path, ".header.")
		if values := headers[http.CanonicalHeaderKey(name)]; ok && len(values) > 0 {
			return values[0], true
		}
		return "", false
	}
}

// queryRulePath is a rule's name for the URL parameter called name, or empty for
// one a rule cannot name.
func queryRulePath(name string) string {
	if name == "" || strings.ContainsAny(name, " \t\r\n:=<>()") {
		return ""
	}
	return "request.query." + name
}

// changedByRules is what rules did to f, one per line: the fields they
// changed, or the recorded actions when those are not known.
func changedByRules(f flow) string {
	if len(f.originals) > 0 {
		// Items of one list read as one line.
		items := map[string][]string{}
		for path := range f.originals {
			every := cmp.Or(everyPath(path), path)
			items[every] = append(items[every], path)
		}
		var fields []string
		for every, paths := range items {
			switch {
			case len(paths) > 1:
				fields = append(fields, every)
			case paths[0] == delayPath:
				fields = append(fields, locales.Delay())
			default:
				fields = append(fields, paths[0])
			}
		}
		slices.Sort(fields)
		// Where it was sent matters as much as what changed.
		for _, action := range f.actions {
			if strings.HasPrefix(action, "Map Remote · ") {
				fields = slices.Insert(fields, 0, action)
			}
		}
		return strings.Join(fields, "\n")
	}
	var did []string
	for _, action := range f.actions {
		// Session-wide conditions are not rules, and a failed one did nothing.
		if action != "No Caching" && !strings.HasPrefix(action, "Network · ") && !strings.HasPrefix(action, "Network conditions · ") && !strings.HasSuffix(action, " failed") {
			did = append(did, action)
		}
	}
	return strings.Join(did, "\n")
}

// resultNotes are what rules do to a response's status and time.
type resultNotes struct{ status, delay valueNote }

func (a *app) resultNotes(f flow) resultNotes {
	var n resultNotes
	n.status = a.valueNotes(f, false, func(path string) (string, bool) {
		return strconv.Itoa(f.status), path == "response.status"
	}, func(_, value string) string { return value })["response.status"]
	_, n.delay.added = f.originals[delayPath]
	if home, ok := a.findValueChange(f, delayPath, ""); ok && !n.delay.added {
		doc, _ := capture.ReadRewrite(a.rules[home.rule].Target)
		n.delay.next = "+" + doc.Then[home.step].Delay
	}
	return n
}

// resultMenu adds the right-click menu that changes a response's status or
// time to el, if a rule can.
func (a *app) resultMenu(el ui.Element, f *flow, path string) ui.Element {
	if f == nil || f.kind != "" || f.status == 0 || f.conn.error != "" {
		return el
	}
	now := ""
	if path != delayPath {
		now = strconv.Itoa(f.status)
	}
	return uikit.ContextMenu(el, func(m *ui.Menu) { a.valueEditItems(m, *f, path, now, el.Bounds) })
}
