package productimages

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"sync"

	"github.com/gen2brain/webp"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/storage"

	"app/internal/imaging"
	"app/models"
)

// OptimizeProductImage generates the 800px WebP thumbnail for one
// uploaded product photo on the public disk, recorded as the photo's
// thumb_path. The original stays untouched, so re-running the job is
// safe and idempotent.
type OptimizeProductImage struct {
	WorkspaceID    int64
	ProductImageID int64
}

func (OptimizeProductImage) JobName() string { return "optimize-product-image" }

const (
	thumbWidth  = 800
	webpQuality = 80
	// maxPixels leaves room for a 50-megapixel phone photo that reached us
	// unshrunk. Past it a photo keeps its original and gets no thumbnail.
	maxPixels = 64_000_000
)

// WebPBackend reports whether gen2brain/webp loaded native libwebp
// ("native") or fell back to the pure-Go wasm2go engine ("wasm2go"),
// along with the loader error when falling back.
func WebPBackend() (string, error) {
	if err := webp.Dynamic(); err != nil {
		return "wasm2go", err
	}
	return "native", nil
}

var warnWebPFallbackOnce sync.Once

func warnIfWebPFallback(ctx context.Context) {
	if err := webp.Dynamic(); err != nil {
		warnWebPFallbackOnce.Do(func() {
			slog.WarnContext(ctx, "gen2brain/webp fell back to pure-Go wasm2go backend; ensure CGO_ENABLED=1 and native libwebp.so/libwebpdemux.so are installed", "err", err)
		})
	}
}

var errDecodeOriginal = errors.New("decode original")

func (j OptimizeProductImage) Handle(ctx context.Context) error {
	warnIfWebPFallback(ctx)
	row, err := model.Find[models.ProductImage](ctx, j.ProductImageID)
	if err != nil {
		return err
	}
	if row.WorkspaceID != j.WorkspaceID {
		return fmt.Errorf("product image %d does not belong to workspace %d", row.ID, j.WorkspaceID)
	}
	data, err := storage.Use("public").GetWithLimit(ctx, row.StoragePath, 32<<20)
	if err != nil {
		return fmt.Errorf("read original: %w", err)
	}
	thumbBytes, err := optimizeImage(data)
	if err != nil {
		if errors.Is(err, errDecodeOriginal) {
			// Bytes no decoder can read will never decode on a retry, so
			// fail the job permanently instead of bouncing back to the queue.
			return queue.Fail(err)
		}
		return err
	}
	thumbPath := ThumbPath(row)
	if err := storage.Use("public").Put(ctx, thumbPath, thumbBytes); err != nil {
		return fmt.Errorf("store %s: %w", thumbPath, err)
	}
	updated, err := model.Query[models.ProductImage]().WhereEq("id", row.ID).
		Update(ctx, db.Values{"thumb_path": thumbPath})
	if err != nil {
		return err
	}
	if updated == 0 {
		_ = storage.Use("public").Delete(ctx, thumbPath)
	}
	return nil
}

func optimizeImage(data []byte) ([]byte, error) {
	if canPassthroughWebP(data, thumbWidth) {
		return data, nil
	}
	img, err := imaging.Read(data, imaging.Limits{Pixels: maxPixels, Width: thumbWidth})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errDecodeOriginal, err)
	}
	return encodeVariant(img)
}

// canPassthroughWebP reports whether data is a structurally valid,
// static, upright WebP whose width is already within maxWidth. Parsing
// the RIFF chunks directly avoids allocating a wasm2go linear memory
// just to inspect the header when native libwebp is unavailable.
func canPassthroughWebP(data []byte, maxWidth int) bool {
	if !imaging.IsWebP(data) {
		return false
	}
	riffSize := binary.LittleEndian.Uint32(data[4:8])
	if riffSize < 4 || uint64(riffSize)+8 > uint64(len(data)) {
		return false
	}
	end := 8 + int(riffSize)
	var (
		w, h         int
		vp8xW, vp8xH int
		seenVP8X     bool
		hasBitstream bool
		hasEXIF      bool
	)
	for off := 12; off < end; {
		if off+8 > end {
			return false
		}
		fourcc := string(data[off : off+4])
		size := binary.LittleEndian.Uint32(data[off+4 : off+8])
		payloadStart := off + 8
		payloadEnd := payloadStart + int(size)
		if int(size) < 0 || payloadEnd > end {
			return false
		}
		payload := data[payloadStart:payloadEnd]
		switch fourcc {
		case "VP8 ":
			if len(payload) < 10 || payload[0]&1 != 0 || payload[3] != 0x9d || payload[4] != 0x01 || payload[5] != 0x2a {
				return false
			}
			w = int(binary.LittleEndian.Uint16(payload[6:8]) & 0x3fff)
			h = int(binary.LittleEndian.Uint16(payload[8:10]) & 0x3fff)
			if seenVP8X && (w != vp8xW || h != vp8xH) {
				return false
			}
			hasBitstream = true
		case "VP8L":
			if len(payload) < 5 || payload[0] != 0x2f {
				return false
			}
			bits := binary.LittleEndian.Uint32(payload[1:5])
			w = int(bits&0x3fff) + 1
			h = int((bits>>14)&0x3fff) + 1
			if seenVP8X && (w != vp8xW || h != vp8xH) {
				return false
			}
			hasBitstream = true
		case "VP8X":
			if seenVP8X || len(payload) != 10 {
				return false
			}
			if payload[0]&0x02 != 0 {
				// Animated WebP: decode first frame into a static thumbnail.
				return false
			}
			vp8xW = int(uint32(payload[4])|uint32(payload[5])<<8|uint32(payload[6])<<16) + 1
			vp8xH = int(uint32(payload[7])|uint32(payload[8])<<8|uint32(payload[9])<<16) + 1
			seenVP8X = true
		case "ANIM":
			return false
		case "EXIF":
			hasEXIF = true
		}
		off = payloadEnd + (int(size) & 1)
	}
	if !hasBitstream || w <= 0 || h <= 0 || w > maxWidth {
		return false
	}
	if hasEXIF {
		if exif, err := webp.DecodeExif(bytes.NewReader(data)); err == nil && exif.Orientation > 1 {
			return false
		}
	}
	return true
}

const maxCachedOpaqueAlpha = thumbWidth * thumbWidth

var (
	cachedOpaqueAlphaOnce sync.Once
	cachedOpaqueAlpha     []byte
)

// opaqueAlpha returns a read-only slice of n bytes all set to 0xff.
// Sizes up to thumbWidth*thumbWidth share a single lazily initialized
// buffer so unresized YCbCr420 encodes avoid allocating an alpha plane.
func opaqueAlpha(n int) []byte {
	if n <= maxCachedOpaqueAlpha {
		cachedOpaqueAlphaOnce.Do(func() {
			cachedOpaqueAlpha = bytes.Repeat([]byte{0xff}, maxCachedOpaqueAlpha)
		})
		return cachedOpaqueAlpha[:n:n]
	}
	return bytes.Repeat([]byte{0xff}, n)
}

// wrapYCbCr420ForWebP wraps an origin-bounded 4:2:0 YCbCr image as an
// opaque *image.NYCbCrA so gen2brain/webp takes its direct YUV420A
// encoding path without converting YCbCr -> RGBA -> YUV420.
func wrapYCbCr420ForWebP(yc *image.YCbCr) *image.NYCbCrA {
	if yc.SubsampleRatio != image.YCbCrSubsampleRatio420 || yc.Rect.Min != (image.Point{}) {
		return nil
	}
	w, h := yc.Rect.Dx(), yc.Rect.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	cw, ch := (w+1)/2, (h+1)/2
	if yc.YStride < w || len(yc.Y) < (h-1)*yc.YStride+w {
		return nil
	}
	if yc.CStride < cw || len(yc.Cb) < (ch-1)*yc.CStride+cw || len(yc.Cr) < (ch-1)*yc.CStride+cw {
		return nil
	}
	return &image.NYCbCrA{
		YCbCr:   *yc,
		A:       opaqueAlpha(w * h),
		AStride: w,
	}
}

func encodeVariant(img image.Image) ([]byte, error) {
	if yc, ok := img.(*image.YCbCr); ok {
		if ny := wrapYCbCr420ForWebP(yc); ny != nil {
			img = ny
		} else {
			// Non-420 YCbCr (e.g. 444, 422) or subimage: convert in
			// parallel row strips rather than letting the encoder
			// convert serially.
			img = imaging.ToRGBA(img)
		}
	}
	var buf bytes.Buffer
	if err := webp.Encode(&buf, img, webp.Options{Quality: webpQuality}); err != nil {
		return nil, fmt.Errorf("encode webp: %w", err)
	}
	return buf.Bytes(), nil
}
