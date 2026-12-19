// Package condition defines HTTP predicates shared by capture search and rules.
package condition

import (
	"fmt"
	"strconv"
	"strings"
)

type Field struct {
	Path                    string
	Response, Body, Numeric bool
	Values                  []string
}

// A trailing dot introduces a name supplied by the user.
var Fields = []Field{
	{Path: "request.host"}, {Path: "request.method", Values: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}},
	{Path: "request.path"}, {Path: "request.url"}, {Path: "request.scheme", Values: []string{"http", "https"}},
	{Path: "request.query"}, {Path: "request.query."}, {Path: "request.header."},
	{Path: "request.body", Body: true}, {Path: "request.json.", Body: true},
	{Path: "request.size", Numeric: true},
	{Path: "response.status", Response: true, Numeric: true, Values: []string{"200", "201", "204", "301", "304", "400", "401", "403", "404", "500", "502", "503"}},
	{Path: "response.header.", Response: true}, {Path: "response.body", Response: true, Body: true},
	{Path: "response.json.", Response: true, Body: true}, {Path: "response.size", Response: true, Numeric: true},
	{Path: "body", Body: true, Response: true}, {Path: "duration", Response: true, Numeric: true},
	{Path: "client.app"}, {Path: "client.ip"}, {Path: "server.ip", Response: true}, {Path: "graphql.operation"},
	{Path: "note"}, {Path: "color"},
}

var HeaderNames = []string{"Content-Type", "Cache-Control", "Content-Encoding", "Accept", "Accept-Encoding", "Accept-Language", "Content-Length", "Content-Disposition", "Location", "Origin", "Referer", "User-Agent", "Vary"}
var ContentTypes = []string{"image", "json", "html", "css", "javascript", "video", "audio"}

func Lookup(path string) (Field, bool) {
	for _, f := range Fields {
		if !strings.HasSuffix(f.Path, ".") {
			if path == f.Path {
				return f, true
			}
			continue
		}
		if strings.HasPrefix(path, f.Path) && len(path) > len(f.Path) || strings.HasSuffix(f.Path, ".json.") && strings.HasPrefix(path, strings.TrimSuffix(f.Path, ".")+"[") {
			return f, true
		}
	}
	return Field{}, false
}

// JSONPath parses a relative path such as data[0].name or [0].id.
// Keys are strings and array indexes are non-negative ints.
func JSONPath(s string) ([]any, error) {
	var out []any
	bad := fmt.Errorf("invalid JSON field path")
	for s != "" {
		if s[0] == '[' {
			n, rest, ok := strings.Cut(s[1:], "]")
			i, err := strconv.Atoi(n)
			if !ok || err != nil || i < 0 || strconv.Itoa(i) != n {
				return nil, bad
			}
			out = append(out, i)
			s = rest
		} else {
			if len(out) > 0 {
				if s[0] != '.' {
					return nil, bad
				}
				s = s[1:]
			}
			i := strings.IndexAny(s, ".[]")
			if i < 0 {
				i = len(s)
			}
			if i == 0 {
				return nil, bad
			}
			out = append(out, s[:i])
			s = s[i:]
		}
	}
	if len(out) == 0 {
		return nil, bad
	}
	return out, nil
}
