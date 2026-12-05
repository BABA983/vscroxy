package app

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// TestDraftTargetRefusesAnUnresolvedHost keeps the target row from printing a
// host the draft does not have: braces in the host are a name to define, not
// an address, and a URL without a scheme has no target to report.
func TestDraftTargetRefusesAnUnresolvedHost(t *testing.T) {
	a := workspaceApp()
	d := openCleanTab(a, "Named host", "https://{{apiHost}}/v1/orders")
	if target, _ := a.draftTarget(d); target != locales.UnresolvedReviewVariables() {
		t.Fatalf("unresolved host target = %q", target)
	}
	a.globals = map[string]string{"apiHost": "api.example.com"}
	if target, _ := a.draftTarget(d); target != "https://api.example.com" {
		t.Fatalf("resolved host target = %q", target)
	}
	d.composeURL = "api.example.com/v1/orders"
	if target, _ := a.draftTarget(d); target != locales.UnresolvedReviewVariables() {
		t.Fatalf("scheme-less target = %q", target)
	}
}

// TestSaveResponseMenuDisablesExampleForUnsavedDraft keeps Save as example
// out of reach until the request exists on disk; Save to file remains.
func TestSaveResponseMenuDisablesExampleForUnsavedDraft(t *testing.T) {
	a := workspaceApp()
	d := openCleanTab(a, "Draft", "https://api.example.com/v1/orders")
	d.response = &capture.Flow{Status: 200, ResponseBody: `{"ok":true}`,
		ResponseHeader: http.Header{"Content-Type": {"application/json"}}}
	d.sent, d.sentSet = d.draft(), true
	tt := ui.NewTester(a.view, 1500, 900)
	tt.SetLocale("en-US")
	tt.Frame()
	if err := tt.Click(locales.SaveResponse()); err != nil {
		t.Fatalf("the response header has no Save Response menu: %v", err)
	}
	tt.Frame()
	example, ok := tt.AccessByRole(ui.RoleMenuItem, locales.SaveAsExample())
	if !ok {
		t.Fatalf("Save as example is not in the menu: %v", tt.Texts())
	}
	if !example.Disabled || !strings.Contains(example.Description, locales.SaveTheRequestFirst()) {
		t.Fatalf("unsaved draft: Save as example = %+v", example)
	}
	if save, ok := tt.AccessByRole(ui.RoleMenuItem, locales.SaveToFileEllipsis()); !ok || save.Disabled {
		t.Fatalf("Save to file is missing or disabled: %+v", save)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	d.savedKey = "saved-order"
	tt.Frame()
	if err := tt.Click(locales.SaveResponse()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if example, ok := tt.AccessByRole(ui.RoleMenuItem, locales.SaveAsExample()); !ok || example.Disabled {
		t.Fatalf("saved request: Save as example = %+v", example)
	}
}

// TestCookieTableMasksValuesAsDotsOnly checks the response Cookies table:
// masked values are bullets with no "masked" word, Reveal shows the value,
// and HttpOnly and Secure read true or false.
func TestCookieTableMasksValuesAsDotsOnly(t *testing.T) {
	a := workspaceApp()
	a.workbench.sidebarHidden = true
	d := openCleanTab(a, "Cookies", "https://api.example.com/v1/orders")
	expires := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	d.response = &capture.Flow{Status: 200, ResponseHeader: http.Header{"Set-Cookie": {
		"session=supersecretvalue; Domain=api.example.com; Path=/api; Expires=" + expires.Format(http.TimeFormat) + "; HttpOnly; Secure; SameSite=Lax",
		"theme=dark; Path=/",
	}}}
	d.sent = d.draft()
	d.sentSet = true
	d.responseTab = resViewCookies

	tt := ui.NewTester(a.view, 1600, 900)
	tt.SetLocale("en-US")
	tt.Frame()
	tt.Frame()
	tt.Frame()
	if !tt.HasText("session") || !tt.HasText("theme") {
		t.Fatalf("the cookie rows are missing: %v", tt.Texts())
	}
	for _, text := range tt.Texts() {
		if strings.Contains(text, "supersecretvalue") {
			t.Fatalf("the cookie value was shown while masked: %q", text)
		}
		if strings.Contains(text, "masked") {
			t.Fatalf("the table still says masked: %q", text)
		}
	}
	if !tt.HasText(strings.Repeat("•", 16)) {
		t.Fatalf("the cookie value is not a run of dots: %v", tt.Texts())
	}
	for _, want := range []string{locales.CookieHttpOnly(), locales.CookieSecure(), "true", "false", "Lax"} {
		if !tt.HasText(want) {
			t.Errorf("the cookie table lacks %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click(locales.RevealCookieValues()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("supersecretvalue") {
		t.Fatalf("Reveal did not show the value: %v", tt.Texts())
	}
	if tt.HasText(strings.Repeat("•", 16)) {
		t.Fatal("the dots stayed after Reveal")
	}
}

// TestDocumentHeaderKeepsItsActionsAtTheNarrowestRequestPane checks that the
// name gives up its room, while reading and while the inline rename is open,
// rather than pushing Save and ⋯ past the pane's edge.
func TestDocumentHeaderKeepsItsActionsAtTheNarrowestRequestPane(t *testing.T) {
	a := workspaceApp()
	a.rightSidebar.open, a.rightSidebar.tab = true, rightInfo
	a.rightSidebar.width = 520
	d := openCleanTab(a, strings.Repeat("A very long request name ", 4), "https://api.example.com/v1/orders")
	tt := ui.NewTester(a.view, 960, 800)
	tt.SetLocale("en-US")
	tt.Frame()
	tt.Frame()

	// The right sidebar takes the last 520 points; the request column must
	// end before it.
	rightStart := float32(960 - 520)
	assertActions := func(stage string) {
		t.Helper()
		save, ok := tt.Find(locales.Save())
		if !ok || save.W <= 0 || save.H <= 0 || save.X+save.W > rightStart {
			t.Fatalf("%s: Save is not inside the request column: %+v (%v)", stage, save, ok)
		}
		more, ok := tt.Find(locales.RequestOptions())
		if !ok || more.W <= 0 || more.H <= 0 || more.X+more.W > rightStart {
			t.Fatalf("%s: ⋯ is not inside the request column: %+v (%v)", stage, more, ok)
		}
	}
	assertActions("reading")
	if err := tt.Click(locales.RenameRequest()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused(locales.RenameRequest()) {
		t.Fatalf("the inline rename did not take the focus: %v", tt.Texts())
	}
	assertActions("renaming")
	if d.composeName == "" {
		t.Fatal("the draft lost its name")
	}
}

// TestFailedSendHasNoStatusRow checks Postman's rule: when the send failed
// before a response, the status, time and size row is empty rather than a
// stale or placeholder status.
func TestFailedSendHasNoStatusRow(t *testing.T) {
	th := uikit.Theme(false)
	if sum := sentSummaryOf(th, &capture.Flow{Status: 0}, "Network error"); sum.title != "" || sum.duration != "" || sum.detail != "" {
		t.Fatalf("a failed send kept a status row: %+v", sum)
	}
	if sum := responseSummaryOf(th, flow{conn: conn{error: "dial failed"}}); sum.title != "" {
		t.Fatalf("a failed capture kept a status title: %q", sum.title)
	}
	if sum := responseSummaryOf(th, flow{status: 502, conn: conn{error: "TLS failed"}}); sum.title != "" {
		t.Fatalf("a proxy's own error response kept a status: %q", sum.title)
	}
	if sum := responseSummaryOf(th, flow{status: 502}); sum.title != "502 Bad Gateway" {
		t.Fatalf("an upstream 502 lost its status: %q", sum.title)
	}
}
