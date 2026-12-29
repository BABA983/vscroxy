package app

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func paletteFindEntry(entries []paletteEntry, label string) (paletteEntry, bool) {
	for _, e := range entries {
		if e.label == label {
			return e, true
		}
	}
	return paletteEntry{}, false
}

// TestQuickAccessPrefixesLimitScope keeps the mixed results of a bare query
// while each prefix shows only its own provider's rows. VS Code picks a
// provider by its leading prefix and scores only the text after it.
func TestQuickAccessPrefixesLimitScope(t *testing.T) {
	a := paletteTestApp()
	actions := a.actions()
	if got := paletteLabels(a.paletteRankedResults("order", nil).entries); !slices.Equal(got, []string{"Orders", "Create order"}) {
		t.Fatalf("unprefixed order = %v", got)
	}
	if got := paletteLabels(a.paletteRankedResults("order", actions).entries); !slices.Contains(got, "Create order") {
		t.Fatalf("unprefixed palette lost its request result: %v", got)
	}

	t.Run("commands", func(t *testing.T) {
		result := a.paletteRankedResults(">layout", actions)
		if len(result.entries) == 0 {
			t.Fatal(">layout found no commands")
		}
		for _, e := range result.entries {
			if !e.header && !e.action {
				t.Fatalf(">layout included a library row: %+v", e)
			}
		}
		if _, ok := paletteFindEntry(result.entries, "Layout: Side by side"); !ok {
			t.Fatalf(">layout missed its command: %v", paletteLabels(result.entries))
		}
	})
	t.Run("bare commands", func(t *testing.T) {
		result := a.paletteRankedResults(">", actions)
		if len(result.entries) == 0 {
			t.Fatal("a bare > listed no commands")
		}
		for _, e := range result.entries {
			if !e.header && !e.action {
				t.Fatalf("bare > included a library row: %+v", e)
			}
		}
	})
	t.Run("requests", func(t *testing.T) {
		result := a.paletteRankedResults("#order", actions)
		if got := paletteLabels(result.entries); !slices.Equal(got, []string{"Create order"}) {
			t.Fatalf("#order = %v", got)
		}
		if result.entries[0].action {
			t.Fatal("a request prefix included a command")
		}
		if got := paletteLabels(a.paletteRankedResults("#order", nil).entries); !slices.Equal(got, []string{"Create order"}) {
			t.Fatalf("paletteSearch #order = %v", got)
		}
	})
	t.Run("environments and variables", func(t *testing.T) {
		result := a.paletteRankedResults("$base", actions)
		got := paletteLabels(result.entries)
		if !slices.Contains(got, "base_url") {
			t.Fatalf("$base = %v, missing the variable", got)
		}
		for _, e := range result.entries {
			if e.action {
				t.Fatalf("$base included a command: %+v", e)
			}
		}
		local := paletteLabels(a.paletteRankedResults("$local", nil).entries)
		if !slices.Contains(local, "Local") || slices.Contains(local, "Create order") || slices.Contains(local, "Orders") {
			t.Fatalf("$local = %v, want environments and variables only", local)
		}
	})
}

// TestQuickAccessHelp lists every prefix and makes choosing one fill the
// field with it, as VS Code's '?' provider does.
func TestQuickAccessHelp(t *testing.T) {
	a := paletteTestApp()
	help := a.paletteRankedResults("?", a.actions())
	prefixes := []string{">", "#", "$", "?"}
	if len(help.entries) != len(prefixes) {
		t.Fatalf("help = %v, want all prefixes", paletteLabels(help.entries))
	}
	for i, prefix := range prefixes {
		if !strings.HasPrefix(help.entries[i].label, prefix+"  ") || help.entries[i].detail == "" {
			t.Fatalf("help order = %v, want prefixes registered first", paletteLabels(help.entries))
		}
		w := &a.workbench
		w.paletteOpen, w.query, w.command = true, "?", i
		a.runPalette(help.entries, i)
		if !w.paletteOpen || w.query != prefix || w.command != 0 {
			t.Fatalf("choosing %s left open=%t query=%q row=%d", prefix, w.paletteOpen, w.query, w.command)
		}
		if got := a.paletteRankedResults("?", nil).entries[0].label; got != help.entries[i].label {
			t.Fatalf("most recent prefix %s lost to %q", prefix, got)
		}
	}
	if got := paletteLabels(a.paletteRankedResults("?comm", a.actions()).entries); !slices.Equal(got, []string{">  Commands"}) {
		t.Fatalf("filtered help = %v", got)
	}
}

func TestQuickAccessSwitchScopeAndNoResults(t *testing.T) {
	a := paletteTestApp()
	for _, query := range []string{"#order", "$order", "  # order  ", ">zzzzzzz", "?zzzzzzz", "zzzzzzz"} {
		result := a.paletteRankedResults(query, a.actions())
		var want []string
		if strings.HasPrefix(strings.TrimSpace(query), "#") {
			want = []string{"Create order"}
		}
		if got := paletteLabels(result.entries); !slices.Equal(got, want) || result.more != 0 {
			t.Fatalf("%q: %v + %d, want %v", query, got, result.more, want)
		}
	}
	tt := newTester(t, a.view, 1100, 720)
	snapshot := func(name string) {
		if dir := os.Getenv("VSCROXY_PALETTE_SNAPSHOTS"); dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			writeFeatureScreenshot(t, dir, name+".png", tt.Image())
		}
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("?req")
	snapshot("help-requests")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("Create order") || a.workbench.query != "#" {
		t.Fatal("help did not switch to saved requests")
	}
	snapshot("requests")
	tt.Type("zzzzzzz")
	tt.Key(0, ui.KeyEnter)
	if !a.workbench.paletteOpen || !tt.HasText(locales.NoMatchingCommandsRequestsOr()) || tt.HasText("Create order") {
		t.Fatal("empty scope retained or activated a stale result")
	}
	snapshot("no-results")
}

// TestQuickAccessPrefixKeepsFuzzyContract checks that the prefix is not part
// of the scored text: the row's matches and detail matches are byte-identical
// to the same search without the prefix.
func TestQuickAccessPrefixKeepsFuzzyContract(t *testing.T) {
	a := paletteTestApp()
	actions := a.actions()
	mixed := a.paletteRankedResults("create order", actions)
	scoped := a.paletteRankedResults("#create order", actions)
	plain, plainOK := paletteFindEntry(mixed.entries, "Create order")
	prefixed, prefixOK := paletteFindEntry(scoped.entries, "Create order")
	if !plainOK || !prefixOK {
		t.Fatalf("Create order missing: mixed=%v scoped=%v", paletteLabels(mixed.entries), paletteLabels(scoped.entries))
	}
	if !reflect.DeepEqual(plain.matches, prefixed.matches) || !reflect.DeepEqual(plain.detailMatches, prefixed.detailMatches) {
		t.Fatalf("prefix changed highlights: %+v vs %+v", plain, prefixed)
	}
	if len(prefixed.matches) == 0 {
		t.Fatal("the prefixed fuzzy query produced no highlighted runs")
	}
	// Recent history keeps ordering scoped rows too, including a bare prefix
	// where every row has the same standing score.
	a.workbench.rememberPalette("request:" + a.requests[2].key())
	if got := paletteLabels(a.paletteRankedResults("#", actions).entries); len(got) == 0 || got[0] != "Health" {
		t.Fatalf("recent request did not lead the # scope: %v", got)
	}
	a.workbench.rememberPalette("command:view.layout-right")
	recent := a.paletteRankedResults(">", actions).entries
	if len(recent) < 2 || recent[0].label != "Recent" || recent[0].header != true || recent[1].label != "Layout: Side by side" {
		t.Fatalf("recent command did not lead the > scope: %v", paletteLabels(recent))
	}
}

// Looking up a term must not end below requests that merely contain its
// letters, yet a request of that very name still comes first.
func TestPaletteLeadsWithTheExactTerm(t *testing.T) {
	for name, want := range map[string]string{"Server streaming replies": "SNI · " + locales.LearnTerms(), "SNI": "SNI"} {
		a := paletteTestApp()
		a.requests = []savedRequest{{ID: "1", Name: "Sign a request in a script"}, {ID: "2", Name: name}}
		if got := paletteLabels(a.paletteRankedResults("sni", nil).entries); len(got) < 3 || got[0] != want {
			t.Errorf("with a request named %q: %q, want %q first", name, got, want)
		}
	}
}
