package condition

import (
	"errors"
	"strings"
	"testing"
)

func TestFieldContracts(t *testing.T) {
	for _, f := range Fields {
		path := f.Path
		if strings.HasSuffix(path, ".") {
			path += "name"
		}
		if f.Description == "" || f.Phase == "" || f.Type == "" || f.Cost == "" || len(f.Operators) == 0 {
			t.Fatal(path)
		}
		for _, op := range f.Operators {
			source := "request.host=note OR NOT (" + path + op + "1)"
			e, err := Parse("request.method=POST", source)
			if err != nil {
				t.Fatal(source, err)
			}
			err = e.ValidateRewrite()
			if path == "note" || path == "color" {
				d, ok := errors.AsType[*Error](err)
				if f.Phase != PhaseCapture || !ok || d.Line != 2 || source[d.Start:d.End] != path {
					t.Fatalf("%s: %#v", source, err)
				}
			} else if err != nil {
				t.Fatal(source, err)
			}
		}
	}
}
