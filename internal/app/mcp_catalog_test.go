package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The catalog follows the request's Tools/Resources/Prompts tab: it has no
// second segmented navigation of its own.
func TestMCPCatalogFollowsTheRequestTab(t *testing.T) {
	a := workspaceApp()
	galleryMCP(a)
	u := a.requestDocument.mcpState()
	u.responseTab = 2

	u.tab = mcpTabResources
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Welcome") || tt.HasText("Echo") {
		t.Fatalf("resources tab did not show the resources catalog: %v", tt.Texts())
	}

	u.tab = mcpTabTools
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Echo") || tt.HasText("Welcome") {
		t.Fatalf("tools tab did not show the tools catalog: %v", tt.Texts())
	}
	if err := tt.Click("Fail"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if u.catalogRow != 1 || a.requestDocument.mcpConfig.Tool != "fail" {
		t.Fatalf("clicking a tool chose row %d, tool %q", u.catalogRow, a.requestDocument.mcpConfig.Tool)
	}
	u.tab = mcpTabResources
	tt.Frame()
	tt.Frame()
	if err := tt.Click("Welcome"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if u.catalogRow != 0 || a.requestDocument.mcpConfig.ResourceURI != "memo://welcome" {
		t.Fatalf("clicking a resource chose row %d, URI %q", u.catalogRow, a.requestDocument.mcpConfig.ResourceURI)
	}
	u.tab = mcpTabPrompts
	tt.Frame()
	tt.Frame()
	if err := tt.Click("Greet"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if u.catalogRow != 0 || a.requestDocument.mcpConfig.Prompt != "greet" {
		t.Fatalf("clicking a prompt chose row %d, prompt %q", u.catalogRow, a.requestDocument.mcpConfig.Prompt)
	}
}
