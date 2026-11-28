package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/egoist/mygo/ui"
)

func TestDroppedFilesImportEverySupportedPath(t *testing.T) {
	a := libraryApp(t)
	dir := t.TempDir()
	first := filepath.Join(dir, "first.http")
	second := filepath.Join(dir, "second.http")
	skipped := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(first, []byte("### One\nGET https://example.com/one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte("### Two\nGET https://example.com/two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skipped, []byte("not an import"), 0o600); err != nil {
		t.Fatal(err)
	}
	apply, err := a.loadDroppedImports(context.Background(), func(progressReport) {}, []string{first, second, skipped})
	if err != nil {
		t.Fatal(err)
	}
	apply()
	names := make([]string, 0, len(a.requests))
	for _, r := range a.requests {
		names = append(names, r.Name)
	}
	if len(names) != 2 || names[0] != "One" || names[1] != "Two" {
		t.Fatalf("dropped imports = %v, want One and Two", names)
	}
	if got := a.message; got == "" || !strings.Contains(got, "notes.txt") {
		t.Fatalf("skipped file was not named in the notice: %q", got)
	}
}

func TestScenarioDeleteKeepsMocksUntilUndoIsDropped(t *testing.T) {
	dir := t.TempDir()
	a := workspaceApp()
	a.rulesPath = filepath.Join(dir, "rules.json")
	mockDir := a.mocksDir()
	if err := os.MkdirAll(mockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(mockDir, "answer.bin")
	if err := os.WriteFile(target, []byte("mock body"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.rules = []capture.Rule{
		{Name: "Scoped mock", Type: capture.RuleMapLocal, Match: "/answer", Target: target, Scenario: "Offline"},
		{Name: "Other", Type: capture.RuleBlock, Match: "/other"},
	}
	if err := a.writeRules(a.rules); err != nil {
		t.Fatal(err)
	}
	a.deleteScenario("Offline")
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("delete removed the mock before undo could restore it: %v", err)
	}
	if len(a.rules) != 1 {
		t.Fatalf("rules after delete = %+v", a.rules)
	}
	a.undo()
	if len(a.rules) != 2 {
		t.Fatalf("undo did not restore the scenario rules: %+v", a.rules)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("undo lost the mock file: %v", err)
	}
	a.deleteScenario("Offline")
	a.undoHistory().Clear()
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("dropped undo left the mock file: %v", err)
	}
}

func TestEnvironmentRenameIsOneEnvironmentAndDeleteUndoes(t *testing.T) {
	a := workspaceApp()
	a.envsPath = filepath.Join(t.TempDir(), "env.json")
	a.envs = []environment{
		{Name: "Local", Vars: map[string]string{"base": "https://local"}},
		{Name: "Staging", Vars: map[string]string{"base": "https://staging"}},
	}
	a.activeEnv = "Local"
	a.editEnvironment("Local")
	a.varsName = "Renamed"
	a.saveVars()
	if len(a.envs) != 2 || a.envs[0].Name != "Renamed" || a.envs[1].Name != "Staging" {
		t.Fatalf("rename produced %+v, want one renamed environment", a.envs)
	}
	if a.activeEnv != "Renamed" || a.varsChoice != "Renamed" {
		t.Fatalf("active=%q choice=%q after rename", a.activeEnv, a.varsChoice)
	}
	a.editEnvironment("Staging")
	a.deleteEnvironment("Staging")
	if len(a.envs) != 1 || a.envs[0].Name != "Renamed" {
		t.Fatalf("delete produced %+v", a.envs)
	}
	a.undo()
	if len(a.envs) != 2 || a.envs[1].Name != "Staging" {
		t.Fatalf("undo did not restore the deleted environment: %+v", a.envs)
	}
}

func TestEnvironmentDeleteConfirmationClosesAndUndoes(t *testing.T) {
	a := workspaceApp()
	a.envsPath = filepath.Join(t.TempDir(), "env.json")
	a.envs = []environment{{Name: "default", Vars: map[string]string{"base": "https://local"}}}
	a.activeEnv = "default"
	a.openVars()
	tt := ui.NewTester(a.view, 1100, 720)
	tt.Frame()
	if err := tt.Click("Delete…"); err != nil {
		t.Fatalf("open the environment delete confirmation: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Delete Environment: default?") {
		t.Fatalf("the confirmation did not open: %v", tt.Texts())
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatalf("confirm the environment delete: %v", err)
	}
	tt.Frame()
	if a.varsDeleteOpen {
		t.Fatal("the confirmation stayed open after Delete")
	}
	if len(a.envs) != 0 {
		t.Fatalf("delete left %+v", a.envs)
	}
	a.undo()
	if len(a.envs) != 1 || a.envs[0].Name != "default" {
		t.Fatalf("undo did not restore the environment: %+v", a.envs)
	}
}
