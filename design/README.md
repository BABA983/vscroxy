# Design

Screens drawn with [Elyx](https://elyx.design/docs). The `.elyx` files are plain
text; open this folder in the Elyx app, or render a screen without it:

```bash
npm install --global @elyx-design/cli   # Node 24 or newer
elyx diagnostics
elyx render screens/rules.elyx --ref list --output list.png --scale 2
elyx render screens/rules.elyx --ref list --context appearance=dark --output dark.png
```

- `tokens/` copies the roles in `internal/uikit/theme.go` and `tokens.go`. The
  Go code is the source: change it there first, then here.
- `controls/` and `blocks/` redraw the MyGo components these screens need.
- `screens/` holds one file per page, with a frame for each state.
- `resources/` holds the Lucide icons and Geist fonts, with their licenses.

The real components, drawn by the Go code, are in `go run ./cmd/vscroxy-gallery`.
When the two disagree, the Go code is right.
