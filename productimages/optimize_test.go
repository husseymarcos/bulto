package productimages

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"testing"

	"github.com/gen2brain/webp"

	"app/internal/imaging"
)

// patternedYCbCr builds a deterministic YCbCr image with the given
// subsample ratio; pad widens every plane stride beyond its row width
// (padding bytes hold junk the code must not read).
func patternedYCbCr(w, h int, ratio image.YCbCrSubsampleRatio, pad int) *image.YCbCr {
	var cw, ch int
	switch ratio {
	case image.YCbCrSubsampleRatio420:
		cw, ch = (w+1)/2, (h+1)/2
	case image.YCbCrSubsampleRatio444:
		cw, ch = w, h
	default:
		panic("unsupported ratio in test helper")
	}
	img := &image.YCbCr{
		Y:              make([]byte, (w+pad)*h),
		Cb:             make([]byte, (cw+pad)*ch),
		Cr:             make([]byte, (cw+pad)*ch),
		YStride:        w + pad,
		CStride:        cw + pad,
		SubsampleRatio: ratio,
		Rect:           image.Rect(0, 0, w, h),
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Y[y*img.YStride+x] = uint8((x*3 + y*5) % 256)
		}
	}
	for y := 0; y < ch; y++ {
		for x := 0; x < cw; x++ {
			i := y*img.CStride + x
			img.Cb[i] = uint8((x*7 + y*11 + 40) % 256)
			img.Cr[i] = uint8((x*13 + y*3 + 90) % 256)
		}
	}
	return img
}

// patternedRGBA fills an image with varying color and alpha so premultiplied
// scaling paths are exercised, deterministically.
func patternedRGBA(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := img.PixOffset(x, y)
			img.Pix[i+0] = uint8((x*3 + y*5) % 256)
			img.Pix[i+1] = uint8((x*5 + y*11 + 40) % 256)
			img.Pix[i+2] = uint8((x*7 + y*3 + 90) % 256)
			img.Pix[i+3] = uint8((x*13 + y*7) % 256)
		}
	}
	return img
}

func solidImage(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i+0] = c.R
		img.Pix[i+1] = c.G
		img.Pix[i+2] = c.B
		img.Pix[i+3] = c.A
	}
	return img
}

// storeVariant converts an unresized YCbCr source to RGBA before
// encoding; the encoded WebP bytes must be unchanged by that
// conversion (YCbCr is opaque, so both paths hand the encoder the
// same pixels).
func TestYCbCrToRGBAEncodeBytesEqual(t *testing.T) {
	for _, ratio := range []image.YCbCrSubsampleRatio{
		image.YCbCrSubsampleRatio420,
		image.YCbCrSubsampleRatio444,
	} {
		src := patternedYCbCr(120, 90, ratio, 0)
		var want, got bytes.Buffer
		if err := webp.Encode(&want, src, webp.Options{Quality: webpQuality}); err != nil {
			t.Fatal(err)
		}
		if err := webp.Encode(&got, imaging.ToRGBA(src), webp.Options{Quality: webpQuality}); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(want.Bytes(), got.Bytes()) {
			t.Fatalf("ratio %v: WebP bytes differ after YCbCr->RGBA conversion", ratio)
		}
	}
}

func TestWebPBackend(t *testing.T) {
	backend, err := WebPBackend()
	t.Logf("webp backend: %s (fallback err: %v)", backend, err)
	if err == nil && backend != "native" {
		t.Fatalf("WebPBackend() = %q, nil; want native", backend)
	}
	if err != nil && backend != "wasm2go" {
		t.Fatalf("WebPBackend() = %q, %v; want wasm2go", backend, err)
	}
	if os.Getenv("BULTO_REQUIRE_NATIVE_WEBP") == "1" && err != nil {
		t.Fatalf("expected native libwebp backend (BULTO_REQUIRE_NATIVE_WEBP=1), got %s: %v", backend, err)
	}
}

func TestOptimizeImageWebPPassthrough(t *testing.T) {
	t.Run("lossy within thumbWidth passes through unchanged", func(t *testing.T) {
		var buf bytes.Buffer
		if err := webp.Encode(&buf, patternedRGBA(640, 480), webp.Options{Quality: webpQuality}); err != nil {
			t.Fatal(err)
		}
		orig := buf.Bytes()
		got, err := optimizeImage(orig)
		if err != nil {
			t.Fatalf("optimizeImage: %v", err)
		}
		if !bytes.Equal(got, orig) {
			t.Fatalf("expected identical passthrough bytes for 640x480 lossy WebP")
		}
	})

	t.Run("lossless within thumbWidth passes through unchanged", func(t *testing.T) {
		var buf bytes.Buffer
		if err := webp.Encode(&buf, patternedRGBA(320, 240), webp.Options{Lossless: true}); err != nil {
			t.Fatal(err)
		}
		orig := buf.Bytes()
		got, err := optimizeImage(orig)
		if err != nil {
			t.Fatalf("optimizeImage: %v", err)
		}
		if !bytes.Equal(got, orig) {
			t.Fatalf("expected identical passthrough bytes for 320x240 lossless WebP")
		}
	})

	t.Run("oversized WebP is resized", func(t *testing.T) {
		var buf bytes.Buffer
		if err := webp.Encode(&buf, patternedRGBA(1000, 600), webp.Options{Quality: webpQuality}); err != nil {
			t.Fatal(err)
		}
		got, err := optimizeImage(buf.Bytes())
		if err != nil {
			t.Fatalf("optimizeImage: %v", err)
		}
		decoded, err := webp.Decode(bytes.NewReader(got))
		if err != nil {
			t.Fatalf("decode output: %v", err)
		}
		if decoded.Bounds().Dx() != thumbWidth || decoded.Bounds().Dy() != 480 {
			t.Fatalf("resized WebP bounds = %v, want %dx480", decoded.Bounds(), thumbWidth)
		}
	})

	t.Run("truncated WebP is rejected", func(t *testing.T) {
		var buf bytes.Buffer
		if err := webp.Encode(&buf, patternedRGBA(320, 240), webp.Options{Quality: webpQuality}); err != nil {
			t.Fatal(err)
		}
		truncated := buf.Bytes()[:len(buf.Bytes())/2]
		if canPassthroughWebP(truncated, thumbWidth) {
			t.Fatalf("canPassthroughWebP returned true for truncated WebP")
		}
		if _, err := optimizeImage(truncated); err == nil {
			t.Fatalf("optimizeImage succeeded on truncated WebP, want error")
		}
	})

	t.Run("animated WebP is not passed through", func(t *testing.T) {
		anim := &webp.WEBP{
			Image: []image.Image{
				solidImage(64, 64, color.RGBA{R: 255, A: 255}),
				solidImage(64, 64, color.RGBA{B: 255, A: 255}),
			},
			Delay: []int{100, 100},
		}
		var buf bytes.Buffer
		if err := webp.EncodeAll(&buf, anim, webp.Options{Quality: webpQuality}); err != nil {
			t.Fatal(err)
		}
		if canPassthroughWebP(buf.Bytes(), thumbWidth) {
			t.Fatalf("canPassthroughWebP returned true for animated WebP")
		}
	})
}

func TestEncodeVariantYCbCr420ZeroCopy(t *testing.T) {
	cases := []struct {
		name string
		w, h int
		pad  int
	}{
		{"even", 120, 90, 0},
		{"odd", 121, 91, 0},
		{"padded strides", 101, 67, 5},
		{"tall beyond cache", 80, 900, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := patternedYCbCr(tc.w, tc.h, image.YCbCrSubsampleRatio420, tc.pad)
			got, err := encodeVariant(src)
			if err != nil {
				t.Fatalf("encodeVariant: %v", err)
			}
			decoded, err := webp.Decode(bytes.NewReader(got))
			if err != nil {
				t.Fatalf("decode output: %v", err)
			}
			if decoded.Bounds().Dx() != tc.w || decoded.Bounds().Dy() != tc.h {
				t.Fatalf("decoded bounds = %v, want %dx%d", decoded.Bounds(), tc.w, tc.h)
			}
		})
	}

	t.Run("non-origin subimage falls back safely", func(t *testing.T) {
		full := patternedYCbCr(100, 80, image.YCbCrSubsampleRatio420, 0)
		sub := full.SubImage(image.Rect(10, 10, 90, 70)).(*image.YCbCr)
		if wrapYCbCr420ForWebP(sub) != nil {
			t.Fatalf("wrapYCbCr420ForWebP should reject non-origin subimage")
		}
		got, err := encodeVariant(sub)
		if err != nil {
			t.Fatalf("encodeVariant(sub): %v", err)
		}
		decoded, err := webp.Decode(bytes.NewReader(got))
		if err != nil {
			t.Fatalf("decode output: %v", err)
		}
		if decoded.Bounds().Dx() != 80 || decoded.Bounds().Dy() != 60 {
			t.Fatalf("decoded bounds = %v, want 80x60", decoded.Bounds())
		}
	})
}
