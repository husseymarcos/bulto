package feature_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/internal/compress"
	"app/models"
	"app/tests"
)

func seedCatalogProducts(b *testing.B, client *laraveltest.Client, productCount int) string {
	b.Helper()
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws))
	list := client.Create(factories.PriceList.Recycle(ws), func(pl *models.PriceList) {
		pl.Name = "Mayorista"
		pl.ShowPrices = true
	})

	const numCategories = 10
	categories := make([]models.Category, numCategories)
	for i := range numCategories {
		categories[i] = client.Create(factories.Category.Recycle(ws), func(c *models.Category) {
			c.Name = fmt.Sprintf("Categoría %02d", i+1)
			c.Slug = fmt.Sprintf("categoria-%02d", i+1)
			c.SortOrder = int64(i)
		})
	}

	now := time.Now().UTC()
	const chunkSize = 200
	for start := 0; start < productCount; start += chunkSize {
		end := min(start+chunkSize, productCount)
		n := end - start

		var prodSQL strings.Builder
		prodSQL.WriteString("insert into products (workspace_id, category_id, sku, name, description, stock_status, active, sort_order, created_at, updated_at) values ")
		prodArgs := make([]any, 0, n*10)
		for i := start; i < end; i++ {
			if i > start {
				prodSQL.WriteByte(',')
			}
			prodSQL.WriteString("(?,?,?,?,?,?,?,?,?,?)")
			catID := categories[i%numCategories].ID
			prodArgs = append(prodArgs,
				ws.ID, catID,
				fmt.Sprintf("SKU-%05d", i+1),
				fmt.Sprintf("Producto Mayorista %05d", i+1),
				fmt.Sprintf("Descripción detallada del producto %05d para venta por bulto.", i+1),
				string(models.InStock), true, int64(i), now, now,
			)
		}
		if _, err := db.Exec(ctx, prodSQL.String(), prodArgs...); err != nil {
			b.Fatal(err)
		}
	}

	products, err := model.Query[models.Product]().WhereEq("workspace_id", ws.ID).OrderBy("id").Get(ctx)
	if err != nil {
		b.Fatal(err)
	}

	for start := 0; start < len(products); start += chunkSize {
		end := min(start+chunkSize, len(products))

		var imgSQL strings.Builder
		imgSQL.WriteString("insert into product_images (workspace_id, product_id, storage_path, thumb_path, sort_order, created_at, updated_at) values ")
		imgArgs := make([]any, 0, (end-start)*7)

		var tierSQL strings.Builder
		tierSQL.WriteString("insert into packaging_tiers (workspace_id, product_id, label, units_per_pack, min_packs, sort_order, created_at, updated_at) values ")
		tierArgs := make([]any, 0, (end-start)*2*8)

		for i := start; i < end; i++ {
			p := products[i]
			if i > start {
				imgSQL.WriteByte(',')
				tierSQL.WriteByte(',')
			}
			imgSQL.WriteString("(?,?,?,?,?,?,?)")
			imgArgs = append(imgArgs,
				ws.ID, p.ID,
				fmt.Sprintf("products/%d/orig.jpg", p.ID),
				fmt.Sprintf("products/%d/thumb.webp", p.ID),
				int64(0), now, now,
			)
			tierSQL.WriteString("(?,?,?,?,?,?,?,?),(?,?,?,?,?,?,?,?)")
			tierArgs = append(tierArgs,
				ws.ID, p.ID, "Unidad", int64(1), int64(1), int64(0), now, now,
				ws.ID, p.ID, "Caja x12", int64(12), int64(2), int64(1), now, now,
			)
		}
		if _, err := db.Exec(ctx, imgSQL.String(), imgArgs...); err != nil {
			b.Fatal(err)
		}
		if _, err := db.Exec(ctx, tierSQL.String(), tierArgs...); err != nil {
			b.Fatal(err)
		}
	}

	tiers, err := model.Query[models.PackagingTier]().WhereEq("workspace_id", ws.ID).OrderBy("id").Get(ctx)
	if err != nil {
		b.Fatal(err)
	}
	for start := 0; start < len(tiers); start += chunkSize {
		end := min(start+chunkSize, len(tiers))
		var priceSQL strings.Builder
		priceSQL.WriteString("insert into price_list_items (workspace_id, price_list_id, packaging_tier_id, unit_price_cents, created_at, updated_at) values ")
		priceArgs := make([]any, 0, (end-start)*6)
		for i := start; i < end; i++ {
			if i > start {
				priceSQL.WriteByte(',')
			}
			priceSQL.WriteString("(?,?,?,?,?,?)")
			cents := int64(1500 + (i%50)*100)
			priceArgs = append(priceArgs, ws.ID, list.ID, tiers[i].ID, cents, now, now)
		}
		if _, err := db.Exec(ctx, priceSQL.String(), priceArgs...); err != nil {
			b.Fatal(err)
		}
	}

	link := models.CatalogLink{
		WorkspaceID: ws.ID, CreatedByMemberID: rep.ID, PriceListID: list.ID,
		Token: fmt.Sprintf("bench-token-%d", productCount),
		Title: "Catálogo Mayorista", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		b.Fatal(err)
	}

	return link.Token
}

func BenchmarkPublicCatalogShow(b *testing.B) {
	for _, count := range []int{500, 2000} {
		b.Run(fmt.Sprintf("%d_products", count), func(b *testing.B) {
			client := tests.New(b)
			token := seedCatalogProducts(b, client, count)
			guest := client.NewBrowser().WithHeader("Accept-Encoding", "gzip")

			// Warm up once to verify 200 OK and initialize session/cookies.
			guest.Get("/c/" + token).AssertOK()

			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				guest.Get("/c/" + token).AssertOK()
			}
		})
	}
}

// BenchmarkPublicCatalogPayload pins the buyer page's wire size at catalog
// scale: it logs the identity and gzip body lengths of one /c/{token} load
// and how many of those bytes the product descriptions account for, then
// runs the usual request loop. Run it alone, e.g.
//
//	go test -trimpath -run '^$' -bench BenchmarkPublicCatalogPayload -benchtime=1x -v ./tests/feature/
func BenchmarkPublicCatalogPayload(b *testing.B) {
	const count = 20000
	client := tests.New(b)
	token := seedCatalogProducts(b, client, count)
	url := "/c/" + token

	identity := client.NewBrowser().WithHeader("Accept-Encoding", "identity")
	plainBody := identity.Get(url).AssertOK().Body
	gzipped := client.NewBrowser().WithHeader("Accept-Encoding", "gzip")
	gzipBody := gzipped.Get(url).AssertOK().Body

	_, rest, _ := strings.Cut(plainBody, `type="application/json">`)
	encoded, _, _ := strings.Cut(rest, "</script>")
	var page struct {
		Props struct {
			Products json.RawMessage `json:"products"`
		} `json:"props"`
	}
	if err := json.Unmarshal([]byte(encoded), &page); err != nil {
		b.Fatalf("page JSON: %v in %.200s", err, encoded)
	}
	var products []struct {
		ID          int64   `json:"id"`
		Description *string `json:"description"`
	}
	if err := json.Unmarshal(page.Props.Products, &products); err != nil {
		b.Fatal(err)
	}
	var asMaps []map[string]json.RawMessage
	if err := json.Unmarshal(page.Props.Products, &asMaps); err != nil {
		b.Fatal(err)
	}

	withDesc := 0
	for _, p := range products {
		if p.Description != nil {
			withDesc++
		}
	}

	// Bulk-format candidates and description totals come from the stored
	// rows, so they stay comparable before and after the buyer payload
	// stops carrying descriptions.
	stored, err := model.Query[models.Product]().OrderBy("sort_order").OrderBy("id").Get(client.Context())
	if err != nil {
		b.Fatal(err)
	}
	descFieldBytes, descTextBytes := 0, 0
	aligned := make([]*string, len(stored))
	pairs := make([]any, 0, len(stored))
	byID := make(map[string]*string, len(stored))
	for i, p := range stored {
		aligned[i] = p.Description
		if p.Description == nil {
			continue
		}
		escaped, _ := json.Marshal(*p.Description)
		descTextBytes += len(*p.Description)
		descFieldBytes += len(`"description":`) + len(escaped) + 1 // key, value, comma
		pairs = append(pairs, []any{p.ID, *p.Description})
		byID[fmt.Sprint(p.ID)] = p.Description
	}

	strip := func(maps []map[string]json.RawMessage) []byte {
		for _, m := range maps {
			delete(m, "description")
		}
		raw, err := json.Marshal(maps)
		if err != nil {
			b.Fatal(err)
		}
		return raw
	}
	gzipLen := func(raw []byte) int {
		out, err := compress.Gzip(raw)
		if err != nil {
			b.Fatal(err)
		}
		return len(out)
	}
	measure := func(label string, maps []map[string]json.RawMessage) {
		full, _ := json.Marshal(maps)
		stripped := strip(maps)
		b.Logf("%s products_raw=%d stripped_raw=%d raw_saved=%d (%.1f%%) gzip_full=%d gzip_stripped=%d gzip_saved=%d (%.1f%%)",
			label, len(full), len(stripped), len(full)-len(stripped),
			float64(len(full)-len(stripped))/float64(len(full))*100,
			gzipLen(full), gzipLen(stripped), gzipLen(full)-gzipLen(stripped),
			float64(gzipLen(full)-gzipLen(stripped))/float64(gzipLen(full))*100)
	}
	measure("seed:", asMaps)

	// The seed descriptions differ only in their number, so they gzip far
	// better than a real catalog's. Re-measure with same-length descriptions
	// of unrelated words for a realistic compressed share.
	words := []string{"tornillo", "acero", "inoxidable", "caja", "plastico", "reforzado", "mediano", "industrial", "garantia", "extendida", "liquido", "concentrado", "neutro", "suave", "extra", "fuerte", "importado", "nacional", "premium", "clasico"}
	rng := rand.New(rand.NewSource(1))
	diverse := make([]map[string]json.RawMessage, len(asMaps))
	for i, m := range asMaps {
		cp := make(map[string]json.RawMessage, len(m))
		for k, v := range m {
			cp[k] = v
		}
		var sb strings.Builder
		for sb.Len() < 55 {
			if sb.Len() > 0 {
				sb.WriteByte(' ')
			}
			sb.WriteString(words[rng.Intn(len(words))])
		}
		raw, _ := json.Marshal(sb.String())
		cp["description"] = raw
		diverse[i] = cp
	}
	measure("diverse-sim:", diverse)

	for _, candidate := range []struct {
		label string
		value any
	}{
		{"aligned-array", aligned},
		{"id-desc-pairs", pairs},
		{"id-keyed-object", byID},
	} {
		raw, err := json.Marshal(candidate.value)
		if err != nil {
			b.Fatal(err)
		}
		b.Logf("bulk %s raw=%d gzip=%d", candidate.label, len(raw), gzipLen(raw))
	}

	// A compact search-only copy inside the initial payload (bare aligned
	// array) against dropping the field entirely.
	b.Logf("payload products=%d with_description=%d identity_body=%d gzip_body=%d products_raw=%d desc_text_bytes=%d desc_field_bytes=%d",
		len(products), withDesc, len(plainBody), len(gzipBody), len(page.Props.Products), descTextBytes, descFieldBytes)
	if !bytes.Contains(page.Props.Products, []byte(`"description":`)) {
		b.Log("payload carries no description field")
	}

	// On-demand description endpoints: server time and wire size for the
	// sheet-open (one product) and first-search (all products) fetches.
	firstID := int64(0)
	if len(stored) > 0 {
		firstID = stored[0].ID
	}
	for _, target := range []string{
		fmt.Sprintf("/c/%s/descriptions/%d", token, firstID),
		"/c/" + token + "/descriptions",
	} {
		start := time.Now()
		resp := gzipped.Get(target).AssertOK()
		b.Logf("endpoint %s body=%d gzip=%v elapsed=%s",
			target, len(resp.Body), resp.Header.Get("Content-Encoding") == "gzip", time.Since(start))
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		gzipped.Get(url).AssertOK()
	}
}
