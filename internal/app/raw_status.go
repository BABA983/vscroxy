package app

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// Only mixed documents need an index of breaks that cost an extra byte
// in the draft. Record their LF offsets once per changed body.
func mixedBreaks(text string) []int {
	var offsets []int
	for i := 0; ; {
		j := strings.Index(text[i:], "\r\n")
		if j < 0 {
			return offsets
		}
		offsets = append(offsets, i+j-len(offsets))
		i += j + 2
	}
}

func rawSelectedBytes(st *editor.State, crlf []int) int {
	snap := st.Buffer.Snapshot()
	uniformCRLF := !st.Buffer.MixedLineEndings() && st.Buffer.LineEnding() == "\r\n"
	n := 0
	for _, sel := range st.Selections() {
		lo, hi := min(sel.Anchor, sel.Head), max(sel.Anchor, sel.Head)
		n += hi - lo
		if uniformCRLF {
			n += snap.LineOf(hi) - snap.LineOf(lo)
		} else if len(crlf) != 0 {
			start, _ := slices.BinarySearch(crlf, lo)
			end, _ := slices.BinarySearch(crlf, hi)
			n += end - start
		}
	}
	return n
}

func (a *app) rawBodyStatus(d *requestDocument, focus *ui.Element) {
	st := d.bodyEditor
	buf := st.Buffer
	body := seeing(func() string { return d.composeBody })
	headers := seeing(func() string { return d.composeHeaders })
	binaryType := ui.NewMemo(func() bool {
		headers.Get()
		return inspect.BinaryContentType(draftContentType(d))
	})
	binary := ui.NewMemo(func() bool {
		text := body.Get()
		return !utf8.ValidString(text) || strings.ContainsRune(text, 0)
	})
	crlf := ui.NewMemoFunc(func() []int {
		text := body.Get()
		if buf.MixedLineEndings() {
			return mixedBreaks(text)
		}
		return nil
	}, slices.Equal[[]int])
	bar := ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(ui.Untrack(ui.Current().Theme).Space(uikit.SpaceM)))
	size := a.workbench.layoutSize(bar.Size())
	bar.Children(func() {
		encoding := uikit.Meta(func() string {
			if binary.Get() || binaryType.Get() {
				return locales.Binary()
			}
			return locales.RawEncoding()
		}).Style(s.SingleLine(true), s.MinWidth(0))
		uikit.Tip(encoding, func() string {
			if binary.Get() || binaryType.Get() {
				return ""
			}
			return locales.RawEncodingHint()
		})
		ui.Box().Style(s.Grow(1))
		ui.DynamicOn(func() bool { return size.Get().Width >= uikit.Scaled(540) }, func(wide bool) {
			if wide {
				uikit.Meta(func() string {
					pos := st.CursorPos()
					end := st.Cursor()
					// A minified body can be one long line. Don't copy it on every cursor move.
					column := 1
					buf.Snapshot().Chunks(end-pos.Col, end, func(chunk string) bool {
						column += utf8.RuneCountInString(chunk)
						return true
					})
					return locales.RawPosition(pos.Line+1, column)
				}).Style(s.SingleLine(true))
			}
		})
		ui.DynamicOn(func() int {
			if size.Get().Width < uikit.Scaled(410) || binary.Get() || binaryType.Get() {
				return 0
			}
			return rawSelectedBytes(st, crlf.Get())
		}, func(n int) {
			if n > 0 {
				uikit.Meta(locales.RawSelectedBytes(n)).Style(s.SingleLine(true))
			}
		})
		uikit.Meta(func() string { return locales.RawDraftBytes(len(body.Get())) }).Style(s.SingleLine(true), s.NoShrink(true))
		ui.DynamicOn(func() bool { return binary.Get() || binaryType.Get() }, func(isBinary bool) {
			if isBinary {
				return
			}
			uikit.ToolbarSelectSmallIcon(func() string {
				st.Version()
				switch {
				case buf.LineCount() == 1:
					return locales.RawDefaultLF()
				case buf.MixedLineEndings():
					return locales.RawMixed()
				case buf.LineEnding() == "\r\n":
					return "CRLF"
				case buf.LineEnding() == "\r":
					return "CR"
				default:
					return "LF"
				}
			}, nil, func(m *ui.Menu) {
				for _, ending := range []struct{ name, text string }{{"LF", "\n"}, {"CRLF", "\r\n"}, {"CR", "\r"}} {
					m.Item(locales.RawConvertEnding(ending.name)).Disabled(!buf.MixedLineEndings() && buf.LineEnding() == ending.text).OnClick(func() {
						if st != d.bodyEditor || st.ReadOnly || binary.Get() || binaryType.Get() {
							return
						}
						text := strings.ReplaceAll(buf.String(), "\n", ending.text)
						replaceDocument(buf, text)
						focus.Focus()
					})
				}
			}).Disabled(func() bool { st.Version(); return st.ReadOnly || buf.LineCount() == 1 })
		})
	})
}
