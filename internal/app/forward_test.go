package app

import (
	"net/url"
	"path/filepath"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/rules"
	"github.com/egoist/mygo/ui"
)

func TestForwardCapture(t *testing.T) {
	a := snapshotApp()
	a.rules, a.rulesPath = nil, filepath.Join(t.TempDir(), "rules.json")
	f := a.flows[0]
	f.method = "GET"
	forward := func(address, scope, to string) {
		t.Helper()
		f.url = address
		a.openForward(f)
		a.forward.scope, a.forward.to = scope, to
		if err := a.saveForward(); err != nil {
			t.Fatal(to, err)
		}
	}
	// sentTo is where the rules send a request, or "" for its own server.
	sentTo := func(address string) string {
		t.Helper()
		f.url = address
		i := a.forwardedBy(f)
		if i < 0 {
			return ""
		}
		u, _ := url.Parse(address)
		to, err := a.rules[i].RemoteURL(u)
		if err != nil {
			t.Fatal(err)
		}
		return to.String()
	}
	check := func(want map[string]string) {
		t.Helper()
		for address, to := range want {
			if got := sentTo(address); got != to {
				t.Errorf("%s went to %q, want %q", address, got, to)
			}
		}
	}

	// The wide rule comes first, and must not take what the narrow ones name.
	const site = "https://dev.example.com"
	forward(site+"/cloud/portal/service/account/login?x=1", "/cloud/", "5173")
	forward(site+"/cloud/portal/service/account/login", "/cloud/portal/service/", "localhost:20001/service")
	forward(site+"/cloud/portal/service/user?id=1", "/cloud/portal/service/user", "127.0.0.1:9000/me")
	check(map[string]string{
		site + "/cloud/index.html":                             "http://localhost:5173/cloud/index.html",
		site + "/cloud/portal/service/account/callback?code=1": "http://localhost:20001/service/account/callback?code=1",
		site + "/cloud/portal/service/user?id=1":               "http://127.0.0.1:9000/me?id=1",
		site + "/cloud/portal/service/user?id=12":              "http://localhost:20001/service/user?id=12",
		site + "/cloud/portal/service/users":                   "http://localhost:20001/service/users",
		site + "/other":                                        "",
		"https://iam.example.com:9001/cloud/x":                 "",
		"wss://dev.example.com/cloud/ws":                       "ws://localhost:5173/cloud/ws",
	})
	// Forwarding the same folder again moves it.
	forward(site+"/cloud/a", "/cloud/", "https://stage.example.com")
	if len(a.rules) != 3 {
		t.Fatalf("the folder has two rules: %v", a.rules)
	}
	check(map[string]string{site + "/cloud/a": "https://stage.example.com/cloud/a", site + "/cloud/portal/service/x": "http://localhost:20001/service/x"})

	// Opening it again shows what is saved, also once it is stopped.
	a.rules = a.rules[1:2]
	f.url = site + "/cloud/portal/service/x"
	for range 2 {
		a.openForward(f)
		if e := a.forward; e.scope != "/cloud/portal/service/" || e.to != "localhost:20001/service/" {
			t.Fatalf("reopened with %q to %q", e.scope, e.to)
		}
		a.stopForward(f)
	}
	for _, bad := range []string{"", "ftp://x", "http://", "u:p@localhost:1", "localhost:1/?a=b"} {
		if u, err := forwardTarget(bad); err == nil {
			t.Errorf("%q was read as %s", bad, u)
		}
	}
	if u, err := forwardTarget("api.example.com"); err != nil || u.Scheme != "https" {
		t.Errorf("a public host: %v %v", u, err)
	}

	// Other kinds of rule, and ones for other requests, keep their place.
	a.rules = []capture.Rule{
		{Type: capture.RuleBlock, Match: "ads.example.com"},
		{Type: capture.RuleBlock, MatchMode: rules.URLWildcard, Match: "dev.example.com/*"},
	}
	forward(site+"/cloud/a", "/cloud/", "3000")
	if a.rules[0].Match != "ads.example.com" || a.rules[1].Type != capture.RuleMapRemote || a.rules[2].Type != capture.RuleBlock {
		t.Fatalf("order: %v", a.rules)
	}
}

func TestForwardDialog(t *testing.T) {
	a := snapshotApp()
	a.rules, a.rulesPath = nil, filepath.Join(t.TempDir(), "rules.json")
	f := a.flows[0]
	f.url = "https://dev.example.com/cloud/service/auth/login?page=1"
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	a.openForward(f)
	step(tt)
	tt.Type("3000")
	tt.Frame()
	if !tt.HasText("→ http://localhost:3000/cloud/service/auth/login") || a.forward.scope != "/cloud/service/auth/" {
		t.Fatal("no preview of the address", a.forward.scope, tt.Texts())
	}
	// A folder both addresses have is the one that is forwarded.
	tt.Type("/service")
	tt.Frame()
	if !tt.HasText("→ http://localhost:3000/service/auth/login") {
		t.Fatal(a.forward.scope, tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.forward.open || len(a.rules) != 1 || a.rules[0].Match != "dev.example.com/cloud/service/*" || a.forwardedBy(f) != 0 {
		t.Fatalf("saved %v", a.rules)
	}
}

// Changes made from captures become a scenario in the footer, which switches
// them together, and changes made while it is on join it.
func TestScenarioFromCaptures(t *testing.T) {
	a := snapshotApp()
	a.rules, a.rulesPath = nil, filepath.Join(t.TempDir(), "rules.json")
	f := a.flows[0]
	f.method, f.url = "GET", "https://dev.example.com/service/user"
	forward := func(scope, to string) {
		t.Helper()
		a.openForward(f)
		a.forward.scope, a.forward.to = scope, to
		if err := a.saveForward(); err != nil {
			t.Fatal(err)
		}
	}
	change := func(path string, value any) {
		t.Helper()
		if err := a.saveValueChanges(f, []valueChange{{path: path, any: true, value: value}}); err != nil {
			t.Fatal(err)
		}
	}
	changed := func(path string) bool {
		_, found := a.findValueChange(f, path, "")
		return found
	}
	forward("/service/", "3000")
	change("response.status", 503)
	forward("/service/user", "4000")

	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	pick := func(role ui.AccessRole, name string) {
		t.Helper()
		if err := tt.Click("Switch scenario"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		item, ok := tt.AccessByRole(role, name)
		if !ok {
			t.Fatalf("no %q in the menu: %v", name, tt.Texts())
		}
		tt.ClickAt(ui.Point{X: item.Bounds.X + item.Bounds.W/2, Y: item.Bounds.Y + item.Bounds.H/2})
		step(tt)
	}
	if !tt.HasText("3 rules on") {
		t.Fatal("the footer does not say that rules act", tt.Texts())
	}
	pick(ui.RoleMenuItem, "Save as scenario…")
	tt.Type("Local login")
	tt.Frame()
	// The rule for the one address stays outside.
	outside := a.ruleName(a.rules[0])
	if err := tt.Click(outside); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	step(tt)
	saved, err := capture.LoadRules(a.rulesPath)
	if err != nil || a.scenarioUI.saving || capture.ActiveScenario(saved) != "Local login" || a.scenarioRuleCount("Local login") != 2 {
		t.Fatalf("saved %v %v", saved, err)
	}
	for _, r := range saved {
		if (r.Scenario == "") != (a.ruleName(r) == outside) {
			t.Errorf("%q is in %q", a.ruleName(r), r.Scenario)
		}
	}

	change("response.header.X-Local", "1")
	if a.scenarioRuleCount("Local login") != 2 || !changed("response.header.X-Local") {
		t.Fatalf("a change made while it is on did not join it: %v", a.rules)
	}
	f.url = "https://dev.example.com/service/other"
	if !tt.HasText("Scenario: Local login") || a.forwardedBy(f) < 0 {
		t.Fatal("the scenario is not on")
	}
	pick(ui.RoleMenuItemRadio, "No scenario")
	if a.forwardedBy(f) >= 0 {
		t.Error("its forwarding acts while it is off")
	}
	f.url = "https://dev.example.com/service/user"
	if changed("response.status") || changed("response.header.X-Local") || a.forwardedBy(f) < 0 {
		t.Error("switching it off did not switch exactly its own rules")
	}

	// What always applies stays as it is where the scenario does otherwise.
	change("response.status", 404)
	step(tt)
	global := len(a.rules)
	pick(ui.RoleMenuItemRadio, "Local login")
	change("response.status", 500)
	forward("/service/user", "5000")
	if i := a.forwardedBy(f); len(a.rules) != global+1 || i < 0 || a.rules[i].Scenario != "Local login" || a.rules[i].Target != "http://localhost:5000" {
		t.Errorf("forwarding again: %v", a.rules)
	}
	status := func() any {
		home, _ := a.findValueChange(f, "response.status", "")
		doc, _ := capture.ReadRewrite(a.rules[home.rule].Target)
		_, value := stepValue(doc.Then[home.step])
		return value
	}
	if got := status(); got != 500 {
		t.Errorf("the scenario answers %v", got)
	}
	pick(ui.RoleMenuItemRadio, "No scenario")
	if got := status(); got != 404 || a.rules[a.forwardedBy(f)].Target != "http://localhost:4000" {
		t.Errorf("without it: status %v, %v", got, a.rules)
	}
}

// Forwarding from a tunnel offers to decrypt its host, and does no more.
func TestForwardTunnel(t *testing.T) {
	a := snapshotApp()
	a.flows = []flow{{id: 1, kind: "connect", method: "CONNECT", scheme: "https", host: "dev.example.com:443", url: "https://dev.example.com:443", status: 200}}
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	a.openForward(a.flows[0])
	step(tt)
	if a.inspectionConfig().Decrypts("dev.example.com") || !tt.HasText("The client must trust the CA certificate. An app that refuses it cannot connect while its host is decrypted.") {
		t.Fatal("no explanation before decrypting", tt.Texts())
	}
	if err := tt.Click("Decrypt dev.example.com"); err != nil {
		t.Fatal(err)
	}
	step(tt)
	if a.forward.tunnel || a.forward.open || !a.inspectionConfig().Decrypts("dev.example.com") || len(a.rules) != len(snapshotApp().rules) {
		t.Fatalf("after decrypting: %+v", a.forward)
	}
	// The old tunnel stays encrypted: it has to be opened again.
	a.openForward(a.flows[0])
	step(tt)
	if err := tt.Click("Drop open connections"); err != nil {
		t.Fatal(err)
	}
	if a.forward.tunnel {
		t.Fatal("the dialog stayed open")
	}
}
