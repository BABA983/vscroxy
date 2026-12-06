package store

import (
	"encoding/json/v2"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// These tests hold the compatibility procedure for persisted formats. When one
// fails, it says what to add; formats.go's comment has the reasoning.

// TestSharedVersionStaysOne fails when store.Version moves. Every format at
// the default version uses that constant, so raising it would silently move
// all of them at once. A changed format gets its own Current in formats.go.
func TestSharedVersionStaysOne(t *testing.T) {
	if Version != 1 {
		t.Fatalf("store.Version = %d; leave it at 1 and give the changed format its own Current: N+1 in formats.go", Version)
	}
}

// TestStepsMatchCurrent checks that a format at version N has exactly N-1
// steps, one for each version it leaves behind.
func TestStepsMatchCurrent(t *testing.T) {
	check := func(name string, current int, steps []Step) {
		want := max(current, Version) - 1
		if len(steps) != want {
			t.Errorf("%s: Current %d has %d Steps, want %d (one pure Step per older version)", name, max(current, Version), len(steps), want)
		}
	}
	for name, tc := range testFormats(t) {
		f := tc.format.(*Format)
		check(name, f.Current, f.Steps)
	}
	check(Lists.Name, Lists.Current, Lists.Steps)
}

// TestEveryFormatHasTestData checks that each format declared in formats.go
// has an entry, and so a fixture, in testFormats.
func TestEveryFormatHasTestData(t *testing.T) {
	declared := formatVars(t)
	listed := map[string]bool{}
	for _, ident := range testFormatIdents(t) {
		listed[ident] = true
	}
	for _, name := range declared {
		if name == "Lists" {
			continue // a line format; TestListFormatWritesAndChecksItsHeader covers it
		}
		if !listed[name] {
			t.Errorf("store.%s has no entry in testFormats; add its version 1 file to testdata/ and list it there", name)
		}
	}
}

// expectation names a fixture's migrated form: settings.v2.json would be what
// settings.json reads as at version 2.
var expectation = regexp.MustCompile(`^(.+)\.v(\d+)\.json$`)

// TestMigrationFixtures checks every format that has moved past version 1:
// its old-version fixture is kept, a <fixture>.v<Current>.json expectation
// exists, and reading the old file (and every intermediate expectation)
// produces exactly that expectation.
func TestMigrationFixtures(t *testing.T) {
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range testFormats(t) {
		f := tc.format.(*Format)
		current := max(f.Current, Version)
		if current == 1 {
			continue
		}
		t.Run(name, func(t *testing.T) {
			old := read(t, tc.file)
			if v := rawVersion(t, old); v >= current {
				t.Fatalf("testdata/%s is version %d; keep the old-version file there (move the new one to a .v%d.json name)", tc.file, v, current)
			}
			stem := strings.TrimSuffix(tc.file, ".json")
			final := fmt.Sprintf("%s.v%d.json", stem, current)
			if _, err := os.Stat(filepath.Join("testdata", final)); err != nil {
				t.Fatalf("store.%s is at version %d but testdata/%s is missing: add what testdata/%s must read as", f.Name, current, final, tc.file)
			}
			want := decode(t, read(t, final))
			inputs := []string{tc.file}
			for _, e := range entries {
				m := expectation.FindStringSubmatch(e.Name())
				if m != nil && m[1] == stem && e.Name() != final {
					inputs = append(inputs, e.Name())
				}
			}
			for _, in := range inputs {
				got, err := f.Read(read(t, in))
				if err != nil {
					t.Fatalf("reading testdata/%s: %v", in, err)
				}
				if have := decode(t, got); !reflect.DeepEqual(have, want) {
					t.Errorf("testdata/%s reads as\n%s\nwant testdata/%s\n%s", in, got, final, read(t, final))
				}
			}
		})
	}
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decode(t *testing.T, data []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	return v
}

// rawVersion is a fixture's version as written: 1 when it has none.
func rawVersion(t *testing.T, data []byte) int {
	t.Helper()
	if doc, ok := decode(t, data).(map[string]any); ok {
		if v, ok := doc["version"].(float64); ok {
			return int(v)
		}
	}
	return 1
}

// formatVars lists the package-level variables formats.go declares as
// &Format{...} or &ListFormat{...}.
func formatVars(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "formats.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, value := range spec.Values {
			if u, ok := value.(*ast.UnaryExpr); ok {
				if lit, ok := u.X.(*ast.CompositeLit); ok {
					if id, ok := lit.Type.(*ast.Ident); ok && (id.Name == "Format" || id.Name == "ListFormat") {
						names = append(names, spec.Names[i].Name)
					}
				}
			}
		}
		return true
	})
	if len(names) == 0 {
		t.Fatal("found no formats in formats.go")
	}
	return names
}

// testFormatIdents lists the format identifiers testFormats names.
func testFormatIdents(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "version_test.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var idents []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "testFormats" {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			kv, ok := n.(*ast.KeyValueExpr)
			if !ok {
				return true
			}
			if _, ok := kv.Key.(*ast.BasicLit); !ok {
				return true
			}
			if lit, ok := kv.Value.(*ast.CompositeLit); ok && len(lit.Elts) > 0 {
				if id, ok := lit.Elts[0].(*ast.Ident); ok {
					idents = append(idents, id.Name)
				}
			}
			return false
		})
	}
	if len(idents) == 0 {
		t.Fatal("found no entries in testFormats")
	}
	return idents
}
