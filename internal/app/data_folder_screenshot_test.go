package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestDataFolderScreenshots exports 2x Tester captures of the Settings line
// that names the active data root in both themes. Set
// VSCROXY_DATA_FOLDER_SCREENSHOTS to an output directory.
func TestDataFolderScreenshots(t *testing.T) {
	dir := os.Getenv("VSCROXY_DATA_FOLDER_SCREENSHOTS")
	if dir == "" {
		t.Skip("set VSCROXY_DATA_FOLDER_SCREENSHOTS to an output directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	a := &app{dataDir: filepath.Join(home, "portable-data")}

	for _, dark := range []bool{false, true} {
		appearance := "light"
		if dark {
			appearance = "dark"
		}
		t.Run(appearance, func(t *testing.T) {
			th := uikit.Theme(dark)
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(th)
				// TODO(mygo 1.0): .Background(uikit.Colors(th).Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(uikit.Colors(th).Window), s.Padding(24)).Children(func() {
					uikit.SettingsCard(locales.AboutVscroxy(), func() {
						a.dataFolderRow(th)
					})
				})
			}, 900, 240)
			tt.SetLocale("en-US")
			tt.SetScale(2)
			tt.Frame()
			for _, text := range []string{locales.DataFolder(), shortenHome(a.dataDir), locales.DataFolderHint()} {
				if !tt.HasText(text) {
					t.Fatalf("missing %q in %v", text, tt.Texts())
				}
			}
			writeFeatureScreenshot(t, dir, "data-folder-"+appearance+".png", tt.Image())
		})
	}
}
