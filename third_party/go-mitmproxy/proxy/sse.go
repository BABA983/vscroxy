package proxy

import (
	"bufio"
	"compress/flate"
	"compress/gzip"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
	log "github.com/sirupsen/logrus"
)

// sseReader wraps an io.Reader to parse SSE events and trigger hooks. A
// compressed stream feeds a decoder and parser in the background while the
// original bytes continue to the client unchanged.
type sseReader struct {
	flow      *Flow
	proxy     *Proxy
	reader    *bufio.Reader
	buffer    []byte // Current block, including its original line endings.
	scan      int
	lineStart int
	eventEnd  int
	skipLF    bool // A CR ends a line immediately; a following LF belongs to it.
	ended     bool
	mu        sync.Mutex
	feed      *sseFeed
	done      chan struct{}
}

// sseFeed is an unbounded byte queue between the forwarded compressed stream
// and its decoder. Reads wait for the next chunk, so a decoder sees each
// flushed event instead of the whole response at EOF.
type sseFeed struct {
	mu     sync.Mutex
	cond   *sync.Cond
	buffer []byte
	closed bool
}

func newSSEFeed() *sseFeed {
	f := &sseFeed{}
	f.cond = sync.NewCond(&f.mu)
	return f
}

func (f *sseFeed) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return 0, io.ErrClosedPipe
	}
	f.buffer = append(f.buffer, p...)
	f.cond.Signal()
	return len(p), nil
}

func (f *sseFeed) Read(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for len(f.buffer) == 0 && !f.closed {
		f.cond.Wait()
	}
	if len(f.buffer) == 0 {
		return 0, io.EOF
	}
	n := copy(p, f.buffer)
	f.buffer = f.buffer[n:]
	return n, nil
}

func (f *sseFeed) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	f.cond.Broadcast()
	return nil
}

// newSSEReader creates a new SSE reader wrapper
func newSSEReader(f *Flow, r io.Reader) *sseReader {
	if f != nil && f.Response != nil {
		encoding := strings.ToLower(strings.TrimSpace(f.Response.Header.Get("Content-Encoding")))
		if encoding != "" && encoding != "identity" {
			if _, _, ok := sseDecoder(encoding, nil); ok {
				feed := newSSEFeed()
				decoded := &sseReader{
					flow:   f,
					proxy:  f.ConnContext.proxy,
					reader: bufio.NewReader(r),
					feed:   feed,
					done:   make(chan struct{}),
				}
				go decoded.parseCompressed(f, encoding, feed)
				return decoded
			}
		}
	}
	return &sseReader{
		flow:   f,
		proxy:  f.ConnContext.proxy,
		reader: bufio.NewReader(r),
		buffer: make([]byte, 0, 1024),
	}
}

// gzipSSEReader decodes a stream of gzip members without making the parser
// wait for the next member's header before it can return the current member's
// data. gzip.Reader's default multistream mode checks for that header at every
// member boundary, so a server that closes one member per event and holds the
// connection open would deliver nothing until EOF.
type gzipSSEReader struct {
	reader *bufio.Reader
	gz     *gzip.Reader
	reset  bool
	done   bool
}

func newGzipSSEReader(r io.Reader) (*gzipSSEReader, error) {
	// Pass a ByteReader directly so the gzip reader and each reset share its
	// buffer; bytes read ahead stay available to the next member.
	reader := bufio.NewReader(r)
	gz, err := gzip.NewReader(reader)
	if err != nil {
		return nil, err
	}
	gz.Multistream(false)
	return &gzipSSEReader{reader: reader, gz: gz}, nil
}

func (r *gzipSSEReader) Read(p []byte) (int, error) {
	for {
		if r.done {
			return 0, io.EOF
		}
		if r.reset {
			if err := r.gz.Reset(r.reader); err != nil {
				r.done = true
				if err == io.EOF {
					return 0, io.EOF
				}
				return 0, err
			}
			r.gz.Multistream(false)
			r.reset = false
		}
		n, err := r.gz.Read(p)
		if err != io.EOF {
			return n, err
		}
		r.reset = true
		if n > 0 {
			// Return this member's data before blocking on the next header.
			return n, nil
		}
	}
}

func (r *gzipSSEReader) Close() error {
	r.done = true
	return r.gz.Close()
}

// sseDecoder returns the decoder for a Content-Encoding, or false when the
// encoding is not one this package decodes. A nil reader is a capability
// check.
func sseDecoder(encoding string, r io.Reader) (io.Reader, io.Closer, bool) {
	switch encoding {
	case "gzip":
		if r == nil {
			return nil, nil, true
		}
		decoder, err := newGzipSSEReader(r)
		if err != nil {
			return nil, nil, false
		}
		return decoder, decoder, true
	case "deflate":
		if r == nil {
			return nil, nil, true
		}
		decoder := flate.NewReader(r)
		return decoder, decoder, true
	case "br":
		if r == nil {
			return nil, nil, true
		}
		return brotli.NewReader(r), nil, true
	case "zstd":
		if r == nil {
			return nil, nil, true
		}
		decoder, err := zstd.NewReader(r)
		if err != nil {
			return nil, nil, false
		}
		return decoder, sseCloser(decoder.Close), true
	}
	return nil, nil, false
}

type sseCloser func()

func (close sseCloser) Close() error {
	close()
	return nil
}

// finish releases a reader the request handler will not read again. A client
// that disconnects can stop the writer without another Read, so the handler
// defers this to close the decoded queue and wait for its parser goroutine.
func (sr *sseReader) finish() {
	if sr.feed != nil {
		_ = sr.feed.Close()
		<-sr.done
	}
	sr.mu.Lock()
	sr.triggerEnd()
	sr.mu.Unlock()
}

// parseCompressed consumes the compressed stream in the background. It closes
// done only after every decoded event has been parsed, so the forwarding
// reader can wait for completion before reporting EOF to the handler.
func (sr *sseReader) parseCompressed(f *Flow, encoding string, feed *sseFeed) {
	defer close(sr.done)
	defer feed.Close()
	decoder, closer, ok := sseDecoder(encoding, feed)
	if !ok {
		return
	}
	if closer != nil {
		defer closer.Close()
	}
	parser := &sseReader{flow: f, proxy: sr.proxy, reader: bufio.NewReader(decoder)}
	buf := make([]byte, 32*1024)
	for {
		if _, err := parser.Read(buf); err != nil {
			return
		}
	}
}

// Read implements io.Reader, parsing SSE events as data is read
func (sr *sseReader) Read(p []byte) (n int, err error) {
	sr.mu.Lock()
	defer sr.mu.Unlock()

	if sr.ended {
		return 0, io.EOF
	}

	if sr.feed != nil {
		n, err = sr.reader.Read(p)
		if n > 0 {
			_, _ = sr.feed.Write(p[:n])
		}
		if err != nil {
			_ = sr.feed.Close()
			<-sr.done
			sr.triggerEnd()
		}
		return n, err
	}

	n, err = sr.reader.Read(p)
	if n > 0 {
		sr.buffer = append(sr.buffer, p[:n]...)
		sr.parseEvents()
	}

	if err != nil {
		// Only a blank line dispatches an event, never EOF or a read failure.
		sr.buffer = nil
		sr.triggerEnd()
	}

	return n, err
}

// parseEvents parses SSE events from the buffer
func (sr *sseReader) parseEvents() {
	for sr.scan < len(sr.buffer) {
		i := sr.scan
		b := sr.buffer[i]
		sr.scan++
		if sr.skipLF {
			sr.skipLF = false
			if b == '\n' {
				if i == 0 {
					// The preceding CR dispatched a block; don't retain its LF.
					sr.buffer = sr.buffer[1:]
					sr.scan = 0
				}
				sr.lineStart = sr.scan
				continue
			}
		}
		if b != '\r' && b != '\n' {
			continue
		}
		sr.skipLF = b == '\r'
		if i == sr.lineStart {
			sr.parseAndFlushEvent(string(sr.buffer[:sr.eventEnd]))
			sr.buffer = sr.buffer[sr.scan:]
			sr.scan = 0
			sr.eventEnd = 0
		} else {
			sr.eventEnd = i
		}
		sr.lineStart = sr.scan
	}
}

// parseAndFlushEvent 解析并触发一个事件
func (sr *sseReader) parseAndFlushEvent(eventData string) {
	event, hasData := sr.parseEvent(eventData)
	if !hasData {
		return
	}
	sr.flow.SSE.addEvent(event)
	for _, addon := range sr.proxy.Addons {
		addon.SSEMessage(sr.flow)
	}
}

// parseEvent 解析 SSE 事件文本
func (sr *sseReader) parseEvent(text string) (*SSEEvent, bool) {
	event := &SSEEvent{
		Event: "message",
		Data:  "",
		Raw:   text,
		Time:  time.Now(),
	}

	var data strings.Builder
	hasData := false
	comments, lastRetry := 0, -1
	for line := range strings.FieldsFuncSeq(text, func(r rune) bool { return r == '\r' || r == '\n' }) {
		if strings.HasPrefix(line, ":") {
			comments++
			continue
		}

		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "data":
			hasData = true
			data.WriteString(value)
			data.WriteByte('\n')
		case "event":
			event.Event = value
		case "id":
			event.ID = value
		case "retry":
			if retry, err := strconv.ParseUint(value, 10, strconv.IntSize-1); err == nil {
				event.Retry, lastRetry = int(retry), int(retry)
			}
		}
	}
	for _, addon := range sr.proxy.Addons {
		if comments > 0 {
			addon.StreamControl(sr.flow, "comment", comments)
		}
		if lastRetry >= 0 {
			addon.StreamControl(sr.flow, "retry", lastRetry)
		}
	}
	event.Data = strings.TrimSuffix(data.String(), "\n")
	if event.Event == "" {
		event.Event = "message"
	}
	return event, hasData
}

// triggerEnd marks this reader exhausted; the request handler emits SSEEnd.
func (sr *sseReader) triggerEnd() {
	if sr.ended {
		return
	}

	sr.ended = true

	// The request handler owns SSEEnd, including downstream disconnects
	// that prevent this reader from observing EOF.
	log.Debug("SSE stream ended")
}
