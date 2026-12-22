// Package condition defines HTTP predicates shared by capture search and rules.
package condition

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type FieldType string
type Phase string
type Cost string

const (
	TypeText   FieldType = "text"
	TypeNumber FieldType = "number"
	TypeJSON   FieldType = "json"

	PhaseRequest  Phase = "request"
	PhaseResponse Phase = "response"
	PhaseCapture  Phase = "capture" // annotations added after the exchange

	CostMetadata Cost = "metadata"
	CostBody     Cost = "body" // contains can stream; equality needs full text
	CostJSON     Cost = "json"
	CostGraphQL  Cost = "graphql" // URL for GET, request body for POST
)

type Field struct {
	Path                    string
	Type                    FieldType
	Operators               []string
	Description             string
	Cost                    Cost
	Phase                   Phase
	Response, Body, Numeric bool
	Values                  []string
}

func field(path string, kind FieldType, phase Phase, cost Cost, description string, values ...string) Field {
	ops := []string{":", "="}
	if kind == TypeNumber {
		ops = []string{"=", ">", ">=", "<", "<="}
	}
	return Field{Path: path, Type: kind, Phase: phase, Cost: cost, Description: description, Values: values, Operators: ops,
		Response: phase == PhaseResponse, Body: cost == CostBody || cost == CostJSON, Numeric: kind == TypeNumber}
}

// A trailing dot introduces a name supplied by the user.
var Fields = []Field{
	field("request.host", TypeText, PhaseRequest, CostMetadata, "Host without port; *.example.com matches subdomains"),
	field("request.method", TypeText, PhaseRequest, CostMetadata, "HTTP method", "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"),
	field("request.path", TypeText, PhaseRequest, CostMetadata, "URL path without query"),
	field("request.url", TypeText, PhaseRequest, CostMetadata, "Full request URL"),
	field("request.scheme", TypeText, PhaseRequest, CostMetadata, "URL scheme", "http", "https"),
	field("request.query", TypeText, PhaseRequest, CostMetadata, "Raw query without the leading ?"),
	field("request.query.", TypeText, PhaseRequest, CostMetadata, "Decoded query parameter by name"),
	field("request.header.", TypeText, PhaseRequest, CostMetadata, "Request header by name"),
	field("request.body", TypeText, PhaseRequest, CostBody, "Request body text"),
	field("request.json.", TypeJSON, PhaseRequest, CostJSON, "Request JSON value by path"),
	field("request.size", TypeNumber, PhaseRequest, CostMetadata, "Request size in bytes"),
	field("response.status", TypeNumber, PhaseResponse, CostMetadata, "HTTP status code", "200", "201", "204", "301", "304", "400", "401", "403", "404", "500", "502", "503"),
	field("response.header.", TypeText, PhaseResponse, CostMetadata, "Response header by name"),
	field("response.body", TypeText, PhaseResponse, CostBody, "Response body text"),
	field("response.json.", TypeJSON, PhaseResponse, CostJSON, "Response JSON value by path"),
	field("response.size", TypeNumber, PhaseResponse, CostMetadata, "Response size in bytes"),
	field("body", TypeText, PhaseResponse, CostBody, "Either request or response body text"),
	field("duration", TypeNumber, PhaseResponse, CostMetadata, "Elapsed time in milliseconds"),
	field("client.app", TypeText, PhaseRequest, CostMetadata, "Client application"),
	field("client.ip", TypeText, PhaseRequest, CostMetadata, "Client IP address"),
	field("server.ip", TypeText, PhaseResponse, CostMetadata, "Upstream IP address"),
	field("graphql.operation", TypeText, PhaseRequest, CostGraphQL, "Selected GraphQL operation name"),
	field("note", TypeText, PhaseCapture, CostMetadata, "Capture note"),
	field("color", TypeText, PhaseCapture, CostMetadata, "Capture color"),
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

type everyItem struct{}

// EveryItem is the key JSONPattern gives for [*], every item of a list.
var EveryItem everyItem

// JSONPath parses a relative path such as data[0].name or [0].id.
// Keys are strings and array indexes are non-negative ints.
func JSONPath(s string) ([]any, error) {
	keys, err := JSONPattern(s)
	if err == nil && slices.Contains(keys, any(EveryItem)) {
		return nil, fmt.Errorf("a condition needs one item, such as [0], not [*]")
	}
	return keys, err
}

// JSONPattern is JSONPath for a path that may name every item of a list, as
// in data[*].name.
func JSONPattern(s string) ([]any, error) {
	var out []any
	bad := fmt.Errorf("invalid JSON field path")
	for s != "" {
		if s[0] == '[' {
			n, rest, ok := strings.Cut(s[1:], "]")
			if ok && n == "*" {
				out, s = append(out, EveryItem), rest
				continue
			}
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
