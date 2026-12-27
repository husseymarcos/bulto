// Package productimages owns the whole product photo lifecycle: storing
// an upload and recording it on a product, generating its WebP thumbnails
// (see OptimizeProductImage), removing rows and files, and resolving the
// public URLs buyers and editors see. Everything is scoped to one
// workspace.
//
// Attach participates in the caller's transaction (its own writes run in a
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
// files. File deletion is best-effort.
package productimages

import (
	"context"
	"fmt"
	"io"
	"os"
	"path"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/storage"
	"go.laravel.com/str"
	"go.laravel.com/web"

	"app/models"
)

// Upload is the part of web.Upload that Attach needs: a readable temp
// file and its detected extension. *web.Upload satisfies it.
type Upload interface {
	Open() (*os.File, error)
	Extension() string
}

var _ Upload = (*web.Upload)(nil)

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

// ThumbPath is where the optimize job stores the largest WebP thumbnail
// of image, next to its original. A thumb_path ending this way has its
// smaller siblings too.
func ThumbPath(image models.ProductImage) string {
	return thumbPath(image, thumbWidth)
}

func thumbPath(image models.ProductImage, width int) string {
	return fmt.Sprintf("%s/%d-w%d.webp", path.Dir(image.StoragePath), image.ID, width)
}

// thumbPaths is every thumbnail image may have, including the single
// "-thumb.webp" that photos got before there were several widths.
func thumbPaths(image models.ProductImage) []string {
	paths := []string{
		ThumbPath(image),
		fmt.Sprintf("%s/%d%s", path.Dir(image.StoragePath), image.ID, singleThumbSuffix),
	}
	for _, width := range smallWidths {
		paths = append(paths, thumbPath(image, width))
	}
	return paths
}

const singleThumbSuffix = "-thumb.webp"

// ResizeOld queues the optimize job for every photo, in any workspace, that
// still has only the single thumbnail, and returns how many. A photo stops
// matching once its job runs, so calling it again is safe.
func ResizeOld(ctx context.Context) (int, error) {
	rows, err := model.Query[models.ProductImage]().
		WhereLike("thumb_path", "%"+singleThumbSuffix, false).OrderBy("id").Get(ctx)
	if err != nil {
		return 0, err
	}
	for queued, row := range rows {
		if _, err := queue.Dispatch(ctx, OptimizeProductImage{
			WorkspaceID: row.WorkspaceID, ProductImageID: row.ID,
		}); err != nil {
			return queued, fmt.Errorf("dispatch optimize product image %d: %w", row.ID, err)
		}
	}
	return len(rows), nil
}

// Attach records one uploaded photo on a product, after its current
// photos (one past the highest existing sort order), and returns the
// row. The upload bytes are buffered now but reach the public disk —
// and OptimizeProductImage is dispatched — only once the surrounding
// transaction commits, so a rolled-back transaction leaves neither a
// file nor a queued job behind. See the package doc for what happens
// when the post-commit work itself fails.
func (s Service) Attach(ctx context.Context, product models.Product, upload Upload) (models.ProductImage, error) {
	return s.attach(ctx, product, upload, nil)
}

// attach stores one uploaded photo, at sortOrder when given or one past
// the product's highest existing sort order when nil. The upload bytes
// are buffered now but reach the public disk — and OptimizeProductImage
// is dispatched — only once the surrounding transaction commits.
func (s Service) attach(ctx context.Context, product models.Product, upload Upload, sortOrder *int64) (models.ProductImage, error) {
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
		order := int64(0)
		if sortOrder != nil {
			order = *sortOrder
		} else {
			last, err := s.scoped().WhereEq("product_id", product.ID).
				OrderByDesc("sort_order").OrderByDesc("id").First(tx)
			switch {
			case err == nil:
				order = last.SortOrder + 1
			case db.IsNotFound(err):
			default:
				return models.ProductImage{}, err
			}
		}
		image := models.ProductImage{
			WorkspaceID: s.workspaceID, ProductID: product.ID,
			StoragePath: storagePath, SortOrder: order,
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

// ReplaceCover puts an uploaded photo where the product's first one was,
// so it becomes the photo buyers see. A product without photos just
// gets it attached. Like Attach and Remove, files move only on commit.
// The old cover goes last: if storing the new one fails, that callback stops
// the ones after it and the product keeps the photo it had.
func (s Service) ReplaceCover(ctx context.Context, product models.Product, upload Upload) (models.ProductImage, error) {
	return db.TransactionValue(ctx, func(tx context.Context) (models.ProductImage, error) {
		cover, err := s.cover(tx, product.ID)
		if err != nil && !db.IsNotFound(err) {
			return models.ProductImage{}, err
		}
		replacing := err == nil
		// Insert where the cover was: one below its sort order. Another
		// photo may share that order, and ties go to the lowest ID, but the
		// new row has the highest ID either way, so no follow-up update is
		// needed. Without a cover there are no photos yet, so order 0 —
		// the value Attach's last-row lookup would have derived.
		order := int64(0)
		if replacing {
			order = cover.SortOrder - 1
		}
		image, err := s.attach(tx, product, upload, &order)
		if err != nil || !replacing {
			return image, err
		}
		return image, db.AfterCommit(tx, func(ctx context.Context) error { return s.Remove(ctx, cover) })
	})
}

// RemoveFrom deletes one photo of a product. A photo that is already gone
// is fine: it names the photo so a repeated save never takes the next one.
func (s Service) RemoveFrom(ctx context.Context, product models.Product, imageID int64) error {
	// One DELETE ... RETURNING: the deleted row comes back for the
	// after-commit file purge, and no match is the already-gone case.
	image, err := db.Table("product_images").
		WhereEq("workspace_id", s.workspaceID).
		WhereEq("product_id", product.ID).
		WhereEq("id", imageID).
		DeleteReturning[models.ProductImage](ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return db.AfterCommit(ctx, func(ctx context.Context) error {
		s.deleteFiles(ctx, []models.ProductImage{image})
		return nil
	})
}

func (s Service) cover(ctx context.Context, productID int64) (models.ProductImage, error) {
	return s.scoped().WhereEq("product_id", productID).
		OrderBy("sort_order").OrderBy("id").First(ctx)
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
// purges its photos' files once that transaction commits.
func (s Service) RemoveProduct(ctx context.Context, product models.Product) error {
	if product.WorkspaceID != s.workspaceID {
		return fmt.Errorf("product %d does not belong to workspace %d", product.ID, s.workspaceID)
	}
	images, err := s.Images(ctx, product.ID)
	if err != nil {
		return err
	}
	if _, err := model.Query[models.Product]().
		WhereEq("workspace_id", s.workspaceID).
		WhereEq("id", product.ID).
		Delete(ctx); err != nil {
		return err
	}
	return db.AfterCommit(ctx, func(ctx context.Context) error {
		s.deleteFiles(ctx, images)
		return nil
	})
}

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
		for _, p := range thumbPaths(image) {
			remove(p)
		}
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
	return s.ViewsFromRows(ctx, rows)
}

// ViewsFromRows is Views for photo rows the caller already loaded, in
// display order: the product editor reads its photos in the same
// statement as the product, its tiers, and the categories.
func (s Service) ViewsFromRows(ctx context.Context, rows []models.ProductImage) ([]View, error) {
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
