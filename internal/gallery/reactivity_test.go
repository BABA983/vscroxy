//go:build !mygo_noinspector

package gallery

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Each exception names one statement in one function. Repeated rows may hit
// it many times, but another statement or another plate is a new diagnostic.
var knownSites = map[string]struct{ file, function, fragment string }{
	"badge":       {"app/app.go", "clientBadge", "uikit.Colors(c.Theme())"},
	"drop":        {"app/collection_drag.go", "queueTreeDrop", "t := ui.Current().Theme()"},
	"report":      {"app/dialog_queue.go", "autoDialogCandidates", "a.importReportModal(ui.Current().Theme())"},
	"event":       {"app/event_rows.go", "eventRow", "t := c.Theme()"},
	"detail":      {"app/inspector.go", "detailWith", "t := c.Theme()"},
	"request":     {"app/inspector.go", "requestPane", "t := ui.Current().Theme()"},
	"clock":       {"app/model_clock.go", "see", "modelRev.Get()"},
	"code":        {"app/request_fields.go", "requestCodeEditor", "t := c.Theme()"},
	"tree":        {"app/request_navigation.go", "treeRow", "t := ui.Current().Theme()"},
	"sidebar":     {"app/right_sidebar.go", "rightSidebarView", "t := c.Theme()"},
	"palette":     {"app/workbench.go", "commandPalette", "t := c.Theme()"},
	"toolbar":     {"app/workbench.go", "desktopContent", "a.captureToolbar(c.Theme(), width)"},
	"guide":       {"app/workbench.go", "desktopContent", "a.guideBanner(c.Theme())"},
	"certificate": {"app/workbench.go", "desktopContent", "a.certificateBanner(c.Theme())"},
	"chips":       {"app/workbench.go", "protocolChipsWidth", "t := c.Theme()"},
	"tabs":        {"gallery/components.go", "tabPlate", "uikit.Body(label).Style(style.Padding(0, c.Theme()"},
	"panes":       {"gallery/components.go", "panePlate", "uikit.StatusColor(500, c.Theme())"},
	"empty":       {"gallery/components.go", "emptyPlate", "ui.Row().Style(style.Gap(c.Theme()"},
	"settings":    {"gallery/components.go", "settingsPlate", "return ui.Column().Style(style.Gap(c.Theme()"},
	"editor":      {"ui/editor/mount.go", "track", "ed.changes.Get()"},
	"deleted":     {"gallery/components.go", "toastPlate", `c.AddToast(ui.Toast{Title: "Request deleted"`},
	"untrusted":   {"gallery/components.go", "toastPlate", `c.AddToast(ui.Toast{Title: "Certificate is not trusted"`},
	"stopped":     {"gallery/components.go", "toastPlate", `c.AddToast(ui.Toast{Title: "The proxy stopped"`},
}

func plateReads(id string) string {
	const capture = "toolbar guide certificate chips"
	const inspector = capture + " detail request"
	const library = "drop tree clock"
	switch id {
	case "tabs", "panes", "empty", "settings":
		return id
	case "capture-empty":
		return capture
	case "analysis-board":
		return capture + " detail"
	case "capture-tunnel":
		return capture + " detail badge"
	case "command-palette":
		return inspector + " palette"
	case "postman-import":
		return inspector + " report"
	case "sse-session", "editor-websocket":
		return inspector + " event code"
	case "api-endpoints", "capture-activity", "capture-empty-body", "capture-error", "capture-failed-status",
		"capture-request-cookies", "capture-timing", "capture-traffic", "client-setup", "collection-wizard",
		"dialog-cookies", "dialog-cookies-clear", "dialog-cookies-edit", "dialog-cookies-empty", "dialog-cookies-undo",
		"https-rules", "keyboard-shortcuts", "protobuf-inspector", "runs-results", "runs-running", "sidebar-collapsed", "variables-environment":
		return inspector
	case "editor-collections", "editor-http-auto-headers", "editor-http-auto-headers-open", "editor-http-checks-failed",
		"editor-http-cookies", "editor-http-cookies-revealed", "editor-http-empty", "editor-http-empty-body",
		"editor-http-headers", "editor-http-timing", "editor-http-tls-error", "editor-http-tls-error-narrow":
		return library
	case "editor-http-info", "editor-http-rename-narrow":
		return library + " sidebar"
	case "editor-grpc", "editor-http-checks", "editor-http-status", "editor-http-status-narrow", "editor-http-status-network",
		"editor-http-status-size", "editor-http-status-time", "mcp-catalog":
		return library + " code"
	case "editor-mqtt", "editor-mqtt-connected", "editor-mqtt-narrow", "editor-mqtt-payload", "editor-socketio":
		return library + " code event"
	case "editor-http-response", "tabs-few", "tabs-wide", "tabs-overflow":
		return library + " code editor"
	case "editor-http-narrow":
		return "code editor"
	case "runs-records", "sessions":
		return "code"
	case "tools-hosts", "tools-mocks", "tools-rules", "tools-scenarios", "tools-scripts":
		return "clock"
	}
	return ""
}

func TestGalleryReactivity(t *testing.T) {
	locations := make(map[string]string)
	for _, e := range New().Entries() {
		t.Run(e.ID, func(t *testing.T) {
			view, _, close := plateView(t, e, false)
			defer close()
			w, h := plateSize(e)
			tt := ui.NewTester(view, float32(w), float32(h))
			tt.SetLocale("en-US")
			tt.Frame()
			tt.Frame()
			tt.Close()

			check := func(kind string, sites []string, allowed string) {
				want := strings.Fields(allowed)
				unique := slices.Clone(sites)
				slices.Sort(unique)
				for _, site := range slices.Compact(unique) {
					if _, ok := locations[site]; !ok {
						locations[site] = diagnosticName(t, site)
					}
					name := locations[site]
					if i := slices.Index(want, name); i >= 0 {
						want = slices.Delete(want, i, i+1)
					} else {
						t.Errorf("%s: %s", kind, site)
					}
				}
				if len(want) != 0 {
					t.Errorf("remove stale %s exceptions: %v", kind, want)
				}
			}
			check("Untracked", tt.Untracked(), plateReads(e.ID))
			writes := ""
			if e.ID == "toasts" {
				writes = "deleted untrusted stopped"
			}
			check("OwnedWrites", tt.OwnedWrites(), writes)
			if d := tt.StaticEffects(); len(d) != 0 {
				t.Errorf("StaticEffects: %v", d)
			}
			if d := tt.StoreWrites(); len(d) != 0 {
				t.Errorf("StoreWrites: %v", d)
			}
			if d := tt.DisposedMemos(); len(d) != 0 {
				t.Errorf("DisposedMemos: %v", d)
			}
		})
	}
}

func diagnosticName(t *testing.T, site string) string {
	t.Helper()
	i := strings.LastIndexByte(site, ':')
	path := filepath.ToSlash(site[:i])
	line, err := strconv.Atoi(site[i+1:])
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fs := token.NewFileSet()
	f, err := parser.ParseFile(fs, path, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Split(string(src), "\n")[line-1]
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fs.Position(fn.Pos()).Line > line || fs.Position(fn.End()).Line < line {
			continue
		}
		for name, s := range knownSites {
			if strings.HasSuffix(path, "/"+s.file) && fn.Name.Name == s.function && strings.Contains(text, s.fragment) {
				return name
			}
		}
	}
	return ""
}
