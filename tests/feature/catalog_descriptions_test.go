package feature_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func setDescription(t *testing.T, s linksSetup, p models.Product, text *string) {
	t.Helper()
	if err := model.Update(s.client.Context(), &p, db.Values{"description": text}); err != nil {
		t.Fatal(err)
	}
}

type descriptionJSON struct {
	Description *string `json:"description"`
}

func getDescription(t *testing.T, body string) descriptionJSON {
	t.Helper()
	var got descriptionJSON
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("description JSON %q: %v", body, err)
	}
	return got
}

func getPairs(t *testing.T, body string) [][2]any {
	t.Helper()
	var got [][2]any
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("descriptions JSON %.200q: %v", body, err)
	}
	return got
}

// The buyer page ships no descriptions; sheets and searches fetch them
// from the dedicated endpoints, which only serve offered products to
// unlocked buyers.
func TestCatalogDescriptionsAreDeferredButFetchable(t *testing.T) {
	s := newLinksSetup(t)
	withText := "Tornillo autoperforante reforzado"
	setDescription(t, s, s.products[0], &withText)
	empty := ""
	setDescription(t, s, s.products[2], &empty)
	// products[1] keeps a nil description.
	inactive := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.SKU = "SKU-INACT"
		p.Active = false
		desc := "Descripción inactiva"
		p.Description = &desc
	})

	link := s.createLink(t, nil)
	base := "/c/" + link.Token
	guest := s.client.NewBrowser()

	page := guest.Get(base).AssertOK().
		AssertInertia("Catalog/Show").
		AssertProp("products.0.name", s.products[0].Name).
		AssertPropMissing("products.0.description")
	if strings.Contains(page.Body, withText) {
		t.Fatal("initial payload carries a product description")
	}

	one := guest.WithHeader("Accept", "application/json")
	got := getDescription(t, one.Get(fmt.Sprintf("%s/descriptions/%d", base, s.products[0].ID)).AssertOK().Body)
	if got.Description == nil || *got.Description != withText {
		t.Fatalf("single description = %+v, want %q", got.Description, withText)
	}
	if got := getDescription(t, one.Get(fmt.Sprintf("%s/descriptions/%d", base, s.products[1].ID)).AssertOK().Body); got.Description != nil {
		t.Fatalf("nil description answered %q, want null", *got.Description)
	}
	if got := getDescription(t, one.Get(fmt.Sprintf("%s/descriptions/%d", base, s.products[2].ID)).AssertOK().Body); got.Description == nil || *got.Description != "" {
		t.Fatalf("empty description answered %+v, want empty string", got.Description)
	}

	pairs := getPairs(t, one.Get(base+"/descriptions").AssertOK().Body)
	if len(pairs) != 1 || pairs[0][0] != float64(s.products[0].ID) || pairs[0][1] != withText {
		t.Fatalf("bulk descriptions = %v, want one pair for products[0]", pairs)
	}

	for _, id := range []int64{inactive.ID, 999_999} {
		one.Get(fmt.Sprintf("%s/descriptions/%d", base, id)).AssertNotFound()
	}
	foreign := s.client.Create(factories.Product)
	one.Get(fmt.Sprintf("%s/descriptions/%d", base, foreign.ID)).AssertNotFound()
	one.Get(base + "/descriptions/nope").AssertNotFound()
	one.Get("/c/no-such-token/descriptions").AssertNotFound()
	one.Get(fmt.Sprintf("/c/no-such-token/descriptions/%d", s.products[0].ID)).AssertNotFound()
}

func TestCatalogDescriptionsRespectCuratedPicksAndPin(t *testing.T) {
	s := newLinksSetup(t)
	withText := "Solo para seleccionados"
	setDescription(t, s, s.products[0], &withText)
	setDescription(t, s, s.products[1], &withText)

	curated := s.createLink(t, func(link *models.CatalogLink) { link.Scope = models.ScopeCurated })
	if err := model.Create(s.client.Context(), &models.CatalogLinkProduct{
		WorkspaceID: s.workspace.ID, CatalogLinkID: curated.ID, ProductID: s.products[1].ID, SortOrder: 0,
	}); err != nil {
		t.Fatal(err)
	}
	guest := s.client.NewBrowser()
	base := "/c/" + curated.Token
	one := guest.WithHeader("Accept", "application/json")

	pairs := getPairs(t, one.Get(base+"/descriptions").AssertOK().Body)
	if len(pairs) != 1 || pairs[0][0] != float64(s.products[1].ID) {
		t.Fatalf("curated bulk = %v, want only the picked product", pairs)
	}
	one.Get(fmt.Sprintf("%s/descriptions/%d", base, s.products[0].ID)).AssertNotFound()

	pinHash, err := hash.Make(s.client.Context(), "2468")
	if err != nil {
		t.Fatal(err)
	}
	pinned := s.createLink(t, func(link *models.CatalogLink) { link.PinHash = &pinHash })
	pinBase := "/c/" + pinned.Token
	lockedGuest := s.client.NewBrowser()
	pinGuest := lockedGuest.WithHeader("Accept", "application/json")

	// Locked buyers get nothing, on either endpoint.
	pinGuest.Get(pinBase + "/descriptions").AssertForbidden()
	pinGuest.Get(fmt.Sprintf("%s/descriptions/%d", pinBase, s.products[0].ID)).AssertForbidden()
	lockedPage := lockedGuest.Get(pinBase).AssertOK()
	if strings.Contains(lockedPage.Body, withText) {
		t.Fatal("locked page carries a description")
	}

	lockedGuest.PostJSON(pinBase+"/unlock", map[string]any{"pin": "2468"}).AssertRedirect(pinBase)
	pinGuest = lockedGuest.WithHeader("Accept", "application/json")
	pairs = getPairs(t, pinGuest.Get(pinBase+"/descriptions").AssertOK().Body)
	if len(pairs) != 2 {
		t.Fatalf("unlocked bulk = %v, want both described products", pairs)
	}
}

func TestCatalogDescriptionsOnEmptyCatalog(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws))
	link := models.CatalogLink{
		WorkspaceID: ws.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
		Token: "empty-catalog-token", Title: "Vacío", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(client.Context(), &link); err != nil {
		t.Fatal(err)
	}
	guest := client.NewBrowser().WithHeader("Accept", "application/json")
	body := guest.Get("/c/" + link.Token + "/descriptions").AssertOK().Body
	if strings.TrimSpace(body) != "[]" {
		t.Fatalf("empty catalog bulk = %q, want []", body)
	}
	guest.Get("/c/" + link.Token + "/descriptions/1").AssertNotFound()
}

// The folded statement must keep the sequential precedence: an
// unavailable (expired) link answers 404 ahead of the lock, and a
// locked buyer answers 403 ahead of a bad id or a not-offered product.
func TestCatalogDescriptionsPrecedenceCombos(t *testing.T) {
	s := newLinksSetup(t)
	pinHash, err := hash.Make(s.client.Context(), "2468")
	if err != nil {
		t.Fatal(err)
	}
	pinned := s.createLink(t, func(link *models.CatalogLink) { link.PinHash = &pinHash })
	past := time.Now().Add(-time.Hour)
	expired := s.createLink(t, func(link *models.CatalogLink) {
		link.PinHash = &pinHash
		link.ExpiresAt = &past
	})

	guest := s.client.NewBrowser().WithHeader("Accept", "application/json")

	guest.Get("/c/" + pinned.Token + "/descriptions/nope").AssertForbidden()
	guest.Get(fmt.Sprintf("/c/%s/descriptions/%d", pinned.Token, 999_999)).AssertForbidden()

	guest.Get("/c/" + expired.Token + "/descriptions").AssertNotFound()
	guest.Get(fmt.Sprintf("/c/%s/descriptions/%d", expired.Token, s.products[0].ID)).AssertNotFound()
	guest.Get("/c/" + expired.Token + "/descriptions/nope").AssertNotFound()
}

// Each fetch resolves the link and loads descriptions in one
// statement, where resolving and scanning used to take two trips.
func TestCatalogDescriptionsOneStatementPerFetch(t *testing.T) {
	client, stopCapture, startCapture := newClientWithQueryLog(t)
	workspace := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(workspace))
	list := client.Create(factories.PriceList.Recycle(workspace))
	product := client.Create(factories.Product.Recycle(workspace))
	text := "Descripción contada"
	if err := model.Update(client.Context(), &product, db.Values{"description": text}); err != nil {
		t.Fatal(err)
	}
	link := models.CatalogLink{
		WorkspaceID: workspace.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
		Token: "descriptions-one-statement", Title: "Catálogo", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(client.Context(), &link); err != nil {
		t.Fatal(err)
	}

	guest := client.NewBrowser().WithHeader("Accept", "application/json")
	for _, path := range []string{
		"/c/descriptions-one-statement/descriptions",
		fmt.Sprintf("/c/descriptions-one-statement/descriptions/%d", product.ID),
	} {
		startCapture()
		guest.Get(path).AssertOK()
		queries := stopCapture()
		if len(queries) != 1 {
			t.Errorf("%s ran %d queries, want 1:\n%s", path, len(queries), strings.Join(queries, "\n"))
		}
	}
}
