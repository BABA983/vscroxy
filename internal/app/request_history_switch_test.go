package app

import (
	"net/http"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/locales"
)

func TestHistorySwitch(t *testing.T) {
	a := snapshotApp()
	snapshotHistory(a)
	d := a.requestDocument
	d.setURL("https://example.test/unsaved")
	log := &a.experiments.log
	foreign := log.Records[0]
	foreign.ID, foreign.Draft.ID = 9, "different"
	log.Records = []experimentRecord{log.Records[0], foreign, log.Records[1]}
	log.Baseline = 9
	first := a.experiments.record(1)
	first.Exchange.URL = "https://example.test/first?token=private-marker"
	first.Exchange.RequestHeader = http.Header{"Authorization": {"Bearer private-marker"}, "Accept": {"text/plain"}}
	tt := newTester(t, a.view, 1450, 860)
	step(tt)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if d.composeURL != "https://example.test/unsaved" || !d.dirty() {
			t.Fatal("edited draft changed")
		}
	}
	click(locales.OlderRun())
	if d.historyPick != 2 || a.historyCursor(d).baseline != 0 || !strings.Contains(d.historyReader.Buffer.String(), "Unauthorized") {
		t.Fatal("newest run or baseline crossed documents")
	}
	click(locales.OlderRun())
	if d.historyPick != 1 || a.historyCursor(d).older != 0 {
		t.Fatal("wrong oldest run")
	}
	click(locales.Request())
	if text := d.historyReader.Buffer.String(); !d.historyReader.ReadOnly || !strings.Contains(text, "/first") || !strings.Contains(text, "text/plain") || strings.Contains(text, "private-marker") {
		t.Fatal("request was not a masked read-only snapshot")
	}
	click(locales.SetBaseline())
	click(locales.NewerRun())
	if log.Baseline != 1 || d.historyPick != 2 {
		t.Fatal("baseline or forward navigation lost")
	}
	click(locales.CompareRuns() + " #1")
	if !a.compare.open || a.compare.sources[0].target.id != 1 || a.compare.sources[1].target.id != 2 || strings.Contains(a.compare.sources[0].url+a.compare.sources[0].reqHeaders, "private-marker") {
		t.Fatal("expected masked baseline on the left and selected run on the right")
	}
	click(locales.Close())
	click(locales.NewerRun())
	if d.historyPick != 0 || d.historyReader != nil {
		t.Fatal("did not return to live response")
	}
	d.historyStatus = "2xx"
	step(tt)
	click(locales.OlderRun())
	if d.historyPick != 1 {
		t.Fatal("history ignored the status filter")
	}
	click(locales.OpenAsDraft())
	if a.requestDocument == d || a.assetID != "" || a.composeURL != first.Draft.URL {
		t.Fatal("expected an independent copy")
	}
	a.activateDocument(d)
	log.Records = nil
	step(tt)
	if tt.HasText(locales.ReadOnly()) || a.historyCursor(d) != (historyCursor{}) {
		t.Fatal("cleared history still visible")
	}
}
