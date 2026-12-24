package app

import (
	"bytes"
	"testing"

	"github.com/baba983/vscroxy/locales"
)

func TestOpenPageAppearance(t *testing.T) {
	for _, name := range []string{"method", "api", "wizard", "split", "timing", "negotiation", "cache"} {
		t.Run(name, func(t *testing.T) {
			// Compare with a fresh render on this platform, not a stored screenshot.
			var light, dark []byte
			for _, initial := range []string{"dark", "light"} {
				a := snapshotApp()
				click := ""
				switch name {
				case "method":
					a.openCompose()
					click = locales.Method()
				case "api":
					a.page = pageAPI
					a.addAPI(apiSpec{ID: "reader-api", Source: referencedOpenAPI, Fingerprint: "test"}, true)
					a.activeAPI().endpoint = "POST /widgets/{id}"
				case "wizard":
					a = libraryApp(t)
					a.openCollectionWizard(collectionWizardFlows())
					a.collectionUI.step = 1
				case "split":
					a = splitTestApp(t)
				case "timing":
					snapshotTiming(a)
				case "cache", "negotiation":
					a.workbench.focused = true
					a.inspect.tab[1] = resViewInsights
					a.flows[0].reqHeader.Set("Accept", "application/json;q=0.6")
					a.flows[0].respHeader.Set("Content-Type", "application/json")
					a.flows[0].respHeader.Set("Cache-Status", "upper; hit; ttl=40, lower; fwd=miss; ttl=20")
					click = locales.NegotiationTitle()
					if name == "cache" {
						click = locales.CacheDecision()
					}
				}
				a.appearance = initial
				tt := newTester(t, a.view, 1280, 900)
				tt.Frame()
				tt.Frame()
				if click != "" {
					if err := tt.Click(click); err != nil {
						t.Fatal(err, tt.Texts())
					}
				}
				shot := func() []byte {
					tt.Frame()
					tt.Frame()
					return tt.Image().Pix
				}
				if initial == "dark" {
					dark = shot()
					continue
				}
				light = shot()
				if bytes.Equal(light, dark) {
					t.Fatal("light and dark references are identical")
				}
				check := func(label string, want []byte) {
					t.Helper()
					if !bytes.Equal(shot(), want) {
						t.Errorf("%s differs from opening the same page in that appearance", label)
					}
				}
				a.appearance = "dark"
				step(tt)
				check("dark", dark)
				a.appearance = "light"
				step(tt)
				check("light", light)
				a.appearance = ""
				step(tt)
				tt.SetDark(true)
				check("system dark", dark)
				tt.SetDark(false)
				check("system light", light)
			}
		})
	}
}
