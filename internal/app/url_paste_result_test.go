package app

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// TestPastingACurlDropsThePreviousRequestsResult is the Info panel and
// response header regression: a tab that had sent GET / kept its last attempt
// and response when a Chrome cURL replaced the draft, so the header and the
// Details panel named a host and path the URL bar no longer held.
func TestPastingACurlDropsThePreviousRequestsResult(t *testing.T) {
	a := workspaceApp()
	a.rightSidebar.open, a.rightSidebar.tab, a.rightSidebar.chosen = true, rightInfo, true
	d := openCleanTab(a, "Material tags", "https://example.com/")
	d.composeCollection = "Workspace/API"
	d.sent = d.draft()
	d.sentAt = time.Date(2026, 11, 29, 2, 1, 37, 0, time.Local)
	d.sentSet, d.experimentID = true, 43
	d.composeResult = "Response received"
	d.response = &capture.Flow{Status: 200, Millis: 1845, ResponseBody: `{"ok":true}`,
		ResponseHeader: http.Header{"Content-Type": {"application/json"}}}

	if !a.pasteURLImport(d, `curl 'https://api.company.test/smartcloud/portal/service/marketing/api/material/tag/listTags?parentId=ROOT&pageNum=1&pageSize=200&childrenType=direct' -X POST -H 'Accept: application/json'`) {
		t.Fatal("the Chrome cURL was not recognized")
	}
	a.applyURLPaste(d, a.urlPaste)
	if !strings.Contains(d.composeURL, "listTags") {
		t.Fatalf("the paste kept URL %q", d.composeURL)
	}
	if d.sentSet || d.response != nil || d.experimentID != 0 || d.composeResult != "" {
		t.Fatalf("the previous request's result survived the paste: sent=%t response=%v run=%d summary=%q",
			d.sentSet, d.response, d.experimentID, d.composeResult)
	}
	if target, _ := a.draftTarget(d); target != "https://api.company.test" {
		t.Fatalf("Info target = %q, want the pasted host", target)
	}

	tt := ui.NewTester(a.view, 1400, 900)
	tt.SetLocale("en-US")
	tt.Frame()
	tt.Frame()
	for _, text := range tt.Texts() {
		if strings.HasPrefix(text, "Last attempt") {
			t.Fatalf("the response header still shows the old attempt: %q", text)
		}
		if text == "https://example.com" {
			t.Fatalf("the Info panel still shows the old target: %v", tt.Texts())
		}
	}
	if tt.HasText(locales.LastSent()) {
		t.Fatalf("the Info panel still has a Last sent row: %v", tt.Texts())
	}
	if !tt.HasText("https://api.company.test") {
		t.Fatalf("the Info panel lacks the pasted target: %v", tt.Texts())
	}
}
