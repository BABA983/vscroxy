package app

import "testing"

func TestGuideInputsIgnoreUnrelatedTrafficAndPreserveCursor(t *testing.T) {
	a := &app{}
	a.tally.live = 1
	a.tally.decrypted = []int{1}
	before := a.guideInputs(true)
	if a.tally.decryptedAt != 0 || a.certificate.checking || a.systemProxy.checking {
		t.Fatal("reading guide inputs advanced the tally or started a check")
	}
	a.flows = append(a.flows, flow{id: 2, live: true})
	a.sslHosts = "example.com"
	if a.guideInputs(true) != before {
		t.Fatal("a collapsed trust step changed on unrelated traffic or rules")
	}
	a.certificate.checking = true
	if a.guideInputs(true) == before {
		t.Fatal("trust button did not track checking state")
	}
	a.domains = []domain{{name: "example.com:443"}, {name: "example.com:8443"}}
	rules := a.guideRules()
	if rules.nHosts != 1 || !rules.hostOn[0] {
		t.Fatal("expected one checked choice across both ports")
	}
	a.sslHosts = "other.example"
	if a.guideRules() == rules {
		t.Fatal("same-length rule list did not update the visible choice")
	}
}
