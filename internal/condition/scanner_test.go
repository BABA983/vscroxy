package condition

import (
	"errors"
	"testing"
)

func TestScanner(t *testing.T) {
	const source = ` (note:"订单 \"A\"" or request.url=https://a/?b=c) AND color:NOT `
	s := NewScanner(source)
	for i, want := range []string{"(", "note", ":", `"订单 \"A\""`, "or", "request.url", "=", "https://a/?b=c", ")", "AND", "color", ":", "NOT", ""} {
		tok, err := s.Next()
		if err != nil || source[tok.Start:tok.End] != want {
			t.Fatalf("%d: %+v, %v", i, tok, err)
		}
		if i == 3 && (!tok.Quoted || tok.Text != `订单 "A"`) || i == 12 && tok.Kind != TokenValue || i == 13 && (tok.Kind != TokenEOF || tok.Start != len(source)) {
			t.Fatalf("%+v", tok)
		}
	}
	e, err := Parse(source)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := e.Match(Exchange{URL: "https://a/?b=c", Color: "not"}); !ok || err != nil {
		t.Fatal(ok, err)
	}
}

func TestConditionErrorRange(t *testing.T) {
	for source, want := range map[string]string{
		`note:订单 AND wrong:x`: "wrong", `note:订单 AND response.status>=bad`: "bad", `note:"abc`: `"abc`, `request.json.a[-1]=2`: "request.json.a[-1]", `(color:red `: "", `note:x OR `: "",
	} {
		_, err := Parse("request.method=GET", source)
		d, ok := errors.AsType[*Error](err)
		if !ok || d.Line != 2 || source[d.Start:d.End] != want || want == "" && d.Start != len(source) {
			t.Errorf("%s: %#v", source, err)
		}
	}
}
