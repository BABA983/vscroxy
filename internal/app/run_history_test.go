package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/runner"
	"github.com/baba983/vscroxy/locales"
)

func TestRunPercentiles(t *testing.T) {
	items := []runner.Attempt{{Skipped: true, DurationMillis: 10000}}
	if got := runPercentiles(items); got != [3]int64{-1, -1, -1} {
		t.Fatalf("missing observations: %v", got)
	}
	for i := 99; i >= 0; i-- {
		items = append(items, runner.Attempt{DurationMillis: int64(i), Failed: i >= 90})
	}
	if got := runPercentiles(items); got != [3]int64{49, 94, 98} {
		t.Fatalf("expected nearest ranks including failures and zero: %v", got)
	}
}

func TestFailureColumnCountsIterationsByRequest(t *testing.T) {
	cells := failureColumn([]runner.Attempt{
		{ID: "a", Name: "same", Failed: true}, {ID: "a", Name: "same", Iteration: 2},
		{ID: "a", Name: "same", Iteration: 3, Skipped: true, Failed: true}, {ID: "b", Name: "same", Skipped: true},
	})
	if len(cells) != 2 || cells["id:a"] != (reportCounts{passed: 1, failed: 1, skipped: 1}) || cells["id:b"] != (reportCounts{skipped: 1}) {
		t.Fatalf("wrong heatmap counts: %+v", cells)
	}
}

func TestLatencyCounts(t *testing.T) {
	got := latencyCounts([]int64{0, 49, 50, 50, 99, 100, 250, 999, 1000, 3000, 99999})
	if got != [7]int{2, 3, 1, 1, 1, 1, 2} {
		t.Fatalf("latency buckets = %v", got)
	}
}

func TestRunReportsSurviveRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-reports.json")
	a := workspaceApp()
	a.loadRunReports(path)
	r := &a.runner
	start := time.Now().UTC()
	for i := range defaultPastRuns + 1 {
		r.collection = "Orders"
		r.report = runner.Report{StartedAt: start.Add(time.Duration(i) * time.Second)}
		r.report.Append(request.Request{Name: "List"}, runner.Result{Iteration: 1, Execution: request.Execution{Tests: []request.TestResult{{Name: "secret-check", Error: "secret-detail"}}}}, false)
		r.rows = []runnerRow{{name: "List", summary: "secret-message", dataRow: map[string]string{"sku": "secret-data"}, requestKey: "id"}}
		r.shown.vars = map[string]string{"token": "secret-variable"}
		r.stopAfterFailure = true
		r.status = locales.StoppedFirstFailure()
		r.outcome = &runOutcome{summary: runner.Summary{Completed: 1, Failed: 1}}
		a.finishRunner()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("secret-")) {
		t.Fatal("saved a private run detail")
	}
	b := workspaceApp()
	b.loadRunReports(path)
	h := &b.runner
	if len(h.history) != defaultPastRuns || !h.history[0].report.StartedAt.Equal(start.Add(time.Second)) || !h.report.StartedAt.Equal(r.report.StartedAt) || h.status != locales.StoppedFirstFailure() || h.collection != "Orders" {
		t.Fatal("lost report order, selection or status")
	}
	if len(h.rows) != 1 || !h.rows[0].failed || h.rows[0].requestKey != "" || h.rows[0].tests[0].Name != "Test 1" {
		t.Fatal("expected a read-only redacted result")
	}
	h.showRun(6)
	selected := h.report.StartedAt
	if err := h.editHistory(0, 5, 5); err != nil || h.viewKey != "1" || h.report.StartedAt != selected {
		t.Fatalf("trim changed selection: %v", err)
	}
	if err := h.editHistory(1, 2, 5); err != nil || h.report.StartedAt == selected {
		t.Fatalf("deleted report still selected: %v", err)
	}
	c := workspaceApp()
	c.loadRunReports(path)
	if c.runner.reportLimit != 5 || len(c.runner.history) != 4 || c.runner.history[1].report.StartedAt != h.report.StartedAt {
		t.Fatal("wrong retention or deletion after restart")
	}
	h.shown.vars = map[string]string{"token": "secret-variable"}
	if err := h.editHistory(0, len(h.history), 5); err != nil || len(h.rows) != 0 || h.shown.vars != nil || h.viewKey != "" || !h.report.StartedAt.IsZero() {
		t.Fatalf("clear retained selection or inputs: %v", err)
	}
	d := workspaceApp()
	d.loadRunReports(path)
	if d.runner.reportLimit != 5 || len(d.runner.history) != 0 || d.runner.reportsPath != path {
		t.Fatal("clear lost settings or left invalid history")
	}
}

func TestRequestTrend(t *testing.T) {
	item := runner.Attempt{ID: "a", Name: "List", DurationMillis: 30}
	metrics := func(items ...runner.Attempt) reportMetrics {
		return measureReport(trendReport(runner.Report{DurationMillis: 9999, Results: items}, trendKey(item)))
	}
	failed := metrics(item, runner.Attempt{ID: "a", Name: "Renamed", Failed: true, DurationMillis: 80, Tests: []runner.Assertion{{}}},
		runner.Attempt{ID: "a", Skipped: true, DurationMillis: 900}, runner.Attempt{ID: "b", Name: "List", DurationMillis: 500})
	if failed.rate != 50 || failed.average != 55 || failed.duration != 110 || failed.peak != 80 || failed.checks.failed != 1 {
		t.Fatalf("wrong request scope: %+v", failed)
	}
	passed := metrics(item)
	if got := failedStatuses([]runner.Attempt{{Failed: true, Status: 503}, {Failed: true, Status: 200}, {Status: 200}, {Failed: true, Status: 503}}); got != "200 × 1, 503 × 2" {
		t.Errorf("wrong failed status counts: %s", got)
	}
	for _, tc := range []struct {
		now, base reportMetrics
		want      string
	}{
		{failed, passed, locales.ReportRegression()}, {passed, failed, locales.ReportRecovery()},
		{failed, failed, locales.ReportPersistent()}, {passed, passed, locales.ReportStable()},
		{metrics(), failed, locales.ReportMissing()}, {passed, metrics(runner.Attempt{ID: "a", Skipped: true}), locales.ReportMissing()},
	} {
		if got, _ := failureChange(tc.now, tc.base); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
}

func TestReportPerformance(t *testing.T) {
	items := []runner.Attempt{{ID: "other", Name: "List", DurationMillis: 96, Failed: true, Status: 503}, {ID: "skip", Skipped: true, DurationMillis: 5000}}
	for i := 99; i >= 0; i-- {
		items = append(items, runner.Attempt{ID: "list", Name: "List", DurationMillis: int64(i)})
	}
	items[2].Failed, items[2].Outcome = true, "Timed out"
	items[3].Failed, items[3].Status, items[3].Tests = true, 503, []runner.Assertion{{}}
	all, groups, reasons := analyzePerformance(items)
	if len(all.samples) != 101 || all.failed != 3 || len(groups) != 2 || len(groups[0].samples) != 1 || groups[1].percentile(50) != 49 || groups[1].percentile(95) != 94 || groups[1].percentile(99) != 98 {
		t.Fatal("wrong nearest ranks, request grouping or P95 order")
	}
	if len(reasons) != 3 || reasons["HTTP 503"] != 1 || reasons[locales.Timeout()] != 1 || reasons[locales.RunnerFailureChecks()] != 1 {
		t.Fatal("each failure must count once", reasons)
	}
}

func TestRunReportsPreserveUnreadableHistory(t *testing.T) {
	for _, raw := range []string{`{"version":2,"runs":[]}`, `{"version":1,"runs":[{}]}`, `{`} {
		path := filepath.Join(t.TempDir(), "run-reports.json")
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		a := workspaceApp()
		a.loadRunReports(path)
		if err := a.runner.saveReports(); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != raw {
			t.Fatal("overwrote unreadable history")
		}
	}
}

func TestReportTrendsCompareSameCollection(t *testing.T) {
	a := workspaceApp()
	r := &a.runner
	for i, collection := range []string{"Shop", "Shop", "Other", "Shop"} {
		r.remember(pastRun{collection: collection, status: locales.FinishedStatus(), report: runner.Report{StartedAt: time.Unix(int64(i), 0), Completed: 3, Results: []runner.Attempt{
			{DurationMillis: int64(10 + i*20)}, {DurationMillis: 30, Failed: i == 1}, {Skipped: true, DurationMillis: 900},
		}}})
	}
	r.showRun(3)
	a.openRunReport()
	tt := newTester(t, a.view, mainWindowMinWidth, mainWindowMinHeight)
	setLocale(t, tt, "en-US")
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click(locales.ReportTrends())
	if !tt.HasText(locales.ReportPoints("+50.0")) || !tt.HasText("+20 ms") || !tt.HasText("+40 ms") {
		t.Fatalf("wrong default baseline: %v", tt.Texts())
	}
	click(locales.ReportAverage())
	if tt.HasText(locales.BandHint()) || !tt.HasText("+40 ms") {
		t.Fatal("switching the trend should retain the P95 comparison and hide the band")
	}
	click(r.history[1].label)
	if tt.HasText(r.history[2].label) {
		t.Fatal("offered another collection")
	}
	click(r.history[0].label)
	if !tt.HasText("+30 ms") || r.viewKey != "3" {
		t.Fatal("changing baseline did not update deltas independently")
	}
	if m := measureReport(runner.Report{Results: []runner.Attempt{{Skipped: true}}}); m.rateText() != "—" || m.averageText() != "—" {
		t.Fatal("skipped requests became zero observations")
	}
}
