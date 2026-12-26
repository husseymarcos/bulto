package sharelinks_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/database/factories"
	"app/models"
	"app/sharelinks"
	"app/tests"
)

// seedChoiceProducts bulk-inserts n active products in chunks, following
// catalog_page_bench_test.go's raw-insert pattern.
func seedChoiceProducts(b *testing.B, client *laraveltest.Client, n int) (models.Workspace, []int64) {
	b.Helper()
	ctx := client.Context()
	ws := client.Create(factories.Workspace)
	now := time.Now().UTC()
	const chunkSize = 200
	for start := 0; start < n; start += chunkSize {
		end := min(start+chunkSize, n)
		var sb strings.Builder
		sb.WriteString("insert into products (workspace_id, category_id, sku, name, description, stock_status, active, sort_order, created_at, updated_at) values ")
		args := make([]any, 0, (end-start)*10)
		for i := start; i < end; i++ {
			if i > start {
				sb.WriteByte(',')
			}
			sb.WriteString("(?,?,?,?,?,?,?,?,?,?)")
			args = append(args,
				ws.ID, nil,
				fmt.Sprintf("SKU-%05d", i+1),
				fmt.Sprintf("Producto Mayorista %05d", i+1),
				"Descripción detallada del producto.", string(models.InStock), true, int64(i), now, now,
			)
		}
		if _, err := db.Exec(ctx, sb.String(), args...); err != nil {
			b.Fatal(err)
		}
	}
	ids := make([]int64, 0, n)
	rows, err := db.Table("products").Select("id").WhereEq("workspace_id", ws.ID).OrderBy("id").Get[struct {
		ID int64 `db:"id"`
	}](ctx)
	if err != nil {
		b.Fatal(err)
	}
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	// A few picks near the end of the catalog, as a curated link would hold.
	picks := []int64{ids[n-3], ids[n-2], ids[n-1]}
	return ws, picks
}

func BenchmarkChoicesWithPicks(b *testing.B) {
	for _, n := range []int{20_000, 100_000} {
		b.Run(fmt.Sprintf("%d_products", n), func(b *testing.B) {
			client := tests.New(b)
			ws, picks := seedChoiceProducts(b, client, n)
			svc := sharelinks.New(ws.ID)
			ctx := client.Context()

			choices, err := svc.ChoicesWithPicks(ctx, picks)
			if err != nil {
				b.Fatal(err)
			}
			payload, err := json.Marshal(choices)
			if err != nil {
				b.Fatal(err)
			}
			b.Logf("rows=%d json_bytes=%d", len(choices), len(payload))
			b.ReportMetric(float64(len(payload)), "json-bytes/op")
			b.ReportMetric(float64(len(choices)), "rows/op")

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				got, err := svc.ChoicesWithPicks(ctx, picks)
				if err != nil {
					b.Fatal(err)
				}
				if len(got) != n {
					b.Fatalf("rows = %d, want %d", len(got), n)
				}
			}
		})
	}
}

// BenchmarkChoicesPage is the picker path: one page of 50 plus the picks,
// and a server-side search page. Run alongside BenchmarkChoicesWithPicks
// to compare editor-open payload and cost at the same catalog sizes.
func BenchmarkChoicesPage(b *testing.B) {
	for _, n := range []int{20_000, 100_000} {
		b.Run(fmt.Sprintf("%d_products_first_page", n), func(b *testing.B) {
			client := tests.New(b)
			ws, picks := seedChoiceProducts(b, client, n)
			svc := sharelinks.New(ws.ID)
			ctx := client.Context()

			first, err := svc.ChoicesPage(ctx, picks, "", 1)
			if err != nil {
				b.Fatal(err)
			}
			payload, err := json.Marshal(first)
			if err != nil {
				b.Fatal(err)
			}
			b.Logf("rows=%d picks=%d json_bytes=%d has_more=%v", len(first.Data), len(first.Picks), len(payload), first.HasMore)
			b.ReportMetric(float64(len(payload)), "json-bytes/op")

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				got, err := svc.ChoicesPage(ctx, picks, "", 1)
				if err != nil {
					b.Fatal(err)
				}
				if len(got.Data) != sharelinks.ChoicePageSize || !got.HasMore {
					b.Fatalf("page = %+v, want a full first page with more", got)
				}
			}
		})
		b.Run(fmt.Sprintf("%d_products_search", n), func(b *testing.B) {
			client := tests.New(b)
			ws, picks := seedChoiceProducts(b, client, n)
			svc := sharelinks.New(ws.ID)
			ctx := client.Context()

			found, err := svc.ChoicesPage(ctx, picks, "00042", 1)
			if err != nil {
				b.Fatal(err)
			}
			payload, err := json.Marshal(found)
			if err != nil {
				b.Fatal(err)
			}
			b.Logf("rows=%d picks=%d json_bytes=%d", len(found.Data), len(found.Picks), len(payload))
			b.ReportMetric(float64(len(payload)), "json-bytes/op")

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				got, err := svc.ChoicesPage(ctx, picks, "00042", 1)
				if err != nil {
					b.Fatal(err)
				}
				if len(got.Data) != 1 || len(got.Picks) != 3 {
					b.Fatalf("search page = %+v, want 1 hit and the 3 picks", got)
				}
			}
		})
	}
}
