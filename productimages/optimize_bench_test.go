package productimages

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/gen2brain/webp"
)

func encodeTestJPEG(tb testing.TB, w, h int) []byte {
	tb.Helper()
	src := patternedYCbCr(w, h, image.YCbCrSubsampleRatio420, 0)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: 85}); err != nil {
		tb.Fatal(err)
	}
	return buf.Bytes()
}

func encodeTestPNG(tb testing.TB, w, h int) []byte {
	tb.Helper()
	src := patternedRGBA(w, h)
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		tb.Fatal(err)
	}
	return buf.Bytes()
}

func encodeTestWebP(tb testing.TB, w, h int) []byte {
	tb.Helper()
	src := patternedRGBA(w, h)
	var buf bytes.Buffer
	if err := webp.Encode(&buf, src, webp.Options{Quality: webpQuality}); err != nil {
		tb.Fatal(err)
	}
	return buf.Bytes()
}

// allVariants produces every thumbnail width for one original photo, the
// work OptimizeProductImage.Handle does.
func allVariants(data []byte) (map[int][]byte, error) {
	return optimizeVariants(data)
}

func BenchmarkOptimizeProductImage(b *testing.B) {
	backend, fallbackErr := WebPBackend()
	b.Logf("webp backend: %s (fallback err: %v)", backend, fallbackErr)
	cases := []struct {
		name string
		data []byte
	}{
		{"JPEG_4000x3000", encodeTestJPEG(b, 4000, 3000)},
		{"JPEG_800x600", encodeTestJPEG(b, 800, 600)},
		{"PNG_1600x1200", encodeTestPNG(b, 1600, 1200)},
		{"PNG_800x600", encodeTestPNG(b, 800, 600)},
		{"WebP_1600x1200", encodeTestWebP(b, 1600, 1200)},
		{"WebP_800x600", encodeTestWebP(b, 800, 600)},
		{"WebP_640x480", encodeTestWebP(b, 640, 480)},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(tc.data)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				out, err := optimizeImage(tc.data, thumbWidth)
				if err != nil {
					b.Fatal(err)
				}
				if len(out) == 0 {
					b.Fatal("empty output")
				}
			}
		})
	}
}

func BenchmarkOptimizeAllVariants(b *testing.B) {
	cases := []struct {
		name string
		data []byte
	}{
		{"JPEG_4000x3000", encodeTestJPEG(b, 4000, 3000)},
		{"JPEG_800x600", encodeTestJPEG(b, 800, 600)},
		{"PNG_1600x1200", encodeTestPNG(b, 1600, 1200)},
		{"PNG_800x600", encodeTestPNG(b, 800, 600)},
		{"WebP_1600x1200", encodeTestWebP(b, 1600, 1200)},
		{"WebP_800x600", encodeTestWebP(b, 800, 600)},
		{"WebP_640x480", encodeTestWebP(b, 640, 480)},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				out, err := allVariants(tc.data)
				if err != nil {
					b.Fatal(err)
				}
				if len(out[thumbWidth]) == 0 {
					b.Fatal("empty output")
				}
				for _, width := range smallWidths {
					if len(out[width]) == 0 {
						b.Fatalf("empty variant at %d", width)
					}
				}
			}
		})
	}
}
