package app

import (
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/rules"
)

func TestRulePreviewSnapshotOwnsMutableConditions(t *testing.T) {
	a := workspaceApp()
	a.rules = []capture.Rule{{Apps: []string{"app"}, When: []rules.HeaderCondition{{Name: "X-Test"}}, Network: &capture.Throttle{FailurePercent: 25}}}
	saved := a.previewRulesSnapshot()
	a.rules[0].Apps[0] = "other"
	a.rules[0].When[0].Name = "X-Other"
	a.rules[0].Network.FailurePercent = 100
	if saved[0].Apps[0] != "app" || saved[0].When[0].Name != "X-Test" || saved[0].Network.FailurePercent != 25 {
		t.Fatal("in-place rule edits changed the previous preview inputs")
	}
}

// The list shows the order rules are tried in: each scenario under its header,
// folded while it is off, and the rules in none last.
func TestRuleListGroupsRulesByScenario(t *testing.T) {
	a := workspaceApp()
	a.rules = []capture.Rule{{Type: capture.RuleBlock, Match: "/always"}}
	list := func() string {
		var out []string
		for _, row := range a.ruleListRows() {
			if row.index < 0 {
				out = append(out, "["+row.scenario+"]")
			} else {
				out = append(out, a.rules[row.index].Match)
			}
		}
		return strings.Join(out, " ")
	}
	check := func(want string) {
		t.Helper()
		if got := list(); got != want {
			t.Fatalf("list = %q, want %q", got, want)
		}
	}
	check("/always") // nothing to tell apart, so no header
	a.rules = append(a.rules,
		capture.Rule{Type: capture.RuleBlock, Match: "/off", Scenario: "Off"},
		capture.Rule{Type: capture.RuleBlock, Match: "/on1", Scenario: "On", ScenarioActive: true},
		capture.Rule{Type: capture.RuleMapRemote, Match: "/on2", Scenario: "On", ScenarioActive: true},
	)
	check("[Off] [On] /on1 /on2 [] /always")
	a.ruleUI.folded = map[string]bool{"Off": false, "On": true}
	check("[Off] /off [On] [] /always")
	a.ruleUI.query = "/on" // a match is shown even in a folded group
	check("[On] /on1 /on2")
	a.ruleUI.query, a.ruleUI.filter = "", ruleFilterMapRemote
	check("[On]")
}
