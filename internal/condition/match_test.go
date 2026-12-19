package condition

import "testing"

func TestLazyOperationAndBodyReads(t *testing.T) {
	var requests, responses, operations int
	const request = `{"id":9007199254740993,"name":"List"}`
	x := Exchange{Method: "POST", Status: 500, ReadBody: func(response bool, term string) (string, bool, error) {
		if term != "" {
			t.Fatalf("unexpected streaming read: %q", term)
		}
		if response {
			responses++
			return `{"id":7,"name":"Result"}`, false, nil
		}
		requests++
		return request, false, nil
	}, ResolveOperations: func(body string) []string {
		operations++
		if body != request {
			t.Fatal("wrong request text")
		}
		return []string{"List"}
	}}
	e, err := Parse("response.status=500 OR graphql.operation=List")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := e.Match(x); !ok || err != nil || requests != 0 || operations != 0 {
		t.Fatal(ok, err, requests, operations)
	}
	e, err = Parse("graphql.operation=List AND graphql.operation:lis AND request.json.id=9007199254740993", "request.json.name=List AND response.json.id=7 AND response.json.name=Result")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		if ok, err := e.Match(x); !ok || err != nil || requests != i || responses != i || operations != i {
			t.Fatal(ok, err, requests, responses, operations)
		}
	}
}
