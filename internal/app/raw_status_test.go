package app

import (
	"testing"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestRawBodyStatus(t *testing.T) {
	const mixed = "猫\r\n🙂\rZ\n"
	a := workspaceApp()
	d := &requestDocument{bodyMode: "Raw", composeBody: mixed}
	tt := newTester(t, func() {
		ui.Current().SetTheme(uikit.Theme(false))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.requestBodyText(d) })
	}, 780, 300)
	setLocale(t, tt, "en-US")
	tt.Frame()
	st := d.bodyEditor
	if err := tt.Click(locales.RequestBody()); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyLeft)
	for range 3 {
		tt.Key(ui.Shift, ui.KeyRight)
	}
	tt.Frame()
	check := func(text, ending string, selected int) {
		t.Helper()
		tt.Frame()
		if d.composeBody != text || documentText(st.Buffer) != text || !tt.HasExactText(ending) ||
			!tt.HasText(locales.RawDraftBytes(len(text))) || !tt.HasText(locales.RawSelectedBytes(selected)) || !tt.HasText(locales.RawPosition(2, 2)) {
			t.Fatalf("draft %q, buffer %q, status %v", d.composeBody, documentText(st.Buffer), tt.Texts())
		}
	}
	check(mixed, locales.RawMixed(), 9)
	for _, tc := range []struct {
		ending, text string
		selected     int
	}{{"LF", "猫\n🙂\nZ\n", 8}, {"CRLF", "猫\r\n🙂\r\nZ\r\n", 9}, {"CR", "猫\r🙂\rZ\r", 8}} {
		if err := pickMenu(tt, locales.RawMixed(), locales.RawConvertEnding(tc.ending)); err != nil {
			t.Fatal(err)
		}
		check(tc.text, tc.ending, tc.selected)
		tt.Key(ui.Cmd, ui.KeyZ)
		check(mixed, locales.RawMixed(), 9)
		tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
		check(tc.text, tc.ending, tc.selected)
		tt.Key(ui.Cmd, ui.KeyZ)
		check(mixed, locales.RawMixed(), 9)
	}
	tt.Resize(460, 300)
	tt.Frame()
	if tt.HasText(locales.RawPosition(2, 2)) || !tt.HasText(locales.RawSelectedBytes(9)) || !tt.HasText(locales.RawMixed()) {
		t.Fatal(tt.Texts())
	}
	d.composeHeaders = "Content-Type: application/octet-stream"
	step(tt)
	if !tt.HasText(locales.Binary()) || tt.HasText(locales.RawMixed()) {
		t.Fatal(tt.Texts())
	}
	d.composeHeaders = ""
	d.bodyTextField().replace("single")
	step(tt)
	tt.Frame()
	if !tt.HasText(locales.RawDefaultLF()) || !tt.HasText(locales.RawDraftBytes(6)) {
		t.Fatal(tt.Texts())
	}
}
