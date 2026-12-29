package app

import (
	"path/filepath"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestRequestFieldsWithoutMountedTables(t *testing.T) {
	d := &requestDocument{}
	d.setURL("https://example.org/?tag=a&tag=b#end")
	d.queryRows[1].Description = "second"
	d.setURL("https://example.org/?tag=c&tag=d#end")
	if d.queryRows[1].Value != "d" || d.queryRows[1].Description != "second" {
		t.Fatal("address edit lost duplicate metadata")
	}
	row := &d.queryRows[1]
	row.Value = "a&b"
	d.commitQueryRows(true)
	if row != &d.queryRows[1] || d.draft().URL != "https://example.org/?tag=c&tag=a%26b#end" {
		t.Fatal("row edit replaced its cell or lost the fragment")
	}
	d.setFormFields([]request.Field{{Name: "first"}})
	d.setAuthType("Basic")
	copy := d.detachedCopy()
	d.setFormFields([]request.Field{{Name: "second"}})
	d.setAuthType(request.AuthInherit)
	if copy.draft().Auth.Type != "Basic" || copy.draft().Form[0].Name != "first" {
		t.Fatal("new edits changed a closed tab")
	}
}

func TestRequestTargetFollowsDocument(t *testing.T) {
	a := workspaceApp()
	d := a.newDocument(a.requests[0], a.requests[0].key())
	url, method := d.observeURL(), d.observeMethod()
	copy := d.detachedCopy()
	other := copy.observeURL()
	initial := other.Peek()
	reads := 0
	tt := newTester(t, func() {
		ui.Effect(func() { url.Get(); reads++ })
	}, 320, 200)
	tt.Frame()
	d.setURL(initial)
	d.setMethod("PATCH")
	tt.Frame()
	if reads != 1 || method.Peek() != "PATCH" || !d.dirty() {
		t.Fatal("method edit or identical URL woke the URL reader")
	}
	r := d.value()
	r.URL = "https://example.com/:project?name=one&name=two"
	d.replaceDraft(a, r)
	tt.Frame()
	if reads != 2 || url.Peek() != r.URL || other.Peek() != initial || !d.dirty() {
		t.Fatal("replacement lost its baseline or updated the reopened copy")
	}
	d.acceptSaved(r)
	tt.Frame()
	if reads != 2 || d.dirty() || copy.dirty() {
		t.Fatal("save should advance only the original baseline without rewriting the URL")
	}
}

func TestRequestHeaderEditsReachDraftWithoutTable(t *testing.T) {
	a := workspaceApp()
	d := openTestDraft(a)
	d.composeTab = composeTabHeaders
	d.headerRows = []request.Field{
		{Name: "X-Tag", Value: "one", Description: "first"},
		{Name: "X-Hidden", Value: "off", Disabled: true},
		{Name: "X-Tag", Value: "two", Description: "second"},
	}
	toggleHeaderMode(d)
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	if d.bulkEditor == nil {
		t.Fatal("bulk editor did not mount")
	}
	replaceDocument(d.bulkEditor.Buffer, "X-Tag: a\nX-Tag: b")
	tt.Frame()
	r := d.draft()
	if r.Headers != "X-Tag: a\nX-Tag: b" || len(r.HeaderList) != 3 || !r.HeaderList[1].Disabled ||
		r.HeaderList[0].Description != "first" || r.HeaderList[2].Description != "second" {
		t.Fatal("bulk edit lost duplicate order, descriptions or disabled rows")
	}
	d.loadHeaders("X-Other: 1", nil)
	d.composeHeaders = "X-Other: 2"
	d.commitHeaderBlock()
	if got := d.value(); len(got.HeaderList) != 1 || got.Headers != "X-Other: 2" {
		t.Fatal("replacement inherited the previous request's disabled rows")
	}
}

func TestRequestEditorDiagnosticInputs(t *testing.T) {
	a, d := graphQLDraft(t)
	d.graphql.Query = `query Q { {{draftField}} }`
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	st := d.queryEditor
	if st == nil || len(st.Diagnostics()) != 1 {
		t.Fatal("missing initial undefined reference")
	}
	version := st.Buffer.Version()
	selection := editor.Selection{Anchor: 1, Head: 4}
	st.SetSelections(selection)
	// A fresh validation would overwrite another provider's marker.
	st.SetDiagnostics(version, []editor.Diagnostic{{Start: 1, End: 4, Source: "other"}})
	d.baseline = d.value()
	d.sendOutcome = "Cancelled"
	d.publishSend()
	a.globals = map[string]string{"otherName": "value"}
	step(tt)
	if d.queryEditor != st || st.Buffer.Version() != version || st.Selections()[0] != selection || d.dirty() {
		t.Fatal("selection, save or result changed the editor or draft")
	}
	if got := st.Diagnostics(); len(got) != 1 || got[0].Source != "other" {
		t.Fatal("unrelated change revalidated the query")
	}
	a.globals["draftField"] = "viewer"
	step(tt)
	if len(st.Diagnostics()) != 0 {
		t.Fatal("defining the reference did not refresh diagnostics")
	}
	d.graphql.Query = `query Q { nope }`
	step(tt)
	d.graphql.Schema = appGraphQLSchema
	step(tt)
	if got := st.Diagnostics(); len(got) != 1 || got[0].Source != "graphql" {
		t.Fatal("schema change did not validate the edited query")
	}
}

func TestRequestRawEditorUndoAcrossSend(t *testing.T) {
	a := workspaceApp()
	a.addDocument(savedRequest{Method: "POST", URL: "https://example.test", Body: "one\r\ntwo\n"}, "draft:body")
	d := a.requestDocument
	d.composeTab = composeTabBody
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	st := d.bodyEditor
	d.sent, d.sentSet = d.draft(), true
	d.composeWaiting = true
	d.publishSend()
	d.bodyTextField().replace("one\r\n{{newReference}}\n")
	tt.Frame()
	if !d.dirty() || !d.changedSinceSend() || len(st.Diagnostics()) != 1 {
		t.Fatal("external edit did not update the baseline comparison and diagnostics")
	}
	d.composeWaiting, d.sendOutcome = false, "Cancelled"
	d.publishSend()
	tt.Frame()
	if d.bodyEditor != st || !st.Buffer.Undo() {
		t.Fatal("send completion lost the editor or undo history")
	}
	step(tt)
	if d.composeBody != "one\r\ntwo\n" || d.dirty() || d.changedSinceSend() || len(st.Diagnostics()) != 0 {
		t.Fatal("undo did not restore the exact saved and sent body and its diagnostics")
	}
}

func TestHiddenScriptReplacementKeepsUndo(t *testing.T) {
	a := workspaceApp()
	d := openTestDraft(a)
	d.composeTab = composeTabScripts
	d.scriptText(false).replace("one\r\ntwo\n")
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	pre := d.preEditor
	d.scriptTab = 1
	step(tt)
	d.scriptText(false).replace("changed")
	if pre == nil || pre.Buffer.String() != "changed" || d.value().Pre != "changed" || d.value().Post != "" {
		t.Fatal("hidden script was not updated independently")
	}
	d.scriptTab = 0
	step(tt)
	if d.preEditor != pre || !pre.Buffer.Undo() {
		t.Fatal("lost script undo")
	}
	tt.Frame()
	if d.value().Pre != "one\r\ntwo\n" || !pre.Buffer.Redo() {
		t.Fatal("undo lost the original line endings")
	}
	tt.Frame()
	if d.value().Pre != "changed" {
		t.Fatal("redo did not update the draft")
	}
}

func TestCancelledSubscriptionKeepsPartialReplies(t *testing.T) {
	a := workspaceApp()
	d := &requestDocument{sendOutcome: "Cancelled", responseTab: resViewBody, composeReplies: []string{`{"data":{"tick":42}}`}}
	tt := newTester(t, func() { a.responseBody(d, 640) }, 640, 480)
	tt.Frame()
	if d.responseEditor == nil || d.responseEditor.Buffer.String() != d.composeReplies[0] {
		t.Fatal("the cancelled subscription lost its partial reply")
	}
}

func TestRequestResponseIdentity(t *testing.T) {
	d := &requestDocument{response: &capture.Flow{ResponseBody: "one"}}
	key := func() responsePaneKey { return responsePaneKeyOf(d.sendState(), responseViewKey{}, 0) }
	first := key()
	d.composeBody = "edit"
	d.baseline = d.value()
	if key() != first {
		t.Fatal("editing or saving replaced the response pane")
	}
	d.response = &capture.Flow{ResponseBody: "two"}
	if key() == first {
		t.Fatal("a response with the same ID and length kept the previous reader")
	}
}

func TestRequestSendReaders(t *testing.T) {
	d := &requestDocument{composeWaiting: true, sentRun: "one", sendCancel: func() {}}
	var reopened *requestDocument
	var bar, pane, other ui.Reader[requestSendState]
	var show *ui.Signal[int]
	tt := newTester(t, func() {
		show = ui.NewSignal(2)
		ui.Show(func() bool { return show.Get() > 0 }, func() { bar = d.observeSend() })
		ui.Show(func() bool { return show.Get() > 1 }, func() { pane = d.observeSend() })
		reopened = d.detachedCopy()
		other = reopened.observeSend()
	}, 320, 240)
	tt.Frame()
	if bar != pane || other == bar || other.Peek().waiting {
		t.Fatal("the send signal was not shared strictly within one document")
	}
	d.cancelSend()
	if !bar.Peek().cancelling || other.Peek().cancelling {
		t.Fatal("cancel did not publish directly and only to its own document")
	}
	show.Set(1)
	tt.Frame()
	a := workspaceApp()
	a.requestResults = []requestResult{{document: d, run: "old", response: &capture.Flow{Status: 400}}}
	a.drain()
	if !bar.Peek().waiting || bar.Peek().response != nil {
		t.Fatal("a stale result reached the remaining reader")
	}
	r := &capture.Flow{Status: 200}
	a.requestResults = []requestResult{{document: d, run: "one", response: r}}
	a.drain()
	if got := bar.Peek(); got.waiting || got.cancelling || got.response != r || other.Peek().response != nil {
		t.Fatal("the matching response did not reach exactly its document")
	}
	d.clearExchange()
	if bar.Peek().response != nil {
		t.Fatal("replacing the draft left the previous response mounted")
	}
	d.composeWaiting, d.sentRun = true, "two"
	d.publishSend()
	a.requestResults = []requestResult{{document: d, run: "two", outcome: "Cancelled"}}
	a.drain()
	if got := bar.Peek(); got.waiting || got.outcome != "Cancelled" {
		t.Fatal("a cancellation without a response must end the pending send")
	}
	show.Set(0)
	tt.Frame()
	if d.sendRead != nil || reopened.sendRead == nil {
		t.Fatal("unmount did not release exactly the last reader's document")
	}
}

func TestRequestForcedCloseDuringSend(t *testing.T) {
	a := libraryApp(t)
	a.openCompose()
	d := a.requestDocument
	cancelled := 0
	d.composeWaiting, d.downloadAfterSend = true, true
	d.sendCancel = func() { cancelled++ }
	a.requestClose(d)
	if cancelled != 0 || a.requestDocument != d {
		t.Fatal("normal close bypassed the busy guard")
	}
	a.closeDocument(d)
	if cancelled != 1 || d.downloadAfterSend || !a.reopenClosedDocument() {
		t.Fatal("forced close did not retire the pending send")
	}
	reopened := a.requestDocument
	a.requestResults = append(a.requestResults, requestResult{document: d, response: &capture.Flow{Status: 200}})
	a.drain()
	if d.response != nil || reopened == d || reopened.composeWaiting || reopened.downloadAfterSend || reopened.response != nil {
		t.Fatal("reopened draft inherited a pending download or late response")
	}
	reopened.sentRun, reopened.composeWaiting = "current", true
	a.requestResults = []requestResult{
		{document: reopened, run: "earlier", response: &capture.Flow{Status: 400}},
		{document: reopened, run: "current", response: &capture.Flow{Status: 201}},
	}
	a.drain()
	if reopened.composeWaiting || reopened.response == nil || reopened.response.Status != 201 {
		t.Fatal("a stale result completed the current send")
	}
}

func TestWorkingCopySaveAndSwitch(t *testing.T) {
	a := libraryApp(t)
	a.openCompose()
	first := a.requestDocument
	a.openCompose()
	second := a.requestDocument
	if first.id == second.id || first.debugKey == second.debugKey || first.dirty() || second.dirty() {
		t.Fatal("blank drafts must start clean and independent")
	}
	first.composeTab, first.historyStatus = composeTabDocs, "2xx"
	a.activateDocument(first)
	a.activateDocument(second)
	if first.dirty() || second.dirty() {
		t.Fatal("changing the view dirtied a blank draft")
	}
	first.composeURL, second.composeURL = "https://example.test", "https://example.test"
	key, id := first.debugKey, requestTabID(first)
	if !a.saveDocument(first) || a.requestDocument != second || !second.dirty() || first.dirty() || first.debugKey != key || requestTabID(first) != id {
		t.Fatal("background save changed focus, identity or the wrong baseline")
	}
	if a.saveDocument(second) || !second.dirty() || second.assetID != "" || len(a.requests) != 1 {
		t.Fatal("a name collision adopted the other draft's asset or baseline")
	}
	a.openSaved(first.savedKey)
	if a.requestDocument != first || first.composeTab != composeTabDocs || first.historyStatus != "2xx" || len(a.documents) != 2 {
		t.Fatal("switching lost the original view")
	}
	a.duplicateDocument(first)
	copy := a.requestDocument
	if !copy.dirty() || copy.assetID != "" || copy.debugKey == key || !a.saveComposed() || copy.assetID == first.assetID || len(a.requests) != 2 {
		t.Fatal("saving a copy did not create an independent asset")
	}
	a.fillDraftFromCurl(first, request.Request{Method: "POST", URL: "https://example.test/new"})
	if !first.dirty() || copy.dirty() || first.baseline.URL != "https://example.test" {
		t.Fatal("replacing draft text reset the saved baseline")
	}
}

func TestOpeningSavedProtocolRequestKeepsDefaultsImplicit(t *testing.T) {
	for _, protocol := range []string{"gRPC", "MCP"} {
		t.Run(protocol, func(t *testing.T) {
			a := workspaceApp()
			r := savedRequest{ID: "saved", Name: "Call", Protocol: protocol, URL: "https://example.test"}
			a.requests = []savedRequest{r}
			a.addDocument(r, r.key())
			tt := newTester(t, a.view, 1280, 800)
			step(tt)
			if a.requestDocument.dirty() {
				t.Fatal("opening a saved request created unsaved changes")
			}
		})
	}
}

func TestWorkingCopyMessageIsolation(t *testing.T) {
	a := libraryApp(t)
	r := savedRequest{ID: "one", Name: "Stream", Protocol: "gRPC", GRPC: request.GRPCConfig{Messages: []string{"original"}}}
	a.requests = []savedRequest{r}
	a.openSaved(r.key())
	d := a.requestDocument
	a.duplicateDocument(d)
	checkpoint := a.experimentDrafts()
	d.grpcConfig.Messages[0] = "edit"
	if !d.dirty() || a.grpcConfig.Messages[0] != "original" || r.GRPC.Messages[0] != "original" || checkpoint[0].Value.GRPC.Messages[0] != "original" {
		t.Fatal("editing a message mutated the baseline, duplicate, library or checkpoint")
	}
	d.grpcConfig.Messages[0] = "original"
	if d.dirty() {
		t.Fatal("reverting the message left an edit")
	}
}

func TestWorkingCopyReopenWithOpenAsset(t *testing.T) {
	for _, edited := range []bool{false, true} {
		a := libraryApp(t)
		r := savedRequest{ID: "a", Name: "One", Method: "GET", URL: "https://example.test"}
		a.requests = []savedRequest{r}
		a.openSaved(r.key())
		closed := a.requestDocument
		if edited {
			closed.composeBody = "discarded"
		}
		a.closeDocument(closed)
		a.openSaved(r.key())
		open := a.requestDocument
		open.composeBody = "newer"
		if !a.reopenClosedDocument() || a.closedCount() != 0 || open.composeBody != "newer" || !open.dirty() {
			t.Fatal("reopening overwrote the current edit or left a closed copy")
		}
		if !edited {
			if len(a.documents) != 1 || a.requestDocument != open {
				t.Fatal("clean reopen duplicated the asset")
			}
		} else if len(a.documents) != 2 || a.savedKey != "" || a.assetID != "" || a.debugKey != closed.debugKey || a.composeBody != "discarded" || !a.dirty() {
			t.Fatal("conflicting edits need a separate unsaved copy")
		}
	}
}

func TestWorkingCopyCheckpointIdentity(t *testing.T) {
	a := libraryApp(t)
	r := savedRequest{ID: "one", Name: "One", Method: "GET", URL: "https://example.test"}
	a.requests = []savedRequest{r}
	a.openSaved(r.key())
	a.composeBody = "first"
	a.openCompose()
	a.openCompose()
	drafts := a.experimentDrafts()
	other := drafts[0]
	other.Key, other.Value.Body = "other", "second"
	drafts = append(drafts, other, drafts[0], drafts[1])
	path := filepath.Join(t.TempDir(), "experiments.json")
	if err := saveExperiments(path, experimentLog{Version: experimentVersion, Drafts: drafts, Active: 5}, experimentLimits{}); err != nil {
		t.Fatal(err)
	}
	b := libraryApp(t)
	b.requests = a.requests
	for range 2 {
		b.loadExperiments(path)
		if len(b.documents) != 4 || b.requestDocument != b.documents[1] || b.debugKey != drafts[1].Key || b.documents[2].debugKey != drafts[2].Key {
			t.Fatal("restore merged identical blank drafts, duplicated a checkpoint or lost focus")
		}
		one, two := b.documents[0], b.documents[3]
		if one.composeBody != "first" || one.savedKey != r.key() || !one.dirty() || two.composeBody != "second" || two.savedKey != "" || two.assetID != "" || !two.dirty() {
			t.Fatal("restore lost edits or left two writers for one asset")
		}
	}
}
