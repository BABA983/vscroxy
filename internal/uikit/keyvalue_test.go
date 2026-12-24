package uikit

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A grid cell is cut where the text it draws stops fitting, not where the
// same text in another font would: a value that fits is shown whole.
func TestCutTextMeasuresTheFontACellDraws(t *testing.T) {
	const text = "application/json; charset=utf-8, text/html"
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(Theme(false))
		ui.Row().Children(func() {
			ui.Text(text).Style(s.FontSize(Scaled(TextSmall)), s.SingleLine(true), s.NoShrink(true))
		})
	}, 600, 60)
	defer tt.Close()
	drawn, ok := tt.Find(text)
	if !ok {
		t.Fatal("the text is missing")
	}
	if cut := cutText(text, drawn.W+1); cut.truncated {
		t.Errorf("text drawn %.1f wide is cut in %.1f", drawn.W, drawn.W+1)
	}
	if cut := cutText(text, drawn.W-2); !cut.truncated {
		t.Errorf("text drawn %.1f wide is not cut in %.1f", drawn.W, drawn.W-2)
	}
}
