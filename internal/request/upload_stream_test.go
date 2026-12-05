package request

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// largeUpload writes a deterministic file and returns its path and SHA-256.
func largeUpload(t *testing.T, size int) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "upload.bin")
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i * 31)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return path, hex.EncodeToString(sum[:])
}

func fileSum(t *testing.T, r io.Reader) string {
	t.Helper()
	sum := sha256.New()
	if _, err := io.Copy(sum, r); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// TestUploadBodyStreamsWithContentLength sends 20 MiB as a multipart file
// field and as a Binary body. Neither body is held in Prepared.Body, and both
// carry an exact Content-Length without chunked transfer encoding.
func TestUploadBodyStreamsWithContentLength(t *testing.T) {
	const size = 20 << 20
	path, wantSum := largeUpload(t, size)

	type received struct {
		contentLength int64
		chunked       bool
		fileSum       string
		field         string
		filename      string
		contentType   string
	}
	got := make(chan received, 2)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := received{contentLength: r.ContentLength, chunked: len(r.TransferEncoding) > 0, contentType: r.Header.Get("Content-Type")}
		if !strings.HasPrefix(out.contentType, "multipart/form-data") {
			out.fileSum = fileSum(t, r.Body)
			got <- out
			w.WriteHeader(201)
			return
		}
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		out.field = r.FormValue("note")
		file, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		defer file.Close()
		out.filename = header.Filename
		out.fileSum = fileSum(t, file)
		got <- out
		w.WriteHeader(201)
	}))
	defer upstream.Close()
	srv := testProxy(t)

	t.Run("multipart", func(t *testing.T) {
		r := Request{Method: "POST", URL: upstream.URL, BodyMode: "Multipart",
			Form: []Field{{Name: "note", Value: "hello"}, {Name: "file", Value: path, File: true}}}
		prepared, err := r.Prepare(nil)
		if err != nil {
			t.Fatal(err)
		}
		if prepared.Body != "" || prepared.Stream == nil || len(prepared.Form) != 2 {
			t.Fatalf("multipart was not streamed: body %d bytes, stream %v, form %+v", len(prepared.Body), prepared.Stream, prepared.Form)
		}
		out := r.Execute(t.Context(), srv, Context{}, nil, nil)
		if out.Err != nil || out.Response == nil || out.Response.Status != 201 {
			t.Fatalf("send: %s: %v", out.Stage, out.Err)
		}
		check := <-got
		if check.contentLength != prepared.Stream.Len() || check.chunked {
			t.Fatalf("Content-Length = %d (want %d), chunked = %v", check.contentLength, prepared.Stream.Len(), check.chunked)
		}
		if check.fileSum != wantSum || check.field != "hello" || check.filename != "upload.bin" || !strings.HasPrefix(check.contentType, "multipart/form-data; boundary=") {
			t.Fatalf("received %+v", check)
		}
		if !strings.Contains(out.Response.RequestBody, "file=upload.bin") || strings.Contains(out.Response.RequestBody, "hello") {
			t.Fatalf("history summary = %q", out.Response.RequestBody)
		}
	})

	t.Run("binary", func(t *testing.T) {
		r := Request{Method: "POST", URL: upstream.URL, BodyMode: "Binary", BodyFile: path}
		prepared, err := r.Prepare(nil)
		if err != nil {
			t.Fatal(err)
		}
		if prepared.Body != "" || prepared.Stream == nil || prepared.Stream.Len() != size {
			t.Fatalf("binary was not streamed: body %d bytes, stream %v", len(prepared.Body), prepared.Stream)
		}
		out := r.Execute(t.Context(), srv, Context{}, nil, nil)
		if out.Err != nil || out.Response == nil || out.Response.Status != 201 {
			t.Fatalf("send: %s: %v", out.Stage, out.Err)
		}
		check := <-got
		if check.contentLength != size || check.chunked || check.fileSum != wantSum {
			t.Fatalf("received %+v", check)
		}
		if !strings.Contains(out.Response.RequestBody, "binary body: upload.bin") {
			t.Fatalf("history summary = %q", out.Response.RequestBody)
		}
	})
}

// TestUploadBodyRedirectReplaysTheStream sends a 307 to a second path: Go
// rewinds the body through GetBody, which opens the file again.
func TestUploadBodyRedirectReplaysTheStream(t *testing.T) {
	const size = 5 << 20
	path, wantSum := largeUpload(t, size)
	sums := make(chan string, 2)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sum := fileSum(t, r.Body)
		if r.URL.Path == "/start" {
			sums <- sum
			http.Redirect(w, r, "/end", http.StatusTemporaryRedirect)
			return
		}
		sums <- sum
		w.WriteHeader(200)
	}))
	defer upstream.Close()
	r := Request{Method: "POST", URL: upstream.URL + "/start", BodyMode: "Binary", BodyFile: path}
	out := r.Execute(t.Context(), testProxy(t), Context{}, nil, nil)
	if out.Err != nil || out.Response == nil || out.Response.Status != 200 || out.Response.URL != upstream.URL+"/start" {
		t.Fatalf("redirect: %s: %v (%+v)", out.Stage, out.Err, out.Response)
	}
	for i := 0; i < 2; i++ {
		if got := <-sums; got != wantSum {
			t.Fatalf("request %d body hash = %s, want %s", i+1, got, wantSum)
		}
	}
}

// TestUploadBodyLimitsAndFiles checks the 1 GiB limit with a sparse file, a
// directory path, a missing file, and a file that changes after preparation.
func TestUploadBodyLimitsAndFiles(t *testing.T) {
	t.Run("over the limit", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "huge.bin")
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := file.Truncate(MaxBodyBytes + 1); err != nil {
			t.Fatal(err)
		}
		file.Close()
		var hits atomic.Int32
		upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
		defer upstream.Close()
		r := Request{Method: "POST", URL: upstream.URL, BodyMode: "Multipart",
			Form: []Field{{Name: "file", Value: path, File: true}}}
		_, err = r.Prepare(nil)
		var bodyErr *BodyFileError
		if !errors.As(err, &bodyErr) || bodyErr.Kind != BodyFileTooLarge || !strings.Contains(err.Error(), "1 GiB") || !strings.Contains(err.Error(), "1024.0 MB") {
			t.Fatalf("err = %v", err)
		}
		out := r.Execute(t.Context(), testProxy(t), Context{}, nil, nil)
		if out.Err == nil || hits.Load() != 0 {
			t.Fatalf("send err = %v, upstream hits = %d; want a refusal before connecting", out.Err, hits.Load())
		}
	})

	t.Run("directory", func(t *testing.T) {
		dir := t.TempDir()
		r := Request{Method: "POST", URL: "http://example.test", BodyMode: "Multipart",
			Form: []Field{{Name: "file", Value: dir, File: true}}}
		_, err := r.Prepare(nil)
		var bodyErr *BodyFileError
		if !errors.As(err, &bodyErr) || bodyErr.Kind != BodyFileNotRegular {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("missing", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing.bin")
		r := Request{Method: "POST", URL: "http://example.test", BodyMode: "Binary", BodyFile: path}
		_, err := r.Prepare(nil)
		var bodyErr *BodyFileError
		if !errors.As(err, &bodyErr) || bodyErr.Kind != BodyFileNotFound {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("changed after prepare", func(t *testing.T) {
		path, _ := largeUpload(t, 4096)
		r := Request{Method: "POST", URL: "http://example.test", BodyMode: "Binary", BodyFile: path}
		prepared, err := r.Prepare(nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, 2048); err != nil {
			t.Fatal(err)
		}
		reader, err := prepared.Stream.Open()
		if err == nil {
			reader.Close()
			t.Fatal("opened a file whose size changed")
		}
		if !strings.Contains(err.Error(), "changed size") || !strings.Contains(err.Error(), "4.0 KB") || !strings.Contains(err.Error(), "2.0 KB") {
			t.Fatalf("err = %v", err)
		}
	})
}
