package feature_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func seedCatalogProducts(b *testing.B, client *laraveltest.Client, productCount int) string {
	b.Helper()
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws), func(pl *models.PriceList) {
		pl.Name = "Mayorista"
		pl.ShowPrices = true
	})

	const numCategories = 10
	categories := make([]models.Category, numCategories)
	for i := range numCategories {
		categories[i] = client.Create(factories.Category.Recycle(ws), func(c *models.Category) {
			c.Name = fmt.Sprintf("Categoría %02d", i+1)
			c.Slug = fmt.Sprintf("categoria-%02d", i+1)
			c.SortOrder = int64(i)
		})
	}

	now := time.Now().UTC()
	const chunkSize = 200
	for start := 0; start < productCount; start += chunkSize {
		end := min(start+chunkSize, productCount)
		n := end - start

		var prodSQL strings.Builder
		prodSQL.WriteString("insert into products (workspace_id, category_id, sku, name, description, stock_status, active, sort_order, created_at, updated_at) values ")
		prodArgs := make([]any, 0, n*10)
		for i := start; i < end; i++ {
			if i > start {
				prodSQL.WriteByte(',')
			}
			prodSQL.WriteString("(?,?,?,?,?,?,?,?,?,?)")
			catID := categories[i%numCategories].ID
			prodArgs = append(prodArgs,
				ws.ID, catID,
				fmt.Sprintf("SKU-%05d", i+1),
				fmt.Sprintf("Producto Mayorista %05d", i+1),
				fmt.Sprintf("Descripción detallada del producto %05d para venta por bulto.", i+1),
				string(models.InStock), true, int64(i), now, now,
			)
		}
		if _, err := db.Exec(ctx, prodSQL.String(), prodArgs...); err != nil {
			b.Fatal(err)
		}
	}

	products, err := model.Query[models.Product]().WhereEq("workspace_id", ws.ID).OrderBy("id").Get(ctx)
	if err != nil {
		b.Fatal(err)
	}

	for start := 0; start < len(products); start += chunkSize {
		end := min(start+chunkSize, len(products))

		var imgSQL strings.Builder
		imgSQL.WriteString("insert into product_images (workspace_id, product_id, storage_path, thumb_path, sort_order, created_at, updated_at) values ")
		imgArgs := make([]any, 0, (end-start)*7)

		var tierSQL strings.Builder
		tierSQL.WriteString("insert into packaging_tiers (workspace_id, product_id, label, units_per_pack, min_packs, sort_order, created_at, updated_at) values ")
		tierArgs := make([]any, 0, (end-start)*2*8)

		for i := start; i < end; i++ {
			p := products[i]
			if i > start {
				imgSQL.WriteByte(',')
				tierSQL.WriteByte(',')
			}
			imgSQL.WriteString("(?,?,?,?,?,?,?)")
			imgArgs = append(imgArgs,
				ws.ID, p.ID,
				fmt.Sprintf("products/%d/orig.jpg", p.ID),
				fmt.Sprintf("products/%d/thumb.webp", p.ID),
				int64(0), now, now,
			)
			tierSQL.WriteString("(?,?,?,?,?,?,?,?),(?,?,?,?,?,?,?,?)")
			tierArgs = append(tierArgs,
				ws.ID, p.ID, "Unidad", int64(1), int64(1), int64(0), now, now,
				ws.ID, p.ID, "Caja x12", int64(12), int64(2), int64(1), now, now,
			)
		}
		if _, err := db.Exec(ctx, imgSQL.String(), imgArgs...); err != nil {
			b.Fatal(err)
		}
		if _, err := db.Exec(ctx, tierSQL.String(), tierArgs...); err != nil {
			b.Fatal(err)
		}
	}

	tiers, err := model.Query[models.PackagingTier]().WhereEq("workspace_id", ws.ID).OrderBy("id").Get(ctx)
	if err != nil {
		b.Fatal(err)
	}
	for start := 0; start < len(tiers); start += chunkSize {
		end := min(start+chunkSize, len(tiers))
		var priceSQL strings.Builder
		priceSQL.WriteString("insert into price_list_items (workspace_id, price_list_id, packaging_tier_id, unit_price_cents, created_at, updated_at) values ")
		priceArgs := make([]any, 0, (end-start)*6)
		for i := start; i < end; i++ {
			if i > start {
				priceSQL.WriteByte(',')
			}
			priceSQL.WriteString("(?,?,?,?,?,?)")
			cents := int64(1500 + (i%50)*100)
			priceArgs = append(priceArgs, ws.ID, list.ID, tiers[i].ID, cents, now, now)
		}
		if _, err := db.Exec(ctx, priceSQL.String(), priceArgs...); err != nil {
			b.Fatal(err)
		}
	}

	link := models.CatalogLink{
		WorkspaceID: ws.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
		Token: fmt.Sprintf("bench-token-%d", productCount),
		Title: "Catálogo Mayorista", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		b.Fatal(err)
	}

	return link.Token
}

func BenchmarkPublicCatalogShow(b *testing.B) {
	for _, count := range []int{500, 2000} {
		b.Run(fmt.Sprintf("%d_products", count), func(b *testing.B) {
			client := tests.New(b)
			token := seedCatalogProducts(b, client, count)
			guest := client.NewBrowser().WithHeader("Accept-Encoding", "gzip")

			// Warm up once to verify 200 OK and initialize session/cookies.
			guest.Get("/c/" + token).AssertOK()

			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				guest.Get("/c/" + token).AssertOK()
			}
		})
	}
}
