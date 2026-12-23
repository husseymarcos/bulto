package feature_test

import (
	"fmt"
	"slices"
	"testing"

	"go.laravel.com/db"

	"app/database/factories"
	"app/models"
	"app/tests"
)

// Buyer pages are cached by workspaces.catalog_version, so inserting,
// updating or deleting any row a catalog is built from must move it, in
// that workspace only.
func TestCatalogVersionMovesWithEveryCatalogRow(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	workspace, other := client.Create(factories.Workspace), client.Create(factories.Workspace)
	member := client.Create(factories.WorkspaceMember.Recycle(workspace))
	version := func(id int64) int64 {
		t.Helper()
		var row struct{ CatalogVersion int64 }
		row, err := db.Table("workspaces").Select("catalog_version").WhereEq("id", id).
			First[struct{ CatalogVersion int64 }](ctx)
		if err != nil {
			t.Fatal(err)
		}
		return row.CatalogVersion
	}

	// Ordered so each insert has its parents; deleted in reverse.
	var category models.Category
	var product models.Product
	var tier models.PackagingTier
	var list models.PriceList
	var link models.CatalogLink
	catalog := []struct {
		table  string
		create func() int64
	}{
		{"categories", func() int64 {
			category = client.Create(factories.Category.Recycle(workspace))
			return category.ID
		}},
		{"products", func() int64 {
			product = client.Create(factories.Product.Recycle(workspace).Recycle(category))
			return product.ID
		}},
		{"product_images", func() int64 {
			return client.Create(factories.ProductImage.Recycle(workspace).For("product", product)).ID
		}},
		{"packaging_tiers", func() int64 {
			tier = client.Create(factories.PackagingTier.Recycle(workspace).For("product", product))
			return tier.ID
		}},
		{"price_lists", func() int64 {
			list = client.Create(factories.PriceList.Recycle(workspace))
			return list.ID
		}},
		{"price_list_items", func() int64 {
			return client.Create(factories.PriceListItem.Recycle(workspace).For("price_list", list).For("packaging_tier", tier)).ID
		}},
		{"catalog_links", func() int64 {
			link = client.Create(factories.CatalogLink.Recycle(workspace).Recycle(member).Recycle(list))
			return link.ID
		}},
		{"catalog_link_products", func() int64 {
			return client.Create(factories.CatalogLinkProduct.Recycle(workspace).For("catalog_link", link).For("product", product)).ID
		}},
	}

	last, untouched := version(workspace.ID), version(other.ID)
	moved := func(table, operation string) {
		t.Helper()
		now := version(workspace.ID)
		if now <= last {
			t.Errorf("%s on %s left catalog_version at %d", operation, table, now)
		}
		last = now
	}
	ids := make([]int64, len(catalog))
	for i, row := range catalog {
		ids[i] = row.create()
		moved(row.table, "insert")
		if _, err := db.Exec(ctx, fmt.Sprintf("UPDATE %s SET workspace_id = workspace_id WHERE id = ?", row.table), ids[i]); err != nil {
			t.Fatal(err)
		}
		moved(row.table, "update")
	}
	for i, row := range slices.Backward(catalog) {
		if _, err := db.Exec(ctx, fmt.Sprintf("DELETE FROM %s WHERE id = ?", row.table), ids[i]); err != nil {
			t.Fatal(err)
		}
		moved(row.table, "delete")
	}
	if now := version(other.ID); now != untouched {
		t.Errorf("another workspace moved from %d to %d", untouched, now)
	}

	// A new workspace table is either part of the catalog or named here.
	known := []string{
		"workspace_members", "quote_requests", "catalog_events", "catalog_imports", "import_reviews", "feedback_messages",
		"daily_event_counts", "daily_product_views", "daily_sessions", "daily_quote_rollups", "daily_product_quotes",
	}
	for _, row := range catalog {
		known = append(known, row.table)
	}
	type tableRow struct{ Name string }
	stored, err := db.Select[tableRow](ctx, `SELECT m.name FROM sqlite_master m
		JOIN pragma_table_info(m.name) c ON c.name = 'workspace_id' WHERE m.type = 'table'`)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) == 0 {
		t.Fatal("found no workspace tables")
	}
	for _, table := range stored {
		if !slices.Contains(known, table.Name) {
			t.Errorf("%s belongs to a workspace: give it catalog_version triggers and a case above, or list it as not buyer-visible", table.Name)
		}
	}
}
