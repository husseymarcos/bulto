package feature_test

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"

	"app/database/factories"
	"app/models"
	"app/productimages"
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

// TestWorkspaceAccessMatrix walks every workspace resource as each kind of
// actor: admins may do everything, reps only their own links and quotes,
// other reps and outsiders see 404 for records that are not theirs.
func TestWorkspaceAccessMatrix(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	member := func(states ...func(*models.WorkspaceMember)) models.WorkspaceMember {
		return client.Create(factories.WorkspaceMember.For("workspace", workspace), states...)
	}
	admin := member(func(m *models.WorkspaceMember) { m.Role = models.RoleAdmin })
	rep := member()
	otherRep := member()
	inactiveAdmin := member(func(m *models.WorkspaceMember) { m.Role = models.RoleAdmin; m.Active = false })
	outsider := client.Create(factories.WorkspaceMember.State(factories.Admin))

	priceList := client.Create(factories.PriceList.For("workspace", workspace))
	repLink := client.Create(factories.CatalogLink.For("created_by_member", rep).For("price_list", priceList))
	client.Create(factories.QuoteRequest.For("catalog_link", repLink))
	repQuote, err := model.Query[models.QuoteRequest]().WhereEq("catalog_link_id", repLink.ID).Sole(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	base := fmt.Sprintf("/admin/%d", workspace.ID)
	const ok, forbidden, notFound = http.StatusOK, http.StatusForbidden, http.StatusNotFound
	resources := []struct {
		name                                     string
		url                                      string
		admin, rep, otherRep, inactive, outsider int
	}{
		{"dashboard", base, ok, ok, ok, notFound, notFound},
		{"products", base + "/products", ok, forbidden, forbidden, notFound, notFound},
		{"categories", base + "/categories", ok, forbidden, forbidden, notFound, notFound},
		{"price lists", base + "/price-lists", ok, forbidden, forbidden, notFound, notFound},
		{"prices", fmt.Sprintf("%s/price-lists/%d/prices", base, priceList.ID), ok, forbidden, forbidden, notFound, notFound},
		{"members", base + "/members", ok, forbidden, forbidden, notFound, notFound},
		{"brand", base + "/brand", ok, forbidden, forbidden, notFound, notFound},
		{"clients", base + "/clients", ok, forbidden, forbidden, notFound, notFound},
		{"company", base + "/company", ok, forbidden, forbidden, notFound, notFound},
		{"imports", base + "/imports", ok, forbidden, forbidden, notFound, notFound},
		{"price book", base + "/price-book", ok, ok, ok, notFound, notFound},
		{"links", base + "/links", ok, ok, ok, notFound, notFound},
		{"own link edit", fmt.Sprintf("%s/links/%d/edit", base, repLink.ID), ok, ok, notFound, notFound, notFound},
		{"quotes", base + "/quotes", ok, ok, ok, notFound, notFound},
		{"analytics", base + "/analytics", ok, ok, ok, notFound, notFound},
	}

	actors := []struct {
		name   string
		user   models.User
		status func(int, int, int, int, int) int
	}{
		{"admin", *admin.User, func(a, _, _, _, _ int) int { return a }},
		{"rep", *rep.User, func(_, r, _, _, _ int) int { return r }},
		{"other rep", *otherRep.User, func(_, _, o, _, _ int) int { return o }},
		{"inactive admin", *inactiveAdmin.User, func(_, _, _, i, _ int) int { return i }},
		{"admin of another workspace", *outsider.User, func(_, _, _, _, x int) int { return x }},
	}

	for _, resource := range resources {
		for _, actor := range actors {
			want := actor.status(resource.admin, resource.rep, resource.otherRep, resource.inactive, resource.outsider)
			response := client.ActingAs(&actor.user).Get(resource.url)
			if got := response.Status; got != want {
				t.Errorf("%s as %s: status %d, want %d", resource.name, actor.name, got, want)
			}
		}
	}

	// Writes past the admin gate reach validation (422) for admins and are
	// refused before it for everyone else.
	for _, actor := range actors {
		want := map[string]int{
			"admin": http.StatusUnprocessableEntity, "rep": forbidden, "other rep": forbidden,
			"inactive admin": notFound, "admin of another workspace": notFound,
		}[actor.name]
		if got := client.ActingAs(&actor.user).PostJSON(base+"/categories", map[string]any{}).Status; got != want {
			t.Errorf("create category as %s: status %d, want %d", actor.name, got, want)
		}
	}

	// A rep updates only their own quotes; other reps and outsiders get 404.
	quoteURL := fmt.Sprintf("%s/quotes/%d", base, repQuote.ID)
	for name, user := range map[string]models.User{
		"admin": *admin.User, "rep": *rep.User, "other rep": *otherRep.User, "outsider": *outsider.User,
	} {
		want := http.StatusOK
		if name == "other rep" || name == "outsider" {
			want = notFound
		}
		if got := client.ActingAs(&user).PutJSON(quoteURL, map[string]any{"status": "contacted"}).Status; got != want {
			t.Errorf("update quote as %s: status %d, want %d", name, got, want)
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

func TestProductUpdateRemovesItsOwnPhotoOnly(t *testing.T) {
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.For("workspace", workspace).State(factories.Admin))
	product := client.Create(factories.Product.For("workspace", workspace))
	otherProduct := client.Create(factories.Product.For("workspace", workspace))
	image := client.Create(factories.ProductImage.For("product", product))
	otherImage := client.Create(factories.ProductImage.For("product", otherProduct))

	products := fmt.Sprintf("/admin/%d/products", workspace.ID)
	form := map[string]any{
		"name": product.Name, "stock_status": "in_stock", "active": true,
		"tiers": []map[string]any{{"id": 0, "label": "Unidad", "units_per_pack": 1, "min_packs": 1}},
	}
	adminClient := client.ActingAs(admin.User)
	adminClient.PutJSON(fmt.Sprintf("%s/%d", products, product.ID), form).AssertRedirect(products)
	if _, err := model.Find[models.ProductImage](client.Context(), image.ID); err != nil {
		t.Fatalf("saving without touching the photo lost it: %v", err)
	}
	form["remove_image_id"] = otherImage.ID
	adminClient.PutJSON(fmt.Sprintf("%s/%d", products, product.ID), form).AssertRedirect(products)
	form["remove_image_id"] = image.ID
	adminClient.PutJSON(fmt.Sprintf("%s/%d", products, product.ID), form).AssertRedirect(products)
	if _, err := model.Find[models.ProductImage](client.Context(), image.ID); !db.IsNotFound(err) {
		t.Fatalf("photo still exists after removing it: %v", err)
	}
	if _, err := model.Find[models.ProductImage](client.Context(), otherImage.ID); err != nil {
		t.Fatalf("another product's photo was deleted: %v", err)
	}
}

// Deleting a product removes its photo rows (cascade) and every
// stored file, including the generated WebP variants.
func TestProductDestroyRemovesStoredImageFiles(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.For("workspace", workspace).State(factories.Admin))
	product := client.Create(factories.Product.For("workspace", workspace))
	image := client.Create(factories.ProductImage.For("product", product), func(i *models.ProductImage) {
		i.StoragePath = fmt.Sprintf("products/%d/photo.jpg", product.ID)
	})
	paths := []string{
		image.StoragePath,
		productimages.ThumbPath(image),
	}
	for _, p := range paths {
		if err := storage.Use("public").Put(ctx, p, []byte("bytes")); err != nil {
			t.Fatal(err)
		}
	}

	base := fmt.Sprintf("/admin/%d", workspace.ID)
	client.ActingAs(admin.User).DeleteJSON(fmt.Sprintf("%s/products/%d", base, product.ID)).
		AssertRedirect(fmt.Sprintf("%s/products", base))

	if _, err := model.Find[models.Product](ctx, product.ID); !db.IsNotFound(err) {
		t.Fatalf("product still exists after destroy: %v", err)
	}
	if _, err := model.Find[models.ProductImage](ctx, image.ID); !db.IsNotFound(err) {
		t.Fatalf("image row still exists after product destroy: %v", err)
	}
	for _, p := range paths {
		exists, err := storage.Use("public").Exists(ctx, p)
		if err != nil || exists {
			t.Fatalf("file %s exists = %v, err %v, want deleted with the product", p, exists, err)
		}
	}
}
