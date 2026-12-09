package app

import (
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/internal/unicodechars"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func unicodeMarkerLabel() string {
	return unicodeMarkerText + " " + locales.UnicodeHint()
}

func unicodeMarkerShown(tt *ui.Tester) bool {
	for _, text := range tt.Texts() {
		if text == unicodeMarkerLabel() {
			return true
		}
	}
	return false
}

func hoverUnicodeMarker(t *testing.T, tt *ui.Tester) {
	t.Helper()
	r, ok := tt.Find(unicodeMarkerLabel())
	if !ok {
		t.Fatalf("no marker in %q", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
}

func assertNoSecretInTip(t *testing.T, tt *ui.Tester, secret string) {
	t.Helper()
	shown := strings.Join(tt.Texts(), "\n")
	for _, part := range []string{"Bearer", secret, "secret", "ab\u200bcd"} {
		if strings.Contains(shown, part) {
			t.Fatalf("tip leaked %q: %q", part, shown)
		}
	}
}

func TestUnicodeHintsFlagCapturedHeaderWithoutChangingIt(t *testing.T) {
	value := "Bearer ab\u200bcd"
	a := workspaceApp()
	a.flows[0].respHeader.Set("X-Note", value)
	a.inspect.ready, a.inspect.tab[1] = true, resViewHeaders
	tt := newTester(t, a.view, 1280, 800)
	step(tt)
	if !unicodeMarkerShown(tt) {
		t.Fatalf("a header with U+200B was not flagged: %q", tt.Texts())
	}
	if got := a.flows[0].respHeader.Get("X-Note"); got != value {
		t.Fatalf("showing the hint changed the captured header: %q", got)
	}
	hoverUnicodeMarker(t, tt)
	if !tt.HasText(locales.UnicodeInvisible()) || !tt.HasText("⟨U+200B⟩") {
		t.Fatalf("the tip did not localise the kind or show Reveal: %q", tt.Texts())
	}

	plain := workspaceApp()
	plain.flows[0].respHeader.Set("X-Note", "Bearer abcd")
	plain.inspect.ready, plain.inspect.tab[1] = true, resViewHeaders
	plainTester := newTester(t, plain.view, 1280, 800)
	plainTester.Frame()
	if unicodeMarkerShown(plainTester) {
		t.Fatalf("an ordinary header was flagged: %q", plainTester.Texts())
	}
}

func TestUnicodeRevealSpansUseBracketlessChips(t *testing.T) {
	raw := "Bearer (ab\u200bcd)"
	highlights := unicodechars.ComputeUnicodeHighlights(raw, unicodechars.UnicodeHighlighterOptions{
		AmbiguousCharacters: true,
		InvisibleCharacters: true,
	})
	if len(highlights) != 1 {
		t.Fatalf("expected one flagged rune, got %v", highlights)
	}
	theme := uikit.Theme(false)
	spans := unicodeRevealSpans(raw, highlights, theme)
	if len(spans) != 3 {
		t.Fatalf("expected two plain runs and a chip, got %d spans", len(spans))
	}
	var shown strings.Builder
	for _, span := range spans {
		if strings.ContainsAny(span.Text, "⟨⟩") {
			t.Fatalf("a reveal span drew a bracket glyph: %q", span.Text)
		}
		shown.WriteString(span.Text)
	}
	if shown.String() != "Bearer (abU+200Bcd)" {
		t.Fatalf("visible reveal text = %q", shown.String())
	}
	chip := spans[1]
	if chip.Text != "U+200B" {
		t.Fatalf("the chip reads %q, want U+200B", chip.Text)
	}
	// A span's look is an opaque style in MyGo 1.0, so the chip's face is
	// read from the frame: a label in the warning color, smaller than the
	// value's own text, on a background that hugs it.
	paint := func(spans ...ui.Span) *image.RGBA {
		tt := ui.NewTesterWith(func() { ui.Spans(spans) }, 400, 60, ui.TesterOptions{Dark: false})
		t.Cleanup(tt.Close)
		tt.SetScale(2)
		tt.Frame()
		return tt.Image()
	}
	// painted is the box of the pixels a span painted in c.
	painted := func(im *image.RGBA, c s.Color) (image.Rectangle, bool) {
		var box image.Rectangle
		found := false
		for y := range im.Bounds().Dy() {
			for x := range im.Bounds().Dx() {
				if p := im.RGBAAt(x, y); p.R == c.R && p.G == c.G && p.B == c.B {
					here := image.Rect(x, y, x+1, y+1)
					if found {
						box = box.Union(here)
					} else {
						box, found = here, true
					}
				}
			}
		}
		return box, found
	}
	chipOnly := paint(chip)
	label, ok := painted(chipOnly, theme.Warning)
	if !ok {
		t.Fatal("the chip's label is not drawn in the warning color")
	}
	value := paint(ui.Span{Text: chip.Text, Style: s.Of(
		s.Font(uikit.FontMono), s.FontSize(uikit.Scaled(uikit.TextSmall)), s.TextColor(theme.Text))})
	valueText, ok := painted(value, theme.Text)
	if !ok {
		t.Fatal("the value's text is not drawn in the text color")
	}
	if label.Dy() >= valueText.Dy() {
		t.Fatalf("the chip is %dpx high, the value's text %dpx: the chip is not smaller", label.Dy(), valueText.Dy())
	}
	edge := chipOnly.RGBAAt(label.Min.X-2, label.Min.Y+label.Dy()/2)
	page := chipOnly.RGBAAt(chipOnly.Bounds().Dx()-1, 0)
	if edge == page {
		t.Fatal("the chip's background does not extend past its label")
	}
}

func TestUnicodeHintsFlagMaskedHeadersWithoutLeakingThem(t *testing.T) {
	secret := "Bearer ab\u200bcd-secret"
	cases := []struct {
		name  string
		setup func(*app)
	}{
		{"inspector", func(a *app) {
			a.flows[0].respHeader.Set("Authorization", secret)
			a.inspect.ready, a.inspect.tab[1] = true, resViewHeaders
		}},
		{"request editor", func(a *app) {
			openDraft(a, a.flows[0])
			d := a.requestDocument
			d.composeHeaders = "Authorization: " + secret
			d.headerFor = ""
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := workspaceApp()
			tc.setup(a)
			tt := newTester(t, a.view, 1280, 800)
			step(tt)
			if !unicodeMarkerShown(tt) {
				t.Fatalf("a masked secret with U+200B was not flagged: %q", tt.Texts())
			}
			hoverUnicodeMarker(t, tt)
			shown := strings.Join(tt.Texts(), "\n")
			for _, want := range []string{"U+200B", locales.UnicodeInvisible(), locales.UnicodeAtCharacter(10)} {
				if !strings.Contains(shown, want) {
					t.Fatalf("tip did not name %q: %q", want, shown)
				}
			}
			if strings.Contains(shown, "⟨U+") {
				t.Fatalf("a masked tip offered a revealed view: %q", shown)
			}
			assertNoSecretInTip(t, tt, secret)
		})
	}
}

func TestUnicodeHintsFlagRequestFieldAndURLWithoutChangingThem(t *testing.T) {
	a := workspaceApp()
	openDraft(a, a.flows[0])
	d := a.requestDocument
	d.composeHeaders = "X-Note: Bearer ab\u200bcd"
	d.composeURL = "https://аpple.com/projects"
	d.headerFor = ""

	tt := newTester(t, a.view, 1280, 800)
	step(tt)
	if !unicodeMarkerShown(tt) {
		t.Fatalf("the header field and URL were not flagged: %q", tt.Texts())
	}
	if d.composeHeaders != "X-Note: Bearer ab\u200bcd" || d.composeURL != "https://аpple.com/projects" {
		t.Fatalf("showing hints changed the draft: headers %q, URL %q", d.composeHeaders, d.composeURL)
	}
}

func TestUnicodeHintsUseTheAppsChineseLocale(t *testing.T) {
	a := workspaceApp()
	a.language = "zh-Hans"
	a.flows[0].reqHeader.Set("X-Note", "中文测试")
	tt := newTester(t, a.view, 1280, 800)
	setLocale(t, tt, "zh-Hans")
	tt.Frame()
	if unicodeMarkerShown(tt) {
		t.Fatalf("Chinese text was flagged under zh-Hans: %q", tt.Texts())
	}
}

// TestUnicodeHintScreenshots exports 2x captures with the same Tester/png
// pattern as the repository's snapshot tests. Set the env var to write them.
func TestUnicodeHintScreenshots(t *testing.T) {
	dir := os.Getenv("VSCROXY_UNICODE_SCREENSHOTS")
	if dir == "" {
		t.Skip("set VSCROXY_UNICODE_SCREENSHOTS to an output directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	maskedHeader := func(a *app) {
		a.flows[0].respHeader = http.Header{"Authorization": {"Bearer ab\u200bcd-secret"}}
		a.inspect.ready, a.inspect.tab[1] = true, resViewHeaders
	}
	revealedValue := "Bearer (ab\u200bcd)"
	unmaskedHeader := func(appearance string) func(*app) {
		return func(a *app) {
			a.appearance = appearance
			a.flows[0].respHeader = http.Header{"X-Note": {revealedValue}}
			a.inspect.ready, a.inspect.tab[1] = true, resViewHeaders
		}
	}
	flaggedHost := func(a *app) {
		openDraft(a, a.flows[0])
		a.requestDocument.composeURL = "https://аpple.com/projects"
	}
	queryKeys := func(a *app) {
		openDraft(a, a.flows[0])
		d := a.requestDocument
		d.composeURL = "https://api.example.com/projects?q=ab\u200bcd&tag=plain"
		d.querySource = ""
		d.composeTab = composeTabParams
	}
	scenes := []struct {
		name  string
		setup func(*app)
		act   func(*testing.T, *ui.Tester)
	}{
		{"unflagged-default", nil, nil},
		{"masked-header", maskedHeader, nil},
		{"masked-tip", maskedHeader, func(t *testing.T, tt *ui.Tester) {
			hoverUnicodeMarker(t, tt)
			if !tt.HasText("U+200B") || tt.HasText("Bearer") {
				t.Fatalf("the masked tip was not safe: %q", tt.Texts())
			}
		}},
		{"flagged-host", flaggedHost, func(t *testing.T, tt *ui.Tester) {
			hoverUnicodeMarker(t, tt)
			if !tt.HasText("U+0430") || !tt.HasText("U+0061") {
				t.Fatalf("the host tip did not name the confusable: %q", tt.Texts())
			}
		}},
		{"revealed-light", unmaskedHeader("light"), func(t *testing.T, tt *ui.Tester) {
			hoverUnicodeMarker(t, tt)
			if _, ok := tt.Find(unicodechars.Reveal(revealedValue)); !ok {
				t.Fatalf("the reveal label does not equal Reveal: %q", tt.Texts())
			}
			if !tt.HasText("(ab") || !tt.HasText("cd)") {
				t.Fatalf("the literal parentheses were lost: %q", tt.Texts())
			}
		}},
		{"revealed-dark", unmaskedHeader("dark"), func(t *testing.T, tt *ui.Tester) {
			hoverUnicodeMarker(t, tt)
			if _, ok := tt.Find(unicodechars.Reveal(revealedValue)); !ok {
				t.Fatalf("the reveal label does not equal Reveal: %q", tt.Texts())
			}
		}},
		{"query-keys", queryKeys, func(t *testing.T, tt *ui.Tester) {
			if !tt.HasText("parameter key 2") || !unicodeMarkerShown(tt) {
				t.Fatalf("the query tab did not show two keys and a flagged value: %q", tt.Texts())
			}
		}},
	}
	for _, scene := range scenes {
		t.Run(scene.name, func(t *testing.T) {
			a := workspaceApp()
			if scene.setup != nil {
				scene.setup(a)
			}
			tt := newTester(t, a.view, 1280, 800)
			setLocale(t, tt, "en-US")
			tt.SetScale(2)
			tt.Frame()
			if scene.act != nil {
				scene.act(t, tt)
			}
			file, err := os.Create(filepath.Join(dir, scene.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := png.Encode(file, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}
}
