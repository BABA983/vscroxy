package app

import (
	"strings"
	"testing"
)

// A URL field at rest keeps the scheme and the whole host: the host is what
// says where the request goes, and eliding it hid that behind the path.
func TestURLFieldKeepsItsHostAndElidesThePath(t *testing.T) {
	long := "https://very-long-subdomain.api.example.com/v1/projects/12345/details?include=everything&page=2"
	// A monospace measure, one unit per rune, so the expected strings read
	// as the widths they take.
	measure := func(s string) float32 { return float32(len([]rune(s))) }
	widthOf := func(s string) float32 { return measure(s) }

	if got := elideURL(long, 500, measure); got != long {
		t.Fatalf("a URL that fits was cut to %q", got)
	}

	// Wide enough for the host and part of the path.
	wide := widthOf("https://very-long-subdomain.api.example.com/v1/proj…")
	got := elideURL(long, wide, measure)
	host := "https://very-long-subdomain.api.example.com/v1/"
	if !strings.HasPrefix(got, host) {
		t.Fatalf("the whole host is not kept: %q", got)
	}
	if !strings.HasSuffix(got, "…") || strings.Count(got, "…") != 1 {
		t.Fatalf("the path does not end in one ellipsis: %q", got)
	}
	if measure(got) > wide {
		t.Fatalf("%q is %v wide, past %v", got, measure(got), wide)
	}

	// Too narrow for the host: its start goes, but the TLD and the start of
	// the path stay.
	narrow := float32(30)
	got = elideURL(long, narrow, measure)
	if !strings.HasPrefix(got, "https://…") {
		t.Fatalf("the narrow field does not elide the start of the host: %q", got)
	}
	if !strings.Contains(got, "example.com/") {
		t.Fatalf("the narrow field lost the TLD or the path's start: %q", got)
	}
	if strings.Contains(got, "very-long") {
		t.Fatalf("the narrow field kept the host's start: %q", got)
	}
	if !strings.HasSuffix(got, "…") || measure(got) > narrow {
		t.Fatalf("%q is %v wide or does not end in an ellipsis, past %v", got, measure(got), narrow)
	}

	// The query is part of the end that gives way.
	query := "https://api.example.com/search?q=long+query&page=2"
	got = elideURL(query, widthOf("https://api.example.com/search?")+2, measure)
	if !strings.HasPrefix(got, "https://api.example.com/search?") || !strings.HasSuffix(got, "…") {
		t.Fatalf("the query did not give way at its end: %q", got)
	}
}
