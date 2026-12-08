package jobs

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"path"
	"strconv"

	"github.com/gen2brain/webp"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"golang.org/x/image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"app/models"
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
		return fmt.Errorf("decode original: %w", err)
	}
	dir := path.Dir(row.StoragePath)
	thumbPath := dir + "/" + strconv.FormatInt(row.ID, 10) + "-thumb.webp"
	smallPath := dir + "/" + strconv.FormatInt(row.ID, 10) + "-small.webp"
	if err := putVariant(ctx, thumbPath, img, thumbWidth); err != nil {
		return err
	}
	if err := putVariant(ctx, smallPath, img, smallWidth); err != nil {
		return err
	}
	err = db.Transaction(ctx, func(tx context.Context) error {
		_, err := model.Query[models.ProductImage]().WhereEq("id", row.ID).
			Update(tx, db.Values{"thumb_path": thumbPath})
		return err
	})
	return err
}

func decodeImage(data []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err == nil {
		return img, nil
	}
	return webp.Decode(bytes.NewReader(data), webp.Options{AutoRotate: true})
}

func putVariant(ctx context.Context, storagePath string, src image.Image, maxWidth int) error {
	resized := resizeToWidth(src, maxWidth)
	var buf bytes.Buffer
	if err := webp.Encode(&buf, resized, webp.Options{Quality: webpQuality}); err != nil {
		return fmt.Errorf("encode %s: %w", storagePath, err)
	}
	if err := storage.Use("public").Put(ctx, storagePath, buf.Bytes()); err != nil {
		return fmt.Errorf("store %s: %w", storagePath, err)
	}
	return nil
}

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
	dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, bounds, draw.Src, nil)
	return dst
}
