package jobs

import (
	"bytes"
	"context"
	"fmt"
	"image"
	stdraw "image/draw"

	"github.com/gen2brain/webp"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/storage"
	"golang.org/x/image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"app/models"
	"app/productimages"
)

// OptimizeProductImage generates WebP variants for one uploaded product photo
// on the public disk: an 800px variant recorded as thumb_path and a 320px
// variant stored next to it as {id}-small.webp for catalog grids. Originals
// stay untouched, so re-running the job is safe and idempotent.
type OptimizeProductImage struct {
	WorkspaceID    int64
	ProductImageID int64
}

const (
	thumbWidth  = 800
	smallWidth  = 320
	webpQuality = 80
)

func (j OptimizeProductImage) Handle(ctx context.Context) error {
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
	img, err := decodeImage(data)
	if err != nil {
		// Bytes no decoder can read will never decode on a retry, so
		// fail the job permanently instead of bouncing back to the queue.
		return queue.Fail(fmt.Errorf("decode original: %w", err))
	}
	thumbPath := productimages.ThumbPath(row)
	smallPath := productimages.SmallPath(row)
	// Derive the small variant from the already-reduced thumb image instead
	// of scaling the full original twice. When the original fits within
	// thumbWidth, resizeToWidth returns it unchanged and the small variant
	// is scaled from the original exactly as before.
	thumb := resizeToWidth(img, thumbWidth)
	if err := storeVariant(ctx, thumbPath, thumb); err != nil {
		return err
	}
	if err := storeVariant(ctx, smallPath, resizeToWidth(thumb, smallWidth)); err != nil {
		return err
	}
	var updated int64
	err = db.Transaction(ctx, func(tx context.Context) error {
		var err error
		updated, err = model.Query[models.ProductImage]().WhereEq("id", row.ID).
			Update(tx, db.Values{"thumb_path": thumbPath})
		return err
	})
	if err != nil {
		return err
	}
	if updated == 0 {
		// The photo was deleted while variants were generated;
		// do not resurrect its files.
		disk := storage.Use("public")
		_ = disk.Delete(ctx, thumbPath)
		_ = disk.Delete(ctx, smallPath)
	}
	return nil
}

func decodeImage(data []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err == nil {
		return img, nil
	}
	return webp.Decode(bytes.NewReader(data), webp.Options{AutoRotate: true})
}

func storeVariant(ctx context.Context, storagePath string, img image.Image) error {
	var buf bytes.Buffer
	if err := webp.Encode(&buf, img, webp.Options{Quality: webpQuality}); err != nil {
		return fmt.Errorf("encode %s: %w", storagePath, err)
	}
	if err := storage.Use("public").Put(ctx, storagePath, buf.Bytes()); err != nil {
		return fmt.Errorf("store %s: %w", storagePath, err)
	}
	return nil
}

// resizeToWidth downscales src to maxWidth pixels wide, preserving aspect
// ratio. Large reductions first halve the image with 2x2 box averages
// (a cheap tent prefilter) until the remaining scale factor is at most 2x,
// so the kernel scale never visits a wide source footprint per output
// pixel on a phone-sized original. Reductions that halved finish with
// CatmullRom, the kernel used previously; small direct reductions finish
// with the cheaper BiLinear tent kernel. Output dimensions are identical
// to a direct scale.
func resizeToWidth(src image.Image, maxWidth int) image.Image {
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= maxWidth || width == 0 {
		return src
	}
	targetW := maxWidth
	targetH := height * maxWidth / width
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
		draw.CatmullRom.Scale(dst, dst.Bounds(), rgba, rgba.Bounds(), draw.Src, nil)
	} else {
		draw.BiLinear.Scale(dst, dst.Bounds(), rgba, rgba.Bounds(), draw.Src, nil)
	}
	return dst
}

func toRGBA(src image.Image) *image.RGBA {
	if rgba, ok := src.(*image.RGBA); ok {
		return rgba
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	stdraw.Draw(dst, dst.Bounds(), src, b.Min, stdraw.Src)
	return dst
}

// halveImage reduces an RGBA image by 2x in each dimension by averaging
// each 2x2 block (edge blocks average the pixels that exist).
func halveImage(src *image.RGBA) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dw, dh := (sw+1)/2, (sh+1)/2
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	if b.Min.X == 0 && b.Min.Y == 0 && sw%2 == 0 && sh%2 == 0 {
		// Fast path for the common decoded-photo shape: every block has
		// exactly four pixels, so no bounds checks or sample counting.
		for y := 0; y < dh; y++ {
			top := (2 * y) * src.Stride
			bot := top + src.Stride
			for x := 0; x < dw; x++ {
				i0 := top + 8*x
				i1 := i0 + 4
				i2 := bot + 8*x
				i3 := i2 + 4
				di := dst.PixOffset(x, y)
				for c := 0; c < 4; c++ {
					sum := uint32(src.Pix[i0+c]) + uint32(src.Pix[i1+c]) +
						uint32(src.Pix[i2+c]) + uint32(src.Pix[i3+c])
					dst.Pix[di+c] = uint8((sum + 2) >> 2)
				}
			}
		}
		return dst
	}
	for y := 0; y < dh; y++ {
		sy := b.Min.Y + 2*y
		yEnd := sy + 2
		if yEnd > b.Max.Y {
			yEnd = b.Max.Y
		}
		for x := 0; x < dw; x++ {
			sx := b.Min.X + 2*x
			xEnd := sx + 2
			if xEnd > b.Max.X {
				xEnd = b.Max.X
			}
			var sum [4]uint32
			var n uint32
			for yy := sy; yy < yEnd; yy++ {
				row := src.PixOffset(sx, yy)
				for xx := sx; xx < xEnd; xx++ {
					i := row + (xx-sx)*4
					sum[0] += uint32(src.Pix[i+0])
					sum[1] += uint32(src.Pix[i+1])
					sum[2] += uint32(src.Pix[i+2])
					sum[3] += uint32(src.Pix[i+3])
					n++
				}
			}
			di := dst.PixOffset(x, y)
			for c := 0; c < 4; c++ {
				dst.Pix[di+c] = uint8((sum[c] + n/2) / n)
			}
		}
	}
	return dst
}
