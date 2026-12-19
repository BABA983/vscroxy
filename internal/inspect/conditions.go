package inspect

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/baba983/vscroxy/locales"
)

func Preconditions(method string, status int, req, res http.Header) HTTPTopic {
	t := HTTPTopic{Summary: method + " · " + strconv.Itoa(status)}
	read := method == "GET" || method == "HEAD"
	for _, name := range []string{"If-Match", "If-Unmodified-Since", "If-None-Match", "If-Modified-Since"} {
		v := req.Get(name)
		if v == "" {
			continue
		}
		var detail string
		switch name {
		case "If-Match":
			detail = locales.ConditionStrong()
			if v == "*" {
				detail = locales.ConditionExists()
			}
		case "If-Unmodified-Since":
			detail = locales.HttpFieldIfUnmodifiedSince()
			if req.Get("If-Match") != "" {
				detail = locales.ConditionMatchFirst()
			}
		case "If-None-Match":
			detail = locales.ConditionWeak()
			if v == "*" && !read {
				detail = locales.ConditionCreate()
			}
		case "If-Modified-Since":
			detail = locales.HttpFieldIfModifiedSince()
			if !read {
				detail = locales.ConditionReadOnly()
			} else if req.Get("If-None-Match") != "" {
				detail = locales.FieldTagFirst()
			}
		}
		t.Rules = append(t.Rules, HTTPRule{Request: name, Label: name, Detail: detail})
	}
	switch status {
	case 304:
		t.Note = locales.Field304()
		if !read {
			t.Note = locales.ConditionReadOnly()
		}
	case 412:
		t.Note = locales.ConditionFailed()
	case 428:
		t.Note = locales.ConditionRequired()
	default:
		if len(t.Rules) == 0 {
			return HTTPTopic{}
		}
		t.Note = locales.ConditionUnknown()
	}
	if len(t.Rules) == 0 {
		t.Note += " " + locales.ConditionMissing()
	}
	if tag := res.Get("ETag"); tag != "" {
		detail := locales.ConditionStrong()
		if strings.HasPrefix(tag, "W/") {
			detail = locales.FieldWeakTag()
		}
		t.Rules = append(t.Rules, HTTPRule{Response: "ETag", Label: "ETag", Detail: detail})
	}
	if res.Get("Last-Modified") != "" {
		t.Rules = append(t.Rules, HTTPRule{Response: "Last-Modified", Label: "Last-Modified", Detail: locales.HttpFieldLastModified()})
	}
	return t
}
