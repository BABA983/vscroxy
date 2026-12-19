package app

import (
	"net/http"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
)

func TestCaptureOnlyFieldsCannotBecomeRules(t *testing.T) {
	for _, q := range []string{"NOT note:demo", "request.method = GET OR color = Blue"} {
		if (captureConditions{query: q}).ruleExpression("") != "" {
			t.Fatal("search offered an invalid rule")
		}
		for _, yaml := range []string{
			"when: " + q + "\nthen:\n  - delay: 1s",
			"when: request.method = GET\nthen:\n  - if: " + q + "\n    delay: 1s",
		} {
			if capture.ValidateRules([]capture.Rule{{Type: capture.RuleRewrite, Target: yaml}}) == nil {
				t.Fatal("accepted a condition that cannot be evaluated during the exchange")
			}
		}
	}
}

func TestPreviewUsesCompleteBodiesOnly(t *testing.T) {
	const doc = `when: response.status = 500 OR graphql.operation = Items
then:
  - replace: {response.json.name: lucy}
  - replace: {response.json.session: hidden}
  - if: NOT request.json.name = david
    delay: 1s`
	f := flow{status: 500, method: "POST", reqHeader: http.Header{"Content-Type": {"application/json"}},
		reqError: "incomplete", resBody: `{"name":"david","session":"private"}`}
	plan, err := capture.CompileRewrite(doc)
	if err != nil {
		t.Fatal(err)
	}
	r := plan.Preview(previewExchange(f), searchSecrets{}.rewriteDisplayValue)
	if r.Applied != 2 || len(r.Changes) != 3 || r.Delay != 0 || r.Changes[2].Reason != "body unavailable" {
		t.Fatal("an unreadable request must not suppress a proven match or satisfy NOT", err)
	}
	if r.Changes[0].Before != `"david"` || r.Changes[0].After != `"lucy"` || r.Changes[1].Before != "••••" || r.Changes[1].After != "••••" {
		t.Fatal("expected visible name and masked session diffs")
	}
}
