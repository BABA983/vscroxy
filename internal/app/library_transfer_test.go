package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
)

func TestEncryptedLibraryBackup(t *testing.T) {
	a := libraryApp(t)
	undoFixtureRequests(a)
	data, err := a.libraryPlan().backupData()
	if err != nil {
		t.Fatal(err)
	}
	const pass = "demo phrase 你好"
	sealed, err := sealBackup(data, pass)
	if err != nil {
		t.Fatal(err)
	}
	other, err := sealBackup(data, pass)
	if err != nil || bytes.Equal(sealed, other) || bytes.Contains(sealed, []byte("api.test")) || bytes.Contains(sealed, []byte(pass)) {
		t.Fatal("backup is not private or reused the same envelope")
	}
	path := filepath.Join(t.TempDir(), "test.backup")
	if err := os.WriteFile(path, sealed, 0600); err != nil {
		t.Fatal(err)
	}
	read := func(password string) (*importPlan, error) {
		return readLocalImports(t.Context(), []string{path}, password)
	}
	if p, err := read(""); p != nil || !errors.Is(err, errBackupPassword) {
		t.Fatal("missing prompt")
	}
	if p, err := read("incorrect"); p != nil || err == nil {
		t.Fatal("accepted wrong password")
	}
	if p, err := read(pass); err != nil || len(p.Collections) != 2 || p.Environments[0].Values["token"] != "value" {
		t.Fatalf("restore: %v", err)
	}
	sealed[len(sealed)-1] ^= 1
	for _, bad := range [][]byte{sealed, sealed[:4], sealed[:len(backupHeader)+backupSaltBytes+1]} {
		if got, err := openBackup(bad, pass); err == nil || got != nil {
			t.Fatal("accepted damaged backup")
		}
	}
}

func TestImportCompareUndoRedo(t *testing.T) {
	a := undoDiskApp(t)
	undoFixtureRequests(a)
	a.globals = map[string]string{"lang": "en"}
	if err := a.saveLocalEnvs(); err != nil {
		t.Fatal(err)
	}
	p := a.libraryPlan()
	p.Collections[0].Requests[0].Body = "private-value"
	p.Environments[0].Values = map[string]string{"token": "private-value"}
	p.globals.Values = map[string]string{"lang": "fr", "extra": "private-value"}
	tree := newTransferTree(p)
	keep := a.compareImport(tree, true)
	if len(keep.added) != 4 || len(keep.skipped) != 1 || len(keep.updated) != 0 {
		t.Fatalf("keep: %+v", keep)
	}
	merge := a.compareImport(tree, false)
	if len(merge.updated) != 3 || len(merge.same) != 1 || len(merge.added) != 1 || strings.Contains(strings.Join(merge.updated, ""), "private-value") || !strings.Contains(strings.Join(merge.updated, ""), locales.Body()) {
		t.Fatalf("merge: %+v", merge)
	}
	if a.globals["lang"] != "en" || a.requests[0].Body != "" {
		t.Fatal("preview mutated the library")
	}
	path := filepath.Join(a.library.root, "Shop", "List.request.json")
	a.applyImport(tree.selection(), false)
	check := func(applied bool) {
		t.Helper()
		if (a.requests[0].Body != "") != applied || (a.globals["lang"] == "fr") != applied || (a.envs[0].Vars["token"] == "private-value") != applied {
			t.Fatal("mixed memory state")
		}
		for _, file := range []string{path, a.envsPath} {
			if bytes.Contains(undoDiskFile(t, file), []byte("private-value")) != applied {
				t.Fatal("wrong disk state")
			}
		}
	}
	check(true)
	a.undo()
	check(false)
	if a.undoHistory().CanUndo() {
		t.Fatal("more than one undo entry")
	}
	a.redo()
	check(true)
	if err := os.WriteFile(path, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	a.undo()
	if a.globals["lang"] != "fr" || string(undoDiskFile(t, path)) != "external" {
		t.Fatal("partially undid a stale import")
	}
}

func TestLibraryBackupSelectiveRestore(t *testing.T) {
	a := libraryApp(t)
	a.requests = []savedRequest{
		{ID: "first", Name: "List", Method: "GET", Collection: "Shop/Orders/Read", URL: "https://example.test/list", Post: "example()", Checks: request.Checks{Status: "201"}},
		{ID: "other", Name: "Other", Method: "GET", Collection: "Shop/Other", URL: "https://example.test/other"},
		{ID: "last", Name: "Create", Method: "POST", Collection: "Shop/Orders", URL: "https://example.test/create"},
	}
	a.folders = []request.Folder{{Path: "Shop", Variables: []request.Variable{{Name: "host", Initial: "shared", Current: "local-only"}, {Name: "local-only", Local: true}}}, {Path: "Shop/Orders", Pre: "setup()"}, {Path: "Shop/Other", Post: "other()"}}
	a.envs = []environment{{Name: "Dev", Vars: map[string]string{"region": "eu"}, Current: map[string]string{"region": "local-only"}}}
	a.globals = map[string]string{"lang": "en", "omit": "no"}
	a.globalsCurrent = map[string]string{"lang": "local-only"}
	data, err := a.libraryPlan().backupData()
	if err != nil || bytes.Contains(data, []byte("local-only")) {
		t.Fatalf("backup leaked local data or failed: %v", err)
	}
	p, err := readImport(data, "backup.json")
	if err != nil {
		t.Fatal(err)
	}
	tree := newTransferTree(p)
	tree.root.set(false)
	for _, n := range []*transferNode{tree.root.kids[0].kids[0], tree.envs[0], tree.globals["lang"]} {
		n.checked.Set(true)
		n.toggle()
	}
	if tree.root.selected.Peek() != 4 || tree.root.checked.Peek() {
		t.Fatal("partial count or parent checkbox incorrect")
	}
	b := libraryApp(t)
	b.envs = nil
	b.globals = nil
	b.applyImport(tree.selection(), true)
	if len(b.requests) != 2 || b.requests[0].ID != "first" || b.requests[1].ID != "last" || b.requests[0].Post != "example()" || b.requests[0].Checks.Status != "201" {
		t.Fatal("restore lost order, assertions or scripts")
	}
	if len(b.folders) != 2 || b.folders[1].Pre != "setup()" || b.inheritance("Shop/Orders").Values(nil)["host"] != "shared" {
		t.Fatal("wrong inherited settings")
	}
	if len(b.envs) != 1 || b.envs[0].Vars["region"] != "eu" || len(b.globals) != 1 || b.globals["lang"] != "en" {
		t.Fatal("wrong scopes restored")
	}
	if len(p.Collections[0].Requests) != 3 || len(p.globals.Values) != 2 {
		t.Fatal("selection mutated the source")
	}
}

func TestBatchShareAndImport(t *testing.T) {
	a := libraryApp(t)
	a.requests = []savedRequest{{Name: "List", Collection: "Shop", Method: "GET", URL: "https://example.test/items?token=private"}}
	a.envs = []environment{{Name: "Dev", Vars: map[string]string{"region": "private"}}}
	a.globals = map[string]string{"lang": "private"}
	files, _, err := a.libraryPlan().shareFiles()
	if err != nil || len(files) != 3 {
		t.Fatalf("share: %v", err)
	}
	job := exportReview{archive: files, options: safeExportOptions()}
	data, err := job.marshal()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	archive := write("share.zip", data)
	paths := []string{archive, write("extra.http", []byte("GET https://example.test/extra"))}
	p, err := readLocalImports(t.Context(), paths, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Collections) != 2 || p.Collections[1].Name != "extra" || len(p.Environments) != 1 || p.globals == nil {
		t.Fatal("missing batch members")
	}
	if bytes.Contains([]byte(p.Collections[0].Requests[0].URL), []byte("private")) || p.Environments[0].Values["region"] != exportReplacement || p.globals.Values["lang"] != exportReplacement {
		t.Fatal("redaction not applied to every file")
	}
	for _, bad := range []string{write("unknown.json", []byte(`{"bad":true}`)), archive, write("future.json", []byte(`{"format":"vscroxy-library","version":999}`))} {
		if plan, err := readLocalImports(t.Context(), []string{archive, bad}, ""); err == nil || plan != nil {
			t.Fatal("accepted a partial, duplicate or unsupported batch")
		}
	}
}

func TestImportTreeSelectOnlyOneRequest(t *testing.T) {
	a := libraryApp(t)
	a.openImportSource(importCollectionText)
	tt := newTester(t, a.view, 1100, 800)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click(locales.PasteCollection())
	tt.SetClipboard("GET https://example.test/skip\n###\nPOST https://example.test/keep")
	tt.Key(ui.Cmd, ui.KeyV)
	click(locales.Preview())
	tt.Frame()
	click(locales.ClearSelection())
	tt.Frame()
	click("POST https://example.test/keep")
	tt.Frame()
	click(locales.ImportAction())
	if len(a.requests) != 1 || a.requests[0].Method != "POST" || a.requests[0].URL != "https://example.test/keep" {
		t.Fatal("wrong request selection imported")
	}
}
