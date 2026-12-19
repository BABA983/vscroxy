package app

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestFieldHeaderActions(t *testing.T) {
	for _, label := range []string{locales.FilterFieldValue(), locales.ExcludeFieldValue(), locales.FieldNewView(), locales.FieldColumn()} {
		t.Run(label, func(t *testing.T) {
			a := workspaceApp()
			a.flows[0].reqHeader = http.Header{"X-Region": {"east"}}
			a.flows[1].respHeader = http.Header{"X-Region": {"west"}}
			a.flows[1].respHeader.Add("X-Region", "east")
			a.flows[1].reqHeader = http.Header{"X-Region": {"northeast", "EAST"}}
			tt := newTester(t, a.view, 1280, 800)
			tt.Frame()
			if err := tt.RightClick("east"); err != nil {
				t.Fatal(err)
			}
			if err := chooseMenu(tt, label); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if label == locales.FieldColumn() {
				if !slices.Equal(a.customColumns, []customColumn{{Source: sourceRequestHeader, Name: "X-Region"}}) {
					t.Fatal(a.customColumns)
				}
				if err := tt.RightClick("X-Region"); err != nil {
					t.Fatal(err)
				}
				if tt.HasText(label) {
					t.Fatal("duplicate column offered")
				}
				return
			}
			want := 1
			if label == locales.ExcludeFieldValue() {
				want = 2
			}
			if !slices.Equal(visibleIDs(a), []int{want}) {
				t.Fatal(visibleIDs(a))
			}
			if label == locales.FieldNewView() && (len(a.views.views) != 2 || a.views.views[0].triage.Field.Name != "") {
				t.Fatal("changed original view")
			}
		})
	}
}

func openFieldAt(t *testing.T, tt *ui.Tester, st *editor.State, part string) {
	t.Helper()
	tt.Frame()
	box, ok := tt.Find(st.Label)
	if !ok {
		t.Fatalf("missing %s", st.Label)
	}
	pos := strings.Index(st.Buffer.String(), part)
	if pos < 0 {
		t.Fatal("missing field")
	}
	st.Select(pos+1, pos+1)
	tt.Frame()
	line := st.CursorPos().Line
	y := box.Y + float32(st.LineTop(line)+st.LineTop(line+1))/2 - float32(st.ScrollY())
	tt.RightClickAt(ui.Point{X: box.X + 115, Y: y})
	tt.Frame()
	tt.Frame()
	if !tt.HasText(locales.CopyJsonPath()) {
		t.Fatal("JSON menu not opened")
	}
}

func TestFieldResponseActions(t *testing.T) {
	a := workspaceApp()
	a.requests[0].ID = "projects"
	a.envsPath = filepath.Join(t.TempDir(), "env.json")
	a.activeEnv = "Local"
	a.envs = []environment{{Name: "Local", Vars: map[string]string{"region": "old"}}}
	tt := newTester(t, a.view, 1400, 900)
	openEditorResponse(t, tt, a)
	d := a.requestDocument
	d.response = &capture.Flow{Status: 200, ResponseHeader: http.Header{"Content-Type": {"application/json"}}, ResponseBody: `{"items/~":[{"region":"east-coast"}],"ok":true}`}
	d.responseEditor = nil
	d.checks.JSON = "/ok = true"
	d.responseShown()
	step(tt)
	for _, label := range []string{locales.FieldReference(), locales.FieldVariable(), locales.FieldCheck()} {
		openFieldAt(t, tt, d.responseEditor, "region")
		if err := chooseMenu(tt, label); err != nil {
			t.Fatalf("%v: %v", err, tt.Texts())
		}
		tt.Frame()
		switch label {
		case locales.FieldReference():
			refs := request.ResponseRefs(tt.Clipboard())
			if len(refs) != 1 || refs[0].Name != "List projects" || refs[0].Pointer != "/items~1~0/0/region" || strings.Contains(tt.Clipboard(), "east-coast") {
				t.Fatal("reference did not point at the saved source")
			}
		case locales.FieldVariable():
			if !a.varsOpen || len(a.envs[0].Current) != 0 {
				t.Fatal("saved without confirmation")
			}
			if err := tt.Click(locales.Save()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			saved, err := loadEnvs(a.file(a.envsPath))
			if err != nil || len(saved.Envs) != 1 {
				t.Fatal(err)
			}
			env := saved.Envs[0]
			if env.Current["region_2"] != "east-coast" || len(env.Vars) != 1 || env.Vars["region"] != "old" {
				t.Fatal("wrong scope or overwrote existing value")
			}
		case locales.FieldCheck():
			if d.composeTab != composeTabChecks || d.checks.JSON != "/ok = true\n/items~1~0/0/region = \"east-coast\"" {
				t.Fatal(d.checks.JSON)
			}
			good := d.checks.Evaluate(*d.response)
			bad := d.checks.Evaluate(capture.Flow{ResponseBody: `{"items/~":[{"region":"west"}],"ok":true}`})
			if len(good) != 2 || !good[0].Pass || !good[1].Pass || bad[1].Pass {
				t.Fatal("wrong assertion result")
			}
		}
	}
}

func TestFieldBodyFilters(t *testing.T) {
	for _, label := range []string{locales.FilterFieldValue(), locales.ExcludeFieldValue(), locales.FieldNewView(), locales.FieldCheck()} {
		t.Run(label, func(t *testing.T) {
			a := workspaceApp()
			a.flows[0].resBody = `{"total":9007199254740993}`
			a.flows[1].resBody = `{"total":9007199254740992}`
			tt := newTester(t, a.view, 1400, 900)
			tt.Frame()
			openFieldAt(t, tt, a.bodyText[0], "total")
			if tt.HasText(locales.FieldReference()) {
				t.Fatal("no stable source")
			}
			if err := chooseMenu(tt, label); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if label == locales.FieldCheck() {
				if a.requestDocument == nil || a.requestDocument.checks.JSON != "/total = 9007199254740993" {
					t.Fatal("lost integer precision or wrong draft")
				}
				return
			}
			settle(t, a, &a.views)
			want := 1
			if label == locales.ExcludeFieldValue() {
				want = 2
			}
			if !slices.Equal(visibleIDs(a), []int{want}) {
				t.Fatal(visibleIDs(a))
			}
			if label == locales.FieldNewView() && (len(a.views.views) != 2 || a.views.views[0].triage.Field.Name != "") {
				t.Fatal("changed original view")
			}
		})
	}
}

func TestFieldBodyExact(t *testing.T) {
	for _, label := range []string{locales.FilterFieldValue(), locales.ExcludeFieldValue()} {
		t.Run(label, func(t *testing.T) {
			a := workspaceApp()
			const body = `{"user":{"id":42}}`
			a.flows[0].resBody = body
			a.flows[1].resBody = `{"price":420}`
			a.flows = append(a.flows,
				flow{id: 3, reqBody: body, resBody: `{"user":{"id":43}}`},
				flow{id: 4, resBody: `{"user":{"id":"42"}}`},
				flow{id: 5, resBody: `{"price":42}`},
				flow{id: 6}, flow{id: 7, resBody: `{}`, resSize: 90}, flow{id: 8, resBody: `{"id":`},
				flow{id: 9, resError: "truncated", resBody: `{}`}, flow{id: 10, resFile: filepath.Join(t.TempDir(), "missing")},
				flow{id: 11, resBody: `{"user":{"id":42.0}}`, reqError: "unavailable"})
			a.applyFilter()
			tt := newTester(t, a.view, 1400, 900)
			tt.Frame()
			openFieldAt(t, tt, a.bodyText[0], `"id"`)
			if err := chooseMenu(tt, label); err != nil {
				t.Fatal(err)
			}
			settle(t, a, &a.views)
			want := []int{1, 11}
			if label == locales.ExcludeFieldValue() {
				want = []int{2, 3, 4, 5}
			}
			if got := visibleIDs(a); !slices.Equal(got, want) {
				t.Fatalf("rows %v, want %v", got, want)
			}
			t.Logf("response /user/id = 42, exclude=%t: rows %v", label == locales.ExcludeFieldValue(), visibleIDs(a))
		})
	}
}

func TestFieldBodyCacheAndSavedFilter(t *testing.T) {
	a := workspaceApp()
	v := &a.views
	v.init(a, filepath.Join(t.TempDir(), "views.json"))
	const body = `{"id":42}`
	file := filepath.Join(t.TempDir(), "response")
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	a.flows[0].resFile, a.flows[0].resSize, a.flows[0].resBody = file, len(body), `{"id":`
	a.flows[0].reqBody = `{"id":1}`
	a.flows[1].reqBody, a.flows[1].resBody = body, `{"id":2,"note":"! needle"}`
	view := v.activeView()
	check := func(want ...int) {
		t.Helper()
		v.bind(a)
		v.applyFilter(a)
		settle(t, a, v)
		if got := visibleIDs(a); !slices.Equal(got, want) {
			t.Fatalf("rows %v want %v", got, want)
		}
	}
	view.triage.Field = fieldMatch{Source: sourceResponseJSON, Name: "/id", Value: "42"}
	check(1)
	view.triage.Field.Source = sourceRequestJSON
	check(2)
	view.triage.Field.Exclude = true
	check(1)
	view.body = "! needle"
	check()
	view.any = true
	check(1, 2)
	// The search bar scopes both alternatives, including a spilled JSON hit.
	view.query = "response.json.id = 42.0"
	check(1)
	view.query = "response.body:needle"
	check(2)
	view.query = ""
	check(1, 2)
	saved := view.saved("ID")
	if err := writeCaptureFilters(a.file(v.path), []savedCaptureFilter{saved}); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadCaptureFilters(a.file(v.path))
	if err != nil || !slices.Equal(loaded, []savedCaptureFilter{saved}) {
		t.Fatalf("saved field did not round-trip: %v, %v", loaded, err)
	}
	view.triage.Field = fieldMatch{}
	check(2)
}

func TestFieldTree(t *testing.T) {
	a := workspaceApp()
	a.flows[0].resBody = `{"a/b~":true,"items":[],"token":"private"}`
	tt := newTester(t, a.view, 1400, 900)
	tt.Frame()
	if err := tt.Click(locales.JsonTreeView()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	for _, key := range []string{"items", "token"} {
		if err := tt.RightClick(key); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
		if tt.HasText(locales.FieldCheck()) || tt.HasText(locales.FilterFieldValue()) {
			t.Fatalf("unsafe action for %s", key)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	}
	if err := tt.RightClick("a/b~"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, locales.FieldColumn()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(a.customColumns, []customColumn{{Source: sourceResponseJSON, Name: "/a~1b~0"}}) {
		t.Fatal(a.customColumns)
	}
}

func TestFieldEditorRequest(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1400, 900)
	tt.Frame()
	a.openCompose()
	d := a.requestDocument
	d.composeTab = composeTabBody
	d.bodyTextField().replace(`{"region":"east-coast"}`)
	step(tt)
	tt.Frame()
	openFieldAt(t, tt, d.bodyEditor, "region")
	if tt.HasText(locales.FieldCheck()) || tt.HasText(locales.FieldVariable()) || tt.HasText(locales.FieldReference()) {
		t.Fatal("response actions in request editor")
	}
	if err := chooseMenu(tt, locales.FieldColumn()); err != nil {
		t.Fatal(err)
	}
	if a.page != pageLive || !slices.Equal(a.customColumns, []customColumn{{Source: sourceRequestJSON, Name: "/region"}}) {
		t.Fatal(a.customColumns)
	}
}

func TestFieldInsight(t *testing.T) {
	a := workspaceApp()
	tt := newTester(t, a.view, 1280, 800)
	openEditorResponse(t, tt, a)
	d := a.requestDocument
	d.response.ResponseHeader.Set("Content-Encoding", "gzip")
	if err := tt.Click("Response pane: Headers"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.RightClick("Content-Encoding"); err != nil {
		t.Fatal(err)
	}
	if err := chooseMenu(tt, locales.ProtocolInsights()+" · "+locales.TransferTitle()); err != nil {
		t.Fatal(err)
	}
	if d.responseTab != resViewInsights || d.headerJump.field != "Content-Encoding" || d.headerJump.topic != locales.TransferTitle() {
		t.Fatal("wrong insight")
	}
}

func TestFieldSensitive(t *testing.T) {
	for _, body := range []string{`{"accessToken":{"id":"`, `{"session":{"id":"`, `{"id":"Bearer `, `{"id":"Basic `, `{"id":"{{`} {
		a, tt, _ := breadcrumbScene(t, body+strings.Repeat("x", 100)+`"`+strings.Repeat("}", strings.Count(body, `":{`)+1))
		openBodyMenuAtCaret(t, a, tt, 0)
		if !tt.HasText(locales.CopyJsonPath()) || tt.HasText(locales.FilterFieldValue()) || tt.HasText(locales.FieldColumn()) || tt.HasText(locales.FieldCheck()) || tt.HasText(locales.FieldVariable()) {
			t.Fatal("unsafe field menu")
		}
	}
}

func TestFieldResponseContext(t *testing.T) {
	for _, tc := range []struct {
		body            string
		check, variable bool
	}{
		{`{"total":42}`, true, true},
		{`{"total":null}`, true, false},
		{`{"total":"east-coast"}`, false, false},
	} {
		a := workspaceApp()
		a.requests[0].ID = "projects"
		a.requests = append(a.requests, savedRequest{ID: "other", Name: "Other", ReferenceNames: []string{"List projects"}})
		a.activeEnv = "Local"
		a.envs = []environment{{Name: "Local", Vars: map[string]string{"apiKey": "east-coast"}}}
		a.flows[0].resBody = tc.body
		tt := newTester(t, a.view, 1400, 900)
		tt.Frame()
		openFieldAt(t, tt, a.bodyText[0], "total")
		if tt.HasText(locales.FieldReference()) || tt.HasText(locales.FieldCheck()) != tc.check || tt.HasText(locales.FieldVariable()) != tc.variable || tt.HasText(locales.FilterFieldValue()) != tc.check {
			t.Fatalf("wrong actions for %s", tc.body)
		}
	}
}
