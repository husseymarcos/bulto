// Package productimages owns the product photo lifecycle: storing an
// upload and recording it on a product, the WebP variant paths the
// optimize job writes, removing rows and files, and resolving the
// public URLs buyers and editors see. Everything is scoped to one
// workspace.
//
// Like catalogwrite, a Service never opens a transaction itself:
// callers run its writes inside the transaction that already
// serializes workspace writes (admin handlers inside admin.Write).
// Steps that must wait for commit stay with the caller: DeleteFiles
// is the after-commit companion to Delete and to product deletion
// (snapshot rows inside the transaction, delete files once it has
// committed), and callers dispatch the optimize job after their
// transaction returns so a queue failure still reaches the user
// instead of being reported silently after commit.
//
// The variant path contract lives here because both sides need it:
// jobs.OptimizeProductImage writes ThumbPath and SmallPath, and
// DeleteFiles removes them. Decoding, resizing, and WebP encoding
// stay in the job (docs/ARCHITECTURE.md principle 4). Dispatching
// that job also stays with callers: productimages cannot import
// jobs while jobs imports productimages for the paths.
package productimages

import (
	"context"
	"fmt"
	"path"
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/web"

	"app/models"
)

// Upload is the part of web.Upload that Attach needs. *web.Upload
// satisfies it; tests substitute a fake that writes to the test disk.
type Upload interface {
	Store(ctx context.Context, disk *storage.Disk, directory string) (string, error)
}

// Service is the photo lifecycle for one workspace. The zero value is
// not usable; build one with New.
type Service struct {
	workspaceID int64
}

func New(workspaceID int64) Service {
	return Service{workspaceID: workspaceID}
}

func (s Service) scoped() *model.Builder[models.ProductImage] {
	return model.Query[models.ProductImage]().WhereEq("workspace_id", s.workspaceID)
}

// ThumbPath is where the optimize job stores the 800px WebP variant
// of image, next to its original.
func ThumbPath(image models.ProductImage) string {
	return variantPath(image, "-thumb.webp")
}

// SmallPath is where the optimize job stores the 320px WebP variant
// of image, next to its original.
func SmallPath(image models.ProductImage) string {
	return variantPath(image, "-small.webp")
}

func variantPath(image models.ProductImage, suffix string) string {
	return path.Dir(image.StoragePath) + "/" + strconv.FormatInt(image.ID, 10) + suffix
}

// Attach stores one uploaded photo under products/{productID},
// records it after the product's current photos (one past the
// highest existing sort order), and returns the row. The caller
// dispatches jobs.OptimizeProductImage for the returned row after
// its transaction commits, and removes the stored file with
// DeleteFiles if that transaction fails instead.
func (s Service) Attach(ctx context.Context, product models.Product, upload Upload) (models.ProductImage, error) {
	storagePath, err := upload.Store(ctx, storage.Use("public"), fmt.Sprintf("products/%d", product.ID))
	if err != nil {
		return models.ProductImage{}, err
	}
	disk := storage.Use("public")
	last, err := s.scoped().WhereEq("product_id", product.ID).
		OrderByDesc("sort_order").OrderByDesc("id").First(ctx)
	sortOrder := int64(0)
	switch {
	case err == nil:
		sortOrder = last.SortOrder + 1
	case db.IsNotFound(err):
	default:
		_ = disk.Delete(ctx, storagePath)
		return models.ProductImage{}, err
	}
	image := models.ProductImage{
		WorkspaceID: s.workspaceID, ProductID: product.ID,
		StoragePath: storagePath, SortOrder: sortOrder,
	}
	if err := model.Create(ctx, &image); err != nil {
		_ = disk.Delete(ctx, storagePath)
		return models.ProductImage{}, err
	}
	return image, nil
}

// Images lists one product's photo rows in display order.
func (s Service) Images(ctx context.Context, productID int64) ([]models.ProductImage, error) {
	return s.scoped().WhereEq("product_id", productID).
		OrderBy("sort_order").OrderBy("id").Get(ctx)
}

// Delete removes one photo row inside the caller's transaction.
// DeleteFiles removes its files once the transaction commits.
func (s Service) Delete(ctx context.Context, image models.ProductImage) error {
	_, err := s.scoped().WhereEq("id", image.ID).Delete(ctx)
	return err
}

// DeleteFiles best-effort removes every stored file of the given
// photos: the original, the recorded thumbnail, and both WebP
// variants the optimize job derives from the original's directory
// (including a thumbnail it wrote before recording thumb_path).
// Rows from another workspace are skipped. Call it after the
// transaction that deleted the rows committed; product deletion
// snapshots rows with Images inside its transaction and calls this
// afterwards, since the rows themselves cascade away with the
// product.
func (s Service) DeleteFiles(ctx context.Context, images []models.ProductImage) {
	disk := storage.Use("public")
	seen := make(map[string]bool)
	remove := func(p string) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		_ = disk.Delete(ctx, p)
	}
	for _, image := range images {
		if image.WorkspaceID != s.workspaceID {
			continue
		}
		remove(image.StoragePath)
		if image.ThumbPath != nil {
			remove(*image.ThumbPath)
		}
		remove(ThumbPath(image))
		remove(SmallPath(image))
	}
}

// FirstThumbs resolves the public URL of each product's first photo
// (lowest sort order, ties by lowest id), preferring its generated
// thumbnail and falling back to the original. Products without
// photos are absent from the result.
func (s Service) FirstThumbs(ctx context.Context, productIDs []int64) (map[int64]*string, error) {
	thumbs := make(map[int64]*string, len(productIDs))
	if len(productIDs) == 0 {
		return thumbs, nil
	}
	rows, err := s.scoped().WhereIn("product_id", productIDs).
		OrderBy("sort_order").OrderBy("id").Limit(1).LimitPer("product_id").Get(ctx)
	if err != nil {
		return nil, err
	}
	disk := storage.Use("public")
	for _, row := range rows {
		p := row.StoragePath
		if row.ThumbPath != nil && *row.ThumbPath != "" {
			p = *row.ThumbPath
		}
		url, err := disk.URL(ctx, p)
		if err != nil {
			return nil, err
		}
		thumbs[row.ProductID] = &url
	}
	return thumbs, nil
}

// View is the editor-ready shape of one product image.
type View struct {
	ID       int64  `json:"id"`
	URL      string `json:"url"`
	ThumbURL string `json:"thumb_url"`
}

// Views lists one product's photos in display order with public
// URLs, preferring each photo's thumbnail when it has one.
func (s Service) Views(ctx context.Context, product models.Product) ([]View, error) {
	rows, err := s.Images(ctx, product.ID)
	if err != nil {
		return nil, err
	}
	views := make([]View, 0, len(rows))
	disk := storage.Use("public")
	for _, row := range rows {
		url, err := disk.URL(ctx, row.StoragePath)
		if err != nil {
			return nil, err
		}
		view := View{ID: row.ID, URL: url, ThumbURL: url}
		if row.ThumbPath != nil && *row.ThumbPath != "" {
			thumbURL, err := disk.URL(ctx, *row.ThumbPath)
			if err != nil {
				return nil, err
			}
			view.ThumbURL = thumbURL
		}
		views = append(views, view)
	}
	return views, nil
}

// compile-time check that the framework upload fits the seam.
var _ Upload = (*web.Upload)(nil)
