package productimages

import (
	"bytes"
	"image"
	"image/color"
	stdraw "image/draw"
	"testing"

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
