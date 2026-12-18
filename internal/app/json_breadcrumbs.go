package app

import (
	"strconv"

	"github.com/baba983/vscroxy/internal/jsonc"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// jsonBreadcrumbScanLimit bounds the text a path scan reads. Bodies beyond it
// have no bar; the reader and the rest of the body view keep working with the
// bytes the app already holds.
const jsonBreadcrumbScanLimit = 1 << 20

// jsonCrumbSource is a tree a JSON reader already parsed for the text it
// shows. The cache still checks the text before using it: a stale answer must
// never describe bytes the editor no longer holds.
type jsonCrumbSource struct {
	root *jsonc.Node
	text string
}

// jsonBreadcrumbs caches one parsed tree and path per editor. Parsing belongs
// to a changed buffer, not to a caret: moving through a large document walks
// the same tree and only rebuilds the path and sibling lists.
type jsonBreadcrumbs struct {
	key     string
	buf     *editor.Buffer
	version uint64
	cursor  int
	ready   bool
	text    string
	root    *jsonc.Node
	path    jsonc.BreadcrumbPath
	parse   func(string) (*jsonc.Node, []jsonc.ParseError)      // seam for parse counting
	scan    func(*jsonc.Node, string, int) jsonc.BreadcrumbPath // seam for path counting
}

// treeFor is the one place a JSON editor's tree is built. The breadcrumb bar
// and the outline both read it, so showing both never parses the same text
// twice. A fault-tolerant reader can hand over the tree it made for the bytes
// it shows; only then is no other parse needed.
func (b *jsonBreadcrumbs) treeFor(key string, view *editor.State, provided jsonCrumbSource) (*jsonc.Node, string) {
	version := view.Buffer.Version()
	if b.ready && b.key == key && b.buf == view.Buffer && b.version == version {
		return b.root, b.text
	}
	b.key, b.buf, b.version, b.ready = key, view.Buffer, version, true
	b.root, b.text, b.path, b.cursor = nil, "", jsonc.BreadcrumbPath{}, 0
	text := view.Buffer.String()
	if len(text) > 0 && len(text) <= jsonBreadcrumbScanLimit {
		if provided.root != nil && provided.text == text {
			b.root, b.text = provided.root, text
		} else {
			parse := b.parse
			if parse == nil {
				parse = func(text string) (*jsonc.Node, []jsonc.ParseError) { return jsonc.ParseTree(text) }
			}
			b.root, _ = parse(text)
			b.text = text
		}
	}
	return b.root, b.text
}

func (b *jsonBreadcrumbs) refreshWith(key string, view *editor.State, cursor int, provided jsonCrumbSource) jsonc.BreadcrumbPath {
	version := view.Buffer.Version()
	sameBuffer := b.ready && b.key == key && b.buf == view.Buffer && b.version == version
	root, text := b.treeFor(key, view, provided)
	if sameBuffer && b.cursor == cursor {
		return b.path
	}
	b.key, b.buf, b.version, b.cursor, b.ready = key, view.Buffer, version, cursor, true
	b.path = jsonc.BreadcrumbPath{}
	if root == nil {
		return b.path
	}
	scan := b.scan
	if scan == nil {
		scan = jsonc.BreadcrumbsIn
	}
	b.path = scan(root, text, cursor)
	return b.path
}

// activeJSONPath is what the Copy path command copies. The bar records the
// focused editor, or the first one shown for a new body, so the command stays
// available while the command palette owns the keyboard focus.
type activeJSONPath struct {
	key, path string
}

func (a *app) copyJSONPath(path string) {
	c := ui.Current()
	if c == nil || path == "" {
		return
	}
	c.WriteClipboard(path)
	a.notify(notice{level: noticeSuccess, text: locales.JsonPathCopied()})
}

// jsonPathTrack refreshes the path at the caret and records it for Copy path
// without drawing the bar. An editor that shows the path calls jsonPathBar;
// one that does not, such as the request body, still lets the command copy the
// path under its caret.
func (a *app) jsonPathTrack(crumbs *jsonBreadcrumbs, key string, view *editor.State, provided jsonCrumbSource) jsonc.BreadcrumbPath {
	path := crumbs.refreshWith(key, view, view.Cursor(), provided)
	if len(path.Segments) == 0 {
		return path
	}
	if view.Focused() || a.activeJSONPath.key != key {
		a.activeJSONPath = activeJSONPath{key: key, path: path.JSONPath}
	}
	return path
}

// jsonPathBar draws a VS Code style breadcrumb above a JSON text viewer when
// the View menu's Show JSON path is on. Each segment jumps to its node when
// clicked; its arrow opens the sibling keys or indices at that level. The
// path itself is tracked whether or not the bar draws, so the body menu and
// Copy JSONPath keep working at the caret.
func (a *app) jsonPathBar(crumbs *jsonBreadcrumbs, key string, view *editor.State, focus func(), provided jsonCrumbSource) {
	c := ui.Current()
	// The path follows the caret and the text; the bar is made again only
	// when what it shows changes: the path, or the text its jumps point into.
	var path jsonc.BreadcrumbPath
	type barKey struct {
		show    bool
		path    string
		version uint64
	}
	shown := derive(func() barKey {
		path = a.jsonPathTrack(crumbs, key, view, provided)
		return barKey{a.showJSONPath && len(path.Segments) > 0, path.JSONPath, view.Version()}
	})

	// The slot stays even when there is no path: adding it on the frame a
	// body first parses as JSON must not move the editor among its siblings
	// and take the keyboard focus away from it.
	bar := ui.Box().Key("json-path-bar")
	t := ui.Untrack(c.Theme)
	bar.Children(func() {
		ui.DynamicOn(shown.Get, func(k barKey) {
			if !k.show {
				return
			}
			ui.Row().Label(locales.JsonBreadcrumbBar()).Role(ui.RoleNavigation).Style(s.Align(s.Center), s.Gap(t.Space(uikit.SpaceS)), s.Width(s.Fill), s.MinHeight(uikit.HeightControlSmall),
				s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceS))).Children(func() {
				for i, crumb := range path.Segments {
					if i > 0 {
						ui.Text("›").Style(s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					}
					jump := func() {
						view.Select(crumb.Start, crumb.End)
						if focus != nil {
							focus()
						}
					}
					last := i == len(path.Segments)-1
					if last {
						uikit.DataBody(crumb.Label).Current(ui.CurrentPage).Style(s.Shrink(1))
					} else {
						uikit.LinkButton(crumb.Label).OnClick(jump)
					}
					menu := func(m *ui.Menu) {
						if len(crumb.Siblings) == 0 {
							m.Item(locales.JsonBreadcrumbNoSiblings()).Disabled(true)
						}
						for _, sibling := range crumb.Siblings {
							m.Item(sibling.Label).ID(strconv.Itoa(sibling.Start)).
								Radio(sibling.Segment == crumb.Segment).
								OnClick(func() {
									view.Select(sibling.Start, sibling.End)
									if focus != nil {
										focus()
									}
								})
						}
						if crumb.More {
							m.Separator()
							m.Item(locales.JsonBreadcrumbMore(jsonc.BreadcrumbSiblingLimit)).Disabled(true)
						}
					}
					uikit.PopoverMenuButton(uikit.LinkButton("▾").Label(locales.JsonBreadcrumbSiblingFor(crumb.Label)), menu)
				}
			})
		})
	})
}
