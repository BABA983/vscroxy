package app

import (
	"slices"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/hosts"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui/editor"
)

// What is named when it is made, a command, an open page's tab and the marks
// in a host profile, must follow a language chosen later.
func TestLanguageChangeRenamesWhatIsAlreadyOpen(t *testing.T) {
	locale := "en"
	i18n.SetLocaleFunc(func() string { return locale })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	a.openPageTab(pageOverview, tabOpen{})
	step(tt)
	command := func() string {
		at := slices.IndexFunc(a.actions(), func(x action) bool { return x.id == "app.settings" })
		if at < 0 {
			t.Fatal("no settings command")
		}
		return a.actions()[at].label
	}
	tab := func() string {
		for _, e := range a.tabsGroup().tabs() {
			if e.kind == pageOverview {
				return e.title
			}
		}
		t.Fatal("the overview tab closed")
		return ""
	}
	a.profiles.set = hosts.Set{Profiles: []hosts.Profile{{Name: "Staging", On: true, Text: "10.0.3.4O a.test\n10.0.0.1 b.test\n10.0.0.2 b.test"}}}
	st := &editor.State{Buffer: editor.NewBuffer(a.profiles.set.Profiles[0].Text)}
	marks := func() []string {
		a.profileDiagnostics(st, 0)
		var out []string
		for _, d := range a.profiles.diag {
			out = append(out, d.Message)
		}
		return out
	}

	if got := []string{command(), tab()}; !slices.Equal(got, []string{"Open settings…", "Overview"}) {
		t.Fatalf("in English: %q", got)
	}
	if got := marks(); !slices.Contains(got, `"10.0.3.4O" is not an address`) {
		t.Fatalf("in English: %q", got)
	}
	locale = "zh-Hans"
	step(tt)
	tt.Advance(100 * time.Millisecond)
	if got := []string{command(), tab()}; !slices.Equal(got, []string{"打开设置…", "概览"}) {
		t.Fatalf("after choosing Chinese: %q", got)
	}
	got := marks()
	for _, want := range []string{"“10.0.3.4O”不是地址", "被 第 2 行 覆盖（10.0.0.1）"} {
		if !slices.Contains(got, want) {
			t.Fatalf("after choosing Chinese: %q, want %q", got, want)
		}
	}
}
