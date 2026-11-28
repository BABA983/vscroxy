package app

import (
	"path/filepath"
	"testing"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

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
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en-US")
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
}
