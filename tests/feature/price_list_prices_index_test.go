package feature_test

import (
	"fmt"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/pricelists"
	"app/tests"
)

func TestPriceListPricesIndexQueriesTiersAndPricesTogether(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	client = client.ActingAs(adminMember.User)

	list := client.Create(factories.PriceList.Recycle(workspace))
	svc := pricelists.New(workspace.ID)
	for i := range 5 {
		p := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
			p.SKU = fmt.Sprintf("SKU-IDX-%02d", i)
		})
		u := client.Create(factories.PackagingTier.Recycle(workspace).Recycle(p).State(factories.Units("Unidad", 1, 1)))
		client.Create(factories.PackagingTier.Recycle(workspace).Recycle(p).State(factories.Units("Caja x12", 12, 1)))
		price := int64(1000 + i*100)
		if err := svc.SetPrice(client.Context(), list.ID, u.ID, &price); err != nil {
			t.Fatal(err)
		}
	}

	pricesURL := fmt.Sprintf("/admin/%d/price-lists/%d/prices", workspace.ID, list.ID)

	startCapture()
	client.Get(pricesURL).AssertOK()
	queries := stopCapture()

	tierSelects := countTableSelects(queries, "packaging_tiers")
	itemSelects := countTableSelects(queries, "price_list_items")
	t.Logf("GET %s: %d total queries (packaging_tiers=%d, price_list_items=%d)",
		pricesURL, len(queries), tierSelects, itemSelects)

	if tierSelects != 1 {
		t.Errorf("packaging_tiers selects = %d, want 1\nqueries:\n%s", tierSelects, strings.Join(queries, "\n"))
	}
	if itemSelects != 0 {
		t.Errorf("standalone price_list_items selects = %d, want 0 (expected LEFT JOIN)\nqueries:\n%s", itemSelects, strings.Join(queries, "\n"))
	}
}

func BenchmarkPriceListPricesIndex(b *testing.B) {
	client := tests.New(b)
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	client = client.ActingAs(adminMember.User)

	list := client.Create(factories.PriceList.Recycle(workspace))
	svc := pricelists.New(workspace.ID)
	for i := range 25 {
		p := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
			p.SKU = fmt.Sprintf("SKU-BIDX-%03d", i)
		})
		u := client.Create(factories.PackagingTier.Recycle(workspace).Recycle(p).State(factories.Units("Unidad", 1, 1)))
		client.Create(factories.PackagingTier.Recycle(workspace).Recycle(p).State(factories.Units("Caja x12", 12, 1)))
		price := int64(1000 + i*100)
		if err := svc.SetPrice(client.Context(), list.ID, u.ID, &price); err != nil {
			b.Fatal(err)
		}
	}

	pricesURL := fmt.Sprintf("/admin/%d/price-lists/%d/prices", workspace.ID, list.ID)
	client.Get(pricesURL).AssertOK()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		client.Get(pricesURL).AssertOK()
	}
}
