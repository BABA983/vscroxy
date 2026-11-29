package app

import (
	"reflect"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/locales"
)

// The format menu reads as three groups — how the body is read, its text
// forms and its bytes — and the reading the reader chose keeps its name
// across that order, whatever place it takes among the formats.
func TestResponseFormatMenuKeepsItsGroupsAndTheChosenReading(t *testing.T) {
	a := workspaceApp()
	d := a.newDocument(savedRequest{Method: "GET", URL: "https://api.example.com/projects"}, "")
	d.response = &capture.Flow{Status: 200, ResponseBody: `{"ok":true}`}
	// Pretty moved from the fifth entry to the second: a stored place would
	// now show Preview instead.
	d.responseView = responseFormatIndex("Pretty")
	if got := d.responseFormat(); got != "Pretty" {
		t.Fatalf("the chosen format reads as %q after the reorder", got)
	}

	items := a.responseFormatActions(d)
	var order []string
	var groups []string
	for _, item := range items {
		order = append(order, item.label)
		groups = append(groups, item.group)
		if item.id == "response.format" && item.icon == nil {
			t.Fatalf("%q has no icon", item.label)
		}
	}
	if want := []string{"Auto", "Pretty", "Preview", "Raw", "Hex", "Base64", locales.QueryJson()}; !reflect.DeepEqual(order, want) {
		t.Fatalf("menu order is %v, want %v", order, want)
	}
	// A group change draws the separator.
	if want := []string{"format-auto", "format-read", "format-read", "format-text", "format-bytes", "format-bytes", "format-query"}; !reflect.DeepEqual(groups, want) {
		t.Fatalf("menu groups are %v, want %v", groups, want)
	}
	for _, item := range items {
		switch item.label {
		case "Pretty":
			if item.check != checkOn {
				t.Fatal("Pretty is not the checked format")
			}
		case "Preview":
			if item.check != checkOff {
				t.Fatal("Preview reads as chosen")
			}
		}
	}
}
