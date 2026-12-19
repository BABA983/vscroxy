package inspect

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func seriesFixture() []Exchange {
	var rows []Exchange
	for i, code := range []int{200, 304, 200, 503, 429, 200} {
		rows = append(rows, Exchange{
			ID: i + 1, Method: "GET", Scheme: "https", Host: "shop.test", Path: "/projects", Status: code,
			At: time.Unix([]int64{0, 5, 7, 10, 15, 20}[i], 0), Elapsed: 80 * time.Millisecond,
			Request: http.Header{"Accept-Language": {"en"}}, Response: http.Header{},
		})
	}
	rows[0].Response.Set("ETag", `"one"`)
	rows[0].Response.Set("Vary", "Accept-Language")
	rows[1].Request.Set("If-None-Match", `W/"one"`)
	rows[1].Response = rows[0].Response.Clone()
	rows[2].Path += "?page=2"
	rows[4].Response.Set("Retry-After", "6")
	rows[5].Request.Set("Accept-Language", "zh")
	rows[5].Response.Set("ETag", `"two"`)
	return rows
}

func seriesOf(rows []Exchange) Series {
	return AnalyzeSeries(len(rows)-1, func(i int) Exchange { return rows[i] })
}

func TestSeriesEvidence(t *testing.T) {
	rows := seriesFixture()
	s := seriesOf(rows)
	if len(s.Points) != 6 || s.Repeats != 4 || s.OK != 2 || s.Unmodified != 1 || s.Period != 5*time.Second {
		t.Fatalf("summary %+v", s)
	}
	p := s.Points
	if !p[1].ValidatorMatch || !p[1].SameTag || !p[2].Similar || p[4].After != 4 || p[5].After != 5 || p[5].RetryAfter != 6*time.Second || p[5].Gap != 5*time.Second || !p[5].ChangedTag || !p[5].VaryChanged {
		t.Fatalf("points %+v", p)
	}
	rows[4].Response.Set("Retry-After", time.Unix(25, 0).UTC().Format(http.TimeFormat))
	if got := seriesOf(rows).Points[5].RetryAfter; got != 10*time.Second {
		t.Fatal(got)
	}
	rows[4].Response.Set("Retry-After", "9999999999999999999")
	rows[1].Response.Set("Vary", "*")
	rows[1].Request.Set("If-None-Match", `"other"`)
	p = seriesOf(rows).Points
	if p[5].RetryAfter >= 0 || p[5].VaryChanged || !p[5].VaryStar || p[1].ValidatorMatch {
		t.Fatalf("unproven evidence %+v", p)
	}
}

func TestSeriesControls(t *testing.T) {
	for name, change := range map[string]func(*Exchange){
		"origin":  func(x *Exchange) { x.Host = "other.test" },
		"scheme":  func(x *Exchange) { x.Scheme = "http" },
		"method":  func(x *Exchange) { x.Method = "POST" },
		"path":    func(x *Exchange) { x.Path = "/Projects" },
		"process": func(x *Exchange) { x.Process = "other" },
		"future":  func(x *Exchange) { x.At = time.Unix(50, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			r := seriesFixture()[:2]
			change(&r[0])
			if len(seriesOf(r).Points) > 1 {
				t.Fatal("unrelated capture")
			}
		})
	}
	for _, body := range []string{"different", strings.Repeat("x", 4097)} {
		r := seriesFixture()
		for i := range r {
			r[i].Body = body
		}
		if body == "different" {
			r[5].Body = "other"
		}
		if s := seriesOf(r); s.Repeats != 0 || s.Period != 0 || s.Points[5].After != 0 {
			t.Fatal(s)
		}
	}
	r := seriesFixture()
	r[3].At = time.Unix(8, 0)
	if seriesOf(r).Period != 0 {
		t.Fatal("irregular gaps called polling")
	}
	r = seriesFixture()
	r[5].Elapsed = 6 * time.Second
	if s := seriesOf(r); s.Period != 0 || s.Points[5].After != 0 {
		t.Fatal(s)
	}
	r = seriesFixture()[3:5]
	r[1].At = r[0].At.Add(121 * time.Second)
	if seriesOf(r).Points[1].After != 0 {
		t.Fatal("late request called retry")
	}
	r[1].At = r[0].At.Add(time.Second)
	r[1].Request.Set("Cookie", "changed")
	if s := seriesOf(r); s.Repeats != 0 || s.Points[1].After != 0 {
		t.Fatal(s)
	}
}

func TestSeriesReadBound(t *testing.T) {
	for _, dense := range []bool{false, true} {
		calls := 0
		x := seriesFixture()[0]
		s := AnalyzeSeries(99999, func(i int) Exchange {
			calls++
			if i < 99999 && !dense {
				return Exchange{}
			}
			x.ID = i + 1
			return x
		})
		t.Logf("dense=%v reads=%d retained=%d", dense, calls, len(s.Points))
		if !s.Limited || dense && (calls != 16 || len(s.Points) != 16) || !dense && (calls != 513 || len(s.Points) != 1) {
			t.Fatal("unexpected window")
		}
	}
}
