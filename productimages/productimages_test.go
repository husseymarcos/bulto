package productimages_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/storage"

	"app/database/factories"
	"app/models"
	"app/productimages"
	"app/tests"
)

// fakeUpload stands in for web.Upload: it writes real bytes to the
// test disk under directory, like Upload.Store does.
type fakeUpload struct{ name string }

func (f fakeUpload) Store(ctx context.Context, disk *storage.Disk, directory string) (string, error) {
	p := directory + "/" + f.name
	if err := disk.Put(ctx, p, []byte("fake-jpeg")); err != nil {
		return "", err
	}
	return p, nil
}

type imageSetup struct {
	client    *laraveltest.Client
	workspace models.Workspace
	svc       productimages.Service
	product   models.Product
}

func newImageSetup(t *testing.T) imageSetup {
	t.Helper()
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	product := client.Create(factories.Product.Recycle(workspace))
	return imageSetup{
		client: client, workspace: workspace,
		svc: productimages.New(workspace.ID), product: product,
	}
}

func (s imageSetup) put(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if err := storage.Use("public").Put(s.client.Context(), p, []byte("bytes")); err != nil {
			t.Fatal(err)
		}
	}
}

func (s imageSetup) missing(t *testing.T, paths ...string) {
	t.Helper()
	for _, p := range paths {
		exists, err := storage.Use("public").Exists(s.client.Context(), p)
		if err != nil {
			t.Fatal(err)
		}
		if exists {
			t.Errorf("file %s still exists, want deleted", p)
		}
	}
}

func TestVariantPathsLiveNextToOriginal(t *testing.T) {
	image := models.ProductImage{ID: 7, StoragePath: "products/3/abc.jpg"}
	if got := productimages.ThumbPath(image); got != "products/3/7-thumb.webp" {
		t.Fatalf("ThumbPath = %q, want products/3/7-thumb.webp", got)
	}
	if got := productimages.SmallPath(image); got != "products/3/7-small.webp" {
		t.Fatalf("SmallPath = %q, want products/3/7-small.webp", got)
	}
	// A path without a directory keeps the historical "./{id}-..." shape.
	bare := models.ProductImage{ID: 7, StoragePath: "abc.jpg"}
	if got := productimages.ThumbPath(bare); got != "./7-thumb.webp" {
		t.Fatalf("ThumbPath(bare) = %q, want ./7-thumb.webp", got)
	}
}

func TestAttachRecordsAfterExistingPhotos(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	existing := models.ProductImage{
		WorkspaceID: s.workspace.ID, ProductID: s.product.ID, StoragePath: "products/old.jpg", SortOrder: 4,
	}
	if err := model.Create(ctx, &existing); err != nil {
		t.Fatal(err)
	}

	var first models.ProductImage
	err := db.Transaction(ctx, func(tx context.Context) error {
		var err error
		first, err = s.svc.Attach(tx, s.product, fakeUpload{name: "one.jpg"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.WorkspaceID != s.workspace.ID || first.ProductID != s.product.ID ||
		first.SortOrder != 5 || first.StoragePath != fmt.Sprintf("products/%d/one.jpg", s.product.ID) {
		t.Fatalf("attached = %+v, want sort_order 5 (one past the existing 4)", first)
	}
	if exists, err := storage.Use("public").Exists(ctx, first.StoragePath); err != nil || !exists {
		t.Fatalf("stored file exists = %v, err %v", exists, err)
	}

	second, err := s.svc.Attach(ctx, s.product, fakeUpload{name: "two.jpg"})
	if err != nil {
		t.Fatal(err)
	}
	if second.SortOrder != 6 {
		t.Fatalf("second SortOrder = %d, want 6 (after existing + first)", second.SortOrder)
	}
	images, err := s.svc.Images(ctx, s.product.ID)
	if err != nil || len(images) != 3 {
		t.Fatalf("images = %+v, err %v, want 3 rows", images, err)
	}
	// Display order keeps the pre-existing photo first.
	if images[0].ID != existing.ID || images[1].ID != first.ID || images[2].ID != second.ID {
		t.Fatalf("display order = %+v, want existing, first, second", images)
	}
}

func TestAttachRemovesStoredFileWhenRecordingFails(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	// A service scoped to another workspace cannot record a row for
	// this product: the composite (workspace_id, product_id) foreign
	// key rejects it, and the stored file must not be left behind.
	foreign := s.client.Create(factories.Workspace)
	svc := productimages.New(foreign.ID)
	_, err := svc.Attach(ctx, s.product, fakeUpload{name: "orphan.jpg"})
	if err == nil {
		t.Fatal("Attach succeeded for a foreign workspace, want an error")
	}
	s.missing(t, fmt.Sprintf("products/%d/orphan.jpg", s.product.ID))
}

func TestDeleteRemovesRowAndEveryVariantFile(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	legacyThumb := "products/legacy/custom.webp"
	image := models.ProductImage{
		WorkspaceID: s.workspace.ID, ProductID: s.product.ID,
		StoragePath: "products/orig.jpg", ThumbPath: &legacyThumb,
	}
	if err := model.Create(ctx, &image); err != nil {
		t.Fatal(err)
	}
	// The optimize job writes both derived variants; DeleteFiles must
	// remove them plus the original and the recorded thumbnail,
	// including the small variant the old Destroy leaked.
	s.put(t, image.StoragePath, legacyThumb, productimages.ThumbPath(image), productimages.SmallPath(image))

	err := db.Transaction(ctx, func(tx context.Context) error {
		return s.svc.Delete(tx, image)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.Find[models.ProductImage](ctx, image.ID); !db.IsNotFound(err) {
		t.Fatalf("row after Delete err = %v, want not found", err)
	}
	s.svc.DeleteFiles(ctx, []models.ProductImage{image})
	s.missing(t, image.StoragePath, legacyThumb, productimages.ThumbPath(image), productimages.SmallPath(image))
}

func TestDeleteFilesSkipsForeignWorkspaceRows(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	foreign := models.ProductImage{
		WorkspaceID: s.workspace.ID + 999, ProductID: s.product.ID, StoragePath: "products/foreign.jpg",
	}
	s.put(t, foreign.StoragePath, productimages.ThumbPath(foreign), productimages.SmallPath(foreign))
	s.svc.DeleteFiles(ctx, []models.ProductImage{foreign})
	for _, p := range []string{foreign.StoragePath, productimages.ThumbPath(foreign), productimages.SmallPath(foreign)} {
		exists, err := storage.Use("public").Exists(ctx, p)
		if err != nil || !exists {
			t.Fatalf("foreign file %s exists = %v, err %v, want untouched", p, exists, err)
		}
	}
}

func TestProductDeleteCleanupRemovesAllFiles(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	var images []models.ProductImage
	for _, name := range []string{"a.jpg", "b.jpg"} {
		row := models.ProductImage{
			WorkspaceID: s.workspace.ID, ProductID: s.product.ID, StoragePath: "products/" + name,
		}
		if err := model.Create(ctx, &row); err != nil {
			t.Fatal(err)
		}
		images = append(images, row)
	}
	var paths []string
	for _, image := range images {
		paths = append(paths, image.StoragePath, productimages.ThumbPath(image), productimages.SmallPath(image))
	}
	s.put(t, paths...)

	// The handler flow: snapshot inside the write transaction, delete
	// the product (rows cascade), purge files after commit.
	err := db.Transaction(ctx, func(tx context.Context) error {
		var err error
		images, err = s.svc.Images(tx, s.product.ID)
		if err != nil {
			return err
		}
		return model.Delete(tx, &s.product)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 2 {
		t.Fatalf("snapshot = %d images, want 2", len(images))
	}
	s.svc.DeleteFiles(ctx, images)
	s.missing(t, paths...)
}

func TestFirstThumbsPrefersThumbnailFallsBackAndOrders(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	other := s.client.Create(factories.Product.Recycle(s.workspace))
	thumb := "products/late.webp"
	rows := []models.ProductImage{
		{WorkspaceID: s.workspace.ID, ProductID: s.product.ID, StoragePath: "products/late.jpg", ThumbPath: &thumb, SortOrder: 2},
		{WorkspaceID: s.workspace.ID, ProductID: s.product.ID, StoragePath: "products/first.jpg", SortOrder: 1},
		{WorkspaceID: s.workspace.ID, ProductID: s.product.ID, StoragePath: "products/tie-loser.jpg", ThumbPath: &thumb, SortOrder: 1},
		{WorkspaceID: s.workspace.ID, ProductID: other.ID, StoragePath: "products/other.jpg", ThumbPath: &thumb, SortOrder: 0},
	}
	for i := range rows {
		if err := model.Create(ctx, &rows[i]); err != nil {
			t.Fatal(err)
		}
	}

	thumbs, err := s.svc.FirstThumbs(ctx, []int64{s.product.ID, other.ID, 999_999})
	if err != nil {
		t.Fatal(err)
	}
	if got := thumbs[s.product.ID]; got == nil || !strings.Contains(*got, "products/first.jpg") {
		t.Fatalf("first thumb = %v, want URL for products/first.jpg (lowest sort_order, id tiebreak, no thumb)", got)
	}
	if got := thumbs[other.ID]; got == nil || !strings.Contains(*got, "products/late.webp") {
		t.Fatalf("other thumb = %v, want URL preferring the thumbnail", got)
	}
	if _, present := thumbs[999_999]; present {
		t.Fatal("thumb for imageless product present, want absent")
	}
	empty, err := s.svc.FirstThumbs(ctx, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("FirstThumbs(nil) = %v, %v, want empty", empty, err)
	}
}

func TestViewsListInOrderWithThumbFallback(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	thumb := "products/b-thumb.webp"
	emptyThumb := ""
	rows := []models.ProductImage{
		{WorkspaceID: s.workspace.ID, ProductID: s.product.ID, StoragePath: "products/b.jpg", ThumbPath: &thumb, SortOrder: 1},
		{WorkspaceID: s.workspace.ID, ProductID: s.product.ID, StoragePath: "products/a.jpg", SortOrder: 0},
		{WorkspaceID: s.workspace.ID, ProductID: s.product.ID, StoragePath: "products/c.jpg", ThumbPath: &emptyThumb, SortOrder: 2},
	}
	for i := range rows {
		if err := model.Create(ctx, &rows[i]); err != nil {
			t.Fatal(err)
		}
	}

	views, err := s.svc.Views(ctx, s.product)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 3 {
		t.Fatalf("views = %+v, want 3", views)
	}
	if views[0].ID != rows[1].ID || !strings.Contains(views[0].URL, "products/a.jpg") ||
		!strings.Contains(views[0].ThumbURL, "products/a.jpg") {
		t.Fatalf("first view = %+v, want a.jpg with thumb falling back to original", views[0])
	}
	if views[1].ID != rows[0].ID || !strings.Contains(views[1].URL, "products/b.jpg") ||
		!strings.Contains(views[1].ThumbURL, "products/b-thumb.webp") {
		t.Fatalf("second view = %+v, want b.jpg with b-thumb.webp thumbnail", views[1])
	}
	// An empty recorded thumbnail falls back to the original too.
	if views[2].ID != rows[2].ID || !strings.Contains(views[2].ThumbURL, "products/c.jpg") {
		t.Fatalf("third view = %+v, want c.jpg thumb falling back past the empty thumb_path", views[2])
	}
}
