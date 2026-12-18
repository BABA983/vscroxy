package app

import (
	"testing"

	"github.com/baba983/vscroxy/internal/uikit"
)

func TestDiagnosticInputsTrackOnlyDisplayedEvidence(t *testing.T) {
	a := &app{}
	a.diagnostics = captureDiagnostics{target: "https://example.com", demoRunning: true, open: diagnoseTraffic}
	a.flows = []flow{{id: 1, live: true, url: a.diagnostics.target, conn: conn{errorStage: "TCP", error: "refused"}}}
	theme := uikit.Theme(false)
	before := a.diagnosticInputs(theme)
	if a.certificate.checking || a.systemProxy.checking {
		t.Fatal("reading diagnostics started a background check")
	}
	a.flows[0].note = "edited"
	a.flows = append(a.flows, flow{id: 2, live: true, url: "https://other.example/"})
	if !before.equal(a.diagnosticInputs(theme)) {
		t.Fatal("unrelated traffic changed diagnostic rows")
	}
	before = a.diagnosticInputs(theme)
	a.flows[0].conn.error = "timeout"
	if before.equal(a.diagnosticInputs(theme)) {
		t.Fatal("in-place change to failure evidence did not update the row")
	}
	before = a.diagnosticInputs(theme)
	a.diagnostics.reveal++
	if before.equal(a.diagnosticInputs(theme)) {
		t.Fatal("reopening Explain did not request another scroll")
	}
}
