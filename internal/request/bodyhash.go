package request

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"slices"
	"sync"
	"time"
)

// bodyHashChunk bounds what hashing a streamed body holds in memory. A file
// body is read in this many bytes at a time, never as a whole.
const bodyHashChunk = 64 << 10

// bodyFileStamp identifies one file's contents without reading them. Hashing
// caches on it, and Open re-checks it so a file that changed after signing is
// refused instead of sending bytes the signature does not cover.
type bodyFileStamp struct {
	path    string
	size    int64
	modTime time.Time
}

// bodyHashKey names one hash of one stream: the algorithm, how much of the
// body it covers, and any normalized prefix and suffix around the bytes.
type bodyHashKey struct {
	kind   string
	limit  int64
	prefix string
	suffix string
}

// bodyHashCache is a BodyStream's memo of body hashes. A redirect, retry or
// NTLM replay re-signs the same prepared request; the cache keeps that from
// reading the files again. Any file change clears it.
type bodyHashCache struct {
	mu      sync.Mutex
	stamps  []bodyFileStamp
	entries map[bodyHashKey][]byte
}

// bodyHashProbe wraps the reader a hash reads; tests set it to count how many
// times signing opens a body and how many bytes it reads. It is nil in the app.
var bodyHashProbe func(io.Reader) io.Reader

// Hash hashes the body from its start, or only its first limit bytes when
// limit is positive, without holding it in memory. It reads through Open, so a
// missing or resized file fails the same way a send does, and it stops when
// ctx is cancelled. The result is cached per stream until a file changes.
//
// Hash runs where a send runs: the Send and Runner worker goroutines, or a
// headless CLI process. Prepare never calls it, so code generation cannot
// block the window reading a file.
func (s *BodyStream) Hash(ctx context.Context, newHash func() hash.Hash, limit int64) ([]byte, error) {
	return s.hashWith(ctx, newHash, nil, nil, limit)
}

// hashWith is Hash with a normalized prefix and suffix around the body, which
// Hawk's payload hash needs. The cache key includes them, so two protocols
// hashing the same bytes never share a value.
func (s *BodyStream) hashWith(ctx context.Context, newHash func() hash.Hash, prefix, suffix []byte, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if newHash == nil {
		newHash = sha256.New
	}
	if limit <= 0 || limit > s.length {
		limit = s.length
	}
	key := bodyHashKey{kind: fmt.Sprintf("%T", newHash()), limit: limit, prefix: string(prefix), suffix: string(suffix)}
	stamps, err := s.fileStamps()
	if err != nil {
		return nil, err
	}
	s.hash.mu.Lock()
	if !sameStamps(s.hash.stamps, stamps) {
		// A file changed since the last hash, so every value covers old bytes.
		s.hash.entries = nil
		s.hash.stamps = stamps
	}
	if sum, ok := s.hash.entries[key]; ok {
		s.hash.mu.Unlock()
		return sum, nil
	}
	s.hash.mu.Unlock()

	sum := newHash()
	if len(prefix) > 0 {
		sum.Write(prefix)
	}
	reader, err := s.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	var body io.Reader = io.LimitReader(reader, limit)
	if bodyHashProbe != nil {
		body = bodyHashProbe(body)
	}
	buf := make([]byte, bodyHashChunk)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, readErr := body.Read(buf)
		if n > 0 {
			sum.Write(buf[:n])
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
	}
	if len(suffix) > 0 {
		sum.Write(suffix)
	}
	digest := sum.Sum(nil)

	// A file rewritten during the read would hash a mix of old and new bytes.
	after, err := s.fileStamps()
	if err != nil {
		return nil, err
	}
	if !sameStamps(stamps, after) {
		return nil, errors.New("an upload file changed while the request body was being hashed; send it again")
	}
	s.hash.mu.Lock()
	if sameStamps(s.hash.stamps, after) {
		if s.hash.entries == nil {
			s.hash.entries = map[bodyHashKey][]byte{}
		}
		s.hash.entries[key] = digest
	}
	s.hash.mu.Unlock()
	return digest, nil
}

// fileStamps stats every file part in body order. It never reads their bytes.
func (s *BodyStream) fileStamps() ([]bodyFileStamp, error) {
	var stamps []bodyFileStamp
	for _, part := range s.parts {
		if part.file == "" {
			continue
		}
		info, err := os.Stat(part.file)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, &BodyFileError{Kind: BodyFileNotFound, Path: part.file}
		}
		if err != nil {
			return nil, &BodyFileError{Kind: BodyFileUnreadable, Path: part.file}
		}
		stamps = append(stamps, bodyFileStamp{path: part.file, size: info.Size(), modTime: info.ModTime()})
	}
	return stamps, nil
}

// verifyHash refuses a file that changed after the body was hashed, so a
// signature is never sent over bytes it did not cover. Open calls it before
// reading; a body that was never hashed keeps only Open's size check.
func (s *BodyStream) verifyHash() error {
	s.hash.mu.Lock()
	stamps := slices.Clone(s.hash.stamps)
	hashed := len(s.hash.entries) > 0
	s.hash.mu.Unlock()
	if !hashed {
		return nil
	}
	current, err := s.fileStamps()
	if err != nil {
		return fmt.Errorf("the request body changed after it was signed: %w", err)
	}
	if sameStamps(stamps, current) {
		return nil
	}
	for i, stamp := range stamps {
		if i >= len(current) || !sameStamp(stamp, current[i]) {
			return fmt.Errorf("upload file %q changed after the request was signed; send it again", stamp.path)
		}
	}
	return errors.New("the request body changed after it was signed; send it again")
}

func sameStamps(a, b []bodyFileStamp) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameStamp(a[i], b[i]) {
			return false
		}
	}
	return true
}

func sameStamp(a, b bodyFileStamp) bool {
	return a.path == b.path && a.size == b.size && a.modTime.Equal(b.modTime)
}
