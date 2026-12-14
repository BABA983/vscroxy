package app

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestSavedQueriesRoundTrip(t *testing.T) {
	a := workspaceApp()
	a.queriesPath = filepath.Join(t.TempDir(), "queries.json")
	if !a.saveQuery("Cheap items", "JSONPath", "$[?(@.price < 10)]") ||
		!a.saveQuery("Names", "jq", ".items[].name") {
		t.Fatal(a.queriesProblem)
	}
	if len(a.queries) != 2 || a.queries[0].Name != "Cheap items" || a.queries[1].Name != "Names" {
		t.Fatalf("queries: %+v", a.queries)
	}
	a.queries = nil
	a.loadQueries()
	if len(a.queries) != 2 || a.queries[1].Expression != ".items[].name" {
		t.Fatalf("reloaded: %+v", a.queries)
	}
	if !a.deleteQuery("Cheap items") || len(a.queries) != 1 || a.queries[0].Name != "Names" {
		t.Fatalf("after delete: %+v %s", a.queries, a.queriesProblem)
	}
	if a.saveQuery("Names", "JSONPath", "$") == false {
		t.Fatal("replacing a query failed")
	}
	if a.queries[0].Dialect != "JSONPath" || len(a.queries) != 1 {
		t.Fatalf("replacement: %+v", a.queries)
	}
	for _, bad := range []savedQuery{
		{Name: "", Dialect: "jq", Expression: "."},
		{Name: " x", Dialect: "jq", Expression: "."},
		{Name: "x", Dialect: "graphql", Expression: "."},
		{Name: "x", Dialect: "jq", Expression: ""},
	} {
		if err := validateSavedQueries([]savedQuery{bad}); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestJSONTreeShowsInlineQueryPanel(t *testing.T) {
	a := workspaceApp()
	a.flows = []flow{{id: 1, method: "GET", url: "http://example.test/", status: 200,
		resBody: `{"items":[{"price":5}]}`, respHeader: http.Header{"Content-Type": {"application/json"}}}}
	a.applyFilter()
	a.bodyFormatByType = map[string]string{"application/json": "JSON"}
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "en-US")
	tt.Frame()
	if tt.HasText("Run query") {
		t.Fatal("query panel took room from the tree before being opened")
	}
	if err := tt.Click(locales.InlineJSONQuery()); err != nil {
		t.Fatal(err)
	}
	step(tt)
	for _, want := range []string{"Run query", "Query name", "Saved query"} {
		if !tt.HasText(want) {
			t.Fatalf("inline query panel misses %q", want)
		}
	}
	if err := tt.Click(locales.RunQuery()); err != nil {
		t.Fatal(err)
	}
	waitInspection(t, tt, func() bool { return a.treeQuery[0].job.answers == nil })
	if !tt.HasText(locales.InspectionResult()) {
		t.Fatal("the default JSONPath query did not return the document")
	}
	tt.Resize(960, 740)
	step(tt)
	if !tt.HasText(locales.InspectionResult()) || tt.HasText(locales.SearchBody()) {
		t.Fatal("narrowing the pane should keep the result and give it the tree's space")
	}
}

func TestCapturedJSONTreeFilterShowsPathsAndPreservesExpansion(t *testing.T) {
	a := workspaceApp()
	a.workbench.layout = "bottom"
	a.tablePercent = 25
	a.flows[0].resBody = `{"items":[{"name":"North"},{"name":"South"}]}`
	tt := newTester(t, a.view, 1440, 900)
	step(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		step(tt)
	}
	click(locales.JsonTreeView())
	click(locales.ExpandJSONTree())
	if !tt.HasText(`"North"`) || !tt.HasText(`"South"`) {
		t.Fatal("expand all missed nested records")
	}
	click(locales.CollapseAll())
	click(locales.SearchBody())
	tt.Type("NAME")
	step(tt)
	if !tt.HasText("/items/0/name") || !tt.HasText("/items/1/name") {
		t.Fatal("matches with the same key need their array paths")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	step(tt)
	if tt.HasText(`"North"`) || tt.HasText("items") {
		t.Fatal("clearing the search lost the previous collapsed state")
	}
	click(locales.Pretty())
	if !tt.HasText(locales.JsonTreeView()) || a.bodyMode[0] != bodyModePretty {
		t.Fatal("could not return to formatted text")
	}
}
