package catalogwrite

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// SaveCategory stores a category from the editor, normalizing the
// submitted slug through Slug like every other slug in the system. A
// zero-ID category is created; any other is updated in place. The write
// relies on the (workspace_id, slug) unique constraint instead of a
// pre-check: neither path can trip the (workspace_id, id) unique (create
// supplies no ID, update writes only name and slug), so a unique
// violation from the write is a slug conflict. Keeping its own slug
// cannot conflict with itself.
func (w Writer) SaveCategory(ctx context.Context, category models.Category, name, slug string) (models.Category, error) {
	slug = Slug(slug)
	if category.ID == 0 {
		category.WorkspaceID = w.workspaceID
		category.Name, category.Slug = name, slug
		if err := model.Create(ctx, &category); err != nil {
			if db.IsUniqueViolation(err) {
				return models.Category{}, ErrSlugInUse
			}
			return models.Category{}, err
		}
		return category, nil
	}
	if err := model.Update(ctx, &category, db.Values{"name": name, "slug": slug}); err != nil {
		if db.IsUniqueViolation(err) {
			return models.Category{}, ErrSlugInUse
		}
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

// CategoryOrder is how buyers and members read a workspace's categories: in
// the order of the last spreadsheet that named them, then the rest by name. A
// category no spreadsheet placed has sort_order 0.
const CategoryOrder = "case when sort_order = 0 then 1 else 0 end, sort_order, name, id"

type categoryOrderChange struct {
	id        int64
	sortOrder int64
}

// OrderCategories puts the named categories in the given order, the one the
// wholesaler keeps in their spreadsheet. Categories the names leave out stay
// where they are, so importing a sheet for part of the catalog only reorders
// that part.
func (w Writer) OrderCategories(ctx context.Context, names []string) error {
	stored, err := scoped[models.Category](w.workspaceID).OrderByRaw(CategoryOrder).Get(ctx)
	if err != nil {
		return err
	}
	bySlug := make(map[string]models.Category, len(stored))
	for _, category := range stored {
		bySlug[category.Slug] = category
	}
	named := make([]models.Category, 0, len(stored))
	taken := make(map[int64]bool, len(stored))
	for _, name := range names {
		category, ok := bySlug[Slug(name)]
		if ok && !taken[category.ID] {
			taken[category.ID] = true
			named = append(named, category)
		}
	}
	if len(named) == 0 {
		return nil
	}
	var changes []categoryOrderChange
	for i, next := 0, 0; i < len(stored); i++ {
		category := stored[i]
		if taken[category.ID] {
			category = named[next]
			next++
		}
		want := int64(i + 1)
		if category.SortOrder == want {
			continue
		}
		changes = append(changes, categoryOrderChange{id: category.ID, sortOrder: want})
	}
	if len(changes) == 0 {
		return nil
	}
	// Ascending category-ID order keeps concurrent workspace writers from
	// locking category rows in opposite orders.
	slices.SortFunc(changes, func(a, b categoryOrderChange) int {
		return cmp.Compare(a.id, b.id)
	})
	now := time.Now().UTC()
	const chunk = 200
	for part := range slices.Chunk(changes, chunk) {
		var b strings.Builder
		b.WriteString("CASE id")
		args := make([]any, 0, len(part)*2)
		ids := make([]int64, 0, len(part))
		for _, change := range part {
			b.WriteString(" WHEN ? THEN ?")
			args = append(args, change.id, change.sortOrder)
			ids = append(ids, change.id)
		}
		b.WriteString(" ELSE sort_order END")
		if _, err := db.Table("categories").
			WhereEq("workspace_id", w.workspaceID).
			WhereIn("id", ids).
			Update(ctx, db.Values{
				"sort_order": db.Raw(b.String(), args...),
				"updated_at": now,
			}); err != nil {
			return err
		}
	}
	return nil
}
