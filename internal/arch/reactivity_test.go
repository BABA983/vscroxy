package arch_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// Keep broad subscriptions at the remaining plain-field boundaries. In
// particular, one direct read in a cell fans out across the entire viewport.
func TestWorkspaceSubscriptions(t *testing.T) {
	remaining := map[string]int{
		"windowContent": 1, "trafficTableAt": 1,
		"inspectProgress": 1, "jsonQueryModal": 1,
		"setupGuide": 1, "guideBanner": 1, "diagnosticsView": 1,
		"rulesPage": 3, "settingsSearchResults": 1, "diffWorkspaceView": 1,
	}
	paths, err := filepath.Glob("../app/*.go")
	if err != nil {
		t.Fatal(err)
	}
	files := token.NewFileSet()
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") || filepath.Base(path) == "model_clock.go" {
			continue
		}
		file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			name := fn.Name.Name
			for node := range ast.Preorder(fn) {
				switch n := node.(type) {
				case *ast.SelectorExpr:
					if n.Sel.Name != "revision" || astName(n.X) != "updates" && astName(n.X) != "currentUpdates" {
						continue
					}
					remaining[name]--
					if remaining[name] < 0 {
						t.Errorf("%s: %s should subscribe to its own inputs", files.Position(n.Pos()), name)
					}
				case *ast.CallExpr:
					if name == "captureCell" || name == "subscribeProblems" || name == "exampleEditorBody" {
						switch astName(n.Fun) {
						case "see", "seeing", "bound", "invalidate":
							t.Errorf("%s: keep %s independent of workspace refresh", files.Position(n.Pos()), name)
						}
					}
				}
			}
		}
	}
}

func astName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	case *ast.CallExpr:
		return astName(e.Fun)
	}
	return ""
}
