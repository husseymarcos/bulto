package commands

import (
	"context"

	"go.laravel.com/console"

	"app/productimages"
)

// ResizePhotos gives photos uploaded before there were several thumbnail
// widths the smaller ones.
type ResizePhotos struct{}

func (*ResizePhotos) Name() string { return "photos:resize" }
func (*ResizePhotos) Description() string {
	return "Queue the smaller thumbnails of photos that only have one"
}

func (*ResizePhotos) Run(ctx context.Context, c *console.Console) error {
	queued, err := productimages.ResizeOld(ctx)
	if err != nil {
		return err
	}
	c.Linef("Queued %d photos.", queued)

	return nil
}
