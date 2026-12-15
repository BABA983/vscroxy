package request

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

// compressedJSON is repetitive enough that every encoding is smaller than it,
// so a test can tell wire bytes from decoded bytes.
func compressedJSON() []byte {
	var b bytes.Buffer
	b.WriteString(`{"user":{"id":7,"name":"Ann"},"items":[`)
	for i := range 100 {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"id":`)
		b.WriteString(strconv.Itoa(i))
		b.WriteString(`,"name":"item","active":true}`)
	}
	b.WriteString(`]}`)
	return b.Bytes()
}

// encodeWith applies one content-coding, as a server would before writing it.
func encodeWith(t *testing.T, coding string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	var writer io.WriteCloser
	switch coding {
	case "gzip":
		writer = gzip.NewWriter(&buf)
	case "deflate":
		writer = zlib.NewWriter(&buf)
	case "br":
		writer = brotli.NewWriter(&buf)
	case "zstd":
		w, err := zstd.NewWriter(&buf)
		if err != nil {
			t.Fatal(err)
		}
		writer = w
	default:
		t.Fatalf("unknown test coding %q", coding)
	}
	if _, err := writer.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDefaultGzipKeepsTransferSizes(t *testing.T) {
	payload := compressedJSON()
	wire := encodeWith(t, "gzip", payload)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Encoding") != "gzip" {
			t.Error("missing default gzip preference")
		}
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(wire)
	}))
	defer upstream.Close()
	r := Request{Method: "GET", URL: upstream.URL}
	out := r.Execute(t.Context(), testProxy(t), Context{}, nil, nil)
	if out.Err != nil {
		t.Fatal(out.Err)
	}
	f := out.Response
	if f.Bytes != len(wire) || f.ResponseBodySize != len(payload) || f.ResponseBody != string(payload) {
		t.Fatalf("wire %d, decoded %d; want %d and %d", f.Bytes, f.ResponseBodySize, len(wire), len(payload))
	}
	if f.RequestHeader.Get("Accept-Encoding") != "gzip" || f.ResponseHeader.Get("Content-Encoding") != "gzip" {
		t.Error("lost compression headers")
	}
}

// TestCompressedResponseBodiesAreDecoded sends through the real request path
// with Chrome's Accept-Encoding, so Go's transport leaves the response encoded.
// Each advertised coding, including a stacked chain, must reach the response
// model as the text the server meant, with the wire size kept on Bytes.
func TestCompressedResponseBodiesAreDecoded(t *testing.T) {
	payload := compressedJSON()
	cases := []struct {
		name    string
		header  string
		codings []string
	}{
		{"gzip", "gzip", []string{"gzip"}},
		{"deflate", "deflate", []string{"deflate"}},
		{"br", "br", []string{"br"}},
		{"zstd", "zstd", []string{"zstd"}},
		{"x-gzip", "x-gzip", []string{"gzip"}},
		{"stacked", "gzip, br", []string{"gzip", "br"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wire := payload
			for _, coding := range tc.codings {
				wire = encodeWith(t, coding, wire)
			}
			if len(wire) >= len(payload) {
				t.Fatalf("the test body did not compress: %d wire, %d decoded", len(wire), len(payload))
			}
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.Header.Get("Accept-Encoding"); got != "gzip, deflate, br, zstd" {
					t.Errorf("Accept-Encoding = %q", got)
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Content-Encoding", tc.header)
				_, _ = w.Write(wire)
			}))
			defer upstream.Close()

			r := Request{Method: "GET", URL: upstream.URL, Headers: "Accept-Encoding: gzip, deflate, br, zstd"}
			out := r.Execute(t.Context(), testProxy(t), Context{}, nil, nil)
			if out.Err != nil {
				t.Fatalf("%s: %v", out.Stage, out.Err)
			}
			if got := out.Response.ResponseBody; got != string(payload) {
				t.Fatalf("body = %q", got)
			}
			if out.Response.ResponseBodySize != len(payload) {
				t.Fatalf("decoded size = %d, want %d", out.Response.ResponseBodySize, len(payload))
			}
			if out.Response.Bytes != len(wire) {
				t.Fatalf("wire size = %d, want %d", out.Response.Bytes, len(wire))
			}
			if out.Response.ResponseBodyBinary || out.Response.ResponseBodyError != "" {
				t.Fatalf("binary = %v, error = %q", out.Response.ResponseBodyBinary, out.Response.ResponseBodyError)
			}
		})
	}
}

// TestCompressedResponseReachesScriptsAndChecks proves the decoded body is what
// pm.response and Checks read, not the wire bytes.
func TestCompressedResponseReachesScriptsAndChecks(t *testing.T) {
	payload := compressedJSON()
	wire := encodeWith(t, "br", payload)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Encoding", "br")
		_, _ = w.Write(wire)
	}))
	defer upstream.Close()

	r := Request{Method: "GET", URL: upstream.URL, Headers: "Accept-Encoding: br",
		Checks: Checks{JSON: `/user/name = "Ann"`},
		Post:   `pm.environment.set("seen", pm.response.json().items[0].name)`}
	out := r.Execute(t.Context(), testProxy(t), Context{}, nil, nil)
	if out.Err != nil {
		t.Fatalf("%s: %v", out.Stage, out.Err)
	}
	if len(out.Tests) != 1 || !out.Tests[0].Pass {
		t.Fatalf("checks = %+v", out.Tests)
	}
	if got := out.Vars["seen"]; got != "item" {
		t.Fatalf("pm.response.json() saw %q", got)
	}
}

// TestUndecodableResponseBodyStaysBinary covers corrupt and unknown encodings:
// the bytes must reach the viewer as the wire bytes, marked binary, never as
// mojibake text and never as a failed send.
func TestUndecodableResponseBodyStaysBinary(t *testing.T) {
	cases := []struct {
		name, encoding string
		body           []byte
	}{
		{"corrupt br", "br", []byte(`this is not actually brotli`)},
		{"corrupt gzip", "gzip", []byte(`this is not actually gzip`)},
		{"unknown coding", "snappy", []byte(`{"ok":true}`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Content-Encoding", tc.encoding)
				_, _ = w.Write(tc.body)
			}))
			defer upstream.Close()

			r := Request{Method: "GET", URL: upstream.URL, Headers: "Accept-Encoding: gzip, deflate, br, zstd"}
			out := r.Execute(t.Context(), testProxy(t), Context{}, nil, nil)
			if out.Err != nil {
				t.Fatalf("%s: %v", out.Stage, out.Err)
			}
			if !out.Response.ResponseBodyBinary {
				t.Fatal("the undecodable body was not marked binary")
			}
			if got := out.Response.ResponseBody; got != string(tc.body) {
				t.Fatalf("body = %q, want the wire bytes %q", got, tc.body)
			}
			if out.Response.ResponseBodySize != len(tc.body) || out.Response.Bytes != len(tc.body) {
				t.Fatalf("sizes = %d decoded, %d wire; want %d", out.Response.ResponseBodySize, out.Response.Bytes, len(tc.body))
			}
		})
	}
}
