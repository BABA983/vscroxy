package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/rules"
	"github.com/egoist/mygo/ui/editor"
)

func TestRuleBodyCannotReplaceUnseenContents(t *testing.T) {
	for _, change := range []string{"target changed", "file appeared", "file modified"} {
		a := workspaceApp()
		dir := t.TempDir()
		a.rulesPath = filepath.Join(dir, "rules.json")
		path := filepath.Join(dir, "body.txt")
		target := path
		if change == "target changed" {
			target = ""
		} else if change == "file modified" {
			if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		a.editRule(-1, capture.Rule{Type: capture.RuleMapLocal, Match: "/test", Target: target})
		a.loadRuleBody()
		a.ruleUI.body.Buffer.Edit(editor.Edit{Text: "draft"})
		a.ruleUI.draft.Target = path
		if err := os.WriteFile(path, []byte("external"), 0600); err != nil {
			t.Fatal(err)
		}
		a.saveRule()
		if data, err := os.ReadFile(path); err != nil || string(data) != "external" || a.ruleUI.problem == "" || len(a.rules) != 0 {
			t.Fatalf("%s: unseen file not protected: %q, %v, %s", change, data, err, a.ruleUI.problem)
		}
	}
}

func TestCapturedRulesMatchOnlyTheOriginalRequest(t *testing.T) {
	for _, tc := range []struct {
		kind                   capture.RuleType
		method, address, other string
	}{
		{capture.RuleMapLocal, "GET", "https://example.com/", "https://example.com/orders"},
		{capture.RuleBreak, "GET", "https://example.com/?page=1", "https://example.com/?page=12"},
		{capture.RuleBreakMessage, "WS", "wss://example.com/a+b", "wss://example.com/ab"},
	} {
		a := workspaceApp()
		a.rulesPath = filepath.Join(t.TempDir(), "rules.json")
		a.ruleFromFlow(flow{url: tc.address, method: tc.method, status: 200, resBody: "ok"}, tc.kind)
		a.saveRule()
		if len(a.rules) != 1 {
			t.Fatal(a.ruleUI.problem)
		}
		for _, url := range []string{tc.address, tc.other} {
			preview := capture.PreviewRules(a.rules, rules.Request{Method: "GET", URL: url}, true)
			if (preview[0].Step > 0) != (url == tc.address) {
				t.Errorf("%s for %s: %+v", tc.kind, url, preview)
			}
		}
	}
}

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
