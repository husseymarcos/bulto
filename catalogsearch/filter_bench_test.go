package catalogsearch_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/catalogsearch"
	"app/database/factories"
	"app/models"
	"app/tests"
)

// Seeding follows tests/feature/catalog_page_bench_test.go: chunked bulk
// inserts. The token "zxqv" appears in the description of every 20000th
// product and nowhere else, so the rare query matches 5 of 100000.
func errShort(err error) string {
	if err == nil {
		return "nil"
	}
	s := err.Error()
	if len(s) > 120 {
		s = s[:120]
	}
	return s
}

func BenchmarkFilterSearch(b *testing.B) {
	client := tests.New(b)
	ctx := client.Context()

	ws := client.Create(factories.Workspace)
	const numCategories = 10
	categories := make([]models.Category, numCategories)
	for i := range numCategories {
		categories[i] = client.Create(factories.Category.Recycle(ws), func(c *models.Category) {
			c.Name = fmt.Sprintf("Categoría %02d", i+1)
			c.Slug = fmt.Sprintf("categoria-%02d", i+1)
			c.SortOrder = int64(i)
		})
	}

	const productCount = 100000
	words := []string{"Mayorista", "Minorista", "Industrial", "Profesional", "Económico"}
	now := time.Now().UTC()
	const chunkSize = 1000
	for start := 0; start < productCount; start += chunkSize {
		end := min(start+chunkSize, productCount)
		n := end - start
		var sb strings.Builder
		sb.WriteString("insert into products (workspace_id, category_id, sku, name, description, stock_status, active, sort_order, created_at, updated_at) values ")
		args := make([]any, 0, n*10)
		for i := start; i < end; i++ {
			if i > start {
				sb.WriteByte(',')
			}
			sb.WriteString("(?,?,?,?,?,?,?,?,?,?)")
			desc := fmt.Sprintf("Descripción detallada del producto %05d para venta por bulto.", i+1)
			if (i+1)%20000 == 0 {
				desc += " zxqv"
			}
			args = append(args,
				ws.ID, categories[i%numCategories].ID,
				fmt.Sprintf("SKU-%05d", i+1),
				fmt.Sprintf("Producto %s %05d", words[i%len(words)], i+1),
				desc,
				string(models.InStock), true, int64(i), now, now,
			)
		}
		if _, err := db.Exec(ctx, sb.String(), args...); err != nil {
			b.Fatal(err)
		}
	}

	run := func(query string) (int, error) {
		scoped := model.Query[models.Product]().WhereEq("workspace_id", ws.ID)
		filtered, err := catalogsearch.Filter(ctx, scoped, ws.ID, query)
		if err != nil {
			return 0, err
		}
		found, err := filtered.Get(ctx)
		if err != nil {
			return 0, err
		}
		return len(found), nil
	}

	for _, tc := range []struct {
		name  string
		query string
	}{
		{"common", "producto"},
		{"rare", "zxqv"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			matches, err := run(tc.query)
			b.Logf("query %q matches %d of %d products, err %v", tc.query, matches, productCount, errShort(err))
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				_, _ = run(tc.query)
			}
		})
	}
}
