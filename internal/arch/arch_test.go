// Package arch_test checks the module's package boundaries, which the compiler
// alone does not: which packages may draw, and what the design system may
// depend on.
package arch_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const module = "github.com/baba983/vscroxy/"

// drawing are the packages that may depend on MyGo's UI (github.com/egoist/mygo/ui
// and its subpackages). Everything else — the capture engine, requests,
// importers, storage, the CLI and the MCP server — stays testable and reusable
// without a window. MyGo's i18n package is not UI and is allowed everywhere.
var drawing = []string{
	"cmd/vscroxy",
	"cmd/vscroxy-gallery",
	"internal/app",
	"internal/gallery",
	"internal/traycat",
	"internal/uikit",
	"scripts/tray-cat",
}

// uikitDeps are the only module packages internal/uikit may import: the
// design system knows nothing of the app's screens or engine.
var uikitDeps = []string{"internal/fuzzy", "internal/natural", "locales"}

func imports(t *testing.T) map[string][]string {
	t.Helper()
	// go test caches a result by the files the test itself touches, not those
	// a child go list reads. Stat every Go file so an edit reruns the test.
	err := filepath.WalkDir("../..", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == ".amp" || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if strings.HasSuffix(p, ".go") || d.Name() == "go.mod" {
			_, err = os.Stat(p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}} {{join .Imports \" \"}}", "github.com/baba983/vscroxy/...").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	graph := map[string][]string{}
	for line := range strings.Lines(string(out)) {
		fields := strings.Fields(line)
		graph[fields[0]] = fields[1:]
	}
	return graph
}

// path returns an import chain from pkg to a package matching target, or nil.
func path(graph map[string][]string, pkg string, target func(string) bool) []string {
	seen := map[string]bool{}
	var walk func(string) []string
	walk = func(p string) []string {
		if target(p) {
			return []string{p}
		}
		if seen[p] {
			return nil
		}
		seen[p] = true
		for _, next := range graph[p] {
			if chain := walk(next); chain != nil {
				return append([]string{p}, chain...)
			}
		}
		return nil
	}
	return walk(pkg)
}

func TestOnlyDrawingPackagesImportMyGoUI(t *testing.T) {
	graph := imports(t)
	isUI := func(p string) bool {
		return p == "github.com/egoist/mygo/ui" || strings.HasPrefix(p, "github.com/egoist/mygo/ui/")
	}
	for pkg := range graph {
		rel, ok := strings.CutPrefix(pkg, module)
		if !ok || slices.Contains(drawing, rel) {
			continue
		}
		if chain := path(graph, pkg, isUI); chain != nil {
			t.Errorf("%s depends on MyGo's UI through %s; keep UI code in %v, or add the package to drawing in this test if it really is a screen",
				rel, strings.Join(chain, " → "), drawing)
		}
	}
}

// Drawing a component does not give it ownership of the native event loop.
// The gallery hosts real workbench screens (app.NewGallery) with fake data.
func TestWorkbenchAndWindowHosts(t *testing.T) {
	graph := imports(t)
	hosts := []string{"cmd/vscroxy", "internal/app", "cmd/vscroxy-gallery", "internal/gallery"}
	for pkg := range graph {
		rel, ok := strings.CutPrefix(pkg, module)
		if !ok || slices.Contains(hosts, rel) {
			continue
		}
		if chain := path(graph, pkg, func(dep string) bool {
			return dep == module+"internal/app" || dep == "github.com/egoist/mygo"
		}); chain != nil {
			t.Errorf("%s reaches desktop startup through %s; keep workbench wiring in internal/app and native window APIs in the desktop or gallery hosts", rel, strings.Join(chain, " → "))
		}
	}
}

func TestUIKitDependsOnlyOnMyGoAndLeafPackages(t *testing.T) {
	graph := imports(t)
	for _, dep := range graph[module+"internal/uikit"] {
		rel, ok := strings.CutPrefix(dep, module)
		if ok && !slices.Contains(uikitDeps, rel) {
			t.Errorf("internal/uikit imports %s; the design system may import only MyGo and %v", rel, uikitDeps)
		}
	}
}
