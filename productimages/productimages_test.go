package productimages_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path"
	"strings"
	"testing"

	"github.com/gen2brain/webp"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"
	"go.laravel.com/storage"

	"app/database/factories"
	"app/models"
	"app/productimages"
	"app/tests"
)

// fakeUpload's Open preloads an OS pipe before returning it, so data
// must fit in the pipe buffer.
type fakeUpload struct {
	name string
	data []byte
}

func (f fakeUpload) Open() (*os.File, error) {
	data := f.data
	if data == nil {
		data = []byte("fake-jpeg")
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(data); err != nil {
		r.Close()
		w.Close()
		return nil, err
	}
	if err := w.Close(); err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

func (f fakeUpload) Extension() string {
	return strings.TrimPrefix(path.Ext(f.name), ".")
}

type imageSetup struct {
	client    *laraveltest.Client
	queued    *queuetest.Fake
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
		client: client, queued: queuetest.New(client), workspace: workspace,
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
	if got := productimages.ThumbPath(image); got != "products/3/7-w800.webp" {
		t.Fatalf("ThumbPath = %q, want products/3/7-w800.webp", got)
	}
	// A path without a directory keeps the historical "./{id}-..." shape.
	bare := models.ProductImage{ID: 7, StoragePath: "abc.jpg"}
	if got := productimages.ThumbPath(bare); got != "./7-w800.webp" {
		t.Fatalf("ThumbPath(bare) = %q, want ./7-w800.webp", got)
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
		first.SortOrder != 5 ||
		!strings.HasPrefix(first.StoragePath, fmt.Sprintf("products/%d/", s.product.ID)) ||
		!strings.HasSuffix(first.StoragePath, ".jpg") {
		t.Fatalf("attached = %+v, want sort_order 5 (one past the existing 4) under products/%d/*.jpg", first, s.product.ID)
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

func TestReplaceCoverPutsTheNewPhotoFirstAndKeepsTheRest(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	s.put(t, "products/cover.jpg", "products/other.jpg")
	var rows []models.ProductImage
	for _, path := range []string{"products/cover.jpg", "products/other.jpg"} {
		row := models.ProductImage{WorkspaceID: s.workspace.ID, ProductID: s.product.ID, StoragePath: path}
		if err := model.Create(ctx, &row); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}

	replaced, err := s.svc.ReplaceCover(ctx, s.product, fakeUpload{name: "new.jpg"})
	if err != nil {
		t.Fatal(err)
	}
	images, err := s.svc.Images(ctx, s.product.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 2 || images[0].ID != replaced.ID || images[1].ID != rows[1].ID {
		t.Fatalf("display order = %+v, want the new photo, then the untouched one", images)
	}
	s.missing(t, "products/cover.jpg")

	// The second removal is a retry of the same save.
	for range 2 {
		if err := s.svc.RemoveFrom(ctx, s.product, replaced.ID); err != nil {
			t.Fatal(err)
		}
	}
	s.missing(t, replaced.StoragePath)
	images, err = s.svc.Images(ctx, s.product.ID)
	if err != nil || len(images) != 1 || images[0].ID != rows[1].ID {
		t.Fatalf("photos after removing the cover = %+v, err %v, want the untouched one", images, err)
	}
}

func TestAttachFailureLeavesNoFileRowOrDispatch(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	dir := fmt.Sprintf("products/%d", s.product.ID)
	before := map[string]bool{}
	for p, err := range storage.Use("public").Files(ctx, dir) {
		if err != nil {
			t.Fatal(err)
		}
		before[p] = true
	}
	foreign := s.client.Create(factories.Workspace)
	svc := productimages.New(foreign.ID)
	_, err := svc.Attach(ctx, s.product, fakeUpload{name: "orphan.jpg"})
	if err == nil {
		t.Fatal("Attach succeeded for a foreign workspace, want an error")
	}
	for p, err := range storage.Use("public").Files(ctx, dir) {
		if err != nil {
			t.Fatal(err)
		}
		if !before[p] {
			t.Fatalf("file %s left behind by failed Attach", p)
		}
	}
	if images, err := s.svc.Images(ctx, s.product.ID); err != nil || len(images) != 0 {
		t.Fatalf("images = %+v, err %v, want none", images, err)
	}
	s.queued.AssertNothingPushed()
}

func TestAttachInRolledBackTransactionLeavesNoFileAndDispatchesNothing(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	rolledBack := errors.New("roll back")
	var attached models.ProductImage
	err := db.Transaction(ctx, func(tx context.Context) error {
		var err error
		attached, err = s.svc.Attach(tx, s.product, fakeUpload{name: "one.jpg"})
		if err != nil {
			return err
		}
		return rolledBack
	})
	if !errors.Is(err, rolledBack) {
		t.Fatalf("transaction err = %v, want the rollback sentinel", err)
	}
	if attached.ID == 0 || attached.StoragePath == "" {
		t.Fatalf("Attach returned %+v inside the tx, want a recorded row with a path", attached)
	}
	s.missing(t, attached.StoragePath)
	if images, err := s.svc.Images(ctx, s.product.ID); err != nil || len(images) != 0 {
		t.Fatalf("images = %+v, err %v, want none after rollback", images, err)
	}
	s.queued.AssertNothingPushed()
}

func TestAttachCommitDispatchesOptimizeJobExactlyOnce(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	image, err := s.svc.Attach(ctx, s.product, fakeUpload{name: "one.jpg"})
	if err != nil {
		t.Fatal(err)
	}
	if exists, err := storage.Use("public").Exists(ctx, image.StoragePath); err != nil || !exists {
		t.Fatalf("stored file exists = %v, err %v, want written at commit", exists, err)
	}
	pushed := s.queued.Pushed[productimages.OptimizeProductImage]()
	if len(pushed) != 1 {
		t.Fatalf("pushed %d optimize jobs, want exactly 1", len(pushed))
	}
	if pushed[0].Job.WorkspaceID != s.workspace.ID || pushed[0].Job.ProductImageID != image.ID {
		t.Fatalf("job = %+v, want workspace %d image %d", pushed[0].Job, s.workspace.ID, image.ID)
	}
}

func TestRemoveDeletesRowAndEveryFileAfterCommit(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	image := models.ProductImage{
		WorkspaceID: s.workspace.ID, ProductID: s.product.ID, StoragePath: "products/orig.jpg",
	}
	if err := model.Create(ctx, &image); err != nil {
		t.Fatal(err)
	}
	thumb := productimages.ThumbPath(image)
	if _, err := model.Query[models.ProductImage]().WhereEq("id", image.ID).Update(ctx, db.Values{"thumb_path": thumb}); err != nil {
		t.Fatal(err)
	}
	image.ThumbPath = &thumb
	files := []string{
		image.StoragePath, thumb,
		strings.Replace(thumb, "-w800", "-w160", 1), strings.Replace(thumb, "-w800", "-w400", 1),
		strings.Replace(thumb, "-w800", "-thumb", 1),
	}
	s.put(t, files...)

	err := db.Transaction(ctx, func(tx context.Context) error {
		return s.svc.Remove(tx, image)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.Find[models.ProductImage](ctx, image.ID); !db.IsNotFound(err) {
		t.Fatalf("row after Remove err = %v, want not found", err)
	}
	s.missing(t, files...)
}

func TestRemoveInRolledBackTransactionKeepsRowAndFiles(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	image := models.ProductImage{
		WorkspaceID: s.workspace.ID, ProductID: s.product.ID, StoragePath: "products/orig.jpg",
	}
	if err := model.Create(ctx, &image); err != nil {
		t.Fatal(err)
	}
	paths := []string{image.StoragePath, productimages.ThumbPath(image)}
	s.put(t, paths...)

	rolledBack := errors.New("roll back")
	err := db.Transaction(ctx, func(tx context.Context) error {
		if err := s.svc.Remove(tx, image); err != nil {
			return err
		}
		return rolledBack
	})
	if !errors.Is(err, rolledBack) {
		t.Fatalf("transaction err = %v, want the rollback sentinel", err)
	}
	if _, err := model.Find[models.ProductImage](ctx, image.ID); err != nil {
		t.Fatalf("row after rolled-back Remove err = %v, want still present", err)
	}
	for _, p := range paths {
		exists, err := storage.Use("public").Exists(ctx, p)
		if err != nil || !exists {
			t.Fatalf("file %s exists = %v, err %v, want kept after rollback", p, exists, err)
		}
	}
}

func TestRemoveSkipsForeignWorkspaceRows(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	image := models.ProductImage{
		WorkspaceID: s.workspace.ID, ProductID: s.product.ID, StoragePath: "products/orig.jpg",
	}
	if err := model.Create(ctx, &image); err != nil {
		t.Fatal(err)
	}
	paths := []string{image.StoragePath, productimages.ThumbPath(image)}
	s.put(t, paths...)

	foreign := s.client.Create(factories.Workspace)
	if err := productimages.New(foreign.ID).Remove(ctx, image); err != nil {
		t.Fatal(err)
	}
	if _, err := model.Find[models.ProductImage](ctx, image.ID); err != nil {
		t.Fatalf("row after foreign Remove err = %v, want still present", err)
	}
	for _, p := range paths {
		exists, err := storage.Use("public").Exists(ctx, p)
		if err != nil || !exists {
			t.Fatalf("file %s exists = %v, err %v, want untouched", p, exists, err)
		}
	}
}

func TestRemoveProductDeletesRowsAndFilesAfterCommit(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	for _, name := range []string{"a.jpg", "b.jpg"} {
		row := models.ProductImage{
			WorkspaceID: s.workspace.ID, ProductID: s.product.ID, StoragePath: "products/" + name,
		}
		if err := model.Create(ctx, &row); err != nil {
			t.Fatal(err)
		}
	}
	images, err := s.svc.Images(ctx, s.product.ID)
	if err != nil || len(images) != 2 {
		t.Fatalf("images = %+v, err %v, want 2", images, err)
	}
	var paths []string
	for _, image := range images {
		paths = append(paths, image.StoragePath, productimages.ThumbPath(image))
	}
	s.put(t, paths...)

	err = db.Transaction(ctx, func(tx context.Context) error {
		return s.svc.RemoveProduct(tx, s.product)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.Find[models.Product](ctx, s.product.ID); !db.IsNotFound(err) {
		t.Fatalf("product after RemoveProduct err = %v, want not found", err)
	}
	for _, image := range images {
		if _, err := model.Find[models.ProductImage](ctx, image.ID); !db.IsNotFound(err) {
			t.Fatalf("image %d after RemoveProduct err = %v, want not found", image.ID, err)
		}
	}
	s.missing(t, paths...)
}

func TestRemoveProductRejectsForeignWorkspace(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	otherWorkspace := s.client.Create(factories.Workspace)
	otherSvc := productimages.New(otherWorkspace.ID)

	if err := otherSvc.RemoveProduct(ctx, s.product); err == nil {
		t.Fatal("RemoveProduct across workspaces succeeded, want error")
	}
	if _, err := model.Find[models.Product](ctx, s.product.ID); err != nil {
		t.Fatalf("product should remain untouched, got err = %v", err)
	}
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

func TestOptimizeStoresEveryWidth(t *testing.T) {
	s := newImageSetup(t)
	ctx := s.client.Context()
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewYCbCr(image.Rect(0, 0, 1600, 1200), image.YCbCrSubsampleRatio420), nil); err != nil {
		t.Fatal(err)
	}
	row := s.client.Create(factories.ProductImage.Recycle(s.workspace).For("product", s.product))
	if err := storage.Use("public").Put(ctx, row.StoragePath, photo.Bytes()); err != nil {
		t.Fatal(err)
	}
	s.client.Attempt(productimages.OptimizeProductImage{
		WorkspaceID: s.workspace.ID, ProductImageID: row.ID,
	}).AssertSucceeded()

	got, err := model.Find[models.ProductImage](ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ThumbPath == nil || *got.ThumbPath != productimages.ThumbPath(row) {
		t.Fatalf("thumb_path = %v, want %s", got.ThumbPath, productimages.ThumbPath(row))
	}
	for _, width := range []int{160, 400, 800} {
		file := strings.Replace(*got.ThumbPath, "-w800", fmt.Sprintf("-w%d", width), 1)
		data, err := storage.Use("public").Get(ctx, file)
		if err != nil {
			t.Fatal(err)
		}
		size, err := webp.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if size.Width != width || size.Height != width*3/4 {
			t.Errorf("%s is %dx%d, want %dx%d", file, size.Width, size.Height, width, width*3/4)
		}
	}
}

func TestResizeCommandQueuesOnlyPhotosWithASingleThumbnail(t *testing.T) {
	s := newImageSetup(t)
	withThumb := func(thumb *string) models.ProductImage {
		return s.client.Create(factories.ProductImage.Recycle(s.workspace).For("product", s.product),
			func(i *models.ProductImage) { i.ThumbPath = thumb })
	}
	single, resized := "products/1-thumb.webp", "products/2-w800.webp"
	old := withThumb(&single)
	withThumb(&resized)
	withThumb(nil)

	s.client.Command("photos:resize").AssertSuccessful()

	pushed := s.queued.Pushed[productimages.OptimizeProductImage]()
	if len(pushed) != 1 || pushed[0].Job.ProductImageID != old.ID || pushed[0].Job.WorkspaceID != s.workspace.ID {
		t.Fatalf("pushed = %+v, want only photo %d", pushed, old.ID)
	}
}
