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
			rowModel := filepath.Base(path) == "capture_annotations.go" || filepath.Base(path) == "capture_rows.go"
			local := rowModel
			switch name {
			case "captureCell", "captureMarkButtons", "subscribeProblems", "syncProblems", "syncDocumentProblems", "exampleEditorBody",
				"collectionTreeState", "collectionFoldKey", "settleRequestEdit", "inheritance", "generatedHeaders", "isWebSocket",
				"setURL", "setMethod", "observeURL", "observeMethod", "acceptSaved", "requestVariablesPanel",
				"setAuthType", "syncQueryRows", "commitQueryRows", "setFormFields", "commitFormFields",
				"syncRequestMenu", "menuInputs", "publishCompletion", "syncFieldCompletion", "progressWake",
				"loadHeaders", "commitHeaderRows", "commitHeaderBlock", "requestCommands", "sendSplitButton", "documentActions",
				"observeSend", "publishSend", "bodyFindBar", "bottomPanelView", "toggleConsole", "openProblems",
				"togglePanelSize", "panelSpace", "panelLeft", "panelRight", "panelHeight":
				local = true
			}
			localWriter := local || name == "attachVariables" || filepath.Base(path) == "request_text.go"
			for node := range ast.Preorder(fn) {
				switch n := node.(type) {
				case *ast.RangeStmt, *ast.ForStmt:
					if filepath.Base(path) == "runner.go" {
						for child := range ast.Preorder(n) {
							if call, ok := child.(*ast.CallExpr); ok && (astName(call.Fun) == "sendContext" || astName(call.Fun) == "runResolver") {
								t.Errorf("%s: share one request library snapshot across runner steps", files.Position(call.Pos()))
							}
						}
					}
				case *ast.AssignStmt:
					for _, lhs := range n.Lhs {
						field, ok := lhs.(*ast.SelectorExpr)
						if !ok {
							continue
						}
						if field.Sel.Name == "composeURL" && name != "setURL" || field.Sel.Name == "composeMethod" && name != "setMethod" {
							t.Errorf("%s: change the request target through setURL or setMethod", files.Position(lhs.Pos()))
						}
						if field.Sel.Name == "composeHeaders" && name != "loadHeaders" && name != "commitHeaderRows" {
							t.Errorf("%s: update both header representations through the request document", files.Position(lhs.Pos()))
						}
						switch field.Sel.Name {
						case "composeBody", "composePre", "composePost":
							t.Errorf("%s: replace request text through its editor model", files.Position(lhs.Pos()))
						case "formFields":
							if name != "setFormFields" && name != "detachedCopy" {
								t.Errorf("%s: replace form rows through setFormFields", files.Position(lhs.Pos()))
							}
						}
						if index, ok := field.X.(*ast.IndexExpr); ok && astName(index.X) == "flows" {
							switch field.Sel.Name {
							case "pinned", "strike", "color", "note":
								t.Errorf("%s: route annotation writes through editAnnotations", files.Position(lhs.Pos()))
							}
						}
					}
				case *ast.SelectorExpr:
					if n.Sel.Name != "revision" || astName(n.X) != "updates" && astName(n.X) != "currentUpdates" {
						continue
					}
					t.Errorf("%s: %s should subscribe to its own inputs", files.Position(n.Pos()), name)
				case *ast.CallExpr:
					call := astName(n.Fun)
					if localWriter {
						switch call {
						case "nativeMenuActions", "matchingActions", "commandSnapshot", "publish", "settleWorkspace":
							t.Errorf("%s: %s must not dispatch workspace or menu work via %s", files.Position(n.Pos()), name, call)
						case "refreshNativeMenu":
							if name != "syncRequestMenu" {
								t.Errorf("%s: let syncRequestMenu handle focus changes", files.Position(n.Pos()))
							}
						}
					}
					if call == "runResolver" && name != "sendContext" && name != "runnerSteps" && name != "loadRunnerSteps" && name != "controlRunSteps" {
						t.Errorf("%s: only execution entry points may snapshot the request library", files.Position(n.Pos()))
					}
					// Example edits still commit plain document fields for the tab strip.
					if localWriter && name != "exampleEditorBody" && call == "changed" {
						t.Errorf("%s: publish the affected resource directly", files.Position(n.Pos()))
					}
					if local {
						switch call {
						case "derive", "bindField", "observeField", "observeValue", "invalidate", "projection", "onModelChange", "collectionValues", "applyFilter":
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
