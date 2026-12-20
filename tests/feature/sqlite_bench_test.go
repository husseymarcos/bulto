package feature_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/buyervisit"
	"app/catalogwrite"
	"app/database/factories"
	"app/intent"
	"app/models"
	"app/tests"
)

func BenchmarkSQLiteAnalyticsRollups(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	rep1 := client.Create(factories.WorkspaceMember.Recycle(ws))
	rep2 := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws))

	products := make([]models.Product, 40)
	for i := range products {
		products[i] = client.Create(factories.Product.Recycle(ws), func(p *models.Product) {
			p.SKU = fmt.Sprintf("AN-%03d", i)
			p.Name = fmt.Sprintf("Producto Analytics %d", i)
		})
	}

	links := make([]models.CatalogLink, 5)
	linkIDs := make([]int64, len(links))
	for i := range links {
		rep := rep1
		if i%2 == 1 {
			rep = rep2
		}
		links[i] = client.Create(factories.CatalogLink.
			For("created_by_member", rep).For("price_list", list), func(l *models.CatalogLink) {
			l.Token = fmt.Sprintf("an-link-%d", i)
			l.Title = fmt.Sprintf("Enlace %d", i)
		})
		linkIDs[i] = links[i].ID
	}

	now := time.Now().UTC()
	if err := db.Transaction(ctx, func(tx context.Context) error {
		for i := range 1200 {
			link := links[i%len(links)]
			evType := models.EventProductView
			var prodID *int64
			if i%5 == 0 {
				evType = models.EventLinkOpen
			} else {
				id := products[i%len(products)].ID
				prodID = &id
			}
			ev := models.CatalogEvent{
				WorkspaceID:   ws.ID,
				CatalogLinkID: link.ID,
				ProductID:     prodID,
				EventType:     evType,
				SessionHash:   fmt.Sprintf("sess-%d", i%150),
				OccurredAt:    now.Add(-time.Duration(i%720) * time.Hour),
			}
			ev.Metadata.V = map[string]string{}
			if err := model.Create(tx, &ev); err != nil {
				return err
			}
		}
		statuses := []models.QuoteStatus{models.QuoteNew, models.QuoteContacted, models.QuoteClosed}
		for i := range 250 {
			link := links[i%len(links)]
			prod := products[i%len(products)]
			at := now.Add(-time.Duration(i%720) * time.Hour)
			q := models.QuoteRequest{
				WorkspaceID:   ws.ID,
				CatalogLinkID: link.ID,
				RepMemberID:   link.CreatedByMemberID,
				BuyerName:     fmt.Sprintf("Comprador %d", i),
				BuyerPhone:    "+54 11 5555-0000",
				Status:        statuses[i%len(statuses)],
				Currency:      models.ARS,
				TotalCents:    int64((i%10 + 1) * 15000),
				CreatedAt:     at,
				UpdatedAt:     at,
			}
			q.Items.V = []models.QuoteItem{{ProductID: prod.ID, SKU: prod.SKU, Name: prod.Name, Packs: 2, UnitsPerPack: 12, UnitPriceCents: 1500}}
			if err := model.Create(tx, &q); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}

	rng, err := intent.ParseRange("", "", now)
	if err != nil {
		b.Fatal(err)
	}
	metrics := intent.NewMetrics(ws.ID, linkIDs, func() *model.Builder[models.QuoteRequest] {
		return model.Query[models.QuoteRequest]().WhereEq("workspace_id", ws.ID)
	})

	b.ResetTimer()
	for b.Loop() {
		if _, err := metrics.Analytics(ctx, rng, links, true); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSQLiteBuyerCatalogLoad(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws), func(pl *models.PriceList) {
		pl.ShowPrices = true
	})

	categories := make([]models.Category, 10)
	for i := range categories {
		categories[i] = client.Create(factories.Category.Recycle(ws), func(c *models.Category) {
			c.Name = fmt.Sprintf("Categoría %d", i)
			c.Slug = fmt.Sprintf("categoria-%d", i)
			c.SortOrder = int64(i)
		})
	}

	if err := db.Transaction(ctx, func(tx context.Context) error {
		for i := range 250 {
			catID := categories[i%len(categories)].ID
			prod := models.Product{
				WorkspaceID: ws.ID,
				CategoryID:  &catID,
				SKU:         fmt.Sprintf("CAT-%04d", i),
				Name:        fmt.Sprintf("Producto Catálogo %d", i),
				StockStatus: models.InStock,
				Active:      true,
			}
			if err := model.Create(tx, &prod); err != nil {
				return err
			}
			for tIdx, units := range []int64{1, 12} {
				tier := models.PackagingTier{
					WorkspaceID:  ws.ID,
					ProductID:    prod.ID,
					Label:        fmt.Sprintf("Pack x%d", units),
					UnitsPerPack: units,
					MinPacks:     1,
					SortOrder:    int64(tIdx),
				}
				if err := model.Create(tx, &tier); err != nil {
					return err
				}
				item := models.PriceListItem{
					WorkspaceID:     ws.ID,
					PriceListID:     list.ID,
					PackagingTierID: tier.ID,
					UnitPriceCents:  int64(1000 - tIdx*150 + i),
				}
				if err := model.Create(tx, &item); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}

	link := models.CatalogLink{
		WorkspaceID:       ws.ID,
		CreatedByMemberID: rep.ID,
		PriceListID:       list.ID,
		Token:             "bench-catalog-link",
		Title:             "Catálogo Mayorista",
		Scope:             models.ScopeFull,
		Active:            true,
	}
	if err := model.Create(ctx, &link); err != nil {
		b.Fatal(err)
	}

	visit := buyervisit.New(link, ws, list, intent.Buyer{SessionHash: "bench-buyer", Unlocked: true})

	b.ResetTimer()
	for b.Loop() {
		page, err := visit.Page(ctx)
		if err != nil {
			b.Fatal(err)
		}
		if len(page.Products) != 250 {
			b.Fatalf("products = %d, want 250", len(page.Products))
		}
	}
}

func BenchmarkSQLiteBulkImport(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	list := client.Create(factories.PriceList.Recycle(ws))
	writer := catalogwrite.New(ws.ID)

	const numRows = 200
	categories := make([]string, 10)
	for i := range categories {
		categories[i] = fmt.Sprintf("Rubro %d", i)
	}

	b.ResetTimer()
	for iter := 0; b.Loop(); iter++ {
		skus := make([]string, numRows)
		rows := make([]catalogwrite.Row, numRows)
		for i := range numRows {
			sku := fmt.Sprintf("IMP-%04d", i)
			skus[i] = sku
			cat := categories[i%len(categories)]
			price := int64(500 + iter*10 + i)
			rows[i] = catalogwrite.Row{
				Category: &cat,
				Patch: catalogwrite.ProductPatch{
					SKU:  sku,
					Name: fmt.Sprintf("Producto Importado %d v%d", i, iter),
				},
				Tier: catalogwrite.TierInput{
					Label:        "Caja x12",
					UnitsPerPack: 12,
					MinPacks:     1,
				},
				PriceCents: &price,
			}
		}
		if err := db.Transaction(ctx, func(tx context.Context) error {
			batch, err := writer.NewBatch(tx, list.ID, categories, skus)
			if err != nil {
				return err
			}
			applied, rowErrs, err := batch.ApplyRows(tx, rows)
			if err != nil {
				return err
			}
			if applied != numRows || len(rowErrs) != 0 {
				return fmt.Errorf("applied=%d errs=%d", applied, len(rowErrs))
			}
			return nil
		}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSQLiteQuoteListing(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(ws).State(factories.Admin))
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws))
	link := client.Create(factories.CatalogLink.
		For("created_by_member", rep).For("price_list", list))

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	statuses := []models.QuoteStatus{models.QuoteNew, models.QuoteContacted, models.QuoteClosed}
	if err := db.Transaction(ctx, func(tx context.Context) error {
		for i := range 300 {
			at := base.Add(time.Duration(i) * time.Minute)
			q := models.QuoteRequest{
				WorkspaceID:   ws.ID,
				CatalogLinkID: link.ID,
				RepMemberID:   rep.ID,
				BuyerName:     fmt.Sprintf("Cliente %d", i),
				BuyerPhone:    "+54 11 5555-0000",
				Status:        statuses[i%len(statuses)],
				Currency:      models.ARS,
				TotalCents:    int64(10000 + i*100),
				CreatedAt:     at,
				UpdatedAt:     at,
			}
			q.Items.V = []models.QuoteItem{{ProductID: 1, SKU: "SKU-1", Name: "Producto 1", Packs: 1, UnitsPerPack: 12, UnitPriceCents: 1000}}
			if err := model.Create(tx, &q); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		b.Fatal(err)
	}

	authed := client.ActingAs(admin.User).WithHeader("X-Inertia", "true")
	url := fmt.Sprintf("/admin/%d/quotes", ws.ID)

	b.ResetTimer()
	for b.Loop() {
		authed.Get(url).AssertOK()
	}
}
