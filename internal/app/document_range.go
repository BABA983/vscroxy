package app

import (
	"iter"
	"strings"
	"unicode/utf8"
	"weak"

	"github.com/egoist/mygo/ui/editor"
)

// Each line starts at a document byte offset. MyGo displays every break
// as one LF, including lone CR. Keep the empty line after a final break.
func documentLines(text string) iter.Seq2[int, string] {
	return func(yield func(int, string) bool) {
		for base := 0; ; {
			n := strings.IndexAny(text[base:], "\r\n")
			if n < 0 {
				yield(base, text[base:])
				return
			}
			if !yield(base, text[base:base+n]) {
				return
			}
			base += n + 1
			if text[base-1] == '\r' && base < len(text) && text[base] == '\n' {
				base++
			}
		}
	}
}

func documentBoundary(text string, at int) bool {
	return at >= 0 && at <= len(text) && (at == 0 || at == len(text) ||
		utf8.RuneStart(text[at]) && !(text[at-1] == '\r' && text[at] == '\n'))
}

func editorRange(text string, start, end int) (int, int, bool) {
	if start > end || !documentBoundary(text, start) || !documentBoundary(text, end) {
		return 0, 0, false
	}
	shift := strings.Count(text[:start], "\r\n")
	return start - shift, end - shift - strings.Count(text[start:end], "\r\n"), true
}

func documentOffset(text string, caret int) (int, bool) {
	for base, line := range documentLines(text) {
		if caret <= len(line) {
			return base + caret, documentBoundary(line, caret)
		}
		caret -= len(line) + 1
	}
	return 0, false
}

// A scan can outlive the editor or an edit followed by undo. Compare both
// identity and version, even when the document bytes happen to match again.
type fieldRevision struct {
	doc     weak.Pointer[requestDocument]
	buffer  weak.Pointer[editor.Buffer]
	version uint64
	mode    string
}

func revisionOf(d *requestDocument, code string, state *editor.State) fieldRevision {
	r := fieldRevision{doc: weak.Make(d)}
	if state != nil {
		r.buffer = weak.Make(state.Buffer)
		r.version = state.Buffer.Version()
	}
	if d != nil && (searchCodeKind(code) == searchFieldRequestBody || strings.HasPrefix(code, "graphql-") || strings.HasPrefix(code, problemFieldFormPrefix)) {
		r.mode = d.bodyMode
	}
	return r
}

func (r fieldRevision) matches(d *requestDocument, code string, ref variableFieldRef, text string) bool {
	// Opening a match may mount a previously unopened editor.
	state := ref.state
	if r.buffer == (weak.Pointer[editor.Buffer]{}) {
		state = nil
	}
	return ref.text != nil && *ref.text == text && (r == (fieldRevision{}) || r == revisionOf(d, code, state)) &&
		(ref.state == nil || documentText(ref.state.Buffer) == text)
}
