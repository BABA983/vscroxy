package inspect

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestServerTiming(t *testing.T) {
	h := http.Header{"server-timing": {`db;desc="read, \"hot\"; shard";DUR=12.35;dur=1, cache;desc=HIT`, `db;dur=0, invalid name;dur=1`}}
	got, limited := ServerTiming(h, http.Header{"Server-Timing": {`app;dur="1.25"`}})
	want := []ServerMetric{{"db", `read, "hot"; shard`, 12350 * time.Microsecond}, {"cache", "HIT", -1}, {"db", "", 0}, {"app", "", 1250 * time.Microsecond}}
	if limited || !slices.Equal(got, want) {
		t.Fatalf("got %+v, limited %t", got, limited)
	}
	for _, v := range []string{"NaN", "Inf", "-2", "1e100", "4ms", ""} {
		got, _ := ServerTiming(http.Header{"Server-Timing": {"db;dur=" + v}}, nil)
		if len(got) != 1 || got[0].Duration != -1 {
			t.Fatalf("%q: %+v", v, got)
		}
	}
	got, limited = ServerTiming(http.Header{"Server-Timing": {strings.Repeat("db,", 65)}}, nil)
	if len(got) != 64 || !limited {
		t.Fatal("unbounded metric list")
	}
}
