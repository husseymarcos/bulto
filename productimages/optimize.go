package productimages

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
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

// OptimizeProductImage generates the WebP thumbnails for one uploaded
// product photo on the public disk, at thumbWidth and each of smallWidths,
// and records the largest as the photo's thumb_path. The original stays
// untouched, so re-running the job is safe and idempotent.
type OptimizeProductImage struct {
	WorkspaceID    int64
	ProductImageID int64
}

func (OptimizeProductImage) JobName() string { return "optimize-product-image" }

// JobOptions routes photo work to its own lane (config/deploy.yml), worked
// by several high-concurrency workers, so a burst of these jobs cannot
// delay imports or mail queued behind them.
func (OptimizeProductImage) JobOptions() queue.Options { return queue.Options{Queue: "images"} }

// smallWidths are the thumbnails below thumbWidth: 160 for the photos in
// rows, 400 for the cards on a phone. A browser picks one by the names
// thumbPath gives them; resources/js/lib/productPhoto.ts lists the same
// widths.
var smallWidths = []int{160, 400}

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
	variants, err := optimizeVariants(data)
	if err != nil {
		if errors.Is(err, errDecodeOriginal) {
			// Bytes no decoder can read will never decode on a retry, so
			// fail the job permanently instead of bouncing back to the queue.
			return queue.Fail(err)
		}
		return err
	}
	// The small ones go first: a recorded thumb_path promises all of them.
	for _, width := range smallWidths {
		if err := storage.Use("public").Put(ctx, thumbPath(row, width), variants[width]); err != nil {
			return fmt.Errorf("store %s: %w", thumbPath(row, width), err)
		}
	}
	largest := ThumbPath(row)
	if err := storage.Use("public").Put(ctx, largest, variants[thumbWidth]); err != nil {
		return fmt.Errorf("store %s: %w", largest, err)
	}
	updated, err := model.Query[models.ProductImage]().WhereEq("id", row.ID).
		Update(ctx, db.Values{"thumb_path": largest})
	if err != nil {
		return err
	}
	if updated == 0 {
		for _, path := range thumbPaths(row) {
			_ = storage.Use("public").Delete(ctx, path)
		}
	}
	return nil
}

// optimizeVariants returns the WebP bytes for thumbWidth and each small
// width. The original is decoded once, at thumbWidth; the small variants
// are resized from that decoded image instead of decoding the encoded
// thumbnail again, so they skip one lossy WebP round-trip. A small WebP
// that passes through at thumbWidth still passes through unchanged at
// every width it fits, and the original is decoded only when some
// smaller width actually needs it.
func optimizeVariants(data []byte) (map[int][]byte, error) {
	out := make(map[int][]byte, len(smallWidths)+1)
	if canPassthroughWebP(data, thumbWidth) {
		out[thumbWidth] = data
		var img image.Image
		for _, width := range smallWidths {
			if canPassthroughWebP(data, width) {
				out[width] = data
				continue
			}
			if img == nil {
				decoded, err := imaging.Read(data, imaging.Limits{Pixels: maxPixels, Width: thumbWidth})
				if err != nil {
					return nil, fmt.Errorf("shrink thumbnail to %d: %w", width, err)
				}
				img = decoded
			}
			small, err := encodeVariant(imaging.ResizeToWidth(img, width))
			if err != nil {
				return nil, fmt.Errorf("shrink thumbnail to %d: %w", width, err)
			}
			out[width] = small
		}
		return out, nil
	}
	img, err := imaging.Read(data, imaging.Limits{Pixels: maxPixels, Width: thumbWidth})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errDecodeOriginal, err)
	}
	thumb, err := encodeVariant(img)
	if err != nil {
		return nil, err
	}
	out[thumbWidth] = thumb
	for _, width := range smallWidths {
		small, err := encodeVariant(imaging.ResizeToWidth(img, width))
		if err != nil {
			return nil, fmt.Errorf("shrink thumbnail to %d: %w", width, err)
		}
		out[width] = small
	}
	return out, nil
}

// optimizeImage returns data as a WebP at most width pixels wide.
func optimizeImage(data []byte, width int) ([]byte, error) {
	if canPassthroughWebP(data, width) {
		return data, nil
	}
	img, err := imaging.Read(data, imaging.Limits{Pixels: maxPixels, Width: width})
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
		exif, err := webp.DecodeExif(bytes.NewReader(data))
		if err != nil || exif.Orientation > 1 {
			return false
		}
	}
	return true
}

func encodeVariant(img image.Image) ([]byte, error) {
	switch src := img.(type) {
	case *image.YCbCr:
		// In parallel row strips, which the encoder would not do.
		img = imaging.ToRGBA(src)
	case *image.NYCbCrA:
		// The encoder would copy these planes as they are, but WebP keeps
		// brightness in 16-235 and Go in 0-255: the photo would come out
		// lighter. It converts from RGB itself.
		straight := image.NewNRGBA(src.Bounds())
		draw.Draw(straight, straight.Bounds(), src, src.Bounds().Min, draw.Src)
		img = straight
	}
	var buf bytes.Buffer
	if err := webp.Encode(&buf, img, webp.Options{Quality: webpQuality}); err != nil {
		return nil, fmt.Errorf("encode webp: %w", err)
	}
	return buf.Bytes(), nil
}
