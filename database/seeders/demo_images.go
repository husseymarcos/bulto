package seeders

import (
	"context"
	"embed"
	"os"

	"app/models"
	"app/productimages"
)

// demoImages holds one studio render per demo product, named by SKU.
// They are rendered offline with Baku (headless Blender).
//
//go:embed demoimages/*.jpg
var demoImages embed.FS

// embeddedImage adapts an embedded demo photo to productimages.Upload,
// which reads uploads from a temp file.
type embeddedImage struct {
	name string
}

func (e embeddedImage) Extension() string { return "jpg" }

func (e embeddedImage) Open() (*os.File, error) {
	data, err := demoImages.ReadFile("demoimages/" + e.name)
	if err != nil {
		return nil, err
	}
	file, err := os.CreateTemp("", "bulto-demo-*.jpg")
	if err != nil {
		return nil, err
	}
	// The open handle keeps the data readable; the name is not needed.
	_ = os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return nil, err
	}
	if _, err := file.Seek(0, 0); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

// attachDemoImage gives a demo product its studio render, when one exists.
func attachDemoImage(ctx context.Context, product models.Product) error {
	name := product.SKU + ".jpg"
	if _, err := demoImages.Open("demoimages/" + name); err != nil {
		return nil
	}
	_, err := productimages.New(product.WorkspaceID).Attach(ctx, product, embeddedImage{name: name})
	return err
}
