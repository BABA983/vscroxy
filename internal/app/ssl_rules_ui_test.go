package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/egoist/mygo/ui"
)

// sslRulesApp opens the HTTPS decryption editor on a temporary settings file,
// with the lists the test names. It has no proxy: saveSSL's file path is what
// these tests check.
func sslRulesApp(t *testing.T, hosts ...string) *app {
	t.Helper()
	a := workspaceApp()
	a.sslPath = filepath.Join(t.TempDir(), "ssl.json")
	a.sslHosts = strings.Join(hosts, "\n")
	a.sslExclude, a.sslUntrusted = "", ""
	a.sslApps = nil
	// The workspace fixture's traffic names api.example.com in the capture
	// table and sidebar; these tests read the dialog's own rows.
	a.flows = nil
	a.applyFilter()
	a.sslOpen = true
	return a
}

func sslRulesTester(t *testing.T, a *app) *ui.Tester {
	t.Helper()
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	return tt
}

func TestSSLDialogAddsDomainThroughListAndPersists(t *testing.T) {
	a := sslRulesApp(t)
	tt := sslRulesTester(t, a)
	if err := tt.Click("Add domain"); err != nil {
		t.Fatal(err)
	}
	tt.Type("new.example.com")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("new.example.com") {
		t.Fatalf("the added domain is not in the list: %v", tt.Texts())
	}
	if _, ok := tt.AccessNamed("Remove domain: new.example.com"); !ok {
		t.Fatal("the added domain has no named remove control")
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	cfg, err := a.readSSL()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Hosts) != 1 || cfg.Hosts[0] != "new.example.com" {
		t.Fatalf("saved hosts = %v, want [new.example.com]", cfg.Hosts)
	}
	if a.sslHosts != "new.example.com" {
		t.Fatalf("in-memory hosts = %q", a.sslHosts)
	}
	if a.sslOpen {
		t.Fatal("Save did not close the dialog")
	}
}

// A failed save keeps the dialog and says so in it, not after it closes.
func TestSSLDialogShowsAFailedSave(t *testing.T) {
	a := sslRulesApp(t, "old.example.com")
	path := a.sslPath
	a.sslPath = t.TempDir() // A folder cannot be written as a file.
	tt := sslRulesTester(t, a)
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	problem := a.notices[len(a.notices)-1].line()
	r, ok := tt.Find(problem)
	save, found := tt.Find("Save")
	if !a.sslOpen || !ok || !found || r.H == 0 || r.Y+r.H > save.Y {
		t.Fatalf("the failure %q at %+v is not above Save at %+v", problem, r, save)
	}
	// As long as reading it takes.
	for i := range a.noticeUI.pending {
		a.noticeUI.pending[i].at = time.Now().Add(-time.Minute)
	}
	a.sslPath = path
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if done := a.notices[len(a.notices)-1].line(); a.sslOpen || !tt.HasText(done) || tt.HasText(problem) {
		t.Fatalf("after the retry the window should say only %q: %q", done, tt.Texts())
	}
}

func TestSSLDialogRefusesInvalidAndDuplicateDomains(t *testing.T) {
	a := sslRulesApp(t, "keep.example")
	tt := sslRulesTester(t, a)
	if err := tt.Click("Add domain"); err != nil {
		t.Fatal(err)
	}
	tt.Type("https://bad.example/path")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("Enter a valid domain name, such as api.example.com.") {
		t.Fatalf("invalid input has no inline error: %v", tt.Texts())
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.sslOpen {
		t.Fatal("Save closed the dialog over an invalid pending domain")
	}
	if a.sslHosts != "keep.example" {
		t.Fatalf("invalid input changed the list: %q", a.sslHosts)
	}

	field, ok := tt.AccessByRole(ui.RoleTextField, "Add domain")
	if !ok {
		t.Fatalf("the add field disappeared after an invalid entry: %v", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("keep.example")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("That domain is already in this list.") {
		t.Fatalf("duplicate input has no message: %v", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sslHosts != "keep.example" {
		t.Fatalf("Cancel changed the saved list: %q", a.sslHosts)
	}
}

func TestSSLDialogSavesEachStagedList(t *testing.T) {
	a := sslRulesApp(t)
	tt := sslRulesTester(t, a)
	if err := tt.Click("Never decrypt 0"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Add domain"); err != nil {
		t.Fatal(err)
	}
	tt.Type("private.example.com")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if err := tt.Click("Allow untrusted upstream 0"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Add domain"); err != nil {
		t.Fatal(err)
	}
	tt.Type("api.local:8443")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	cfg, err := a.readSSL()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Exclude) != 1 || cfg.Exclude[0] != "private.example.com" {
		t.Fatalf("saved exclude = %v", cfg.Exclude)
	}
	if len(cfg.AllowUntrusted) != 1 || cfg.AllowUntrusted[0] != "api.local:8443" {
		t.Fatalf("saved allow-untrusted = %v", cfg.AllowUntrusted)
	}
	if len(cfg.Hosts) != 0 {
		t.Fatalf("writing another tab changed hosts: %v", cfg.Hosts)
	}
}

func TestSSLDialogRemovesRowOnlyWhenSaved(t *testing.T) {
	a := sslRulesApp(t, "remove.example", "keep.example")
	tt := sslRulesTester(t, a)
	if err := tt.Click("Remove domain: remove.example"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("remove.example") {
		t.Fatalf("the removed row is still visible: %v", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sslHosts != "remove.example\nkeep.example" {
		t.Fatalf("Cancel kept a removal: %q", a.sslHosts)
	}
	if cfg := a.inspectionConfig(); len(cfg.Hosts) != 2 {
		t.Fatalf("Cancel changed the active rules: %+v", cfg)
	}
}

func TestSSLDialogSearchFiltersRowsAndFindsTheField(t *testing.T) {
	a := sslRulesApp(t, "api.example.com", "private.example.com")
	tt := sslRulesTester(t, a)
	// Cmd/Ctrl+F focuses the search field without a click.
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Type("private")
	tt.Frame()
	if tt.HasText("api.example.com") {
		t.Fatalf("the search did not hide the non-matching row: %v", tt.Texts())
	}
	if !tt.HasText("private.example.com") {
		t.Fatalf("the search hid the matching row: %v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleTextField, "Search domains"); !ok {
		t.Fatal("the search field has no accessible name")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.HasText("api.example.com") {
		t.Fatalf("Escape did not clear the filter: %v", tt.Texts())
	}
}

func TestSSLDialogDeleteAndBackspaceRemoveTheFocusedRow(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  ui.Key
	}{
		{"delete", ui.KeyDelete},
		{"backspace", ui.KeyBackspace},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := sslRulesApp(t, "remove.example", "keep.example")
			tt := sslRulesTester(t, a)
			if err := tt.Click("remove.example"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, tc.key)
			tt.Frame()
			if tt.HasText("remove.example") {
				t.Fatalf("%s did not remove the focused row: %v", tc.name, tt.Texts())
			}
			if err := tt.Click("Save"); err != nil {
				t.Fatal(err)
			}
			cfg, err := a.readSSL()
			if err != nil {
				t.Fatal(err)
			}
			if len(cfg.Hosts) != 1 || cfg.Hosts[0] != "keep.example" {
				t.Fatalf("saved hosts after %s = %v, want [keep.example]", tc.name, cfg.Hosts)
			}
		})
	}
}

// The domains editor is one block of its card, not a row per control: no line
// crosses it between the tabs, the search field and the list. The local apps
// card has one hairline under its action.
func TestSSLDialogCardLines(t *testing.T) {
	a := sslRulesApp(t, "api.example.com")
	a.sslApps = []capture.SSLApp{{Name: "Fetcher", Path: "/opt/fetcher"}}
	tt := sslRulesTester(t, a)
	image := tt.Image()
	// lines gives the height of each line crossing the card's left inset
	// between two heights.
	lines := func(x, from, to float32) []int {
		var out []int
		background := uikit.Light.Background
		isBackground := func(x, y int) bool {
			c := image.RGBAAt(x, y)
			return c.R == background.R && c.G == background.G && c.B == background.B
		}
		inLine := false
		for y := int(from); y < int(to); y++ {
			// An antialiased corner can shade the inset on macOS. A line
			// also crosses the flat part of the card beyond the corner.
			if isBackground(int(x), y) || isBackground(int(x+uikit.CardPaddingX), y) {
				inLine = false
				continue
			}
			if inLine {
				out[len(out)-1]++
			} else {
				out = append(out, 1)
				inLine = true
			}
		}
		return out
	}
	domains, ok := tt.Find("Decryption domains")
	apps, okApps := tt.Find("Local apps")
	cancel, okCancel := tt.Find("Cancel")
	if !ok || !okApps || !okCancel {
		t.Fatalf("the dialog's cards are not shown: %v", tt.Texts())
	}
	// The card's own two edges, and nothing between them.
	if got := lines(domains.X+14, domains.Y+domains.H, apps.Y); !slices.Equal(got, []int{1, 1}) {
		t.Errorf("lines across the domains card = %v, want its top and bottom edges", got)
	}
	if got := lines(apps.X+14, apps.Y+apps.H, cancel.Y); !slices.Equal(got, []int{1, 1, 1}) {
		t.Errorf("lines across the local apps card = %v, want its edges and one line under the action", got)
	}
}
