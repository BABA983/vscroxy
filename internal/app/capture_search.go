package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/condition"
	"github.com/baba983/vscroxy/internal/graphql"
	"github.com/baba983/vscroxy/internal/inspect"
	"github.com/baba983/vscroxy/locales"
)

// Free text is a scope, just like a URL pattern. Only the explicit body
// conditions participate in the view's All/Any choice.
type captureTerms struct {
	free, body string
	expr       *condition.Expr
	field      fieldMatch
	any        bool
}

func (t captureTerms) hasBody() bool {
	return t.body != "" || t.expr != nil || t.field.body()
}

// GraphQL selection can require the full POST body even when the operation
// column is hidden. Search must not depend on which columns were mounted.
func needsCaptureBody(e *condition.Expr) bool {
	return e.NeedsBody() || e.UsesField("graphql.operation")
}

func (a *app) captureTerms(view *captureView) captureTerms {
	text := strings.TrimSpace(a.query)
	if isExpression(text) || strings.ContainsAny(text, "*?") || len(text) > 1 && text[0] == '/' && text[len(text)-1] == '/' {
		text = "" // URL patterns already ran in captureSearch.
	}
	t := captureTerms{free: strings.ToLower(text), body: view.body, any: a.filterAny}
	if a.filterTriage.Field.body() {
		t.field = a.filterTriage.Field
	}
	if e := a.compiled.expr; e != nil && needsCaptureBody(e) {
		t.expr = e
	}
	return t
}

func exchangeOf(f *flow) condition.Exchange {
	path, query, _ := strings.Cut(f.path, "?")
	x := condition.Exchange{
		Host: f.host, Path: path, RawQuery: query, Method: f.method, URL: f.url, Scheme: f.scheme,
		RequestHeader: f.reqHeader, ResponseHeader: f.respHeader, RequestBody: f.reqBody, ResponseBody: f.resBody,
		Status: f.status, RequestSize: f.wireSize(), ResponseSize: f.resSize, Duration: f.millis,
		ClientApp: f.process, ClientIP: clientAddress(f.conn.client), ServerIP: f.conn.remote,
		Note: f.note, Color: f.color,
	}
	// Some imported rows carry only the original URL, without the table columns.
	if f.url != "" && (f.host == "" || f.path == "") {
		if u, err := url.Parse(f.url); err == nil {
			x.Host, x.Scheme = u.Hostname(), u.Scheme
			x.Path, x.RawQuery, _ = strings.Cut(u.RequestURI(), "?")
		}
	}
	return x
}

// Store the location, never copies of captured values in the result list.
type captureHit struct {
	field, term string
}

func metadataHit(f *flow, term string) captureHit {
	contains := func(text string) bool { return text != "" && fuzzyContainsFold(text, term) }
	if contains(f.url) || f.url == "" && literalURLMatch(f.host, f.path, term) {
		return captureHit{"url", term}
	}
	for _, part := range []struct {
		text  string
		label func() string
	}{
		{f.method, locales.Method}, {f.process, locales.Client}, {f.note, locales.Note},
		{f.conn.client, locales.Client}, {f.conn.remote, locales.RemoteIp}, {f.color, locales.Color},
		{f.resProto, locales.Protocol}, {f.conn.error, locales.UpstreamError},
	} {
		if contains(part.text) {
			return captureHit{part.label(), term}
		}
	}
	if f.status != 0 && len(term) <= 3 && contains(strconv.Itoa(f.status)) {
		return captureHit{locales.Status(), term}
	}
	header := func(h http.Header) bool {
		for name, values := range h {
			if contains(name) {
				return true
			}
			if slices.ContainsFunc(values, contains) {
				return true
			}
		}
		return false
	}
	if contains(f.reqHeaders) || header(f.reqHeader) || header(f.reqTrailer) {
		return captureHit{locales.RequestHeader(), term}
	}
	if contains(f.resHeaders) || header(f.respHeader) || header(f.resTrailer) {
		return captureHit{locales.ResponseHeader(), term}
	}
	return captureHit{}
}

// Read only the sides a condition names. A failure on one side cannot hide
// a proven hit on the other. Only the UI resolves translated labels.
func (j bodyJob) match(ctx context.Context) (captureHit, error) {
	binary := func(media, head string) bool {
		return inspect.BinaryContentType(media) || strings.ContainsRune(head, 0) || !utf8.ValidString(head[:wholeRunes([]byte(head))])
	}
	reqText := !binary(j.reqType, j.reqHead)
	resText := !j.encoded && !binary(j.resType, j.resHead)
	var hit captureHit
	read := func(response bool, term string) (string, bool, error) {
		if err := ctx.Err(); err != nil {
			return "", false, err
		}
		use, field, head, file, size, failure := reqText, "request.body", j.reqHead, j.reqFile, j.reqSize, j.reqError
		if response {
			use, field, head, file, size, failure = resText, "response.body", j.resHead, j.resFile, j.resSize, j.resError
		}
		if !use {
			return "", false, nil
		}
		if failure != "" {
			return "", false, errors.New("incomplete body")
		}
		if term != "" {
			ok, err := bodySideContains(ctx, head, file, size, term, bodyChunk)
			if ok && hit.field == "" {
				hit = captureHit{field, term}
			}
			return "", ok, err
		}
		if file != "" {
			f, err := os.Open(file)
			if err != nil {
				return "", false, err
			}
			defer f.Close()
			var data strings.Builder
			for ctx.Err() == nil {
				_, err := io.CopyN(&data, f, bodyChunk)
				if err == io.EOF {
					break
				}
				if err != nil {
					return "", false, err
				}
			}
			if err := ctx.Err(); err != nil {
				return "", false, err
			}
			head = data.String()
		}
		if len(head) < size {
			return "", false, errors.New("incomplete body")
		}
		return head, false, ctx.Err()
	}
	// The dialog's Any applies to the exact JSON field and body text,
	// never to the search bar's independent scope.
	body := j.terms.body
	var fieldErr error
	if j.terms.field.body() {
		matched, err := j.terms.field.matchJSON(ctx, j)
		if !matched && (!j.terms.any || body == "") {
			return captureHit{}, err
		}
		fieldErr = err
		if matched && j.terms.any {
			body = ""
		}
	}
	for i, term := range []string{j.terms.free, body} {
		if term == "" {
			continue
		}
		if _, ok, err := read(false, term); !ok {
			if _, ok, other := read(true, term); !ok {
				if i == 1 && fieldErr != nil {
					return captureHit{}, fieldErr
				}
				return captureHit{}, errors.Join(err, other)
			}
		}
	}
	if expr := j.terms.expr; expr != nil {
		x := *j.exchange
		x.ReadBody = read
		if expr.UsesField("graphql.operation") {
			var body string
			if x.Method == http.MethodPost {
				var err error
				body, _, err = read(false, "")
				if err != nil {
					return captureHit{}, err
				}
			}
			if ops, err := graphql.RequestOperations(x.Method, x.URL, j.reqType, body); err == nil {
				for _, op := range ops {
					x.Operations = append(x.Operations, op.Name)
				}
			}
		}
		if ok, err := expr.Match(x); !ok || err != nil {
			return captureHit{}, err
		}
		if hit.field == "" {
			hit.field = "expression"
		}
	}
	if hit.field == "" && j.terms.field.body() {
		hit.field = "expression"
	}
	return hit, nil
}
