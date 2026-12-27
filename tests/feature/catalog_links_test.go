package feature_test

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

type linksSetup struct {
	client    *laraveltest.Client
	workspace models.Workspace
	admin     models.WorkspaceMember
	rep       models.WorkspaceMember
	otherRep  models.WorkspaceMember
	list      models.PriceList
	products  []models.Product
	base      string
}

func newLinksSetup(t *testing.T) linksSetup {
	t.Helper()
	raw := tests.New(t)
	logo := "logos/1/logo.webp"
	workspace := raw.Create(factories.Workspace, func(ws *models.Workspace) {
		ws.LogoPath, ws.LogoWidth, ws.LogoHeight = &logo, new(int64(400)), new(int64(120))
	})
	admin := raw.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	rep := raw.Create(factories.WorkspaceMember.Recycle(workspace))
	otherRep := raw.Create(factories.WorkspaceMember.Recycle(workspace))
	list := raw.Create(factories.PriceList.Recycle(workspace), func(pl *models.PriceList) {
		pl.Name = "Mayorista"
		pl.ShowPrices = true
	})
	products := make([]models.Product, 0, 6)
	for i := range 6 {
		product := raw.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
			p.SKU = fmt.Sprintf("SKU-%d", i+1)
			p.Name = fmt.Sprintf("Producto %d", i+1)
		})
		products = append(products, product)
	}
	return linksSetup{
		client: raw, workspace: workspace, admin: admin, rep: rep, otherRep: otherRep,
		list: list, products: products, base: fmt.Sprintf("/admin/%d", workspace.ID),
	}
}

func (s linksSetup) repClient() *laraveltest.Client {
	return s.client.ActingAs(s.rep.User)
}

func (s linksSetup) productIDs() []int64 {
	ids := make([]int64, 0, len(s.products))
	for _, product := range s.products {
		ids = append(ids, product.ID)
	}
	return ids
}

func (s linksSetup) form() map[string]any {
	return map[string]any{
		"title": "Selección para el cliente", "client_label": "Ferretería Sur",
		"price_list_id": s.list.ID, "scope": "curated", "product_ids": s.productIDs(),
		"pin": nil, "expires_at": nil, "active": true,
	}
}

func (s linksSetup) createLink(t *testing.T, mutate func(*models.CatalogLink)) models.CatalogLink {
	t.Helper()
	link := models.CatalogLink{
		WorkspaceID: s.workspace.ID, CreatedByMemberID: s.rep.ID, PriceListID: s.list.ID,
		Token: "test-token-" + strconv.FormatInt(time.Now().UnixNano(), 36),
		Title: "Catálogo Sur", Scope: models.ScopeFull, Active: true,
	}
	if mutate != nil {
		mutate(&link)
	}
	if err := model.Create(s.client.Context(), &link); err != nil {
		t.Fatal(err)
	}
	return link
}

func TestRepCreatesCuratedLinkAndOnlyOwnerManagesIt(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	links := s.base + "/links"

	s.repClient().PostJSON(links, s.form()).AssertRedirect(links)
	link, err := model.Query[models.CatalogLink]().WhereEq("workspace_id", s.workspace.ID).Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if link.CreatedByMemberID != s.rep.ID || len(link.Token) != 64 {
		t.Fatalf("link = %+v", link)
	}
	picks, err := model.Query[models.CatalogLinkProduct]().WhereEq("catalog_link_id", link.ID).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(picks) != 6 {
		t.Fatalf("picks = %d, want 6", len(picks))
	}

	repView := s.repClient()
	repView.Get(links).AssertInertia("Admin/Links").
		AssertProp("links.data.0.title", "Selección para el cliente").
		AssertProp("member_role", "rep")
	repView.Get(fmt.Sprintf("%s/%d/edit", links, link.ID)).AssertInertia("Admin/Links").
		AssertProp("link_product_ids.0", s.products[0].ID)

	otherView := s.client.ActingAs(s.otherRep.User)
	otherView.Get(links).AssertInertia("Admin/Links").AssertPropMissing("links.data.0")
	otherView.Get(fmt.Sprintf("%s/%d/edit", links, link.ID)).AssertNotFound()
	otherView.PutJSON(fmt.Sprintf("%s/%d", links, link.ID), s.form()).AssertNotFound()
	otherView.DeleteJSON(fmt.Sprintf("%s/%d", links, link.ID)).AssertNotFound()
	// The foreign DELETE answered 404 without touching the row.
	stored, err := model.Find[models.CatalogLink](s.client.Context(), link.ID)
	if err != nil || !stored.Active {
		t.Fatalf("stored = %+v, err %v, want untouched and active", stored, err)
	}

	// A link id from another workspace answers the same 404 under this
	// workspace's URL and stays untouched.
	foreignWs := s.client.Create(factories.Workspace)
	foreignMember := s.client.Create(factories.WorkspaceMember.Recycle(foreignWs))
	foreignList := s.client.Create(factories.PriceList.Recycle(foreignWs))
	foreignLink := models.CatalogLink{
		WorkspaceID: foreignWs.ID, CreatedByMemberID: foreignMember.ID, PriceListID: foreignList.ID,
		Token: "foreign-workspace-link-token", Title: "Ajena", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(s.client.Context(), &foreignLink); err != nil {
		t.Fatal(err)
	}
	s.repClient().DeleteJSON(fmt.Sprintf("%s/%d", links, foreignLink.ID)).AssertNotFound()
	stored, err = model.Find[models.CatalogLink](s.client.Context(), foreignLink.ID)
	if err != nil || !stored.Active {
		t.Fatalf("foreign stored = %+v, err %v, want untouched and active", stored, err)
	}

	s.client.ActingAs(s.admin.User).Get(links).AssertInertia("Admin/Links").
		AssertProp("links.data.0.title", "Selección para el cliente")
	s.client.NewBrowser().Get(links).AssertRedirect("/login")
}

func TestLinkFormValidatesPicksListAndExpiry(t *testing.T) {
	s := newLinksSetup(t)
	links := s.base + "/links"
	rep := s.repClient()

	form := s.form()
	form["product_ids"] = s.productIDs()[:4]
	rep.PostJSON(links, form).AssertUnprocessable().AssertInvalid("product_ids")

	foreign := s.client.Create(factories.Product)
	form = s.form()
	form["product_ids"] = append(s.productIDs()[:5], foreign.ID)
	rep.PostJSON(links, form).AssertUnprocessable().AssertInvalid("product_ids")

	inactive := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.Active = false
	})
	form = s.form()
	form["product_ids"] = append(s.productIDs()[:4], inactive.ID, s.products[5].ID)
	rep.PostJSON(links, form).AssertUnprocessable().AssertInvalid("product_ids")

	form = s.form()
	form["price_list_id"] = foreign.WorkspaceID
	rep.PostJSON(links, form).AssertUnprocessable().AssertInvalid("price_list_id")

	form = s.form()
	form["expires_at"] = time.Now().Add(-time.Hour).Format(time.RFC3339)
	rep.PostJSON(links, form).AssertUnprocessable().AssertInvalid("expires_at")

	form = s.form()
	form["pin"] = "12"
	rep.PostJSON(links, form).AssertUnprocessable().AssertInvalid("pin")

	form = s.form()
	form["scope"] = "full"
	form["product_ids"] = []int64{}
	rep.PostJSON(links, form).AssertRedirect(links)
}

// countLinkValidationSelects counts the statements a link save reads
// to validate: selects touching price_lists, products, or
// catalog_link_products. The one-scalar validation is one such
// statement however many of the three tables it mentions.
func countLinkValidationSelects(queries []string) int {
	n := 0
	for _, q := range queries {
		lower := strings.ToLower(strings.TrimSpace(q))
		if !strings.HasPrefix(lower, "select ") {
			continue
		}
		for _, table := range []string{"price_lists", "products", "catalog_link_products"} {
			if strings.Contains(lower, "from "+table) || strings.Contains(lower, `from "`+table+`"`) {
				n++
				break
			}
		}
	}
	return n
}

// TestLinkValidationReadsAsOneScalar pins the create/edit validation
// read counts: an in-range curated save reads its verdicts in one
// statement where create used two reads and update three; out-of-range
// and full-scope saves keep the single price-list read, and a full
// link's ProductIDs are never bound. An update additionally loads the
// stored picks once — the order-sensitive unchanged check that lets a
// no-op save skip the pick rewrite — so its count is 2: the validation
// scalar plus that read. The service-level 40k-ID case lives in
// sharelinks_test.go; over HTTP the framework's field limit caps the
// payload first.
func TestLinkValidationReadsAsOneScalar(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	client = client.ActingAs(admin.User).WithoutRedirects()
	list := client.Create(factories.PriceList.Recycle(workspace))
	ids := make([]int64, 0, 6)
	for i := range 6 {
		product := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
			p.SKU = fmt.Sprintf("SKU-SCALAR-%d", i+1)
			p.Name = fmt.Sprintf("Producto scalar %d", i+1)
		})
		ids = append(ids, product.ID)
	}
	links := fmt.Sprintf("/admin/%d/links", workspace.ID)
	form := map[string]any{
		"title": "Selección", "price_list_id": list.ID, "scope": "curated",
		"product_ids": ids, "pin": nil, "expires_at": nil, "active": true,
	}

	startCapture()
	client.PostJSON(links, form).AssertRedirect(links)
	createQueries := stopCapture()
	if got := countLinkValidationSelects(createQueries); got != 1 {
		t.Fatalf("create validation selects = %d (%v), want 1", got, createQueries)
	}

	link, err := model.Query[models.CatalogLink]().WhereEq("workspace_id", workspace.ID).Sole(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	startCapture()
	client.PutJSON(fmt.Sprintf("%s/%d", links, link.ID), form).AssertRedirect(links)
	updateQueries := stopCapture()
	if got := countLinkValidationSelects(updateQueries); got != 2 {
		t.Fatalf("update validation selects = %d (%v), want 2 (one validation scalar plus one stored-picks read)", got, updateQueries)
	}

	short := map[string]any{
		"title": "Selección", "price_list_id": list.ID, "scope": "curated",
		"product_ids": ids[:4], "pin": nil, "expires_at": nil, "active": true,
	}
	startCapture()
	client.PostJSON(links, short).AssertUnprocessable().AssertInvalid("product_ids")
	rangeQueries := stopCapture()
	if got := countLinkValidationSelects(rangeQueries); got != 1 {
		t.Fatalf("out-of-range validation selects = %d (%v), want the one price-list read", got, rangeQueries)
	}

	huge := make([]int64, 900)
	for i := range huge {
		huge[i] = int64(i + 1)
	}
	full := map[string]any{
		"title": "General", "price_list_id": list.ID, "scope": "full",
		"product_ids": huge, "pin": nil, "expires_at": nil, "active": true,
	}
	startCapture()
	client.PostJSON(links, full).AssertRedirect(links)
	fullQueries := stopCapture()
	if got := countLinkValidationSelects(fullQueries); got != 1 {
		t.Fatalf("full validation selects = %d (%v), want the one price-list read", got, fullQueries)
	}
	if got := countTableSelects(fullQueries, "products"); got != 0 {
		t.Fatalf("full validation product selects = %d (%v), want 0 (ProductIDs never bound)", got, fullQueries)
	}
}

func TestPublicCatalogShowsProductsPricesAndOGTags(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	link := s.createLink(t, nil)
	tier := s.client.Create(factories.PackagingTier.Recycle(s.workspace).
		For("product", s.products[0]), func(tier *models.PackagingTier) {
		tier.Label = "Caja x12"
		tier.UnitsPerPack = 12
	})
	if err := model.Create(ctx, &models.PriceListItem{
		WorkspaceID: s.workspace.ID, PriceListID: s.list.ID,
		PackagingTierID: tier.ID, UnitPriceCents: 123456,
	}); err != nil {
		t.Fatal(err)
	}

	guest := s.client.NewBrowser()
	guest.Get("/c/"+link.Token).AssertOK().
		AssertInertia("Catalog/Show").
		AssertProp("locked", false).
		AssertProp("workspace.name", s.workspace.Name).
		AssertProp("products.0.name", s.products[0].Name).
		AssertProp("products.0.tiers.0.label", "Caja x12").
		AssertProp("products.0.tiers.0.unit_price_cents", "123456").
		AssertTitle("Catálogo Sur · Laravel").
		AssertMeta("og:title", "Catálogo Sur · Laravel").
		AssertMeta("og:description", s.workspace.Name+" · Precios por embalaje para mayoristas").
		AssertMeta("og:image", "http://example.com/storage/logos/1/logo.webp").
		AssertProp("logo.width", int64(400)).
		AssertPropMissing("link.client_label")
}

func TestPublicCatalogHidesPricesAndProductsListsWithoutPrices(t *testing.T) {
	s := newLinksSetup(t)
	noPrices := s.client.Create(factories.PriceList.Recycle(s.workspace), func(pl *models.PriceList) {
		pl.Name = "Sin precios"
		pl.ShowPrices = false
	})
	link := s.createLink(t, func(link *models.CatalogLink) { link.PriceListID = noPrices.ID })
	tier := s.client.Create(factories.PackagingTier.Recycle(s.workspace).For("product", s.products[0]))

	s.client.NewBrowser().Get("/c/"+link.Token).AssertOK().
		AssertInertia("Catalog/Show").
		AssertProp("show_prices", false).
		AssertProp("products.0.tiers.0.id", tier.ID).
		AssertProp("products.0.tiers.0.hidden", true).
		AssertProp("products.0.tiers.0.unit_price_cents", nil)
}

func TestPINProtectedLinkRequiresUnlockBeforeShowingProducts(t *testing.T) {
	s := newLinksSetup(t)
	links := s.base + "/links"
	form := s.form()
	form["pin"] = "2468"
	s.repClient().PostJSON(links, form).AssertRedirect(links)

	link, err := model.Query[models.CatalogLink]().WhereEq("workspace_id", s.workspace.ID).Sole(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if link.PinHash == nil || *link.PinHash == "2468" {
		t.Fatalf("pin must be stored hashed, got %v", link.PinHash)
	}

	guest := s.client.NewBrowser()
	guest.Get("/c/"+link.Token).AssertOK().
		AssertInertia("Catalog/Show").
		AssertProp("locked", true).
		AssertPropMissing("products").
		AssertPropMissing("link.client_label").
		AssertMeta("og:title", "Selección para el cliente · Laravel")
	guest.PostJSON("/c/"+link.Token+"/unlock", map[string]any{"pin": "0000"}).
		AssertUnprocessable().AssertInvalid("pin")
	guest.Get("/c/"+link.Token).AssertInertia("Catalog/Show").AssertProp("locked", true)

	guest.PostJSON("/c/"+link.Token+"/unlock", map[string]any{"pin": "2468"}).
		AssertRedirect("/c/" + link.Token)
	guest.Get("/c/"+link.Token).AssertOK().
		AssertInertia("Catalog/Show").
		AssertProp("locked", false).
		AssertProp("products.0.name", s.products[0].Name)

	// An update without a PIN keeps it; clear_pin removes it and the link
	// then opens without unlock.
	keepForm := s.form()
	s.repClient().PutJSON(fmt.Sprintf("%s/%d", links, link.ID), keepForm).AssertRedirect(links)
	kept, err := model.Find[models.CatalogLink](s.client.Context(), link.ID)
	if err != nil {
		t.Fatal(err)
	}
	if kept.PinHash == nil {
		t.Fatal("update without a PIN must keep the current PIN")
	}
	clearForm := s.form()
	clearForm["clear_pin"] = true
	s.repClient().PutJSON(fmt.Sprintf("%s/%d", links, link.ID), clearForm).AssertRedirect(links)
	updated, err := model.Find[models.CatalogLink](s.client.Context(), link.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.PinHash != nil {
		t.Fatal("cleared PIN must be stored as null")
	}
	guest.Get("/c/"+link.Token).AssertInertia("Catalog/Show").
		AssertProp("locked", false).
		AssertProp("products.0.name", s.products[0].Name)
}

func TestUnavailableLinksReturnNotFound(t *testing.T) {
	s := newLinksSetup(t)
	past := time.Now().Add(-time.Hour)
	expired := s.createLink(t, func(link *models.CatalogLink) { link.ExpiresAt = &past })
	inactive := s.createLink(t, func(link *models.CatalogLink) { link.Active = false })
	revoked := s.createLink(t, nil)
	s.repClient().DeleteJSON(fmt.Sprintf("%s/links/%d", s.base, revoked.ID)).
		AssertRedirect(s.base + "/links")

	guest := s.client.NewBrowser()
	guest.Get("/c/" + expired.Token).AssertNotFound()
	guest.Get("/c/" + inactive.Token).AssertNotFound()
	guest.Get("/c/" + revoked.Token).AssertNotFound()
	guest.Get("/c/no-such-token").AssertNotFound()
	guest.PostJSON("/c/"+expired.Token+"/unlock", map[string]any{"pin": "1234"}).AssertNotFound()
}

func TestRepCanRevokeAndReactivateOwnLink(t *testing.T) {
	s := newLinksSetup(t)
	link := s.createLink(t, nil)
	links := s.base + "/links"
	rep := s.repClient()

	rep.DeleteJSON(fmt.Sprintf("%s/%d", links, link.ID)).AssertRedirect(links)
	// Revoking an already-revoked link still succeeds (redirects), like
	// the old load-then-update no-op did.
	rep.DeleteJSON(fmt.Sprintf("%s/%d", links, link.ID)).AssertRedirect(links)
	updated, err := model.Find[models.CatalogLink](s.client.Context(), link.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Active {
		t.Fatal("revoked link must be inactive")
	}
	s.client.NewBrowser().Get("/c/" + link.Token).AssertNotFound()

	form := s.form()
	form["scope"] = "full"
	form["product_ids"] = []int64{}
	form["title"] = "Catálogo Sur"
	rep.PutJSON(fmt.Sprintf("%s/%d", links, link.ID), form).AssertRedirect(links)
	updated, err = model.Find[models.CatalogLink](s.client.Context(), link.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.Active {
		t.Fatal("reactivated link must be active")
	}
	s.client.NewBrowser().Get("/c/" + link.Token).AssertOK()
}

// TestLinkRevokeRunsOneScopedUpdate pins the revoke path to a single
// catalog_links update: no route-load SELECT. Visibility (workspace, plus
// owner for reps) rides the UPDATE's WHERE, and 0 rows still answers 404
// (pinned by TestRepCreatesCuratedLinkAndOnlyOwnerManagesIt).
func TestLinkRevokeRunsOneScopedUpdate(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	workspace := client.Create(factories.Workspace)
	repMember := client.Create(factories.WorkspaceMember.Recycle(workspace))
	list := client.Create(factories.PriceList.Recycle(workspace))
	link := models.CatalogLink{
		WorkspaceID: workspace.ID, CreatedByMemberID: repMember.ID, PriceListID: list.ID,
		Token: "revoke-count-token", Title: "Catálogo Sur", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(client.Context(), &link); err != nil {
		t.Fatal(err)
	}

	links := fmt.Sprintf("/admin/%d/links", workspace.ID)
	startCapture()
	client.ActingAs(repMember.User).WithoutRedirects().DeleteJSON(fmt.Sprintf("%s/%d", links, link.ID)).AssertRedirect(links)
	queries := stopCapture()

	if got := countTableSelects(queries, "catalog_links"); got != 0 {
		t.Errorf("revoke loaded catalog_links %d times, want 0\nqueries:\n%s", got, strings.Join(queries, "\n"))
	}
	if got := countTableUpdates(queries, "catalog_links"); got != 1 {
		t.Errorf("revoke updated catalog_links %d times, want 1\nqueries:\n%s", got, strings.Join(queries, "\n"))
	}
	stored, err := model.Find[models.CatalogLink](client.Context(), link.ID)
	if err != nil || stored.Active {
		t.Fatalf("stored = %+v, err %v, want revoked", stored, err)
	}
}

func TestLockedLinkWithoutLogoUsesFallbackOGImage(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(workspace))
	list := client.Create(factories.PriceList.Recycle(workspace))
	pinHash, err := hash.Make(ctx, "2468")
	if err != nil {
		t.Fatal(err)
	}
	link := models.CatalogLink{
		WorkspaceID: workspace.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
		Token: "locked-no-logo", Title: "Catálogo privado", ClientLabel: new("Secreto"),
		Scope: models.ScopeFull, Active: true, PinHash: &pinHash,
	}
	if err := model.Create(ctx, &link); err != nil {
		t.Fatal(err)
	}

	client.NewBrowser().Get("/c/"+link.Token).AssertOK().
		AssertInertia("Catalog/Show").
		AssertProp("locked", true).
		AssertPropMissing("link.client_label").
		AssertTitle("Catálogo privado · Laravel").
		AssertMeta("og:title", "Catálogo privado · Laravel").
		AssertMeta("og:description", workspace.Name+" · Catálogo mayorista privado").
		AssertMeta("og:image", "http://example.com/og-default.png")
}

func TestExpiredLinkEditCanKeepItsExpiry(t *testing.T) {
	s := newLinksSetup(t)
	past := time.Now().Add(-2 * time.Hour).Truncate(time.Minute)
	link := s.createLink(t, func(link *models.CatalogLink) { link.ExpiresAt = &past })
	links := s.base + "/links"
	rep := s.repClient()

	form := s.form()
	form["scope"] = "full"
	form["product_ids"] = []int64{}
	form["title"] = "Renombrado"
	form["expires_at"] = past.Format(time.RFC3339)
	rep.PutJSON(fmt.Sprintf("%s/%d", links, link.ID), form).AssertRedirect(links)
	updated, err := model.Find[models.CatalogLink](s.client.Context(), link.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Title != "Renombrado" {
		t.Fatalf("title = %q, want Renombrado", updated.Title)
	}

	form["expires_at"] = past.Add(-time.Hour).Format(time.RFC3339)
	rep.PutJSON(fmt.Sprintf("%s/%d", links, link.ID), form).AssertUnprocessable().AssertInvalid("expires_at")
}

func (s linksSetup) linkPicks(t *testing.T, linkID int64) []models.CatalogLinkProduct {
	t.Helper()
	picks, err := model.Query[models.CatalogLinkProduct]().
		WhereEq("catalog_link_id", linkID).OrderBy("sort_order").OrderBy("id").Get(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	return picks
}

func (s linksSetup) assertPicks(t *testing.T, linkID int64, wantIDs []int64) {
	t.Helper()
	picks := s.linkPicks(t, linkID)
	if len(picks) != len(wantIDs) {
		t.Fatalf("picks = %d rows (%v), want %d", len(picks), picks, len(wantIDs))
	}
	for order, pick := range picks {
		if pick.ProductID != wantIDs[order] || pick.SortOrder != int64(order) || pick.WorkspaceID != s.workspace.ID {
			t.Fatalf("pick %d = %+v, want product %d order %d in workspace %d", order, pick, wantIDs[order], order, s.workspace.ID)
		}
	}
}

func TestCuratedLinkUpdateReplacesPicksInOrder(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	links := s.base + "/links"
	rep := s.repClient()

	extra := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.SKU = "SKU-EXTRA"
		p.Name = "Producto extra"
	})

	rep.PostJSON(links, s.form()).AssertRedirect(links)
	link, err := model.Query[models.CatalogLink]().WhereEq("workspace_id", s.workspace.ID).Sole(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.assertPicks(t, link.ID, s.productIDs())

	ids := s.productIDs()
	// Reordered update: extra first, then the tail reversed; the first
	// product is removed. Duplicates collapse to their first occurrence
	// and non-positive ids are dropped, as before.
	form := s.form()
	form["product_ids"] = []int64{extra.ID, ids[5], ids[5], 0, ids[4], ids[3], ids[2], ids[1], -7}
	rep.PutJSON(fmt.Sprintf("%s/%d", links, link.ID), form).AssertRedirect(links)
	s.assertPicks(t, link.ID, []int64{extra.ID, ids[5], ids[4], ids[3], ids[2], ids[1]})
}

func TestCuratedLinkUpdateValidatesPicks(t *testing.T) {
	s := newLinksSetup(t)
	links := s.base + "/links"
	rep := s.repClient()

	rep.PostJSON(links, s.form()).AssertRedirect(links)
	link, err := model.Query[models.CatalogLink]().WhereEq("workspace_id", s.workspace.ID).Sole(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("%s/%d", links, link.ID)
	ids := s.productIDs()

	foreign := s.client.Create(factories.Product)
	form := s.form()
	form["product_ids"] = append(append([]int64{}, ids[:5]...), foreign.ID)
	rep.PutJSON(path, form).AssertUnprocessable().AssertInvalid("product_ids")

	inactive := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.Active = false
	})
	form = s.form()
	form["product_ids"] = append(append([]int64{}, ids[:4]...), inactive.ID, ids[5])
	rep.PutJSON(path, form).AssertUnprocessable().AssertInvalid("product_ids")

	// Duplicates do not count toward the 5 minimum after collapsing.
	form = s.form()
	form["product_ids"] = []int64{ids[0], ids[0], ids[1], ids[1], ids[2]}
	rep.PutJSON(path, form).AssertUnprocessable().AssertInvalid("product_ids")

	// More than 20 distinct picks is rejected.
	many := make([]int64, 0, 21)
	for i := range 21 {
		product := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
			p.SKU = fmt.Sprintf("SKU-MANY-%02d", i)
			p.Name = fmt.Sprintf("Producto many %d", i)
		})
		many = append(many, product.ID)
	}
	form = s.form()
	form["product_ids"] = many
	rep.PutJSON(path, form).AssertUnprocessable().AssertInvalid("product_ids")

	// Rejected updates leave the stored picks untouched.
	s.assertPicks(t, link.ID, ids)

	// Another rep still gets a 404 and cannot change the picks.
	other := s.client.ActingAs(s.otherRep.User)
	other.PutJSON(path, s.form()).AssertNotFound()
	s.assertPicks(t, link.ID, ids)
}

func TestLinkScopeSwitchReplacesPicks(t *testing.T) {
	s := newLinksSetup(t)
	links := s.base + "/links"
	rep := s.repClient()

	rep.PostJSON(links, s.form()).AssertRedirect(links)
	link, err := model.Query[models.CatalogLink]().WhereEq("workspace_id", s.workspace.ID).Sole(s.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("%s/%d", links, link.ID)
	s.assertPicks(t, link.ID, s.productIDs())

	form := s.form()
	form["scope"] = "full"
	form["product_ids"] = []int64{}
	rep.PutJSON(path, form).AssertRedirect(links)
	s.assertPicks(t, link.ID, nil)

	rep.PutJSON(path, s.form()).AssertRedirect(links)
	s.assertPicks(t, link.ID, s.productIDs())
}

// Without a workspace logo, og:image falls back to the first offered
// product that has a photo, and to /og-default.png when none do.
func TestPublicCatalogOGImageFallsBackToFirstProductWithPhoto(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(workspace))
	list := client.Create(factories.PriceList.Recycle(workspace))
	first := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
		p.SKU = "SKU-FIRST"
		p.SortOrder = 0
	})
	second := client.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
		p.SKU = "SKU-SECOND"
		p.SortOrder = 1
	})
	link := models.CatalogLink{
		WorkspaceID: workspace.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
		Token: "og-fallback-link", Title: "Catálogo Sur", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		t.Fatal(err)
	}

	guest := client.NewBrowser()
	guest.Get("/c/og-fallback-link").AssertOK().
		AssertInertia("Catalog/Show").
		AssertProp("products.0.thumb_url", nil).
		AssertMeta("og:image", "http://example.com/og-default.png")

	if err := model.Create(ctx, &models.ProductImage{
		WorkspaceID: workspace.ID, ProductID: second.ID, StoragePath: "products/second.jpg",
	}); err != nil {
		t.Fatal(err)
	}
	guest.Get("/c/og-fallback-link").AssertOK().
		AssertInertia("Catalog/Show").
		AssertProp("products.0.id", first.ID).
		AssertProp("products.0.thumb_url", nil).
		AssertProp("products.1.id", second.ID).
		AssertMeta("og:image", "http://example.com/storage/products/second.jpg")
}

func TestBuyersReceiveOnlyTheFieldsTheirPageShows(t *testing.T) {
	s := newLinksSetup(t)
	link := s.createLink(t, func(link *models.CatalogLink) { link.ClientLabel = new("Secreto") })

	page := s.client.NewBrowser().Get("/c/" + link.Token).AssertOK().AssertInertia("Catalog/Show").
		AssertPropMissing("price_list")
	for prop, want := range map[string][]string{
		"workspace": {"name", "slug"},
		"link":      {"scope", "title", "token"},
	} {
		if got := slices.Sorted(maps.Keys(page.Prop[map[string]any](prop))); !slices.Equal(got, want) {
			t.Errorf("buyers receive %s fields %v, want only %v", prop, got, want)
		}
	}
}
