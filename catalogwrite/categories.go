package catalogwrite

import (
	"context"
	"fmt"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// EnsureCategory returns the workspace category for a spreadsheet name,
// creating it on first sight. The slug comes from Slug, so "Lámpara LED"
// and a later "Lampara LED" land on the same category.
func (w Writer) EnsureCategory(ctx context.Context, name string) (models.Category, error) {
	trimmed := strings.TrimSpace(name)
	slug := Slug(trimmed)
	if slug == "" {
		return models.Category{}, fmt.Errorf("%w: %q", ErrCategoryName, name)
	}
	category, err := scoped[models.Category](w.workspaceID).WhereEq("slug", slug).First(ctx)
	if err == nil {
		return category, nil
	}
	if !db.IsNotFound(err) {
		return models.Category{}, err
	}
	category = models.Category{WorkspaceID: w.workspaceID, Name: trimmed, Slug: slug}
	if err := model.Create(ctx, &category); err != nil {
		return models.Category{}, err
	}
	return category, nil
}

// SaveCategory stores a category from the editor, normalizing the
// submitted slug through Slug like every other slug in the system. A
// zero-ID category is created; any other is updated in place.
func (w Writer) SaveCategory(ctx context.Context, category models.Category, name, slug string) (models.Category, error) {
	slug = Slug(slug)
	exists, err := scoped[models.Category](w.workspaceID).WhereEq("slug", slug).WhereNe("id", category.ID).Exists(ctx)
	if err != nil {
		return models.Category{}, err
	}
	if exists {
		return models.Category{}, ErrSlugInUse
	}
	if category.ID == 0 {
		category.WorkspaceID = w.workspaceID
		category.Name, category.Slug = name, slug
		if err := model.Create(ctx, &category); err != nil {
			return models.Category{}, err
		}
		return category, nil
	}
	if err := model.Update(ctx, &category, db.Values{"name": name, "slug": slug}); err != nil {
		return models.Category{}, err
	}
	category.Name, category.Slug = name, slug
	return category, nil
}

// DeleteCategory removes one of this workspace's categories, refusing
// while a product uses it (ErrCategoryInUse).
func (w Writer) DeleteCategory(ctx context.Context, category models.Category) error {
	if category.WorkspaceID != w.workspaceID {
		return ErrCategoryNotFound
	}
	inUse, err := scoped[models.Product](w.workspaceID).WhereEq("category_id", category.ID).Exists(ctx)
	if err != nil {
		return err
	}
	if inUse {
		return ErrCategoryInUse
	}
	return model.Delete(ctx, &category)
}
