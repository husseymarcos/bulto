package feature_test

import (
	"fmt"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
)

func TestProductPageQueries(t *testing.T) {
	c, stop, start := newClientWithQueryLog(t)
	ws := c.Create(factories.Workspace)
	member := c.Create(factories.WorkspaceMember.Recycle(ws).State(factories.Admin))
	c = c.ActingAs(member.User)
	list := c.Create(factories.PriceList.Recycle(ws))
	category := c.Create(factories.Category.Recycle(ws))
	p := c.Create(factories.Product.Recycle(ws), func(p *models.Product) {
		p.CategoryID = &category.ID
		p.Name = "A"
	})
	c.Create(factories.Product.Recycle(ws), func(p *models.Product) { p.Name = "B" })
	c.Create(factories.PackagingTier.For("product", p))
	c.Create(factories.ProductImage.For("product", p), func(i *models.ProductImage) {
		i.StoragePath = "products/first.jpg"
		i.ThumbPath = new("")
	})
	c.Create(factories.ProductImage.For("product", p))
	base := fmt.Sprintf("/admin/%d", ws.ID)
	const photo = "http://example.com/storage/products/first.jpg"
	start()
	c.Get(base+"/products").AssertInertia("Admin/Products").
		AssertProp("products.data.0.category.name", category.Name).
		AssertProp("products.data.0.thumb_url", photo)
	checkProductQueries(t, stop(), 1)

	start()
	c.Get(fmt.Sprintf("%s/price-lists/%d/prices", base, list.ID)).AssertInertia("Admin/Prices").
		AssertProp("photos", map[string]string{fmt.Sprint(p.ID): photo})
	checkProductQueries(t, stop(), 2)
}

// Count each statement once, even when it reads several tables. The
// folded price-lists statement reads tiers and items too.
func checkProductQueries(t *testing.T, queries []string, want int) {
	t.Helper()
	var reads []string
	for _, q := range queries {
		for _, table := range []string{"products", "categories", "product_images", "packaging_tiers", "price_list_items", "price_lists"} {
			if countTableSelects([]string{q}, table) > 0 {
				reads = append(reads, q)
				break
			}
		}
	}
	t.Logf("%d page reads, %d total queries", len(reads), len(queries))
	if len(reads) != want {
		t.Errorf("want %d page reads, got %d\n%s", want, len(reads), strings.Join(reads, "\n"))
	}
}
