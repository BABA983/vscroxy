package playground

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"crypto/rand"
	"encoding/json/v2"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/vmihailenco/msgpack/v5"
)

const (
	maxBytes      = 102400
	maxStream     = 100
	maxLargeItems = 5000
	maxDripBytes  = 10240
)

func registerFormats(mux *http.ServeMux) {
	rt := newRoutes(mux)
	rt.handle("GET /json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, sampleJSON)
	})
	rt.handle("GET /xml", func(w http.ResponseWriter, r *http.Request) {
		write(w, "application/xml; charset=utf-8", []byte(sampleXML))
	})
	rt.handle("GET /html", func(w http.ResponseWriter, r *http.Request) {
		write(w, "text/html; charset=utf-8", []byte(sampleHTML))
	})
	rt.handle("GET /text", func(w http.ResponseWriter, r *http.Request) {
		write(w, "text/plain; charset=utf-8", []byte("Hello from the Playground.\nThis is plain text.\n"))
	})
	rt.handle("GET /encoding/utf8", func(w http.ResponseWriter, r *http.Request) {
		write(w, "text/plain; charset=utf-8", []byte(sampleUTF8))
	})
	rt.handle("GET /image/png", func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		_ = png.Encode(&buf, gradient())
		write(w, "image/png", buf.Bytes())
	})
	rt.handle("GET /image/jpeg", func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		_ = jpeg.Encode(&buf, gradient(), &jpeg.Options{Quality: 85})
		write(w, "image/jpeg", buf.Bytes())
	})
	rt.handle("GET /image/svg", func(w http.ResponseWriter, r *http.Request) {
		write(w, "image/svg+xml", []byte(sampleSVG))
	})
	rt.handle("GET /bytes/{n}", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(r.PathValue("n"))
		if err != nil || n < 0 || n > maxBytes {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("n must be 0 to %d", maxBytes)})
			return
		}
		b := make([]byte, n)
		rand.Read(b)
		write(w, "application/octet-stream", b)
	})

	compressed := func(encoding string, wrap func(io.Writer) io.WriteCloser) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			e, err := echoOf(r)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			var buf bytes.Buffer
			zw := wrap(&buf)
			body, _ := json.Marshal(map[string]any{encoding: true, "method": e.Method, "headers": e.Headers, "origin": e.Origin, "args": e.Args, "url": e.URL})
			_, _ = zw.Write(body)
			_ = zw.Close()
			w.Header().Set("Content-Encoding", encoding)
			w.Header().Set("Vary", "Accept-Encoding")
			write(w, "application/json; charset=utf-8", buf.Bytes())
		}
	}
	rt.handle("GET /gzip", compressed("gzip", func(w io.Writer) io.WriteCloser { return gzip.NewWriter(w) }))
	rt.handle("GET /deflate", compressed("deflate", func(w io.Writer) io.WriteCloser { return zlib.NewWriter(w) }))
	rt.handle("GET /brotli", compressed("br", func(w io.Writer) io.WriteCloser { return brotli.NewWriter(w) }))

	rt.handle("GET /stream/{n}", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(r.PathValue("n"))
		if err != nil || n < 1 || n > maxStream {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("n must be 1 to %d", maxStream)})
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		rc := http.NewResponseController(w)
		for i := range n {
			if i > 0 && !sleep(r, 100*time.Millisecond) {
				return
			}
			line, _ := json.Marshal(map[string]any{"id": i, "of": n, "at": time.Now().UTC().Format(time.RFC3339Nano)})
			if _, err := w.Write(append(line, '\n')); err != nil {
				return
			}
			if rc.Flush() != nil {
				return
			}
		}
	})
	rt.handle("GET /drip", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		duration, numbytes := 2.0, 10
		var err error
		if s := q.Get("duration"); s != "" {
			if duration, err = strconv.ParseFloat(s, 64); err != nil || duration < 0 || duration > 10 {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "duration must be 0 to 10 seconds"})
				return
			}
		}
		if s := q.Get("numbytes"); s != "" {
			if numbytes, err = strconv.Atoi(s); err != nil || numbytes < 1 || numbytes > maxDripBytes {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("numbytes must be 1 to %d", maxDripBytes)})
				return
			}
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(numbytes))
		rc := http.NewResponseController(w)
		gap := time.Duration(duration * float64(time.Second) / float64(numbytes))
		for i := range numbytes {
			if i > 0 && !sleep(r, gap) {
				return
			}
			if _, err := w.Write([]byte{'*'}); err != nil || rc.Flush() != nil {
				return
			}
		}
	})
	rt.handle("GET /large-json", func(w http.ResponseWriter, r *http.Request) {
		items := 1000
		if s := r.URL.Query().Get("items"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 0 || n > maxLargeItems {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("items must be 0 to %d", maxLargeItems)})
				return
			}
			items = n
		}
		roles := []string{"admin", "editor", "viewer"}
		list := make([]map[string]any, items)
		for i := range list {
			list[i] = map[string]any{
				"id": i + 1, "name": fmt.Sprintf("Item %d", i+1), "role": roles[i%len(roles)],
				"active": i%2 == 0, "score": float64(i%100) / 4, "tags": []string{"tag" + strconv.Itoa(i%7), "tag" + strconv.Itoa(i%11)},
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"count": items, "items": list})
	})
	rt.handle("GET /msgpack", func(w http.ResponseWriter, r *http.Request) {
		b, err := msgpack.Marshal(map[string]any{"name": "Playground", "format": "msgpack", "numbers": []int{1, 2, 3}, "ok": true, "nothing": nil, "pi": 3.14159})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		write(w, "application/msgpack", b)
	})
}

func write(w http.ResponseWriter, contentType string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// gradient is a 64×64 test image.
func gradient() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			img.Set(x, y, color.RGBA{R: uint8(x * 4), G: uint8(y * 4), B: uint8(255 - x*2 - y*2), A: 255})
		}
	}
	return img
}

var sampleJSON = map[string]any{
	"slideshow": map[string]any{
		"title":     "Sample Slide Show",
		"author":    "Yours Truly",
		"date":      "2026-01-01",
		"published": true,
		"rating":    4.5,
		"views":     1024,
		"draft":     nil,
		"tags":      []any{"demo", "json", "ünïcödé", "日本語", "🚀"},
		"slides": []any{
			map[string]any{"title": "Wake up to WonderWidgets!", "type": "all"},
			map[string]any{"title": "Overview", "type": "all", "items": []any{"Why WonderWidgets are great", "Who buys WonderWidgets"}},
		},
	},
}

const sampleXML = `<?xml version="1.0" encoding="UTF-8"?>
<slideshow title="Sample Slide Show" date="2026-01-01" author="Yours Truly">
  <slide type="all">
    <title>Wake up to WonderWidgets!</title>
  </slide>
  <slide type="all">
    <title>Overview</title>
    <item>Why <em>WonderWidgets</em> are great</item>
    <item>Who <em>buys</em> WonderWidgets</item>
  </slide>
</slideshow>
`

const sampleHTML = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Playground</title></head>
<body>
  <h1>Playground</h1>
  <p>This page is served by the local playground server.</p>
  <ul><li>Echo</li><li>Auth</li><li>Formats</li></ul>
</body>
</html>
`

const sampleSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="0 0 64 64">
  <defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#4f46e5"/><stop offset="1" stop-color="#06b6d4"/></linearGradient></defs>
  <rect width="64" height="64" rx="12" fill="url(#g)"/>
  <circle cx="32" cy="32" r="14" fill="#fff"/>
</svg>
`

const sampleUTF8 = `UTF-8 sample
English: The quick brown fox jumps over the lazy dog.
中文: 我能吞下玻璃而不伤身体。
日本語: 私はガラスを食べられます。それは私を傷つけません。
한국어: 나는 유리를 먹을 수 있어요. 그래도 아프지 않아요.
Русский: Я могу есть стекло, оно мне не вредит.
Ελληνικά: Μπορώ να φάω σπασμένα γυαλιά χωρίς να πάθω τίποτα.
العربية: أنا قادر على أكل الزجاج و هذا لا يؤلمني.
עברית: אני יכול לאכול זכוכית וזה לא מזיק לי.
हिन्दी: मैं काँच खा सकता हूँ और मुझे उससे कोई चोट नहीं पहुंचती.
ไทย: ฉันกินกระจกได้ แต่มันไม่ทำให้ฉันเจ็บ
Math: ∀x ∈ ℝ, x² ≥ 0; ∑ ∫ √ ∞ ≠ ≈
Emoji: 😀 🎉 🚀 👩‍💻 🏳️‍🌈 🇯🇵
`
