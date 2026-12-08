package app

import (
	"path/filepath"
	"testing"

	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

// TestEnvQuickLookCurrentValueReachesTheNextSend edits the Current cell and
// checks both what a send resolves now and what the environments file holds.
func TestEnvQuickLookCurrentValueReachesTheNextSend(t *testing.T) {
	a := workspaceApp()
	a.envsPath = filepath.Join(t.TempDir(), "env.json")
	a.envs = []environment{{Name: "Local", Vars: map[string]string{"baseUrl": "https://initial.example"}}}
	a.activeEnv = "Local"
	a.refreshEnvQuickLook()
	at := -1
	for i, row := range a.envLook.envRows {
		if row.Name == "baseUrl" {
			at = i
		}
	}
	if at < 0 {
		t.Fatalf("the quick look has no baseUrl row: %+v", a.envLook.envRows)
	}
	if got := a.activeVars()["baseUrl"]; got != "https://initial.example" {
		t.Fatalf("initial value resolves as %q", got)
	}
	a.envLook.envRows[at].Current = "https://current.example"
	a.envLook.envRows[at].HasCurrent = true
	a.saveEnvQuickLook()
	if a.envLook.problem != "" {
		t.Fatalf("save failed: %s", a.envLook.problem)
	}
	if got := a.activeVars()["baseUrl"]; got != "https://current.example" {
		t.Fatalf("next send resolves baseUrl as %q", got)
	}
	f, err := loadEnvs(&store.File{Path: a.envsPath})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Envs) != 1 || f.Envs[0].Current["baseUrl"] != "https://current.example" {
		t.Fatalf("saved environments = %+v", f.Envs)
	}
	if f.Envs[0].Vars["baseUrl"] != "https://initial.example" {
		t.Fatalf("editing Current changed the shared Initial value: %+v", f.Envs[0].Vars)
	}
}

// TestEnvQuickLookEditsCurrentInline drives the popover itself: the Current
// cell takes a typed value and the next send resolves it.
func TestEnvQuickLookEditsCurrentInline(t *testing.T) {
	a := workspaceApp()
	a.envsPath = filepath.Join(t.TempDir(), "env.json")
	a.envs = []environment{{Name: "Local", Vars: map[string]string{"baseUrl": "https://initial.example"}}}
	a.activeEnv = "Local"
	openCleanTab(a, "Create project", "https://api.example.com/v1/projects")
	tt := newTester(t, a.view, 1500, 900)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if err := tt.Click(locales.EnvironmentQuickLook()); err != nil {
		t.Fatalf("no quick look eye: %v", err)
	}
	tt.Frame()
	field, ok := tt.AccessByRole(ui.RoleTextField, locales.VariableCurrentValue(1))
	if !ok {
		t.Fatalf("the Current cell is not editable: %v", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: field.Bounds.X + 20, Y: field.Bounds.Y + field.Bounds.H/2})
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://inline.example")
	tt.Frame()
	if got := a.activeVars()["baseUrl"]; got != "https://inline.example" {
		t.Fatalf("the inline edit resolves as %q", got)
	}
}
