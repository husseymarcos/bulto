package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

// cameraJPEG is a w by h JPEG as the sensor stored it, red in its top left
// corner, tagged with an EXIF orientation.
func cameraJPEG(t *testing.T, w, h int, orientation uint16, order binary.ByteOrder) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{B: 0xff, A: 0xff}
			if x < w/2 && y < h/2 {
				c = color.RGBA{R: 0xff, A: 0xff}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	tiff := []byte("MM")
	if order == binary.LittleEndian {
		tiff = []byte("II")
	}
	put16 := func(v uint16) { tiff = append(tiff, 0, 0); order.PutUint16(tiff[len(tiff)-2:], v) }
	put32 := func(v uint32) { tiff = append(tiff, 0, 0, 0, 0); order.PutUint32(tiff[len(tiff)-4:], v) }
	put16(42)
	put32(8)
	put16(1)
	put16(0x0112)
	put16(3)
	put32(1)
	put16(orientation)
	put16(0)
	put32(0)
	exif := append([]byte("Exif\x00\x00"), tiff...)
	out := []byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(len(exif) + 2)}
	return append(append(out, exif...), buf.Bytes()[2:]...)
}

func TestReadTurnsPhotosUpright(t *testing.T) {
	// Where the stored top left corner ends up once upright.
	for orientation, corner := range map[uint16]string{
		0: "top left", 1: "top left", 2: "top right", 3: "bottom right", 4: "bottom left",
		5: "top left", 6: "top right", 7: "bottom right", 8: "bottom left", 9: "top left",
	} {
		for _, order := range []binary.ByteOrder{binary.BigEndian, binary.LittleEndian} {
			for _, width := range []int{1000, 40} { // as is, and scaled down
				img, err := Read(cameraJPEG(t, 160, 80, orientation, order), Limits{Pixels: 1 << 20, Width: width})
				if err != nil {
					t.Fatal(err)
				}
				w, h := img.Bounds().Dx(), img.Bounds().Dy()
				wantW, wantH := 160, 80
				if orientation >= 5 && orientation <= 8 {
					wantW, wantH = 80, 160
				}
				if width < wantW {
					wantW, wantH = width, wantH*width/wantW
				}
				if w != wantW || h != wantH {
					t.Fatalf("orientation %d at width %d: %dx%d, want %dx%d", orientation, width, w, h, wantW, wantH)
				}
				got := ""
				for name, at := range map[string]image.Point{
					"top left": {w / 4, h / 4}, "top right": {w * 3 / 4, h / 4},
					"bottom left": {w / 4, h * 3 / 4}, "bottom right": {w * 3 / 4, h * 3 / 4},
				} {
					if r, _, b, _ := img.At(img.Bounds().Min.X+at.X, img.Bounds().Min.Y+at.Y).RGBA(); r > b {
						got += name
					}
				}
				if got != corner {
					t.Fatalf("orientation %d at width %d: corner is at the %q, want %q", orientation, width, got, corner)
				}
			}
		}
	}
}

func TestReadFitsABox(t *testing.T) {
	for _, tc := range []struct {
		orientation   uint16
		w, h          int
		width, height int
	}{
		{1, 160, 80, 40, 20},
		{6, 160, 80, 20, 40},
		{1, 32, 16, 32, 16},
	} {
		img, err := Read(cameraJPEG(t, tc.w, tc.h, tc.orientation, binary.BigEndian), Limits{Pixels: 1 << 20, Width: 40, Height: 40})
		if err != nil {
			t.Fatal(err)
		}
		if w, h := img.Bounds().Dx(), img.Bounds().Dy(); w != tc.width || h != tc.height {
			t.Errorf("%+v: got %dx%d", tc, w, h)
		}
	}
}

func TestReadRefusesHugeAndBrokenImages(t *testing.T) {
	photo := cameraJPEG(t, 160, 80, 6, binary.BigEndian)
	if _, err := Read(photo, Limits{Pixels: 160*80 - 1, Width: 40}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("over the pixel limit: err = %v, want ErrTooLarge", err)
	}
	if _, err := Read(photo, Limits{Pixels: 160 * 80, Width: 40}); err != nil {
		t.Errorf("at the pixel limit: %v", err)
	}
	if _, err := Read([]byte("hola"), Limits{Pixels: 1 << 20, Width: 40}); !errors.Is(err, ErrUnreadable) {
		t.Errorf("not an image: err = %v, want ErrUnreadable", err)
	}
}

func FuzzJPEGOrientation(f *testing.F) {
	f.Add([]byte("\xff\xd8\xff\xe1\x00\x10Exif\x00\x00MM\x00\x2a\xff\xff\xff\xff"))
	f.Add([]byte("\xff\xd8\xff\xe1\x00\x02\xff\xff"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if got := jpegOrientation(data); got < 1 || got > 8 {
			t.Fatalf("orientation %d", got)
		}
	})
}
