package arch_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// themeReaders are the functions that may hold a *ui.Theme, and why each one
// follows a change of appearance all the same.
var themeReaders = map[string]string{
	"app":                    "measures in the theme's font, which both appearances share",
	"app.followAppearance":   "installs the window's theme",
	"app.windowContent":      "watches the appearance for the model",
	"app.trafficTableAt":     "derives the table's theme inside ui.Themed, which tracks it",
	"app.trafficList":        "derives the list's theme inside ui.Themed, which tracks it",
	"app.outlineSection":     "derives the list's theme inside ui.Themed, which tracks it",
	"app.markdownOptions":    "Markdown takes a concrete look; the tracked read makes the view again",
	"uikit.Theme":            "makes the theme",
	"uikit.Colors":           "gives a theme's own colors to what paints",
	"uikit.ListTheme":        "derives a theme",
	"uikit.MarkdownTheme":    "derives a theme",
	"uikit.DiffView":         "derives the diff's theme inside ui.Themed, which tracks it",
	"uikit.cardWait":         "reads a delay, which no appearance changes",
	"uikit.ProgressBar":      "reads the painter's theme as it paints",
	"uikit.Switch":           "reads the painter's theme as it paints",
	"uikit.InkCat":           "reads the painter's theme as it paints",
	"uikit.Iridescence":      "reads the painter's theme as it paints",
	"gallery.View":           "installs the window's theme",
	"gallery.listPlate":      "derives the list's theme inside ui.Themed, which tracks it",
	"gallery.palettePlate":   "shows both appearances side by side",
	"gallery.elevationPlate": "shows both appearances side by side",
}

// TestViewsNameNoTheme keeps the window's theme out of view code. A color read
// from it is that of the appearance the view was built in, and stays when the
// appearance changes; a view that is handed a theme invites the next such read.
// Views name roles instead, uikit.P and style.Palette, which resolve as they
// paint, and sizes that are plain constants.
func TestViewsNameNoTheme(t *testing.T) {
	used := map[string]bool{}
	for _, pkg := range []string{"app", "uikit", "gallery"} {
		paths, err := filepath.Glob("../" + pkg + "/*.go")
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
				name := pkg
				if fn, ok := decl.(*ast.FuncDecl); ok {
					name += "." + fn.Name.Name
				}
				for node := range ast.Preorder(decl) {
					if !readsTheme(node) {
						continue
					}
					if _, ok := themeReaders[name]; !ok {
						t.Errorf("%s: %s holds the window's theme; name a role of uikit.P or style.Palette, which follows a change of appearance",
							files.Position(node.Pos()), name)
					}
					used[name] = true
				}
			}
		}
	}
	for name := range themeReaders {
		if !used[name] {
			t.Errorf("remove the stale exception %s", name)
		}
	}
}

// readsTheme reports whether node is the type *ui.Theme, one appearance's own
// palette or theme, a call of a window's or a painter's Theme method, or that
// method passed on, as to ui.Untrack.
func readsTheme(node ast.Node) bool {
	method := func(e ast.Expr) bool {
		sel, ok := e.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Theme" {
			return false
		}
		switch astName(sel.X) {
		case "uikit", "editor", "markdown", "locales":
			return false // A package's own function, not a window's.
		}
		return true
	}
	switch n := node.(type) {
	case *ast.SelectorExpr:
		switch n.Sel.Name {
		case "Light", "Dark", "Theme", "Colors":
			return astName(n.X) == "uikit"
		}
	case *ast.StarExpr:
		sel, ok := n.X.(*ast.SelectorExpr)
		return ok && sel.Sel.Name == "Theme" && astName(sel.X) == "ui"
	case *ast.CallExpr:
		if len(n.Args) == 0 {
			return method(n.Fun)
		}
		if slices.ContainsFunc(n.Args, method) {
			return true
		}
	}
	return false
}
