package pricelists_test

import (
	"context"
	"errors"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/pricelists"
	"app/tests"
)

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

func cents(value int64) *int64 { return &value }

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

	// A non-default create leaves the current default alone.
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
	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, cents(500)); err != nil {
		t.Fatal(err)
	}

	// While the list holds a price, its currency is locked and the
	// stored list is untouched.
	locked := pricelists.Input{Name: "Mayorista", Currency: models.USD, ShowPrices: true, IsDefault: true}
	if _, err := s.svc.Update(s.ctx(), list, locked); !errors.Is(err, pricelists.ErrCurrencyLocked) {
		t.Fatalf("currency change err = %v, want ErrCurrencyLocked", err)
	}
	stored, err := model.Find[models.PriceList](s.ctx(), list.ID)
	if err != nil || stored.Currency != models.ARS {
		t.Fatalf("stored after locked update = %+v, err %v, want still ARS", stored, err)
	}

	// Once the price is cleared the currency moves.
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

	// Switching the other list to default clears this one.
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
		if err := s.svc.SetPrice(s.ctx(), tc.listID, tc.tierID, cents(tc.cents)); err != nil {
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

func TestRegisterCountsDistinctPricedProductsAndLinks(t *testing.T) {
	s := newListSetup(t)
	empty, err := s.svc.Register(s.ctx())
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty register = %v, err %v", empty, err)
	}

	aList := s.create(t, pricelists.Input{Name: "AAA", Currency: models.ARS, ShowPrices: true})
	bList := s.create(t, pricelists.Input{Name: "BBB", Currency: models.USD, ShowPrices: false, IsDefault: true})
	p1 := s.product(t, "SKU-REG-1")
	p2 := s.product(t, "SKU-REG-2")
	t1 := s.tier(t, p1, "Unidad", 1)
	t2 := s.tier(t, p1, "Caja x12", 12)
	t3 := s.tier(t, p2, "Unidad", 1)
	// Two priced tiers on p1 still count as one priced product; the
	// same tier priced in bList counts there, not in aList.
	for _, tc := range []struct{ listID, tierID int64 }{
		{aList.ID, t1.ID}, {aList.ID, t2.ID}, {bList.ID, t1.ID}, {bList.ID, t3.ID},
	} {
		if err := s.svc.SetPrice(s.ctx(), tc.listID, tc.tierID, cents(100)); err != nil {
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

func TestEnsureDefaultCreatesOnceAndDefaultPricesReadsIt(t *testing.T) {
	s := newListSetup(t)
	product := s.product(t, "SKU-DEF-1")
	tier := s.tier(t, product, "Unidad", 1)

	// Before any list exists the default prices read as none.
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

	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, cents(85000)); err != nil {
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

	// Typed text at the maximum parses; one cent over does not.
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

	// The write itself refuses over-maximum and negative amounts and
	// stores nothing for them.
	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, cents(500)); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, cents(pricelists.MaxUnitPriceCents+1)); !errors.Is(err, pricelists.ErrPriceTooLarge) {
		t.Fatalf("over-max set err = %v, want ErrPriceTooLarge", err)
	}
	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, cents(-1)); !errors.Is(err, pricelists.ErrNegativePrice) {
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
	if err := s.svc.SetPrice(s.ctx(), list.ID, u1.ID, cents(85000)); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.SetPrice(s.ctx(), list.ID, u2.ID, cents(0)); err != nil {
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

func TestSetPriceClearsResetsAndRefusesForeignRows(t *testing.T) {
	s := newListSetup(t)
	list := s.create(t, pricelists.Input{Name: "Mayorista", Currency: models.ARS, ShowPrices: true, IsDefault: true})
	product := s.product(t, "SKU-SET-1")
	tier := s.tier(t, product, "Unidad", 1)

	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, cents(500)); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, nil); err != nil {
		t.Fatal(err)
	}
	prices, err := s.svc.Prices(s.ctx(), list.ID, []int64{tier.ID})
	if err != nil || len(prices) != 0 {
		t.Fatalf("after clear = %v, err %v, want no price", prices, err)
	}
	// Clearing a tier with no price is a no-op, not an error.
	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, nil); err != nil {
		t.Fatalf("second clear: %v", err)
	}
	if err := s.svc.SetPrice(s.ctx(), list.ID, tier.ID, cents(700)); err != nil {
		t.Fatal(err)
	}

	foreignList := s.client.Create(factories.PriceList)
	if err := s.svc.SetPrice(s.ctx(), foreignList.ID, tier.ID, cents(1)); !errors.Is(err, pricelists.ErrListNotFound) {
		t.Fatalf("foreign list err = %v, want ErrListNotFound", err)
	}
	foreignTier := s.client.Create(factories.PackagingTier)
	if err := s.svc.SetPrice(s.ctx(), list.ID, foreignTier.ID, cents(1)); !errors.Is(err, pricelists.ErrTierNotFound) {
		t.Fatalf("foreign tier err = %v, want ErrTierNotFound", err)
	}
	foreignSvc := pricelists.New(foreignList.WorkspaceID)
	if _, err := foreignSvc.Update(s.ctx(), list, pricelists.Input{
		Name: "Ajena", Currency: models.ARS, ShowPrices: true,
	}); !errors.Is(err, pricelists.ErrListNotFound) {
		t.Fatalf("foreign update err = %v, want ErrListNotFound", err)
	}
}
