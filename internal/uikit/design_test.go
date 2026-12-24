package uikit

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui/editor"
)

// The drawings in design/ take every color and size from design/tokens. These
// tests hold those files to the values the app draws, in both directions: a
// changed value, a role with no token and a token with no role all fail.

var (
	tokenGroup = regexp.MustCompile(`(?ms)^export ([\w-]+) = tokens[^{]*\{\n(.*?)^\}`)
	tokenEntry = regexp.MustCompile(`(?m)^  ([\w-]+): (.+?),?$`)
	rgbToken   = regexp.MustCompile(`^rgb\(([\d.]+)%, ([\d.]+)%, ([\d.]+)%(?:, ([\d.]+)%)?\)$`)
	washToken  = regexp.MustCompile(`^opacity\(([\w-]+), ([\d.]+)%\)$`)
)

// designTokens reads one token file as its groups' names and raw values.
func designTokens(t *testing.T, file string) map[string]map[string]string {
	t.Helper()
	source, err := os.ReadFile(filepath.Join("..", "..", "design", "tokens", file))
	if err != nil {
		t.Fatal(err)
	}
	groups := map[string]map[string]string{}
	for _, group := range tokenGroup.FindAllStringSubmatch(string(source), -1) {
		values := map[string]string{}
		for _, entry := range tokenEntry.FindAllStringSubmatch(group[2], -1) {
			values[entry[1]] = entry[2]
		}
		groups[group[1]] = values
	}
	return groups
}

// tokenColor resolves a token to its red, green, blue and alpha bytes.
func tokenColor(t *testing.T, tokens map[string]string, name string) [4]uint8 {
	t.Helper()
	channel := func(percent string) uint8 {
		v, err := strconv.ParseFloat(percent, 64)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return uint8(math.Round(v * 255 / 100))
	}
	raw, ok := tokens[name]
	if !ok {
		t.Fatalf("no color token %q", name)
	}
	if m := rgbToken.FindStringSubmatch(raw); m != nil {
		c := [4]uint8{channel(m[1]), channel(m[2]), channel(m[3]), 255}
		if m[4] != "" {
			c[3] = channel(m[4])
		}
		return c
	}
	if m := washToken.FindStringSubmatch(raw); m != nil {
		c := tokenColor(t, tokens, m[1])
		c[3] = channel(m[2]) // every ink a wash is laid from is opaque
		return c
	}
	if _, ok := tokens[raw]; ok {
		return tokenColor(t, tokens, raw)
	}
	t.Fatalf("%s: cannot read %q", name, raw)
	return [4]uint8{}
}

// kebab spells a Go name as its token: MutedForeground is muted-foreground.
func kebab(name string) string {
	var b strings.Builder
	for i, r := range name {
		if unicode.IsUpper(r) && i > 0 {
			b.WriteByte('-')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// drawnShadow is how much of a shadow layer's written alpha the app draws at
// its center; the drawings hold the drawn strength.
const drawnShadow = 0.63

func TestDesignColorsMatchTheKit(t *testing.T) {
	for _, theme := range []struct {
		file, group string
		dark        bool
	}{{"colors.elyx", "colors", false}, {"colors.dark.elyx", "dark-colors", true}} {
		t.Run(theme.file, func(t *testing.T) {
			side := func(c mygostyle.Color) mygostyle.Color {
				light, dark, ok := c.Pair()
				if !ok {
					return c
				}
				strength := float32(c.A) / 255
				if theme.dark {
					return dark.Alpha(strength)
				}
				return light.Alpha(strength)
			}
			shadow := func(layer shadowLayer, drawn float32) mygostyle.Color {
				c := layer.light
				if theme.dark {
					c = layer.dark
				}
				return c.Alpha(drawn)
			}
			mygo := Theme(theme.dark)
			code := editor.DefaultTheme(mygo) // EditorTheme keeps these
			knob := P.PrimaryForeground       // Switch draws it white on Dark
			if theme.dark {
				knob = mygostyle.RGB(255, 255, 255)
			}
			want := map[string]mygostyle.Color{
				"wash-hover":          WashHover,
				"wash-chosen-dim":     WashChosenDim,
				"wash-chosen":         WashChosen,
				"wash-divider":        WashDivider,
				"wash-hit":            WashHit,
				"wash-brush":          WashBrush,
				"edge-field":          EdgeField,
				"edge-toggle":         EdgeToggle,
				"edge-quiet":          EdgeQuiet,
				"edge-on-primary":     EdgeOnPrimary,
				"outline-check-edge":  EdgeStatus(P.MutedForeground),
				"danger-hover":        destructiveHover,
				"danger-pressed":      destructivePressed,
				"switch-off":          P.MutedForeground.Alpha(switchOff),
				"switch-knob-on":      knob,
				"scroll-thumb":        mygo.ScrollbarStyle.Thumb,
				"scroll-thumb-hover":  mygo.ScrollbarStyle.Hover,
				"scroll-thumb-active": mygo.ScrollbarStyle.Active,
				"editor-error":        code.Error,
				"editor-warning":      code.Warning,
				"shadow-ring":         shadow(ShadowPopover.layers[0], 1),
				"shadow-kbd-ring":     shadow(ShadowKbd.layers[0], 1),
				"shadow-layer":        shadow(ShadowPopover.layers[1], drawnShadow),
				"shadow-menu-near":    shadow(ShadowMenu.layers[1], drawnShadow),
				"shadow-menu-far":     shadow(ShadowMenu.layers[2], drawnShadow),
			}
			roles := reflect.ValueOf(P)
			for i := range roles.NumField() {
				want[kebab(roles.Type().Field(i).Name)] = roles.Field(i).Interface().(mygostyle.Color)
			}
			tokens := designTokens(t, theme.file)[theme.group]
			for name, color := range want {
				if _, ok := tokens[name]; !ok {
					t.Errorf("design/tokens/%s has no %s", theme.file, name)
					continue
				}
				c := side(color)
				if got, want := tokenColor(t, tokens, name), [4]uint8{c.R, c.G, c.B, c.A}; got != want {
					t.Errorf("%s = rgba%v, the kit draws rgba%v", name, got, want)
				}
			}
			for name := range tokens {
				if _, ok := want[name]; !ok {
					t.Errorf("%s names no color of the kit", name)
				}
			}
		})
	}
}

func TestDesignSizesMatchTheKit(t *testing.T) {
	const grid = SpaceGrid
	want := map[string]map[string]float64{
		"type-sizes": {
			"segment-fill": TextMeta - 1, "method-tag": MethodTagSize, "meta": TextMeta, "data": TextData, "small": TextSmall,
			"body": TextBody, "palette-row": CommandPaletteRowSize, "title": TextTitle, "display": TextDisplay,
		},
		"line-heights": {"body": LineBody, "prose": LineProse, "title": LineTitle, "display": LineDisplay},
		"space": {
			"hair": SpaceHair * grid, "xs": SpaceXS * grid, "s": SpaceS * grid, "m": SpaceM * grid, "compact": SpaceCompact * grid,
			"l": SpaceL * grid, "xl": SpaceXL * grid, "xxl": SpaceXXL * grid, "xl-2": Space2XL * grid, "xl-3": Space3XL * grid,
		},
		"insets": {
			"control": ControlPaddingX, "control-small": ControlPaddingXSmall, "panel": PanelPadding, "page-icon": PageIconInset, "popover": PopoverPadding,
			"dialog": DialogPadding, "tip-x": TipPaddingX, "tip-y": TipPaddingY, "toast-x": ToastPaddingX, "toast-y": ToastPaddingY,
			"card-tip": CardTipPaddingX, "card-x": CardPaddingX, "card-row-y": CardRowPaddingY, "row-action": RowActionInset, "window-margin": WindowMargin,
		},
		"heights": {
			"bar": HeightBar, "tabs": HeightTabs, "document-tabs": HeightDocumentTabs, "page-row": HeightPageRow, "status": HeightStatus, "footer": HeightFooter, "control": HeightControl,
			"control-small": HeightControlSmall, "badge": HeightBadge, "chip": HeightChip, "row": HeightRow, "grid-row": HeightGridRow,
			"row-action": HeightRowAction, "search-field": HeightSearchField, "menu-row": MenuRowHeight, "settings-row": SettingsRowHeight,
			"switch": switchHeight, "kbd": HeightInlineKbd, "palette-input": CommandPaletteInputRow, "palette-row": CommandPaletteRow, "progress": progressHeight,
		},
		"widths": {
			"narrow": WidthNarrow, "picker": WidthPicker, "field": WidthField, "field-wide": WidthFieldWide, "wide": WidthWide, "number": WidthNumber,
			"switch": SettingsControlHeight, "dialog-confirm": DialogConfirm, "dialog-small": DialogSmall, "dialog-medium": DialogMedium, "dialog-large": DialogLarge,
			"settings-page": SettingsPageWidth, "command-palette": CommandPaletteWidth, "toast": ToastWidth,
			"card-tip": CardTipWidth, "tip-max": TipMaxWidth, "card-key": CardKeyWidth,
		},
		"radii": {
			"tight": RadiusTight, "inner": RadiusInner, "control": RadiusControl, "menu": RadiusMenu, "panel": RadiusPanel,
			"card": RadiusCard, "dialog": RadiusDialog, "round": RadiusRound,
		},
		"strokes": {
			"hairline": HairlineWidth, "focus": float64(Theme(false).FocusRingWidth), "row-marker": rowMarkerWidth, "split": DividerWidth,
		},
		"icons": {"mark": IconMark, "inline": IconInline, "large": IconLarge, "chevron": SpaceCompact * grid, "dot": DotSize},
	}
	// What the drawings hold that no constant of the kit states.
	drawnOnly := map[string]string{
		"line-heights.meta":         "MyGo never goes under the font's own line, which is taller than LineMeta",
		"line-heights.small":        "MyGo never goes under the font's own line, which is taller than LineSmall",
		"line-heights.body-chinese": "Elyx adds a point to a Chinese line; this takes it off",
		"tracking.mono-meta":        "MyGo rounds a monospace advance to whole points",
		"tracking.mono-data":        "MyGo rounds a monospace advance to whole points",
		"tracking.mono-body":        "MyGo rounds a monospace advance to whole points",
		"weights.regular":           "a font file's name, not a number",
		"weights.medium":            "a font file's name, not a number",
		"weights.semibold":          "a font file's name, not a number",
		"families.ui":               "the fonts are per platform",
		"families.mono":             "the fonts are per platform",
		"radii.tip":                 "a tip is square, so it has no radius to name",
		"widths.sidebar":            "the window's own layout, in internal/app",
		"widths.sidebar-min":        "the window's own layout, in internal/app",
		"widths.sidebar-max":        "the window's own layout, in internal/app",
	}
	tokens := designTokens(t, "sizes.elyx")
	for group, sizes := range want {
		for name, size := range sizes {
			raw, ok := tokens[group][name]
			if !ok {
				t.Errorf("design/tokens/sizes.elyx has no %s.%s", group, name)
				continue
			}
			got, err := strconv.ParseFloat(strings.TrimSuffix(raw, "px"), 64)
			if err != nil {
				t.Errorf("%s.%s: %v", group, name, err)
			} else if math.Abs(got-size) > 0.0001 {
				t.Errorf("%s.%s = %v, the kit uses %v", group, name, got, size)
			}
		}
	}
	for group, sizes := range tokens {
		for name := range sizes {
			_, matched := want[group][name]
			if _, excused := drawnOnly[group+"."+name]; !matched && !excused {
				t.Errorf("%s.%s names no size of the kit", group, name)
			}
		}
	}
	for name := range drawnOnly {
		group, token, _ := strings.Cut(name, ".")
		if _, ok := tokens[group][token]; !ok {
			t.Errorf("%s is excused but no longer drawn", name)
		}
	}
}
