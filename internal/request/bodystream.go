package request

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
)

// MaxBodyBytes is the largest request body vscroxy sends: 1 GiB. A Multipart
// body with file fields and a Binary body are streamed from disk; they are
// never held in memory.
const MaxBodyBytes int64 = 1 << 30

// BodyFileError says why a file-backed body cannot be sent. Kind is one of the
// BodyFile* constants, so the app can translate the message and format Size
// with its own byte formatter.
type BodyFileError struct {
	Kind string
	Path string
	Size int64
}

const (
	BodyFileNotFound   = "not-found"
	BodyFileNotRegular = "not-regular"
	BodyFileTooLarge   = "too-large"
	BodyTooLarge       = "body-too-large"
	BodyFileUnreadable = "unreadable"
)

func (e *BodyFileError) Error() string {
	switch e.Kind {
	case BodyFileNotFound:
		return fmt.Sprintf("upload file %q was not found", e.Path)
	case BodyFileNotRegular:
		return fmt.Sprintf("upload file %q is not a regular file", e.Path)
	case BodyFileTooLarge:
		return fmt.Sprintf("upload file %q is %s; each request body is limited to 1 GiB", e.Path, FormatBytes(e.Size))
	case BodyTooLarge:
		return fmt.Sprintf("the request body is %s; each request body is limited to 1 GiB", FormatBytes(e.Size))
	case BodyFileUnreadable:
		return fmt.Sprintf("upload file %q could not be opened", e.Path)
	}
	return "the request body file cannot be read"
}

// BodyStream is a prepared request body that reads its file parts only when
// the network send asks for them. Open can be called again for a redirect or
// a retry; Len is the exact Content-Length; Summary describes the body for
// history, the Console and code generation without its bytes.
type BodyStream struct {
	// boundary is chosen once per prepared request, so every Open writes the
	// same bytes. It is never part of generated code.
	boundary string
	parts    []bodyStreamPart
	length   int64
	binary   bool
	// hash memoizes signature body hashes; bodyhash.go owns it.
	hash bodyHashCache
}

// bodyStreamPart is one part of a multipart body, or the whole of a Binary
// body. header already includes the leading boundary line and the blank line
// after the part headers.
type bodyStreamPart struct {
	name        string
	filename    string
	contentType string
	header      []byte
	text        []byte
	file        string
	size        int64
}

// Len is the exact number of bytes the body sends, part headers and the final
// boundary included.
func (s *BodyStream) Len() int64 { return s.length }

// Summary names the fields and files and gives their sizes, never their
// contents. It is what history and the Console keep for a streamed body.
func (s *BodyStream) Summary() string {
	if s.binary {
		if len(s.parts) == 0 {
			return "binary body (0 B)"
		}
		return "binary body: " + filepath.Base(s.parts[0].file) + " (" + FormatBytes(s.parts[0].size) + ")"
	}
	fields, files := 0, 0
	var names []string
	for _, part := range s.parts {
		fields++
		if part.file != "" {
			files++
			names = append(names, part.name+"="+filepath.Base(part.file)+" ("+FormatBytes(part.size)+")")
		} else {
			names = append(names, part.name)
		}
	}
	kind := "multipart form"
	if files == 1 {
		kind += " (1 file"
	} else {
		kind += fmt.Sprintf(" (%d files", files)
	}
	return fmt.Sprintf("%s, %d fields, %s total): %s", kind, fields, FormatBytes(s.length), strings.Join(names, ", "))
}

// Open returns the body from the start. Each file is checked against the size
// recorded when the request was prepared, and against the hashes a signature
// covered when any were made, so a changed file fails instead of sending a
// wrong Content-Length or bytes the signature did not cover.
func (s *BodyStream) Open() (io.ReadCloser, error) {
	if err := s.verifyHash(); err != nil {
		return nil, err
	}
	readers := make([]io.Reader, 0, len(s.parts)*3+1)
	files := make([]*os.File, 0, len(s.parts))
	closeFiles := func() {
		for _, file := range files {
			_ = file.Close()
		}
	}
	fail := func(err error) (io.ReadCloser, error) {
		closeFiles()
		return nil, err
	}
	for _, part := range s.parts {
		if len(part.header) > 0 {
			readers = append(readers, bytes.NewReader(part.header))
		}
		if part.file == "" {
			readers = append(readers, bytes.NewReader(part.text))
		} else {
			file, err := os.Open(part.file)
			if err != nil {
				return fail(fmt.Errorf("open upload file %q: %w", part.file, err))
			}
			info, err := file.Stat()
			if err != nil || !info.Mode().IsRegular() {
				_ = file.Close()
				return fail(&BodyFileError{Kind: BodyFileNotRegular, Path: part.file})
			}
			if info.Size() != part.size {
				_ = file.Close()
				return fail(fmt.Errorf("upload file %q changed size after the request was prepared (was %s, now %s); send it again", part.file, FormatBytes(part.size), FormatBytes(info.Size())))
			}
			files = append(files, file)
			readers = append(readers, io.LimitReader(file, part.size))
		}
		if !s.binary {
			readers = append(readers, strings.NewReader("\r\n"))
		}
	}
	if !s.binary {
		readers = append(readers, strings.NewReader("--"+s.boundary+"--\r\n"))
	}
	return &bodyStreamReader{Reader: io.MultiReader(readers...), files: files}, nil
}

type bodyStreamReader struct {
	io.Reader
	files []*os.File
}

func (r *bodyStreamReader) Close() error {
	var err error
	for _, file := range r.files {
		err = errors.Join(err, file.Close())
	}
	return err
}

// bodyFileSize validates one local file without reading it. It opens the file
// once so an unreadable file fails at prepare time, then closes it.
func bodyFileSize(path string) (int64, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, &BodyFileError{Kind: BodyFileNotFound, Path: path}
	}
	if err != nil {
		return 0, &BodyFileError{Kind: BodyFileUnreadable, Path: path}
	}
	if !info.Mode().IsRegular() {
		return 0, &BodyFileError{Kind: BodyFileNotRegular, Path: path}
	}
	if info.Size() > MaxBodyBytes {
		return 0, &BodyFileError{Kind: BodyFileTooLarge, Path: path, Size: info.Size()}
	}
	file, err := os.Open(path)
	if err != nil {
		return 0, &BodyFileError{Kind: BodyFileUnreadable, Path: path}
	}
	if err := file.Close(); err != nil {
		return 0, &BodyFileError{Kind: BodyFileUnreadable, Path: path}
	}
	return info.Size(), nil
}

// newMultipartStream builds the ordered parts and their exact length. The
// boundary is fixed for this prepared request, not regenerated per send.
func newMultipartStream(parts []bodyStreamPart) *BodyStream {
	boundary := multipart.NewWriter(io.Discard).Boundary()
	stream := &BodyStream{boundary: boundary, parts: make([]bodyStreamPart, 0, len(parts))}
	for _, part := range parts {
		part.header = multipartPartHeader(boundary, part.name, part.filename, part.contentType)
		stream.length += int64(len(part.header)) + int64(len(part.text)) + part.size + 2
		stream.parts = append(stream.parts, part)
	}
	stream.length += int64(len(boundary)) + 6 // --boundary--\r\n
	return stream
}

func newBinaryStream(path string, size int64) *BodyStream {
	return &BodyStream{
		binary: true,
		length: size,
		parts:  []bodyStreamPart{{file: path, size: size}},
	}
}

// multipartPartHeader writes a part's headers the way a browser does: a file
// part always names its type, a text part only when the row set one.
func multipartPartHeader(boundary, name, filename, contentType string) []byte {
	var b strings.Builder
	b.WriteString("--" + boundary + "\r\n")
	b.WriteString(`Content-Disposition: form-data; name="` + escapeMultipartHeader(name) + `"`)
	if filename != "" {
		b.WriteString(`; filename="` + escapeMultipartHeader(filename) + `"`)
	}
	b.WriteString("\r\n")
	if contentType != "" {
		b.WriteString("Content-Type: " + contentType + "\r\n")
	}
	b.WriteString("\r\n")
	return []byte(b.String())
}

func escapeMultipartHeader(value string) string {
	return strings.NewReplacer("\\", "\\\\", `"`, `\"`, "\r", "%0D", "\n", "%0A").Replace(value)
}

// FormatBytes is the app's byte formatter, shared with request errors and body
// summaries so a limit reads the same in the window and in the CLI.
func FormatBytes(n int64) string {
	switch {
	case n == 0:
		return "—"
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

// multipartFields expands the enabled form rows in order and validates each
// file without reading it. The returned parts describe the body a stream
// writes; the fields are what code generation and scripts see.
func multipartFields(form []Field, vars map[string]string) ([]Field, []bodyStreamPart, error) {
	var fields []Field
	var parts []bodyStreamPart
	for _, field := range form {
		if field.Disabled || field.Name == "" && field.Value == "" {
			continue
		}
		name, value := ExpandVars(field.Name, vars), ExpandVars(field.Value, vars)
		if field.File {
			path, err := localRequestPath(value, "form file")
			if err != nil {
				return nil, nil, err
			}
			size, err := bodyFileSize(path)
			if err != nil {
				return nil, nil, err
			}
			contentType := partContentType(field.ContentType)
			if contentType == "" {
				contentType = fileContentType(path)
			}
			fields = append(fields, Field{Name: name, Value: path, File: true, ContentType: contentType})
			parts = append(parts, bodyStreamPart{name: name, filename: filepath.Base(path), contentType: contentType, file: path, size: size})
			continue
		}
		contentType := partContentType(field.ContentType)
		fields = append(fields, Field{Name: name, Value: value, ContentType: contentType})
		parts = append(parts, bodyStreamPart{name: name, text: []byte(value), contentType: contentType})
	}
	return fields, parts, nil
}

func hasFilePart(parts []bodyStreamPart) bool {
	for _, part := range parts {
		if part.file != "" {
			return true
		}
	}
	return false
}

// hasPartContentType reports whether a text part carries its own type, which
// the encoder must write into the part's headers.
func hasPartContentType(parts []bodyStreamPart) bool {
	for _, part := range parts {
		if part.file == "" && part.contentType != "" {
			return true
		}
	}
	return false
}
