package app

import (
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
)

// variableRenameState is the two-step VS Code rename: ask for the name, then
// review every change before a byte of the library is written.
type variableRenameState struct {
	bulkPreviewState
	target variableTarget
	input  string
}

// variableReferencesState is the References view of one variable name.
type variableReferencesState struct {
	open    bool
	impact  bool
	target  variableTarget
	matches []variableMatch
	current int
	reveal  variableReveal
}

// variableReveal asks a field built on a later frame to show the match. It is
// one pending location, as the Problems panel's pending focus is.
type variableReveal struct {
	revision         fieldRevision
	owner, key, code string
	name             string
	start, end       int
	posted           bool
}

func (a *app) openVariableRename(target variableTarget) {
	a.variableRefs.open = false
	s := &a.variableRename
	s.open, s.preview = true, false
	s.target = target
	s.input, s.problem, s.warning = target.Name, "", ""
	s.changes, s.current = nil, 0
	a.invalidate()
}

func (a *app) openVariableReferences(target variableTarget) {
	a.variableRename.open = false
	s := &a.variableRefs
	s.open, s.target, s.impact = true, target, false
	s.matches, s.current = a.variableMatches(target.Name), 0
	s.reveal = variableReveal{}
	a.invalidate()
}

func (a *app) openVariableImpact(target variableTarget) {
	a.openVariableReferences(target)
	s := &a.variableRefs
	s.impact = true
	s.matches = slices.DeleteFunc(s.matches, func(m variableMatch) bool { return m.Kind == "definition" || m.Scope != target.Scope })
}

// prepareVariableRename validates the new name and builds the preview. The
// preview keeps one checkbox per change; nothing is written until Apply.
func (a *app) prepareVariableRename() {
	s := &a.variableRename
	s.problem, s.warning = "", ""
	name := strings.TrimSpace(s.input)
	switch {
	case name == "":
		s.problem = locales.VariableNameCannotBeEmpty()
	case strings.ContainsAny(name, "{}") || containsSpace(name):
		s.problem = locales.VariableNameRules()
	}
	if s.problem != "" {
		return
	}
	changes := renameChanges(a.variableMatches(s.target.Name), s.target)
	if len(changes) == 0 {
		s.problem = locales.NoVariableUsesInScope()
		return
	}
	if name == s.target.Name {
		s.problem = locales.VariableNameUnchanged()
		return
	}
	s.changes, s.current, s.preview = changes, 0, true
	if a.variableCollision(s.target, name) {
		s.warning = locales.VariableNameAlreadyInScope(name, s.target.Scope.label())
	}
	a.invalidate()
}

// variableCollision warns about another definition of the new name in the
// chosen scope; renaming onto one would merge two different variables.
func (a *app) variableCollision(target variableTarget, name string) bool {
	if name == target.Name {
		return false
	}
	env := func(vars map[string]string) bool { _, ok := vars[name]; return ok }
	switch target.Scope.Kind {
	case "Environment":
		for i := range a.envs {
			if a.envs[i].Name == target.Scope.Path {
				return env(a.envs[i].Vars) || env(a.envs[i].Current)
			}
		}
	case "Global":
		return env(a.globals) || env(a.globalsCurrent)
	case "Collection", "Folder":
		for i := range a.folders {
			if a.folders[i].Path != target.Scope.Path {
				continue
			}
			for _, v := range a.folders[i].Variables {
				if strings.TrimSpace(v.Name) == name {
					return true
				}
			}
		}
	}
	return false
}

// variableStateCopy holds the library and scope state a rename would change.
// Nothing is adopted until writeLibrary succeeds, so a refusal leaves memory,
// disk and open drafts agreeing with each other.
type variableStateCopy struct {
	requests          []savedRequest
	folders           []request.Folder
	envs              []environment
	globals           map[string]string
	globalsCurrent    map[string]string
	folderCurrent     map[string]map[string]string
	folderCredentials map[string]map[string]bool
}

// copyVariableState deep-copies the library assets through their own JSON
// format. Maps inside environments are copied directly.
func copyVariableState(a *app) (variableStateCopy, error) {
	requests, err := cloneLibraryValue(a.requests)
	if err != nil {
		return variableStateCopy{}, err
	}
	folders, err := cloneLibraryValue(a.folders)
	if err != nil {
		return variableStateCopy{}, err
	}
	s := variableStateCopy{
		requests: requests, folders: folders,
		envs:    slices.Clone(a.envs),
		globals: maps.Clone(a.globals), globalsCurrent: maps.Clone(a.globalsCurrent),
		folderCurrent: map[string]map[string]string{}, folderCredentials: map[string]map[string]bool{},
	}
	for i := range s.envs {
		s.envs[i].Vars = maps.Clone(s.envs[i].Vars)
		s.envs[i].Current = maps.Clone(s.envs[i].Current)
		s.envs[i].Credentials = maps.Clone(s.envs[i].Credentials)
	}
	for path, values := range a.folderCurrent {
		s.folderCurrent[path] = maps.Clone(values)
	}
	for path, marks := range a.folderCredentials {
		s.folderCredentials[path] = maps.Clone(marks)
	}
	return s, nil
}

func cloneLibraryValue[T any](value T) (T, error) {
	var out T
	data, err := json.Marshal(value)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(data, &out)
	return out, err
}

// applyVariableRename plans every checked change first, writes the library
// from copies, and only then updates live definitions, documents and editor
// buffers. A refused write leaves the whole app as it was and hands the draft
// bytes to the ordinary save-conflict view.
func (a *app) applyVariableRename() bool {
	s := &a.variableRename
	if s.warning != "" { // The dialog shows it.
		return false
	}
	to := strings.TrimSpace(s.input)
	checked := s.checkedChanges()
	if len(checked) == 0 {
		a.warn(locales.NoVariableChangesSelected())
		return false
	}
	for i := range checked {
		if checked[i].Kind == "definition" {
			if a.variableCollision(variableTarget{Scope: checked[i].Scope, Name: checked[i].Text}, to) {
				a.warn(locales.VariableNameAlreadyInScope(to, checked[i].Scope.label()))
				return false
			}
			checked[i].Replacement = to
		}
	}
	fields, definitions, ok := a.planBulkChanges(checked, func(m variableMatch) string {
		if m.Kind == "reference" {
			return "{{" + to + "}}"
		}
		return to
	})
	if !ok {
		a.warn(locales.BulkEditStale())
		return false
	}
	state, err := copyVariableState(a)
	if err != nil {
		a.fail(locales.RenameVariable(), err)
		return false
	}
	target := s.target
	sets := map[string]variableSet{}
	accepted := a.commitBulkEdits(fields, definitions, state, bulkCommitOptions{
		label: locales.RenameVariable(),
		done:  locales.RenamedVariable(target.Name, to),
		value: func(state *variableStateCopy, m variableMatch, text string) (bool, bool) {
			if !state.renameDefinition(m, text) {
				return false, false
			}
			return m.Owner == folderDefinitionOwner, m.Owner != folderDefinitionOwner
		},
		savedDraft: func(state *variableStateCopy, plan *plannedField) bool {
			saved := savedRequestForDoc(state.requests, plan.doc)
			if saved == nil {
				return false
			}
			code := savedFieldCodeForDocument(plan.code, saved)
			ref, found := variableSavedField(saved, code)
			if !found || ref.text == nil {
				return false
			}
			renamed, found := a.renameInSavedText(*ref.text, plan, saved.Collection, target, sets)
			return found && setSavedField(saved, code, renamed)
		},
	})
	if accepted {
		s.open, s.preview = false, false
	}
	return accepted
}

// savedFieldCodeForDocument maps an open draft's header-row code onto the
// header block a saved request carries when it has no stored rows.
func savedFieldCodeForDocument(code string, saved *savedRequest) string {
	if strings.HasPrefix(code, "header-") && code != problemFieldHeaderRaw && len(saved.HeaderList) == 0 {
		return problemFieldHeaderRaw
	}
	return code
}

// documentBaseline is the saved request in the form a document compares
// against, including the fields the editor derives when it opens a file.
func documentBaseline(a *app, saved savedRequest, key string) savedRequest {
	var d requestDocument
	d.load(a, saved, key)
	return d.value()
}

func savedRequestForDoc(requests []savedRequest, d *requestDocument) *savedRequest {
	for i := range requests {
		if requests[i].key() == d.savedKey && requests[i].ID == d.assetID {
			return &requests[i]
		}
	}
	return nil
}

// parsedVarUse is one reference in a field, found by the same parsers the
// preview uses. Offsets are in that field's text.
type parsedVarUse struct {
	Start, End int
}

// parsedUsesForScope lists the parsed refs of one name that resolve to the
// renamed scope. Occurrences in comments, longer names and shadowed scopes
// never count, so a draft's prose cannot shift which saved ref is renamed.
func (a *app) parsedUsesForScope(text, kind, collection string, target variableTarget, sets map[string]variableSet) []parsedVarUse {
	var out []parsedVarUse
	switch kind {
	case "reference":
		scope, _ := a.variableScopeFor(collection, target.Name, sets)
		if scope != target.Scope {
			return out
		}
		for _, ref := range request.VariableRefs(text) {
			if ref.Name == target.Name {
				out = append(out, parsedVarUse{Start: ref.Start, End: ref.End})
			}
		}
	case "script":
		fallback, _ := a.variableScopeFor(collection, target.Name, sets)
		for _, ref := range scriptVariableRefs(text) {
			if ref.Name != target.Name {
				continue
			}
			scope, ok := scriptScope(ref.Store, collection, a.activeEnv, fallback)
			if ok && scope == target.Scope {
				out = append(out, parsedVarUse{Start: ref.Start, End: ref.End})
			}
		}
	}
	return out
}

// renameInSavedText transfers checked uses from a draft to the saved field.
// Each draft use is matched to the saved ref at the same ordinal among parsed
// refs of its name and kind. If the two fields disagree on that count, the
// ordinals cannot be trusted and every saved ref resolving to the scope is
// renamed, leaving the saved copy consistent on its own.
func (a *app) renameInSavedText(savedText string, plan *plannedField, collection string, target variableTarget, sets map[string]variableSet) (string, bool) {
	type savedEdit struct {
		start, end  int
		replacement string
	}
	var edits []savedEdit
	to := strings.TrimSpace(a.variableRename.input)
	for _, kind := range []string{"reference", "script"} {
		draftRefs := a.parsedUsesForScope(plan.oldText, kind, plan.collection, target, sets)
		savedRefs := a.parsedUsesForScope(savedText, kind, collection, target, sets)
		if len(draftRefs) != len(savedRefs) {
			replacement := to
			if kind == "reference" {
				replacement = "{{" + to + "}}"
			}
			for _, ref := range savedRefs {
				edits = append(edits, savedEdit{ref.Start, ref.End, replacement})
			}
			continue
		}
		for i, ref := range draftRefs {
			use := plannedUse{}
			found := false
			for _, candidate := range plan.uses {
				if candidate.match.Kind == kind && candidate.match.Start == ref.Start {
					use, found = candidate, true
					break
				}
			}
			if found && i < len(savedRefs) {
				edits = append(edits, savedEdit{savedRefs[i].Start, savedRefs[i].End, use.replacement})
			}
		}
	}
	slices.SortStableFunc(edits, func(x, y savedEdit) int { return y.start - x.start })
	text := savedText
	changed := false
	for _, edit := range edits {
		if edit.start < 0 || edit.end > len(text) || edit.start > edit.end {
			continue
		}
		text = text[:edit.start] + edit.replacement + text[edit.end:]
		changed = true
	}
	return text, changed
}

func setSavedField(r *savedRequest, code, text string) bool {
	ref, ok := variableSavedField(r, code)
	if !ok || ref.text == nil {
		return false
	}
	*ref.text = text
	if strings.HasPrefix(code, "header-") && code != problemFieldHeaderRaw && len(r.HeaderList) > 0 {
		// The rows are the source of truth; the block the send reads is
		// regenerated from them, as requestDocument.value() does.
		r.Headers = headerRowsText(r.HeaderList)
	}
	return true
}

func setCopiedRequestField(s *variableStateCopy, plan *plannedField) bool {
	for i := range s.requests {
		if s.requests[i].key() == plan.key {
			return setSavedField(&s.requests[i], plan.code, plan.newText)
		}
	}
	return false
}

func setCopiedFolderField(s *variableStateCopy, plan *plannedField) bool {
	for i := range s.folders {
		if s.folders[i].Path == plan.key {
			ref, ok := variableFolderField(&s.folders[i], plan.code)
			if !ok || ref.text == nil {
				return false
			}
			*ref.text = plan.newText
			return true
		}
	}
	return false
}

// renameDefinition renames a row or map key in the copied scope state. Local
// Current overrides follow the row so their values stay with the new name.
func (s *variableStateCopy) renameDefinition(m variableMatch, to string) bool {
	switch m.Owner {
	case "env-initial", "env-current":
		for i := range s.envs {
			if s.envs[i].Name != m.Key {
				continue
			}
			values := s.envs[i].Current
			if m.Owner == "env-initial" {
				values = s.envs[i].Vars
			}
			if !renameMapKey(values, m.Text, to) {
				return false
			}
			if marks := s.envs[i].Credentials; marks[m.Text] {
				_, initial := s.envs[i].Vars[m.Text]
				_, current := s.envs[i].Current[m.Text]
				if !initial && !current {
					delete(marks, m.Text)
				}
				marks[to] = true
			}
			return true
		}
	case "global-initial":
		return renameMapKey(s.globals, m.Text, to)
	case "global-current":
		return renameMapKey(s.globalsCurrent, m.Text, to)
	case "folder-def":
		for i := range s.folders {
			if s.folders[i].Path != m.Key || m.Index < 0 || m.Index >= len(s.folders[i].Variables) {
				continue
			}
			v := &s.folders[i].Variables[m.Index]
			if strings.TrimSpace(v.Name) != m.Text {
				return false
			}
			v.Name = to
			s.renameFolderCurrent(m.Key, m.Text, to)
			return true
		}
	}
	return false
}

func renameMapKey(values map[string]string, from, to string) bool {
	value, ok := values[from]
	if !ok {
		return false
	}
	delete(values, from)
	values[to] = value
	return true
}

func (s *variableStateCopy) renameFolderCurrent(path, from, to string) {
	if values := s.folderCurrent[path]; values != nil {
		if v, ok := values[from]; ok {
			delete(values, from)
			values[to] = v
		}
	}
	if marks := s.folderCredentials[path]; marks[from] {
		delete(marks, from)
		marks[to] = true
	}
}

// variableResolveField finds the current pointer for a change captured in the
// preview. A saved key is looked up again because a save may have replaced the
// slice since the preview opened.
func (a *app) variableResolveField(m variableMatch) (variableFieldRef, *requestDocument, bool) {
	switch m.Owner {
	case "document":
		for _, d := range a.documents {
			if d.debugKey == m.Key {
				ref, ok := variableDocumentField(d, m.Code)
				return ref, d, ok
			}
		}
	case "saved":
		for i := range a.requests {
			if a.requests[i].key() == m.Key {
				ref, ok := variableSavedField(&a.requests[i], m.Code)
				return ref, nil, ok
			}
		}
	case "folder":
		for i := range a.folders {
			if a.folders[i].Path == m.Key {
				ref, ok := variableFolderField(&a.folders[i], m.Code)
				return ref, nil, ok
			}
		}
	}
	return variableFieldRef{}, nil, false
}

// One simultaneous edit gives the buffer one undo step, independent of
// the workspace undo record for files and definitions.
func (p *plannedField) applyDraft(a *app) {
	ref, d, code := p.ref, p.doc, p.code
	value := p.newText
	if ref.state != nil {
		ref.state.Buffer.EditWithLineEndings(p.edits...)
		value = documentText(ref.state.Buffer)
	} else {
		if input := a.fieldInput(d, ref.text); input != nil {
			start, end := p.uses[0].match.Start, p.uses[len(p.uses)-1].match.End
			input.replace(utf8.RuneCountInString(p.oldText[:start]), utf8.RuneCountInString(p.oldText[:end]),
				p.newText[start:len(p.newText)-(len(p.oldText)-end)])
		}
	}
	switch code {
	case problemFieldBody:
		d.bodyTextField().commit(value)
		return
	case problemFieldPre, problemFieldPost:
		d.scriptText(code == problemFieldPost).commit(value)
		return
	case problemFieldURL:
		d.setURL(value)
		return
	}
	*ref.text = value
	if ref.seen != nil && ref.state != nil {
		*ref.seen = value
	}
	switch {
	case code == problemFieldHeaderRaw:
		d.commitHeaderBlock()
	case strings.HasPrefix(code, "header-"):
		d.commitHeaderRows()
	case strings.HasPrefix(code, problemFieldFormPrefix):
		d.commitFormFields()
	}
}

// openVariableMatch closes the list and asks the target editor to reveal the
// range on the next frame, once the tab and its editor have been built.
func (a *app) openVariableMatch(m variableMatch) {
	a.variableRefs.open = false
	a.variableRefs.reveal = variableReveal{
		owner: m.Owner, key: m.Key, code: m.Code, revision: m.revision,
		name: m.Text, start: m.Start, end: m.End,
	}
	switch m.Owner {
	case "document":
		if _, d, ok := a.variableResolveField(m); ok {
			a.activateDocument(d)
		} else {
			a.variableRefs.reveal = variableReveal{}
		}
	case "saved":
		a.openSaved(m.Key)
	case "folder", folderDefinitionOwner:
		a.openFolder(m.Key)
	case "env-initial", "env-current":
		a.openEnvironment(m.Key)
	case "global-initial", "global-current":
		a.editGlobals()
		a.varsOpen = true
	}
	// Choose the tab before the next build so its editor can take the selection.
	if d := a.requestDocument; d != nil && (m.Owner == "saved" && d.savedKey == m.Key || m.Owner == "document" && d.debugKey == m.Key) {
		d.urlFocus = false
		d.composeTab = variableTabForCode(m.Code)
		switch m.Code {
		case problemFieldPre, problemFieldPost:
			d.scriptTab = boolInt(m.Code == problemFieldPost)
		case "graphql-query", "graphql-vars":
			d.graphqlTab = boolInt(m.Code == "graphql-vars")
		case problemFieldHeaderRaw:
			d.headerBulk = true
		}
	}
	a.invalidate()
}
