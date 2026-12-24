package app

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"mime"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/jsonc"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/richtext"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// nodeID is a node's place in its tree. Its parent pointer and child index
// make it unique even for repeated object keys, without allocating a string
// for every node in a large body.
type nodeID struct {
	parent *jsonNode
	index  int
}

// jsonNode is one value of a parsed body, with the children of an object or
// an array. path is an RFC 6901 pointer and is shown to the person reading
// the tree; id keys expansion state and is independent of that visible path.
type jsonNode struct {
	key      string
	value    string
	kind     string
	path     string
	id       nodeID
	depth    int
	children []*jsonNode
}

type jsonRow struct {
	node  *jsonNode
	depth int
}

// jsonTreeResult is what the JSON view keeps for one captured body. stop is
// empty for a complete document (including NDJSON); otherwise it is the single
// line saying where the fault-tolerant parser gave up.
type jsonTreeResult struct {
	roots  []*jsonNode
	ndjson bool
	stop   string
	// rawRoot is the fault-tolerant tree the reader's jsonNodes came from.
	// It is reused for breadcrumbs when the shown text is still the raw body.
	rawRoot *jsonc.Node
}

// jsonBodyResult is the answer for one body: the tree for the JSON reader
// and the Pretty text produced from the same parse. A large broken body is
// parsed and formatted once, off the UI thread.
type jsonBodyResult struct {
	tree     jsonTreeResult
	pretty   string
	prettyOK bool
	// crumbRoot and crumbText belong to the text Pretty shows. The worker
	// makes them together, so the UI never parses a fault-tolerant answer
	// a second time just to draw the breadcrumb bar.
	crumbRoot *jsonc.Node
	crumbText string
}

// jsonReader tracks one side's work. A flow or body change cancels the
// current answer, so a late worker result cannot appear under other bytes.
type jsonReader struct {
	key, body, contentType string
	ready                  bool
	queryOpen              bool
	pending                bool
	result                 jsonBodyResult
	cancel                 context.CancelFunc
}

func (a *app) resetJSONReaders() {
	for side := range a.jsonReader {
		if cancel := a.jsonReader[side].cancel; cancel != nil {
			cancel()
		}
	}
	a.jsonReader = [2]jsonReader{}
}

// parseJSON keeps strict JSON on the old decoder, so a valid body builds the
// same tree at the same cost. Everything else goes through VS Code's
// fault-tolerant parser: a truncated document keeps the values read so far,
// JSONC comments and trailing commas become part of the tree, and NDJSON is
// shown as one root per line.
func parseJSON(body string) jsonTreeResult {
	if roots, ok, _ := probeStrictJSON(body); ok {
		return jsonTreeResult{roots: roots}
	}
	return faultTolerantJSON(body)
}

// faultTolerantJSON is the worker half of parseJSON: it assumes the strict
// attempt has already failed and never runs on the UI thread.
func faultTolerantJSON(body string) jsonTreeResult {
	if lines, ok := ndjsonTree(body); ok {
		return jsonTreeResult{roots: lines, ndjson: true}
	}
	root, errs := jsonc.ParseTree(body)
	if root == nil {
		return jsonTreeResult{} // no tree: keep the old "not JSON" reader
	}
	return jsonTreeResult{
		roots:   []*jsonNode{jsoncNode(body, root, "", "", nodeID{}, 0)},
		stop:    jsonStopLine(body, errs),
		rawRoot: root,
	}
}

// probeStrictJSON reports whether a body is complete JSON and, if it is not,
// whether the first decoder error is EOF in the middle of a token or
// container. That distinguishes a capture cut off at the end from ordinary
// text that only happens to begin with a JSON token.
func probeStrictJSON(body string) ([]*jsonNode, bool, bool) {
	dec := jsontext.NewDecoder(strings.NewReader(body))
	root, err := readJSON(dec, "", "", nodeID{}, 0)
	if err != nil {
		return nil, false, errors.Is(err, io.ErrUnexpectedEOF)
	}
	if _, err := dec.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, false, errors.Is(err, io.ErrUnexpectedEOF)
	}
	return []*jsonNode{root}, true, false
}

// Tokens retain object order and the original number spelling, including
// integers larger than float64 can represent exactly.
func readJSON(dec *jsontext.Decoder, key, path string, id nodeID, depth int) (*jsonNode, error) {
	token, err := dec.ReadToken()
	if err != nil {
		return nil, err
	}
	node := &jsonNode{key: key, path: path, id: id, depth: depth}
	switch token.Kind() {
	case '{', '[':
		end := jsontext.Kind('}')
		node.kind = "object"
		if token.Kind() == '[' {
			end, node.kind = ']', "array"
		}
		for dec.PeekKind() != end {
			childKey := strconv.Itoa(len(node.children))
			childPath := path + "/" + childKey
			if node.kind == "object" {
				name, err := dec.ReadToken()
				if err != nil {
					return nil, err
				}
				childKey = name.String()
				childPath = path + "/" + pointerToken(childKey)
			}
			childID := nodeID{parent: node, index: len(node.children)}
			child, err := readJSON(dec, childKey, childPath, childID, depth+1)
			if err != nil {
				return nil, err
			}
			node.children = append(node.children, child)
		}
		if _, err := dec.ReadToken(); err != nil {
			return nil, err
		}
	case '"':
		node.kind, node.value = "string", strconv.Quote(token.String())
	case '0':
		node.kind, node.value = "number", token.String()
	case 't', 'f':
		node.kind, node.value = "bool", token.String()
	case 'n':
		node.kind, node.value = "null", "null"
	}
	return node, nil
}

func pointerToken(key string) string {
	if !strings.ContainsAny(key, "~/") {
		return key
	}
	return strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

func nodePath(n *jsonNode) string {
	if n.path == "" {
		return "/" // the root of an RFC 6901 document
	}
	return n.path
}

// jsoncNode maps one fault-tolerant node into the tree the view draws. Number
// spelling comes from the original bytes: VS Code's node value is a float64
// and would round an integer too large for one.
func jsoncNode(source string, node *jsonc.Node, key, path string, id nodeID, depth int) *jsonNode {
	n := &jsonNode{key: key, path: path, id: id, depth: depth}
	switch node.Type {
	case jsonc.NodeTypeObject:
		n.kind = "object"
		for i, property := range node.Children {
			if len(property.Children) == 0 {
				continue
			}
			name, ok := property.Children[0].Value.(string)
			if !ok {
				continue
			}
			childPath := path + "/" + pointerToken(name)
			childID := nodeID{parent: n, index: i}
			if len(property.Children) < 2 {
				n.children = append(n.children, &jsonNode{
					key: name, path: childPath, id: childID, depth: depth + 1, kind: "incomplete",
				})
				continue
			}
			n.children = append(n.children, jsoncNode(source, property.Children[1], name, childPath, childID, depth+1))
		}
	case jsonc.NodeTypeArray:
		n.kind = "array"
		for i, child := range node.Children {
			index := strconv.Itoa(i)
			n.children = append(n.children, jsoncNode(source, child, index,
				path+"/"+index, nodeID{parent: n, index: i}, depth+1))
		}
	case jsonc.NodeTypeString:
		value, _ := node.Value.(string)
		n.kind, n.value = "string", strconv.Quote(value)
	case jsonc.NodeTypeNumber:
		n.kind, n.value = "number", source[node.Offset:node.Offset+node.Length]
	case jsonc.NodeTypeBoolean:
		n.kind, n.value = "bool", source[node.Offset:node.Offset+node.Length]
	case jsonc.NodeTypeNull:
		n.kind, n.value = "null", "null"
	default:
		n.kind = "incomplete"
	}
	return n
}

// ndjsonTree treats a body of complete one-line JSON values as a stream of
// records, each a top-level tree node under /0, /1 and so on. A single
// document spanning several lines is never split this way: every line must
// parse on its own.
func ndjsonTree(body string) ([]*jsonNode, bool) {
	var roots []*jsonNode
	rest, line := body, 0
	for len(rest) > 0 {
		line++
		part, after, more := strings.Cut(rest, "\n")
		rest = after
		text := strings.TrimSuffix(part, "\r")
		if strings.TrimSpace(text) != "" {
			root, errs := jsonc.ParseTree(text)
			if root == nil || len(errs) > 0 {
				return nil, false
			}
			index := strconv.Itoa(len(roots))
			roots = append(roots, jsoncNode(text, root, strconv.Itoa(line),
				"/"+index, nodeID{index: len(roots)}, 0))
		}
		if !more {
			break
		}
	}
	return roots, len(roots) > 1
}

// jsonFamilyType covers ordinary JSON, its +json media types and the common
// newline-delimited names. Anything else is only offered the fault-tolerant
// reader when the bytes themselves prove they are a JSON stream or a capture
// cut off at the end.
func jsonFamilyType(contentType string) bool {
	media, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	switch media {
	case "application/json", "text/json", "application/x-ndjson", "application/ndjson",
		"ndjson", "application/jsonl", "application/x-jsonl", "jsonl",
		"application/jsonlines", "application/x-jsonlines":
		return true
	}
	return strings.HasSuffix(media, "+json")
}

func faultTolerantWanted(contentType, body string, truncated bool) bool {
	return jsonFamilyType(contentType) || truncated || looksLikeNDJSON(body)
}

// looksLikeNDJSON parses candidate lines only when their first byte is the
// start of a JSON value, so ordinary text, HTML and JavaScript never pay for
// a JSON parse here. Every nonblank line must be a complete value.
func looksLikeNDJSON(body string) bool {
	lines, rest := 0, body
	for len(rest) > 0 {
		part, after, more := strings.Cut(rest, "\n")
		rest = after
		text := strings.TrimSuffix(strings.TrimSpace(part), "\r")
		if text == "" {
			if !more {
				break
			}
			continue
		}
		switch text[0] {
		case '{', '[', '"', '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9', 't', 'f', 'n':
		default:
			return false
		}
		root, errs := jsonc.ParseTree(text)
		if root == nil || len(errs) > 0 {
			return false
		}
		lines++
		if !more {
			break
		}
	}
	return lines > 1
}

// jsonStopLine reports the earlier parse error as a one-based line and column
// as well as the byte offset VS Code's parser uses.
func jsonStopLine(body string, errs []jsonc.ParseError) string {
	if len(errs) == 0 {
		return ""
	}
	offset := errs[0].Offset
	for _, err := range errs[1:] {
		offset = min(offset, err.Offset)
	}
	offset = min(max(offset, 0), len(body))
	prefix := body[:offset]
	lineStart := 0
	if _, tail, found := strings.CutLast(prefix, "\n"); found {
		lineStart = len(prefix) - len(tail)
	}
	line := strings.Count(prefix, "\n") + 1
	column := utf8.RuneCountInString(prefix[lineStart:]) + 1
	return locales.JsonParsingStopped(line, column, offset)
}

// computeFaultTolerantBody is the unit of work handed to a goroutine: a
// fault-tolerant parse, a format pass, and a tree matched to whatever text
// Pretty will show. None of it runs on the UI thread.
func computeFaultTolerantBody(body string) jsonBodyResult {
	tree := faultTolerantJSON(body)
	pretty, ok := formatJSONBody(body, tree)
	result := jsonBodyResult{tree: tree, pretty: pretty, prettyOK: ok}
	shown := body
	if ok && pretty != body {
		shown = pretty
		result.crumbRoot, _ = jsonc.ParseTree(shown)
	} else {
		// The reader's own tree already names the bytes it shows.
		result.crumbRoot = tree.rawRoot
	}
	if result.crumbRoot != nil && len(shown) <= jsonBreadcrumbScanLimit {
		result.crumbText = shown
	}
	return result
}

// jsonReaderFor returns the state for one side, starting the fault-tolerant
// work only after the cheap strict attempt has failed. Strict bodies are
// ready in this frame; everything else shows the captured text until the
// worker's answer is applied on the UI thread.
func (a *app) jsonReaderFor(side int, key, body, contentType string) *jsonReader {
	r := &a.jsonReader[side]
	if r.key != key || r.body != body || r.contentType != contentType {
		if r.cancel != nil {
			r.cancel()
		}
		*r = jsonReader{key: key, body: body, contentType: contentType}
		a.jsonTrees[side] = jsonTreeResult{}
		a.jsonExpanded[side] = nil
		a.jsonExpandRev[side]++
		a.bodyText[side] = nil
	}
	if r.pending || r.ready {
		return r
	}
	roots, strict, truncated := probeStrictJSON(body)
	if strict {
		r.ready, r.result = true, jsonBodyResult{tree: jsonTreeResult{roots: roots}}
		a.storeJSONTree(side, r.result.tree)
		return r
	}
	if !faultTolerantWanted(contentType, body, truncated) {
		// Plain text, HTML and code are never reformatted or parsed as JSON.
		r.ready, r.result = true, jsonBodyResult{}
		a.storeJSONTree(side, r.result.tree)
		return r
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := ui.Current()
	r.pending, r.cancel = true, cancel
	go guarded(func() {
		result := computeFaultTolerantBody(body)
		c.Post(func() {
			if ctx.Err() == nil {
				cancel()
				a.finishJSONRead(side, key, body, contentType, result)
				changed()
			}
		})
	})
	return r
}

// bodyScrollState is the pane's scroll state, made the first time the pane
// shows.
func bodyScrollState(state **ui.ScrollState) *ui.ScrollState {
	if *state == nil {
		*state = ui.NewScrollState()
	}
	return *state
}

func (a *app) finishJSONRead(side int, key, body, contentType string, result jsonBodyResult) {
	r := &a.jsonReader[side]
	if r.key != key || r.body != body || r.contentType != contentType {
		return // the flow or body changed while the worker was reading
	}
	r.pending, r.ready, r.result = false, true, result
	r.cancel = nil
	// Change the text inside the reader instead of replacing it: a new
	// editor would close its find bar and lose the query, options and focus
	// on whichever frame the answer arrives. The buffer edit moves the
	// selections and the next build searches the formatted text again.
	if a.bodyText[side] != nil && result.prettyOK && result.pretty != body {
		shown, _ := prettyBodyText(body, r)
		a.bodyText[side].Buffer.Set(shown)
	}
	a.storeJSONTree(side, result.tree)
}

func (a *app) storeJSONTree(side int, tree jsonTreeResult) {
	a.jsonTrees[side] = tree
	a.jsonExpanded[side] = make(map[nodeID]bool)
	a.jsonExpandRev[side]++
	for _, n := range tree.roots {
		a.jsonExpanded[side][n.id] = true
		for _, child := range n.children {
			a.jsonExpanded[side][child.id] = true
		}
	}
}

// visibleJSON flattens the tree to the rows the current expansion shows.
func (a *app) visibleJSON(side int) []jsonRow {
	var out []jsonRow
	var walk func(nodes []*jsonNode, depth int)
	walk = func(nodes []*jsonNode, depth int) {
		for _, n := range nodes {
			out = append(out, jsonRow{node: n, depth: depth})
			if len(n.children) > 0 && a.jsonExpanded[side][n.id] {
				walk(n.children, depth+1)
			}
		}
	}
	walk(a.jsonTrees[side].roots, 0)
	return out
}

// matchingJSON lists the leaves whose path or value contains the query.
func matchingJSON(nodes []*jsonNode, query string) []jsonRow {
	query = strings.ToLower(query)
	var out []jsonRow
	var walk func(nodes []*jsonNode, depth int)
	walk = func(nodes []*jsonNode, depth int) {
		for _, n := range nodes {
			if len(n.children) > 0 {
				walk(n.children, depth+1)
				continue
			}
			if strings.Contains(strings.ToLower(nodePath(n)+" "+n.value), query) {
				out = append(out, jsonRow{node: n, depth: depth})
			}
		}
	}
	walk(nodes, 0)
	return out
}

// hexLine renders row i of a hex dump: offset, 16 bytes, then the same bytes
// as text.
func hexLine(body string, i int) string {
	start := i * 16
	if start >= len(body) {
		return ""
	}
	chunk := []byte(body[start:min(start+16, len(body))])
	var hex strings.Builder
	for j := range 16 {
		if j < len(chunk) {
			fmt.Fprintf(&hex, "%02x ", chunk[j])
		} else {
			hex.WriteString("   ")
		}
		if j == 7 {
			hex.WriteByte(' ')
		}
	}
	var text strings.Builder
	for _, b := range chunk {
		if b >= 32 && b < 127 {
			text.WriteByte(b)
		} else {
			text.WriteByte('.')
		}
	}
	return fmt.Sprintf("%08x  %s |%s|", start, hex.String(), text.String())
}

// hexRows lists the rows of a hex dump that contain the query.
func hexRows(body, query string) []int {
	rows := (len(body) + 15) / 16
	all := make([]int, 0, rows)
	for i := range rows {
		line := hexLine(body, i)
		if query == "" || strings.Contains(strings.ToLower(line), strings.ToLower(query)) {
			all = append(all, i)
		}
	}
	return all
}

// The fixed choices at the start of bodyModes. Protobuf and the structured
// formats follow them, so their indexes are looked up by name.
const (
	bodyModeAuto = iota
	bodyModePretty
	bodyModeJSON
	bodyModeHex
	bodyModeBase64
	bodyModePreview
)

// bodyModes lists how this side's bytes can be read, and caches whether they
// look like protobuf. The cache is per side, so two visible panes do not
// rebuild each other's decision every frame.
func (a *app) bodyModes(f flow, side int) []string {
	body := a.body
	if side == 1 {
		body = a.reqBody
	}
	key := fmt.Sprintf("%d:%d", f.id, side)
	if key != a.protoFor[side] {
		a.protoFor[side] = key
		a.bodyMode[side] = 0
		ct := f.contentType(side == 0)
		a.protoOK[side] = grpcContentType(ct) || strings.Contains(ct, "protobuf")
		if !a.protoOK[side] && len(body) > 0 && len(body) <= 512<<10 {
			_, err := decodeProto([]byte(body))
			a.protoOK[side] = err == nil
		}
	}
	modes := []string{locales.Auto(), locales.Pretty(), "JSON", locales.Hex(), locales.Base64(), locales.Preview()}
	if a.protoOK[side] {
		modes = append(modes, "Protobuf")
	}
	if format := inspect.BodyFormat(f.bodyContentType(side == 0)); format != "" {
		modes = append(modes, format)
	}
	ct := f.contentType(side == 0)
	switch {
	case isJavaScriptType(ct):
		modes = append(modes, "JavaScript")
	case ct == "text/css":
		modes = append(modes, "CSS")
	case isMarkdownType(ct):
		modes = append(modes, "Markdown")
	}
	if looksLikeStream(ct, body) {
		modes = append(modes, "Merged stream")
	}
	if name := a.bodyFormatByType[ct]; name != "" {
		if i := slices.Index(modes, name); i >= 0 {
			a.bodyMode[side] = i
		}
	}
	return modes
}

func isJavaScriptType(ct string) bool {
	return ct == "text/javascript" || ct == "application/javascript" || ct == "application/x-javascript" ||
		ct == "text/ecmascript" || ct == "application/ecmascript"
}

func isMarkdownType(ct string) bool {
	return ct == "text/markdown" || ct == "text/x-markdown"
}

// looksLikeStream reports whether a body may be an SSE or OpenAI-style chunk
// stream, so the merged view is offered without parsing every body.
func looksLikeStream(ct, body string) bool {
	if strings.Contains(ct, "event-stream") {
		return true
	}
	if !strings.Contains(body, "choices") {
		return false
	}
	lines := 0
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if line == "" || line == "[DONE]" {
			continue
		}
		if !strings.HasPrefix(line, "{") {
			return false
		}
		lines++
	}
	return lines >= 2
}

// protobufOwner is the side whose protobuf inspector is live: the pane the
// reader chose, then the other one, so two panes never drive one schema and
// one message choice.
func (a *app) protobufOwner(f flow) int {
	for _, side := range []int{a.inspect.focus, 1 - a.inspect.focus} {
		if a.capturedShowsProtobuf(f, side) {
			return side
		}
	}
	return -1
}

// capturedShowsProtobuf reports whether one captured side's body view is
// reading its bytes as protobuf.
func (a *app) capturedShowsProtobuf(f flow, side int) bool {
	modes := a.bodyModes(f, side)
	protobuf := slices.Index(modes, "Protobuf")
	if protobuf < 0 {
		return false
	}
	mode := a.bodyMode[side]
	if mode == 0 {
		body := a.body
		if side == 1 {
			body = a.reqBody
		}
		mode = a.autoBodyMode(f, side, body)
	}
	return mode == protobuf
}

// currentShowsProtobuf reports whether the inspected response has Protobuf
// chosen explicitly, for layouts that give that reader more room. Auto mode
// keeps the request table's usual share.
func (a *app) currentShowsProtobuf() bool {
	f, ok := a.current()
	if !ok {
		return false
	}
	protobuf := slices.Index(a.bodyModes(f, 0), "Protobuf")
	return protobuf >= 0 && a.bodyMode[0] == protobuf
}

// draftShowsProtobuf reports whether the editable request is reading its
// draft bytes as protobuf.
func (a *app) draftShowsProtobuf(d *requestDocument) bool {
	if d == nil {
		return false
	}
	formats := a.draftBodyFormats(d)
	view := min(max(d.bodyRead, 0), len(formats)-1)
	return formats[view] == "Protobuf"
}

// protobufOwnerForDocument picks the one side that may draw the shared
// protobuf reader while a capture is edited. The request's draft body is a
// candidate even though its bytes are not the capture's.
func (a *app) protobufOwnerForDocument(f flow, d *requestDocument) int {
	request := a.draftShowsProtobuf(d)
	response := d != nil && !d.sentSet && !d.composeWaiting && d.response == nil && a.capturedShowsProtobuf(f, 0)
	if a.inspect.focus == 1 {
		if request {
			return 1
		}
		if response {
			return 0
		}
	} else {
		if response {
			return 0
		}
		if request {
			return 1
		}
	}
	return -1
}

// syncProtobufOwner settles the one pane that draws the shared protobuf
// reader on the screen being shown. Each layout is made once, so the choice
// is read on the tick from the bodies that show protobuf now: the request
// page's draft is alone there, while a capture's document also has its
// response, which claims the reader before the draft when it shows one.
func (a *app) syncProtobufOwner() {
	a.protoOwner = -1
	if a.page == pageRequest {
		if a.draftShowsProtobuf(a.requestDocument) {
			a.protoOwner = 1
		}
		return
	}
	if a.page != pageLive && !a.inspectorInWindow {
		return
	}
	f, ok := a.current()
	if !ok {
		return
	}
	if d := a.draftFor(f); d != nil {
		a.protoOwner = a.protobufOwnerForDocument(f, d)
		return
	}
	a.protoOwner = a.protobufOwner(f)
}

// protobufReadElsewhere says this side must not draw the shared reader. The
// pane that owns it is named, so the other side still says where to read. A
// reader no pane claims is this side's to draw.
func (a *app) protobufReadElsewhere(side int) bool {
	c := ui.Current()
	if a.protoOwner == side || a.protoOwner < 0 {
		return false
	}
	name := "response"
	if a.protoOwner == 1 {
		name = "request"
	}
	uikit.Hint(locales.ProtobufReadInPane(name)).Style(s.Padding(ui.Untrack(c.Theme).Space(uikit.SpaceXL)))
	return true
}

// autoBodyMode uses explicit formats where possible. A failed structured
// decode stays visible as an error, with Pretty/Hex available for the evidence.
func (a *app) autoBodyMode(f flow, side int, body string) int {
	ct := f.contentType(side == 0)
	switch {
	case f.encodedBody(side):
		return bodyModeHex
	case grpcContentType(ct) || strings.Contains(ct, "protobuf"):
		return slices.Index(a.bodyModes(f, side), "Protobuf")
	case strings.Contains(ct, "event-stream"):
		if i := slices.Index(a.bodyModes(f, side), "Merged stream"); i >= 0 {
			return i
		}
		return bodyModePretty
	case strings.HasPrefix(ct, "image/") && !f.encodedBody(side):
		return bodyModePreview
	case inspect.BodyFormat(f.bodyContentType(side == 0)) != "":
		return slices.Index(a.bodyModes(f, side), inspect.BodyFormat(f.bodyContentType(side == 0)))
	case f.bodyBinary(side, body):
		return bodyModeHex
	case strings.Contains(ct, "html"):
		return bodyModePreview
	default:
		return bodyModePretty
	}
}

// bodySideView shows one side's body: its own representation, its own
// warnings, and the bytes exactly as captured.
// protobufReader scrolls one side's reader: the message picker and the copy
// action stay reachable even when the pane leaves little height beneath the
// pane tabs, and a long body scrolls instead of clipping its messages.
func (a *app) protobufReader(f flow, side int) {
	// The reader's content is as tall as the pane's viewport, so its split
	// and copy footer end at the pane's bottom edge rather than under the
	// window. A pane too short for the controls and messages still scrolls
	// the whole reader.
	c := ui.Current()
	p := &a.protobuf
	scroll := ui.ScrollView().Label(locales.ProtobufReader()).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	measured := scroll.Size()
	// The last viewport is kept, so the reader holds its height from one
	// pane to the next while the layout has not measured the new one.
	ui.Watch(measured.Get, func(size ui.Size, _ ui.Size) {
		if size.Height > 0 {
			p.readerHeight = size.Height
		}
	})
	scroll.Children(func() {
		ui.Column().Style(s.Height(func() float32 {
			h := p.readerHeight
			if size := measured.Get(); size.Height > 0 {
				h = size.Height
			}
			return max(h, 320)
		}), s.Padding(0, 0, ui.Untrack(c.Theme).Space(uikit.SpaceM), 0)).Children(func() {
			a.protobuf.view(a, f, side)
		})
	})
}

// emptyResponseBody reports a response that carried no bytes, when its method
// or status does not already explain the absence: a HEAD answer, 204 and 304
// have their own reason line.
func emptyResponseBody(method string, status int, body, file string, size int) bool {
	return body == "" && file == "" && size == 0 &&
		method != "HEAD" && status != 204 && status != 304
}

func (a *app) captureFailure(t *ui.Theme, cn conn) {
	c := ui.Current()
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Padding(t.Space(uikit.SpaceXL)), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.Heading(locales.CaptureTransportFailed(cmp.Or(cn.errorStage, locales.Connection())))
			uikit.Tip(uikit.DataMeta(cn.error).Selectable().Style(s.MaxLines(3)), cn.error)
			if cn.errorStage == "TCP" && classifySendErrorText(cn.error) == sendErrorRefused {
				uikit.Hint(locales.CaptureCheckPort())
			}
			ui.Row().Style(s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
				uikit.PrimaryButton(locales.ViewConnectionRecord()).OnClick(act(func() { a.inspect.pane = inspectorConnection }))
				uikit.LinkButton(locales.CopyError()).OnClick(act(func() {
					c.WriteClipboard(cn.error)
					a.done(locales.CopiedTheRecordedError())
				}))
			})
		})
	})
}

// emptyBodyHint says a response carried no bytes, 24 points under the body
// row's top, instead of opening an editor on a single empty line.
func emptyBodyHint(t *ui.Theme) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(t.Space(uikit.Space2XL), 0, 0, 0), s.Align(s.Center)).Children(func() {
		uikit.Hint(locales.ThisResponseHasNoBody())
	})
}

func (a *app) bodySideView(f flow, side int) {
	// The flow, how its bytes are read and a reader's late warning decide
	// what the pane shows: it is made anew when any changes, never while its
	// filter is typed.
	type bodyPaneKey struct {
		flow, side, mode int
		notice           string
	}
	ui.DynamicOn(derive(func() bodyPaneKey {
		return bodyPaneKey{f.id, side, a.bodyMode[side], a.bodyNotice[side]}
	}).Get, func(key bodyPaneKey) {
		a.bodySide(f, side)
	})
}

func (a *app) bodySide(f flow, side int) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	if a.detailFor != f.id {
		// The table took the click after the detail was synced, so the body
		// still belongs to the previous flow: show it next frame, when
		// syncDetail has caught up, and never cache it under this flow.
		return
	}
	body := a.body
	if side == 1 {
		body = a.reqBody
	}
	// shown is a read-only display form. The captured bytes still flow to
	// copy, save, replay and the hex view. Bytes whose Content-Encoding could
	// not be undone are not text: never guess a charset for them.
	shown := body
	if !f.encodedBody(side) && (!utf8.ValidString(body) || strings.ContainsRune(body, 0)) {
		if text, ok := a.displayText(f, side, body); ok {
			shown = text
		}
	}
	modes := a.bodyModes(f, side)
	if a.bodyMode[side] >= len(modes) {
		a.bodyMode[side] = 0
	}
	mode := a.bodyMode[side]
	if mode == 0 {
		mode = a.autoBodyMode(f, side, shown)
		if mode >= len(modes) {
			mode = bodyModePretty
		}
	}
	binary := f.bodyBinary(side, shown)
	structuredMode := -1
	if format := inspect.BodyFormat(f.bodyContentType(side == 0)); format != "" {
		structuredMode = slices.Index(modes, format)
	}
	protobufMode := slices.Index(modes, "Protobuf")
	encoded := f.encodedBody(side)
	binarySafe := mode == bodyModeHex || mode == bodyModeBase64 ||
		!encoded && (mode == bodyModePreview || mode == protobufMode || mode == structuredMode)
	if binary && !binarySafe {
		// A binary body has no JSON, pretty or rich-text form. Hex and
		// Base64 show its bytes, and a dedicated inspector that reads its own
		// format, such as MessagePack or protobuf, is still offered.
		mode = bodyModeHex
	}
	key := fmt.Sprintf("%d:%d", f.id, side)
	if notice := strings.TrimSpace(a.bodyNotice[side]); notice != "" {
		uikit.Tip(uikit.Caption(notice).Style(s.TextColor(s.Palette.Warning), s.Background(uikit.WashStatus(s.Palette.Warning)),
			s.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), s.Width(s.Fill)), notice)
		if body == "" {
			uikit.Hint(locales.NoBodyBytes()).Style(s.Padding(t.Space(uikit.SpaceXL)))
			return
		}
	}
	if side == 0 && body == "" {
		switch {
		case f.conn.error != "":
			a.captureFailure(t, f.conn)
		case f.status == 0:
			uikit.Hint(locales.NoResponseReceived()).Style(s.Padding(t.Space(uikit.SpaceXL)), s.AlignSelf(s.Center))
		case f.method == "HEAD" || f.status == 204 || f.status == 304:
			uikit.Hint(locales.NoResponseBodyExpected(f.method, strconv.Itoa(f.status))).Style(s.Padding(t.Space(uikit.SpaceXL)), s.AlignSelf(s.Center))
		default:
			emptyBodyHint(t)
		}
		return
	}
	if binary && (mode == bodyModeHex || mode == bodyModeBase64 || mode == bodyModePreview) {
		a.binaryBodyLine(f, side, body)
	}
	if modes[mode] == inspect.BodyFormat(f.bodyContentType(side == 0)) {
		a.structured[side].view(a, capturedInspectionBody(f, side), f.bodyContentType(side == 0), !a.bodyNoWrap[side])
		return
	}
	if modes[mode] == "Protobuf" {
		// One inspector reads one side: the other says where to read.
		if a.protobufReadElsewhere(side) {
			return
		}
		a.protobufReader(f, side)
		return
	}
	if shown != body && mode != bodyModeHex && mode != bodyModeBase64 {
		a.encodingLabel(side)
	}
	if body == "" {
		uikit.Hint(locales.EmptyBody()).Style(s.Padding(t.Space(uikit.SpaceXL)))
		return
	}
	switch mode {
	case bodyModeHex:
		placeholder := locales.FilterHexRows()
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM))).Children(func() {
			uikit.PaneSearchField(bindField(&a.bodyQuery[side]), locales.SearchBody(), placeholder).Style(s.Grow(1), s.MinWidth(0))
		})
		ui.DynamicOn(derive(func() string { return a.bodyQuery[side] }).Get, func(string) { a.hexBody(body, side) })
	case bodyModeJSON:
		reader := a.jsonReaderFor(side, key, shown, f.contentType(side == 0))
		ui.DynamicOn(observeField(&reader.ready).Get, func(ready bool) {
			if !ready {
				a.prettyBody(&a.jsonCrumbs[side], key, shown, side, reader, &f)
				return
			}
			if len(reader.result.tree.roots) == 0 {
				uikit.Meta(locales.BodyIsNotJsonShowing()).Style(s.Padding(t.Space(uikit.SpaceL)))
				a.prettyBody(&a.jsonCrumbs[side], key, shown, side, reader, &f)
				return
			}
			a.jsonBody(t, side, &f)
		})
	case bodyModeBase64:
		a.base64Body(side, body)
	case bodyModePreview:
		a.previewBody(f, shown, side)
	default:
		switch modes[mode] {
		case "JavaScript", "CSS":
			a.codeBody(f, shown, side, modes[mode])
		case "Markdown":
			a.markdownBody(f, shown, side)
		case "Merged stream":
			a.mergedBody(f, shown, side)
		default:
			a.prettyBody(&a.jsonCrumbs[side], key, shown, side, a.jsonReaderFor(side, key, shown, f.contentType(side == 0)), &f)
		}
	}
}

// previewBody shows a body the way it is meant to be seen: an image at its
// size, or HTML as rich text.
func (a *app) previewBody(f flow, body string, side int) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	ct := f.contentType(side == 0)
	key := fmt.Sprintf("%d:%d", f.id, side)
	switch {
	case strings.HasPrefix(ct, "image/"):
		a.imagePreview(key, body, side)
	case ct == "text/html" || ct == "application/xhtml+xml":
		a.htmlPreview(key, body, side)
	default:
		uikit.Hint(locales.NoPreviewFor(cmp.Or(ct, "this body"))).Style(s.Padding(t.Space(uikit.SpaceXL)))
		uikit.SecondaryButton(locales.ShowAsText()).Style(s.Margin(0, t.Space(uikit.SpaceL))).
			OnClick(act(func() { a.bodyMode[side] = bodyModePretty }))
		uikit.SecondaryButton(locales.ShowAsHex()).Style(s.Margin(0, t.Space(uikit.SpaceL))).
			OnClick(act(func() { a.bodyMode[side] = bodyModeHex }))
	}
}

// imagePreview decodes the body once and shows it, scaled to the pane.
func (a *app) imagePreview(key, body string, side int) {
	if a.imageFor[side] != key {
		a.imageFor[side], a.imageErr[side], a.imageBmp[side] = key, "", nil
		bmp, err := decodePreviewImage([]byte(body))
		if err != nil {
			if tooLarge, ok := errors.AsType[imageTooLargeError](err); ok {
				a.imageErr[side] = locales.ImagePreviewTooLarge(tooLarge.width, tooLarge.height, previewImagePixels>>20)
			} else {
				a.imageErr[side] = locales.CannotDecodeImage(err.Error())
			}
		} else {
			a.imageBmp[side] = bmp
		}
	}
	a.imagePreviewView(a.imageBmp[side], a.imageErr[side],
		func() { a.bodyMode[side] = bodyModePretty },
		func() { a.bodyMode[side] = bodyModeHex })
}

// imagePreviewView draws a decoded image at its natural size, centred, and
// only as small as the pane needs; a body that did not decode says why and
// offers the text and hex views.
func (a *app) imagePreviewView(bmp *ui.Bitmap, problem string, onText, onHex func()) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	if problem != "" {
		uikit.Hint(problem).Style(s.Padding(t.Space(uikit.SpaceXL)))
		if onText != nil {
			uikit.SecondaryButton(locales.ShowAsText()).Style(s.Margin(0, t.Space(uikit.SpaceL))).OnClick(act(onText))
		}
		if onHex != nil {
			uikit.SecondaryButton(locales.ShowAsHex()).Style(s.Margin(0, t.Space(uikit.SpaceL))).OnClick(act(onHex))
		}
		return
	}
	if bmp == nil {
		return
	}
	w, h := bmp.Size()
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.MinHeight(s.Percent(100)), s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Center), s.Padding(t.Space(uikit.SpaceXL)), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.Meta(fmt.Sprintf("%d × %d px", w, h)).Style(s.FontFeatures("tnum"))
			// Natural size, scaled down only as far as the pane needs.
			ui.Image(bmp).Style(s.MaxWidth(s.Percent(100)), s.MaxHeight(s.Percent(100)), s.AspectRatio(float32(w)/float32(h)))
		})
	})
}

// htmlPreview renders the body as rich text, read-only, keeping the parsed
// document so the pane keeps its scroll.
func (a *app) htmlPreview(key, body string, side int) {
	c := ui.Current()
	if a.htmlFor[side] != key {
		a.htmlFor[side] = key
		a.htmlDoc[side] = richtext.NewDocument(richtext.ParseHTML(body))
	}
	// The preview keeps the page's own type, but not its edges: it sits in the
	// panel with the padding every other view has. EditorBase draws its text at
	// its own origin and ignores the element's padding, so the room comes from
	// the box around it.
	t := ui.Untrack(c.Theme)
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL))).Children(func() {
		richtext.EditorBase(a.htmlDoc[side], richtext.EditorOptions{ReadOnly: true,
			OnLink: func(raw string) { a.openCapturedLink(raw) }}).Style(s.Grow(1))
	})
}

// prettyBodyText keeps the strict formatter's exact output for valid JSON.
// Invalid bodies use the answer already computed off the UI thread; until it
// arrives the captured text is shown as received.
func prettyBodyText(body string, json *jsonReader) (string, bool) {
	value := jsontext.Value(body)
	if value.Indent(jsontext.WithIndent("  ")) == nil {
		return string(value), true
	}
	if json != nil && json.ready && json.result.prettyOK {
		return json.result.pretty, true
	}
	return body, false
}

// formatJSONBody is VS Code's formatter applied to one fault-tolerant tree:
// comments, trailing commas, truncation, trailing text and NDJSON all keep
// their original bytes and gain indentation. It runs beside the tree parse,
// never in a build pass.
func formatJSONBody(body string, tree jsonTreeResult) (string, bool) {
	if len(tree.roots) == 0 {
		return body, false
	}
	options := jsonc.FormattingOptions{TabSize: 2, InsertSpaces: true, EOL: jsonc.GetEOL(jsonc.FormattingOptions{}, body)}
	if tree.ndjson {
		return formatNDJSON(body, options), true
	}
	formatted, err := jsonc.ApplyEdits(body, jsonc.Format(body, nil, options))
	if err != nil {
		return body, true
	}
	return formatted, true
}

// formatNDJSON formats each record on its own. A single formatter pass over
// the stream stops strengthening the indentation after its first top-level
// value, so separate passes give every line the same treatment while keeping
// the original line breaks and line endings.
func formatNDJSON(body string, options jsonc.FormattingOptions) string {
	var out strings.Builder
	out.Grow(len(body))
	for len(body) > 0 {
		part, after, more := strings.Cut(body, "\n")
		body = after
		text, crlf := strings.CutSuffix(part, "\r")
		if strings.TrimSpace(text) != "" {
			if formatted, err := jsonc.ApplyEdits(text, jsonc.Format(text, nil, options)); err == nil {
				text = formatted
			}
		}
		out.WriteString(text)
		if crlf {
			out.WriteByte('\r')
		}
		if more {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

// prettyBody shows body in the reader. A captured source lets the reader's
// menu change a value in later requests.
func (a *app) prettyBody(crumbs *jsonBreadcrumbs, key, body string, side int, json *jsonReader, source *flow) {
	c := ui.Current()
	if json != nil && json.ready && json.result.tree.stop != "" {
		t := ui.Untrack(c.Theme)
		uikit.Meta(json.result.tree.stop).Style(s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM)))
	}
	view := a.bodyText[side]
	if view == nil {
		text, isJSON := prettyBodyText(body, json)
		buf := editor.NewBuffer(text)
		if isJSON {
			buf.SetLanguage(editor.LanguageNamed("json"))
		}
		view = &editor.State{Buffer: buf, ReadOnly: true, NoScrollPastEnd: true, Label: locales.BodyText(),
			RenderFindBar: func(bar ui.Element, find *editor.FindBar) { a.bodyFindBar(bar, find, side) }}
		a.bodyText[side] = view
	}
	view.Font = editor.Font{Family: uikit.FontMono, Size: uikit.TextBody}
	view.SoftWrap = !a.bodyNoWrap[side]
	ui.Watch(c.Theme, func(t, _ *ui.Theme) {
		view.Theme = uikit.EditorThemeFor(t, view.Focused())
	})
	var provided jsonCrumbSource
	if json != nil && json.ready && json.result.crumbRoot != nil {
		provided = jsonCrumbSource{root: json.result.crumbRoot, text: json.result.crumbText}
	}
	a.bodyMenu(view, crumbs, key, provided, jsonSide[side], nil, func(m *ui.Menu, path jsonc.BreadcrumbPath) {
		if source != nil && !jsontext.Value(view.Buffer.String()).IsValid() {
			a.textValueItems(m, *source, side == 1)
			m.Separator()
		} else if source != nil {
			a.jsonValueItems(m, *source, side == 1, rewriteBreadcrumb(path, side == 1), path.Value, view.Buffer.String(), func() ui.Rect {
				at := a.bodyReader[side].Bounds()
				if caret, ok := view.Rect(view.Cursor()); ok {
					return ui.Rect{X: at.X + caret.X, Y: at.Y + caret.Y, W: caret.W, H: caret.H}
				}
				return at
			})
			m.Separator()
		}
	})
	a.jsonPathBar(crumbs, key, view, func() { a.bodyReader[side].Focus() }, provided)
	if source != nil {
		root, text := crumbs.treeFor(key, view, provided)
		a.markBodyValues(view, root, text, *source, side == 1)
	}
	a.outlineEditor(view, outlineTarget{key: key, kind: outlineJSON,
		crumbs: crumbs, crumb: provided, focus: func() { a.bodyReader[side].Focus() }}, func() {
		uikit.CodeView(view).Ref(&a.bodyReader[side]).Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1))
	})
}

// Keep the library's search semantics, with controls that fit a side inspector.
func (a *app) bodyFindBar(bar ui.Element, find *editor.FindBar, side int) {
	c := ui.Current()
	state := &a.bodyFind[side]
	bar.Ref(&state.handle)
	state.find = find
	t := c.Theme()
	bar.Style(s.Gap(t.Space(uikit.SpaceS)), s.Padding(t.Space(uikit.SpaceS)), s.Align(s.Center),
		s.Background(uikit.Colors(t).Window), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(uikit.RadiusControl))
	bar.Children(func() {
		// The query and its three options share one field, as in VS Code.
		queryField, query := uikit.FindField(find.Query(), locales.SearchBody(), locales.FindInBody(), findToggles(state)...)
		queryField.Style(s.Width(uikit.WidthWide), s.Shrink(1))
		bindFindOptionKeys(query.Element, state)
		find.QueryInput(query)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceXS))).Children(func() {
			uikit.Meta(find.Status()).Style(s.FontFeatures("tnum"), s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Role(ui.RoleStatus)
			uikit.IconButton(locales.PreviousBodyMatch(), locales.PreviousMatchShiftEnter(), lucide.ArrowUp()).KeepFocus().
				OnClick(find.Previous)
			uikit.IconButton(locales.NextBodyMatch(), locales.NextMatchEnter(), lucide.ArrowDown()).KeepFocus().
				OnClick(find.Next)
			uikit.IconButton(locales.CloseBodySearch(), locales.CloseSearchEsc(), lucide.X()).KeepFocus().
				OnClick(find.Close)
		})
		// Err is not reactive. Two bad queries leave Invalid true, and the
		// editor parses the new query in an effect after the input changes.
		ui.Show(find.Invalid().Get, func() {
			message := ui.NewSignal(find.Err().Error())
			query := find.Query().Peek()
			ui.AfterFrame(func() {
				if next := find.Query().Peek(); next != query && find.Err() != nil {
					query = next
					message.Set(find.Err().Error())
				}
			})
			uikit.ErrorText(message).Style(s.Shrink(1))
		}, func() {})
	})
}

// codeBody shows JavaScript or CSS re-indented, keeping the captured bytes
// for the other formats and exports.
func (a *app) codeBody(f flow, body string, side int, kind string) {
	c := ui.Current()
	key := fmt.Sprintf("%d:%d:%s", f.id, side, kind)
	if a.codeFor[side] != key {
		a.codeFor[side] = key
		text, language := inspect.BeautifyJS(body), "javascript"
		if kind == "CSS" {
			text, language = inspect.BeautifyCSS(body), "css"
		}
		buf := editor.NewBuffer(text)
		buf.SetLanguage(editor.LanguageNamed(language))
		a.formattedCode[side] = &editor.State{Buffer: buf, ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.FormattedBody(),
			ContextMenu: func(m *ui.Menu) { a.textValueItems(m, f, side == 1) }}
	}
	a.formattedCode[side].Font = editor.Font{Family: uikit.FontMono, Size: uikit.TextBody}
	a.formattedCode[side].Theme = uikit.EditorThemeFor(ui.Untrack(c.Theme), a.formattedCode[side].Focused())
	uikit.CodeView(a.formattedCode[side]).Style(s.Grow(1))
}

// markdownBody renders a Markdown body as rich text.
func (a *app) markdownBody(f flow, body string, side int) {
	c := ui.Current()
	key := fmt.Sprintf("%d:%d", f.id, side)
	if a.markdownFor[side] != key {
		a.markdownFor[side] = key
		a.markdownDoc[side] = richtext.NewDocument(richtext.ParseMarkdown(body))
	}
	t := ui.Untrack(c.Theme)
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL))).Children(func() {
		richtext.EditorBase(a.markdownDoc[side], richtext.EditorOptions{ReadOnly: true,
			OnLink: func(raw string) { a.openCapturedLink(raw) }}).Style(s.Grow(1))
	})
}

// mergedBody joins an SSE or OpenAI-style chunk stream into one message.
func (a *app) mergedBody(f flow, body string, side int) {
	c := ui.Current()
	key := fmt.Sprintf("%d:%d", f.id, side)
	if a.mergedFor[side] != key {
		a.mergedFor[side] = key
		text, ok := inspect.MergeStream(f.bodyContentType(side == 0), body)
		if !ok {
			a.mergedText[side] = nil
		} else {
			a.mergedText[side] = &editor.State{Buffer: editor.NewBuffer(text), ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.MergedStream()}
		}
	}
	if a.mergedText[side] == nil {
		uikit.Hint(locales.NoMergeableStream()).Style(s.Padding(ui.Untrack(c.Theme).Space(uikit.SpaceXL)))
		return
	}
	a.mergedText[side].Font = editor.Font{Family: uikit.FontMono, Size: uikit.TextBody}
	a.mergedText[side].Theme = uikit.EditorThemeFor(ui.Untrack(c.Theme), a.mergedText[side].Focused())
	uikit.CodeView(a.mergedText[side]).Style(s.Grow(1))
}

func (a *app) jsonTreeToolbar(t *ui.Theme, side int) {
	query := bindField(&a.bodyQuery[side])
	field, input := uikit.PaneSearchFieldInput(query, locales.SearchBody(), locales.FilterJSONPaths())
	field.Style(s.Grow(1), s.MinWidth(0))
	ui.Show(func() bool { return query.Get() != "" }, func() {
		uikit.RowIconButton(locales.Clear(), locales.Clear(), closeIcon).OnClick(func() { query.Set(""); input.Focus() })
	}, func() {
		uikit.RowIconButton(locales.ExpandJSONTree(), locales.ExpandJSONTree(), lucide.ChevronsUpDown()).OnClick(act(func() {
			var expand func([]*jsonNode)
			expand = func(nodes []*jsonNode) {
				for _, n := range nodes {
					if len(n.children) > 0 {
						a.jsonExpanded[side][n.id] = true
						expand(n.children)
					}
				}
			}
			expand(a.jsonTrees[side].roots)
			a.jsonExpandRev[side]++
		}))
		uikit.RowIconButton(locales.CollapseAll(), locales.CollapseAll(), lucide.ChevronsDownUp()).OnClick(act(func() {
			clear(a.jsonExpanded[side])
			a.jsonExpandRev[side]++
		}))
	})
}

func (a *app) jsonBody(t *ui.Theme, side int, source *flow) {
	theme := uikit.EditorTheme(t)
	panel := bindField(&a.jsonReader[side].queryOpen)
	bar := ui.Row().Style(s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceXS)), s.Align(s.Center), s.Gap(t.Space(uikit.SpaceXS)))
	size := a.workbench.layoutSize(bar.Size())
	narrow := func() bool { return cmp.Or(size.Get().Width, a.paneWidth()) < 620 }
	bar.Children(func() {
		ui.Show(func() bool { return panel.Get() && narrow() }, func() {
			uikit.LinkButton(locales.JsonTreeView()).OnClick(func() { panel.Set(false) })
			ui.Spacer()
		}, func() { a.jsonTreeToolbar(t, side) })
		label := locales.InlineJSONQuery()
		uikit.ToolbarButton(label, label, panel.Get).OnClick(func() { panel.Set(!panel.Peek()) }).Children(func() { uikit.Caption(label) })
	})
	if stop := a.jsonTrees[side].stop; stop != "" {
		uikit.Meta(stop).Style(s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM)))
	}
	ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch), s.Overflow(s.Clip)).Children(func() {
		ui.Show(func() bool { return !panel.Get() || !narrow() }, func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0)).Children(func() {
				type treeKey struct {
					filter string
					rev    int
					notes  string
				}
				var notes map[string]valueNote
				read := bodyValues(a.jsonReader[side].body)
				ui.DynamicOn(derive(func() treeKey {
					if source != nil {
						notes = a.valueNotes(*source, side == 1, read, shortValue)
					}
					return treeKey{a.bodyQuery[side], a.jsonExpandRev[side], fmt.Sprint(notes)}
				}).Get, func(key treeKey) {
					var rows []jsonRow
					if key.filter != "" {
						rows = matchingJSON(a.jsonTrees[side].roots, key.filter)
					} else {
						rows = a.visibleJSON(side)
					}
					if len(rows) == 0 {
						uikit.Hint(locales.NoMatches()).Style(s.Padding(t.Space(uikit.SpaceXL)))
						return
					}
					a.jsonTree(side, rows, theme, t, source, notes)
				})
			})
		})
		ui.Show(panel.Get, func() { a.jsonQueryPanel(side, narrow) })
	})
}

// jsonTree draws the visible JSON rows, using the same editor token colors
// that Pretty gives the same values: strings in the string ink, numbers,
// booleans and null in the constant ink.
func (a *app) jsonTree(side int, rows []jsonRow, theme *editor.Theme, t *ui.Theme, source *flow, notes map[string]valueNote) {
	keyColor := theme.Tokens[editor.TokenProperty].Color
	stringColor := theme.Tokens[editor.TokenString].Color
	constantColor := theme.Tokens[editor.TokenConstant].Color
	uikit.DataListIndexed(len(rows), func(i int) {
		row := rows[i]
		var line ui.Element
		menu := func(m *ui.Menu, text bool) {
			tree := a.jsonTrees[side]
			json := !tree.ndjson && tree.rawRoot == nil
			if json && source != nil {
				body, _ := prettyBodyText(a.jsonReader[side].body, nil)
				a.jsonValueItems(m, *source, side == 1, rewriteJSONPath(row.node, side == 1), row.node.value, body, line.Bounds)
				if text {
					m.Separator()
				}
			}
			if text {
				m.EditItems()
			}
			if json {
				a.jsonFieldMenu(m, customColumn{Source: jsonSide[side], Name: row.node.path}, row.node.value, nil)
			}
		}
		line = ui.Row().Style(s.Gap(t.Space(uikit.SpaceXS)), s.Padding(0, t.Space(uikit.SpaceL)), s.MinHeight(uikit.HeightRow), s.Align(s.Center), s.Hover(s.Background(uikit.WashHover)))
		textMenu := func(m *ui.Menu) { menu(m, true) }
		uikit.ContextMenu(line, func(m *ui.Menu) { menu(m, false) })
		line.Children(func() {
			searching := a.bodyQuery[side] != ""
			if !searching && row.depth > 0 {
				// Each guide continues through the centre of its parent's disclosure button.
				ui.Row().Style(s.Height(uikit.HeightRow), s.NoShrink(true), s.MarginEnd(-t.Space(uikit.SpaceXS))).Children(func() {
					for range min(row.depth, 8) {
						ui.Box().Style(s.Width(uikit.HairlineWidth), s.Height(s.Fill), s.Background(uikit.P.Border),
							s.Margin(0, uikit.HeightRowAction/2-uikit.HairlineWidth, 0, uikit.HeightRowAction/2))
					}
				})
			}
			if len(row.node.children) > 0 && !searching {
				expanded := a.jsonExpanded[side][row.node.id]
				arrow, action := lucide.ChevronRight(), locales.ExpandAction()
				if expanded {
					arrow, action = lucide.ChevronDown(), locales.CollapseAction()
				}
				label := locales.ToggleJSON(action, []string{locales.SideResponse(), locales.SideRequest()}[side], nodePath(row.node))
				uikit.RowIconButton(label, label, arrow).Expanded(expanded).
					OnClick(act(func() {
						a.jsonExpanded[side][row.node.id] = !expanded
						a.jsonExpandRev[side]++
					}))
			} else if !searching {
				ui.Box().Style(s.Width(uikit.HeightRowAction))
			}
			if searching {
				path := nodePath(row.node)
				uikit.ContextMenu(uikit.Tip(uikit.DataBody(path).Style(s.TextColor(keyColor), s.MaxWidth(s.Percent(60)), s.SingleLine(true)).Selectable(), path), textMenu)
				uikit.Hint(":")
			} else if row.node.key != "" {
				name := row.node.key
				if a.jsonTrees[side].ndjson && row.depth == 0 {
					if line, err := strconv.Atoi(name); err == nil {
						name = locales.JsonLineRecord(line)
					}
				}
				uikit.Tip(uikit.DataBody(name).Style(s.TextColor(keyColor), s.SingleLine(true), s.MaxWidth(s.Percent(50)), s.Ellipsis("…")), nodePath(row.node))
				uikit.Hint(":")
			}
			var note valueNote
			if len(notes) > 0 {
				note = notes[cmp.Or(rewriteJSONPath(row.node, side == 1), bodyPath(side == 1))]
			}
			note.before(t, uikit.DataBody[string])
			var value ui.Element
			switch row.node.kind {
			case "object":
				value = uikit.Hint(fmt.Sprintf("{%d}", len(row.node.children))).Style(s.FontFeatures("tnum"))
			case "array":
				value = uikit.Hint(fmt.Sprintf("[%d]", len(row.node.children))).Style(s.FontFeatures("tnum"))
			default:
				valueColor := constantColor
				if row.node.kind == "string" {
					valueColor = stringColor
				}
				value = uikit.Tip(uikit.DataBody(row.node.value).Style(s.TextColor(valueColor), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.Ellipsis("…")).Selectable(), row.node.value)
				uikit.ContextMenu(value, textMenu)
			}
			if note.changed() {
				value.Style(s.Background(changedFill(t)))
			}
			note.after(t, uikit.DataBody[string])
		})
	}).TrackScroll(bodyScrollState(&a.jsonScroll[side])).Style(s.Grow(1))
}

func (a *app) hexBody(body string, side int) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	rows := hexRows(body, a.bodyQuery[side])
	if len(rows) == 0 {
		uikit.Hint(locales.NoMatches()).Style(s.Padding(t.Space(uikit.SpaceXL)))
		return
	}
	uikit.DataListIndexed(len(rows), func(i int) {
		uikit.DataMeta(hexLine(body, rows[i])).Style(s.TextColor(s.Palette.Text),
			s.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)), s.SingleLine(true))
	}).TrackScroll(bodyScrollState(&a.hexScroll[side])).Style(s.Grow(1))
}

// binaryBodyLine says what a binary body is before its hex view or image
// preview: its size, its content type, and, for an undecoded response, the
// encoding that was not undone. It also saves the exact bytes, which is what
// the viewer is showing.
func (a *app) binaryBodyLine(f flow, side int, body string) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	size, contentType := len(body), f.bodyContentType(side == 0)
	if side == 0 {
		size = max(f.resSize, size)
	} else {
		size = max(f.reqSize, size)
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(uikit.SpaceM)),
		s.Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL), t.Space(uikit.SpaceS))).Children(func() {
		uikit.Meta(locales.BinaryBodySummary(size, cmp.Or(contentType, locales.BinaryBodyUnknownContentType()))).
			Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1))
		ui.Spacer()
		if side == 0 {
			uikit.CompactButton(locales.SaveBody()).OnClick(act(func() {
				a.saveResponseBody(capture.Flow{Status: f.status, ResponseBody: f.resBody,
					ResponseBodyFile: f.resFile, ResponseBodySize: f.resSize, ResponseBodyError: f.resError})
			}))
		}
	})
	if side == 0 && f.resBinary {
		if encoding := f.respHeader.Get("Content-Encoding"); encoding != "" {
			uikit.Hint(locales.BinaryBodyEncodingUndecoded(encoding)).
				Style(s.Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceS)))
		}
	}
}

// base64BodyCache keeps one body's Base64 text, which costs more to encode than
// a frame costs to compare.
type base64BodyCache struct {
	body, text string
}

const base64LineWidth = 76

// base64Text encodes body once and reuses it while the bytes are unchanged.
func base64Text(c *base64BodyCache, body string) string {
	if c.body != body {
		c.body, c.text = body, base64.StdEncoding.EncodeToString([]byte(body))
	}
	return c.text
}

// base64Rows is how many fixed lines the encoded text takes.
func base64Rows(text string) int { return (len(text) + base64LineWidth - 1) / base64LineWidth }

// base64Line is row i of Base64 text wrapped at 76 columns, like a MIME body.
func base64Line(text string, i int) string {
	start := i * base64LineWidth
	if start >= len(text) {
		return ""
	}
	return text[start:min(start+base64LineWidth, len(text))]
}

// base64Body shows the exact bytes as Base64, wrapped into rows a list builds
// only in view. It is available for text and binary bodies alike.
func (a *app) base64Body(side int, body string) {
	c := ui.Current()
	text := base64Text(&a.bodyB64[side], body)
	rows := base64Rows(text)
	if rows == 0 {
		uikit.Hint(locales.EmptyBody()).Style(s.Padding(ui.Untrack(c.Theme).Space(uikit.SpaceL)))
		return
	}
	uikit.DataListIndexed(rows, func(i int) {
		uikit.DataMeta(base64Line(text, i)).Style(s.TextColor(s.Palette.Text),
			s.Padding(c.Theme().Space(uikit.SpaceXS), c.Theme().Space(uikit.SpaceL)), s.SingleLine(true))
	}).TrackScroll(bodyScrollState(&a.base64Scroll[side])).Style(s.Grow(1))
}
