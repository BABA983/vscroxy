package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// environmentShortcutApp opens a request tab with an environment list and its
// body editor built, then frames once. takesText reports the frame's focus.
func environmentShortcutApp(t *testing.T) (*app, *requestDocument, *ui.Tester, func() bool) {
	t.Helper()
	a := workspaceApp()
	a.envsPath = filepath.Join(t.TempDir(), "env.json")
	a.envs = []environment{{Name: "Local"}, {Name: "Staging"}}
	a.activeEnv = "Local"
	d := openCleanTab(a, "Request", "https://example.test/")
	d.composeTab, d.bodyMode, d.composeBody = composeTabBody, "Raw", `{"a":1}`
	// The window's context lasts as long as the tester, so the answer stays
	// live even though the view is built once.
	var c *ui.Context
	tt := newTester(t, func() {
		c = ui.Current()
		a.view()
	}, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	return a, d, tt, func() bool { return c.FocusTakesText() }
}

// TestEnvironmentShortcutOpensThePicker checks Postman's Environment Selector:
// with a request tab active and nothing editable focused, Alt+E opens the tab
// bar's picker and the arrows navigate its options.
func TestEnvironmentShortcutOpensThePicker(t *testing.T) {
	a, _, tt, takesText := environmentShortcutApp(t)
	if takesText() {
		t.Fatal("the fresh request tab starts with text focus")
	}
	tt.Key(ui.Alt, ui.KeyE)
	tt.Frame()
	if !a.envSelectOpen {
		t.Fatal("Alt+E did not open the environment picker")
	}
	if !tt.HasText("Staging") {
		t.Fatalf("the picker did not list Staging: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.envSelectOpen {
		t.Fatal("Escape did not close the environment picker")
	}
	tt.Key(ui.Alt, ui.KeyE)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.activeEnv != "Staging" || a.envSelectOpen {
		t.Fatalf("after ↓ Enter: environment = %q, picker open = %v", a.activeEnv, a.envSelectOpen)
	}
}

func TestEnvironmentSwitchDoesNotRetryAConflict(t *testing.T) {
	a, _, tt, _ := environmentShortcutApp(t)
	if err := a.saveLocalEnvs(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.envsPath, []byte(`{"active":"external"}`), 0600); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Alt, ui.KeyE)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.activeEnv != "Local" || a.envSelectOpen {
		t.Fatalf("failed save left environment %q, open = %v", a.activeEnv, a.envSelectOpen)
	}
}

// TestEnvironmentShortcutYieldsToTextFocus checks Alt+E where a US Mac keyboard
// types an acute accent. The command must not steal the key from a field or
// editor that takes text.
func TestEnvironmentShortcutYieldsToTextFocus(t *testing.T) {
	cases := []struct {
		name  string
		focus func(*requestDocument, *ui.Tester)
	}{
		{"text field", func(d *requestDocument, tt *ui.Tester) {
			d.urlInput.Focus()
			step(tt)
			tt.Frame()
		}},
		{"code editor", func(d *requestDocument, tt *ui.Tester) {
			d.unicodeHandle("body").Focus()
			step(tt)
			tt.Frame()
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, d, tt, takesText := environmentShortcutApp(t)
			tc.focus(d, tt)
			if !takesText() {
				t.Fatalf("the focused %s does not take text", tc.name)
			}
			tt.Key(ui.Alt, ui.KeyE)
			tt.Frame()
			if a.envSelectOpen || tt.HasText("Staging") {
				t.Fatalf("Alt+E opened the environment picker while the %s has focus", tc.name)
			}
		})
	}
}

// TestEnvironmentShortcutNeedsARequestTab checks the command is disabled with
// a reason where no request tab shows the picker, and keeps the key quiet.
func TestEnvironmentShortcutNeedsARequestTab(t *testing.T) {
	a := workspaceApp()
	a.envs = []environment{{Name: "Local"}, {Name: "Staging"}}
	tt := newTester(t, a.view, 1280, 800)
	step(tt)
	x := pick(a.actions(), "environment.pick")
	if x.enabled || x.reason == "" {
		t.Fatalf("environment.pick = enabled %t reason %q, want disabled with a reason", x.enabled, x.reason)
	}
	tt.Key(ui.Alt, ui.KeyE)
	tt.Frame()
	if a.envSelectOpen {
		t.Fatal("Alt+E opened the picker without a request tab")
	}
}

// TestEnvironmentShortcutOpensTheEditorWithoutAnEnvironment checks the empty
// case: there is no picker to open, so the shortcut opens the environment
// editor the empty control itself shows.
func TestEnvironmentShortcutOpensTheEditorWithoutAnEnvironment(t *testing.T) {
	a := workspaceApp()
	openCleanTab(a, "Request", "https://example.test/")
	tt := newTester(t, a.view, 1280, 800)
	step(tt)
	if x := pick(a.actions(), "environment.pick"); !x.enabled {
		t.Fatalf("environment.pick is disabled on a request tab: %q", x.reason)
	}
	tt.Key(ui.Alt, ui.KeyE)
	tt.Frame()
	if !a.varsOpen {
		t.Fatal("Alt+E did not open the environment editor when no environment exists")
	}
}

// TestEnvironmentSwitchPersists checks the tab bar's selector writes the
// active environment to the local environment file, so a restart restores it.
func TestEnvironmentSwitchPersists(t *testing.T) {
	a := workspaceApp()
	a.envsPath = filepath.Join(t.TempDir(), "env.json")
	a.envs = []environment{{Name: "Local"}, {Name: "Staging"}}
	a.activeEnv = "Local"
	if err := a.saveLocalEnvs(); err != nil {
		t.Fatal(err)
	}
	openCleanTab(a, "Request", "https://example.test/")
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if err := tt.Click(locales.ActiveEnvironment()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Staging"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.activeEnv != "Staging" {
		t.Fatalf("active environment = %q, want Staging", a.activeEnv)
	}
	f, err := a.loadEnvFile()
	if err != nil {
		t.Fatal(err)
	}
	if f.Active != "Staging" {
		t.Fatalf("saved active environment = %q, want Staging", f.Active)
	}
	for _, label := range []string{locales.ActiveEnvironment(), locales.NoEnvironment()} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if a.activeEnv != "" {
		t.Fatal("No environment left an environment selected")
	}
	a.loadEnvsState()
	if a.activeEnv != "" || len(a.envs) != 2 {
		t.Fatal("reload did not preserve the explicit empty selection and both environments")
	}
}
