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
	"time"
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
	pending                bool
	result                 jsonBodyResult
	answers                chan jsonBodyResult
	cancel                 context.CancelFunc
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
		a.bodyText[side] = nil
	}
	if r.pending {
		a.takeJSONAnswer(side)
		return r
	}
	if r.ready {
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
	answers := make(chan jsonBodyResult, 1)
	r.pending, r.cancel = true, cancel
	if a.win == nil {
		r.answers = answers // Tester handoff; a window uses win.Update
	}
	go guarded(func() {
		result := computeFaultTolerantBody(body)
		if ctx.Err() != nil {
			return
		}
		if a.win != nil {
			a.win.Update(func() { a.finishJSONRead(side, key, body, contentType, result) })
			return
		}
		// In a Tester there is no window to schedule the handoff. Publish
		// through the channel and ask the next build pass to take it, as the
		// protobuf reader does.
		select {
		case answers <- result:
			a.invalidate()
		case <-ctx.Done():
		}
	})
	return r
}

// takeJSONAnswer moves a worker result into app state while building a
// frame. With a window the worker's win.Update callback does this instead.
func (a *app) takeJSONAnswer(side int) {
	c := ui.Current()
	r := &a.jsonReader[side]
	if r.answers == nil {
		return
	}
	select {
	case result := <-r.answers:
		a.finishJSONRead(side, r.key, r.body, r.contentType, result)
	default:
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(50 * time.Millisecond)
	}
}

func (a *app) finishJSONRead(side int, key, body, contentType string, result jsonBodyResult) {
	r := &a.jsonReader[side]
	if r.key != key || r.body != body || r.contentType != contentType {
		return // the flow or body changed while the worker was reading
	}
	r.pending, r.ready, r.result = false, true, result
	r.answers, r.cancel = nil, nil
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
	var out []jsonRow
	var walk func(nodes []*jsonNode, depth int)
	walk = func(nodes []*jsonNode, depth int) {
		for _, n := range nodes {
			if len(n.children) > 0 {
				walk(n.children, depth+1)
				continue
			}
			if strings.Contains(strings.ToLower(nodePath(n)+" "+n.value), strings.ToLower(query)) {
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

// protobufReadElsewhere says this side must not draw the shared reader. The
// pane that owns it is named, so the other side still says where to read.
func (a *app) protobufReadElsewhere(side int) bool {
	c := ui.Current()
	if a.protoOwner == side {
		return false
	}
	if a.protoOwner >= 0 {
		name := "response"
		if a.protoOwner == 1 {
			name = "request"
		}
		uikit.Hint(locales.ProtobufReadInPane(name)).Padding(c.Theme().Space(uikit.SpaceXL))
	}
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
	h := p.readerHeight
	scroll := ui.ScrollView().Label(locales.ProtobufReader()).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	scroll.Children(func() {
		// TODO(mygo 1.0): .Height(max(h, 320)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Padding(c.Theme().Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Height(max(h, 320)), s.Padding(0, 0, c.Theme().Space(uikit.SpaceM), 0)).Children(func() {
			a.protobuf.view(a, f, side)
		})
	})
	if bh := scroll.Bounds().H; bh > 0 {
		if bh != h {
			p.readerHeight = bh
			// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
			c.Invalidate()
		}
	} else if h == 0 && !p.readerAsked {
		p.readerAsked = true
		c.Invalidate()
	}
}

// emptyResponseBody reports a response that carried no bytes, when its method
// or status does not already explain the absence: a HEAD answer, 204 and 304
// have their own reason line.
func emptyResponseBody(method string, status int, body, file string, size int) bool {
	return body == "" && file == "" && size == 0 &&
		method != "HEAD" && status != 204 && status != 304
}

// captureBodyMissing is emptyResponseBody for a captured exchange.
func captureBodyMissing(f flow) bool {
	return emptyResponseBody(f.method, f.status, f.resBody, f.resFile, f.resSize)
}

// emptyBodyHint says a response carried no bytes, 24 points under the body
// row's top, instead of opening an editor on a single empty line.
func emptyBodyHint(t *ui.Theme) {
	// TODO(mygo 1.0): .Padding(t.Space(uikit.Space2XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Padding(t.Space(uikit.Space2XL), 0, 0, 0), s.Align(s.Center)).Children(func() {
		uikit.Hint(locales.ThisResponseHasNoBody())
	})
}

func (a *app) bodySideView(f flow, side int) {
	c := ui.Current()
	t := c.Theme()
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
	if key != a.protoFor[side] {
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
		return // rebuild the chosen side before parsing or copying its bytes
	}
	if notice := strings.TrimSpace(a.bodyNotice[side]); notice != "" {
		uikit.Tip(uikit.Caption(notice).TextColor(s.Palette.Warning).Background(s.Palette.Warning.Alpha(0.12)).
			Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)).FillWidth(), notice)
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
		switch {
		case a.bodyNotice[side] != "":
			uikit.Hint(locales.NoBodyBytes()).Padding(t.Space(uikit.SpaceXL))
		case side == 0 && (f.method == "HEAD" || f.status == 204 || f.status == 304):
			uikit.Hint(locales.NoResponseBodyExpected(f.method, strconv.Itoa(f.status))).Padding(t.Space(uikit.SpaceXL))
		case side == 0:
			emptyBodyHint(t)
		default:
			uikit.Hint(locales.EmptyBody()).Padding(t.Space(uikit.SpaceXL))
		}
		return
	}
	if mode == bodyModeJSON || mode == bodyModeHex {
		placeholder := locales.FilterJSONPaths()
		if mode == bodyModeHex {
			placeholder = locales.FilterHexRows()
		}
		uikit.Tip(uikit.Input(&a.bodyQuery[side]).Label(locales.SearchBody()).Placeholder(placeholder), placeholder).
			Height(uikit.HeightRow).Radius(uikit.RadiusControl).Margin(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM)).FillWidth()
	}
	switch mode {
	case bodyModeJSON:
		reader := a.jsonReaderFor(side, key, shown, f.contentType(side == 0))
		if !reader.ready {
			a.prettyBody(&a.jsonCrumbs[side], key, shown, side, reader)
			return
		}
		if len(reader.result.tree.roots) == 0 {
			uikit.Meta(locales.BodyIsNotJsonShowing()).Padding(t.Space(uikit.SpaceL))
			a.prettyBody(&a.jsonCrumbs[side], key, shown, side, reader)
			return
		}
		a.jsonBody(side)
	case bodyModeHex:
		a.hexBody(body, side)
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
			a.prettyBody(&a.jsonCrumbs[side], key, shown, side, a.jsonReaderFor(side, key, shown, f.contentType(side == 0)))
		}
	}
}

// previewBody shows a body the way it is meant to be seen: an image at its
// size, or HTML as rich text.
func (a *app) previewBody(f flow, body string, side int) {
	c := ui.Current()
	t := c.Theme()
	ct := f.contentType(side == 0)
	key := fmt.Sprintf("%d:%d", f.id, side)
	switch {
	case strings.HasPrefix(ct, "image/"):
		a.imagePreview(key, body, side)
	case ct == "text/html" || ct == "application/xhtml+xml":
		a.htmlPreview(key, body, side)
	default:
		uikit.Hint(locales.NoPreviewFor(cmp.Or(ct, "this body"))).Padding(t.Space(uikit.SpaceXL))
		if uikit.SecondaryButton(locales.ShowAsText()).Margin(0, t.Space(uikit.SpaceL)).Clicked() {
			a.bodyMode[side] = bodyModePretty
		}
		if uikit.SecondaryButton(locales.ShowAsHex()).Margin(0, t.Space(uikit.SpaceL)).Clicked() {
			a.bodyMode[side] = bodyModeHex
		}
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
	t := c.Theme()
	if problem != "" {
		uikit.Hint(problem).Padding(t.Space(uikit.SpaceXL))
		if uikit.SecondaryButton(locales.ShowAsText()).Margin(0, t.Space(uikit.SpaceL)).Clicked() && onText != nil {
			onText()
		}
		if uikit.SecondaryButton(locales.ShowAsHex()).Margin(0, t.Space(uikit.SpaceL)).Clicked() && onHex != nil {
			onHex()
		}
		return
	}
	if bmp == nil {
		return
	}
	w, h := bmp.Size()
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.MinHeight(s.Percent(100)), s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Center), s.Padding(t.Space(uikit.SpaceXL)), s.Gap(t.Space(uikit.SpaceM))).Children(func() {
			uikit.Meta(fmt.Sprintf("%d × %d px", w, h)).FontFeatures("tnum")
			// Natural size, scaled down only as far as the pane needs.
			// TODO(mygo 1.0): .AspectRatio(float32(w) / float32(h)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.AspectRatio(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
	t := c.Theme()
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL))).Children(func() {
		richtext.EditorBase(a.htmlDoc[side], richtext.EditorOptions{ReadOnly: true,
			OnLink: func(raw string) { a.openCapturedLink(raw) }}).Grow(1)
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

func (a *app) prettyBody(crumbs *jsonBreadcrumbs, key, body string, side int, json *jsonReader) {
	c := ui.Current()
	if json != nil && json.ready && json.result.tree.stop != "" {
		t := c.Theme()
		uikit.Meta(json.result.tree.stop).Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM))
	}
	view := a.bodyText[side]
	if view == nil {
		text, isJSON := prettyBodyText(body, json)
		buf := editor.NewBuffer(text)
		if isJSON {
			buf.SetLanguage(editor.LanguageNamed("json"))
		}
		view = &editor.State{Buffer: buf, ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.BodyText(),
			RenderFindBar: func(bar ui.Element, find *editor.FindBar) { a.bodyFindBar(bar, find, side) }}
		a.bodyText[side] = view
	}
	view.Font = ui.Font{Family: uikit.FontMono, Size: uikit.TextBody}
	view.SoftWrap = !a.bodyNoWrap[side]
	view.Theme = uikit.EditorThemeFor(c.Theme(), view.Focused())
	var provided jsonCrumbSource
	if json != nil && json.ready && json.result.crumbRoot != nil {
		provided = jsonCrumbSource{root: json.result.crumbRoot, text: json.result.crumbText}
	}
	a.bodyMenu(view, crumbs, key, provided)
	a.jsonPathBar(crumbs, key, view, func() { a.bodyReader[side].Focus() }, provided)
	a.outlineEditor(view, outlineTarget{key: key, kind: outlineJSON,
		crumbs: crumbs, crumb: provided, focus: func() { a.bodyReader[side].Focus() }}, func() {
		editor.View(view).Bind(&a.bodyReader[side]).FillWidth().Grow(1)
	})
}

// Keep the library's search semantics, with controls that fit a side inspector.
func (a *app) bodyFindBar(bar ui.Element, find *editor.FindBar, side int) {
	c := ui.Current()
	state := &a.bodyFind[side]
	bar.Bind(&state.handle)
	state.find = find
	t := c.Theme()
	bar.Row().Gap(t.Space(uikit.SpaceS)).Padding(t.Space(uikit.SpaceS)).AlignItems(s.Center).Background(uikit.Colors(t).Window).Border(1, s.Palette.Border).Radius(uikit.RadiusControl)
	bar.Children(func() {
		// The query and its three options share one field, as in VS Code.
		queryField, query := uikit.FindField(find.Query(), locales.SearchBody(), locales.FindInBody(), findToggles(state)...)
		queryField.Width(uikit.WidthWide).Shrink(1)
		bindFindOptionKeys(query, state)
		find.QueryInput(query)
		uikit.Meta(find.Status()).FontFeatures("tnum").MinWidth(40).Role(ui.RoleStatus)
		if uikit.IconButton(locales.PreviousBodyMatch(), locales.PreviousMatchShiftEnter(), lucide.ArrowUp()).KeepFocus().Clicked() {
			find.Previous()
		}
		if uikit.IconButton(locales.NextBodyMatch(), locales.NextMatchEnter(), lucide.ArrowDown()).KeepFocus().Clicked() {
			find.Next()
		}
		if uikit.IconButton(locales.CloseBodySearch(), locales.CloseSearchEsc(), lucide.X()).KeepFocus().Clicked() {
			find.Close()
		}
		if err := find.Err(); err != nil {
			uikit.ErrorText(err.Error()).Shrink(1)
		}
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
		a.formattedCode[side] = &editor.State{Buffer: buf, ReadOnly: true, NoScrollPastEnd: true, SoftWrap: true, Label: locales.FormattedBody()}
	}
	a.formattedCode[side].Font = ui.Font{Family: uikit.FontMono, Size: uikit.TextBody}
	a.formattedCode[side].Theme = uikit.EditorThemeFor(c.Theme(), a.formattedCode[side].Focused())
	editor.View(a.formattedCode[side]).Grow(1)
}

// markdownBody renders a Markdown body as rich text.
func (a *app) markdownBody(f flow, body string, side int) {
	c := ui.Current()
	key := fmt.Sprintf("%d:%d", f.id, side)
	if a.markdownFor[side] != key {
		a.markdownFor[side] = key
		a.markdownDoc[side] = richtext.NewDocument(richtext.ParseMarkdown(body))
	}
	t := c.Theme()
	// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(t.Space(uikit.SpaceM), t.Space(uikit.SpaceL))).Children(func() {
		richtext.EditorBase(a.markdownDoc[side], richtext.EditorOptions{ReadOnly: true,
			OnLink: func(raw string) { a.openCapturedLink(raw) }}).Grow(1)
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
		uikit.Hint(locales.NoMergeableStream()).Padding(c.Theme().Space(uikit.SpaceXL))
		return
	}
	a.mergedText[side].Font = ui.Font{Family: uikit.FontMono, Size: uikit.TextBody}
	a.mergedText[side].Theme = uikit.EditorThemeFor(c.Theme(), a.mergedText[side].Focused())
	editor.View(a.mergedText[side]).Grow(1)
}

func (a *app) jsonBody(side int) {
	c := ui.Current()
	t := c.Theme()
	theme := uikit.EditorTheme(t)
	if stop := a.jsonTrees[side].stop; stop != "" {
		uikit.Meta(stop).Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceM))
	}
	var rows []jsonRow
	if a.bodyQuery[side] != "" {
		rows = matchingJSON(a.jsonTrees[side].roots, a.bodyQuery[side])
	} else {
		rows = a.visibleJSON(side)
	}
	if len(rows) == 0 {
		uikit.Hint(locales.NoMatches()).Padding(t.Space(uikit.SpaceXL))
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.paneWidth() < 620 {
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinHeight(80)).Children(func() { a.jsonTree(side, rows, theme, t) })
			ui.Box().Style(s.Height(200), s.Width(s.Fill)).Children(func() { a.jsonQueryPanel(side) })
		})
		return
	}
	ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			a.jsonTree(side, rows, theme, t)
		})
		a.jsonQueryPanel(side)
	})
}

// jsonTree draws the visible JSON rows, using the same editor token colors
// that Pretty gives the same values: strings in the string ink, numbers,
// booleans and null in the constant ink.
func (a *app) jsonTree(side int, rows []jsonRow, theme *editor.Theme, t *ui.Theme) {
	keyColor := theme.Tokens[editor.TokenProperty].Color
	stringColor := theme.Tokens[editor.TokenString].Color
	constantColor := theme.Tokens[editor.TokenConstant].Color
	// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
	ui.List(&a.jsonScroll[side], len(rows), func(i int) {
		row := rows[i]
		// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Padding(t.Space(uikit.SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Gap(t.Space(uikit.SpaceM)), s.Padding(0, t.Space(uikit.SpaceL)), s.MinHeight(uikit.HeightRow), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): .Width(float32(row.depth) * 16) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(float32(row.depth) * 16))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(row.node.children) > 0 && a.bodyQuery[side] == "" {
				expanded := a.jsonExpanded[side][row.node.id]
				arrow, action := "▸", locales.ExpandAction()
				if expanded {
					arrow, action = "▾", locales.CollapseAction()
				}
				label := locales.ToggleJSON(action, []string{locales.SideResponse(), locales.SideRequest()}[side], nodePath(row.node))
				if uikit.Tip(uikit.SecondaryButton(arrow).Label(label), label).Expanded(expanded).Size(uikit.HeightRow, uikit.HeightRow).Padding(0).Clicked() {
					a.jsonExpanded[side][row.node.id] = !expanded
				}
			} else {
				ui.Box().Style(s.Width(uikit.HeightRow))
			}
			if row.node.key != "" {
				name := row.node.key
				if a.jsonTrees[side].ndjson && row.depth == 0 {
					if line, err := strconv.Atoi(name); err == nil {
						name = locales.JsonLineRecord(line)
					}
				}
				uikit.Tip(uikit.DataBody(name).TextColor(keyColor).SingleLine(), nodePath(row.node))
				uikit.Hint(":")
			}
			switch row.node.kind {
			case "object":
				uikit.Hint(fmt.Sprintf("{%d}", len(row.node.children))).FontFeatures("tnum")
			case "array":
				uikit.Hint(fmt.Sprintf("[%d]", len(row.node.children))).FontFeatures("tnum")
			default:
				valueColor := constantColor
				if row.node.kind == "string" {
					valueColor = stringColor
				}
				uikit.DataBody(row.node.value).TextColor(valueColor).SingleLine()
			}
		})
	}).Style(s.Grow(1))
}

func (a *app) hexBody(body string, side int) {
	c := ui.Current()
	t := c.Theme()
	rows := hexRows(body, a.bodyQuery[side])
	if len(rows) == 0 {
		uikit.Hint(locales.NoMatches()).Padding(t.Space(uikit.SpaceXL))
		return
	}
	// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
	ui.List(&a.hexScroll[side], len(rows), func(i int) {
		uikit.DataMeta(hexLine(body, rows[i])).TextColor(s.Palette.Text).
			Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL)).SingleLine()
	}).Style(s.Grow(1))
}

// binaryBodyLine says what a binary body is before its hex view or image
// preview: its size, its content type, and, for an undecoded response, the
// encoding that was not undone. It also saves the exact bytes, which is what
// the viewer is showing.
func (a *app) binaryBodyLine(f flow, side int, body string) {
	c := ui.Current()
	t := c.Theme()
	size, contentType := len(body), f.bodyContentType(side == 0)
	if side == 0 {
		size = max(f.resSize, size)
	} else {
		size = max(f.reqSize, size)
	}
	// TODO(mygo 1.0): .Gap(t.Space(uikit.SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(uikit.SpaceM))).
		Padding(t.Space(uikit.SpaceXS), t.Space(uikit.SpaceL), t.Space(uikit.SpaceS)).Children(func() {
		uikit.Meta(locales.BinaryBodySummary(size, cmp.Or(contentType, locales.BinaryBodyUnknownContentType()))).
			TextColor(s.Palette.TextMuted).SingleLine().Shrink(1)
		ui.Spacer()
		if side == 0 && uikit.CompactButton(locales.SaveBody()).Clicked() {
			a.saveResponseBody(capture.Flow{Status: f.status, ResponseBody: f.resBody,
				ResponseBodyFile: f.resFile, ResponseBodySize: f.resSize, ResponseBodyError: f.resError})
		}
	})
	if side == 0 && f.resBinary {
		if encoding := f.respHeader.Get("Content-Encoding"); encoding != "" {
			uikit.Hint(locales.BinaryBodyEncodingUndecoded(encoding)).
				Padding(0, t.Space(uikit.SpaceL), t.Space(uikit.SpaceS))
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
		uikit.Hint(locales.EmptyBody()).Padding(c.Theme().Space(uikit.SpaceL))
		return
	}
	// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
	ui.List(&a.base64Scroll[side], rows, func(i int) {
		uikit.DataMeta(base64Line(text, i)).TextColor(s.Palette.Text).
			Padding(c.Theme().Space(uikit.SpaceXS), c.Theme().Space(uikit.SpaceL)).SingleLine()
	}).Style(s.Grow(1))
}
