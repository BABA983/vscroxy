package app

import (
	"cmp"
	"encoding/json/v2"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/internal/brand"
	"github.com/baba983/vscroxy/internal/lifecycle"
	"github.com/baba983/vscroxy/internal/markers"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const (
	problemOwnerAssertions = brand.Name + ".request.assertions"
	problemOwnerScripts    = brand.Name + ".request.scripts"
	problemOwnerVariables  = brand.Name + ".request.variables"
	problemOwnerImports    = brand.Name + ".imports"

	problemFieldURL         = "url"
	problemFieldBody        = "body"
	problemFieldPre         = "pre-request-script"
	problemFieldPost        = "post-response-script"
	problemFieldChecks      = "checks"
	problemFieldDescription = "description"
	problemFieldHeaderRaw   = "header-bulk"
	problemFieldImport      = "import"

	// Form rows and auth strings name the exact authored field a marker
	// came from, so a code action can rewrite that field's range.
	problemFieldFormPrefix = "form-"
	problemFieldAuthPrefix = "auth:"

	problemResourcePrefix = brand.Name + ":request/"
	problemResourceImport = brand.Name + ":import"
)

var problemSeverities = []markers.Severity{markers.Error, markers.Warning, markers.Info, markers.Hint}

// Only the table rows need cloning: editors mutate those in place. Comparing
// unchanged strings (including the body) shares their backing storage.
type problemInputKey struct {
	document                      *requestDocument
	url, headers, body, pre, post string
	collection, method, protocol  string
	bodyMode, bodyFile            string
	headerBulk                    bool
	checks                        request.Checks
	auth                          request.Auth
	graphQL                       request.GraphQLBody
	forms, headerRows             []request.Field
	config                        any
}

type problemDocument struct {
	input problemInputKey
	// Keep both defined and missing references: either can change on a
	// scope edit. An empty value is distinct from an absent name.
	variables []request.ResolvedVariable
	auth      request.Auth
}

// variablesResolver is the seam the contract test counts. The default calls
// the same request.Request.ResolveVariables the Variables panel uses.
type variablesResolver func(savedRequest, request.Context, map[string]string) []request.ResolvedVariable

// problemsState is the panel's view state. Signatures keep a producer from
// firing an unchanged marker set on every change: a build may come several times for
// one edit, and Debug variables are read on each pass.
type problemsState struct {
	query     string
	filter    ui.Element
	focusNext bool // the filter field takes the keyboard on the next tick
	show      [4]bool
	collapsed map[string]bool
	selection int
	// signatures holds the last marker set written for resource|owner.
	signatures map[string]string
	docKeys    map[string]*problemDocument
	scopes     problemScopes
	// resolveVariables is replaceable by the contract test to count reads.
	resolveVariables variablesResolver
	importLines      []string
	// pendingFocus waits for an editor the click just brought on screen.
	pendingFocus string
	pendingLine  int
	pendingCol   int
	// caret target and its fixes belong to the focused authoring field.
	// They drive the editor's Cmd/Ctrl+. menu and the palette command.
	caret       *quickFixTarget
	caretFixes  []quickFix
	fixMenuOpen bool
	// variableCaret names the {{variable}} under the caret even when it is
	// defined and has no quick fix. It feeds Rename and Find All References.
	variableCaret *quickFixTarget
	subscription  lifecycle.Disposable
	takeChanges   func() map[string]bool
	index         *problemIndex
}

func (a *app) initProblems() {
	if a.markers != nil {
		return
	}
	a.markers = markers.New()
	a.problems.show = [4]bool{true, true, true, true}
	a.problems.selection = -1 // no marker is current until one is chosen or navigated to
	a.problems.signatures = make(map[string]string)
	a.problems.docKeys = make(map[string]*problemDocument)
	a.problems.resolveVariables = func(r savedRequest, in request.Context, vars map[string]string) []request.ResolvedVariable {
		return r.Request.ResolveVariables(in, vars, nil)
	}
	a.problems.subscription = a.subscribeProblems()
}

// problemService makes the service available to apps built as test literals
// as well as to a fully initialized window.
func (a *app) problemService() *markers.Service {
	if a.markers == nil {
		a.initProblems()
	}
	return a.markers
}

func problemResource(d *requestDocument) string { return problemResourcePrefix + d.debugKey }

func (a *app) documentForProblem(resource string) *requestDocument {
	if !strings.HasPrefix(resource, problemResourcePrefix) {
		return nil
	}
	key := strings.TrimPrefix(resource, problemResourcePrefix)
	for _, d := range a.problemDocuments() {
		if d.debugKey == key {
			return d
		}
	}
	return nil
}

// problemDocuments are the documents whose markers are still live: open
// tabs, the inspected capture's draft and a capture draft kept for later.
func (a *app) problemDocuments() []*requestDocument {
	var out []*requestDocument
	seen := make(map[*requestDocument]bool)
	add := func(d *requestDocument) {
		if d != nil && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	for _, d := range a.documents {
		add(d)
	}
	add(a.live)
	for _, d := range a.flowDrafts {
		add(d)
	}
	return out
}

// problemResourceLabel names a resource as the panel shows it. A captured
// draft keeps the request's own name rather than its generated UUID.
func (a *app) problemResourceLabel(resource string) string {
	if resource == problemResourceImport {
		return locales.ImportReview()
	}
	if d := a.documentForProblem(resource); d != nil {
		return d.title()
	}
	return strings.TrimPrefix(resource, problemResourcePrefix)
}

// writeProblems replaces one owner's markers for a resource unless it would
// write the same set again.
func (a *app) writeProblems(owner, resource string, list []markers.Marker) {
	service := a.problemService()
	key := resource + "|" + owner
	signature := markers.Signature(list)
	if a.problems.signatures[key] == signature {
		return
	}
	a.problems.signatures[key] = signature
	service.ChangeOne(owner, resource, list)
}

// clearDocumentProblems releases all markers owned by a closed or deleted
// request, whatever producer last wrote them.
func (a *app) clearDocumentProblems(d *requestDocument) {
	if d == nil {
		return
	}
	a.clearProblemResource(problemResource(d))
}

func (a *app) clearProblemResource(resource string) {
	delete(a.problems.docKeys, resource)
	for _, owner := range []string{problemOwnerAssertions, problemOwnerScripts, problemOwnerVariables} {
		delete(a.problems.signatures, resource+"|"+owner)
		a.problemService().ChangeOne(owner, resource, nil)
	}
}

func (a *app) clearSendProblemMarkers(d *requestDocument) {
	resource := problemResource(d)
	for _, owner := range []string{problemOwnerAssertions, problemOwnerScripts} {
		a.writeProblems(owner, resource, nil)
	}
}

// applySendProblems turns the last send's failed tests and script errors into
// markers. The assertion itself stays a warning to the runner, not a network
// failure; it is an error in the Problems panel as it is in VS Code's view.
func (a *app) applySendProblems(result requestResult) {
	d := result.document
	if d == nil || result.run != d.sentRun || a.documentForProblem(problemResource(d)) != d {
		return
	}
	// The edit may already have been synchronized while the send ran.
	if d.sentSet && d.sentSourceChanged() {
		a.clearSendProblemMarkers(d)
		return
	}
	resource := problemResource(d)
	scriptErrors, assertions := []markers.Marker{}, []markers.Marker{}
	for _, test := range result.tests {
		if test.Pass || test.Skipped {
			continue
		}
		assertions = append(assertions, markers.Marker{
			Severity: markers.Error, Source: test.Name,
			Message: locales.ProblemCheckFailed(test.Name), Code: problemFieldChecks,
		})
	}
	if result.err != nil && (result.outcome == request.StagePreRequestScript || result.outcome == request.StagePostResponseScript) {
		code := problemFieldPost
		if result.outcome == request.StagePreRequestScript {
			code = problemFieldPre
		}
		scriptErrors = append(scriptErrors, markers.Marker{
			Severity: markers.Error, Source: result.outcome, Code: code,
			Message: locales.ProblemScriptFailed(executionErrorText(result.err)),
		})
	}
	a.writeProblems(problemOwnerAssertions, resource, assertions)
	a.writeProblems(problemOwnerScripts, resource, scriptErrors)
}

// problemSignature encodes nested auth fields for the GraphQL scope key.
func problemSignature(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%T:%v", value, value)
	}
	return string(data)
}

// Use the already cloned protocol rows from value(), and only compare the
// protocol Request.Variables reads. Ordinary HTTP drafts have none.
func (d *requestDocument) problemInputKey(r savedRequest) problemInputKey {
	k := problemInputKey{
		document: d, url: d.composeURL, headers: d.composeHeaders, body: d.composeBody,
		pre: d.composePre, post: d.composePost, checks: d.checks,
		collection: d.composeCollection, method: d.composeMethod, protocol: d.protocol,
		bodyMode: d.bodyMode, bodyFile: d.bodyFile, auth: d.auth, graphQL: d.graphql,
		forms: r.Form, headerBulk: d.headerBulk, headerRows: slices.Clone(d.headerRows),
	}
	switch d.protocol {
	case "Socket.IO":
		k.config = r.SocketIO
	case "MQTT":
		k.config = r.MQTT
	case "MCP":
		k.config = r.MCP
	}
	return k
}

func (k *problemInputKey) matches(d *requestDocument) bool {
	if k.document != d || k.url != d.composeURL || k.headers != d.composeHeaders || k.body != d.composeBody ||
		k.collection != d.composeCollection || k.method != d.composeMethod || k.protocol != d.protocol ||
		k.bodyMode != d.bodyMode || k.bodyFile != d.bodyFile || k.auth != d.auth || k.graphQL != d.graphql ||
		k.headerBulk != d.headerBulk || !slices.Equal(k.forms, d.formFields) || !slices.Equal(k.headerRows, d.headerRows) {
		return false
	}
	switch d.protocol {
	case "Socket.IO":
		return reflect.DeepEqual(k.config, d.socketIOConfig)
	case "MQTT":
		return reflect.DeepEqual(k.config, d.mqttConfig)
	case "MCP":
		return reflect.DeepEqual(k.config, d.mcpConfig)
	}
	return true
}

// GraphQL introspection also depends on saved requests and scripts. Don't
// use this broader signature to invalidate variable diagnostics.
func (a *app) problemVariablesKey() string {
	var b strings.Builder
	b.WriteString(a.activeEnv)
	b.WriteByte(0)
	appendMap := func(values map[string]string) {
		for _, name := range slices.Sorted(maps.Keys(values)) {
			b.WriteString(name)
			b.WriteByte('=')
			b.WriteString(values[name])
			b.WriteByte(0)
		}
		b.WriteByte(';')
	}
	for i := range a.envs {
		b.WriteString(a.envs[i].Name)
		b.WriteByte(0)
		appendMap(a.envs[i].Vars)
		appendMap(a.envs[i].Current)
	}
	appendMap(a.globals)
	appendMap(a.globalsCurrent)
	for _, path := range slices.Sorted(maps.Keys(a.folderCurrent)) {
		b.WriteString(path)
		b.WriteByte(0)
		appendMap(a.folderCurrent[path])
	}
	folders := slices.Clone(a.folders)
	slices.SortFunc(folders, func(left, right request.Folder) int { return cmp.Compare(left.Path, right.Path) })
	for _, folder := range folders {
		b.WriteString(folder.Path)
		b.WriteByte(0)
		b.WriteString(problemSignature(folder.Auth)) // inherited auth can define variables too
		for _, variable := range folder.Variables {
			b.WriteString(variable.Name)
			b.WriteByte('=')
			b.WriteString(variable.Initial)
			b.WriteByte('=')
			if variable.Disabled {
				b.WriteByte('1')
			} else {
				b.WriteByte('0')
			}
			b.WriteByte(0)
		}
		b.WriteByte(';')
	}
	b.WriteString(strconv.Itoa(a.requestGen))
	return b.String()
}

// A scope snapshot avoids sorting and serializing every environment, and
// avoids walking every document's references on an unrelated UI tick.
type problemScopes struct {
	version      uint64
	env, globals map[string]string
	folders      []request.Folder
	current      []map[string]string
}

func (s *problemScopes) update(a *app) bool {
	env, globals := a.activeVars(), a.globalValues()
	changed := !maps.Equal(env, s.env) || !maps.Equal(globals, s.globals)
	s.env, s.globals = env, globals
	if len(s.folders) != len(a.folders) {
		s.folders = make([]request.Folder, len(a.folders))
		s.current = make([]map[string]string, len(a.folders))
		changed = true
	}
	for i := range a.folders {
		f, old := &a.folders[i], &s.folders[i]
		current := a.folderCurrent[f.Path]
		if old.Path != f.Path || old.Auth != f.Auth || !slices.Equal(old.Variables, f.Variables) || !maps.Equal(s.current[i], current) {
			*old = request.Folder{Path: f.Path, Auth: f.Auth, Variables: slices.Clone(f.Variables)}
			s.current[i] = maps.Clone(current)
			changed = true
		}
	}
	if changed {
		s.version++
	}
	return changed
}

// Track both settled results and local edits that can precede diagnostics.
func (a *app) observeDocumentVariables(d *requestDocument) func() []request.ResolvedVariable {
	if d.variableChanges == nil {
		d.variableChanges = ui.NewSignal(struct{}{})
	}
	if d.formChanges == nil {
		d.formChanges = ui.NewSignal(struct{}{})
	}
	url, method, body := d.observeURL(), d.observeMethod(), d.bodyTextField().observe()
	return func() []request.ResolvedVariable {
		d.variableChanges.Get()
		url.Get()
		method.Get()
		body.Get()
		d.formChanges.Get()
		return a.documentVariables(d)
	}
}

// The sidebar and missing-variable chip share the diagnostics pass. A local
// edit may precede that pass, or the document may be a detached preview.
func (a *app) documentVariables(d *requestDocument) []request.ResolvedVariable {
	if p := a.problems.docKeys[problemResource(d)]; p != nil && p.input.matches(d) {
		return p.variables
	}
	r := d.value()
	return r.ResolveVariables(a.inheritance(r.Collection), a.activeVars(), nil)
}

// syncProblems recomputes the variable markers only when one of their inputs
// changed, and clears markers whose document or import review is gone.
func (a *app) syncProblems() {
	a.problemService()
	a.syncImportProblems()
	documents := a.problemDocuments()
	scopes := &a.problems.scopes
	variablesChanged := len(documents) > 0 && scopes.update(a)
	byCollection := make(map[string]request.Context)
	live := make(map[string]bool, len(documents))
	for _, d := range documents {
		live[problemResource(d)] = true
		a.syncDocumentProblems(d, variablesChanged, byCollection)
	}
	changed := a.problems.takeChanges()
	for resource := range a.problems.docKeys {
		if !live[resource] {
			a.clearProblemResource(resource)
			delete(changed, resource)
		}
	}
	for resource := range changed {
		if strings.HasPrefix(resource, problemResourcePrefix) && !live[resource] {
			a.clearProblemResource(resource)
		}
	}
}

// A text edit cannot change other scopes or close a document. Reuse the
// last settled scopes without visiting the other tabs or import warnings.
func (a *app) syncDocumentProblems(d *requestDocument, variablesChanged bool, byCollection map[string]request.Context) {
	scopes := &a.problems.scopes
	resource := problemResource(d)
	previous := a.problems.docKeys[resource]
	if previous != nil && previous.input.document != d {
		a.clearProblemResource(resource)
		previous = nil
	}
	unchanged := previous != nil && previous.input.matches(d)
	// Scripts and assertions invalidate the last send, but aren't inputs
	// to Request.Variables. Don't rescan the body for those edits.
	sendInputsChanged := !unchanged
	if unchanged {
		k := &previous.input
		sendInputsChanged = k.pre != d.composePre || k.post != d.composePost || k.checks != d.checks
		k.pre, k.post, k.checks = d.composePre, d.composePost, d.checks
	}
	if sendInputsChanged && d.sentSet && d.sentSourceChanged() {
		a.clearSendProblemMarkers(d)
	}
	if unchanged && (!variablesChanged || len(previous.variables) == 0 && d.auth.Type != request.AuthInherit) {
		return
	}
	in, ok := byCollection[d.composeCollection]
	if !ok {
		in = request.Context{Globals: scopes.globals, Folders: request.Chain(scopes.folders, d.composeCollection)}
		for i := range in.Folders {
			f := &in.Folders[i]
			f.Variables = a.folderVariables(f.Path, f.Variables)
		}
		if byCollection != nil {
			byCollection[d.composeCollection] = in
		}
	}
	auth, _ := in.InheritAuth(d.auth)
	next := problemDocument{auth: auth}
	if unchanged && previous.auth == auth {
		names := make([]string, len(previous.variables))
		for i, row := range previous.variables {
			names[i] = row.Name
		}
		next.variables = in.ResolveNames(names, scopes.env, nil)
		if slices.Equal(previous.variables, next.variables) {
			return
		}
		next.input = previous.input
	} else {
		r := d.value()
		next.variables = a.problems.resolveVariables(r, in, scopes.env)
		next.input = d.problemInputKey(r)
	}
	a.problems.docKeys[resource] = &next
	if d.variableChanges != nil && (previous == nil || !slices.Equal(previous.variables, next.variables)) {
		d.variableChanges.Notify()
	}
	var list []markers.Marker
	for _, row := range next.variables {
		if !row.Missing {
			continue
		}
		code, codeRange := problemVariableLocation(d, row.Name)
		list = append(list, markers.Marker{
			Severity: markers.Warning, Source: row.Name, Code: code,
			Message: locales.ProblemUnresolvedVariable(row.Name), Range: codeRange,
		})
	}
	a.writeProblems(problemOwnerVariables, resource, list)
}

// sentSourceChanged reports an edit to the fields the last send reported on.
// A completed send records exactly what it carried in d.sent.
func (d *requestDocument) sentSourceChanged() bool {
	return d.composeURL != d.sent.URL || d.composeHeaders != d.sent.Headers ||
		d.composeBody != d.sent.Body || d.composePre != d.sent.Pre ||
		d.composePost != d.sent.Post || !reflect.DeepEqual(d.checks, d.sent.Checks)
}

// syncImportProblems follows the import review modal, which is the real
// producer of internal/imports' warnings. Closing or replacing it clears the
// markers; "Review collection" can leave the report closed, which is also a
// dismissal of its warnings.
func (a *app) syncImportProblems() {
	var lines []string
	if a.importReport.open {
		lines = a.importReport.lines
	}
	if slices.Equal(lines, a.problems.importLines) {
		return
	}
	a.problems.importLines = slices.Clone(lines)
	var list []markers.Marker
	for _, line := range lines {
		list = append(list, markers.Marker{
			Severity: markers.Warning, Source: locales.ImportReview(),
			Message: line, Code: problemFieldImport,
		})
	}
	a.problemService().ChangeOne(problemOwnerImports, problemResourceImport, list)
}

// problemVariableLocation reuses the editor's variable references to place a
// marker on the first field that holds the unresolved name. The code names
// that exact authored field so a code action can edit only its range.
func problemVariableLocation(d *requestDocument, name string) (string, *markers.Range) {
	fields := []struct{ code, text string }{
		{problemFieldURL, d.composeURL},
		{problemFieldBody, d.composeBody},
	}
	for _, field := range fields {
		for _, ref := range request.VariableRefs(field.text) {
			if ref.Name == name {
				return field.code, problemTextRange(field.text, ref)
			}
		}
	}
	if d.headerBulk || headerRowsText(d.headerRows) != d.composeHeaders {
		// Only the verbatim block has the correct offsets for raw text.
		_, codeRange := findInText(d.composeHeaders, name)
		return problemFieldHeaderRaw, codeRange
	}
	for i, row := range d.headerRows {
		for _, part := range []struct{ name, text string }{{"key", row.Name}, {"value", row.Value}} {
			_, codeRange := findInText(part.text, name)
			if codeRange != nil {
				return fmt.Sprintf("header-%s-%d", part.name, i+1), codeRange
			}
		}
	}
	for _, auth := range authAuthPaths(d.auth) {
		for _, ref := range request.VariableRefs(auth.text) {
			if ref.Name == name {
				return auth.code, problemTextRange(auth.text, ref)
			}
		}
	}
	for i, row := range d.formFields {
		for _, part := range []struct{ name, text string }{{"key", row.Name}, {"value", row.Value}} {
			_, codeRange := findInText(part.text, name)
			if codeRange != nil {
				return fmt.Sprintf("%s%s-%d", problemFieldFormPrefix, part.name, i+1), codeRange
			}
		}
	}
	return problemFieldURL, nil
}

func findInText(text, name string) (string, *markers.Range) {
	for _, ref := range request.VariableRefs(text) {
		if ref.Name == name {
			return "", problemTextRange(text, ref)
		}
	}
	return "", nil
}

func problemTextRange(text string, ref request.VariableRef) *markers.Range {
	line, _ := variableLine(text, ref.Start, ref.End)
	lineStart := strings.LastIndexAny(text[:ref.Start], "\r\n") + 1
	return &markers.Range{
		StartLineNumber: line, StartColumn: ref.Start - lineStart + 1,
		EndLineNumber: line, EndColumn: ref.End - lineStart + 1,
	}
}

func (a *app) problemMask() markers.Severity {
	var mask markers.Severity
	for i, severity := range problemSeverities {
		if a.problems.show[i] {
			mask |= severity
		}
	}
	return mask
}

// Commands need a synchronous read even before pending UI posts run.
func (a *app) visibleProblems() []markers.Marker {
	list := a.problemService().Read(markers.Filter{Severities: a.problemMask()})
	query := strings.ToLower(strings.TrimSpace(a.problems.query))
	if query != "" {
		list = slices.DeleteFunc(list, func(m markers.Marker) bool {
			return !strings.Contains(strings.ToLower(m.Message), query) &&
				!strings.Contains(strings.ToLower(a.problemResourceLabel(m.Resource)), query)
		})
	}
	slices.SortStableFunc(list, func(left, right markers.Marker) int {
		leftLabel, rightLabel := a.problemResourceLabel(left.Resource), a.problemResourceLabel(right.Resource)
		if c := cmp.Compare(leftLabel, rightLabel); c != 0 {
			return c
		}
		return compareProblems(left, right)
	})
	return list
}

func compareProblems(left, right markers.Marker) int {
	if c := markers.CompareSeverity(left, right); c != 0 {
		return c
	}
	if c := cmp.Compare(left.Code, right.Code); c != 0 {
		return c
	}
	if c := cmp.Compare(left.Message, right.Message); c != 0 {
		return c
	}
	return cmp.Compare(left.Resource, right.Resource)
}

func (a *app) openProblems() {
	a.bottomPanel().tab.Set(bottomProblems)
}

func (a *app) focusProblems() {
	a.openProblems()
	// The filter field may not be built yet when the panel was on Console:
	// the frame that builds it gives it the keyboard.
	a.problems.focusNext = true
}

// navigateProblems is the Problems panel's form of VS Code's
// editor.action.marker.next: walk the visible markers, wrapping at both ends,
// and reveal the one landed on.
func (a *app) navigateProblems(step int) {
	list := a.visibleProblems()
	if len(list) == 0 {
		return
	}
	a.openProblems()
	n := len(list)
	a.problems.selection = (a.problems.selection + step + n) % n
	a.openProblem(list[a.problems.selection])
}

// openProblem reveals a marker's request and puts the caret in the field or
// range it names. Import warnings reopen the review whose lines produced them.
func (a *app) openProblem(m markers.Marker) {
	if m.Resource == problemResourceImport {
		a.importReport.open = true
		if a.importReport.review != "" {
			a.openSaved(a.importReport.review)
		}
		return
	}
	d := a.documentForProblem(m.Resource)
	if d == nil {
		return
	}
	a.activateDocument(d)
	switch m.Code {
	case problemFieldChecks:
		d.responseTab = resViewTests
	case problemFieldPre, problemFieldPost:
		d.composeTab = composeTabScripts
		d.scriptTab = 0
		if m.Code == problemFieldPost {
			d.scriptTab = 1
		}
	case problemFieldBody:
		d.composeTab = composeTabBody
	case problemFieldHeaderRaw:
		d.composeTab = composeTabHeaders
	default:
		if strings.HasPrefix(m.Code, "header-") {
			d.composeTab = composeTabHeaders
		}
	}
	if m.Code != problemFieldURL && m.Code != problemFieldChecks {
		d.unicodeHandle(m.Code).Focus()
	}
	if m.Range != nil {
		a.problems.pendingFocus, a.problems.pendingLine, a.problems.pendingCol = m.Code, m.Range.StartLineNumber, m.Range.StartColumn
		a.applyProblemLocation()
	}
}

// applyProblemLocation asks the editor named by a click to reveal the range.
// An editor built only after the tab switch gets its position on a later pass.
func (a *app) applyProblemLocation() {
	p := &a.problems
	if p.pendingFocus == "" {
		return
	}
	d := a.requestDocument
	var state *editor.State
	switch p.pendingFocus {
	case problemFieldBody:
		state = d.bodyEditor
	case problemFieldPre:
		state = d.preEditor
	case problemFieldPost:
		state = d.postEditor
	case problemFieldHeaderRaw:
		state = d.bulkEditor
	default:
		p.pendingFocus = ""
		return
	}
	if state == nil {
		return // retry when the tab has built its editor
	}
	state.GoTo(editor.Pos{Line: max(0, p.pendingLine-1), Col: max(0, p.pendingCol-1)})
	p.pendingFocus = ""
}

func severityLabel(severity markers.Severity) string {
	switch severity {
	case markers.Error:
		return locales.ProblemError()
	case markers.Warning:
		return locales.ProblemWarning()
	case markers.Info:
		return locales.ProblemInfo()
	default:
		return locales.ProblemHint()
	}
}

func severityGlyph(severity markers.Severity, t *ui.Theme) (*ui.SVG, s.Color) {
	palette := &uikit.P
	switch severity {
	case markers.Error:
		return errorIcon, palette.Danger
	case markers.Warning:
		return warningIcon, palette.Warning
	case markers.Info:
		return infoIcon, palette.Info
	default:
		return hintIcon, palette.MutedForeground
	}
}

// problemsView is the Problems tab of the bottom panel: its rows grouped by
// request, each group folding from its heading. The search field and the
// severity filter sit in the panel's tab row, so the list owns the panel's
// whole height.
func (a *app) problemsView(t *ui.Theme) {
	sources := projection(a.problemSources, slices.Equal[[]problemSource])
	selection := observeValue(func() int { return a.problems.selection })
	groups := ui.NewMemoFunc(func() []problemGroup {
		return problemGroups(sources.Get(), selection.Get())
	}, func(x, y []problemGroup) bool { return reflect.DeepEqual(x, y) })
	ui.ScrollView().TrackScroll(bodyScrollState(&a.bottom.scroll[bottomProblems])).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.DynamicOn(derive(func() string {
			if len(groups.Get()) != 0 {
				return ""
			}
			if a.problems.query != "" || slices.Contains(a.problems.show[:], false) {
				return locales.NoMatchingProblems()
			}
			return locales.NoProblems()
		}).Get,

			func(message string) {
				if message == "" {
					return
				}
				ui.Column().Style(s.Gap(t.Space(uikit.SpaceXS)), s.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL))).Children(func() {
					uikit.Body(message)
					uikit.Hint(locales.NoProblemsHint())
				})
			})
		ui.For(groups, func(g problemGroup) string { return g.label }, func(g problemGroup) {
			label, open, i := g.label, g.open, g.start
			if i > 0 {
				ui.Divider()
			}
			row := ui.Row().Key("problem-group-"+strconv.Itoa(i)).Style(s.Width(s.Fill), s.Height(uikit.HeightRow), s.Padding(0, t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceS)), s.Radius(uikit.RadiusControl), s.Align(s.Center), s.Hover(s.Background(uikit.WashHover))).
				Label(locales.ProblemGroup(label))
			row.Children(func() {
				icon := statusMoreIcon
				if open {
					icon = chevronIcon
				}
				ui.Box().Style(s.Width(uikit.HeightRow-8), s.Height(uikit.HeightRow-8), s.NoShrink(true)).
					OnClick(act(func() { setCollapsed(&a.problems.collapsed, label, open) })).Children(func() {
					ui.Icon(icon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(s.Palette.TextMuted))
				})
				if method := g.method; method != "" {
					uikit.MethodLabel(method).Style(s.FontSize(uikit.Scaled(uikit.TextMeta)), s.Shrink(0))
				}
				uikit.Body(label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				searchCountBadge(len(g.list))
			})
			row.OnClick(act(func() { setCollapsed(&a.problems.collapsed, label, open) }))
			if !open {
				return
			}
			for offset, m := range g.list {
				i := g.start + offset
				row := ui.Row().Key("problem-"+strconv.Itoa(i)).Style(s.Width(s.Fill), s.Height(uikit.HeightRow), s.PaddingStart(t.Space(uikit.SpaceL)+uikit.HeightRowAction+t.Space(uikit.SpaceXL)), s.PaddingEnd(t.Space(uikit.SpaceL)), s.Gap(t.Space(uikit.SpaceS)), s.Align(s.Center), s.Hover(s.Background(uikit.WashHover)))
				if i == g.selected {
					row.Style(s.Background(uikit.WashChosen), s.Hover(s.Background(uikit.WashChosen)))
				}
				row.Children(func() {
					icon, ink := severityGlyph(m.Severity, t)
					ui.Icon(icon).Style(s.Width(uikit.IconInline), s.Height(uikit.IconInline), s.TextColor(ink), s.NoShrink(true)).Label(severityLabel(m.Severity))
					uikit.Body(m.Message).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					if fixes := a.quickFixesForMarker(m); len(fixes) > 0 {
						rowIndex := i
						quickFix := uikit.IconButton(locales.QuickFix(), locales.QuickFix(), hintIcon)
						uikit.PopoverMenuButton(quickFix, func(menu *ui.Menu) {
							for j := range fixes {
								fix := fixes[j]
								menu.Item(fix.label).OnClick(act(func() {
									a.problems.selection = rowIndex
									fix.apply()
								}))
							}
						})
						quickFix.Style(s.Shrink(0))
					}
					if m.Range != nil {
						uikit.DataMeta(strconv.Itoa(m.Range.StartLineNumber) + ":" + strconv.Itoa(m.Range.StartColumn)).Style(s.Shrink(0))
					}
				})
				row.OnClick(act(func() {
					a.problems.selection = i
					a.openProblem(m)
				}))
			}
		})
	})
}

// problemCount is every marker the Problems tab holds, including the
// severities the filter hides: the tab's count says what the panel found.
func (a *app) problemCount() int {
	if a.uiContext.Load() == nil {
		return len(a.problemService().Read(markers.Filter{}))
	}
	return a.problemIndex().count.Get()
}

// problemsPanelActions are the Problems tab's own controls, at the panel tab
// row's end: the filter field, the severity menu and its dot while a
// severity is hidden. Closing the panel is the row's shared action.
func (a *app) problemsPanelActions(t *ui.Theme) {
	field, input := uikit.PaneSearchFieldInput(bindField(&a.problems.query), locales.FilterProblems(), locales.FilterProblems())
	field.Style(s.Width(uikit.WidthFieldWide), s.Shrink(1), s.MinWidth(uikit.WidthNarrow))
	input.Ref(&a.problems.filter)
	if a.problems.focusNext {
		input.Focus()
		a.problems.focusNext = false
	}
	input.OnShortcut(0, ui.KeyEscape, act(func() { a.problems.query = "" }))
	field.Children(func() {
		ui.Show(observeValue(func() bool { return a.problems.query != "" }), func() {
			uikit.RowIconButton(locales.Clear(), locales.Clear(), closeIcon).OnClick(act(func() {
				a.problems.query = ""
				a.problems.filter.Focus()
			}))
		})
	})
	// The dot says a severity is hidden; the menu toggles them, so both the
	// dot and the menu's checks follow the flags.
	ui.DynamicOn(derive(func() bool { return slices.Contains(a.problems.show[:], false) }).Get, func(hidden bool) {
		filter := uikit.IconButton(locales.FilterProblemsBySeverity(), locales.FilterProblemsBySeverity(), filterIcon)
		uikit.PopoverMenuButton(filter, func(m *ui.Menu) {
			for i, severity := range problemSeverities {
				index := i
				m.Item(severityLabel(severity)).Checked(a.problems.show[index]).OnClick(act(func() {
					a.problems.show[index] = !a.problems.show[index]
				}))
			}
		})
		if hidden {
			filter.DrawOver(func(p *ui.Painter, r ui.Rect) {
				p.Fill(ui.Rect{X: r.X + r.W - uikit.DotSize - 3, Y: r.Y + 4, W: uikit.DotSize, H: uikit.DotSize},
					s.Palette.Warning, uikit.DotSize/2)
			})
		}
	})
}
