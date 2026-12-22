package catalogwrite

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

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
