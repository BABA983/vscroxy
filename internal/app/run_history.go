package app

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/runner"
	"github.com/baba983/vscroxy/internal/store"
	"github.com/baba983/vscroxy/locales"
)

type savedRunReports struct {
	Version int              `json:"version"`
	Limit   int              `json:"limit,omitzero"`
	Runs    []savedRunReport `json:"runs"`
}

// The runner builds this export with Append(..., false). Never persist the
// local runnerRow or runnerInputs: both can hold runtime secrets.
type savedRunReport struct {
	Collection       string        `json:"collection"`
	Report           runner.Report `json:"report"`
	StoppedOnFailure bool          `json:"stoppedOnFailure,omitzero"`
	Cancelled        bool          `json:"cancelled,omitzero"`
}

func (r *collectionRunner) remember(run pastRun) {
	report := run.report
	run.label = fmt.Sprintf("%s · %s · %s", report.StartedAt.Local().Format("01-02 15:04:05"), cmp.Or(run.collection, locales.Unfiled()), locales.AttentionRunResult(report.Completed, report.Failed))
	if run.status != locales.FinishedStatus() {
		run.label += " · " + run.status
	}
	r.history = append(r.history, run)
	r.history = slices.Delete(r.history, 0, max(0, len(r.history)-cmp.Or(r.reportLimit, defaultPastRuns)))
}

func (r *collectionRunner) saveReports() error {
	return r.writeReports(r.history, r.reportLimit)
}

func (r *collectionRunner) writeReports(history []pastRun, limit int) error {
	if r.reportsPath == "" {
		return nil
	}
	doc := savedRunReports{Version: store.Version, Limit: limit}
	for _, run := range history {
		doc.Runs = append(doc.Runs, savedRunReport{Collection: run.collection, Report: run.report,
			StoppedOnFailure: run.stoppedOnFailure, Cancelled: run.cancelled})
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return store.WriteFileVersioned(r.reportsPath, store.RunReports, data, "")
}

// Commit the removal before dropping any in-memory rows or retry inputs.
func (r *collectionRunner) editHistory(first, end, limit int) error {
	history := slices.Delete(slices.Clone(r.history), first, end)
	if err := r.writeReports(history, limit); err != nil {
		return err
	}
	r.history, r.reportLimit = history, limit
	i, _ := strconv.Atoi(r.viewKey)
	switch {
	case len(history) == 0:
		r.rows, r.report, r.shown = nil, runner.Report{}, runnerInputs{}
		r.completed, r.failures, r.picked = 0, 0, 0
		r.status, r.viewKey = "", ""
	case i >= end:
		r.viewKey = strconv.Itoa(i - (end - first))
	case i >= first:
		r.showRun(min(first, len(history)-1))
		r.picked = 0
	}
	return nil
}

func (a *app) loadRunReports(path string) {
	data, err := store.ReadFile(path, store.RunReports)
	var doc savedRunReports
	if err == nil && data != nil {
		err = json.Unmarshal(data, &doc)
		if err == nil && (doc.Limit < 0 || doc.Limit > 50 || doc.Runs == nil || slices.ContainsFunc(doc.Runs, func(run savedRunReport) bool {
			return run.Report.Version != 1 || run.Report.StartedAt.IsZero()
		})) {
			err = errors.New("invalid run report history")
		}
	}
	if err != nil {
		// Leave an unreadable or newer file untouched on subsequent runs.
		a.fail(locales.ReportLoadFailed(), err)
		return
	}
	r := &a.runner
	r.reportsPath = path
	r.reportLimit = cmp.Or(doc.Limit, defaultPastRuns)
	for _, saved := range doc.Runs[max(0, len(doc.Runs)-r.reportLimit):] {
		report := saved.Report
		status := locales.FinishedStatus()
		switch {
		case saved.Cancelled:
			status = locales.CancelledStatus()
		case report.Incomplete:
			status = locales.RunnerInterrupted()
		case report.Stopped:
			status = locales.Stopped()
		case saved.StoppedOnFailure:
			status = locales.StoppedFirstFailure()
		}
		run := pastRun{collection: saved.Collection, report: report, status: status, restored: true,
			cancelled: saved.Cancelled, stoppedOnFailure: saved.StoppedOnFailure}
		for _, item := range report.Results[max(0, len(report.Results)-maxRunnerRows):] {
			label, _ := reportOutcome(item)
			if item.Status != 0 {
				label += " · " + strconv.Itoa(item.Status)
			}
			row := runnerRow{name: item.Name, iteration: item.Iteration, failed: item.Failed, summary: label + " · " + reportTime(item.DurationMillis)}
			for _, check := range item.Tests {
				row.tests = append(row.tests, request.TestResult{Name: check.Name, Pass: check.Pass, Skipped: check.Skipped})
			}
			run.rows = append(run.rows, row)
		}
		r.remember(run)
	}
	if len(r.history) != 0 {
		r.showRun(len(r.history) - 1)
		r.collection = r.history[len(r.history)-1].collection
	}
}
