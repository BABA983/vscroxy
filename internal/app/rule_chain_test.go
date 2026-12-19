package app

import (
	"slices"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/locales"
)

func TestRuleChainRecordedOrderAndCurrentLink(t *testing.T) {
	a := workspaceApp()
	const recorded = "Map Remote · /projects → https://archive.test"
	a.flows[0].actions = []string{"No Caching", recorded, "Legacy action", "Legacy action", "Response script old.js failed"}
	a.rules = []capture.Rule{{Type: capture.RuleBlock, Match: "/projects"}, {Type: capture.RuleMapRemote, Match: "/projects", Target: "https://today.test", Disabled: true}}
	tt := newTester(t, a.view, 980, 760)
	tt.Frame()
	if err := tt.Click(locales.RuleChain()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	texts := tt.Texts()
	for _, line := range a.flows[0].actions {
		i := slices.Index(texts, line)
		if i < 0 {
			t.Fatalf("missing or reordered %q: %v", line, texts)
		}
		texts = texts[i+1:]
	}
	if tt.HasText(locales.ChainDiff()) || tt.HasText("https://today.test") {
		t.Fatal("invented baseline or historical target")
	}
	if err := tt.Click(locales.ChainRule()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.ruleUI.index != 1 || a.ruleUI.draft.Target != "https://today.test" || a.toolsPage != "rules" {
		t.Fatal("wrong link")
	}
	a.rules = append(a.rules, a.rules[1])
	if a.linkedRule(recorded) != -1 {
		t.Fatal("ambiguous link")
	}
	a.rules = a.rules[:1]
	if a.linkedRule(recorded) != -1 {
		t.Fatal("linked different rule kind")
	}
}

func TestRuleChainDiffRequiresEvidence(t *testing.T) {
	a := workspaceApp()
	f := a.flows[0]
	f.id = 3
	f.resBody = `{"total":42}`
	f.actions = []string{"No Caching"}
	a.flows = append(a.flows, f)
	a.applyFilter()
	tt := newTester(t, a.view, 1440, 900)
	tt.Frame()
	if tt.HasText(locales.RuleChain()) {
		t.Fatal("chain on an untouched row")
	}
	a.picked, a.pickedID = 2, 3
	step(tt)
	if err := tt.Click(locales.RuleChain()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.ChainDiff()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.inspect.pane != inspectorDiff || !tt.HasText(locales.PreviousResponseLeft()) {
		t.Fatal("did not open response comparison")
	}
}
