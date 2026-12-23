package compress_test

import (
	"bytes"
	"compress/gzip"
	"io"
	"strings"
	"sync"
	"testing"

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
	for _, c := range [][3]string{
		{"<html>", `[{"id":1}]`, "</html>"},
		{"", "", ""},
		{"", "x", ""},
		{long, long, long}, // repeats across the seams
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

func BenchmarkGzipSmallPage(b *testing.B) {
	page := []byte(strings.Repeat(`<meta name="theme-color" content="#0a0a0a">`, 200))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := compress.Gzip(page); err != nil {
			b.Fatal(err)
		}
	}
}
