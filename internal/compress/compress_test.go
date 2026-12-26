package compress_test

import (
	"bytes"
	"compress/gzip"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/andybalholm/brotli"

	"app/internal/compress"
)

func gunzip(t *testing.T, data []byte) string {
	t.Helper()
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	r.Multistream(false)
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestGzipAroundReadsBackAsOneMember(t *testing.T) {
	long := strings.Repeat("Yerba mate 500g · ", 9000)
	large := strings.Repeat(`{"id":1,"name":"Yerba mate 500g","price":4500},`, 25000) // > 1 MB
	for _, c := range [][3]string{
		{"<html>", `[{"id":1}]`, "</html>"},
		{"", "", ""},
		{"", "x", ""},
		{"prefix", "", "suffix"},
		{"a", "b", "c"},
		{long, long, long}, // repeats across the seams
		{"<html><head></head><body>", large, "</body></html>"},
		{"", large, ""},
	} {
		chunk, err := compress.NewChunk([]byte(c[1]))
		if err != nil {
			t.Fatal(err)
		}
		got, err := compress.GzipAround([]byte(c[0]), chunk, []byte(c[2]))
		if err != nil {
			t.Fatal(err)
		}
		if want := c[0] + c[1] + c[2]; gunzip(t, got) != want {
			t.Fatalf("body of %d bytes did not survive", len(want))
		}
	}
}

func TestGzipAroundLiteralChunkFallback(t *testing.T) {
	chunk, err := compress.NewChunk([]byte(`[{"id":42}]`))
	if err != nil {
		t.Fatal(err)
	}
	// Construct a Chunk without going through NewChunk (zero crc/hasCRC).
	literal := compress.Chunk{Raw: chunk.Raw, Deflated: chunk.Deflated}
	got, err := compress.GzipAround([]byte("before:"), literal, []byte(":after"))
	if err != nil {
		t.Fatal(err)
	}
	if want := `before:[{"id":42}]:after`; gunzip(t, got) != want {
		t.Fatalf("literal chunk body mismatch: got %q, want %q", gunzip(t, got), want)
	}
}

func TestPooledWritersDoNotMixConcurrentBodies(t *testing.T) {
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			body := strings.Repeat(string(rune('a'+i)), 5000)
			for range 50 {
				got, err := compress.Gzip([]byte(body))
				if err != nil {
					t.Error(err)
					return
				}
				r, err := gzip.NewReader(bytes.NewReader(got))
				if err != nil {
					t.Error(err)
					return
				}
				if back, err := io.ReadAll(r); err != nil || string(back) != body {
					t.Errorf("body %d came back changed (err %v)", i, err)
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestAcceptsGzip(t *testing.T) {
	tests := []struct {
		header string
		want   bool
	}{
		{"", false},
		{"deflate, br", false},
		{"gzip", true},
		{"GZIP", true},
		{"deflate, gzip, br", true},
		{"gzip;q=1", true},
		{"gzip;q=1.0", true},
		{"gzip;q=1.000", true},
		{"gzip;q=0.5", true},
		{"gzip;q=0.8", true},
		{"gzip;q=0.9", true},
		{"gzip;q=0.001", true},
		{"br, gzip; q=0.5, deflate; q=0.1", true},
		{"gzip; foo=bar; q=0.5", true},
		{"gzip; foo=bar", true},
		{"gzip;Q=0.5", true},
		{"gzip;q=0", false},
		{"gzip;q=0.0", false},
		{"gzip;q=0.00", false},
		{"gzip;q=0.000", false},
		{"br, gzip; q = 0.000", false},
		{"gzip;Q=0", false},
		{"gzip;q=invalid", false},
		{"gzip;q=-0.5", false},
	}
	for _, tt := range tests {
		if got := compress.AcceptsGzip(tt.header); got != tt.want {
			t.Errorf("AcceptsGzip(%q) = %v, want %v", tt.header, got, tt.want)
		}
	}
}

func TestBrotliRoundTrip(t *testing.T) {
	for _, raw := range []string{
		"",
		"x",
		strings.Repeat("Yerba mate 500g · ", 9000),
		strings.Repeat(`{"id":1,"name":"Yerba mate 500g","price":4500},`, 25000),
	} {
		got, err := compress.Brotli([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		back, err := io.ReadAll(brotli.NewReader(bytes.NewReader(got)))
		if err != nil {
			t.Fatal(err)
		}
		if string(back) != raw {
			t.Fatalf("brotli body of %d bytes did not survive", len(raw))
		}
	}
}

func TestBrotliBeatsGzipOnRepetitiveJSON(t *testing.T) {
	raw := []byte(strings.Repeat(`{"id":1,"name":"Yerba mate 500g","price":4500},`, 25000))
	br, err := compress.Brotli(raw)
	if err != nil {
		t.Fatal(err)
	}
	gz, err := compress.Gzip(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(br) >= len(gz) {
		t.Fatalf("brotli = %d bytes, gzip = %d, want brotli smaller", len(br), len(gz))
	}
}

func TestAcceptsBrotli(t *testing.T) {
	tests := []struct {
		header string
		want   bool
	}{
		{"", false},
		{"gzip", false},
		{"deflate, gzip", false},
		{"br", true},
		{"BR", true},
		{"gzip, br", true},
		{"br;q=1", true},
		{"br;q=0.5", true},
		{"br;Q=0.5", true},
		{"br; foo=bar; q=0.5", true},
		{"br;q=0", false},
		{"br;q=0.0", false},
		{"br;q=0.000", false},
		{"gzip;q=0.5, br; q=0", false},
		{"br;q=invalid", false},
		{"br;q=-0.5", false},
		{"gzip;q=0, br", true},
	}
	for _, tt := range tests {
		if got := compress.AcceptsBrotli(tt.header); got != tt.want {
			t.Errorf("AcceptsBrotli(%q) = %v, want %v", tt.header, got, tt.want)
		}
	}
}

func BenchmarkGzipSmallPage(b *testing.B) {
	page := []byte(strings.Repeat(`<meta name="theme-color" content="#0a0a0a">`, 200))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := compress.Gzip(page); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkGzipAround(b *testing.B) {
	before := []byte(strings.Repeat(`<meta name="theme-color" content="#0a0a0a">`, 40))
	raw := []byte(strings.Repeat(`{"id":1,"name":"Yerba mate 500g","price":4500,"sku":"YM-500"},`, 17000))
	raw = raw[:1<<20]
	after := []byte(`],"categories":[]}</div></body></html>`)
	chunk, err := compress.NewChunk(raw)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := compress.GzipAround(before, chunk, after); err != nil {
			b.Fatal(err)
		}
	}
}
