package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/baba983/vscroxy/locales"
)

func seriesApp() *app {
	a := workspaceApp()
	f := a.flows[0]
	a.flows = nil
	for i, code := range []int{200, 304, 503, 429, 200} {
		f.id, f.status, f.at = i+1, code, time.Unix(int64(i*5), 0)
		f.respHeader = f.respHeader.Clone()
		f.respHeader.Set("ETag", `"private-tag"`)
		f.respHeader.Set("X-Cache", "MISS")
		if code == 429 {
			f.respHeader.Set("Retry-After", "6")
		}
		a.flows = append(a.flows, f)
	}
	a.recount()
	a.applyFilter()
	a.inspect.tab[1], a.inspect.ready = resViewInsights, true
	return a
}

func TestCaptureSeriesActions(t *testing.T) {
	for _, lang := range []string{"en-US", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			a := seriesApp()
			tt := newTester(t, a.view, 1500, 1120)
			setLocale(t, tt, lang)
			step(tt)
			a.inspectCapture(1)
			step(tt)
			if tt.HasText(locales.SeriesTitle()) {
				t.Fatal("first row sees future captures")
			}
			a.inspectCapture(5)
			step(tt)
			tt.Frame()
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			click(locales.SeriesTitle())
			text := strings.Join(tt.Texts(), " ")
			for _, want := range []string{locales.SeriesPoll("5s"), locales.SeriesLimit(), "Retry-After: 6s", "X-Cache: MISS", locales.SeriesRetry(), "200 × 2   ·   304 × 1"} {
				if !strings.Contains(text, want) {
					t.Fatalf("missing %q in %s", want, text)
				}
			}
			if strings.Contains(text, "private-tag") {
				t.Fatal("exposed ETag")
			}
			click(locales.Compare() + " · " + locales.CaptureNumber(4))
			if !a.compare.open || a.compare.sources[0].target.id != 4 || a.compare.sources[1].target.id != 5 {
				t.Fatal("wrong comparison")
			}
			t.Logf("compare #%d → #%d", a.compare.sources[0].target.id, a.compare.sources[1].target.id)
			click(locales.Close())
			click(locales.CaptureNumber(4))
			if a.pickedID != 4 || !tt.HasText(locales.SeriesCounts("3", "0")) {
				t.Fatalf("jump: #%d %v", a.pickedID, tt.Texts())
			}
			t.Logf("jump #%d: %s", a.pickedID, locales.SeriesCounts("3", "0"))
		})
	}
}

func TestCaptureSeriesRetention(t *testing.T) {
	a := seriesApp()
	current := a.flows[4]
	a.flows[0].pinned = true
	a.flowLimit = 3
	a.recount()
	a.trimFlows()
	s := a.captureSeries(a.seriesPosition(current))
	if len(s.Points) != 3 || s.Points[0].ID != 1 || s.Points[1].ID != 4 || s.Points[1].After != 0 {
		t.Fatal(s)
	}
	a.seriesAction(current, 2, true)
	if a.compare.open {
		t.Fatal("compared evicted capture")
	}
	a.replaceSession(seriesApp().flows, nil)
	a.seriesAction(current, 4, true)
	if a.compare.open || a.seriesPosition(current) != -1 {
		t.Fatal("reused stale ID")
	}
	a.flows[0].live = true
	a.flows[1].reqFile = "unavailable"
	s = a.captureSeries(4)
	if len(s.Points) != 4 || !s.Points[0].BodyUnknown || s.Repeats != 2 {
		t.Fatal(s)
	}
}

func BenchmarkCaptureSeries(b *testing.B) {
	for _, n := range []int{1000, 100000} {
		a := benchmarkFlowApp(n, false)
		for _, mode := range []string{"sparse", "dense", "large"} {
			b.Run(fmt.Sprintf("%s/%d", mode, n), func(b *testing.B) {
				body := ""
				if mode == "large" {
					body = strings.Repeat("x", 16<<20)
				}
				if mode != "sparse" {
					for i := range a.flows {
						f := &a.flows[i]
						f.path, f.host, f.reqBody, f.resBody = "/projects", "shop.test", body, body
					}
				}
				b.ReportAllocs()
				b.ResetTimer()
				for b.Loop() {
					a.captureSeries(n - 1)
				}
			})
		}
	}
}
