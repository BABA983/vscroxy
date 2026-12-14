package app

import (
	"bytes"
	"testing"

	"github.com/baba983/vscroxy/internal/postman"
	"github.com/baba983/vscroxy/locales"
)

func TestExportCenterRequests(t *testing.T) {
	a := &app{page: pageRequest, requestDocument: &requestDocument{
		composeName: "Draft", composeMethod: "GET", composeURL: "https://draft.example/items?key=private",
	}, requests: []savedRequest{
		{Name: "List", Collection: "Shop/Orders", Method: "POST", URL: "https://saved.example/orders?key=private"},
		{Name: "Other", Collection: "Shopping", Method: "GET", URL: "https://other.example"},
		{Name: "RPC", Collection: "Shop", Protocol: "grpc"},
	}}
	for _, tc := range []struct {
		selection           exportSelection
		summary, file, host string
	}{
		{exportSelection{source: exportCollection, name: "Shop"}, locales.ExportCenterRequests(1), "Shop.postman_collection.json", "saved.example"},
		{exportSelection{source: exportCollection, name: "Shop", http: true}, locales.ExportCenterRequests(1), "Shop.http", "saved.example"},
		{exportSelection{source: exportCurrentRequest}, "Draft", "Draft.http", "draft.example"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			a.exportUI = exportReview{reviewed: true, unredacted: true}
			summary, review := a.exportScope(tc.selection)
			if summary != tc.summary || review == nil {
				t.Fatalf("unexpected scope %q", summary)
			}
			review()
			job := a.exportUI
			if !job.open || job.reviewed || job.unredacted || job.options != safeExportOptions() || job.file != tc.file {
				t.Fatal("expected a fresh, redacted review for the selected file")
			}
			if !bytes.Contains(job.data, []byte(tc.host)) || bytes.Contains(job.data, []byte("other.example")) || !bytes.Contains(job.data, []byte("private")) {
				t.Fatal("wrong request scope")
			}
			data, err := job.marshal()
			if err != nil || bytes.Contains(data, []byte("private")) || !bytes.Contains(data, []byte(tc.host)) {
				t.Fatalf("redaction failed: %v", err)
			}
			if tc.selection.source == exportCollection && !tc.selection.http {
				c, err := postman.ReadCollection(data)
				if err != nil || c.Name != "Shop" || len(c.Requests) != 1 || c.Requests[0].Collection != "Shop/Orders" || c.Requests[0].Method != "POST" || c.Requests[0].Name != "List" {
					t.Fatalf("redacted collection lost metadata: %v", err)
				}
			}
		})
	}
}

func TestExportCenterInitialOnly(t *testing.T) {
	current := map[string]string{"host": "override", "local": "local-only"}
	a := &app{activeEnv: "Other", envs: []environment{
		{Name: "Other", Vars: map[string]string{"host": "other"}},
		{Name: "Dev", Vars: map[string]string{"host": "shared"}, Current: current},
	}, globals: map[string]string{"host": "workspace"}, globalsCurrent: current}
	for _, tc := range []struct {
		selection     exportSelection
		file, initial string
	}{
		{exportSelection{source: exportEnvironment, name: "Dev"}, "Dev.postman_environment.json", "shared"},
		{exportSelection{source: exportGlobals}, "workspace.postman_globals.json", "workspace"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			summary, review := a.exportScope(tc.selection)
			if review == nil || summary != locales.ExportCenterVariables(1) {
				t.Fatalf("unexpected scope %q", summary)
			}
			review()
			job := a.exportUI
			if !job.open || job.file != tc.file || job.reviewed || job.unredacted {
				t.Fatal("expected review before export")
			}
			for _, want := range []string{exportReplacement, tc.initial} {
				data, err := job.marshal()
				if err != nil {
					t.Fatal(err)
				}
				doc, err := postman.ReadEnvironment(data)
				if err != nil || doc.Name != cmpOr(tc.selection.name, "globals") || doc.Globals != (tc.selection.source == exportGlobals) || len(doc.Values) != 1 || doc.Values["host"] != want {
					t.Fatalf("unexpected variable export: globals=%t, count=%d, value matches=%t, unredacted=%t: %v", doc.Globals, len(doc.Values), doc.Values["host"] == want, job.unredacted, err)
				}
				job.unredacted = true
			}
		})
	}
}

func TestExportCenterUnavailable(t *testing.T) {
	a := &app{page: pageRequest, envs: []environment{{Name: "Local", Current: map[string]string{"x": "local"}}},
		globalsCurrent: map[string]string{"x": "local"}, requests: []savedRequest{{Collection: "RPC", Protocol: "grpc"}}}
	for _, s := range []exportSelection{
		{source: exportCollection}, {source: exportCollection, name: "RPC"}, {source: exportCurrentRequest},
		{source: exportEnvironment, name: "Missing"}, {source: exportEnvironment, name: "Local"}, {source: exportGlobals},
	} {
		if reason, review := a.exportScope(s); reason == "" || review != nil {
			t.Errorf("expected unavailable scope: %+v", s)
		}
	}
}
