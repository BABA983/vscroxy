package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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
				uikit.BodyStrong(resource).Grow(1).MinWidth(0).SingleLine()
			})
		}
		if m.Field != field {
			field = m.Field
			ui.Row().Key(fmt.Sprintf("field-%s-%s", resource, field)).Style(style.Height(uikit.HeightControlSmall), style.Width(style.Fill)).Children(func() {
				uikit.Meta(field).SingleLine()
			})
		}
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		row := ui.Row().Key(fmt.Sprintf("bulk-change-%d", i)).Style(style.Height(uikit.HeightRow), style.Width(style.Fill), style.Gap(t.Space(uikit.SpaceM)), style.Align(style.Center), style.Padding(0, t.Space(uikit.SpaceM)))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if row.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			row.Background(t.SurfaceHover)
		}
		row.Children(func() {
			uikit.Checkbox(&m.Checked, m.location()).Shrink(0)
			ui.Row().Style(style.Width(48), style.NoShrink(true), style.Justify(style.End)).Children(func() {
				if m.Line > 0 {
					uikit.Meta(fmt.Sprint(m.Line)).FontFeatures("tnum")
				}
			})
			bulkChangeLine(*m).Style(style.Grow(1), style.MinWidth(0))
			if m.ScopeLabel != "" {
				uikit.Meta(m.ScopeLabel).Width(160).SingleLine().Ellipsis("…").Shrink(0)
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
	lineStart := strings.LastIndex(text[:start], "\n") + 1
	lineEnd := strings.IndexByte(text[end:], '\n')
	if lineEnd < 0 {
		lineEnd = len(text)
	} else {
		lineEnd += end
	}
	from, to := max(lineStart, end-48), min(lineEnd, start+48)
	spans := make([]ui.Span, 0, 6)
	if from > lineStart {
		spans = append(spans, ui.Span{Text: "…", Style: style.Of(style.FontSize(size), style.TextColor(uikit.Colors(c.Theme()).Faint))})
	}
	spans = append(spans,
		ui.Span{Text: text[from:start], Style: style.FontSize(size)},
		ui.Span{Text: text[start:end], Style: style.Of(style.FontSize(size), style.Strikethrough(true),
			style.TextColor(uikit.Colors(c.Theme()).Faint))},
		ui.Span{Text: replacement, Style: style.Of(style.FontSize(size), style.TextColor(uikit.Colors(c.Theme()).DiffAdded))},
		ui.Span{Text: text[end:to], Style: style.FontSize(size)},
	)
	if to < lineEnd {
		spans = append(spans, ui.Span{Text: "…", Style: style.Of(style.FontSize(size), style.TextColor(uikit.Colors(c.Theme()).Faint))})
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
}

func planKey(m variableMatch) string {
	return m.Owner + "\x00" + m.Key + "\x00" + m.Code
}

// planBulkChanges resolves every checked change against the live field and
// drops one whose captured range no longer holds the same bytes. Applying
// from these plans keeps offsets stable even when several matches share a
// field, and an unopened saved request uses the same path as a draft.
func (a *app) planBulkChanges(changes []variableMatch, snippet func(variableMatch) string) ([]*plannedField, []variableMatch, bool) {
	fields, byField := []*plannedField{}, map[string]*plannedField{}
	var values []variableMatch
	ok := true
	for _, m := range changes {
		if m.Kind == "definition" {
			// Rename owns the definition's new name; there is no byte range.
			values = append(values, m)
			continue
		}
		if bulkValueOwner(m.Owner) {
			if current, found := a.bulkValue(m); !found || current != m.Text {
				continue // the value changed since the preview
			}
			values = append(values, m)
			continue
		}
		ref, doc, found := a.variableResolveField(m)
		// An editor buffer newer than the captured string owns that field;
		// do not write at offsets from a stale snapshot.
		if !found || ref.state != nil && ref.state.Buffer.String() != *ref.text {
			continue
		}
		text := ref.current()
		if m.Start < 0 || m.End > len(text) || m.Start > m.End ||
			m.Text[m.Start:m.End] != text[m.Start:m.End] {
			continue
		}
		key := planKey(m)
		plan := byField[key]
		if plan == nil {
			plan = &plannedField{owner: m.Owner, key: m.Key, code: m.Code, collection: m.Collection,
				oldText: text, newText: text, doc: doc}
			byField[key], fields = plan, append(fields, plan)
		}
		if text != plan.oldText {
			continue
		}
		plan.uses = append(plan.uses, plannedUse{match: m, replacement: snippet(m)})
	}
	for _, plan := range fields {
		// Later offsets first so earlier ones keep their positions.
		slices.SortStableFunc(plan.uses, func(x, y plannedUse) int { return y.match.Start - x.match.Start })
		text := plan.oldText
		lastStart := len(text) + 1
		for _, use := range plan.uses {
			m := use.match
			if m.End > len(text) || m.Start >= lastStart || text[m.Start:m.End] != m.Text[m.Start:m.End] {
				continue // overlapping or displaced change: never write at a shifted offset
			}
			text = text[:m.Start] + use.replacement + text[m.End:]
			lastStart = m.Start
		}
		plan.newText = text
	}
	if len(fields)+len(values) == 0 {
		ok = false
	}
	return fields, values, ok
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
		for _, use := range plan.uses {
			ref, _, found := a.variableResolveField(use.match)
			if !found || !replaceVariableText(ref, use.match, use.replacement) {
				continue
			}
			a.syncVariableField(plan.doc, ref, plan.code)
		}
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
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	// A small preview should not leave a page of empty space below the last
	// change. Keep the old ceiling for a large rename or Replace All.
	wanted := float32(200 + min(len(s.changes), 12)*28)
	uikit.DialogColumn(uikit.DialogLarge).Height(min(max(wanted, 200), height-80)).Children(func() {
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
		checked := s.checkedCount()
		uikit.Caption(locales.RenameChangeCount(checked, len(s.changes)))
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Padding(0, t.Space(uikit.SpaceXS))).Children(func() {
			a.bulkChangeList(t, s.changes)
		})
		if footer != nil {
			footer(checked)
		}
	})
}
