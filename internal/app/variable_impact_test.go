package app

import (
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestAuthSourcesStopAtNone(t *testing.T) {
	a := variableAssistApp()
	a.folders[0].Auth = request.Auth{Type: "Bearer", Token: "synthetic-marker"}
	a.folders[1].Auth.Type = "None"
	a.addDocument(savedRequest{Collection: "Shop/Orders", URL: "https://example.test", Method: "GET", Auth: request.Auth{Type: request.AuthInherit}}, "")
	a.composeTab = composeTabAuth
	tt := newTester(t, a.view, 980, 860)
	step(tt)
	winner := "✓ Shop/Orders · " + optionLabel("None")
	if !tt.HasText(winner) || tt.HasText("✓ Shop · Bearer") || tt.HasText("synthetic-marker") {
		t.Fatal("explicit None must shadow the parent")
	}
	a.setAuthType("Basic")
	step(tt)
	if tt.HasText(winner) {
		t.Fatal("explicit request auth must supersede inheritance")
	}
	if err := tt.Click("Shop · Bearer"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.folderUI.open || a.folderUI.draft.Path != "Shop" || a.folderUI.tab != 0 {
		t.Fatal("did not open parent auth")
	}
}

func TestVariableHoverCreateAndOpen(t *testing.T) {
	for _, name := range []string{"tenant", "missing_region"} {
		t.Run(name, func(t *testing.T) {
			a := variableAssistApp()
			openDraft(a, a.flows[0])
			a.composeURL = "https://example.test/{{" + name + "}}"
			tt := newTester(t, a.view, 980, 860)
			step(tt)
			r, ok := tt.Find("URL")
			if !ok {
				t.Fatal("missing URL field")
			}
			tt.MoveTo(ui.Point{X: r.X + 24, Y: r.Y + r.H/2})
			tt.Advance(time.Second)
			tt.Frame()
			label := locales.Definition()
			if name == "missing_region" {
				label = locales.CreateVariableIn(name, locales.KindPath(locales.Environment(), "Local"))
			}
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if _, ok := a.envs[0].Vars[name]; !ok || !a.varsOpen || a.varsName != "Local" || a.envs[0].Vars["tenant"] != "acme" {
				t.Fatal("expected the active definition without replacing existing values")
			}
		})
	}
}

func TestVariableHoverImpact(t *testing.T) {
	a := variableAssistApp()
	a.globals["tier"] = "global-tier"
	a.requests = []savedRequest{{ID: "other", Name: "Other", Collection: "Shop", URL: "https://example.test/{{tier}}", Method: "GET"}}
	a.addDocument(savedRequest{Name: "Here", Collection: "Shop/Orders", URL: "https://example.test/{{tier}}", Method: "GET"}, "")
	tt := newTester(t, a.view, 1450, 860)
	step(tt)
	rect, ok := tt.Find("URL")
	if !ok {
		t.Fatal("missing URL")
	}
	tt.MoveTo(ui.Point{X: rect.X + 24, Y: rect.Y + rect.H/2})
	tt.Advance(time.Second)
	tt.Frame()
	if !tt.HasText(locales.VariableOverrides(locales.ScopeGlobal() + " · " + locales.OriginInitial())) {
		t.Fatal("missing global override")
	}
	if err := tt.Click(locales.VariableImpact()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	refs := &a.variableRefs
	if !refs.open || !refs.impact || len(refs.matches) != 1 || refs.matches[0].Scope.Path != "Shop/Orders" || refs.matches[0].Owner != "document" {
		t.Fatal("impact must exclude definitions and the shadowed sibling")
	}
	a.openVariableReferences(refs.target)
	if refs.impact || len(refs.matches) != 4 {
		t.Fatalf("all references should include both definitions and both uses; got %d", len(refs.matches))
	}
}
