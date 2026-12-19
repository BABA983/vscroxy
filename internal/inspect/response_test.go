package inspect

import (
	"encoding/base64"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRetryDelay(t *testing.T) {
	at := time.Unix(1735689640, 0)
	clock, source := ResponseClock(http.Header{"Date": {"Wed, 01 Jan 2025 00:00:00 GMT"}}, at)
	if source != "Date" || clock.Unix() != 1735689600 {
		t.Fatal(clock, source)
	}
	if fallback, source := ResponseClock(nil, at); source != "" || !fallback.Equal(at) {
		t.Fatal(fallback, source)
	}
	for _, tc := range []struct {
		value          string
		seconds        int64
		calculated, ok bool
	}{
		{"0", 0, false, true}, {"45", 45, false, true}, {"-1", 0, false, false}, {"+1", 0, false, false}, {"1.5", 0, false, false}, {"9223372036854775808", 0, false, false},
		{"Wed, 01 Jan 2025 00:01:12 GMT", 72, true, true}, {"Tue, 31 Dec 2024 23:59:59 GMT", 0, true, true},
	} {
		t.Run(tc.value, func(t *testing.T) {
			n, calc, ok := RetryDelay(http.Header{"Retry-After": {tc.value}}, clock)
			if n != tc.seconds || calc != tc.calculated || ok != tc.ok {
				t.Fatal(n, calc, ok)
			}
		})
	}
	for _, lines := range [][]string{nil, {"1", "2"}, {"Wed, 01 Jan 2025 00:01:12 GMT"}} {
		if _, _, ok := RetryDelay(http.Header{"Retry-After": lines}, time.Time{}); ok {
			t.Fatal("ambiguous delay")
		}
	}
	h := http.Header{}
	h.Set("RateLimit-Remaining", "0")
	h.Set("X-RateLimit-Limit", "100")
	h.Set("X-RateLimit-Remaining", "-1")
	if got := QuotaFields(h); !slices.Equal(got, []string{"RateLimit-Remaining", "X-RateLimit-Limit"}) {
		t.Fatal(got)
	}
}

func TestChallengeSchemesAndTimes(t *testing.T) {
	got := ChallengeSchemes([]string{`Basic realm="x, Digest y", bearer realm="private", error="internal"`, "Negotiate private", "Unknown private"})
	if !slices.Equal(got, []string{"Basic", "Bearer", "Negotiate"}) {
		t.Fatal(got)
	}
	bearer := func(payload string) http.Header {
		return http.Header{"Authorization": {"Bearer e30." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".YQ"}}
	}
	claims := bearer(`{"iat":1,"nbf":41,"exp":40,"sub":"private"}`)
	for _, tc := range []struct {
		clock          int64
		early, expired bool
	}{{39, true, false}, {40, true, true}, {41, false, true}} {
		stamps, ok := BearerTimes(claims, time.Unix(tc.clock, 0))
		if !ok || len(stamps) != 3 || stamps[0].Time.Unix() != 1 || stamps[1].Outside != tc.early || stamps[2].Outside != tc.expired {
			t.Fatal(stamps)
		}
	}
	for _, h := range []http.Header{bearer(`{"exp":"40"}`), bearer(`{"exp":1,"exp":2}`), bearer(`{"exp":253402300800}`), {"Authorization": {"Bearer a.b.c"}}, bearer(strings.Repeat(" ", 17000) + `{"exp":1}`)} {
		if v, _ := BearerTimes(h, time.Time{}); len(v) != 0 {
			t.Fatal("trusted invalid times")
		}
	}
}

func TestGraphQLResponse(t *testing.T) {
	const partial = `{"data":{"a":null},"errors":[{"message":"private","path":["a",2,"name"]},{"message":"bad","path":["x",-1]},{"message":"missing"}]}`
	for _, tc := range []struct {
		name, target, request, body   string
		errors                        int
		partial, inferred, incomplete bool
	}{
		{"REST", "/orders", "", partial, 0, false, false, false},
		{"operation", "/api", `{"query":"{a}"}`, partial, 3, true, false, false},
		{"endpoint", "/graphql", "", partial, 3, true, true, false},
		{"null", "/graphql", "", `{"data":null,"errors":[{"message":"oops"}]}`, 1, false, true, false},
		{"success", "/graphql", "", `{"data":{},"errors":[]}`, 0, false, false, false},
		{"malformed", "/graphql", "", partial + "x", 0, false, true, true},
		{"at limit", "/graphql", "", partial + strings.Repeat(" ", InsightBodyLimit-len(partial)), 3, true, true, false},
		{"too large", "/graphql", "", partial + strings.Repeat(" ", InsightBodyLimit-len(partial)+1), 0, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := GraphQLResponse("POST", tc.target, "application/json", tc.request, "application/json", tc.body, false)
			if g.Errors != tc.errors || g.Partial != tc.partial || g.Inferred != tc.inferred || g.Incomplete != tc.incomplete {
				t.Fatal(g)
			}
			if g.Partial && !slices.Equal(g.Paths, []string{"a[2].name", "", ""}) {
				t.Fatal(g.Paths)
			}
		})
	}
	many := `{"errors":[` + strings.Repeat(`{"message":"x"},`, 8) + `{"message":"y"}]}`
	if g := GraphQLResponse("GET", "/api", "", "", "application/graphql-response+json; charset=utf-8", many, false); g.Errors != 9 || len(g.Paths) != 8 || g.Inferred {
		t.Fatal(g)
	}
}
