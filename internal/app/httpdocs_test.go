package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/egoist/mygo/ui"
)

func TestHeaderNameSuggestionsRankPrefixBeforeContains(t *testing.T) {
	names := headerNameSuggestions("content", 30)
	if len(names) < 3 {
		t.Fatalf("suggestions = %q", names)
	}
	prefixMatches := 0
	for _, name := range names {
		if strings.HasPrefix(strings.ToLower(name), "content") {
			prefixMatches++
		}
	}
	for _, name := range names[prefixMatches:] {
		if strings.HasPrefix(strings.ToLower(name), "content") {
			t.Fatalf("prefix match %q follows a contains match: %q", name, names)
		}
	}
	if !slices.Contains(names, "content-type") {
		t.Fatalf("content-type missing: %q", names)
	}
	if got := headerNameSuggestions("type", 10); !slices.Contains(got, "content-type") {
		t.Fatalf("contains match missing: %q", got)
	}
	if got := headerNameSuggestions("content-type", 10); got != nil {
		t.Fatalf("an exact name still completes: %q", got)
	}
}

func TestHeaderValueSuggestionsFollowTheRowsHeader(t *testing.T) {
	if got := headerValueSuggestions("Content-Type", "app", 10); len(got) == 0 || got[0] != "application/json" {
		t.Fatalf("Content-Type suggestions = %q", got)
	}
	if got := headerValueSuggestions("Authorization", "be", 10); !slices.Equal(got, []string{"Bearer "}) {
		t.Fatalf("Authorization suggestions = %q", got)
	}
	if got := headerValueSuggestions("Accept-Encoding", "zs", 10); len(got) != 2 || got[0] != "zstd" {
		t.Fatalf("Accept-Encoding suggestions = %q", got)
	}
	if got := headerValueSuggestions("Accept-Encoding", "gzip, d", 10); len(got) != 1 || got[0] != "gzip, deflate, br, zstd" {
		t.Fatalf("Accept-Encoding full-list suggestion = %q", got)
	}
	if got := headerValueSuggestions("X-Custom", "anything", 10); got != nil {
		t.Fatalf("unknown header suggested %q", got)
	}
}

func TestHeaderGridCompletesNamesAndValues(t *testing.T) {
	a := variableAssistApp()
	openDraft(a, a.flows[0])
	d := a.requestDocument
	d.composeTab = composeTabHeaders
	d.headerRows = []request.Field{{}}
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	d.unicodeHandle("header-key-1").Focus()
	tt.Frame()
	tt.Type("accept-e")
	tt.Frame()
	if !a.varsComplete.open || a.varsComplete.kind != completeHeaderName {
		t.Fatalf("header name completion did not open: %+v", a.varsComplete)
	}
	if !tt.HasText("accept-encoding") {
		t.Fatalf("name completion missing: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if d.headerRows[0].Name != "accept-encoding" {
		t.Fatalf("name = %q, want accept-encoding", d.headerRows[0].Name)
	}

	d.headerRows[0].Name = "Content-Type"
	d.unicodeHandle("header-value-1").Focus()
	tt.Frame()
	tt.Type("app")
	tt.Frame()
	if !a.varsComplete.open || a.varsComplete.kind != completeHeaderValue {
		t.Fatalf("header value completion did not open: %+v", a.varsComplete)
	}
	if !tt.HasText("application/json") {
		t.Fatalf("value completion missing: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if d.headerRows[0].Value != "application/json" {
		t.Fatalf("value = %q, want application/json", d.headerRows[0].Value)
	}
}

func TestHeaderGridKeepsVariableCompletion(t *testing.T) {
	a := variableAssistApp()
	openDraft(a, a.flows[0])
	d := a.requestDocument
	d.composeTab = composeTabHeaders
	d.headerRows = []request.Field{{Name: "Authorization"}}
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	d.unicodeHandle("header-value-1").Focus()
	tt.Frame()
	tt.Type("{{te")
	tt.Frame()
	if !a.varsComplete.open || a.varsComplete.kind != completeVariable {
		t.Fatalf("variable completion did not win over the header value: %+v", a.varsComplete)
	}
	if !tt.HasText("tenant") {
		t.Fatalf("variable completion missing: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if d.headerRows[0].Value != "{{tenant}}" {
		t.Fatalf("value = %q, want {{tenant}}", d.headerRows[0].Value)
	}
}
