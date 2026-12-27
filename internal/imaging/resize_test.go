package imaging

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"testing"
)

func pixelHash(img *image.RGBA) string {
	sum := sha256.Sum256(img.Pix)
	return hex.EncodeToString(sum[:])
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

func TestScaleRGBAMatchesFrozenPixels(t *testing.T) {
	cases := []struct {
		name     string
		kernel   scaleKernel
		sw, sh   int
		dw, dh   int
		subimage bool
		wantHash string
	}{
		{"catmullRom down", catmullRomKernel, 37, 23, 11, 7, false, "75ba360adf6647feb5ce4ebb98d14d11212e5fb14794ee1cd10c5e927799fd45"},
		{"catmullRom exact quarters", catmullRomKernel, 64, 48, 16, 12, false, "004168fe917947917da548a78f30fa3770347091b94896610474a087e4a74067"},
		{"catmullRom subimage src", catmullRomKernel, 37, 23, 13, 9, true, "43d7f97b77eba3d42d4f7f0ab733773fe5be1bc845ed720fe40e287d7ed46536"},
		{"bilinear down", biLinearKernel, 101, 67, 33, 22, false, "6632b09507bc78fb3ac271235ecf58f5c95586476b3054eeff69e0169d558d12"},
		{"bilinear mild down", biLinearKernel, 40, 30, 32, 24, false, "1ea14cfe1d31b45105e346ee2507d5f6245594d09dc49741711186a83ae15a2e"},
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
			if hash := pixelHash(got); hash != tc.wantHash {
				t.Fatalf("scaleRGBA hash = %s, want %s", hash, tc.wantHash)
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

	wantHash := "486ae76a54e2edf30bea3c96150ef96db92fddd9e7bce9049288b0cea2ea7d25"
	if hash := pixelHash(got); hash != wantHash {
		t.Fatalf("resizeToWidth large YCbCr hash = %s, want %s", hash, wantHash)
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
			want := halveImage(ToRGBA(src))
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
		rgba := ToRGBA(src)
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

// Opaque sources (the photo case) must scale exactly like the frozen output.
func TestScaleRGBAOpaqueMatchesFrozenPixels(t *testing.T) {
	cases := []struct {
		name     string
		kernel   scaleKernel
		sw, sh   int
		dw, dh   int
		wantHash string
	}{
		{"catmullRom opaque", catmullRomKernel, 257, 193, 128, 96, "44f3fc7350a27dd07cd02cd43c4c5942fc116942cb92f954385d7f7f20289cb3"},
		{"bilinear opaque", biLinearKernel, 301, 201, 200, 134, "bcc9da7e9f788cc680cb8ac4d81d4f9f613f20898aa6b28aad32a7906e3b7ca8"},
		{"bilinear opaque mild", biLinearKernel, 40, 30, 32, 24, "e14b8091db9129e2c813854a626a20b1cb678395b7a461cedf71b4743b54bf16"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := patternedRGBA(tc.sw, tc.sh)
			for i := 3; i < len(src.Pix); i += 4 {
				src.Pix[i] = 255
			}
			got := image.NewRGBA(image.Rect(0, 0, tc.dw, tc.dh))
			scaleRGBA(got, src, tc.kernel)
			if hash := pixelHash(got); hash != tc.wantHash {
				t.Fatalf("opaque scaleRGBA hash = %s, want %s", hash, tc.wantHash)
			}
		})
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
