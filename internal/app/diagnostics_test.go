package app

import (
	"testing"
)

func TestDiagnosticInputsTrackOnlyDisplayedEvidence(t *testing.T) {
	a := &app{}
	a.diagnostics = captureDiagnostics{target: "https://example.com", demoRunning: true, open: diagnoseTraffic}
	a.flows = []flow{{id: 1, live: true, url: a.diagnostics.target, conn: conn{errorStage: "TCP", error: "refused"}}}
	before := a.diagnosticInputs()
	if a.certificate.checking || a.systemProxy.checking {
		t.Fatal("reading diagnostics started a background check")
	}
	a.flows[0].note = "edited"
	a.flows = append(a.flows, flow{id: 2, live: true, url: "https://other.example/"})
	if !before.equal(a.diagnosticInputs()) {
		t.Fatal("unrelated traffic changed diagnostic rows")
	}
	before = a.diagnosticInputs()
	a.flows[0].conn.error = "timeout"
	if before.equal(a.diagnosticInputs()) {
		t.Fatal("in-place change to failure evidence did not update the row")
	}
	before = a.diagnosticInputs()
	a.diagnostics.reveal++
	if before.equal(a.diagnosticInputs()) {
		t.Fatal("reopening Explain did not request another scroll")
	}
}
