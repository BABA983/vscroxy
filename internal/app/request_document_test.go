package app

import (
	"path/filepath"
	"testing"

	"github.com/baba983/vscroxy/internal/request"
)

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
