package capture

// Response bodies reach the app decoded: the Content-Encoding an exchange
// advertised is undone before the bytes are stored on a Flow, so the viewer,
// scripts, checks, copy and save all see the representation the server meant.
// The wire size stays on Flow.Bytes; the decoded size is ResponseBodySize.
// A body whose encoding cannot be undone is kept as it arrived and marked
// binary, never shown as text that is not what the server sent.

import (
	"bytes"
	"errors"
	"io"
	"strings"
)

const (
	// maxReplayBody is how much of a response an authored send keeps inline,
	// as before: the rest is counted but not retained.
	maxReplayBody = 8 << 20
	// maxDecodedBody bounds a decompression bomb. A capture body that decodes
	// past it is kept as wire bytes and shown as binary.
	maxDecodedBody = 512 << 20
)

// decodeBody undoes a Content-Encoding chain for a buffered body.
func decodeBody(data []byte, encoding string) ([]byte, error) {
	if len(data) == 0 {
		return data, nil
	}
	dec, err := newDecoder(encoding, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer dec.Close()
	decoded, err := io.ReadAll(io.LimitReader(dec, maxDecodedBody+1))
	if err != nil {
		return nil, err
	}
	if len(decoded) > maxDecodedBody {
		return nil, errors.New("the decoded body is larger than 512 MiB")
	}
	return decoded, nil
}

// readReplayBody reads an authored response as the flow carries it. It returns
// the decoded head, the number of wire bytes and decoded bytes, and whether the
// bytes are still encoded because they could not be decoded. A body over
// maxReplayBody keeps its head; the rest is still decoded and counted.
func readReplayBody(src io.Reader, encoding string) (body []byte, wireSize, decodedSize int, binary bool, err error) {
	wire := &wireBody{r: src, limit: maxReplayBody}
	if identityEncoding(encoding) {
		head, readErr := io.ReadAll(io.LimitReader(wire, maxReplayBody))
		if readErr != nil {
			return nil, wire.n, 0, false, readErr
		}
		rest, readErr := io.Copy(io.Discard, wire)
		if readErr != nil {
			return nil, wire.n, 0, false, readErr
		}
		return head, wire.n, len(head) + int(rest), false, nil
	}

	dec, err := newDecoder(encoding, wire)
	if err != nil {
		// The bytes are not text: keep the wire head for the hex view.
		return rawReplayBody(wire)
	}
	head, readErr := io.ReadAll(io.LimitReader(dec, maxReplayBody))
	if readErr != nil {
		_ = dec.Close()
		raw, drainErr := wireFallback(wire)
		if drainErr != nil {
			return nil, wire.n, 0, false, drainErr
		}
		return raw, wire.n, wire.n, true, nil
	}
	// Drain the rest so the decoded size is the whole body's and the wire size
	// is what the transfer actually carried. The bound keeps a compression
	// bomb from growing the heap or the CPU without limit.
	room := int64(maxDecodedBody) + 1 - int64(len(head))
	rest, readErr := io.Copy(io.Discard, io.LimitReader(dec, room))
	_ = dec.Close()
	if readErr != nil || int64(len(head))+rest > maxDecodedBody {
		raw, drainErr := wireFallback(wire)
		if drainErr != nil {
			return nil, wire.n, 0, false, drainErr
		}
		return raw, wire.n, wire.n, true, nil
	}
	return head, wire.n, len(head) + int(rest), false, nil
}

// rawReplayBody drains the wire bytes and returns their head as a binary body.
func rawReplayBody(wire *wireBody) ([]byte, int, int, bool, error) {
	head, err := wireFallback(wire)
	if err != nil {
		return nil, wire.n, 0, false, err
	}
	return head, wire.n, wire.n, true, nil
}

// wireFallback reads what is left of the wire bytes into the head and counts
// the rest, so a body that stopped decoding is still complete as it arrived.
func wireFallback(wire *wireBody) ([]byte, error) {
	head := append([]byte(nil), wire.head...)
	if room := maxReplayBody - len(head); room > 0 {
		more, err := io.ReadAll(io.LimitReader(wire, int64(room)))
		if err != nil {
			return nil, err
		}
		head = append(head, more...)
	}
	if _, err := io.Copy(io.Discard, wire); err != nil {
		return nil, err
	}
	return head, nil
}

// identityEncoding reports whether a Content-Encoding names no transformation.
func identityEncoding(encoding string) bool {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "", "identity":
		return true
	}
	return false
}

// wireBody counts the bytes it passes and keeps their head, so a body that
// stops decoding can still be shown and saved as the bytes that arrived.
type wireBody struct {
	r     io.Reader
	n     int
	head  []byte
	limit int
}

func (w *wireBody) Read(p []byte) (int, error) {
	n, err := w.r.Read(p)
	w.n += n
	if room := w.limit - len(w.head); room > 0 && n > 0 {
		w.head = append(w.head, p[:min(n, room)]...)
	}
	return n, err
}
