package feature_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andybalholm/brotli"
	"go.laravel.com/db"
	"go.laravel.com/storage"

	"app/database/factories"
	"app/internal/compress"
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

func unbrBody(t *testing.T, body string) string {
	t.Helper()
	out, err := io.ReadAll(brotli.NewReader(bytes.NewReader([]byte(body))))
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// Hashed Vite assets are encoded once and cached, so they get brotli when
// the client accepts it and byte-identical gzip otherwise.
func TestCachedAssetsServeBrotliToBrotliClients(t *testing.T) {
	s := newLinksSetup(t)
	var raw strings.Builder
	for i := range 300 {
		fmt.Fprintf(&raw, "function product%d(){return{name:\"Yerba mate %d\",price:%d}}\n", i, i, 4500+i)
	}
	dir := filepath.Join("..", "..", "public", "build", "assets")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "brotli-asset-test.js"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(raw.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		os.Remove(filepath.Join(dir, name))
		os.Remove(filepath.Join("..", "..", "public", "build", "assets"))
		os.Remove(filepath.Join("..", "..", "public", "build"))
	})
	url := "/build/assets/" + name

	wantGzip, err := compress.Gzip([]byte(raw.String()))
	if err != nil {
		t.Fatal(err)
	}

	zipped := s.client.WithHeader("Accept-Encoding", "gzip").Get(url).AssertOK()
	if got := zipped.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("gzip client: Content-Encoding = %q, want gzip", got)
	}
	if zipped.Body != string(wantGzip) {
		t.Fatal("gzip client did not get the byte-identical gzip asset")
	}

	brOnly := s.client.WithHeader("Accept-Encoding", "br").Get(url).AssertOK()
	if got := brOnly.Header.Get("Content-Encoding"); got != "br" {
		t.Fatalf("br client: Content-Encoding = %q, want br", got)
	}

	both := s.client.WithHeader("Accept-Encoding", "gzip, br").Get(url).AssertOK()
	if got := both.Header.Get("Content-Encoding"); got != "br" {
		t.Fatalf("gzip+br client: Content-Encoding = %q, want br", got)
	}
	if !strings.Contains(strings.Join(both.Header.Values("Vary"), ","), "Accept-Encoding") {
		t.Fatalf("Vary = %q, want Accept-Encoding", both.Header.Values("Vary"))
	}
	if got := both.Header.Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("Cache-Control = %q, want immutable", got)
	}
	if unbrBody(t, both.Body) != raw.String() {
		t.Fatal("brotli asset differs from the file on disk")
	}
	if len(both.Body) >= len(zipped.Body) {
		t.Fatalf("brotli asset = %d bytes, gzip = %d, want brotli smaller", len(both.Body), len(zipped.Body))
	}

	// br refused with q=0 falls back to the unchanged gzip bytes.
	refused := s.client.WithHeader("Accept-Encoding", "br;q=0, gzip").Get(url).AssertOK()
	if got := refused.Header.Get("Content-Encoding"); got != "gzip" || refused.Body != string(wantGzip) {
		t.Fatalf("br;q=0 client: Content-Encoding = %q, want the gzip asset", got)
	}

	plain := s.client.Get(url).AssertOK()
	if got := plain.Header.Get("Content-Encoding"); got != "" || plain.Body != raw.String() {
		t.Fatalf("no Accept-Encoding: Content-Encoding = %q, want the raw asset", got)
	}

	head := s.client.WithHeader("Accept-Encoding", "br").Head(url).AssertOK()
	if got := head.Header.Get("Content-Encoding"); got != "br" || head.Body != "" {
		t.Fatalf("HEAD br: Content-Encoding = %q body = %q, want br headers and no body", got, head.Body)
	}

	ranged := s.client.WithHeader("Accept-Encoding", "gzip, br").WithHeader("Range", "bytes=0-99").Get(url)
	if got := ranged.Header.Get("Content-Encoding"); got == "br" {
		t.Fatal("Range request got the cached brotli asset")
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
