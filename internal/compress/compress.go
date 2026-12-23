// Package compress gzips response bodies with pooled writers, and builds
// gzip bodies around a chunk that was compressed ahead of time.
package compress

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"encoding/binary"
	"hash/crc32"
	"io"
	"net/http"
	"strings"
	"sync"
)

// A writer allocates about 1 MB of tables, more than everything else a page
// needs put together, so writers are reused.
var (
	gzipWriters = sync.Pool{New: func() any { return gzip.NewWriter(io.Discard) }}
	// The level is a constant in range, which is all NewWriter can reject.
	flateWriters = sync.Pool{New: func() any {
		w, _ := flate.NewWriter(io.Discard, flate.DefaultCompression)
		return w
	}}
)

// Gzip returns raw as a gzip file.
func Gzip(raw []byte) ([]byte, error) {
	var buf bytes.Buffer
	w := gzipWriters.Get().(*gzip.Writer)
	defer gzipWriters.Put(w)
	w.Reset(&buf)
	if _, err := w.Write(raw); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Chunk is a part of a body that many responses share.
type Chunk struct {
	Raw []byte
	// Deflated is Raw as DEFLATE blocks that end on a byte boundary and
	// refer to nothing outside Raw, so they fit inside any stream.
	Deflated []byte
}

func NewChunk(raw []byte) (Chunk, error) {
	var buf bytes.Buffer
	if err := deflate(&buf, raw, false); err != nil {
		return Chunk{}, err
	}
	return Chunk{Raw: raw, Deflated: buf.Bytes()}, nil
}

// gzipHeader names DEFLATE, no file name or time, and an unknown system.
var gzipHeader = []byte{0x1f, 0x8b, 8, 0, 0, 0, 0, 0, 0, 255}

// GzipAround returns before + chunk + after as one gzip member,
// compressing only before and after.
func GzipAround(before []byte, chunk Chunk, after []byte) ([]byte, error) {
	var buf bytes.Buffer
	buf.Grow(len(chunk.Deflated) + (len(before)+len(after))/2 + 512)
	buf.Write(gzipHeader)
	if err := deflate(&buf, before, false); err != nil {
		return nil, err
	}
	buf.Write(chunk.Deflated)
	if err := deflate(&buf, after, true); err != nil {
		return nil, err
	}
	sum := crc32.ChecksumIEEE(before)
	sum = crc32.Update(sum, crc32.IEEETable, chunk.Raw)
	sum = crc32.Update(sum, crc32.IEEETable, after)
	out := binary.LittleEndian.AppendUint32(buf.Bytes(), sum)
	return binary.LittleEndian.AppendUint32(out, uint32(len(before)+len(chunk.Raw)+len(after))), nil
}

// deflate appends raw to buf. Only the last part ends the stream; the
// others flush, which ends them on a byte boundary.
func deflate(buf *bytes.Buffer, raw []byte, last bool) error {
	w := flateWriters.Get().(*flate.Writer)
	defer flateWriters.Put(w)
	w.Reset(buf)
	if _, err := w.Write(raw); err != nil {
		return err
	}
	if last {
		return w.Close()
	}
	return w.Flush()
}

// AcceptsGzip reads an Accept-Encoding header.
func AcceptsGzip(header string) bool {
	for part := range strings.SplitSeq(header, ",") {
		encoding := strings.TrimSpace(strings.Split(part, ";")[0])
		if strings.EqualFold(encoding, "gzip") {
			return !strings.Contains(strings.ToLower(part), "q=0")
		}
	}
	return false
}

// MarkGzip sets the headers of a response whose body is now gzip.
func MarkGzip(h http.Header) {
	h.Set("Content-Encoding", "gzip")
	h.Del("Content-Length")
	for _, existing := range h.Values("Vary") {
		for part := range strings.SplitSeq(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(part), "Accept-Encoding") {
				return
			}
		}
	}
	h.Add("Vary", "Accept-Encoding")
}
