// Package productimages owns the whole product photo lifecycle: storing
// an upload and recording it on a product, generating its WebP thumbnail
// (see OptimizeProductImage), removing rows and files, and resolving the
// public URLs buyers and editors see. Everything is scoped to one
// workspace.
//
// Callers never handle the after-commit protocol themselves. Attach
// participates in the caller's transaction (its own writes run in a
// savepoint when one is already open): the photo row is recorded
// inside the transaction, and the uploaded bytes are read up front but
// written to disk and the optimize job dispatched only once the
// outermost transaction commits (db.AfterCommit). A rollback therefore
// leaves no file and dispatches nothing — the file is never written at
// all. If writing the file or dispatching the job fails after the
// commit, the callback compensates by deleting the row (and file), and
// the framework reports the failure as an *db.AfterCommitError; the
// transaction itself still returns success because the data committed.
//
// Remove and RemoveProduct are the mirror image: rows are deleted
// inside the caller's transaction, and the files are purged from an
// AfterCommit callback, so a rollback keeps both the rows and their
// files. File deletion is best-effort, as a missing file must not fail
// an otherwise committed removal.
package productimages

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/storage"
	"go.laravel.com/str"
	"go.laravel.com/web"

	"app/models"
)

// Upload is the part of web.Upload that Attach needs: a readable temp
// file and its detected extension. *web.Upload satisfies it; tests
// substitute a fake backed by an OS pipe.
type Upload interface {
	Open() (*os.File, error)
	Extension() string
}

// compile-time check that the framework upload fits the seam.
var _ Upload = (*web.Upload)(nil)

// maxUploadBytes bounds how much of an upload Attach buffers in memory
// while waiting for the commit. Handlers validate a tighter 10MB cap;
// this is the module-level guard.
const maxUploadBytes = 32 << 20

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
	return path.Dir(image.StoragePath) + "/" + strconv.FormatInt(image.ID, 10) + "-thumb.webp"
}

// Attach records one uploaded photo on a product, after its current
// photos (one past the highest existing sort order), and returns the
// row. The upload bytes are buffered now but reach the public disk —
// and OptimizeProductImage is dispatched — only once the surrounding
// transaction commits, so a rolled-back transaction leaves neither a
// file nor a queued job behind. See the package doc for what happens
// when the post-commit work itself fails.
func (s Service) Attach(ctx context.Context, product models.Product, upload Upload) (models.ProductImage, error) {
	data, err := readUpload(upload)
	if err != nil {
		return models.ProductImage{}, err
	}
	name := str.Random(40)
	if extension := upload.Extension(); extension != "" {
		name += "." + extension
	}
	storagePath := fmt.Sprintf("products/%d/%s", product.ID, name)
	disk := storage.Use("public")
	workspaceID := s.workspaceID
	return db.TransactionValue(ctx, func(tx context.Context) (models.ProductImage, error) {
		last, err := s.scoped().WhereEq("product_id", product.ID).
			OrderByDesc("sort_order").OrderByDesc("id").First(tx)
		sortOrder := int64(0)
		switch {
		case err == nil:
			sortOrder = last.SortOrder + 1
		case db.IsNotFound(err):
		default:
			return models.ProductImage{}, err
		}
		image := models.ProductImage{
			WorkspaceID: s.workspaceID, ProductID: product.ID,
			StoragePath: storagePath, SortOrder: sortOrder,
		}
		if err := model.Create(tx, &image); err != nil {
			return models.ProductImage{}, err
		}
		imageID := image.ID
		compensate := func(ctx context.Context) {
			_, _ = s.scoped().WhereEq("id", imageID).Delete(ctx)
		}
		err = db.AfterCommit(tx, func(ctx context.Context) error {
			if err := disk.Put(ctx, storagePath, data); err != nil {
				compensate(ctx)
				return fmt.Errorf("store product image %d: %w", imageID, err)
			}
			if _, err := queue.Dispatch(ctx, OptimizeProductImage{
				WorkspaceID: workspaceID, ProductImageID: imageID,
			}); err != nil {
				compensate(ctx)
				_ = disk.Delete(ctx, storagePath)
				return fmt.Errorf("dispatch optimize product image %d: %w", imageID, err)
			}
			return nil
		})
		if err != nil {
			return models.ProductImage{}, err
		}
		return image, nil
	})
}

func readUpload(upload Upload) ([]byte, error) {
	file, err := upload.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxUploadBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxUploadBytes {
		return nil, fmt.Errorf("product image upload exceeds %d bytes", maxUploadBytes)
	}
	return data, nil
}

// Images lists one product's photo rows in display order.
func (s Service) Images(ctx context.Context, productID int64) ([]models.ProductImage, error) {
	return s.scoped().WhereEq("product_id", productID).
		OrderBy("sort_order").OrderBy("id").Get(ctx)
}

// Remove deletes one photo row inside the caller's transaction and
// purges its files once that transaction commits. A rollback discards
// the purge, leaving the row and its files in place.
func (s Service) Remove(ctx context.Context, image models.ProductImage) error {
	if _, err := s.scoped().WhereEq("id", image.ID).Delete(ctx); err != nil {
		return err
	}
	return db.AfterCommit(ctx, func(ctx context.Context) error {
		s.deleteFiles(ctx, []models.ProductImage{image})
		return nil
	})
}

// RemoveProduct deletes a product inside the caller's transaction and
// purges its photos' files once that transaction commits. The photo
// rows themselves cascade away with the product, so they are
// snapshotted here, inside the transaction, as the input to the
// post-commit purge.
func (s Service) RemoveProduct(ctx context.Context, product models.Product) error {
	images, err := s.Images(ctx, product.ID)
	if err != nil {
		return err
	}
	if err := model.Delete(ctx, &product); err != nil {
		return err
	}
	return db.AfterCommit(ctx, func(ctx context.Context) error {
		s.deleteFiles(ctx, images)
		return nil
	})
}

// deleteFiles best-effort removes every stored file of the given
// photos: the original, the recorded thumbnail, and the WebP variant
// the optimize job derives from the original's directory (including a
// thumbnail it wrote before recording thumb_path). Rows from another
// workspace are skipped.
func (s Service) deleteFiles(ctx context.Context, images []models.ProductImage) {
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
