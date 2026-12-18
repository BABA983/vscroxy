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
	paths, err := filepath.Glob("../app/*.go")
	if err != nil {
		t.Fatal(err)
	}
	files := token.NewFileSet()
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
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
					t.Errorf("%s: %s should subscribe to its own inputs", files.Position(n.Pos()), name)
				case *ast.CallExpr:
					if name == "captureCell" || name == "subscribeProblems" || name == "exampleEditorBody" {
						switch astName(n.Fun) {
						case "derive", "bindField", "observeField", "observeValue", "invalidate", "projection", "onModelChange", "collectionValues":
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
