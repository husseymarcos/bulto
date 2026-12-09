package feature_test

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestFactoriesKeepEveryRowInOneWorkspace(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)

	item := client.Create(factories.PriceListItem.Recycle(workspace))
	quote := client.Create(factories.QuoteRequest.Recycle(workspace))
	event := client.Create(factories.CatalogEvent.Recycle(workspace))
	linkProduct := client.Create(factories.CatalogLinkProduct.Recycle(workspace))
	image := client.Create(factories.ProductImage.Recycle(workspace))

	for name, id := range map[string]int64{
		"price list item":      item.WorkspaceID,
		"price list":           item.PriceList.WorkspaceID,
		"packaging tier":       item.PackagingTier.WorkspaceID,
		"quote request":        quote.WorkspaceID,
		"catalog event":        event.WorkspaceID,
		"catalog link product": linkProduct.WorkspaceID,
		"product image":        image.WorkspaceID,
	} {
		if id != workspace.ID {
			t.Errorf("%s workspace_id = %d, want %d", name, id, workspace.ID)
		}
	}
	if quote.RepMemberID != quote.CatalogLink.CreatedByMemberID {
		t.Errorf("quote rep_member_id = %d, want the link creator %d", quote.RepMemberID, quote.CatalogLink.CreatedByMemberID)
	}
}

func TestTheDatabaseRejectsReferencesAcrossWorkspaces(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	product := client.Create(factories.Product)
	otherCategory := client.Create(factories.Category)
	otherPriceList := client.Create(factories.PriceList)
	rep := client.Create(factories.WorkspaceMember, func(m *models.WorkspaceMember) { m.WorkspaceID = product.WorkspaceID })

	cases := map[string]func() error{
		"product in another workspace's category": func() error {
			return model.Create(ctx, &models.Product{
				WorkspaceID: product.WorkspaceID, CategoryID: &otherCategory.ID, SKU: "X-1", Name: "X", StockStatus: models.InStock,
			})
		},
		"link priced from another workspace's list": func() error {
			return model.Create(ctx, &models.CatalogLink{
				WorkspaceID: product.WorkspaceID, CreatedByMemberID: rep.ID, PriceListID: otherPriceList.ID,
				Token: "cross-workspace-token", Title: "X", Scope: models.ScopeFull,
			})
		},
		"tier of another workspace's product": func() error {
			return model.Create(ctx, &models.PackagingTier{
				WorkspaceID: otherCategory.WorkspaceID, ProductID: product.ID, Label: "Caja x12", UnitsPerPack: 12, MinPacks: 1,
			})
		},
	}
	for name, create := range cases {
		t.Run(name, func(t *testing.T) {
			if err := create(); db.FailureOf(err) != db.ForeignKeyViolation {
				t.Fatalf("Create error = %v, want a foreign key violation", err)
			}
		})
	}
}

func TestPricesAreStoredAsExactInt64Cents(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	price := int64(math.MaxInt32) * 1000

	item := client.Create(factories.PriceListItem.Recycle(workspace), func(i *models.PriceListItem) { i.UnitPriceCents = price })

	stored, err := model.Query[models.PriceListItem]().Find(client.Context(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.UnitPriceCents != price {
		t.Fatalf("unit_price_cents = %d, want %d", stored.UnitPriceCents, price)
	}

	negative := models.PriceListItem{
		WorkspaceID: workspace.ID, PriceListID: item.PriceListID, PackagingTierID: client.Create(factories.PackagingTier.Recycle(workspace)).ID,
		UnitPriceCents: -1,
	}
	if err := model.Create(client.Context(), &negative); err == nil {
		t.Fatal("a negative unit_price_cents was stored")
	}
}

func TestAWorkspaceHasOnlyOneDefaultPriceList(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	isDefault := func(p *models.PriceList) { p.WorkspaceID = workspace.ID; p.IsDefault = true }

	client.Create(factories.PriceList, isDefault)
	second := factories.PriceList.Make(client.Context(), isDefault)
	if err := model.Create(client.Context(), &second); err == nil {
		t.Fatal("a second default price list was stored")
	}

	other := client.Create(factories.Workspace)
	client.Create(factories.PriceList, isDefault, func(p *models.PriceList) { p.WorkspaceID = other.ID })
}

func TestQuoteItemsRoundTripAndPinHashStaysPrivate(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	items := []models.QuoteItem{{SKU: "MAT-12", Name: "Mate", TierLabel: "Caja x12", UnitsPerPack: 12, Packs: 3, UnitPriceCents: 150_00, LineTotalCents: 5400_00}}

	quote := client.Create(factories.QuoteRequest.Recycle(workspace), func(q *models.QuoteRequest) {
		q.Items.V = items
		q.TotalCents = 5400_00
	})
	stored, err := model.Query[models.QuoteRequest]().Find(client.Context(), quote.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Items.V) != 1 || stored.Items.V[0] != items[0] || stored.TotalCents != 5400_00 {
		t.Fatalf("stored quote = %+v, want items %+v", stored, items)
	}

	link := client.Create(factories.CatalogLink.Recycle(workspace), func(l *models.CatalogLink) { l.PinHash = new("secret-hash") })
	encoded, err := json.Marshal(link)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "secret-hash") {
		t.Fatalf("catalog link JSON leaks its pin hash: %s", encoded)
	}
}

// Each check returns the HTTP status a handler would answer with: 200 when
// allowed, or the denial's status.
func status(t *testing.T, client *laraveltest.Client, user models.User, ability auth.Ability[models.User]) int {
	t.Helper()
	err := ability(client.Context(), &user)
	if err == nil {
		return http.StatusOK
	}
	var denial *auth.Denial
	if !errors.As(err, &denial) {
		t.Fatalf("ability failed: %v", err)
	}

	return denial.Status
}

func TestPoliciesIsolateWorkspacesAndSeparateAdminsFromReps(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	member := func(states ...func(*models.WorkspaceMember)) models.WorkspaceMember {
		return client.Create(factories.WorkspaceMember.For("workspace", workspace), states...)
	}
	adminMember := member(func(m *models.WorkspaceMember) { m.Role = models.RoleAdmin })
	repMember := member()
	otherRepMember := member()
	inactiveAdmin := member(func(m *models.WorkspaceMember) { m.Role = models.RoleAdmin; m.Active = false })
	outsider := client.Create(factories.WorkspaceMember, func(m *models.WorkspaceMember) { m.Role = models.RoleAdmin })

	category := client.Create(factories.Category.For("workspace", workspace))
	product := client.Create(factories.Product.For("workspace", workspace))
	tier := client.Create(factories.PackagingTier.For("product", product))
	image := client.Create(factories.ProductImage.For("product", product))
	priceList := client.Create(factories.PriceList.For("workspace", workspace))
	item := client.Create(factories.PriceListItem.For("price_list", priceList).For("packaging_tier", tier))
	repLink := client.Create(factories.CatalogLink.For("created_by_member", repMember).For("price_list", priceList))
	repQuote := client.Create(factories.QuoteRequest.For("catalog_link", repLink))

	const ok, forbidden, notFound = http.StatusOK, http.StatusForbidden, http.StatusNotFound
	abilities := []struct {
		name                                     string
		ability                                  auth.Ability[models.User]
		admin, rep, otherRep, inactive, outsider int
	}{
		{"view workspace", models.ViewWorkspace(&workspace), ok, ok, ok, notFound, notFound},
		{"update workspace", models.UpdateWorkspace(&workspace), ok, forbidden, forbidden, notFound, notFound},
		{"view own membership", models.ViewWorkspaceMember(&repMember), ok, ok, notFound, notFound, notFound},
		{"add member", models.CreateWorkspaceMember(&workspace), ok, forbidden, forbidden, notFound, notFound},
		{"update member", models.UpdateWorkspaceMember(&repMember), ok, forbidden, forbidden, notFound, notFound},
		{"remove member", models.DeleteWorkspaceMember(&repMember), ok, forbidden, forbidden, notFound, notFound},
		{"view category", models.ViewCategory(&category), ok, ok, ok, notFound, notFound},
		{"create category", models.CreateCategory(&workspace), ok, forbidden, forbidden, notFound, notFound},
		{"update category", models.UpdateCategory(&category), ok, forbidden, forbidden, notFound, notFound},
		{"delete category", models.DeleteCategory(&category), ok, forbidden, forbidden, notFound, notFound},
		{"view product", models.ViewProduct(&product), ok, ok, ok, notFound, notFound},
		{"create product", models.CreateProduct(&workspace), ok, forbidden, forbidden, notFound, notFound},
		{"update product", models.UpdateProduct(&product), ok, forbidden, forbidden, notFound, notFound},
		{"delete product", models.DeleteProduct(&product), ok, forbidden, forbidden, notFound, notFound},
		{"manage product image", models.ManageProductImage(&image), ok, forbidden, forbidden, notFound, notFound},
		{"manage packaging tier", models.ManagePackagingTier(&tier), ok, forbidden, forbidden, notFound, notFound},
		{"view price list", models.ViewPriceList(&priceList), ok, ok, ok, notFound, notFound},
		{"create price list", models.CreatePriceList(&workspace), ok, forbidden, forbidden, notFound, notFound},
		{"update price list", models.UpdatePriceList(&priceList), ok, forbidden, forbidden, notFound, notFound},
		{"delete price list", models.DeletePriceList(&priceList), ok, forbidden, forbidden, notFound, notFound},
		{"set a price", models.ManagePriceListItem(&item), ok, forbidden, forbidden, notFound, notFound},
		{"create link", models.CreateCatalogLink(&workspace), ok, ok, ok, notFound, notFound},
		{"view rep's link", models.ViewCatalogLink(&repLink), ok, ok, notFound, notFound, notFound},
		{"update rep's link", models.UpdateCatalogLink(&repLink), ok, ok, notFound, notFound, notFound},
		{"delete rep's link", models.DeleteCatalogLink(&repLink), ok, ok, notFound, notFound, notFound},
		{"view rep's quote", models.ViewQuoteRequest(&repQuote), ok, ok, notFound, notFound, notFound},
		{"update rep's quote", models.UpdateQuoteRequest(&repQuote), ok, ok, notFound, notFound, notFound},
	}

	users := []struct {
		name   string
		member models.WorkspaceMember
		want   func(int, int, int, int, int) int
	}{
		{"admin", adminMember, func(a, _, _, _, _ int) int { return a }},
		{"rep", repMember, func(_, r, _, _, _ int) int { return r }},
		{"other rep", otherRepMember, func(_, _, o, _, _ int) int { return o }},
		{"inactive admin", inactiveAdmin, func(_, _, _, i, _ int) int { return i }},
		{"admin of another workspace", outsider, func(_, _, _, _, x int) int { return x }},
	}

	for _, a := range abilities {
		for _, u := range users {
			want := u.want(a.admin, a.rep, a.otherRep, a.inactive, a.outsider)
			if got := status(t, client, *u.member.User, a.ability); got != want {
				t.Errorf("%s as %s: status %d, want %d", a.name, u.name, got, want)
			}
		}
	}
}

func TestRepsSeeOnlyTheirOwnLinksAndQuotes(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.For("workspace", workspace).State(factories.Admin))
	rep := client.Create(factories.WorkspaceMember.For("workspace", workspace))
	otherRep := client.Create(factories.WorkspaceMember.For("workspace", workspace))

	repLink := client.Create(factories.CatalogLink.Recycle(workspace).For("created_by_member", rep))
	otherLink := client.Create(factories.CatalogLink.Recycle(workspace).For("created_by_member", otherRep))
	client.Create(factories.CatalogLink.Recycle(client.Create(factories.Workspace)))
	repQuote := client.Create(factories.QuoteRequest.For("catalog_link", repLink))
	client.Create(factories.QuoteRequest.For("catalog_link", otherLink))

	repLinks, err := model.Query[models.CatalogLink]().Scope(models.CatalogLinksVisibleTo(rep)).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(repLinks) != 1 || repLinks[0].ID != repLink.ID {
		t.Errorf("rep sees links %v, want only %d", model.Keys(repLinks), repLink.ID)
	}
	adminLinks, err := model.Query[models.CatalogLink]().Scope(models.CatalogLinksVisibleTo(admin)).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(adminLinks) != 2 {
		t.Errorf("admin sees %d links, want the workspace's 2", len(adminLinks))
	}

	repQuotes, err := model.Query[models.QuoteRequest]().Scope(models.QuoteRequestsVisibleTo(rep)).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(repQuotes) != 1 || repQuotes[0].ID != repQuote.ID {
		t.Errorf("rep sees quotes %v, want only %d", model.Keys(repQuotes), repQuote.ID)
	}
	adminQuotes, err := model.Query[models.QuoteRequest]().Scope(models.QuoteRequestsVisibleTo(admin)).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(adminQuotes) != 2 {
		t.Errorf("admin sees %d quotes, want 2", len(adminQuotes))
	}
}
