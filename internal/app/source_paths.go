package app

import (
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A disclosure is not a SidebarItem: it must never choose a traffic scope.
func sourcePathFolder(t *ui.Theme, d sourcePathRow, toggle func()) ui.Element {
	icon := statusMoreIcon
	if d.open {
		icon = chevronIcon
	}
	gap := t.Space(uikit.SpaceS)
	return ui.Row().Focusable().Role(ui.RoleButton).Label(d.name).Expanded(d.open).OnClick(toggle).Style(
		style.Height(uikit.HeightRow), style.NoShrink(true), style.Align(style.Center), style.Gap(gap),
		style.Padding(0, gap), style.Margin(0, gap), style.Radius(uikit.RadiusControl),
		style.TextColor(style.Palette.TextMuted), style.Hover(style.Background(uikit.P.MutedHover), style.TextColor(uikit.P.Foreground)),
	).Children(func() {
		ui.Icon(icon).Style(style.Width(uikit.IconLarge), style.Height(uikit.IconLarge), style.NoShrink(true), style.TextColor(uikit.P.Faint))
		uikit.Body(d.label).TruncateMiddle().Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0), style.Ellipsis("…"))
	})
}

type sourcePathNode struct {
	domain
	children []*sourcePathNode
}

// Directories include their closing slash. The endpoint ending at that
// slash is a separate leaf inside it, while /foo sits beside /foo/.
// Key by one literal segment, not an ever longer prefix on deep paths.
func sourcePathTree(paths []domain) *sourcePathNode {
	type edge struct {
		parent  *sourcePathNode
		segment string
	}
	branches := make(map[edge]*sourcePathNode)
	root := new(sourcePathNode)
	for _, path := range paths {
		parent := root
		start := 1 // The tally only indexes paths starting with a slash.
		for i := 1; i < len(path.name); i++ {
			if path.name[i] != '/' {
				continue
			}
			key := edge{parent, path.name[start:i]}
			child := branches[key]
			if child == nil {
				child = &sourcePathNode{name: path.name[:i+1]}
				branches[key] = child
				parent.children = append(parent.children, child)
			}
			child.n += path.n
			parent, start = child, i+1
		}
		parent.children = append(parent.children, &sourcePathNode{domain: path})
	}
	return root
}

type sourcePathRow struct {
	domain
	label        string
	depth        int
	folder, open bool
}

// Only walk as far as the page needs. Each frame resumes at the next
// sibling; a chain without siblings takes just one row and no extra frames.
func (root *sourcePathNode) rows(limit int, expanded func(string) bool) []sourcePathRow {
	type frame struct {
		children []*sourcePathNode
		start    int
	}
	stack := []frame{{children: root.children}}
	var rows []sourcePathRow
	for len(stack) > 0 && len(rows) < limit {
		depth := len(stack) - 1
		f := &stack[depth]
		if len(f.children) == 0 {
			stack = stack[:depth]
			continue
		}
		node := f.children[0]
		f.children = f.children[1:]
		for len(node.children) == 1 {
			node = node.children[0]
		}
		row := sourcePathRow{domain: node.domain, label: node.name[f.start:], depth: depth, folder: len(node.children) > 0}
		if row.folder && expanded(node.name) {
			row.open = true
			stack = append(stack, frame{node.children, len(node.name) - 1})
		}
		rows = append(rows, row)
	}
	return rows
}
