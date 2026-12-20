package productimages

import (
	"bytes"
	"image"
	"image/color"
	stdraw "image/draw"
	"os"
	"testing"

	"github.com/gen2brain/webp"
	xdraw "golang.org/x/image/draw"
)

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

func TestResizeToWidthDimensions(t *testing.T) {
	cases := []struct {
		name             string
		srcW, srcH, maxW int
		wantW, wantH     int
	}{
		{"phone photo thumb", 4000, 3000, 800, 800, 600},
		{"phone photo small", 4000, 3000, 320, 320, 240},
		{"already thumb width", 800, 600, 800, 800, 600},
		{"below thumb width", 600, 400, 800, 600, 400},
		{"just above small", 321, 100, 320, 320, 99},
		{"at small width", 320, 240, 320, 320, 240},
		{"below small width", 200, 150, 320, 200, 150},
		{"odd dimensions", 4001, 2999, 800, 800, 599},
		{"odd dimensions small", 1200, 900, 320, 320, 240},
		{"tall image", 1000, 4000, 800, 800, 3200},
		{"very wide image", 10000, 10, 800, 800, 1},
		{"width 801", 801, 600, 800, 800, 599},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := solidImage(tc.srcW, tc.srcH, color.RGBA{R: 200, G: 120, B: 40, A: 255})
			got := resizeToWidth(src, tc.maxW)
			b := got.Bounds()
			if b.Dx() != tc.wantW || b.Dy() != tc.wantH {
				t.Fatalf("resize %dx%d to max %d: got %dx%d, want %dx%d",
					tc.srcW, tc.srcH, tc.maxW, b.Dx(), b.Dy(), tc.wantW, tc.wantH)
			}
		})
	}
}

func TestResizeToWidthDoesNotUpscale(t *testing.T) {
	src := solidImage(640, 480, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	got := resizeToWidth(src, 800)
	if got != image.Image(src) {
		t.Fatalf("width below max returned a resized copy, want source unchanged")
	}
}

func TestResizeToWidthPreservesSolidColor(t *testing.T) {
	want := color.RGBA{R: 200, G: 120, B: 40, A: 255}
	src := solidImage(400, 300, want)
	got := resizeToWidth(src, 80)
	rgba, ok := got.(*image.RGBA)
	if !ok {
		t.Fatalf("resized type = %T, want *image.RGBA", got)
	}
	for i := 0; i < len(rgba.Pix); i += 4 {
		for c := 0; c < 3; c++ {
			diff := int(rgba.Pix[i+c]) - int(wantPix(want, c))
			if diff < -1 || diff > 1 {
				t.Fatalf("pixel %d channel %d = %d, want %d ±1", i/4, c, rgba.Pix[i+c], wantPix(want, c))
			}
		}
		if rgba.Pix[i+3] != 255 {
			t.Fatalf("pixel %d alpha = %d, want 255", i/4, rgba.Pix[i+3])
		}
	}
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

func TestScaleRGBAMatchesLibrary(t *testing.T) {
	cases := []struct {
		name     string
		kernel   scaleKernel
		library  xdraw.Scaler
		sw, sh   int
		dw, dh   int
		subimage bool
	}{
		{"catmullRom down", catmullRomKernel, xdraw.CatmullRom, 37, 23, 11, 7, false},
		{"catmullRom exact quarters", catmullRomKernel, xdraw.CatmullRom, 64, 48, 16, 12, false},
		{"catmullRom subimage src", catmullRomKernel, xdraw.CatmullRom, 37, 23, 13, 9, true},
		{"bilinear down", biLinearKernel, xdraw.BiLinear, 101, 67, 33, 22, false},
		{"bilinear mild down", biLinearKernel, xdraw.BiLinear, 40, 30, 32, 24, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			big := patternedRGBA(tc.sw+6, tc.sh+10)
			var src *image.RGBA
			if tc.subimage {
				src = big.SubImage(image.Rect(3, 5, 3+tc.sw, 5+tc.sh)).(*image.RGBA)
			} else {
				src = big.SubImage(image.Rect(0, 0, tc.sw, tc.sh)).(*image.RGBA)
			}
			got := image.NewRGBA(image.Rect(0, 0, tc.dw, tc.dh))
			scaleRGBA(got, src, tc.kernel)
			want := image.NewRGBA(image.Rect(0, 0, tc.dw, tc.dh))
			tc.library.Scale(want, want.Bounds(), src, src.Bounds(), xdraw.Src, nil)
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("scaleRGBA pixels differ from x/image/draw library output")
			}
		})
	}
}

func TestResizeToWidthLargeYCbCrMatchesSequential(t *testing.T) {
	// Above the parallel threshold, with a JPEG-style YCbCr source: the
	// row-strip conversion plus kernel scale must match the plain
	// sequential conversion and library scale pixel for pixel.
	const w, h = 1024, 768
	src := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio444)
	for i := range src.Y {
		src.Y[i] = uint8(i % 251)
	}
	for i := range src.Cb {
		src.Cb[i] = uint8((i*3 + 40) % 256)
	}
	for i := range src.Cr {
		src.Cr[i] = uint8((i*5 + 90) % 256)
	}
	got := resizeToWidth(src, 800).(*image.RGBA)

	ref := image.NewRGBA(image.Rect(0, 0, w, h))
	stdraw.Draw(ref, ref.Bounds(), src, src.Bounds().Min, stdraw.Src)
	want := image.NewRGBA(image.Rect(0, 0, 800, 600))
	xdraw.BiLinear.Scale(want, want.Bounds(), ref, ref.Bounds(), xdraw.Src, nil)
	if !bytes.Equal(got.Pix, want.Pix) {
		t.Fatalf("resizeToWidth large YCbCr pixels differ from sequential reference")
	}
}

func wantPix(c color.RGBA, ch int) uint8 {
	return [4]uint8{c.R, c.G, c.B, c.A}[ch]
}

func TestHalveImageAveragesBlocks(t *testing.T) {
	// 4x2 grayscale ramp; one halving -> 2x1 with 2x2 block averages.
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	vals := []uint8{0, 10, 20, 30, 40, 50, 60, 70}
	for i, v := range vals {
		src.Pix[i*4+0] = v
		src.Pix[i*4+1] = v
		src.Pix[i*4+2] = v
		src.Pix[i*4+3] = 255
	}
	got := halveImage(src)
	if got.Bounds().Dx() != 2 || got.Bounds().Dy() != 1 {
		t.Fatalf("halved bounds = %v, want 2x1", got.Bounds())
	}
	// Block averages: (0+10+40+50)/4=25, (20+30+60+70)/4=45.
	if got.Pix[0] != 25 || got.Pix[4] != 45 {
		t.Fatalf("halved pixels = [%d %d], want [25 45]", got.Pix[0], got.Pix[4])
	}
}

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

// The fused 420 halving must be byte-identical to converting all of
// src to RGBA and halving that, for even and odd sizes and padded
// strides alike.
func TestHalveYCbCr420MatchesConvertThenHalve(t *testing.T) {
	cases := []struct {
		name string
		w, h int
		pad  int
	}{
		{"even", 64, 48, 0},
		{"odd both", 65, 47, 0},
		{"odd width", 63, 48, 0},
		{"odd height", 64, 3, 0},
		{"tiny", 3, 3, 0},
		{"1x1", 1, 1, 0},
		{"2x2", 2, 2, 0},
		{"padded strides odd", 101, 67, 5},
		{"padded strides even", 100, 60, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := patternedYCbCr(tc.w, tc.h, image.YCbCrSubsampleRatio420, tc.pad)
			want := halveImage(toRGBA(src))
			got := halveYCbCr420(src)
			if got.Bounds() != want.Bounds() {
				t.Fatalf("bounds = %v, want %v", got.Bounds(), want.Bounds())
			}
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("fused halving differs from convert-then-halve for %dx%d pad %d", tc.w, tc.h, tc.pad)
			}
		})
	}
}

// resizeToWidth on a 420 photo that requires halving must produce
// exactly the unfused pipeline's pixels (convert, halve, kernel scale).
func TestResizeToWidth420HalvingMatchesReference(t *testing.T) {
	reference := func(src image.Image, maxWidth int) *image.RGBA {
		b := src.Bounds()
		targetW := maxWidth
		targetH := b.Dy() * maxWidth / b.Dx()
		if targetH < 1 {
			targetH = 1
		}
		rgba := toRGBA(src)
		halved := false
		for rgba.Bounds().Dx() > 2*targetW {
			rgba = halveImage(rgba)
			halved = true
		}
		dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
		if halved {
			scaleRGBA(dst, rgba, catmullRomKernel)
		} else {
			scaleRGBA(dst, rgba, biLinearKernel)
		}
		return dst
	}
	cases := []struct {
		name       string
		w, h, maxW int
	}{
		{"two halvings even", 2000, 1500, 320},
		{"two halvings odd", 2001, 1499, 320},
		{"one halving odd", 1000, 999, 320},
		{"barely halves", 641, 480, 320},
		{"no halving", 600, 400, 320},
		{"very wide", 3000, 41, 320},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := patternedYCbCr(tc.w, tc.h, image.YCbCrSubsampleRatio420, 0)
			want := reference(src, tc.maxW)
			got := resizeToWidth(src, tc.maxW)
			rgba, ok := got.(*image.RGBA)
			if !ok {
				t.Fatalf("resized type = %T, want *image.RGBA", got)
			}
			if !bytes.Equal(rgba.Pix, want.Pix) {
				t.Fatalf("resize %dx%d to %d differs from unfused reference", tc.w, tc.h, tc.maxW)
			}
		})
	}
}

// Opaque sources (the photo case) must scale exactly like the library.
func TestScaleRGBAOpaqueMatchesLibrary(t *testing.T) {
	cases := []struct {
		name    string
		kernel  scaleKernel
		library xdraw.Scaler
		sw, sh  int
		dw, dh  int
	}{
		{"catmullRom opaque", catmullRomKernel, xdraw.CatmullRom, 257, 193, 128, 96},
		{"bilinear opaque", biLinearKernel, xdraw.BiLinear, 301, 201, 200, 134},
		{"bilinear opaque mild", biLinearKernel, xdraw.BiLinear, 40, 30, 32, 24},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := patternedRGBA(tc.sw, tc.sh)
			for i := 3; i < len(src.Pix); i += 4 {
				src.Pix[i] = 255
			}
			got := image.NewRGBA(image.Rect(0, 0, tc.dw, tc.dh))
			scaleRGBA(got, src, tc.kernel)
			want := image.NewRGBA(image.Rect(0, 0, tc.dw, tc.dh))
			tc.library.Scale(want, want.Bounds(), src, src.Bounds(), xdraw.Src, nil)
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("opaque scaleRGBA pixels differ from x/image/draw library output")
			}
		})
	}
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
		if err := webp.Encode(&got, toRGBA(src), webp.Options{Quality: webpQuality}); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(want.Bytes(), got.Bytes()) {
			t.Fatalf("ratio %v: WebP bytes differ after YCbCr->RGBA conversion", ratio)
		}
	}
}

func TestHalveImageOddDimensions(t *testing.T) {
	src := solidImage(5, 3, color.RGBA{R: 90, G: 80, B: 70, A: 255})
	got := halveImage(src)
	if got.Bounds().Dx() != 3 || got.Bounds().Dy() != 2 {
		t.Fatalf("halved bounds = %v, want 3x2", got.Bounds())
	}
	for i := 0; i < len(got.Pix); i += 4 {
		if got.Pix[i+0] != 90 || got.Pix[i+1] != 80 || got.Pix[i+2] != 70 {
			t.Fatalf("pixel %d = %v, want solid (90,80,70)", i/4, got.Pix[i:i+3])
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
