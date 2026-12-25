package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/async"
	"github.com/baba983/vscroxy/internal/vault"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func globalSearchTestApp() *app {
	a := workspaceApp()
	a.clock = async.NewFakeClock()
	a.requests = []savedRequest{{
		ID: "find-1", Name: "Findme Request", Collection: "Workspace/Orders", Method: "POST",
		URL: "https://api.example.com/findme", Headers: "X-Findme: 1",
		Body: `{"findme":true}`, Pre: `pm.environment.set("findme", 1)`,
		Post: `console.log("findme")`, Description: "findme documentation",
	}}
	a.envs = []environment{{Name: "Findme Local", Vars: map[string]string{"findme_var": "findme-value"},
		Current: map[string]string{"findme_current": "local-value"}}}
	a.globals = map[string]string{"findme_global": "global-value"}
	a.flows = []flow{
		{id: 1, method: "GET", url: "https://api.example.com/findme-flow", host: "api.example.com", path: "/findme-flow",
			reqHeaders: "X-Findme: 1", reqHeader: http.Header{"X-Findme": {"1"}},
			reqBody: "{\"findme\":1}", respHeader: http.Header{}, resHeaders: "X-Findme: 2", resBody: "{\"findme\":2}"},
	}
	a.recount()
	a.applyFilter()
	return a
}

type searchRun struct {
	results []searchResult
	batches int
	limited bool
}

// runSearch drives the real scanner through its channels without goroutine
// sleeps: the context and the channels are all the test needs to observe it.
func runSearch(t *testing.T, s searchSnapshot) searchRun {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sink := make(chan searchBatch, 64)
	done := make(chan struct{})
	go func() { scanSearch(ctx, s, 1, sink, nil); close(done) }()
	var out searchRun
	collect := func(b searchBatch) {
		out.batches++
		out.results = append(out.results, b.results...)
		if b.limited > 0 {
			out.limited = true
		}
	}
	for {
		select {
		case b := <-sink:
			collect(b)
		case <-done:
			for {
				select {
				case b := <-sink:
					collect(b)
				default:
					return out
				}
			}
		}
	}
}

func scanQuery(t *testing.T, a *app, query string) searchRun {
	t.Helper()
	q, err := compileSearchQuery(query, &a.searchAll)
	if err != nil {
		t.Fatalf("compile %q: %v", query, err)
	}
	return runSearch(t, a.searchSnapshot(q, searchScopeAll))
}

func TestGlobalSearchFindsEverySourceAndField(t *testing.T) {
	a := globalSearchTestApp()
	got := scanQuery(t, a, "findme")
	bySource := map[searchSource][]string{}
	for _, r := range got.results {
		bySource[r.source] = append(bySource[r.source], r.field)
		if r.start < 0 || r.end > len(r.text) || r.text[r.start:r.end] == "" {
			t.Errorf("result %+v has no match range", r)
		}
	}
	want := map[searchSource][]string{
		searchCollections:  {locales.Name(), locales.Url(), locales.RequestHeadersLabel(), locales.RequestBody(), locales.PreRequestScript(), locales.PostResponseScript(), locales.Description()},
		searchEnvironments: {locales.Name(), locales.Initial(), locales.Current(), locales.GlobalVariable()},
		searchFlows:        {locales.Url(), locales.RequestHeaders(), locales.ResponseHeaders(), locales.RequestBody(), locales.ResponseBody()},
	}
	for source, fields := range want {
		for _, field := range fields {
			if !containsString(bySource[source], field) {
				t.Errorf("source %d has no %q field: %v", source, field, bySource[source])
			}
		}
	}
	if got.batches < 2 {
		t.Errorf("search delivered %d batches, want streaming in several", got.batches)
	}
}

func containsString(values []string, want string) bool {
	return slices.Contains(values, want)
}

func TestGlobalSearchLiteralOffsets(t *testing.T) {
	a := globalSearchTestApp()
	a.requests[0].Body = "猫🙂e\u0301\r\n猫🙂e\u0301ABcD\r\n"
	rows := scanQuery(t, a, "aBCd").results
	if len(rows) != 1 || rows[0].match() != "ABcD" || rows[0].target.start != 22 {
		t.Fatal("folding changed the original match or its byte offset")
	}
}

func TestGlobalSearchOptionsChangeMatches(t *testing.T) {
	a := globalSearchTestApp()
	a.requests = []savedRequest{{ID: "case", Name: "Error errors", Method: "GET", URL: "https://case.test/error",
		Body: "Error\nerror\nerrors\n"}}
	plain := scanQuery(t, a, "error")
	if len(plain.results) != 5 {
		t.Fatalf("case-insensitive matches = %d, want 5", len(plain.results))
	}

	a.searchAll.caseOption().Set(true)
	strict := scanQuery(t, a, "error")
	if len(strict.results) != 4 {
		t.Errorf("match case = %d, want 4", len(strict.results))
	}
	a.searchAll.caseOption().Set(false)

	a.searchAll.wordOption().Set(true)
	whole := scanQuery(t, a, "error")
	if len(whole.results) != 4 {
		t.Errorf("whole word = %d, want 4", len(whole.results))
	}
	a.searchAll.wordOption().Set(false)

	a.searchAll.regexpOption().Set(true)
	regex := scanQuery(t, a, "err(or|ors)")
	if len(regex.results) != 5 {
		t.Errorf("regexp matches = %d, want 5", len(regex.results))
	}
	if _, err := compileSearchQuery("[", &a.searchAll); err == nil {
		t.Fatal("an invalid regular expression compiled without error")
	}
	if text := searchProblemText("missing ]"); text == "" {
		t.Fatal("an invalid regular expression has no inline explanation")
	}
	a.setSearchQuery("[")
	if a.searchAll.problem == "" {
		t.Fatal("the Search view did not keep the invalid regexp error")
	}
	a.sidebarMode = sidebarSearch
	tt := newTester(t, a.view, 1000, 720)
	tt.Frame()
	if !tt.HasText(searchProblemText(a.searchAll.problem)) {
		t.Errorf("the invalid regexp error is not shown: %v", tt.Texts())
	}
}

func TestGlobalSearchOptionClicksAcrossRemount(t *testing.T) {
	a := globalSearchTestApp()
	t.Cleanup(a.stopSearch)
	a.requests[0].Body = "Err.r\nerr.r\nerr.rs\nerror"
	a.focusSearch()
	tt := newTester(t, a.view, 1100, 760)
	tt.Frame()
	if err := tt.Click(locales.SearchEverywhere()); err != nil {
		t.Fatal(err)
	}
	tt.Type("err.r")
	tt.Frame()

	// Scan with the query the view actually armed, not a fresh compilation
	// from the toggle values. A model tick here would mask missed clicks.
	check := func(want ...string) {
		t.Helper()
		s := &a.searchAll
		var got []string
		for _, row := range runSearch(t, a.searchSnapshot(s.query, s.armed.scopes)).results {
			got = append(got, row.text)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("armed %+v matched %q, want %q", s.armed, got, want)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	check("Err.r", "err.r", "err.rs")
	click(locales.FindMatchCase())
	check("err.r", "err.rs")
	click(locales.FindMatchWholeWord())
	check("err.r")
	click(locales.FindUseRegexp())
	check("err.r", "error")

	a.workbench.sidebarHidden = true
	step(tt)
	if a.searchAll.handle != nil {
		t.Fatal("Search stayed mounted")
	}
	a.focusSearch()
	step(tt)
	click(locales.FindUseRegexp())
	check("err.r")
	click(locales.FindMatchWholeWord())
	check("err.r", "err.rs")
	click(locales.FindMatchCase())
	check("Err.r", "err.r", "err.rs")
}

func TestGlobalSearchNeverShowsVaultSecrets(t *testing.T) {
	const (
		secret       = "s3cr3t-needle"
		initialValue = "initial-needle-value"
		globalValue  = "global-needle-value"
	)
	a := globalSearchTestApp()
	a.vault.secrets = vault.Secrets{{Name: "token", Value: secret}}
	a.requests[0].Name = "Build " + secret
	a.requests[0].Headers = "Authorization: Bearer " + secret
	a.envs[0].Name = "Team " + secret
	a.envs[0].Vars["token"] = initialValue
	a.envs[0].Current["api_token"] = secret
	a.globals["password"] = globalValue
	a.flows[0].url = "https://api.example.com/" + secret
	a.flows[0].reqBody = secret

	hidden := map[string]bool{secret: true, initialValue: true, globalValue: true}
	check := func(query string) []searchResult {
		results := scanQuery(t, a, query).results
		for _, r := range results {
			for _, text := range []string{r.text, r.resource, r.field, r.key, r.match()} {
				for value := range hidden {
					if strings.Contains(strings.ToLower(text), value) {
						t.Errorf("%q leaked into result %+v", value, r)
					}
				}
			}
		}
		return results
	}
	check("needle")
	// A sensitive name stays searchable; only its value is withheld.
	names := check("token")
	if len(names) == 0 || !slices.ContainsFunc(names, func(r searchResult) bool { return r.text == "token" }) {
		t.Errorf("sensitive variable name is no longer searchable: %+v", names)
	}
	for query := range hidden {
		if got := check(query); len(got) != 0 {
			t.Errorf("%d results matched a hidden value %q", len(got), query)
		}
	}
}

func TestGlobalSearchCapsResultsAndReportsIt(t *testing.T) {
	a := globalSearchTestApp()
	a.requests = nil
	a.envs = nil
	a.globals = nil
	a.flows = []flow{{id: 9, method: "GET", url: "https://cap.test/", resBody: strings.Repeat("needle line\n", 30)}}
	q, err := compileSearchQuery("needle", &a.searchAll)
	if err != nil {
		t.Fatal(err)
	}
	s := a.searchSnapshot(q, searchScopeAll)
	s.limit, s.batch = 7, 3
	got := runSearch(t, s)
	if len(got.results) != s.limit || !got.limited {
		t.Errorf("results = %d, limited = %t; want %d and true", len(got.results), got.limited, s.limit)
	}
	if got.batches < 3 {
		t.Errorf("cap still produced %d batches, want streamed pages", got.batches)
	}
}

func TestGlobalSearchDebouncesAndCancelsOldQuery(t *testing.T) {
	a := globalSearchTestApp()
	clock := a.clock.(*async.FakeClock)
	a.setSearchQuery("first")
	r := a.searchRunner()
	firstGen, firstContext := r.gen, r.ctx
	clock.Advance(globalSearchDebounce / 2)
	a.setSearchQuery("second")
	if !errors.Is(firstContext.Err(), context.Canceled) {
		t.Fatal("changing the query did not cancel the previous search")
	}
	if r.gen <= firstGen {
		t.Fatalf("generation did not advance: %d -> %d", firstGen, r.gen)
	}
	clock.Advance(globalSearchDebounce / 2)
	select {
	case <-r.starts:
		t.Fatal("an old query started after only half its debounce")
	default:
	}
	clock.Advance(globalSearchDebounce / 2)
	select {
	case <-a.changeSignal(): // the timer's completion is what posts the start
	case <-t.Context().Done():
		t.Fatal("the debounced query never started")
	}
	select {
	case gen := <-r.starts:
		if gen != r.gen {
			t.Fatalf("started generation %d, want %d", gen, r.gen)
		}
	default:
		t.Fatal("the newer generation did not start")
	}

	a.applySearchBatch(searchBatch{gen: firstGen, results: []searchResult{{text: "stale"}}})
	if len(a.searchAll.results) != 0 {
		t.Errorf("a stale batch was shown: %+v", a.searchAll.results)
	}
	a.applySearchBatch(searchBatch{gen: r.gen, done: true})
	if a.searchAll.running {
		t.Error("the done batch left the view searching")
	}
}

func TestGlobalSearchCancelDuringScan(t *testing.T) {
	a := globalSearchTestApp()
	q, _ := compileSearchQuery("findme", nil)
	s := a.searchSnapshot(q, searchScopeRequests)
	s.batch = 1
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sink := make(chan searchBatch, 64)
	scanSearch(ctx, s, 1, sink, cancel)
	if len(sink) != 1 || (<-sink).done {
		t.Fatal("expected only the batch that triggered cancellation")
	}
}

func TestGlobalSearchLateDraftBatch(t *testing.T) {
	for _, change := range []string{"other tab", "version", "buffer", "mode", "close", "reopen", "stop"} {
		t.Run(change, func(t *testing.T) {
			a := globalSearchTestApp()
			t.Cleanup(a.stopSearch)
			r := savedRequest{Method: "POST", URL: "https://example.org", Body: "late-match", Pre: "late-match"}
			a.addDocument(r, "draft:test")
			d := a.requestDocument
			d.bodyEditor = &editor.State{Buffer: editor.NewBuffer(r.Body)}
			a.setSearchQuery("late-match")
			gen := a.searchAll.armedGen()
			rows := runSearch(t, a.searchSnapshot(a.searchAll.query, searchScopeRequests)).results
			if len(rows) != 2 {
				t.Fatal("expected both draft fields")
			}
			want := 0
			switch change {
			case "other tab":
				a.addDocument(r, "draft:second")
				want = 2
			case "version":
				d.bodyEditor.Buffer.Set("edited")
				d.bodyEditor.Buffer.Set(r.Body)
				want = 1
			case "buffer":
				d.bodyEditor.Buffer = editor.NewBuffer(r.Body)
				want = 1
			case "mode":
				d.bodyMode = "None"
				want = 1
			case "close", "reopen":
				a.closeDocument(d)
				if change == "reopen" && !a.reopenClosedDocument() {
					t.Fatal("did not reopen")
				}
			case "stop":
				a.stopSearch()
			}
			a.applySearchBatch(searchBatch{gen: gen, results: rows})
			got := a.searchAll.results
			if len(got) != want || want == 1 && got[0].kind != searchFieldPreScript {
				t.Fatalf("accepted %d rows, want %d current fields", len(got), want)
			}
		})
	}
}

func TestGlobalSearchEnvironmentSnapshot(t *testing.T) {
	a := globalSearchTestApp()
	t.Cleanup(a.stopSearch)
	q, _ := compileSearchQuery("findme-value", nil)
	s := a.searchSnapshot(q, searchScopeVariables)
	a.envs[0].Vars["findme_var"] = "different"
	r := a.searchRunner()
	scanSearch(t.Context(), s, r.gen, r.batches, nil)
	batch := <-r.batches
	if len(batch.results) != 1 {
		t.Fatal("worker read a live environment map")
	}
	a.applySearchBatch(batch)
	if len(a.searchAll.results) != 0 {
		t.Fatal("accepted stale environment match")
	}
	a.envs[0].Vars["findme_var"] = "findme-value"
	a.envs[0].Credentials = map[string]bool{"findme_var": true}
	a.applySearchBatch(batch)
	if len(a.searchAll.results) != 0 {
		t.Fatal("accepted match after credential classification changed")
	}
	a.envs[0].Credentials = nil
	a.applySearchBatch(batch)
	if len(a.searchAll.results) != 1 {
		t.Fatal("dropped current environment match")
	}
}

func TestGlobalSearchCommandsAreRegistered(t *testing.T) {
	a := globalSearchTestApp()
	t.Cleanup(a.stopSearch)
	a.searchAll.input = "findme"
	a.workbench.sidebarHidden = true
	tt := newTester(t, a.view, 1100, 760)
	tt.Frame()
	for _, want := range []struct {
		id, label string
		key       shortcut
	}{
		{"search.focus", locales.SearchEverywhere(), shortcut{ui.Cmd | ui.Shift, ui.KeyF}},
		{"search.next-match", locales.NextSearchMatch(), shortcut{0, ui.KeyF4}},
		{"search.previous-match", locales.PreviousSearchMatch(), shortcut{ui.Shift, ui.KeyF4}},
	} {
		action := pick(a.actions(), want.id)
		if action.id != want.id || action.label != want.label || !action.enabled || action.shortcut != want.key {
			t.Errorf("command %s = %+v, want label %q key %v", want.id, action, want.label, want.key)
		}
	}
	pick(a.actions(), "search.focus").run()
	if a.sidebarMode != sidebarSearch || a.workbench.sidebarHidden {
		t.Fatalf("search.focus left sidebar mode %d hidden %t", a.sidebarMode, a.workbench.sidebarHidden)
	}
	step(tt)
	tt.Type("x")
	tt.Frame()
	if a.searchAll.input != "x" {
		t.Fatalf("typing after search.focus left the query %q, want the selected text replaced", a.searchAll.input)
	}
	tt.Key(ui.Alt, ui.KeyC)
	tt.Frame()
	if !a.searchAll.caseOption().Peek() {
		t.Fatal("Alt+C did not toggle the Search view's case option through the shared command")
	}
	if x := pick(a.actions(), "find.match-case"); !x.enabled {
		t.Fatal("the shared find toggle is unavailable while the Search field is focused")
	}
	for _, id := range []string{"find.match-whole-word", "find.use-regexp"} {
		before := a.searchAll.request()
		testWindows[tt].Post(pick(a.actions(), id).run)
		tt.Frame()
		after := a.searchAll.request()
		if before == after {
			t.Errorf("%s did not flip its shared option", id)
		}
	}
}

func TestGlobalSearchClickOpensResult(t *testing.T) {
	a := globalSearchTestApp()
	a.sidebarMode = sidebarSearch
	a.searchAll.input = "findme"
	a.searchAll.armed = a.searchAll.request()
	a.searchAll.results = []searchResult{
		{source: searchCollections, key: "saved:find-1", resource: "Workspace/Orders / Findme Request", field: locales.Name(),
			text: "Findme Request", start: 0, end: 6},
		{source: searchFlows, key: "1", resource: "GET https://api.example.com/findme-flow", field: locales.RequestBody(),
			kind: searchFieldFlowBody, text: "{\"findme\":1}", start: 2, end: 8, flowID: 1, side: 0},
	}
	tt := newTester(t, a.view, 1100, 760)
	tt.Frame()
	if err := tt.Click(locales.OpenSearchResult(a.searchAll.results[0].resource)); err != nil {
		t.Fatal(err)
	}
	if a.page != pageRequest || a.requestDocument == nil || a.requestDocument.savedKey != "saved:find-1" {
		t.Fatalf("request result opened page %v document %+v", a.page, a.requestDocument)
	}

	a.sidebarMode = sidebarSearch
	step(tt)
	if err := tt.Click(locales.OpenSearchResult(a.searchAll.results[1].resource)); err != nil {
		t.Fatal(err)
	}
	if a.page != pageLive || a.pickedID != 1 {
		t.Fatalf("flow result opened page %v flow %d", a.page, a.pickedID)
	}
	// The reveal is consumed once the flow's body reader exists; until then
	// it stays queued. Either way the target is this flow's request body.
	reveal := a.searchAll.reveal
	if reveal.flowID != 0 && (reveal.flowID != 1 || reveal.side != 0 || reveal.kind != searchFieldFlowBody) {
		t.Fatalf("flow reveal = %+v", reveal)
	}
	if reveal.flowID == 0 {
		count, _ := a.bodyText[0].FindMatches()
		if count == 0 {
			t.Fatal("the revealed flow body has no selected match")
		}
	}
}

func TestSearchLinePartsKeepTheMatchVisible(t *testing.T) {
	const long = "https://api.example.com/findme"
	start := strings.Index(long, "findme")
	lead, match, tail := searchLineParts(long, start, start+len("findme"))
	if match != "findme" || tail != "" {
		t.Fatalf("parts = lead %q match %q tail %q", lead, match, tail)
	}
	if !strings.HasPrefix(lead, "…") || !strings.HasSuffix(lead, "ample.com/") {
		t.Fatalf("lead = %q, want the ellipsis and the last %d runes", lead, searchMatchLead)
	}
	if got := len([]rune(lead)); got > searchMatchLead+1 {
		t.Fatalf("lead = %d runes, want at most %d plus the ellipsis", got, searchMatchLead)
	}

	const short = `{"findme":2}`
	lead, match, tail = searchLineParts(short, 2, 8)
	if lead != `{"` || match != "findme" || tail != `":2}` {
		t.Fatalf("short parts = %q %q %q", lead, match, tail)
	}
}
