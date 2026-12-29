package app

// The catalogs and the screens stay in step: every message has a translation,
// and every string a screen shows is either a catalog message or listed in
// locales/untranslated.txt as data that must not be translated.

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui/editor"
)

func TestCatalogsMatch(t *testing.T) {
	en := readCatalog(t, filepath.Join("..", "..", "locales", "en.json"))
	zh := readCatalog(t, filepath.Join("..", "..", "locales", "zh-Hans.json"))
	for key := range en {
		if _, ok := zh[key]; !ok {
			t.Errorf("zh-Hans is missing %q", key)
		}
	}
	for key := range zh {
		if _, ok := en[key]; !ok {
			t.Errorf("zh-Hans has %q, which en does not", key)
		}
	}
	// A Chinese message that is the English on purpose: product, protocol and
	// file-format names, acronyms, data examples, and patterns that are only
	// symbols around values. Each entry must stay identical; a translated
	// message must come off this list.
	sameInChinese := map[string]bool{
		"broker":             true,
		"rewritePlaceholder": true, // A valid condition in either locale.
		"addedUpdated":       true, "android": true, "authBasic": true, "authNtlm": true, "base64": true, "bearer": true, "contentTypeApplicationJson": true,
		"diagCaFingerprint": true, "cookieUrl": true, "cookieHttpOnlyColumn": true, "cookieSecureColumn": true, "cookieSameSite": true,
		"eventLineKind": true, "eventLineNameSize": true, "eventLineSize": true, "grpcEventLine": true,
		// Find's compact option marks are VS Code's glyphs in every language.
		"findCaseMark": true, "findRegexpMark": true, "findWordMark": true, "preserveCaseBadge": true,
		// The Diff table's number column is a symbol, not a word.
		"diffNumber": true,
		"git":        true, "har": true, "https": true, "ios": true, "iterationName": true, "json": true, "xml": true,
		"kindPath": true, "kindWithSize": true, "millis": true, "mqttEventLine": true,
		"mqttTopicExample": true, "mcpVersion": true, "multipart": true, "nonce": true,
		"numberedName": true, "openapi": true, "pac": true, "pem": true, "pkcs12": true,
		"protobuf": true, "protobufJSONDirection": true, "socketIOState": true, "socks5": true,
		"schema": true, "schema2": true,
		"sseUrl": true, "ssl": true, "statusTimePath": true, "stdioCommand": true,
		"timeKindSize": true, "timesCount": true, "tls": true, "token": true, "url": true,
		"websocketUrl": true, "wireshark": true,
		// Templates name their protocol and body format; the word around
		// them is the format's own name.
		"startFromPostJSON": true, "startFromWebSocket": true,
		// Hostnames and protocol names stay as they are.
		"testAHostApiExample": true, "domainExample": true, "qosLevel": true,
		// Agent and developer-tool product names keep their spelling.
		"claudeCode": true, "codex": true, "cursor": true, "pi": true,
		"curl": true, "firefox": true, "java": true, "nodeJs": true, "python": true,
	}
	for key, text := range en {
		if zh[key] == text && !sameInChinese[key] {
			t.Errorf("zh-Hans %q is the English %q; translate it, or list it in sameInChinese", key, text)
		}
	}
	for key := range sameInChinese {
		if zh[key] != en[key] {
			t.Errorf("sameInChinese lists %q, but its Chinese is translated; take it off the list", key)
		}
	}
}

func readCatalog(t *testing.T, path string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	messages := make(map[string]string, len(raw))
	for key, value := range raw {
		if strings.HasPrefix(key, "@") {
			continue
		}
		var message string
		if err := json.Unmarshal(value, &message); err != nil {
			t.Fatalf("%s: %q is not a message", path, key)
		}
		messages[key] = message
	}
	return messages
}

// TestUIScreensUseTheCatalog finds string literals in the places a screen
// shows text, and fails on each one that is not a catalog message.
func TestUIScreensUseTheCatalog(t *testing.T) {
	allowed := readAllowed(t, filepath.Join("..", "..", "locales", "untranslated.txt"))
	positions := textPositions(t)
	var problems []string
	for _, dir := range []string{".", filepath.Join("..", "uikit")} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			// gallery.go is the design gallery's fake data, not a screen: its
			// strings are what a plate shows (a WebSocket session line, an
			// editor label), and the gallery is English-only on purpose, so
			// they are neither catalog messages nor untranslated app text.
			if filepath.Base(path) == "gallery.go" {
				continue
			}
			for _, text := range screenStrings(t, path, positions) {
				// What a format prints is checked where it is made; what
				// is left of it may be a unit or a name between symbols.
				words := verb.ReplaceAllString(text, "")
				core := strings.TrimFunc(words, func(r rune) bool { return !unicode.IsLetter(r) })
				if core == "" || allowed[text] || allowed[core] {
					continue
				}
				problems = append(problems, path+": "+strconv.Quote(text))
			}
		}
	}
	for _, problem := range problems {
		t.Errorf("not a catalog message: %s", problem)
	}
}

// verb is a fmt verb, such as %d or %.1f.
var verb = regexp.MustCompile(`%[-+# 0-9.]*[a-zA-Z%]`)

// textArgs are the arguments of a function that a screen shows as text: those
// at the positions in at, and, when rest is not zero, every one from rest on.
type textArgs struct {
	at   []int
	rest int
}

// textPositions maps the functions that show text to where they take it. The
// kit's are read from its signatures, so a parameter added or moved there is
// followed here, and this package's from where they pass their parameters on;
// only MyGo's own and the notices are listed by hand.
func textPositions(t *testing.T) map[string]textArgs {
	t.Helper()
	first := textArgs{at: []int{0}}
	positions := map[string]textArgs{
		// MyGo's elements, and the methods of an element, a field or a menu.
		"Text": first, "Button": first, "Field": first, "Fieldset": first,
		"Label": first, "Description": first, "Error": first, "Tooltip": first, "Placeholder": first,
		"Item": first, "Submenu": first,
		// Actions and notices.
		"do": {at: []int{1}}, "note": first, "submenu": first,
		"inform": first, "done": first, "warn": first, "fail": first,
	}
	// Strings the kit takes that are not prose: identifiers, keys, the prefix
	// that only tells two tab rows apart, and a code block's code.
	unseen := map[string]bool{"id": true, "key": true, "keys": true, "prefix": true, "code": true}
	files, err := filepath.Glob(filepath.Join("..", "uikit", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			d, ok := decl.(*ast.FuncDecl)
			if !ok || d.Recv != nil || !d.Name.IsExported() {
				continue
			}
			// A type parameter that takes a string: ui.StringValue, or a
			// union with string in it.
			text := map[string]bool{"string": true}
			if d.Type.TypeParams != nil {
				for _, param := range d.Type.TypeParams.List {
					takes := false
					ast.Inspect(param.Type, func(n ast.Node) bool {
						id, ok := n.(*ast.Ident)
						takes = takes || ok && (id.Name == "StringValue" || id.Name == "string")
						return true
					})
					for _, name := range param.Names {
						text[name.Name] = takes
					}
				}
			}
			var pos textArgs
			i := 0
			for _, param := range d.Type.Params.List {
				kind, rest := param.Type, false
				if e, ok := kind.(*ast.Ellipsis); ok {
					kind, rest = e.Elt, true
				}
				id, ok := kind.(*ast.Ident)
				for _, name := range param.Names {
					if ok && text[id.Name] && !unseen[name.Name] {
						if rest {
							pos.rest = i
						} else {
							pos.at = append(pos.at, i)
						}
					}
					i++
				}
			}
			if len(pos.at) > 0 || pos.rest > 0 {
				positions[d.Name.Name] = pos
			}
		}
	}
	files, err = filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	funcs := map[string][]function{}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			if d, ok := decl.(*ast.FuncDecl); ok && d.Body != nil {
				funcs[d.Name.Name] = append(funcs[d.Name.Name], function{d.Type, d.Body})
			}
		}
	}
	followText(positions, funcs)
	return positions
}

// function is the signature and the body of a function or a closure.
type function struct {
	sig  *ast.FuncType
	body *ast.BlockStmt
}

// followText adds to positions the string parameters that funcs hand on to a
// position already there, directly or through one another.
func followText(positions map[string]textArgs, funcs map[string][]function) {
	for changed := true; changed; {
		changed = false
		for name, fns := range funcs {
			for _, fn := range fns {
				index, i := map[string]int{}, 0
				for _, param := range fn.sig.Params.List {
					id, ok := param.Type.(*ast.Ident)
					for _, p := range param.Names {
						if ok && id.Name == "string" {
							index[p.Name] = i
						}
						i++
					}
				}
				ast.Inspect(fn.body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					args := slices.Collect(textIn(call, positions))
					if isError(call) {
						args = append(args, call.Args[0])
					}
					for _, arg := range args {
						id, ok := arg.(*ast.Ident)
						if !ok {
							continue
						}
						at, ok := index[id.Name]
						if pos := positions[name]; ok && !slices.Contains(pos.at, at) {
							pos.at = append(slices.Clip(pos.at), at)
							positions[name], changed = pos, true
						}
					}
					return true
				})
			}
		}
	}
}

// isError reports a call that makes an error of its first argument, which a
// notice or a field then shows.
func isError(call *ast.CallExpr) bool {
	fn, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) == 0 {
		return false
	}
	pkg, ok := fn.X.(*ast.Ident)
	return ok && (pkg.Name == "errors" && fn.Sel.Name == "New" || pkg.Name == "fmt" && fn.Sel.Name == "Errorf")
}

// textIn yields the arguments of call that a screen shows as text.
func textIn(call *ast.CallExpr, positions map[string]textArgs) iter.Seq[ast.Expr] {
	name := ""
	switch fn := call.Fun.(type) {
	case *ast.SelectorExpr:
		name = fn.Sel.Name
	case *ast.Ident:
		name = fn.Name
	}
	pos := positions[name]
	return func(yield func(ast.Expr) bool) {
		for i, arg := range call.Args {
			if (slices.Contains(pos.at, i) || pos.rest > 0 && i >= pos.rest) && !yield(arg) {
				return
			}
		}
	}
}

// closures are the functions body binds to a name.
func closures(body ast.Node) map[string][]function {
	found := map[string][]function{}
	ast.Inspect(body, func(n ast.Node) bool {
		if x, ok := n.(*ast.AssignStmt); ok && len(x.Lhs) == len(x.Rhs) {
			for i, l := range x.Lhs {
				id, named := l.(*ast.Ident)
				if fn, ok := x.Rhs[i].(*ast.FuncLit); ok && named {
					found[id.Name] = append(found[id.Name], function{fn.Type, fn.Body})
				}
			}
		}
		return true
	})
	return found
}

// The check above passes when it looks in the wrong places, so this one gives
// it a screen with English at each kind of position and expects all of it back.
func TestScreenStringsFindsEnglish(t *testing.T) {
	path := filepath.Join(t.TempDir(), "screen.go")
	source := `package app
func screen() {
	title := "a variable"
	ui.Text(title)
	uikit.Body("a paragraph").Tooltip("a tooltip")
	uikit.Tip(uikit.PrimaryButton("a button"), "a tip")
	uikit.SidebarItem("not-shown", icon, "a sidebar row", chosen, active)
	uikit.Checkbox(on, "a check box")
	uikit.FormRow("a label", "a description", "an error", control)
	uikit.SettingsCardRow("a setting", "its hint", control)
	uikit.Tabs(tab, "not-shown", "a tab", "another tab")
	uikit.Tabs(tab, "not-shown", uikit.Tab{Label: "a counted tab", Count: "3"})
	do("not-shown", "an action", run)
	field := func(placeholder, key string) { uikit.Input(a.value(key)).Placeholder(placeholder) }
	short := func(key, hint string) { field(hint, key) }
	field("a closure's text", "not-shown")
	short("not-shown", "text through two closures")
	uikit.Hint(map[string]string{"not-shown": "text from a map"}[kind])
	for _, heading := range []string{"a heading"} {
		uikit.Label(heading)
	}
	check.detail = append(check.detail, "a line added to a field")
	for _, line := range check.detail {
		uikit.Hint(cmp.Or(line, "a fallback"))
	}
	a.fail(title(), errors.New("an error's text"))
	open([]mygo.FileFilter{{Name: "a file type", Extensions: []string{"not-shown"}}})
}`
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	got := screenStrings(t, path, textPositions(t))
	slices.Sort(got)
	want := []string{
		"a button", "a check box", "a closure's text", "a counted tab", "a description", "a fallback", "a file type", "a heading", "a label", "a line added to a field", "a paragraph", "a setting",
		"a sidebar row", "a tab", "a tip", "a tooltip", "a variable", "an action", "an error", "an error's text", "another tab", "its hint", "text from a map", "text through two closures",
	}
	if !slices.Equal(got, want) {
		t.Errorf("found %q\nwant  %q", got, want)
	}
}

// screenStrings are the strings a file passes where a screen shows text. A
// string counts when a UI position takes it as written, or takes it through a
// variable, a concatenation, a struct field or a function that returns it.
func screenStrings(t *testing.T, path string, positions map[string]textArgs) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string]bool{
		"Label": true, "Title": true, "Description": true, "Placeholder": true,
		"Tooltip": true, "Empty": true, "Action": true, "Detail": true,
		"Prompt": true, "OKLabel": true, "CancelLabel": true,
		"SearchPlaceholder": true, "EmptyText": true, "Heading": true,
		"Subtitle": true, "Caption": true, "Hint": true,
	}
	var texts []string
	add := func(s *scope, e ast.Expr) {
		for _, text := range s.values(e) {
			if hasLetter(text) {
				texts = append(texts, text)
			}
		}
	}
	// screen collects the strings the UI positions in node take.
	screen := func(node ast.Node, s *scope) {
		positions, local := maps.Clone(positions), closures(node)
		for name := range local {
			// A closure hides the package's function of the same name.
			delete(positions, name)
		}
		followText(positions, local)
		ast.Inspect(node, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				for arg := range textIn(x, positions) {
					add(s, arg)
				}
				// The control files' errors answer an agent, not a reader.
				if isError(x) && !strings.HasPrefix(filepath.Base(path), "control") {
					add(s, x.Args[0])
				}
			case *ast.CompositeLit:
				// The system's file dialogs show the name of each filter.
				if list, ok := x.Type.(*ast.ArrayType); ok {
					if of, ok := list.Elt.(*ast.SelectorExpr); ok && of.Sel.Name == "FileFilter" {
						ast.Inspect(x, func(n ast.Node) bool {
							if kv, ok := n.(*ast.KeyValueExpr); ok {
								if key, ok := kv.Key.(*ast.Ident); ok && key.Name == "Name" {
									add(s, kv.Value)
								}
							}
							return true
						})
					}
				}
				if id, ok := x.Type.(*ast.Ident); ok && id.Name == "notice" {
					for _, e := range x.Elts {
						kv, ok := e.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						key, ok := kv.Key.(*ast.Ident)
						if !ok || (key.Name != "text" && key.Name != "detail" && key.Name != "action") {
							continue
						}
						add(s, kv.Value)
					}
					return true
				}
				for _, e := range x.Elts {
					kv, ok := e.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					key, ok := kv.Key.(*ast.Ident)
					if !ok || !fields[key.Name] {
						continue
					}
					add(s, kv.Value)
				}
			}
			return true
		})
	}
	// Package-level values and the results of package functions that return
	// a string are known before any screen is read.
	global := &scope{vars: map[string][]string{}, funcs: map[string][]string{}, fieldVals: map[string][]string{}}
	// Struct fields a function sets, or a keyed literal sets, hold the strings
	// a view may show later as x.field.
	for _, decl := range file.Decls {
		d, ok := decl.(*ast.FuncDecl)
		if !ok || d.Body == nil {
			continue
		}
		c := global.child(d.Body)
		ast.Inspect(d.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				if len(x.Lhs) == len(x.Rhs) {
					for i, l := range x.Lhs {
						if sel, ok := l.(*ast.SelectorExpr); ok {
							global.fieldVals[sel.Sel.Name] = append(global.fieldVals[sel.Sel.Name], c.lines(x.Rhs[i])...)
						}
					}
				}
			case *ast.KeyValueExpr:
				if key, ok := x.Key.(*ast.Ident); ok {
					global.fieldVals[key.Name] = append(global.fieldVals[key.Name], c.values(x.Value)...)
				}
			}
			return true
		})
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Body == nil {
				continue
			}
			ast.Inspect(d.Body, func(n ast.Node) bool {
				if r, ok := n.(*ast.ReturnStmt); ok && len(r.Results) == 1 {
					global.funcs[d.Name.Name] = append(global.funcs[d.Name.Name], global.values(r.Results[0])...)
				}
				return true
			})
		case *ast.GenDecl:
			global.bind(d)
		}
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Body != nil {
				screen(d.Body, global.child(d.Body))
			}
		case *ast.GenDecl:
			screen(d, global)
		}
	}
	return texts
}

// scope maps the variables of a function to the strings they are bound to,
// and the package functions to the strings they return.
type scope struct {
	vars      map[string][]string
	funcs     map[string][]string
	fieldVals map[string][]string
}

// child is the scope of a function body: the package's, plus the variables
// the body binds.
func (s *scope) child(body ast.Node) *scope {
	c := &scope{vars: map[string][]string{}, funcs: s.funcs, fieldVals: s.fieldVals}
	maps.Copy(c.vars, s.vars)
	c.bind(body)
	return c
}

// bind records the strings each assignment and declaration in node gives a
// variable. A variable bound to a string anywhere in the function counts as
// one, which may flag a variable that is later given another value.
func (s *scope) bind(node ast.Node) {
	ast.Inspect(node, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			if len(x.Lhs) != len(x.Rhs) {
				break
			}
			for i, l := range x.Lhs {
				if id, ok := l.(*ast.Ident); ok {
					of := s.values
					if _, call := x.Rhs[i].(*ast.CallExpr); call {
						of = s.lines // Lines appended to a list.
					}
					s.vars[id.Name] = append(slices.Clip(s.vars[id.Name]), of(x.Rhs[i])...)
				}
			}
		case *ast.RangeStmt:
			// The variable of a loop over a list written in place, or a field's.
			value, named := x.Value.(*ast.Ident)
			switch x.X.(type) {
			case *ast.CompositeLit, *ast.SelectorExpr:
				if named {
					s.vars[value.Name] = append(slices.Clip(s.vars[value.Name]), s.lines(x.X)...)
				}
			}
		case *ast.ValueSpec:
			for i, name := range x.Names {
				if i < len(x.Values) {
					s.vars[name.Name] = append(slices.Clip(s.vars[name.Name]), s.values(x.Values[i])...)
				}
			}
		}
		return true
	})
}

// all are the strings any of the expressions may hold.
func (s *scope) all(list []ast.Expr) []string {
	var all []string
	for _, e := range list {
		all = append(all, s.values(e)...)
	}
	return all
}

// lines are the strings of a list that is shown line by line: one written in
// place, or appended to. values leaves lists out, since most are the options of
// a select, whose names TestOptionLabels covers.
func (s *scope) lines(e ast.Expr) []string {
	switch x := e.(type) {
	case *ast.CompositeLit:
		if _, ok := x.Type.(*ast.ArrayType); ok {
			return s.all(x.Elts)
		}
	case *ast.CallExpr:
		if fn, ok := x.Fun.(*ast.Ident); ok && fn.Name == "append" {
			return append(s.lines(x.Args[0]), s.all(x.Args[1:])...)
		}
	}
	return s.values(e)
}

// values are the strings an expression may hold: a literal, a concatenation
// of them, a variable bound to them, a map of them looked up in place, or a
// call of a function that returns them.
func (s *scope) values(e ast.Expr) []string {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			if text, err := strconv.Unquote(x.Value); err == nil {
				return []string{text}
			}
		}
	case *ast.ParenExpr:
		return s.values(x.X)
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			return append(s.values(x.X), s.values(x.Y)...)
		}
	case *ast.Ident:
		return s.vars[x.Name]
	case *ast.SelectorExpr:
		return s.fieldVals[x.Sel.Name]
	case *ast.IndexExpr:
		var all []string
		if table, ok := x.X.(*ast.CompositeLit); ok {
			for _, e := range table.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					all = append(all, s.values(kv.Value)...)
				}
			}
		}
		return all
	case *ast.CallExpr:
		switch fn := x.Fun.(type) {
		case *ast.Ident:
			return s.funcs[fn.Name]
		case *ast.SelectorExpr:
			if id, ok := fn.X.(*ast.Ident); ok && id.Name == "cmp" && fn.Sel.Name == "Or" {
				return s.all(x.Args)
			}
			if id, ok := fn.X.(*ast.Ident); ok && id.Name == "strings" && fn.Sel.Name == "Join" {
				return s.lines(x.Args[0])
			}
			// fmt.Sprintf and fmt.Errorf show their format, and a method
			// returns the strings of its return statements.
			if id, ok := fn.X.(*ast.Ident); ok && id.Name == "fmt" && (fn.Sel.Name == "Sprintf" || fn.Sel.Name == "Errorf") && len(x.Args) > 0 {
				return s.values(x.Args[0])
			}
			if fn.Sel.Name == "Error" {
				// err.Error() shows the message of the error it holds.
				return slices.Concat(s.values(fn.X), s.funcs["Error"])
			}
			return s.funcs[fn.Sel.Name]
		}
	}
	return nil
}

func readAllowed(t *testing.T, path string) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{}
	for line := range strings.SplitSeq(string(data), "\n") {
		if line == "" || line == "#" || strings.HasPrefix(line, "# ") {
			continue
		}
		allowed[line] = true
		allowed[strings.ReplaceAll(line, `\n`, "\n")] = true
	}
	return allowed
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// TestOptionLabels keeps every fixed option set translatable: a value either
// has a message or is a protocol or format identifier that stays as it is.
func TestOptionLabels(t *testing.T) {
	zh := locales.In("zh-Hans")
	for set, values := range optionSets {
		for _, value := range values {
			if optionLabelFor(zh, value) == value && !isOptionIdentifier(value) {
				t.Errorf("%s: %q has no message and is not a known identifier", set, value)
			}
		}
	}
}

// TestOptionsUseTheOptionCatalog walks Select and SelectLabels calls and
// checks every option, including one named by a package-level slice, so a new
// option cannot be added in English alone.
func TestOptionsUseTheOptionCatalog(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	lists := packageStringLists(t, files)
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			name := ""
			switch fn := call.Fun.(type) {
			case *ast.SelectorExpr:
				name = fn.Sel.Name
			case *ast.Ident:
				name = fn.Name
			}
			if (name != "SelectLabels" && name != "Select") || len(call.Args) < 3 {
				return true
			}
			zh := locales.In("zh-Hans")
			for _, value := range stringListValues(call.Args[2], lists) {
				if optionLabelFor(zh, value) == value && !isOptionIdentifier(value) {
					t.Errorf("%s: %s option %q has no message and is not a known identifier", path, name, value)
				}
			}
			return true
		})
	}
}

// packageStringLists maps each package-level []string variable to its
// literal values, so a Select given one can be checked.
// isOptionIdentifier reports an option that is not prose: a protocol or
// format name, a number, or a date such as a protocol version.
func isOptionIdentifier(value string) bool {
	if optionIdentifiers[value] {
		return true
	}
	if _, err := strconv.ParseFloat(value, 64); err == nil {
		return true
	}
	_, err := time.Parse("2006-01-02", value)
	return err == nil
}

func packageStringLists(t *testing.T, files []string) map[string][]string {
	t.Helper()
	lists := map[string][]string{}
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				continue
			}
			for _, spec := range gen.Specs {
				value, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, name := range value.Names {
					if i >= len(value.Values) {
						continue
					}
					if values := literalStrings(value.Values[i]); values != nil {
						lists[name.Name] = values
					}
				}
			}
		}
	}
	return lists
}

// stringListValues reads a []string literal, a package-level variable, or an
// append of the two, and returns the literal values it can see.
func stringListValues(expr ast.Expr, lists map[string][]string) []string {
	switch x := expr.(type) {
	case *ast.CompositeLit:
		return literalStrings(x)
	case *ast.Ident:
		return lists[x.Name]
	case *ast.CallExpr:
		if len(x.Args) > 0 {
			if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "append" {
				return stringListValues(x.Args[0], lists)
			}
		}
	}
	return nil
}

func literalStrings(expr ast.Expr) []string {
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	var values []string
	for _, elt := range lit.Elts {
		basic, ok := elt.(*ast.BasicLit)
		if !ok || basic.Kind != token.STRING {
			continue
		}
		text, err := strconv.Unquote(basic.Value)
		if err == nil {
			values = append(values, text)
		}
	}
	return values
}

// TestScriptSnippetsUseTheCatalog keeps Insert snippet labels translatable:
// a snippet is a pair of a label and its code, and the label must come from
// the catalog, not a literal.
func TestScriptSnippetsUseTheCatalog(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "scripts.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok || len(lit.Elts) != 2 {
			return true
		}
		arr, ok := lit.Type.(*ast.ArrayType)
		if !ok {
			return true
		}
		length, lengthOK := arr.Len.(*ast.BasicLit)
		element, ok := arr.Elt.(*ast.Ident)
		if !lengthOK || !ok || length.Value != "2" || element.Name != "string" {
			return true
		}
		if label, ok := lit.Elts[0].(*ast.BasicLit); ok && label.Kind == token.STRING {
			t.Errorf("snippet label %s is not a catalog message", label.Value)
		}
		return true
	})
}

// TestSnippetMenuChinese checks the sandbox library snippets say their labels
// in Chinese, including the ones added with the bundled libraries.
func TestSnippetMenuChinese(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	st := &editor.State{Buffer: editor.NewBuffer("")}
	tt := newTester(t, func() { snippetMenu(st, "post") }, 420, 700)
	setLocale(t, tt, "zh-Hans")
	tt.Frame()
	if err := tt.Click("插入代码片段"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"用 cheerio 解析 HTML", "用 xml2js 解析 XML", "解析 CSV", "用 Ajv 验证 Schema", "生成 UUID", "解码 Base64"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %v", want, tt.Texts())
		}
	}
}
