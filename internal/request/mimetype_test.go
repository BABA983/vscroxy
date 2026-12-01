package request

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileContentTypeByExtension(t *testing.T) {
	for _, tc := range []struct {
		name string
		want string
	}{
		{"x.png", "image/png"},
		{"x.JPG", "image/jpeg"},
		{"x.jpeg", "image/jpeg"},
		{"x.gif", "image/gif"},
		{"x.webp", "image/webp"},
		{"x.avif", "image/avif"},
		{"x.svg", "image/svg+xml"},
		{"x.ico", "image/x-icon"},
		{"x.bmp", "image/bmp"},
		{"x.tiff", "image/tiff"},
		{"x.heic", "image/heic"},
		{"x.heif", "image/heif"},
		{"x.mp4", "video/mp4"},
		{"x.m4v", "video/x-m4v"},
		{"x.MOV", "video/quicktime"},
		{"x.webm", "video/webm"},
		{"x.mkv", "video/x-matroska"},
		{"x.avi", "video/x-msvideo"},
		{"x.mpeg", "video/mpeg"},
		{"x.mpg", "video/mpeg"},
		{"x.3gp", "video/3gpp"},
		{"x.flv", "video/x-flv"},
		{"x.ts", "video/mp2t"},
		{"x.mp3", "audio/mpeg"},
		{"x.m4a", "audio/mp4"},
		{"x.aac", "audio/aac"},
		{"x.wav", "audio/wav"},
		{"x.ogg", "audio/ogg"},
		{"x.oga", "audio/ogg"},
		{"x.opus", "audio/ogg"},
		{"x.flac", "audio/flac"},
		{"x.weba", "audio/webm"},
		{"x.pdf", "application/pdf"},
		{"x.txt", "text/plain"},
		{"x.csv", "text/csv"},
		{"x.tsv", "text/tab-separated-values"},
		{"x.json", "application/json"},
		{"x.xml", "application/xml"},
		{"x.html", "text/html"},
		{"x.htm", "text/html"},
		{"x.md", "text/markdown"},
		{"x.rtf", "application/rtf"},
		{"x.doc", "application/msword"},
		{"x.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
		{"x.xls", "application/vnd.ms-excel"},
		{"x.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
		{"x.ppt", "application/vnd.ms-powerpoint"},
		{"x.pptx", "application/vnd.openxmlformats-officedocument.presentationml.presentation"},
		{"x.odt", "application/vnd.oasis.opendocument.text"},
		{"x.ods", "application/vnd.oasis.opendocument.spreadsheet"},
		{"x.zip", "application/zip"},
		{"x.gz", "application/gzip"},
		{"x.tgz", "application/gzip"},
		{"x.tar", "application/x-tar"},
		{"x.7z", "application/x-7z-compressed"},
		{"x.rar", "application/vnd.rar"},
		{"x.bz2", "application/x-bzip2"},
		{"x.xz", "application/x-xz"},
		{"x.zst", "application/zstd"},
		{"x.js", "text/javascript"},
		{"x.mjs", "text/javascript"},
		{"x.css", "text/css"},
		{"x.wasm", "application/wasm"},
		{"x.yaml", "application/yaml"},
		{"x.yml", "application/yaml"},
		{"x.proto", "text/plain"},
		{"x.woff", "font/woff"},
		{"x.woff2", "font/woff2"},
		{"x.ttf", "font/ttf"},
		{"x.otf", "font/otf"},
		{"x.apk", "application/vnd.android.package-archive"},
		{"x.ipa", "application/octet-stream"},
		{"x.dmg", "application/x-apple-diskimage"},
		{"x.exe", "application/x-msdownload"},
		{"x.msi", "application/x-msi"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := FileContentType(tc.name, nil); got != tc.want {
				t.Fatalf("FileContentType(%q) = %q, want %q", tc.name, got, tc.want)
			}
		})
	}
}

func mp4Head(brand string) []byte {
	// A minimal ISO base media header: a 24-byte ftyp box followed by a
	// compatible brand, enough for the sniffer's size and marker checks.
	head := []byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p'}
	head = append(head, brand...)
	head = append(head, 0, 0, 0, 0, 'i', 's', 'o', 'm', 'm', 'p', '4', '2')
	return head
}

func TestFileContentTypeSniffsAnExtensionlessFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clip")
	if err := os.WriteFile(path, mp4Head("isom"), 0o600); err != nil {
		t.Fatal(err)
	}
	head, err := readFileHead(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := FileContentType(path, head); got != "video/mp4" {
		t.Fatalf("extensionless mp4 = %q, want video/mp4", got)
	}
}

func TestFileContentTypeSniffsQuickTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clip")
	if err := os.WriteFile(path, mp4Head("qt  "), 0o600); err != nil {
		t.Fatal(err)
	}
	head, err := readFileHead(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := FileContentType(path, head); got != "video/quicktime" {
		t.Fatalf("extensionless QuickTime = %q, want video/quicktime", got)
	}
}

func TestFileContentTypeUnknownBinaryFallsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "blob")
	data := []byte{0x00, 0x01, 0x02, 0x03, 0xfe, 0xff, 0x80, 0x81}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	head, err := readFileHead(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := FileContentType(path, head); got != "application/octet-stream" {
		t.Fatalf("unknown binary = %q, want application/octet-stream", got)
	}
}

// TestMultipartSendsTheFilesContentType sends a real prepared request and
// asks the receiving server what it sees, so the part header is checked the
// way an upload endpoint reads it.
func TestMultipartSendsTheFilesContentType(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tiny.mp4")
	if err := os.WriteFile(path, append(mp4Head("isom"), make([]byte, 64)...), 0o600); err != nil {
		t.Fatal(err)
	}
	var gotName, gotType string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("FormFile: %v", err)
			return
		}
		defer file.Close()
		gotName, gotType = header.Filename, header.Header.Get("Content-Type")
		_, _ = io.Copy(io.Discard, file)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	prepared, err := Request{
		Method: "POST", URL: server.URL, BodyMode: "Multipart",
		Form: []Field{{Name: "file", Value: path, File: true}},
	}.Prepare(nil)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Stream == nil {
		t.Fatal("a multipart body with a file was not streamed")
	}
	body, err := prepared.Stream.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	req, err := http.NewRequest("POST", server.URL, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = prepared.Header
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if gotName != "tiny.mp4" || gotType != "video/mp4" {
		t.Fatalf("received %q with Content-Type %q, want tiny.mp4 with video/mp4", gotName, gotType)
	}
}

// TestMultipartTextPartContentType checks a text row's own type is written as
// a part header, and that it alone is enough to stream the body.
func TestMultipartTextPartContentType(t *testing.T) {
	prepared, err := Request{
		Method: "POST", URL: "https://example.test/", BodyMode: "Multipart",
		Form: []Field{{Name: "meta", Value: "hi", ContentType: "text/plain"}},
	}.Prepare(nil)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Stream == nil {
		t.Fatal("a text part with its own content type was not streamed")
	}
	body, err := prepared.Stream.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	want := "Content-Disposition: form-data; name=\"meta\"\r\nContent-Type: text/plain\r\n\r\nhi\r\n"
	if !strings.Contains(string(data), want) {
		t.Fatalf("body = %q, want it to contain %q", data, want)
	}
}

// TestMultipartExplicitTypeWins checks an authored type is used instead of the
// extension's.
func TestMultipartExplicitTypeWins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tiny.mp4")
	if err := os.WriteFile(path, mp4Head("isom"), 0o600); err != nil {
		t.Fatal(err)
	}
	prepared, err := Request{
		Method: "POST", URL: "https://example.test/", BodyMode: "Multipart",
		Form: []Field{{Name: "file", Value: path, File: true, ContentType: "video/x-custom"}},
	}.Prepare(nil)
	if err != nil {
		t.Fatal(err)
	}
	body, err := prepared.Stream.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Content-Type: video/x-custom\r\n") || strings.Contains(string(data), "video/mp4") {
		t.Fatalf("body = %q, want the authored video/x-custom", data)
	}
}
