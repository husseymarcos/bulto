// Package companylogo owns a workspace's logo: turning an upload into the
// image buyers see, storing it on the public disk, and resolving its URL.
//
// A logo is stored as one small opaque WebP. Transparent artwork is laid
// over white, or over near-black when the artwork itself is light, so it
// stays legible in both catalog themes and in link previews.
package companylogo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"os"

	"github.com/gen2brain/webp"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/str"

	"app/models"
	"app/productimages"
)

const (
	maxSide = 512
	// maxPixels bounds the memory one upload can take once decoded: a small
	// file can declare a huge canvas.
	maxPixels   = 25_000_000
	webpQuality = 90
	// lightLuma is the average brightness (0-255) from which transparent
	// artwork gets the dark backdrop.
	lightLuma = 200
)

// ErrUnusable reports an upload that cannot become a logo: not an image we
// can read, or one with too many pixels.
var ErrUnusable = errors.New("companylogo: unusable image")

// Upload is the part of web.Upload that Prepare needs.
type Upload interface {
	Open() (*os.File, error)
}

// Logo is an upload ready to be stored.
type Logo struct {
	data          []byte
	width, height int
}

// View is what pages need to draw a logo without layout shift.
type View struct {
	URL    string `json:"url"`
	Width  int64  `json:"width"`
	Height int64  `json:"height"`
}

// Prepare decodes, shrinks and flattens an upload. It is slow, so call it
// before opening a transaction.
func Prepare(upload Upload) (Logo, error) {
	file, err := upload.Open()
	if err != nil {
		return Logo{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return Logo{}, err
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Logo{}, fmt.Errorf("%w: %w", ErrUnusable, err)
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > maxPixels/config.Height {
		return Logo{}, fmt.Errorf("%w: %dx%d pixels", ErrUnusable, config.Width, config.Height)
	}
	img, err := productimages.DecodeImage(data)
	if err != nil {
		return Logo{}, fmt.Errorf("%w: %w", ErrUnusable, err)
	}
	flat := flatten(productimages.ResizeToWidth(img, fittingWidth(img.Bounds())))
	var out bytes.Buffer
	if err := webp.Encode(&out, flat, webp.Options{Quality: webpQuality}); err != nil {
		return Logo{}, fmt.Errorf("encode logo: %w", err)
	}
	return Logo{data: out.Bytes(), width: flat.Rect.Dx(), height: flat.Rect.Dy()}, nil
}

// fittingWidth is the width at which an image fits a maxSide square.
func fittingWidth(b image.Rectangle) int {
	if b.Dy() <= b.Dx() {
		return maxSide
	}
	return max(1, maxSide*b.Dx()/b.Dy())
}

func flatten(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Rect, image.NewUniform(backdrop(src)), image.Point{}, draw.Src)
	draw.Draw(dst, dst.Rect, src, b.Min, draw.Over)
	return dst
}

// backdrop picks the color behind transparent artwork, weighing each pixel
// by its opacity.
func backdrop(src image.Image) color.Color {
	var luma, alpha uint64
	b := src.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			// RGBA is already multiplied by alpha.
			r, g, bl, a := src.At(x, y).RGBA()
			luma += (299*uint64(r) + 587*uint64(g) + 114*uint64(bl)) / 1000
			alpha += uint64(a)
		}
	}
	if alpha > 0 && luma*255/alpha >= lightLuma {
		return color.RGBA{R: 0x17, G: 0x17, B: 0x17, A: 0xff}
	}
	return color.White
}

// Save makes logo the workspace's logo. The file is written before the row
// points at it, and the previous one goes away once the change commits.
func Save(ctx context.Context, workspaceID int64, logo Logo) error {
	disk := storage.Use("public")
	path := fmt.Sprintf("logos/%d/%s.webp", workspaceID, str.Random(40))
	if err := disk.Put(ctx, path, logo.data); err != nil {
		return fmt.Errorf("store logo: %w", err)
	}
	err := replace(ctx, workspaceID, db.Values{
		"logo_path": path, "logo_width": logo.width, "logo_height": logo.height,
	})
	if err != nil {
		_ = disk.Delete(context.WithoutCancel(ctx), path)
	}
	return err
}

// Remove leaves the workspace without a logo.
func Remove(ctx context.Context, workspaceID int64) error {
	return replace(ctx, workspaceID, db.Values{"logo_path": nil, "logo_width": nil, "logo_height": nil})
}

func replace(ctx context.Context, workspaceID int64, values db.Values) error {
	return db.Transaction(ctx, func(tx context.Context) error {
		workspace, err := model.Find[models.Workspace](tx, workspaceID)
		if err != nil {
			return err
		}
		previous := workspace.LogoPath
		if err := model.Update(tx, &workspace, values); err != nil {
			return err
		}
		if previous == nil {
			return nil
		}
		return db.AfterCommit(tx, func(ctx context.Context) error {
			_ = storage.Use("public").Delete(ctx, *previous)
			return nil
		})
	})
}

// For resolves the workspace's logo, nil when it has none.
func For(ctx context.Context, workspace models.Workspace) (*View, error) {
	if workspace.LogoPath == nil || workspace.LogoWidth == nil || workspace.LogoHeight == nil {
		return nil, nil
	}
	url, err := storage.Use("public").URL(ctx, *workspace.LogoPath)
	if err != nil {
		return nil, err
	}
	return &View{URL: url, Width: *workspace.LogoWidth, Height: *workspace.LogoHeight}, nil
}
