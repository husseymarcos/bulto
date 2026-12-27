package pricelists_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/pricelists"
	"app/tests"
)

type queryRecorder struct {
	mu      sync.Mutex
	active  bool
	queries []db.ExecutedQuery
}

func (r *queryRecorder) Install(_ testing.TB, options *laravel.Options) {
	prev := options.QueryListener
	options.QueryListener = func(ctx context.Context, q db.ExecutedQuery) {
		if prev != nil {
			prev(ctx, q)
		}
		r.mu.Lock()
		if r.active {
			r.queries = append(r.queries, q)
		}
		r.mu.Unlock()
	}
}

func (r *queryRecorder) record(fn func()) []db.ExecutedQuery {
	r.mu.Lock()
	r.queries = nil
	r.active = true
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.active = false
		r.mu.Unlock()
	}()
	fn()
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.queries)
}

type listSetup struct {
	client    *laraveltest.Client
	workspace models.Workspace
	svc       pricelists.Service
}

func newListSetup(t *testing.T) listSetup {
	t.Helper()
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	return listSetup{
		client: client, workspace: workspace,
		svc: pricelists.New(workspace.ID),
	}
}

func (s listSetup) ctx() context.Context { return s.client.Context() }

func bulkInsert(tb testing.TB, ctx context.Context, table, columns, row string, count int, args func(i int) []any) {
	tb.Helper()
	const batchSize = 400
	for start := 1; start <= count; start += batchSize {
		end := min(start+batchSize-1, count)
		var sb strings.Builder
		fmt.Fprintf(&sb, "INSERT INTO %s (%s) VALUES ", table, columns)
		flat := make([]any, 0, (end-start+1)*8)
		for i := start; i <= end; i++ {
			if i > start {
				sb.WriteByte(',')
			}
			sb.WriteString(row)
			flat = append(flat, args(i)...)
		}
		if _, err := db.Exec(ctx, sb.String(), flat...); err != nil {
			tb.Fatalf("insert into %s: %v", table, err)
		}
	}
}

func (s listSetup) create(t *testing.T, in pricelists.Input) models.PriceList {
	t.Helper()
	list, err := s.svc.Create(s.ctx(), in)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func (s listSetup) storedDefault(t *testing.T) *models.PriceList {
	t.Helper()
	list, err := model.Query[models.PriceList]().
		WhereEq("workspace_id", s.workspace.ID).WhereEq("is_default", true).First(s.ctx())
	if err != nil {
		return nil
	}
	return &list
}

func (s listSetup) tier(t *testing.T, product models.Product, label string, units int64) models.PackagingTier {
	t.Helper()
	return s.client.Create(factories.PackagingTier.Recycle(s.workspace).
		For("product", product).State(factories.Units(label, units, 1)))
}

func (s listSetup) product(t *testing.T, sku string) models.Product {
	t.Helper()
	return s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.SKU = sku
	})
}

func TestCreateSwitchesTheDefault(t *testing.T) {
	s := newListSetup(t)
	first := s.create(t, pricelists.Input{Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	if got := s.storedDefault(t); got == nil || got.ID != first.ID {
		t.Fatalf("default = %+v, want the first list", got)
	}

	second := s.create(t, pricelists.Input{Name: "Minorista", Currency: models.USD, ShowPrices: false, IsDefault: true})
	if got := s.storedDefault(t); got == nil || got.ID != second.ID {
		t.Fatalf("default after second create = %+v, want the second list", got)
	}
	stored, err := model.Find[models.PriceList](s.ctx(), first.ID)
	if err != nil || stored.IsDefault {
		t.Fatalf("first list after switch = %+v, err %v, want not default", stored, err)
	}

	third := s.create(t, pricelists.Input{Name: "Zona sur", Currency: models.ARS, ShowPrices: true})
	if got := s.storedDefault(t); got == nil || got.ID != second.ID {
		t.Fatalf("default after plain create = %+v, want still the second list", got)
	}
	if third.IsDefault {
		t.Fatalf("plain create = %+v, want not default", third)
	}
}

func TestUpdateLocksCurrencyWhilePricedAndSwitchesDefault(t *testing.T) {
	s := newListSetup(t)
	list := s.create(t, pricelists.Input{Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	other := s.create(t, pricelists.Input{Name: "Minorista", Currency: models.ARS, ShowPrices: true})
	product := s.product(t, "SKU-UPD-1")
	tier := s.tier(t, product, "Unidad", 1)
	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, new(int64(500))); err != nil {
		t.Fatal(err)
	}

	locked := pricelists.Input{Name: "Mayorista", Currency: models.USD, ShowPrices: true, IsDefault: true}
	if _, err := s.svc.Update(s.ctx(), list, locked); !errors.Is(err, pricelists.ErrCurrencyLocked) {
		t.Fatalf("currency change err = %v, want ErrCurrencyLocked", err)
	}
	stored, err := model.Find[models.PriceList](s.ctx(), list.ID)
	if err != nil || stored.Currency != models.ARS {
		t.Fatalf("stored after locked update = %+v, err %v, want still ARS", stored, err)
	}

	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, nil); err != nil {
		t.Fatal(err)
	}
	updated, err := s.svc.Update(s.ctx(), list, locked)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Currency != models.USD || !updated.IsDefault {
		t.Fatalf("updated = %+v, want USD default", updated)
	}

	bit := pricelists.Input{Name: "Minorista", Currency: models.ARS, ShowPrices: false, IsDefault: true}
	if _, err := s.svc.Update(s.ctx(), other, bit); err != nil {
		t.Fatal(err)
	}
	if got := s.storedDefault(t); got == nil || got.ID != other.ID {
		t.Fatalf("default after update switch = %+v, want the other list", got)
	}
	stored, err = model.Find[models.PriceList](s.ctx(), list.ID)
	if err != nil || stored.IsDefault {
		t.Fatalf("previous default after switch = %+v, err %v, want not default", stored, err)
	}
	storedOther, err := model.Find[models.PriceList](s.ctx(), other.ID)
	if err != nil || storedOther.ShowPrices || !storedOther.IsDefault {
		t.Fatalf("switched list stored = %+v, err %v, want default with prices hidden", storedOther, err)
	}
}

func TestDeleteRefusesListInUseByLink(t *testing.T) {
	s := newListSetup(t)
	list := s.create(t, pricelists.Input{Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	member := s.client.Create(factories.WorkspaceMember.Recycle(s.workspace))
	link := models.CatalogLink{
		WorkspaceID: s.workspace.ID, CreatedByMemberID: member.ID, PriceListID: list.ID,
		Token: "delete-guard-token", Title: "Cliente", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(s.ctx(), &link); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.Delete(s.ctx(), list); !errors.Is(err, pricelists.ErrInUse) {
		t.Fatalf("delete in-use err = %v, want ErrInUse", err)
	}
	if _, err := model.Find[models.PriceList](s.ctx(), list.ID); err != nil {
		t.Fatalf("list after refused delete: %v", err)
	}

	if err := model.Delete(s.ctx(), &link); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.Delete(s.ctx(), list); err != nil {
		t.Fatalf("delete after unlink: %v", err)
	}
	if _, err := model.Find[models.PriceList](s.ctx(), list.ID); err == nil {
		t.Fatal("list still stored after delete")
	}

	foreign := s.client.Create(factories.PriceList)
	if err := s.svc.Delete(s.ctx(), foreign); !errors.Is(err, pricelists.ErrListNotFound) {
		t.Fatalf("foreign delete err = %v, want ErrListNotFound", err)
	}
	if _, err := model.Find[models.PriceList](s.ctx(), foreign.ID); err != nil {
		t.Fatalf("foreign list must survive: %v", err)
	}
}

func TestPricesProjectsOnlyRequestedTiersOfTheList(t *testing.T) {
	s := newListSetup(t)
	list := s.create(t, pricelists.Input{Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	otherList := s.create(t, pricelists.Input{Name: "Minorista", Currency: models.ARS, ShowPrices: true})
	product := s.product(t, "SKU-PRJ-1")
	unidad := s.tier(t, product, "Unidad", 1)
	caja := s.tier(t, product, "Caja x12", 12)
	bulto := s.tier(t, product, "Bulto x48", 48)
	for _, tc := range []struct {
		listID int64
		tierID int64
		cents  int64
	}{
		{list.ID, unidad.ID, 1000},
		{list.ID, caja.ID, 11000},
		{otherList.ID, unidad.ID, 1200},
		{otherList.ID, bulto.ID, 40000},
	} {
		if err := s.svc.SetPrice(s.ctx(), tc.listID, tc.tierID, new(tc.cents)); err != nil {
			t.Fatal(err)
		}
	}

	prices, err := s.svc.Prices(s.ctx(), list.ID, []int64{unidad.ID, caja.ID, bulto.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(prices) != 2 || prices[unidad.ID] != 1000 || prices[caja.ID] != 11000 {
		t.Fatalf("prices = %v, want only this list's two priced tiers", prices)
	}
	if _, ok := prices[bulto.ID]; ok {
		t.Fatalf("prices[bulto] present from the other list: %v", prices)
	}

	empty, err := s.svc.Prices(s.ctx(), list.ID, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty request = %v, err %v, want empty map", empty, err)
	}
	foreign, err := s.svc.Prices(s.ctx(), 999_999, []int64{unidad.ID})
	if err != nil || len(foreign) != 0 {
		t.Fatalf("foreign list = %v, err %v, want empty map", foreign, err)
	}
}

// TestPricesBulkResolutionBeyondScanThreshold covers the bulk path
// Prices takes for requests over a thousand tiers (scan the list and
// filter in Go instead of binding one parameter per tier): it must
// return exactly the requested tiers priced in the asked-for list.
func TestPricesBulkResolutionBeyondScanThreshold(t *testing.T) {
	s := newListSetup(t)
	list := s.create(t, pricelists.Input{Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	otherList := s.create(t, pricelists.Input{Name: "Minorista", Currency: models.ARS, ShowPrices: true})
	product := s.product(t, "SKU-BULK-1")

	const tierCount = 1100 // past the scan threshold in prices.go
	bulkInsert(t, s.ctx(), "packaging_tiers",
		"id, workspace_id, product_id, label, units_per_pack, min_packs, sort_order, created_at, updated_at",
		"(?,?,?,?,?,1,?,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)",
		tierCount,
		func(i int) []any {
			return []any{int64(i), s.workspace.ID, product.ID, fmt.Sprintf("Pack %d", i), int64(1), int64(i)}
		})
	bulkInsert(t, s.ctx(), "price_list_items",
		"id, workspace_id, price_list_id, packaging_tier_id, unit_price_cents, created_at, updated_at",
		"(?,?,?,?,?,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)",
		tierCount,
		func(i int) []any { return []any{int64(i), s.workspace.ID, list.ID, int64(i), int64(1000 + i)} })
	// The other list prices only the first ten tiers.
	if _, err := db.Exec(s.ctx(),
		"INSERT INTO price_list_items (id, workspace_id, price_list_id, packaging_tier_id, unit_price_cents, created_at, updated_at) "+
			"SELECT id + 100000, workspace_id, ?, packaging_tier_id, unit_price_cents + 5, created_at, updated_at "+
			"FROM price_list_items WHERE packaging_tier_id <= 10",
		otherList.ID); err != nil {
		t.Fatal(err)
	}

	tierIDs := make([]int64, 0, tierCount+1)
	for i := 1; i <= tierCount; i++ {
		if i != 2 { // priced in both lists but not requested
			tierIDs = append(tierIDs, int64(i))
		}
	}
	tierIDs = append(tierIDs, 999_999) // requested but unpriced anywhere

	prices, err := s.svc.Prices(s.ctx(), list.ID, tierIDs)
	if err != nil {
		t.Fatal(err)
	}
	if len(prices) != tierCount-1 {
		t.Fatalf("bulk prices = %d entries, want %d", len(prices), tierCount-1)
	}
	if prices[1] != 1001 || prices[int64(tierCount)] != 1000+tierCount {
		t.Fatalf("bulk prices endpoints = %d, %d, want 1001, %d",
			prices[1], prices[int64(tierCount)], 1000+tierCount)
	}
	if _, ok := prices[999_999]; ok {
		t.Fatalf("bulk prices contains the unpriced tier: %v", prices[999_999])
	}

	other, err := s.svc.Prices(s.ctx(), otherList.ID, tierIDs)
	if err != nil {
		t.Fatal(err)
	}
	if len(other) != 9 || other[10] != 1015 {
		t.Fatalf("other list bulk prices = %d entries (tier 10 = %d), want 9 entries at +5",
			len(other), other[10])
	}
}

func TestRegisterCountsDistinctPricedProductsAndLinks(t *testing.T) {
	s := newListSetup(t)
	empty, err := s.svc.Register(s.ctx())
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty register = %v, err %v", empty, err)
	}

	aList := s.create(t, pricelists.Input{Name: "AAA", Currency: models.ARS, ShowPrices: true})
	bList := s.create(t, pricelists.Input{Name: "BBB", Currency: models.USD, ShowPrices: false, IsDefault: true})
	p1 := s.product(t, "SKU-REG-1")
	p2 := s.product(t, "SKU-REG-2")
	t1 := s.tier(t, p1, "Unidad", 1)
	t2 := s.tier(t, p1, "Caja x12", 12)
	t3 := s.tier(t, p2, "Unidad", 1)
	for _, tc := range []struct{ listID, tierID int64 }{
		{aList.ID, t1.ID}, {aList.ID, t2.ID}, {bList.ID, t1.ID}, {bList.ID, t3.ID},
	} {
		if err := s.svc.SetPrice(s.ctx(), tc.listID, tc.tierID, new(int64(100))); err != nil {
			t.Fatal(err)
		}
	}
	member := s.client.Create(factories.WorkspaceMember.Recycle(s.workspace))
	for i, listID := range []int64{aList.ID, bList.ID, bList.ID} {
		link := models.CatalogLink{
			WorkspaceID: s.workspace.ID, CreatedByMemberID: member.ID, PriceListID: listID,
			Token: "register-link-token", Title: "Cliente", Scope: models.ScopeFull, Active: true,
		}
		link.Token += string(rune('a' + i))
		if err := model.Create(s.ctx(), &link); err != nil {
			t.Fatal(err)
		}
	}

	rows, err := s.svc.Register(s.ctx())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want 2", rows)
	}
	if rows[0].Name != "AAA" || rows[0].PricedProducts != 1 || rows[0].Links != 1 ||
		rows[1].Name != "BBB" || rows[1].PricedProducts != 2 || rows[1].Links != 2 || !rows[1].IsDefault {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestRegisterZeroCountsAndWorkspaceScoping(t *testing.T) {
	s := newListSetup(t)
	emptyList := s.create(t, pricelists.Input{Name: "Empty", Currency: models.ARS, ShowPrices: true})
	linkedOnly := s.create(t, pricelists.Input{Name: "LinkedOnly", Currency: models.USD, ShowPrices: false})
	pricedOnly := s.create(t, pricelists.Input{Name: "PricedOnly", Currency: models.ARS, ShowPrices: true, IsDefault: true})

	p1 := s.product(t, "SKU-SCOPE-1")
	t1 := s.tier(t, p1, "Unidad", 1)
	t2 := s.tier(t, p1, "Caja x12", 12)
	if err := s.svc.SetPrice(s.ctx(), pricedOnly.ID, t1.ID, new(int64(100))); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.SetPrice(s.ctx(), pricedOnly.ID, t2.ID, new(int64(1000))); err != nil {
		t.Fatal(err)
	}

	member := s.client.Create(factories.WorkspaceMember.Recycle(s.workspace))
	link := models.CatalogLink{
		WorkspaceID: s.workspace.ID, CreatedByMemberID: member.ID, PriceListID: linkedOnly.ID,
		Token: "scope-link-token", Title: "Cliente", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(s.ctx(), &link); err != nil {
		t.Fatal(err)
	}

	// Populate a second workspace so cross-workspace rows must not leak into s.svc.Register.
	otherWS := s.client.Create(factories.Workspace)
	otherSvc := pricelists.New(otherWS.ID)
	otherList, err := otherSvc.Create(s.ctx(), pricelists.Input{
		Name: "Foreign", Currency: models.ARS, ShowPrices: true, IsDefault: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	otherProduct := s.client.Create(factories.Product.Recycle(otherWS), func(p *models.Product) {
		p.SKU = "SKU-FOREIGN-1"
	})
	otherTier := s.client.Create(factories.PackagingTier.Recycle(otherWS).
		For("product", otherProduct).State(factories.Units("Unidad", 1, 1)))
	if err := otherSvc.SetPrice(s.ctx(), otherList.ID, otherTier.ID, new(int64(200))); err != nil {
		t.Fatal(err)
	}
	otherMember := s.client.Create(factories.WorkspaceMember.Recycle(otherWS))
	otherLink := models.CatalogLink{
		WorkspaceID: otherWS.ID, CreatedByMemberID: otherMember.ID, PriceListID: otherList.ID,
		Token: "foreign-link-token", Title: "Foreign", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(s.ctx(), &otherLink); err != nil {
		t.Fatal(err)
	}

	rows, err := s.svc.Register(s.ctx())
	if err != nil {
		t.Fatal(err)
	}
	want := []pricelists.Row{
		{ID: emptyList.ID, Name: "Empty", Currency: models.ARS, ShowPrices: true, IsDefault: false, PricedProducts: 0, Links: 0},
		{ID: linkedOnly.ID, Name: "LinkedOnly", Currency: models.USD, ShowPrices: false, IsDefault: false, PricedProducts: 0, Links: 1},
		{ID: pricedOnly.ID, Name: "PricedOnly", Currency: models.ARS, ShowPrices: true, IsDefault: true, PricedProducts: 1, Links: 0},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %+v, want %+v", rows, want)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Fatalf("rows[%d] = %+v, want %+v", i, rows[i], want[i])
		}
	}
}

func BenchmarkRegister(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	svc := pricelists.New(workspace.ID)
	member := client.Create(factories.WorkspaceMember.Recycle(workspace))

	const (
		numLists        = 8
		numProducts     = 5000
		tiersPerProduct = 2
		numLinks        = 500
	)

	lists := make([]models.PriceList, numLists)
	for i := range numLists {
		list, err := svc.Create(ctx, pricelists.Input{
			Name:       fmt.Sprintf("Lista %02d", i+1),
			Currency:   models.ARS,
			ShowPrices: true,
			IsDefault:  i == 0,
		})
		if err != nil {
			b.Fatal(err)
		}
		lists[i] = list
	}

	bulkInsert(b, ctx, "products",
		"id, workspace_id, sku, name, stock_status, active, sort_order, created_at, updated_at",
		"(?,?,?,?,'in_stock',1,?,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)",
		numProducts,
		func(i int) []any {
			return []any{int64(i), workspace.ID, fmt.Sprintf("SKU-%05d", i), fmt.Sprintf("Product %d", i), i}
		})

	totalTiers := numProducts * tiersPerProduct
	bulkInsert(b, ctx, "packaging_tiers",
		"id, workspace_id, product_id, label, units_per_pack, min_packs, sort_order, created_at, updated_at",
		"(?,?,?,?,?,1,?,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)",
		totalTiers,
		func(i int) []any {
			productID := int64((i-1)/tiersPerProduct + 1)
			tierIdx := (i - 1) % tiersPerProduct
			label := "Unidad"
			units := int64(1)
			if tierIdx == 1 {
				label = "Caja x12"
				units = 12
			}
			return []any{int64(i), workspace.ID, productID, label, units, tierIdx}
		})

	// Leave the last list with 0 priced products to exercise zero-count handling.
	for listIdx := range numLists - 1 {
		listID := lists[listIdx].ID
		if _, err := db.Exec(ctx,
			"INSERT INTO price_list_items (workspace_id, price_list_id, packaging_tier_id, unit_price_cents, created_at, updated_at) "+
				"SELECT workspace_id, ?, id, 1000, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP FROM packaging_tiers WHERE workspace_id = ?",
			listID, workspace.ID); err != nil {
			b.Fatalf("insert price_list_items for list %d: %v", listIdx, err)
		}
	}

	bulkInsert(b, ctx, "catalog_links",
		"workspace_id, created_by_member_id, price_list_id, token, title, scope, active, created_at, updated_at",
		"(?,?,?,?,?,'full',1,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)",
		numLinks,
		func(i int) []any {
			// Spread links across the first 7 lists; leave the last list at 0 links.
			listID := lists[(i-1)%(numLists-1)].ID
			return []any{workspace.ID, member.ID, listID, fmt.Sprintf("bench-token-%05d", i), fmt.Sprintf("Client %d", i)}
		})

	// Sanity-check exact output once before benchmarking.
	rows, err := svc.Register(ctx)
	if err != nil {
		b.Fatal(err)
	}
	if len(rows) != numLists {
		b.Fatalf("len(rows) = %d, want %d", len(rows), numLists)
	}
	for i := range numLists - 1 {
		wantLinks := numLinks / (numLists - 1)
		if i < numLinks%(numLists-1) {
			wantLinks++
		}
		if rows[i].PricedProducts != numProducts || rows[i].Links != wantLinks {
			b.Fatalf("rows[%d] = %+v, want PricedProducts=%d Links=%d", i, rows[i], numProducts, wantLinks)
		}
	}
	if last := rows[numLists-1]; last.PricedProducts != 0 || last.Links != 0 {
		b.Fatalf("last row = %+v, want zero counts", last)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		got, err := svc.Register(ctx)
		if err != nil {
			b.Fatal(err)
		}
		if len(got) != numLists {
			b.Fatalf("len(got) = %d, want %d", len(got), numLists)
		}
	}
}

func TestEnsureDefaultCreatesOnceAndDefaultPricesReadsIt(t *testing.T) {
	s := newListSetup(t)
	product := s.product(t, "SKU-DEF-1")
	tier := s.tier(t, product, "Unidad", 1)

	prices, err := s.svc.DefaultPrices(s.ctx(), []int64{tier.ID})
	if err != nil || len(prices) != 0 {
		t.Fatalf("default prices before ensure = %v, err %v, want empty", prices, err)
	}

	list, err := s.svc.EnsureDefault(s.ctx(), models.USD)
	if err != nil {
		t.Fatal(err)
	}
	if list.Name != "Lista general" || list.Currency != models.USD || !list.ShowPrices || !list.IsDefault {
		t.Fatalf("ensured default = %+v", list)
	}
	again, err := s.svc.EnsureDefault(s.ctx(), models.ARS)
	if err != nil || again.ID != list.ID || again.Currency != models.USD {
		t.Fatalf("second ensure = %+v, err %v, want the same USD list", again, err)
	}
	count, err := model.Query[models.PriceList]().WhereEq("workspace_id", s.workspace.ID).Count(s.ctx())
	if err != nil || count != 1 {
		t.Fatalf("lists = %d, err %v, want exactly the ensured one", count, err)
	}

	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, new(int64(85000))); err != nil {
		t.Fatal(err)
	}
	prices, err = s.svc.DefaultPrices(s.ctx(), []int64{tier.ID})
	if err != nil || prices[tier.ID] != 85000 {
		t.Fatalf("default prices = %v, err %v, want the stored price", prices, err)
	}
}

func TestSharedPriceCapAppliesToEveryEntryPoint(t *testing.T) {
	s := newListSetup(t)
	list := s.create(t, pricelists.Input{Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	product := s.product(t, "SKU-CAP-1")
	tier := s.tier(t, product, "Unidad", 1)

	atMax, present, err := pricelists.ParsePrice("10.000.000.000,00")
	if err != nil || !present || atMax != pricelists.MaxUnitPriceCents {
		t.Fatalf("at-max parse = %d, present %v, err %v", atMax, present, err)
	}
	if _, _, err := pricelists.ParsePrice("10.000.000.000,01"); !errors.Is(err, pricelists.ErrPriceTooLarge) {
		t.Fatalf("over-max parse err = %v, want ErrPriceTooLarge", err)
	}
	if _, present, err := pricelists.ParsePrice(""); err != nil || present {
		t.Fatalf("blank parse = present %v, err %v, want absent without error", present, err)
	}
	if _, _, err := pricelists.ParsePrice("-3,50"); err == nil {
		t.Fatal("negative parse succeeded, want an error")
	}
	if err := pricelists.ValidateCents(-1); !errors.Is(err, pricelists.ErrNegativePrice) {
		t.Fatalf("negative cents err = %v, want ErrNegativePrice", err)
	}
	if err := pricelists.ValidateCents(pricelists.MaxUnitPriceCents + 1); !errors.Is(err, pricelists.ErrPriceTooLarge) {
		t.Fatalf("over-max cents err = %v, want ErrPriceTooLarge", err)
	}

	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, new(int64(500))); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, new(int64(pricelists.MaxUnitPriceCents+1))); !errors.Is(err, pricelists.ErrPriceTooLarge) {
		t.Fatalf("over-max set err = %v, want ErrPriceTooLarge", err)
	}
	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, new(int64(-1))); !errors.Is(err, pricelists.ErrNegativePrice) {
		t.Fatalf("negative set err = %v, want ErrNegativePrice", err)
	}
	prices, err := s.svc.Prices(s.ctx(), list.ID, []int64{tier.ID})
	if err != nil || prices[tier.ID] != 500 {
		t.Fatalf("stored price after rejected writes = %v, err %v, want the original 500", prices, err)
	}
}

func TestProductPricesGroupsTiersByProduct(t *testing.T) {
	s := newListSetup(t)
	list := s.create(t, pricelists.Input{Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	p1 := s.product(t, "SKU-PGP-1")
	p2 := s.product(t, "SKU-PGP-2")
	lonely := s.product(t, "SKU-PGP-3")
	u1 := s.tier(t, p1, "Unidad", 1)
	c1 := s.tier(t, p1, "Caja x12", 12)
	u2 := s.tier(t, p2, "Unidad", 1)
	if err := s.svc.SetPrice(s.ctx(), list.ID, u1.ID, new(int64(85000))); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.SetPrice(s.ctx(), list.ID, u2.ID, new(int64(0))); err != nil {
		t.Fatal(err)
	}

	got, err := s.svc.ProductPrices(s.ctx(), list.ID, []int64{p1.ID, p2.ID, lonely.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("grouped = %+v, want only products with tiers", got)
	}
	if rows := got[p1.ID]; len(rows) != 2 ||
		rows[0].ID != u1.ID || rows[0].UnitPriceCents == nil || *rows[0].UnitPriceCents != "85000" ||
		rows[1].ID != c1.ID || rows[1].UnitPriceCents != nil {
		t.Fatalf("p1 tiers = %+v", rows)
	}
	if rows := got[p2.ID]; len(rows) != 1 || rows[0].UnitPriceCents == nil || *rows[0].UnitPriceCents != "0" {
		t.Fatalf("p2 tiers = %+v, want an explicit zero price", rows)
	}
	if _, ok := got[lonely.ID]; ok {
		t.Fatalf("tier-less product present in %+v", got)
	}
}

func TestProductPricesSingleQuerySortOrderAndIsolation(t *testing.T) {
	rec := &queryRecorder{}
	client := tests.New(t, rec)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	svc := pricelists.New(workspace.ID)

	list, err := svc.Create(ctx, pricelists.Input{Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	if err != nil {
		t.Fatal(err)
	}
	otherList, err := svc.Create(ctx, pricelists.Input{Name: "Minorista", Currency: models.ARS, ShowPrices: true})
	if err != nil {
		t.Fatal(err)
	}

	p1 := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) { p.SKU = "SKU-PPQ-1" })
	p2 := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) { p.SKU = "SKU-PPQ-2" })
	lonely := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) { p.SKU = "SKU-PPQ-3" })

	// Create tiers out of sort_order to verify ORDER BY sort_order, id.
	tLate := client.Create(factories.PackagingTier.Recycle(workspace).For("product", p1).State(factories.Units("Bulto x48", 48, 1)), func(pt *models.PackagingTier) {
		pt.SortOrder = 20
	})
	tFirst := client.Create(factories.PackagingTier.Recycle(workspace).For("product", p1).State(factories.Units("Unidad", 1, 1)), func(pt *models.PackagingTier) {
		pt.SortOrder = 10
	})
	tSecond := client.Create(factories.PackagingTier.Recycle(workspace).For("product", p1).State(factories.Units("Caja x12", 12, 1)), func(pt *models.PackagingTier) {
		pt.SortOrder = 10
	})
	tZero := client.Create(factories.PackagingTier.Recycle(workspace).For("product", p2).State(factories.Units("Unidad", 1, 1)), func(pt *models.PackagingTier) {
		pt.SortOrder = 0
	})

	if err := svc.SetPrice(ctx, list.ID, tFirst.ID, new(int64(85000))); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetPackPrice(ctx, list.ID, tSecond.ID, 12000); err != nil {
		t.Fatal(err)
	}
	// Price tLate only in otherList so it must stay unpriced (nil) in list.
	if err := svc.SetPrice(ctx, otherList.ID, tLate.ID, new(int64(99900))); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetPrice(ctx, list.ID, tZero.ID, new(int64(0))); err != nil {
		t.Fatal(err)
	}

	// Foreign workspace data must never leak even when its product ID is requested.
	otherWS := client.Create(factories.Workspace)
	otherSvc := pricelists.New(otherWS.ID)
	otherWSList, err := otherSvc.Create(ctx, pricelists.Input{Name: "Foreign", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	if err != nil {
		t.Fatal(err)
	}
	foreignProduct := client.Create(factories.Product.Recycle(otherWS), func(p *models.Product) { p.SKU = "SKU-PPQ-FOREIGN" })
	foreignTier := client.Create(factories.PackagingTier.Recycle(otherWS).For("product", foreignProduct).State(factories.Units("Unidad", 1, 1)))
	if err := otherSvc.SetPrice(ctx, otherWSList.ID, foreignTier.ID, new(int64(500))); err != nil {
		t.Fatal(err)
	}

	// Empty productIDs must execute 0 queries.
	var empty map[int64][]pricelists.TierPrice
	emptyQueries := rec.record(func() {
		empty, err = svc.ProductPrices(ctx, list.ID, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("empty productIDs = %+v, want empty map", empty)
	}
	if len(emptyQueries) != 0 {
		t.Fatalf("empty productIDs ran %d queries, want 0", len(emptyQueries))
	}

	// Non-empty productIDs must execute exactly 1 query.
	var got map[int64][]pricelists.TierPrice
	queries := rec.record(func() {
		got, err = svc.ProductPrices(ctx, list.ID, []int64{p1.ID, p2.ID, lonely.ID, foreignProduct.ID})
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 1 {
		t.Errorf("ProductPrices ran %d queries, want 1", len(queries))
		for i, q := range queries {
			t.Logf("query[%d]: %s", i, q.SQL)
		}
	}

	if len(got) != 2 {
		t.Fatalf("got %d products (%+v), want 2", len(got), got)
	}
	if _, ok := got[lonely.ID]; ok {
		t.Fatalf("lonely product present in %+v", got)
	}
	if _, ok := got[foreignProduct.ID]; ok {
		t.Fatalf("foreign product present in %+v", got)
	}

	p1Rows := got[p1.ID]
	if len(p1Rows) != 3 {
		t.Fatalf("p1 tiers = %+v, want 3", p1Rows)
	}
	if p1Rows[0].ID != tFirst.ID || p1Rows[0].UnitPriceCents == nil || *p1Rows[0].UnitPriceCents != "85000" || p1Rows[0].PackPriceCents != nil {
		t.Fatalf("p1Rows[0] = %+v, want tFirst unit=85000 pack=nil", p1Rows[0])
	}
	if p1Rows[1].ID != tSecond.ID || p1Rows[1].UnitPriceCents == nil || *p1Rows[1].UnitPriceCents != "1000" || p1Rows[1].PackPriceCents == nil || *p1Rows[1].PackPriceCents != "12000" {
		t.Fatalf("p1Rows[1] = %+v, want tSecond unit=1000 pack=12000", p1Rows[1])
	}
	if p1Rows[2].ID != tLate.ID || p1Rows[2].UnitPriceCents != nil || p1Rows[2].PackPriceCents != nil {
		t.Fatalf("p1Rows[2] = %+v, want tLate unpriced (nil, nil)", p1Rows[2])
	}

	p2Rows := got[p2.ID]
	if len(p2Rows) != 1 || p2Rows[0].ID != tZero.ID || p2Rows[0].UnitPriceCents == nil || *p2Rows[0].UnitPriceCents != "0" || p2Rows[0].PackPriceCents != nil {
		t.Fatalf("p2Rows = %+v, want tZero unit=0 pack=nil", p2Rows)
	}
}

func TestListAndProductPricesFoldsListTiersInOneQuery(t *testing.T) {
	rec := &queryRecorder{}
	client := tests.New(t, rec)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	svc := pricelists.New(workspace.ID)

	list, err := svc.Create(ctx, pricelists.Input{Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	if err != nil {
		t.Fatal(err)
	}
	p1 := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) { p.SKU = "SKU-FOLD-1" })
	lonely := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) { p.SKU = "SKU-FOLD-2" })
	unit := client.Create(factories.PackagingTier.Recycle(workspace).For("product", p1).State(factories.Units("Unidad", 1, 1)), func(pt *models.PackagingTier) {
		pt.SortOrder = 1
	})
	pack := client.Create(factories.PackagingTier.Recycle(workspace).For("product", p1).State(factories.Units("Caja x12", 12, 1)), func(pt *models.PackagingTier) {
		pt.SortOrder = 2
	})
	if err := svc.SetPrice(ctx, list.ID, unit.ID, new(int64(85000))); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetPackPrice(ctx, list.ID, pack.ID, 12000); err != nil {
		t.Fatal(err)
	}

	// Non-empty page: exactly one query returns the list and its prices.
	var gotList models.PriceList
	var got map[int64][]pricelists.TierPrice
	queries := rec.record(func() {
		gotList, got, err = svc.ListAndProductPrices(ctx, list.ID, []int64{p1.ID, lonely.ID})
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 1 {
		t.Errorf("ListAndProductPrices ran %d queries, want 1", len(queries))
		for i, q := range queries {
			t.Logf("query[%d]: %s", i, q.SQL)
		}
	}
	if gotList.ID != list.ID || gotList.WorkspaceID != workspace.ID || gotList.Name != list.Name ||
		gotList.Currency != list.Currency || gotList.ShowPrices != list.ShowPrices || gotList.IsDefault != list.IsDefault ||
		gotList.CreatedAt.IsZero() || gotList.UpdatedAt.IsZero() {
		t.Fatalf("list = %+v, want %+v", gotList, list)
	}
	if rows := got[p1.ID]; len(rows) != 2 ||
		rows[0].ID != unit.ID || rows[0].UnitPriceCents == nil || *rows[0].UnitPriceCents != "85000" || rows[0].PackPriceCents != nil ||
		rows[1].ID != pack.ID || rows[1].UnitPriceCents == nil || *rows[1].UnitPriceCents != "1000" ||
		rows[1].PackPriceCents == nil || *rows[1].PackPriceCents != "12000" {
		t.Fatalf("p1 tiers = %+v", rows)
	}
	if _, ok := got[lonely.ID]; ok {
		t.Fatalf("tier-less product present in %+v", got)
	}

	// Tier-less page: still one query, the list returned with no
	// prices. Tier conditions in WHERE would fake a missing list here.
	queries = rec.record(func() {
		gotList, got, err = svc.ListAndProductPrices(ctx, list.ID, []int64{lonely.ID})
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 1 {
		t.Errorf("tier-less ListAndProductPrices ran %d queries, want 1", len(queries))
	}
	if gotList.ID != list.ID || len(got) != 0 {
		t.Fatalf("tier-less = list %+v prices %+v, want the list and no prices", gotList, got)
	}

	// Empty page: the list alone, in one query, with no IN () attempt.
	queries = rec.record(func() {
		gotList, got, err = svc.ListAndProductPrices(ctx, list.ID, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 1 {
		t.Errorf("empty-page ListAndProductPrices ran %d queries, want 1", len(queries))
	}
	if gotList.ID != list.ID || len(got) != 0 {
		t.Fatalf("empty page = list %+v prices %+v, want the list and no prices", gotList, got)
	}

	// A foreign list is the route 404 on both paths.
	foreign := client.Create(factories.PriceList)
	if _, _, ferr := svc.ListAndProductPrices(ctx, foreign.ID, []int64{p1.ID}); !db.IsNotFound(ferr) {
		t.Fatalf("foreign list err = %v, want not-found", ferr)
	}
	if _, _, ferr := svc.ListAndProductPrices(ctx, foreign.ID, nil); !db.IsNotFound(ferr) {
		t.Fatalf("foreign list empty-page err = %v, want not-found", ferr)
	}
}

func BenchmarkProductPrices(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	svc := pricelists.New(workspace.ID)

	list, err := svc.Create(ctx, pricelists.Input{Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	if err != nil {
		b.Fatal(err)
	}
	otherList, err := svc.Create(ctx, pricelists.Input{Name: "Minorista", Currency: models.ARS, ShowPrices: true})
	if err != nil {
		b.Fatal(err)
	}

	const (
		numProducts     = 50
		tiersPerProduct = 3
	)
	productIDs := make([]int64, numProducts)
	for i := range numProducts {
		p := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
			p.SKU = fmt.Sprintf("SKU-BPP-%04d", i)
		})
		productIDs[i] = p.ID
		for tIdx := range tiersPerProduct {
			tier := client.Create(factories.PackagingTier.Recycle(workspace).For("product", p).
				State(factories.Units(fmt.Sprintf("Tier %d", tIdx), int64(tIdx+1), 1)), func(pt *models.PackagingTier) {
				pt.SortOrder = int64(tIdx)
			})
			if tIdx == 0 {
				if err := svc.SetPrice(ctx, list.ID, tier.ID, new(1000+int64(i))); err != nil {
					b.Fatal(err)
				}
			} else if tIdx == 1 {
				if err := svc.SetPackPrice(ctx, list.ID, tier.ID, 5000+int64(i)); err != nil {
					b.Fatal(err)
				}
			}
			if err := svc.SetPrice(ctx, otherList.ID, tier.ID, new(2000+int64(i))); err != nil {
				b.Fatal(err)
			}
		}
	}

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		got, err := svc.ProductPrices(ctx, list.ID, productIDs)
		if err != nil {
			b.Fatal(err)
		}
		if len(got) != numProducts {
			b.Fatalf("len(got) = %d, want %d", len(got), numProducts)
		}
	}
}

func TestSetPriceClearsResetsAndRefusesForeignRows(t *testing.T) {
	s := newListSetup(t)
	list := s.create(t, pricelists.Input{Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	product := s.product(t, "SKU-SET-1")
	tier := s.tier(t, product, "Unidad", 1)

	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, new(int64(500))); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, nil); err != nil {
		t.Fatal(err)
	}
	prices, err := s.svc.Prices(s.ctx(), list.ID, []int64{tier.ID})
	if err != nil || len(prices) != 0 {
		t.Fatalf("after clear = %v, err %v, want no price", prices, err)
	}
	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, nil); err != nil {
		t.Fatalf("second clear: %v", err)
	}
	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, new(int64(700))); err != nil {
		t.Fatal(err)
	}

	foreignList := s.client.Create(factories.PriceList)
	if err := s.svc.SetPrice(s.ctx(), foreignList.ID, tier.ID, new(int64(1))); !errors.Is(err, pricelists.ErrListNotFound) {
		t.Fatalf("foreign list err = %v, want ErrListNotFound", err)
	}
	foreignTier := s.client.Create(factories.PackagingTier)
	if err := s.svc.SetPrice(s.ctx(), list.ID, foreignTier.ID, new(int64(1))); !errors.Is(err, pricelists.ErrTierNotFound) {
		t.Fatalf("foreign tier err = %v, want ErrTierNotFound", err)
	}
	foreignSvc := pricelists.New(foreignList.WorkspaceID)
	if _, err := foreignSvc.Update(s.ctx(), list, pricelists.Input{
		Name: "Ajena", Currency: models.ARS, ShowPrices: true,
	}); !errors.Is(err, pricelists.ErrListNotFound) {
		t.Fatalf("foreign update err = %v, want ErrListNotFound", err)
	}
}

func TestSetPriceForTierStoresClearsAndRefusesForeignRows(t *testing.T) {
	s := newListSetup(t)
	list := s.create(t, pricelists.Input{Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	product := s.product(t, "SKU-SET-LOADED")
	tier := s.tier(t, product, "Caja x12", 12)

	if err := s.svc.SetPriceForTier(s.ctx(), list, tier, new(int64(500))); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.SetPackPriceForTier(s.ctx(), list, tier, 12000); err != nil {
		t.Fatal(err)
	}
	got, err := s.svc.ProductPrices(s.ctx(), list.ID, []int64{product.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(got[product.ID]) != 1 || got[product.ID][0].UnitPriceCents == nil || *got[product.ID][0].UnitPriceCents != "1000" ||
		got[product.ID][0].PackPriceCents == nil || *got[product.ID][0].PackPriceCents != "12000" {
		t.Fatalf("after SetPackPriceForTier = %+v, want unit 1000 pack 12000", got[product.ID])
	}
	if err := s.svc.SetPriceForTier(s.ctx(), list, tier, nil); err != nil {
		t.Fatal(err)
	}
	prices, err := s.svc.Prices(s.ctx(), list.ID, []int64{tier.ID})
	if err != nil || len(prices) != 0 {
		t.Fatalf("after clear = %v, err %v, want no price", prices, err)
	}

	foreignList := s.client.Create(factories.PriceList)
	if err := s.svc.SetPriceForTier(s.ctx(), foreignList, tier, new(int64(1))); !errors.Is(err, pricelists.ErrListNotFound) {
		t.Fatalf("foreign list err = %v, want ErrListNotFound", err)
	}
	if err := s.svc.SetPackPriceForTier(s.ctx(), foreignList, tier, 100); !errors.Is(err, pricelists.ErrListNotFound) {
		t.Fatalf("foreign list pack err = %v, want ErrListNotFound", err)
	}
	foreignTier := s.client.Create(factories.PackagingTier)
	if err := s.svc.SetPriceForTier(s.ctx(), list, foreignTier, new(int64(1))); !errors.Is(err, pricelists.ErrTierNotFound) {
		t.Fatalf("foreign tier err = %v, want ErrTierNotFound", err)
	}
	if err := s.svc.SetPackPriceForTier(s.ctx(), list, foreignTier, 100); !errors.Is(err, pricelists.ErrTierNotFound) {
		t.Fatalf("foreign tier pack err = %v, want ErrTierNotFound", err)
	}
	zeroList := models.PriceList{WorkspaceID: list.WorkspaceID}
	if err := s.svc.SetPriceForTier(s.ctx(), zeroList, tier, new(int64(1))); !errors.Is(err, pricelists.ErrListNotFound) {
		t.Fatalf("zero list ID err = %v, want ErrListNotFound", err)
	}
	zeroTier := models.PackagingTier{WorkspaceID: tier.WorkspaceID}
	if err := s.svc.SetPriceForTier(s.ctx(), list, zeroTier, new(int64(1))); !errors.Is(err, pricelists.ErrTierNotFound) {
		t.Fatalf("zero tier ID err = %v, want ErrTierNotFound", err)
	}
}

func TestStoreLoadedSingleStatementCatalogVersionAndTimestamps(t *testing.T) {
	rec := &queryRecorder{}
	client := tests.New(t, rec)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	svc := pricelists.New(workspace.ID)

	list, err := svc.Create(ctx, pricelists.Input{Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	if err != nil {
		t.Fatal(err)
	}
	product := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) { p.SKU = "SKU-SINGLE-STMT" })
	tier := client.Create(factories.PackagingTier.Recycle(workspace).For("product", product).State(factories.Units("Caja x12", 12, 1)))

	catalogVersion := func() int64 {
		t.Helper()
		ws, err := model.Find[models.Workspace](ctx, workspace.ID)
		if err != nil {
			t.Fatalf("read workspace catalog_version: %v", err)
		}
		return ws.CatalogVersion
	}

	write := func(name string, cents *int64, bump int64) {
		t.Helper()
		before := catalogVersion()
		queries := rec.record(func() {
			if err := svc.SetPriceForTier(ctx, list, tier, cents); err != nil {
				t.Fatal(err)
			}
		})
		if len(queries) != 1 {
			t.Errorf("%s ran %d queries, want 1", name, len(queries))
		}
		if delta := catalogVersion() - before; delta != bump {
			t.Errorf("%s changed catalog version by %d, want %d", name, delta, bump)
		}
	}

	write("insert", new(int64(500)), 1)
	// Backdate both columns so the update can be checked without sleeping.
	past := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	if _, err := db.Exec(ctx, "UPDATE price_list_items SET created_at = ?, updated_at = ? WHERE price_list_id = ?", past, past, list.ID); err != nil {
		t.Fatal(err)
	}
	write("update", new(int64(750)), 1)
	item, err := model.Query[models.PriceListItem]().WhereEq("price_list_id", list.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !item.CreatedAt.Equal(past) || !item.UpdatedAt.After(past) || item.UnitPriceCents != 750 {
		t.Fatalf("unexpected updated item: %+v", item)
	}
	write("clear", nil, 1)
	write("clear absent", nil, 0)
}

func TestPriceConflictCannotUpdateAnotherWorkspace(t *testing.T) {
	s := newListSetup(t)
	list := s.create(t, pricelists.Input{Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	tier := s.tier(t, s.product(t, "SKU-CONFLICT"), "Unidad", 1)
	if err := s.svc.SetPriceForTier(s.ctx(), list, tier, new(int64(500))); err != nil {
		t.Fatal(err)
	}

	// Simulate incorrectly scoped loaded models. The unique key excludes workspace_id.
	other := s.client.Create(factories.Workspace)
	list.WorkspaceID, tier.WorkspaceID = other.ID, other.ID
	if err := pricelists.New(other.ID).SetPriceForTier(s.ctx(), list, tier, new(int64(100))); err == nil {
		t.Fatal("foreign price conflict unexpectedly succeeded")
	}
	prices, err := s.svc.Prices(s.ctx(), list.ID, []int64{tier.ID})
	if err != nil || prices[tier.ID] != 500 {
		t.Fatalf("original price changed: %v, err %v", prices, err)
	}
}
