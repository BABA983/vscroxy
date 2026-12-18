package app

import (
	"path/filepath"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/egoist/mygo/ui/editor"
)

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
	d.composeBody = "one\r\n{{newReference}}\n"
	step(tt)
	if !d.dirty() || !d.changedSinceSend() || len(st.Diagnostics()) != 1 {
		t.Fatal("external edit did not update the baseline comparison and diagnostics")
	}
	d.sendOutcome = "Cancelled"
	step(tt)
	if d.bodyEditor != st || !st.Buffer.Undo() {
		t.Fatal("send completion lost the editor or undo history")
	}
	step(tt)
	if d.composeBody != "one\r\ntwo\n" || d.dirty() || d.changedSinceSend() || len(st.Diagnostics()) != 0 {
		t.Fatal("undo did not restore the exact saved and sent body and its diagnostics")
	}
}

func TestRequestResponseIdentity(t *testing.T) {
	d := &requestDocument{response: &capture.Flow{ResponseBody: "one"}}
	key := responsePaneKeyOf(d)
	d.composeBody = "edit"
	d.baseline = d.value()
	if responsePaneKeyOf(d) != key {
		t.Fatal("editing or saving replaced the response pane")
	}
	d.response = &capture.Flow{ResponseBody: "two"}
	if responsePaneKeyOf(d) == key {
		t.Fatal("a response with the same ID and length kept the previous reader")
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
