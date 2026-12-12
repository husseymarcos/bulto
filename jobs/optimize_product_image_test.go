package jobs

import (
	"image"
	"image/color"
	"testing"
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
