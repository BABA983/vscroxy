package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// A request owns each buffer even while its pane is hidden. Resolve these
// references on demand so a reopened copy never writes through the old one.
type requestText struct {
	document   *requestDocument
	text, seen *string
	state      **editor.State
	read       **ui.Signal[string]
}

func (d *requestDocument) bodyTextField() requestText {
	return requestText{d, &d.composeBody, &d.bodyFor, &d.bodyEditor, &d.bodyText}
}

func (d *requestDocument) scriptText(post bool) requestText {
	if post {
		return requestText{d, &d.composePost, &d.postFor, &d.postEditor, &d.postText}
	}
	return requestText{d, &d.composePre, &d.preFor, &d.preEditor, &d.preText}
}

func (f requestText) observe() ui.Reader[string] {
	if *f.read == nil {
		*f.read = ui.NewSignal(*f.text)
	}
	return *f.read
}

// An external replacement is one undo step. Edits already in the buffer
// (typing, snippets, rename, undo) only need to commit their resulting text.
func (f requestText) replace(value string) {
	if st := *f.state; st != nil && documentText(st.Buffer) != value {
		replaceDocument(st.Buffer, value)
	}
	f.commit(value)
}

func (f requestText) commit(value string) {
	*f.seen = value
	if *f.text == value {
		return
	}
	*f.text = value
	if sig := *f.read; sig != nil {
		sig.Set(value)
	}
}

func (f requestText) editor(label, language string) *editor.State {
	if *f.state == nil {
		buf := editor.NewBuffer(*f.text)
		if language != "" {
			buf.SetLanguage(editor.LanguageNamed(language))
		}
		*f.state = &editor.State{Buffer: buf, NoScrollPastEnd: true, SoftWrap: true, Label: label}
		*f.seen = *f.text
	}
	st := *f.state
	ui.Watch(st.Version, func(_, _ uint64) {
		if *f.state != st {
			return
		}
		if value := documentText(st.Buffer); value != *f.text {
			f.commit(value)
			currentUpdates().publishChange(f.document)
		}
	})
	return st
}
