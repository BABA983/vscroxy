package app

import (
	"path/filepath"
	"testing"

	"github.com/baba983/vscroxy/internal/condition"
)

func TestCaptureSearchGraphQLMissingBody(t *testing.T) {
	x := condition.Exchange{Method: "POST", Status: 500}
	j := bodyJob{exchange: &x, terms: &captureTerms{}, reqType: "application/json", reqFile: filepath.Join(t.TempDir(), "missing")}
	for _, tc := range []struct {
		query       string
		hit, failed bool
	}{
		{"response.status=500 OR graphql.operation=List", true, false},
		{"graphql.operation=List OR response.status=500", true, false},
		{"response.status=200 AND graphql.operation=List", false, false},
		{"NOT graphql.operation=List", false, true},
		{"NOT (graphql.operation=List OR request.json.id=7)", false, true},
	} {
		e, err := condition.Parse(tc.query)
		if err != nil {
			t.Fatal(err)
		}
		j.terms.expr = e
		hit, err := j.match(t.Context())
		if (hit.field != "") != tc.hit || (err != nil) != tc.failed {
			t.Errorf("%s: hit=%v err=%v", tc.query, hit, err)
		}
	}
	x.Method = "GET"
	x.URL = "https://example.com/?query=query+List+%7B+items+%7D"
	e, err := condition.Parse("graphql.operation=List")
	if err != nil {
		t.Fatal(err)
	}
	j.terms.expr = e
	if hit, err := j.match(t.Context()); hit.field == "" || err != nil {
		t.Fatal(hit, err)
	}
}
