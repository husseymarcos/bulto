package feature_test

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/storage"

	"app/database/factories"
	"app/models"
	"app/services"
)

func gunzipBody(t *testing.T, body string) string {
	t.Helper()
	r, err := gzip.NewReader(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestCatalogPageIsTheSameCompressedOrNot(t *testing.T) {
	s := newLinksSetup(t)
	// Text that would break the page if it were not escaped, or that looks
	// like the placeholder the cached products replace.
	if _, err := db.Table("products").WhereEq("id", s.products[0].ID).Update(s.client.Context(), db.Values{
		"name": `</script><b>"chunk:ABC" & ñandú`,
	}); err != nil {
		t.Fatal(err)
	}
	url := "/c/" + s.createLink(t, nil).Token
	guest := s.client.NewBrowser()
	guest.Get(url).AssertOK()

	plain := guest.Get(url).AssertOK().AssertProp("products.0.name", `</script><b>"chunk:ABC" & ñandú`)
	if strings.Contains(plain.Body, "</script><b>") {
		t.Fatal("product name reached the page unescaped")
	}
	zipped := guest.WithHeader("Accept-Encoding", "gzip, br").Get(url).AssertOK()
	if got := zipped.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if !strings.Contains(strings.Join(zipped.Header.Values("Vary"), ","), "Accept-Encoding") {
		t.Fatalf("Vary = %q, want Accept-Encoding", zipped.Header.Values("Vary"))
	}
	if gunzipBody(t, zipped.Body) != plain.Body {
		t.Fatal("compressed page differs from the plain one")
	}
}

func TestCatalogAnswersInertiaVisitsWithItsProducts(t *testing.T) {
	s := newLinksSetup(t)
	url := "/c/" + s.createLink(t, nil).Token
	guest := s.client.NewBrowser()
	type page struct {
		Version string                     `json:"version"`
		Props   map[string]json.RawMessage `json:"props"`
	}
	read := func(body string) page {
		t.Helper()
		var p page
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatalf("%v in %.200s", err, body)
		}
		return p
	}
	html := guest.Get(url).AssertOK().Body
	_, rest, _ := strings.Cut(html, `type="application/json">`)
	encoded, _, _ := strings.Cut(rest, "</script>")
	first := read(encoded)

	visit := guest.WithHeader("X-Inertia", "true").WithHeader("X-Inertia-Version", first.Version)
	full := read(visit.Get(url).AssertOK().Body)
	if string(full.Props["products"]) != string(first.Props["products"]) {
		t.Fatalf("products = %.200s, want those of the first page", full.Props["products"])
	}
	partial := read(visit.WithHeader("X-Inertia-Partial-Component", "Catalog/Show").
		WithHeader("X-Inertia-Partial-Data", "currency").Get(url).AssertOK().Body)
	if _, sent := partial.Props["products"]; sent || partial.Props["currency"] == nil {
		t.Fatalf("partial reload props = %v, want currency and no products", partial.Props)
	}
}

func TestPriceBookIsCachedPerListAndFollowsPriceChanges(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	other := s.client.Create(factories.PriceList.Recycle(s.workspace), func(l *models.PriceList) { l.Name = "Otra" })
	tier := s.client.Create(factories.PackagingTier.Recycle(s.workspace).For("product", s.products[0]))
	for id, cents := range map[int64]int64{s.list.ID: 1000, other.ID: 700} {
		if err := db.Table("price_list_items").Insert(ctx, db.Values{
			"workspace_id": s.workspace.ID, "price_list_id": id, "packaging_tier_id": tier.ID,
			"unit_price_cents": cents,
		}); err != nil {
			t.Fatal(err)
		}
	}
	admin := s.client.ActingAs(s.admin.User)
	price := func(list int64, want string) {
		t.Helper()
		admin.Get(fmt.Sprintf("/admin/%d/price-book?price_list_id=%d", s.workspace.ID, list)).AssertOK().
			AssertProp("products.0.tiers.0.unit_price_cents", want)
	}
	price(s.list.ID, "1000")
	price(other.ID, "700")
	price(s.list.ID, "1000")
	if got := services.From(ctx).CatalogPages.Len(); got != 2 {
		t.Fatalf("cached pages = %d, want one per price list", got)
	}
	if _, err := db.Table("price_list_items").WhereEq("price_list_id", s.list.ID).
		Update(ctx, db.Values{"unit_price_cents": 1500}); err != nil {
		t.Fatal(err)
	}
	price(s.list.ID, "1500")
	price(other.ID, "700")
}

func TestUploadedImagesAreCachedForGood(t *testing.T) {
	s := newLinksSetup(t)
	const immutable = "public, max-age=31536000, immutable"
	for path, want := range map[string]string{
		"products/1/a.webp": immutable, "logos/1/a.webp": immutable, "other/a.webp": "",
	} {
		if err := storage.Use("public").Put(s.client.Context(), path, []byte("RIFF")); err != nil {
			t.Fatal(err)
		}
		if got := s.client.Get("/storage/" + path).AssertOK().Header.Get("Cache-Control"); got != want {
			t.Errorf("%s: Cache-Control = %q, want %q", path, got, want)
		}
	}
	// A photo that isn't there yet must not be remembered as missing.
	missing := s.client.Get("/storage/products/1/missing.webp").AssertNotFound()
	if got := missing.Header.Get("Cache-Control"); strings.Contains(got, "immutable") {
		t.Errorf("missing photo: Cache-Control = %q", got)
	}
}
