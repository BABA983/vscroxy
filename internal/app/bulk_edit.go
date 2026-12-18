package app

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// bulkPreviewState is the part of a rename and a search replace that the
// bulk-edit dialog owns: the checked changes and their validation. Both
// features build these changes from a snapshot and apply only checked ones.
type bulkPreviewState struct {
	open, preview bool
	changes       []variableMatch
	current       int
	problem       string
	warning       string
}

func (s *bulkPreviewState) checkedCount() int {
	n := 0
	for i := range s.changes {
		if s.changes[i].Checked {
			n++
		}
	}
	return n
}

func (s *bulkPreviewState) checkedChanges() []variableMatch {
	return slices.DeleteFunc(slices.Clone(s.changes), func(m variableMatch) bool { return !m.Checked })
}

// bulkChangeList is the #44 bulk-edit preview: one group per resource, one
// label per field, one checkbox per change. Search replacement renders the
// very same list, with its expansion and any secret mask already in the change.
func (a *app) bulkChangeList(t *ui.Theme, changes []variableMatch) {
	resource, field := "", ""
	for i := range changes {
		m := &changes[i]
		if m.Resource != resource {
			resource, field = m.Resource, ""
			ui.Row().Key("resource-"+resource).Style(style.Height(uikit.HeightRow), style.Width(style.Fill), style.Align(style.Center)).Children(func() {
				uikit.BodyStrong(resource).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			})
		}
		if m.Field != field {
			field = m.Field
			ui.Row().Key(fmt.Sprintf("field-%s-%s", resource, field)).Style(style.Height(uikit.HeightControlSmall), style.Width(style.Fill)).Children(func() {
				uikit.Meta(field).Style(style.SingleLine(true))
			})
		}
		row := ui.Row().Key(fmt.Sprintf("bulk-change-%d", i)).Style(style.Height(uikit.HeightRow), style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)),
			style.Align(style.Center), style.Padding(0, t.Space(uikit.SpaceM)), style.Hover(style.Background(style.Palette.SurfaceHover)))
		row.Children(func() {
			// A checked change is the reader's: it writes back to the change
			// the dialog counts and applies.
			checked := ui.NewSignal(m.Checked)
			ui.Watch(checked.Get, func(v, _ bool) {
				if m.Checked != v {
					m.Checked = v
					changed()
				}
			})
			uikit.Checkbox(checked, m.location()).Style(style.NoShrink(true))
			ui.Row().Style(style.Width(48), style.NoShrink(true), style.Justify(style.End)).Children(func() {
				if m.Line > 0 {
					uikit.Meta(fmt.Sprint(m.Line)).Style(style.FontFeatures("tnum"))
				}
			})
			bulkChangeLine(*m).Style(style.Grow(1), style.MinWidth(0))
			if m.ScopeLabel != "" {
				uikit.Meta(m.ScopeLabel).Style(style.Width(160), style.SingleLine(true), style.NoShrink(true))
			}
		})
	}
}

// bulkChangeLine shows one change with the matched bytes struck through and
// the replacement beside them, as a search result shows its inline replace.
func bulkChangeLine(m variableMatch) ui.Element {
	return bulkEditLine(m.Text, m.Start, m.End, m.Replacement, m.Line, locales.OpenVariableReference(m.Field))
}

// bulkEditLine draws a line with its changed range struck through and the
// replacement added after it. It is used by the preview and by Search rows.
func bulkEditLine(text string, start, end int, replacement string, line int, label string) ui.Element {
	c := ui.Current()
	size := uikit.Scaled(uikit.TextData)
	if start < 0 || end < start || end > len(text) || replacement == "" {
		return ui.RichText(func() { ui.Text(text).Style(style.FontSize(size)) }).
			Style(style.Font(uikit.FontMono), style.FontSize(size), style.Grow(1), style.MinWidth(0), style.SingleLine(true)).Label(label)
	}
	// Limit the surrounding context, never the match itself.
	from, to := max(0, start-48), min(len(text), end+48)
	from += strings.LastIndexAny(text[from:start], "\r\n") + 1
	if i := strings.IndexAny(text[end:to], "\r\n"); i >= 0 {
		to = end + i
	}
	for from < start && !utf8.RuneStart(text[from]) {
		from++
	}
	for to > end && to < len(text) && !utf8.RuneStart(text[to]) {
		to--
	}
	spans := make([]ui.Span, 0, 6)
	if from > 0 && text[from-1] != '\n' && text[from-1] != '\r' {
		spans = append(spans, ui.Span{Text: "…", Style: style.Of(style.FontSize(size), style.TextColor(uikit.Colors(ui.Untrack(c.Theme)).Faint))})
	}
	spans = append(spans,
		ui.Span{Text: text[from:start], Style: style.FontSize(size)},
		ui.Span{Text: text[start:end], Style: style.Of(style.FontSize(size), style.Strikethrough(true),
			style.TextColor(uikit.Colors(ui.Untrack(c.Theme)).Faint))},
		ui.Span{Text: replacement, Style: style.Of(style.FontSize(size), style.TextColor(uikit.Colors(ui.Untrack(c.Theme)).DiffAdded))},
		ui.Span{Text: text[end:to], Style: style.FontSize(size)},
	)
	if to < len(text) && text[to] != '\n' && text[to] != '\r' {
		spans = append(spans, ui.Span{Text: "…", Style: style.Of(style.FontSize(size), style.TextColor(uikit.Colors(ui.Untrack(c.Theme)).Faint))})
	}
	return ui.Spans(spans).Style(style.Font(uikit.FontMono), style.FontSize(size), style.Grow(1), style.MinWidth(0), style.SingleLine(true)).Label(label)
}

type plannedUse struct {
	match       variableMatch
	replacement string
}

type plannedField struct {
	owner, key, code string
	collection       string
	oldText, newText string
	uses             []plannedUse
	doc              *requestDocument
	ref              variableFieldRef
	edits            []editor.Edit
}

// Validate the whole selection before writing any resource. In particular,
// never rename a definition while silently dropping a stale reference.
func (a *app) planBulkChanges(changes []variableMatch, snippet func(variableMatch) string) ([]*plannedField, []variableMatch, bool) {
	type fieldKey struct {
		owner, key, code string
		index            int
	}
	byField := map[fieldKey]*plannedField{}
	var plans, fields []*plannedField
	var values []variableMatch
	for _, m := range changes {
		// A result can be opened between scanning and applying. Resolve the
		// draft now and validate the original bytes before touching either copy.
		if m.Owner == "saved" {
			for _, d := range a.documents {
				if d.savedKey == m.Key {
					m.Owner, m.Key = "document", d.debugKey
					break
				}
			}
		}
		if m.Kind == "definition" {
			// Rename owns the definition's new name; there is no byte range.
			values = append(values, m)
			continue
		}
		key := fieldKey{m.Owner, m.Key, m.Code, m.Index}
		plan := byField[key]
		if plan == nil {
			plan = &plannedField{owner: m.Owner, key: m.Key, code: m.Code, collection: m.Collection,
				oldText: m.Text}
			if bulkValueOwner(m.Owner) {
				if current, found := a.bulkValue(m); !found || current != m.Text {
					return nil, nil, false
				}
			} else {
				ref, doc, found := a.variableResolveField(m)
				if !found || !m.revision.matches(doc, m.Code, ref, m.Text) {
					return nil, nil, false
				}
				plan.ref, plan.doc = ref, doc
			}
			byField[key], plans = plan, append(plans, plan)
		} else if m.Text != plan.oldText || m.revision != plan.uses[0].match.revision {
			return nil, nil, false
		}
		plan.uses = append(plan.uses, plannedUse{match: m, replacement: snippet(m)})
	}
	for _, plan := range plans {
		if !plan.prepare() {
			return nil, nil, false
		}
		if bulkValueOwner(plan.owner) {
			m := plan.uses[0].match
			m.Replacement = plan.newText
			values = append(values, m)
		} else {
			fields = append(fields, plan)
		}
	}
	return fields, values, len(changes) > 0
}

// Both the serialized result and MyGo's simultaneous edits refer to oldText.
func (p *plannedField) prepare() bool {
	slices.SortFunc(p.uses, func(x, y plannedUse) int { return x.match.Start - y.match.Start })
	var out strings.Builder
	last, viewBase := 0, 0
	joined := false
	for _, use := range p.uses {
		m := use.match
		// The previous edit ends at a valid boundary. Count CRLFs only
		// in the next span, not the full prefix for every match.
		start, end, ok := editorRange(p.oldText[last:], m.Start-last, m.End-last)
		if !ok || m.Start == m.End || !utf8.ValidString(use.replacement) {
			return false
		}
		out.WriteString(p.oldText[last:m.Start])
		joined = joined || strings.HasSuffix(out.String(), "\r") && strings.HasPrefix(use.replacement, "\n")
		out.WriteString(use.replacement)
		joined = joined || strings.HasSuffix(out.String(), "\r") && strings.HasPrefix(p.oldText[m.End:], "\n")
		last = m.End
		if p.ref.state != nil {
			p.edits = append(p.edits, editor.Edit{Start: viewBase + start, End: viewBase + end, Text: use.replacement})
			viewBase += end
		}
	}
	out.WriteString(p.oldText[last:])
	p.newText = out.String()
	// MyGo keeps existing breaks distinct. When deletion makes a CR and
	// LF neighbors, read the joined bytes together as a single break.
	if joined && p.ref.state != nil {
		p.edits = []editor.Edit{{End: p.ref.state.Buffer.Len(), Text: p.newText}}
	}
	return true
}

// bulkValueOwner separates values held in maps and folder rows from the
// request/folder text fields variableFieldRef resolves.
func bulkValueOwner(owner string) bool {
	switch owner {
	case searchValueEnvInitial, searchValueEnvCurrent, searchValueGlobalInitial,
		searchValueGlobalCurrent, searchValueFolderDef, searchValueFolderCurrent:
		return true
	}
	return false
}

// bulkCommitOptions is what a caller adds around the shared write: how a
// value or a draft's saved copy is changed on the copies, and what to report.
type bulkCommitOptions struct {
	label      string
	done       string
	value      func(state *variableStateCopy, m variableMatch, text string) (library, local bool)
	savedDraft func(state *variableStateCopy, plan *plannedField) bool
}

// commitBulkEdits writes the library once from copies, then adopts memory
// and editor buffers. A refused write leaves requests, folders, environments
// and every draft as they were; the writeLibrary conflict view owns the retry.
func (a *app) commitBulkEdits(fields []*plannedField, values []variableMatch, state variableStateCopy, o bulkCommitOptions) bool {
	order := cloneFolderOrder(a.library.folderOrder)
	beforeData, err := cloneVariableState(state)
	if err != nil {
		a.fail(o.label, err)
		return false
	}
	before := undoState{data: beforeData, folderOrder: order, library: true, vars: true}
	libraryChanged := false
	for _, plan := range fields {
		switch plan.owner {
		case "saved":
			if setCopiedRequestField(&state, plan) {
				libraryChanged = true
			}
		case "folder":
			if setCopiedFolderField(&state, plan) {
				libraryChanged = true
			}
		}
	}
	localChanged := false
	for _, m := range values {
		if o.value == nil {
			continue
		}
		library, local := o.value(&state, m, m.Replacement)
		if !library && !local {
			return false
		}
		libraryChanged, localChanged = libraryChanged || library, localChanged || local
	}
	// An open tab may be dirty with edits the reader never saved. Change the
	// saved copy for the file, not the draft: the reader's own changes stay
	// only in the tab, and its baseline becomes the changed saved request.
	baselines := map[*requestDocument]savedRequest{}
	for _, plan := range fields {
		if plan.owner != "document" || plan.doc == nil || plan.doc.savedKey == "" || plan.doc.assetID == "" {
			continue
		}
		if o.savedDraft != nil && !o.savedDraft(&state, plan) {
			continue
		}
		saved := savedRequestForDoc(state.requests, plan.doc)
		if saved == nil {
			continue
		}
		baselines[plan.doc] = documentBaseline(a, *saved, plan.doc.savedKey)
		libraryChanged = true
	}
	if libraryChanged {
		if err := a.writeLibrary(state.requests, state.folders); err != nil {
			a.fail(o.label, err)
			return false // no live state moved
		}
	}
	if localChanged {
		a.envs, a.globals, a.globalsCurrent = state.envs, state.globals, state.globalsCurrent
		a.folderCurrent, a.folderCredentials = state.folderCurrent, state.folderCredentials
	}
	// Only now, after the files are safe, touch the drafts and their buffers.
	for _, plan := range fields {
		if plan.owner != "document" || plan.doc == nil {
			continue
		}
		plan.applyDraft(a)
		if baseline, found := baselines[plan.doc]; found {
			plan.doc.baseline = baseline
		}
	}
	if localChanged {
		if err := a.saveLocalEnvs(); err != nil {
			a.fail(locales.Variables(), err)
		}
	}
	// One group per changed resource: a bulk rename spanning two files is
	// undone as one operation, after checking both files on disk.
	afterData, err := cloneVariableState(state)
	if err != nil {
		a.fail(o.label, err)
		return true
	}
	after := undoState{data: afterData, folderOrder: order, library: true, vars: true}
	handle := a.recordUndo(undoRecord{code: "bulk.edit", label: o.label,
		before: before, after: after})
	if o.done != "" {
		a.undoNotice(o.done, handle)
	}
	a.invalidate()
	return true
}

// bulkPreviewDialog is the shared bulk-edit dialog body. Rename wraps its
// first step in the same modal; search replacement opens straight here.
func (a *app) bulkPreviewDialog(t *ui.Theme, s *bulkPreviewState, title, subtitle string, extra func(), footer func(int)) {
	c := ui.Current()
	size := c.Size()
	// A small preview should not leave a page of empty space below the last
	// change. Keep the old ceiling for a large rename or Replace All.
	wanted := float32(200 + min(len(s.changes), 12)*28)
	uikit.DialogColumn(uikit.DialogLarge).Style(style.Height(func() float32 {
		return min(max(wanted, 200), size.Get().Height-80)
	})).Children(func() {
		uikit.DialogTitle(title)
		uikit.Meta(subtitle)
		if s.warning != "" {
			uikit.ErrorText(s.warning)
		}
		if s.problem != "" {
			uikit.ErrorText(s.problem)
		}
		if extra != nil {
			extra()
		}
		uikit.Caption(derive(func() string { return locales.RenameChangeCount(s.checkedCount(), len(s.changes)) }).Get)
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
			a.bulkChangeList(t, s.changes)
		})
		if footer != nil {
			// The actions say how many changes they make: they are made
			// anew as the boxes change, never while a field is typed in.
			ui.DynamicOn(derive(func() int { return s.checkedCount() }).Get, footer)
		}
	})
}
