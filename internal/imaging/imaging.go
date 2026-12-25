// Package imaging reads the images people upload: within a memory budget,
// the right way up, and scaled down to the size they will be shown at.
package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"

	"github.com/gen2brain/webp"
)

var (
	// ErrUnreadable reports bytes that are no image we can decode.
	ErrUnreadable = errors.New("imaging: not a readable image")
	// ErrTooLarge reports an image over Limits.Pixels.
	ErrTooLarge = errors.New("imaging: too many pixels")
)

// Limits is what a caller can take. A small file can declare a huge canvas,
// so Pixels is checked before anything is decoded. The result fits Width by
// Height; a zero Height leaves the height free.
type Limits struct {
	Pixels        int
	Width, Height int
}

// Read decodes a JPEG, PNG, GIF or WebP, turned as its camera meant it to be
// seen. It never scales up.
func Read(data []byte, limits Limits) (image.Image, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	if config.Width <= 0 || config.Height <= 0 {
		return nil, fmt.Errorf("%w: empty canvas", ErrUnreadable)
	}
	if config.Width > limits.Pixels/config.Height {
		return nil, fmt.Errorf("%w: %dx%d", ErrTooLarge, config.Width, config.Height)
	}
	var img image.Image
	orientation := 1
	if IsWebP(data) {
		img, err = webp.Decode(bytes.NewReader(data), webp.Options{AutoRotate: true})
		if planes, ok := img.(*image.NYCbCrA); ok && err == nil {
			toFullRange(planes)
		}
	} else {
		img, _, err = image.Decode(bytes.NewReader(data))
		orientation = jpegOrientation(data)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	// Scaled first and turned after, so only the small image is turned.
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if orientation < 5 {
		return turn(resizeToWidth(img, fittingWidth(w, h, limits)), orientation), nil
	}
	width := w
	if fitted := fittingWidth(h, w, limits); fitted < h {
		width = max(1, w*fitted/h)
	}
	return turn(resizeToWidth(img, width), orientation), nil
}

// toFullRange stretches the planes of a decoded WebP, which keeps brightness
// in 16-235 and color in 16-240, to the 0-255 that Go's image types mean by
// the same numbers. Without it every WebP comes out washed: whites turn gray
// and blacks turn dark gray.
func toFullRange(img *image.NYCbCrA) {
	var luma, chroma [256]uint8
	for i := range 256 {
		luma[i] = uint8(min(255, max(0, math.Round(float64(i-16)*255/219))))
		chroma[i] = uint8(min(255, max(0, math.Round(float64(i-128)*255/224)+128)))
	}
	for i, v := range img.Y {
		img.Y[i] = luma[v]
	}
	for i, v := range img.Cb {
		img.Cb[i] = chroma[v]
	}
	for i, v := range img.Cr {
		img.Cr[i] = chroma[v]
	}
}

// fittingWidth is the width at which a w by h image fits the limits.
func fittingWidth(w, h int, limits Limits) int {
	if limits.Height == 0 || h*limits.Width <= w*limits.Height {
		return limits.Width
	}
	return max(1, limits.Height*w/h)
}

// IsWebP reports whether data starts like a WebP file.
func IsWebP(data []byte) bool {
	return len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
}

// turn applies an EXIF orientation (1 to 8).
func turn(src image.Image, orientation int) image.Image {
	if orientation <= 1 || orientation > 8 {
		return src
	}
	from := ToRGBA(src)
	b := from.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if orientation >= 5 {
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range h {
		for x := range w {
			var dx, dy int
			switch orientation {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			s := from.PixOffset(b.Min.X+x, b.Min.Y+y)
			d := dst.PixOffset(dx, dy)
			copy(dst.Pix[d:d+4], from.Pix[s:s+4])
		}
	}
	return dst
}

// jpegOrientation is the EXIF orientation of a JPEG, or 1 when it has none
// we can read.
func jpegOrientation(data []byte) int {
	if len(data) < 2 || data[0] != 0xff || data[1] != 0xd8 {
		return 1
	}
	for rest := data[2:]; len(rest) >= 4 && rest[0] == 0xff; {
		marker := rest[1]
		if marker == 0xff { // padding before a marker
			rest = rest[1:]
			continue
		}
		size := int(binary.BigEndian.Uint16(rest[2:]))
		if marker == 0xda || size < 2 || len(rest) < 2+size {
			return 1
		}
		segment := rest[4 : 2+size]
		if marker == 0xe1 && bytes.HasPrefix(segment, []byte("Exif\x00\x00")) {
			return tiffOrientation(segment[6:])
		}
		rest = rest[2+size:]
	}
	return 1
}

func tiffOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if string(tiff[:2]) == "II" {
		order = binary.LittleEndian
	}
	at := uint64(order.Uint32(tiff[4:]))
	if at+2 > uint64(len(tiff)) {
		return 1
	}
	entries := tiff[at+2:]
	for range order.Uint16(tiff[at:]) {
		if len(entries) < 12 {
			return 1
		}
		if order.Uint16(entries) == 0x0112 {
			if value := int(order.Uint16(entries[8:])); value >= 1 && value <= 8 {
				return value
			}
			return 1
		}
		entries = entries[12:]
	}
	return 1
}
