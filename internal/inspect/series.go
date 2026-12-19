package inspect

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Exchange borrows only recorded metadata and the inline request body. Never
// load a spill file or assume a truncated preview represents the whole body.
type Exchange struct {
	ID, Status                          int
	Scheme, Host, Method, Path, Process string
	At                                  time.Time
	Elapsed                             time.Duration
	Request, Response                   http.Header
	Body                                string
	Partial                             bool
}

type Series struct {
	Points                  []SeriesPoint
	Repeats, OK, Unmodified int
	Period                  time.Duration
	Limited                 bool
}

type SeriesPoint struct {
	ID, Status                                  int
	At                                          time.Time
	Similar, QueryChanged, BodyUnknown          bool
	After, PriorStatus                          int
	Gap, RetryAfter                             time.Duration
	CacheBase                                   int
	HasTag, SameTag, ChangedTag, ValidatorMatch bool
	Vary, VaryChanged, VaryStar                 bool
}

func (p *SeriesPoint) compareRequest(a, b Exchange) {
	p.QueryChanged = a.Path != b.Path
	p.BodyUnknown = a.Partial || b.Partial || len(a.Body) > 4096 || len(b.Body) > 4096
	p.Similar = p.QueryChanged || p.BodyUnknown || a.Body != b.Body
	for _, k := range []string{"Authorization", "Cookie", "Content-Type"} {
		if !slices.Equal(a.Request.Values(k), b.Request.Values(k)) {
			p.Similar = true
		}
	}
}

const SeriesLookback = 512

// AnalyzeSeries looks back from the selected capture, never from the end of
// the table. An empty exchange marks an ineligible row. The result retains
// neither bodies nor header values.
func AnalyzeSeries(index int, read func(int) Exchange) Series {
	current := read(index)
	if current.At.IsZero() || current.Host == "" || current.Method == "" || current.Path == "" {
		return Series{}
	}
	path, _, _ := strings.Cut(current.Path, "?")
	rows := []Exchange{current}
	i := index - 1
	for ; i >= max(0, index-SeriesLookback) && len(rows) < 16; i-- {
		x := read(i)
		if x.Method != current.Method || x.Scheme != current.Scheme || !strings.EqualFold(x.Host, current.Host) || x.Process != current.Process || x.At.IsZero() || x.At.After(current.At) {
			continue
		}
		if p, _, _ := strings.Cut(x.Path, "?"); p == path {
			rows = append(rows, x)
		}
	}
	slices.Reverse(rows)
	slices.SortStableFunc(rows, func(a, b Exchange) int { return a.At.Compare(b.At) })
	s := Series{Limited: i >= 0}
	var prev, cache Exchange
	var gaps []time.Duration
	for j, x := range rows {
		p := SeriesPoint{ID: x.ID, Status: x.Status, At: x.At, RetryAfter: -1}
		if j < len(rows)-1 {
			p.compareRequest(x, current)
		}
		if p.Similar {
			s.Points = append(s.Points, p)
			continue
		}
		if !prev.At.IsZero() {
			s.Repeats++
			p.Gap = x.At.Sub(prev.At)
			// Live timestamps mark completion; imports may mark start. Reject
			// potential overlap under either convention.
			if p.Gap > max(prev.Elapsed, x.Elapsed) {
				gaps = append(gaps, p.Gap)
				if prev.Status == 429 || p.Gap <= 2*time.Minute && (prev.Status == 408 || prev.Status >= 500 && prev.Status < 600) {
					p.After, p.PriorStatus = prev.ID, prev.Status
					p.RetryAfter = retryDelay(prev)
				}
			} else {
				gaps = nil
			}
		}
		if (x.Method == "GET" || x.Method == "HEAD") && (x.Status == 200 || x.Status == 304) {
			if x.Status == 200 {
				s.OK++
			} else {
				s.Unmodified++
			}
			p.cacheEvidence(cache, x)
			cache = x
		}
		prev = x
		s.Points = append(s.Points, p)
	}
	if len(gaps) >= 3 {
		last := gaps[len(gaps)-3:]
		period := Median(last)
		if period >= time.Second && slices.Min(last) >= period-period/10 && slices.Max(last)-period <= period/10 {
			s.Period = period
		}
	}
	return s
}

func retryDelay(x Exchange) time.Duration {
	values := x.Response.Values("Retry-After")
	if len(values) != 1 {
		return -1
	}
	v := strings.TrimSpace(values[0])
	if seconds, err := strconv.ParseUint(v, 10, 33); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if date, err := http.ParseTime(v); err == nil {
		return max(0, date.Sub(x.At))
	}
	return -1
}

func entityTag(h http.Header, field string) string {
	values := h.Values(field)
	if len(values) != 1 {
		return ""
	}
	tag := strings.TrimPrefix(strings.TrimSpace(values[0]), "W/")
	if len(tag) < 2 || tag[0] != '"' || tag[len(tag)-1] != '"' || strings.ContainsAny(tag[1:len(tag)-1], "\" \t\r\n") {
		return ""
	}
	return tag
}

func (p *SeriesPoint) cacheEvidence(prev, x Exchange) {
	tag := entityTag(x.Response, "ETag")
	p.HasTag = tag != ""
	if !prev.At.IsZero() {
		p.CacheBase = prev.ID
		prior := entityTag(prev.Response, "ETag")
		p.ValidatorMatch = prior != "" && entityTag(x.Request, "If-None-Match") == prior
		if prior != "" && tag != "" {
			p.SameTag = tag == prior
			p.ChangedTag = !p.SameTag
		}
	}
	for _, h := range []http.Header{prev.Response, x.Response} {
		for _, line := range h.Values("Vary") {
			for field := range strings.SplitSeq(line, ",") {
				field = strings.TrimSpace(field)
				if field == "" {
					continue
				}
				p.Vary = true
				if field == "*" {
					p.VaryStar = true
					p.VaryChanged = false
					return
				}
				if !prev.At.IsZero() && !slices.Equal(prev.Request.Values(field), x.Request.Values(field)) {
					p.VaryChanged = true
				}
			}
		}
	}
}
