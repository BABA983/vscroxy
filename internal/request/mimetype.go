package request

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/gabriel-vasile/mimetype"
)

// sniffBytes is how much of a file the content sniffer reads. It matches the
// WHATWG sniffing limit and the mimetype package's own read limit.
const sniffBytes = 3072

// contentTypeByExtension is our own table instead of mime.TypeByExtension:
// that reads the operating system's MIME files, so the same file would get a
// different part type on macOS, Windows and Linux. The values are the ones
// browsers put in a form part for the same extension.
var contentTypeByExtension = map[string]string{
	// Images.
	"png":  "image/png",
	"jpg":  "image/jpeg",
	"jpeg": "image/jpeg",
	"gif":  "image/gif",
	"webp": "image/webp",
	"avif": "image/avif",
	"svg":  "image/svg+xml",
	"ico":  "image/x-icon",
	"bmp":  "image/bmp",
	"tiff": "image/tiff",
	"tif":  "image/tiff",
	"heic": "image/heic",
	"heif": "image/heif",

	// Video.
	"mp4":  "video/mp4",
	"m4v":  "video/x-m4v",
	"mov":  "video/quicktime",
	"webm": "video/webm",
	"mkv":  "video/x-matroska",
	"avi":  "video/x-msvideo",
	"mpeg": "video/mpeg",
	"mpg":  "video/mpeg",
	"3gp":  "video/3gpp",
	"flv":  "video/x-flv",
	"ts":   "video/mp2t",

	// Audio.
	"mp3":  "audio/mpeg",
	"m4a":  "audio/mp4",
	"aac":  "audio/aac",
	"wav":  "audio/wav",
	"ogg":  "audio/ogg",
	"oga":  "audio/ogg",
	"opus": "audio/ogg",
	"flac": "audio/flac",
	"weba": "audio/webm",

	// Documents.
	"pdf":  "application/pdf",
	"txt":  "text/plain",
	"csv":  "text/csv",
	"tsv":  "text/tab-separated-values",
	"json": "application/json",
	"xml":  "application/xml",
	"html": "text/html",
	"htm":  "text/html",
	"md":   "text/markdown",
	"rtf":  "application/rtf",
	"doc":  "application/msword",
	"docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"xls":  "application/vnd.ms-excel",
	"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"ppt":  "application/vnd.ms-powerpoint",
	"pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	"odt":  "application/vnd.oasis.opendocument.text",
	"ods":  "application/vnd.oasis.opendocument.spreadsheet",

	// Archives.
	"zip": "application/zip",
	"gz":  "application/gzip",
	"tgz": "application/gzip",
	"tar": "application/x-tar",
	"7z":  "application/x-7z-compressed",
	"rar": "application/vnd.rar",
	"bz2": "application/x-bzip2",
	"xz":  "application/x-xz",
	"zst": "application/zstd",

	// Code and data.
	"js":    "text/javascript",
	"mjs":   "text/javascript",
	"css":   "text/css",
	"wasm":  "application/wasm",
	"yaml":  "application/yaml",
	"yml":   "application/yaml",
	"proto": "text/plain",

	// Fonts.
	"woff":  "font/woff",
	"woff2": "font/woff2",
	"ttf":   "font/ttf",
	"otf":   "font/otf",

	// Installers and disk images.
	"apk": "application/vnd.android.package-archive",
	"ipa": "application/octet-stream",
	"dmg": "application/x-apple-diskimage",
	"exe": "application/x-msdownload",
	"msi": "application/x-msi",
}

// FileContentType is the media type a multipart part for path sends. The
// extension decides when our table knows it; otherwise head, the file's first
// sniffBytes bytes, is sniffed for a known signature. An unknown file is
// application/octet-stream, as a browser sends one.
func FileContentType(path string, head []byte) string {
	if contentType := contentTypeByExtension[strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))]; contentType != "" {
		return contentType
	}
	if len(head) == 0 {
		return "application/octet-stream"
	}
	if len(head) > sniffBytes {
		head = head[:sniffBytes]
	}
	if contentType := mimetype.Detect(head).String(); contentType != "" {
		return contentType
	}
	return "application/octet-stream"
}

// fileContentType resolves a form file's part type without reading a file
// whose extension already names one. It reads at most sniffBytes.
func fileContentType(path string) string {
	if contentType := contentTypeByExtension[strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))]; contentType != "" {
		return contentType
	}
	head, err := readFileHead(path)
	if err != nil {
		return "application/octet-stream"
	}
	return FileContentType(path, head)
}

func readFileHead(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, sniffBytes))
}

// partContentType is an authored part type, cleaned so it cannot add a part
// header of its own. Empty means Auto: the file's type, or none for text.
func partContentType(value string) string {
	value = strings.TrimSpace(value)
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, value)
}
