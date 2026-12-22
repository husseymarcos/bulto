package companylogo_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/gen2brain/webp"
	"go.laravel.com/model"
	"go.laravel.com/storage"

	"app/companylogo"
	"app/database/factories"
	"app/models"
	"app/tests"
)

type upload string

func (u upload) Open() (*os.File, error) { return os.Open(string(u)) }

func uploadOf(t *testing.T, data []byte) upload {
	t.Helper()
	path := filepath.Join(t.TempDir(), "logo")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return upload(path)
}

// artwork is a centered block of ink on a transparent canvas.
func artwork(t *testing.T, w, h int, ink color.Color) upload {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := h / 4; y < h*3/4; y++ {
		for x := w / 4; x < w*3/4; x++ {
			img.Set(x, y, ink)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return uploadOf(t, buf.Bytes())
}

func TestSavedLogoFitsAndStaysLegible(t *testing.T) {
	cases := []struct {
		name       string
		upload     upload
		w, h       int64
		darkCorner bool
	}{
		{"wide dark ink", artwork(t, 1600, 400, color.Black), 512, 128, false},
		{"tall dark ink", artwork(t, 300, 1200, color.Black), 128, 512, false},
		{"light ink", artwork(t, 200, 100, color.White), 200, 100, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := tests.New(t)
			ctx := client.Context()
			workspace := client.Create(factories.Workspace)
			logo, err := companylogo.Prepare(tc.upload)
			if err != nil {
				t.Fatal(err)
			}
			if err := companylogo.Save(ctx, workspace.ID, logo); err != nil {
				t.Fatal(err)
			}
			workspace, err = model.Find[models.Workspace](ctx, workspace.ID)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = storage.Use("public").Delete(ctx, *workspace.LogoPath) })
			view, err := companylogo.For(ctx, workspace)
			if err != nil || view == nil {
				t.Fatalf("view = %v, err = %v", view, err)
			}
			if view.Width != tc.w || view.Height != tc.h {
				t.Fatalf("size = %dx%d, want %dx%d", view.Width, view.Height, tc.w, tc.h)
			}
			data, err := storage.Use("public").Get(ctx, *workspace.LogoPath)
			if err != nil {
				t.Fatal(err)
			}
			img, err := webp.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			r, _, _, a := img.At(0, 0).RGBA()
			if a != 0xffff || (r < 0x8000) != tc.darkCorner {
				t.Fatalf("corner red = %x alpha = %x, want dark = %v", r, a, tc.darkCorner)
			}
		})
	}
}

func TestPrepareRefusesWhatCannotBeALogo(t *testing.T) {
	huge := []byte("GIF89a\xff\xff\xff\xff\x00\x00\x00;")
	for name, data := range map[string][]byte{"not an image": []byte("hola"), "too many pixels": huge} {
		if _, err := companylogo.Prepare(uploadOf(t, data)); !errors.Is(err, companylogo.ErrUnusable) {
			t.Errorf("%s: err = %v, want ErrUnusable", name, err)
		}
	}
}
