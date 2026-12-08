package app

import (
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// findTarget is one set of find options: the three toggles the body's find
// bar and the Search view share. The body's values live in editor.FindBar;
// the Search view owns its own. Toggling, the Alt+C/W/R keys and the compact
// controls are implemented once here, so a key has one owner and one meaning.
type findTarget interface {
	caseOption() *ui.Signal[bool]
	wordOption() *ui.Signal[bool]
	regexpOption() *ui.Signal[bool]
}

// flip turns one option of a find target on or off.
func flipFindOption(option *ui.Signal[bool]) {
	option.Set(!option.Peek())
	ui.Flush()
	changed()
}

func toggleFindCase(target findTarget) {
	if target == nil {
		return
	}
	flipFindOption(target.caseOption())
}

func toggleFindWord(target findTarget) {
	if target == nil {
		return
	}
	flipFindOption(target.wordOption())
}

func toggleFindRegexp(target findTarget) {
	if target == nil {
		return
	}
	flipFindOption(target.regexpOption())
}

// bindFindOptionKeys lets Alt+C/W/R reach the options while typing in a find
// field. The field takes the keydown itself: MyGo 1.0 offers it to the focus
// before the window's shortcuts, so claiming it there keeps the shared
// command from toggling a second time, and on macOS keeps the input method
// from typing the Option character instead.
func bindFindOptionKeys(query ui.Element, target findTarget) {
	query.OnKey(func(ev ui.KeyEvent) bool {
		if ev.Mods != ui.Alt {
			return false
		}
		switch {
		case ev.Key == ui.KeyC || ev.Code == ui.CodeKeyC:
			toggleFindCase(target)
		case ev.Key == ui.KeyW || ev.Code == ui.CodeKeyW:
			toggleFindWord(target)
		case ev.Key == ui.KeyR || ev.Code == ui.CodeKeyR:
			toggleFindRegexp(target)
		default:
			return false
		}
		return true
	})
}

// findToggles are the three compact switches the body's find bar and the
// Search view share, with the same registry commands behind their shortcuts.
func findToggles(target findTarget) []uikit.FindToggle {
	return []uikit.FindToggle{
		{On: target.caseOption(), Label: locales.FindMatchCase(), Tip: locales.FindMatchCaseTip(), Icon: lucide.CaseSensitive(), Key: ui.KeyC, Shortcut: "C"},
		{On: target.wordOption(), Label: locales.FindMatchWholeWord(), Tip: locales.FindMatchWholeWordTip(), Icon: lucide.WholeWord(), Key: ui.KeyW, Shortcut: "W"},
		{On: target.regexpOption(), Label: locales.FindUseRegexp(), Tip: locales.FindUseRegexpTip(), Icon: lucide.Regex(), Key: ui.KeyR, Shortcut: "R"},
	}
}

// bodyFindState is the find bar of one body pane, kept across builds so the
// command registry can tell whether a find shortcut belongs to the focused
// bar. The bar keeps its element here as it is shown.
type bodyFindState struct {
	handle ui.Element
	find   *editor.FindBar
}

func (s *bodyFindState) caseOption() *ui.Signal[bool]   { return s.find.CaseSensitive() }
func (s *bodyFindState) wordOption() *ui.Signal[bool]   { return s.find.WholeWord() }
func (s *bodyFindState) regexpOption() *ui.Signal[bool] { return s.find.Regexp() }
