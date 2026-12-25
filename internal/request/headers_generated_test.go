package request

import (
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/baba983/vscroxy/internal/capture"
)

// TestGeneratedHeadersMatchTheWire sends two asymmetric requests through the
// same replay client Execute uses, and compares GeneratedHeaders with what the
// origin receives: the generated rows carry the sent values, nothing else is
// added, and a user's header keeps its own value.
func TestGeneratedHeadersMatchTheWire(t *testing.T) {
	type received struct {
		header http.Header
		host   string
	}
	got := make(chan received, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		got <- received{header: r.Header.Clone(), host: r.Host}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	srv, err := capture.New("127.0.0.1:0", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	for _, tc := range []struct {
		name    string
		request Request
	}{
		{"GET without a body", Request{Method: "GET", URL: upstream.URL + "/get"}},
		{"POST with a JSON body and a user-set User-Agent", Request{
			Method: "POST", URL: upstream.URL + "/post", Headers: "User-Agent: my-agent/9",
			Body: `{"name":"Ada"}`,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prepared, err := tc.request.Prepare(nil)
			if err != nil {
				t.Fatal(err)
			}
			generated := GeneratedHeaders(prepared.Method, prepared.URL, prepared.Header, tc.request.BodyMode, len(prepared.Body))
			if _, err := srv.ReplayWithCookies(t.Context(), capture.Flow{
				Method: prepared.Method, URL: prepared.URL, RequestHeader: prepared.Header, RequestBody: prepared.Body,
			}, nil, true); err != nil {
				t.Fatal(err)
			}
			sent := <-got
			want := map[string]string{}
			for _, header := range generated {
				want[header.Name] = header.Value
			}
			sentHeaders := map[string]string{}
			for name, values := range sent.header {
				sentHeaders[canonicalHeaderName(name)] = strings.Join(values, ", ")
			}
			sentHeaders["Host"] = sent.host
			for name, value := range want {
				gotValue, ok := sentHeaders[canonicalHeaderName(name)]
				if !ok || gotValue != value {
					t.Errorf("generated %s: %q, but the origin received %q (present %v)", name, value, gotValue, ok)
				}
				delete(sentHeaders, canonicalHeaderName(name))
			}
			// What remains is what the request itself set. The user's
			// User-Agent must not also appear as a generated row.
			for name, values := range ParseHeaderBlock(tc.request.Headers) {
				key := canonicalHeaderName(name)
				if got, ok := sentHeaders[key]; !ok || got != strings.Join(values, ", ") {
					t.Errorf("user header %s: origin received %q (present %v), want %q", name, got, ok, values)
				}
				delete(sentHeaders, key)
			}
			if len(sentHeaders) > 0 {
				names := make([]string, 0, len(sentHeaders))
				for name := range sentHeaders {
					names = append(names, name)
				}
				sort.Strings(names)
				t.Errorf("the origin received headers the generated list does not explain: %v", names)
			}
		})
	}
}

func canonicalHeaderName(name string) string {
	return http.CanonicalHeaderKey(strings.TrimSpace(name))
}

func TestGeneratedHeadersBodyTypeAndOverrides(t *testing.T) {
	for _, tc := range []struct {
		bodyType, want string
		header         http.Header
	}{
		{bodyType: "Raw"},
		{bodyType: "None"},
		{bodyType: "GraphQL", want: "application/json"},
		{bodyType: "GraphQL", header: http.Header{"content-type": {"text/plain"}}},
		{bodyType: "Binary", want: "application/octet-stream"},
		{bodyType: "URL encoded", want: "application/x-www-form-urlencoded"},
		{bodyType: "URL encoded", header: http.Header{"content-type": {"text/plain"}}, want: "application/x-www-form-urlencoded"},
		{bodyType: "Multipart", want: "multipart/form-data"},
		{bodyType: "Multipart", header: http.Header{"Content-Type": {"text/plain"}}, want: "multipart/form-data"},
		{bodyType: "Multipart", header: http.Header{"content-type": {"multipart/mixed"}}},
		{bodyType: "URL encoded", header: http.Header{"Content-Type": {"application/x-www-form-urlencoded; charset=utf-8"}}},
		{bodyType: "URL encoded", header: http.Header{"Content-Type": {"multipart/form-data"}}, want: "application/x-www-form-urlencoded"},
	} {
		got := GeneratedHeaders("POST", "http://example.test/items", tc.header, tc.bodyType, 1)
		value := ""
		for _, header := range got {
			if header.Name == "Content-Type" {
				value = header.Value
			}
		}
		if value != tc.want {
			t.Errorf("%s with Content-Type %v: generated Content-Type %q, want %q", tc.bodyType, tc.header, value, tc.want)
		}
	}
	if got := GeneratedHeaders("HEAD", "http://example.test/items", nil, "", 0); containsHeader(got, "Accept-Encoding") || containsHeader(got, "Content-Length") {
		t.Errorf("HEAD without a body generated Accept-Encoding or Content-Length: %v", got)
	}
	if got := GeneratedHeaders("DELETE", "http://example.test/items/1", nil, "", 0); !containsHeader(got, "Content-Length") {
		t.Errorf("DELETE without a body did not generate Content-Length: %v", got)
	}
}

// TestPrepareAppliesTheGeneratedContentType keeps the sender on the same list
// the Headers tab shows: a body type adds its Content-Type when the request
// has none, a user's header wins, and a multipart body keeps its boundary.
func TestPrepareAppliesTheGeneratedContentType(t *testing.T) {
	for _, tc := range []struct {
		name    string
		request Request
		want    string
	}{
		{"URL encoded", Request{Method: "POST", URL: "http://example.test", BodyMode: "URL encoded",
			Form: []Field{{Name: "name", Value: "Ada"}}}, "application/x-www-form-urlencoded"},
		{"form Content-Type stays the encoder's", Request{Method: "POST", URL: "http://example.test", BodyMode: "URL encoded", Headers: "Content-Type: text/plain",
			Form: []Field{{Name: "name", Value: "Ada"}}}, "application/x-www-form-urlencoded"},
		{"user Content-Type on a JSON body", Request{Method: "POST", URL: "http://example.test", BodyMode: "GraphQL",
			Headers: "Content-Type: text/plain", GraphQL: GraphQLBody{Query: "{ viewer { id } }"}}, "text/plain"},
		{"Multipart", Request{Method: "POST", URL: "http://example.test", BodyMode: "Multipart",
			Form: []Field{{Name: "name", Value: "Ada"}}}, "multipart/form-data; boundary="},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prepared, err := tc.request.Prepare(nil)
			if err != nil {
				t.Fatal(err)
			}
			got := prepared.Header.Get("Content-Type")
			if tc.name == "Multipart" {
				if !strings.HasPrefix(got, tc.want) || len(got) == len(tc.want) {
					t.Fatalf("Content-Type = %q, want %q and a boundary", got, tc.want)
				}
				return
			}
			if got != tc.want {
				t.Fatalf("Content-Type = %q, want %q", got, tc.want)
			}
		})
	}
}

func containsHeader(headers []GeneratedHeader, name string) bool {
	for _, header := range headers {
		if header.Name == name {
			return true
		}
	}
	return false
}

// TestFormContentTypeKeepsTheTypeAndOwnsTheBoundary reads each form the way a
// server does, with the boundary its Content-Type names. A header row and a
// script may choose a fitting type and its parameters, never the boundary. A
// type that does not fit is replaced in a row and sent from a script.
func TestFormContentTypeKeepsTheTypeAndOwnsTheBoundary(t *testing.T) {
	type received struct {
		types []string
		note  string
	}
	got := make(chan received, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := received{types: r.Header.Values("Content-Type")}
		if _, params, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err == nil && params["boundary"] != "" {
			if part, err := multipart.NewReader(r.Body, params["boundary"]).NextPart(); err == nil && part.FormName() == "note" {
				text, _ := io.ReadAll(part)
				out.note = string(text)
			}
		}
		got <- out
	}))
	defer upstream.Close()
	srv := testProxy(t)
	path, _ := largeUpload(t, 100)
	text := []Field{{Name: "note", Value: "hello"}}
	file := append(slices.Clone(text), Field{Name: "file", Value: path, File: true})

	const encoded, formData = "application/x-www-form-urlencoded", "multipart/form-data"
	for _, tc := range []struct {
		name, mode, written string
		form                []Field
		// row and script are the Content-Type sent, without the boundary.
		row, script string
		readable    bool // from a script; a row's form always is
	}{
		{"no boundary", "Multipart", formData, text, formData, formData, true},
		{"no boundary, with a file", "Multipart", formData, file, formData, formData, true},
		{"wrong boundary", "Multipart", formData + "; boundary=wrong", file, formData, formData, true},
		{"empty boundary", "Multipart", formData + "; boundary=", text, formData, formData, true},
		{"another multipart type", "Multipart", `multipart/related; type="text/xml"; boundary=wrong`, file,
			`multipart/related; type="text/xml"`, `multipart/related; type="text/xml"`, true},
		{"a type that is not multipart", "Multipart", "application/json", file, formData, "application/json", false},
		{"URL encoded with a charset", "URL encoded", encoded + "; charset=utf-8", text, encoded + "; charset=utf-8", encoded + "; charset=utf-8", false},
		{"URL encoded with another type", "URL encoded", "text/plain", text, encoded, "text/plain", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			send := func(r Request, want string, readable bool) {
				t.Helper()
				r.Method, r.URL, r.BodyMode, r.Form = "POST", upstream.URL, tc.mode, tc.form
				if out := r.Execute(t.Context(), srv, Context{}, nil, nil); out.Err != nil {
					t.Fatalf("send: %s: %v", out.Stage, out.Err)
				}
				sent := <-got
				if len(sent.types) != 1 {
					t.Fatalf("sent Content-Type %q, want one", sent.types)
				}
				media, params, err := mime.ParseMediaType(sent.types[0])
				delete(params, "boundary")
				if contentType := mime.FormatMediaType(media, params); err != nil || contentType != want {
					t.Errorf("sent Content-Type %q, want %q", sent.types[0], want)
				}
				if (sent.note == "hello") != readable {
					t.Errorf("form read as %q with Content-Type %q, want readable %v", sent.note, sent.types[0], readable)
				}
			}
			send(Request{Headers: "Content-Type: " + tc.written}, tc.row, tc.mode == "Multipart")
			send(Request{Pre: "pm.request.headers.upsert({key: 'Content-Type', value: '" + tc.written + "'})"}, tc.script, tc.readable)
		})
	}

	out := Request{Method: "POST", URL: upstream.URL, BodyMode: "Multipart", Form: text,
		Pre: "pm.request.headers.remove('Content-Type')"}.Execute(t.Context(), srv, Context{}, nil, nil)
	if out.Err != nil {
		t.Fatal(out.Err)
	}
	if sent := <-got; len(sent.types) != 0 {
		t.Errorf("a script removed Content-Type, but %q was sent", sent.types)
	}
}
