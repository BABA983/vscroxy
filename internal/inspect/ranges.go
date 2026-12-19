package inspect

import (
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/locales"
)

// ByteSpan uses inclusive offsets, like Content-Range. Total is positive.
type ByteSpan struct{ First, Last, Total uint64 }

func ByteRanges(method string, status int, req, res http.Header) HTTPTopic {
	if status != 206 && status != 416 && req.Get("Range") == "" && res.Get("Content-Range") == "" && res.Get("Accept-Ranges") == "" {
		return HTTPTopic{}
	}
	t := HTTPTopic{Summary: strconv.Itoa(status), Note: locales.RangeAdvertised()}
	if req.Get("Range") != "" {
		t.Rules = append(t.Rules, HTTPRule{Request: "Range", Label: "Range", Detail: locales.HttpFieldRange()})
	}
	if res.Get("Content-Range") != "" {
		t.Rules = append(t.Rules, HTTPRule{Response: "Content-Range", Label: "Content-Range", Detail: locales.HttpFieldContentRange()})
	}
	if res.Get("Accept-Ranges") != "" {
		t.Rules = append(t.Rules, HTTPRule{"", "Accept-Ranges", "Accept-Ranges", locales.RangeAdvertised()})
	}
	if req.Get("If-Range") != "" {
		t.Rules = append(t.Rules, HTTPRule{Request: "If-Range", Label: "If-Range", Detail: locales.RangeValidator()})
	}
	media, _, _ := mime.ParseMediaType(res.Get("Content-Type"))
	unit, raw, _ := strings.Cut(strings.TrimSpace(res.Get("Content-Range")), " ")
	part, size, _ := strings.Cut(raw, "/")
	total, err := strconv.ParseUint(size, 10, 64)
	bytes := strings.EqualFold(unit, "bytes") && len(res.Values("Content-Range")) == 1
	switch {
	case method != "GET" && method != "" && (req.Get("Range") != "" || status == 206 || status == 416):
		t.Note = locales.RangeMethod()
	case status == 416:
		t.Note = locales.RangeRejected()
		if bytes && part == "*" && err == nil {
			t.Summary = fmt.Sprintf("416 · %d B", total)
		}
	case status == 206 && media == "multipart/byteranges":
		t.Note = locales.RangeMulti()
	case status == 206:
		t.Note = locales.RangeUnclear()
		left, right, _ := strings.Cut(part, "-")
		first, e1 := strconv.ParseUint(left, 10, 64)
		last, e2 := strconv.ParseUint(right, 10, 64)
		if bytes && e1 == nil && e2 == nil && first <= last && err == nil && last < total {
			t.Span = &ByteSpan{first, last, total}
			t.Summary = fmt.Sprintf("206 · %d / %d B", last-first+1, total)
			t.Note = locales.RangePartial()
		}
	case status == 200 && req.Get("Range") != "":
		t.Note = locales.RangeFull()
		if req.Get("If-Range") != "" {
			t.Note += " " + locales.RangeValidator()
		}
	case req.Get("Range") != "" || res.Get("Content-Range") != "":
		t.Note = locales.RangeOther()
	}
	return t
}
