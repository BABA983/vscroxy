package uikit

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// TestOverviewSnapshots renders every component in each theme, so the kit
// is reviewed in one image per theme before the screens that use it. It
// only runs when VSCROXY_UIKIT_SNAPSHOTS names an output directory:
//
//	VSCROXY_UIKIT_SNAPSHOTS="$PWD/.amp/in/artifacts/uikit" go test ./internal/uikit -run '^TestOverviewSnapshots$' -count=1
func TestOverviewSnapshots(t *testing.T) {
	dir := os.Getenv("VSCROXY_UIKIT_SNAPSHOTS")
	if dir == "" {
		t.Skip("set VSCROXY_UIKIT_SNAPSHOTS to an output directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []struct {
		name string
		dark bool
	}{{"paper", false}, {"ink", true}} {
		var o overview
		tt := ui.NewTester(func() { o.view(theme.dark) }, 1280, 1400)
		tt.Frame()
		save := func(name string) {
			t.Helper()
			f, err := os.Create(filepath.Join(dir, theme.name+"-"+name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
		// The focus ring is drawn for keyboard focus only.
		tt.Key(0, ui.KeyTab)
		save("overview")
		for _, state := range []string{"Primary", "Secondary", "Toolbar"} {
			r, ok := tt.Find("Hover " + state)
			if !ok {
				t.Fatalf("missing %s button", state)
			}
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
			tt.Press(r.X+r.W/2, r.Y+r.H/2)
			tt.Frame()
			save("pressed-" + state)
			tt.Release(r.X+r.W/2, r.Y+r.H/2)
			tt.Frame()
			save("hover-" + state)
		}
	}
}

type overview struct {
	text, empty, invalid string
	format, side         string
	on, off, check       bool
	segment, tab, subtab int
	reqTab, resTab       int
	sources              int
	open, sections       bool
}

func (o *overview) view(dark bool) {
	c := ui.Current()
	c.SetTheme(Theme(dark))
	t := c.Theme()
	if o.format == "" {
		o.format, o.side, o.text, o.invalid, o.on, o.check = "Pretty", "all", "api.example.com", "70000", true, true
		o.open, o.sections = true, true
	}
	section := func(title string, content func()) {
		// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(style.Gap(t.Space(SpaceM))).Children(func() {
			Label(title)
			content()
		})
	}
	row := func(content func()) {
		// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(style.Gap(t.Space(SpaceM)), style.Align(style.Center), style.Wrap(true)).Children(content)
	}
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background)).Children(func() {
		// TODO(mygo 1.0): ui.Sidebar takes a signal in 1.0, not a pointer: keep o.side in a *ui.Signal and pass it
		// TODO(mygo 1.0): .Padding(t.Space(SpaceXS)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(Colors(t).Window) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Sidebar(&o.side, func() {
			SidebarHeading("Traffic", &o.open, nil)
			SidebarItem("all", lucide.LayoutList(), "All requests", o.side == "all", true).Children(func() { Meta("1,159") })
			SidebarItem("errors", lucide.CircleAlert(), "Errors", o.side == "errors", true).Children(func() { Meta("73") })
			SidebarItem("slow", lucide.Clock(), "Slow", o.side == "slow", true).Children(func() { Meta("1,035") })
			// The same selection in a window behind others.
			SidebarItem("behind", lucide.Clock(), "Chosen, window behind", true, false)
			// A row without an icon keeps the slot, so its label lines up.
			SidebarItem("host", nil, "api.example.com", false, true).Children(func() { Meta("12") })
			SidebarHeading("Sources", &o.sections, func() {
				// TODO(mygo 1.0): .Height(t.Space(SpaceXXL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				Segmented(&o.sources, "Apps", "Domains").Style(style.Height(t.Space(SpaceXXL)))
			})
			SidebarButton("Show all domains", "", lucide.ChevronRight(), false).Style(style.TextColor(style.Palette.TextMuted))
		}).Style(style.Padding(t.Space(SpaceXS), 0), style.Gap(0), style.Width(200), style.Height(style.Fill), style.Background(Colors(t).Window))
		ui.Divider()
		// TODO(mygo 1.0): .Padding(t.Space(Space2XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(t.Space(Space2XL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.ScrollView().Style(style.Grow(1), style.Padding(t.Space(Space2XL)), style.Gap(t.Space(Space2XL))).Children(func() {
			ui.Text("vscroxy uikit").Style(style.FontSize(Scaled(TextTitle)), style.FontWeight(500))
			section("Surfaces", func() {
				// One control reads the same on chrome, canvas and well; a
				// field is a well on the canvas and the canvas with a
				// hairline on chrome.
				row(func() {
					// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					for _, s := range []struct {
						name   string
						fill   style.Color
						chrome bool
					}{{"Window", Colors(t).Window, true}, {"Background", Colors(t).Background, false}, {"Input", Colors(t).Input, false}} {
						// TODO(mygo 1.0): .Padding(t.Space(SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Gap(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Background(s.fill) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Column().Style(style.Width(230), style.Padding(t.Space(SpaceL)), style.Gap(t.Space(SpaceM)), style.Radius(RadiusPanel), style.Background(s.fill)).Children(func() {
							Label(s.name)
							Body("Body · the draft was replayed")
							Meta("Meta · 12 ms · 4.2 KB")
							row(func() {
								SecondaryButton("Save")
								PrimaryButton("Send")
							})
							// TODO(mygo 1.0): .Padding(t.Space(SpaceM)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							field := ui.Row().Style(style.Height(HeightRow), style.Align(style.Center), style.Padding(0, t.Space(SpaceM)))
							if s.chrome {
								ChromeFieldFace(field, false)
							} else {
								FieldFace(field, false)
							}
							field.Children(func() { Meta("Search") })
						})
					}
				})
			})
			section("Buttons", func() {
				row(func() {
					PrimaryButton("Send")
					SecondaryButton("Copy as cURL")
					DestructiveButton("Delete")
					CompactButton("Copy")
					ChipButton("Commands", "Search every action · Ctrl/Cmd+K").Children(func() {
						ui.Icon(lucide.Search()).Size(IconInline, IconInline).Style(style.TextColor(style.Palette.TextMuted))
						Meta("⌘K")
					})
					ToolbarButton("Breakpoints", "Pause matching requests", false).Children(func() { ui.Text("Breakpoints") })
					ToolbarButton("Breakpoints on", "Pause matching requests", true).Children(func() { ui.Text("Breakpoints on") })
					IconButton("Settings", "Settings", lucide.Settings())
				})
				row(func() {
					PrimaryButton("Disabled").Disabled(true)
					SecondaryButton("Disabled").Disabled(true)
					ui.Row().Disabled(true).Children(func() {
						ToolbarButton("Disabled", "Unavailable", false).Children(func() { ui.Text("Disabled") })
						IconButton("Disabled icon", "Unavailable", lucide.Settings())
					})
				})
				row(func() {
					PrimaryButton("Hover Primary")
					SecondaryButton("Hover Secondary")
					ToolbarButton("Hover Toolbar", "", false).Children(func() { ui.Text("Hover Toolbar") })
				})
			})
			section("Text", func() {
				Heading("Heading · POST /v1/orders")
				Body("Body · the request was replayed with the draft's headers.")
				Mono("Mono · https://api.example.com/v1/orders?id=42")
				Hint("Hint · captured traffic appears here once the proxy is on.")
				row(func() {
					Label("Label")
					Meta("Meta · 12 ms · 4.2 KB · 15:04:05")
				})
			})
			// Chinese has no bundled face: these lines exercise the system
			// fallback and the prose leading in both themes.
			section("Chinese", func() {
				Body("Body · 抓取到的请求和响应都在这里。")
				Mono("Mono · 订单 42 / 中文数据")
				Hint("Hint · 开启代理后，抓到的流量会显示在这里。这是一段较长的中文说明，用来检查行高和换行。")
				Meta("Meta · 12 毫秒 · 4.2 KB · 15:04:05")
			})
			section("Inputs and toggles", func() {
				// The two kinds of field there are: a field on chrome is the
				// canvas with a hairline, a field on the canvas is a well.
				row(func() {
					ui.Field("On chrome", func() {
						SearchField(&o.empty, "Search collections", "Search…", true)
					}).Style(style.Width(240))
					ui.Field("On the canvas", func() {
						SearchField(&o.empty, "Search host or path", "Search…", false)
					}).Style(style.Width(240))
				})
				row(func() {
					Input(&o.text).Label("Host").Style(style.Width(220))
					Input(&o.empty).Label("Empty").Placeholder("Search host or path").Style(style.Width(220))
					Input(&o.invalid).Label("Disabled").Style(style.Width(120)).Disabled(true)
					Select(&o.format, []string{"Pretty", "Raw", "Preview"}).Style(style.Width(140))
				})
				row(func() {
					// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep o.check in a *ui.Signal and pass it
					ui.Checkbox(&o.check, "Rule enabled")
					// TODO(mygo 1.0): ui.Checkbox takes a signal in 1.0, not a pointer: keep o.off in a *ui.Signal and pass it
					ui.Checkbox(&o.off, "Stop on failure")
					Switch(&o.on).Label("System proxy")
					Switch(&o.off).Label("LAN devices")
					Segmented(&o.segment, "All", "HTTP", "HTTPS", "WS", "SSE", "JSON")
				})
				row(func() {
					for i, m := range MarkColors {
						SwatchButton("Mark "+m.Name, m.Color, i == 1)
					}
				})
			})
			section("Tabs", func() {
				CountedTabs(&o.tab, "Request", []string{"Params", "Headers", "Auth", "Body", "Scripts"}, []string{"", "2"})
				SubTabs(&o.subtab, "Response", "Body", "Headers", "Cookies", "Timing")
			})
			section("Signals", func() {
				row(func() {
					for _, s := range []struct {
						label  string
						status int
					}{{"200 OK", 200}, {"304", 304}, {"302 Found", 302}, {"404 Not Found", 404}, {"500 Error", 500}} {
						StatusPill(s.label, StatusColor(s.status, t))
					}
				})
				row(func() {
					for _, m := range []string{"GET", "POST", "PUT", "DELETE", "PATCH", "WS", "HEAD"} {
						MethodLabel(m)
					}
				})
			})
			section("Activity", func() {
				// One row: its summary, the stacked bars and the latest time.
				var range_ ActivityRange
				buckets := make([]ActivityBucket, 60)
				for i := range buckets {
					switch {
					case i%17 == 3:
						buckets[i] = ActivityBucket{2, 0, 1, 1, 0}
					case i%9 == 0:
						buckets[i] = ActivityBucket{0, 1, 0, 0, 0}
					case i%5 == 0:
						buckets[i] = ActivityBucket{3, 0, 0, 0, 1}
					case i%3 == 0:
						buckets[i] = ActivityBucket{5, 0, 0, 0, 0}
					}
				}
				ui.Column().Style(style.Width(620)).Children(func() {
					ActivityStrip(buckets, &range_, "20:09:30", func() {})
				})
			})
			section("Pane headers", func() {
				// One row per pane: a title, its tabs, and what it reports.
				ui.Column().Style(style.Width(620), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(RadiusPanel)).Children(func() {
					PaneHeader(func() {
						PaneTitle("Request", "Request pane", style.Color{}, style.Palette.Text, nil)
						CountedTabs(&o.reqTab, "Request pane", []string{"Params", "Headers", "Body", "Auth"}, []string{"5"})
					}, func() {
						TabMenu("More", "Request pane options", func(*ui.Menu) {})
					})
					PaneHeader(func() {
						PaneTitle("500 Internal Server Error", "Response pane", StatusColor(500, t), style.Palette.Danger, nil)
						CountedTabs(&o.resTab, "Response pane", []string{"Body", "Headers", "Cookies", "Timing"}, nil)
					}, func() {
						ResponseMeta("1242 ms", "1.8 KB", Timing{})
					})
				})
			})
			section("Key / value", func() {
				ui.Column().Style(style.Width(520), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(RadiusControl)).Children(func() {
					for _, kv := range [][2]string{{"Accept", "application/json"}, {"Content-Type", "application/json"}} {
						KVRow(func() {
							ui.Text(kv[0]).Style(style.Font(FontMono), style.Width(160), style.TextColor(style.Palette.TextMuted))
							ui.Text(kv[1]).Style(style.Font(FontMono))
						})
					}
				})
			})
			section("Panels", func() {
				row(func() {
					// TODO(mygo 1.0): .Padding(t.Space(SpaceL)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					PopoverPanel(ui.Column()).Style(style.Padding(t.Space(SpaceL)), style.Width(240)).Children(func() {
						ui.Text("Popover panel")
						ui.Text("Menus, popovers and toasts").Style(style.FontSize(Scaled(TextMeta)), style.TextColor(style.Palette.TextMuted))
					})
					ui.Column().Style(style.Width(400), style.Height(160), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(RadiusPanel)).Children(func() {
						EmptyState("No requests yet", "Enable the system proxy to start capturing.", func() {
							PrimaryButton("Enable system proxy")
						})
					})
					DialogColumn(320).Children(func() {
						DialogTitle("Rename request")
						DialogFooter().Children(func() {
							SecondaryButton("Cancel")
							PrimaryButton("Rename")
						})
					})
				})
			})
		})
	})
}
