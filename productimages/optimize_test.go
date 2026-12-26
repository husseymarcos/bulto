package productimages

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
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

// encodeVariant converts a non-420 YCbCr source to RGBA before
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
		got, err := optimizeImage(orig, thumbWidth)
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
		got, err := optimizeImage(orig, thumbWidth)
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
		got, err := optimizeImage(buf.Bytes(), thumbWidth)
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
		if _, err := optimizeImage(truncated, thumbWidth); err == nil {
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

	t.Run("malformed EXIF does not pass through", func(t *testing.T) {
		var raw bytes.Buffer
		if err := webp.Encode(&raw, patternedRGBA(64, 64), webp.Options{Quality: webpQuality}); err != nil {
			t.Fatal(err)
		}
		// Wrap the VP8 chunk in a VP8X container with a malformed EXIF chunk.
		vp8Chunk := raw.Bytes()[12:]
		vp8xPayload := make([]byte, 10)
		vp8xPayload[0] = 0x08 // EXIF flag
		vp8xPayload[4] = 63   // width - 1
		vp8xPayload[7] = 63   // height - 1
		exifPayload := []byte("not-valid-exif")

		var body bytes.Buffer
		body.WriteString("WEBP")
		body.WriteString("VP8X")
		_ = binary.Write(&body, binary.LittleEndian, uint32(len(vp8xPayload)))
		body.Write(vp8xPayload)
		body.Write(vp8Chunk)
		if len(vp8Chunk)%2 == 1 {
			body.WriteByte(0)
		}
		body.WriteString("EXIF")
		_ = binary.Write(&body, binary.LittleEndian, uint32(len(exifPayload)))
		body.Write(exifPayload)

		var out bytes.Buffer
		out.WriteString("RIFF")
		_ = binary.Write(&out, binary.LittleEndian, uint32(body.Len()))
		out.Write(body.Bytes())

		if canPassthroughWebP(out.Bytes(), thumbWidth) {
			t.Fatalf("canPassthroughWebP returned true for WebP with malformed EXIF")
		}
	})
}

func TestEncodeVariantYCbCr420(t *testing.T) {
	cases := []struct {
		name string
		w, h int
		pad  int
	}{
		{"even", 120, 90, 0},
		{"odd", 121, 91, 0},
		{"padded strides", 101, 67, 5},
		{"tall", 80, 900, 0},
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

	t.Run("non-origin subimage", func(t *testing.T) {
		full := patternedYCbCr(100, 80, image.YCbCrSubsampleRatio420, 0)
		sub := full.SubImage(image.Rect(10, 10, 90, 70)).(*image.YCbCr)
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

// Every size of a photo keeps its colors, whichever format it came in and
// whether or not it had to shrink.
func TestThumbnailsKeepColors(t *testing.T) {
	for _, want := range []color.RGBA{
		{R: 250, G: 250, B: 250, A: 255}, {R: 192, G: 192, B: 192, A: 255},
		{R: 10, G: 10, B: 10, A: 255}, {R: 200, G: 60, B: 40, A: 255},
	} {
		for _, wide := range []int{600, 1600} {
			src := solidImage(wide, 64, want)
			var asJPEG, asWebP bytes.Buffer
			if err := jpeg.Encode(&asJPEG, src, nil); err != nil {
				t.Fatal(err)
			}
			if err := webp.Encode(&asWebP, src, webp.Options{Quality: webpQuality}); err != nil {
				t.Fatal(err)
			}
			for format, original := range map[string][]byte{"jpeg": asJPEG.Bytes(), "webp": asWebP.Bytes()} {
				largest, err := optimizeImage(original, thumbWidth)
				if err != nil {
					t.Fatal(err)
				}
				for _, width := range append([]int{thumbWidth}, smallWidths...) {
					thumb, err := optimizeImage(largest, width)
					if err != nil {
						t.Fatal(err)
					}
					// Not imaging.Read: the test must not share its conversion.
					if got := webPColor(t, thumb); !near(got, want, 4) {
						t.Errorf("%s of %dpx at %d = %v, want about %v", format, wide, width, got, want)
					}
				}
			}
		}
	}
}

func TestOptimizeVariants(t *testing.T) {
	decodedSize := func(data []byte) (int, int) {
		img, err := webp.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return img.Bounds().Dx(), img.Bounds().Dy()
	}

	t.Run("small WebP passes through at every width", func(t *testing.T) {
		var buf bytes.Buffer
		if err := webp.Encode(&buf, patternedRGBA(150, 100), webp.Options{Quality: webpQuality}); err != nil {
			t.Fatal(err)
		}
		orig := buf.Bytes()
		out, err := optimizeVariants(orig)
		if err != nil {
			t.Fatal(err)
		}
		for _, width := range append([]int{thumbWidth}, smallWidths...) {
			if !bytes.Equal(out[width], orig) {
				t.Errorf("variant at %d is not the original bytes", width)
			}
		}
	})

	t.Run("WebP between small widths passes through only where it fits", func(t *testing.T) {
		var buf bytes.Buffer
		if err := webp.Encode(&buf, patternedRGBA(640, 480), webp.Options{Quality: webpQuality}); err != nil {
			t.Fatal(err)
		}
		orig := buf.Bytes()
		out, err := optimizeVariants(orig)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(out[thumbWidth], orig) {
			t.Error("thumb variant is not the original bytes")
		}
		if w, h := decodedSize(out[400]); w != 400 || h != 300 {
			t.Errorf("400 variant = %dx%d, want 400x300", w, h)
		}
		if w, h := decodedSize(out[160]); w != 160 || h != 120 {
			t.Errorf("160 variant = %dx%d, want 160x120", w, h)
		}
	})

	t.Run("JPEG variants are sized right", func(t *testing.T) {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, patternedRGBA(600, 450), &jpeg.Options{Quality: 85}); err != nil {
			t.Fatal(err)
		}
		out, err := optimizeVariants(buf.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		for width, want := range map[int][2]int{
			thumbWidth: {600, 450},
			400:        {400, 300},
			160:        {160, 120},
		} {
			if w, h := decodedSize(out[width]); w != want[0] || h != want[1] {
				t.Errorf("variant at %d = %dx%d, want %dx%d", width, w, h, want[0], want[1])
			}
		}
	})

	t.Run("undecodable bytes fail as decode-original", func(t *testing.T) {
		if _, err := optimizeVariants([]byte("not an image")); !errors.Is(err, errDecodeOriginal) {
			t.Fatalf("optimizeVariants(corrupt) err = %v, want errDecodeOriginal", err)
		}
	})
}

// webPColor is the color a browser shows in the middle of a WebP.
func webPColor(t *testing.T, data []byte) color.RGBA {
	t.Helper()
	img, err := webp.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	planes := img.(*image.NYCbCrA)
	x, y := planes.Rect.Dx()/2, planes.Rect.Dy()/2
	luma := 1.164 * (float64(planes.Y[planes.YOffset(x, y)]) - 16)
	cb := float64(planes.Cb[planes.COffset(x, y)]) - 128
	cr := float64(planes.Cr[planes.COffset(x, y)]) - 128
	channel := func(v float64) uint8 { return uint8(min(255, max(0, v))) }
	return color.RGBA{
		R: channel(luma + 1.596*cr), G: channel(luma - 0.392*cb - 0.813*cr), B: channel(luma + 2.017*cb), A: 255,
	}
}

func near(a, b color.RGBA, by int) bool {
	apart := func(x, y uint8) bool { return max(x, y)-min(x, y) > uint8(by) }
	return !apart(a.R, b.R) && !apart(a.G, b.G) && !apart(a.B, b.B)
}

// Photo jobs ride their own queue lane (see config/deploy.yml), worked by a
// separate high-concurrency worker, so they cannot delay imports or mail.
func TestOptimizeProductImageRunsOnTheImagesQueue(t *testing.T) {
	if got := (OptimizeProductImage{}).JobOptions().Queue; got != "images" {
		t.Fatalf("JobOptions().Queue = %q, want %q", got, "images")
	}
}
