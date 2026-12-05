package capture

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

// encodedCaptureBody compresses a captured test body with one coding.
func encodedCaptureBody(t *testing.T, coding string, data []byte) []byte {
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

// TestCapturedCompressedResponseIsDecoded covers the proxy's buffered path:
// the flow carries the decoded body, its decoded size, and the wire size.
func TestCapturedCompressedResponseIsDecoded(t *testing.T) {
	payload := []byte(`{"user":{"id":7,"name":"Ann"},"items":[1,2,3]}`)
	cases := []struct {
		name    string
		header  string
		codings []string
	}{
		{"br", "br", []string{"br"}},
		{"zstd", "zstd", []string{"zstd"}},
		{"stacked", "gzip, br", []string{"gzip", "br"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wire := payload
			for _, coding := range tc.codings {
				wire = encodedCaptureBody(t, coding, wire)
			}
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Content-Encoding", tc.header)
				_, _ = w.Write(wire)
			}))
			defer upstream.Close()

			s, _ := startServer(t)
			req, err := http.NewRequestWithContext(t.Context(), "GET", upstream.URL+"/compressed", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Accept-Encoding", tc.header)
			resp, err := clientFor(t, s, nil).Do(req)
			if err != nil {
				t.Fatalf("request through proxy: %v", err)
			}
			got, err := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if err != nil {
				t.Fatalf("read client body: %v", err)
			}
			if !bytes.Equal(got, wire) {
				t.Fatalf("client got %d bytes, want the %d wire bytes", len(got), len(wire))
			}

			f := waitFlow(t, s)
			if f.ResponseBody != string(payload) {
				t.Fatalf("body = %q", f.ResponseBody)
			}
			if f.ResponseBodySize != len(payload) || f.Bytes != len(wire) {
				t.Fatalf("sizes = %d decoded, %d wire; want %d and %d", f.ResponseBodySize, f.Bytes, len(payload), len(wire))
			}
			if f.ResponseBodyBinary || f.ResponseBodyError != "" {
				t.Fatalf("binary = %v, error = %q", f.ResponseBodyBinary, f.ResponseBodyError)
			}
		})
	}
}

// TestCapturedUndecodableResponseStaysBinary proves the capture keeps the wire
// bytes and marks them binary when their encoding cannot be undone.
func TestCapturedUndecodableResponseStaysBinary(t *testing.T) {
	body := []byte{0x8b, 0x02, 0x80, 0xff, 0x00, 0xfe}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Encoding", "br")
		_, _ = w.Write(body)
	}))
	defer upstream.Close()

	s, _ := startServer(t)
	req, err := http.NewRequestWithContext(t.Context(), "GET", upstream.URL+"/corrupt", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", "br")
	resp, err := clientFor(t, s, nil).Do(req)
	if err != nil {
		t.Fatalf("request through proxy: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	f := waitFlow(t, s)
	if !f.ResponseBodyBinary {
		t.Fatal("the undecodable body was not marked binary")
	}
	if !bytes.Equal([]byte(f.ResponseBody), body) {
		t.Fatalf("body = %q, want the wire bytes", f.ResponseBody)
	}
	if f.ResponseBodySize != len(body) || f.Bytes != len(body) {
		t.Fatalf("sizes = %d decoded, %d wire; want %d", f.ResponseBodySize, f.Bytes, len(body))
	}
	if f.ResponseBodyError != "" {
		t.Fatalf("a complete wire body was reported incomplete: %s", f.ResponseBodyError)
	}
}
