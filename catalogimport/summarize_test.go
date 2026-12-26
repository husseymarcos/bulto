package catalogimport_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/storage"

	"app/catalogimport"
	"app/database/factories"
	"app/models"
	"app/tests"
)

type queryRecorder struct {
	mu      sync.Mutex
	active  bool
	queries []db.ExecutedQuery
}

func (r *queryRecorder) Install(_ testing.TB, options *laravel.Options) {
	prev := options.QueryListener
	options.QueryListener = func(ctx context.Context, q db.ExecutedQuery) {
		if prev != nil {
			prev(ctx, q)
		}
		r.mu.Lock()
		if r.active {
			r.queries = append(r.queries, q)
		}
		r.mu.Unlock()
	}
}

func (r *queryRecorder) record(fn func()) []db.ExecutedQuery {
	r.mu.Lock()
	r.queries = nil
	r.active = true
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.active = false
		r.mu.Unlock()
	}()
	fn()
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.queries)
}

func priceListScanQueries(queries []db.ExecutedQuery) []string {
	var matched []string
	for _, q := range queries {
		lower := strings.ToLower(q.SQL)
		if !strings.Contains(lower, "price_lists") {
			continue
		}
		if strings.HasPrefix(lower, "select 1 from") {
			continue
		}
		matched = append(matched, q.SQL)
	}
	return matched
}

func TestSummarizeAndConfirmSingleListSkipPriceListsScan(t *testing.T) {
	rec := &queryRecorder{}
	client := tests.New(t, rec, laraveltest.FakeDisk("public"), laraveltest.FakeDisk("local"))
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	list := client.Create(factories.PriceList.Recycle(workspace))
	client.Create(factories.PriceList.Recycle(workspace), func(l *models.PriceList) { l.Name = "Minorista" })
	ctx := client.Context()

	// Seed an initial catalog so the reviewed sheet exercises price changes, not just inserts.
	seedPath := "imports/single-seed.csv"
	if err := storage.Put(ctx, seedPath, []byte("sku;nombre;categoria;presentacion;unidades;precio\nFOC-1;Foco;Iluminación;Unidad;1;10,00\nCAB-1;Cable;Accesorios;Unidad;1;5,00\n")); err != nil {
		t.Fatal(err)
	}
	seedImp := models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: list.ID, ImportedByMemberID: admin.ID,
		Filename: "seed.csv", StoragePath: seedPath, Status: models.ImportQueued,
	}
	if err := model.Create(ctx, &seedImp); err != nil {
		t.Fatal(err)
	}
	if err := (catalogimport.ImportCatalog{ImportID: seedImp.ID}).Handle(ctx); err != nil {
		t.Fatal(err)
	}

	updatePath := "imports/single-update.csv"
	if err := storage.Put(ctx, updatePath, []byte("sku;nombre;categoria;presentacion;unidades;precio\nFOC-1;Foco;Iluminación;Unidad;1;12,00\nCAB-1;Cable;Accesorios;Unidad;1;6,00\n")); err != nil {
		t.Fatal(err)
	}
	review := models.ImportReview{
		WorkspaceID: workspace.ID, PriceListID: list.ID, UploadedByMemberID: admin.ID,
		Filename: "update.csv", StoragePath: updatePath,
	}
	if err := model.Create(ctx, &review); err != nil {
		t.Fatal(err)
	}

	var summary catalogimport.Summary
	var err error
	summarizeQueries := rec.record(func() {
		summary, err = catalogimport.Summarize(ctx, review)
	})
	if err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	if summary.PriceChanges.Count != 2 {
		t.Fatalf("PriceChanges.Count = %d, want 2", summary.PriceChanges.Count)
	}
	if scans := priceListScanQueries(summarizeQueries); len(scans) != 0 {
		t.Errorf("Summarize ran %d price_lists scan queries, want 0:\n%s", len(scans), strings.Join(scans, "\n"))
	}

	var ended bool
	confirmQueries := rec.record(func() {
		ended, err = catalogimport.Confirm(ctx, admin, review, summary.Version, false)
	})
	if err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if !ended {
		t.Fatal("ended = false, want true")
	}
	if scans := priceListScanQueries(confirmQueries); len(scans) != 0 {
		t.Errorf("Confirm ran %d price_lists scan queries, want 0:\n%s", len(scans), strings.Join(scans, "\n"))
	}
}

func TestSummarizeCrossListLoadsProjectedListNames(t *testing.T) {
	rec := &queryRecorder{}
	client := tests.New(t, rec, laraveltest.FakeDisk("public"), laraveltest.FakeDisk("local"))
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	list := client.Create(factories.PriceList.Recycle(workspace))
	other := client.Create(factories.PriceList.Recycle(workspace), func(l *models.PriceList) {
		l.Name = "Minorista"
		l.Currency = models.USD
	})
	ctx := client.Context()

	seed := func(priceListID int64, path, body string) {
		t.Helper()
		if err := storage.Put(ctx, path, []byte(body)); err != nil {
			t.Fatal(err)
		}
		imp := models.CatalogImport{
			WorkspaceID: workspace.ID, PriceListID: priceListID, ImportedByMemberID: admin.ID,
			Filename: "seed.csv", StoragePath: path, Status: models.ImportQueued,
		}
		if err := model.Create(ctx, &imp); err != nil {
			t.Fatal(err)
		}
		if err := (catalogimport.ImportCatalog{ImportID: imp.ID}).Handle(ctx); err != nil {
			t.Fatal(err)
		}
	}

	seed(list.ID, "imports/cross-base.csv", "sku;nombre;categoria;presentacion;unidades;precio\nFOC-1;Foco;Iluminación;Pack x60;60;30,00\n")
	seed(other.ID, "imports/cross-other.csv", "sku;nombre;presentacion;unidades;precio_pack\nFOC-1;Foco;Pack x60;60;2.000,00\n")

	resizePath := "imports/cross-resize.csv"
	if err := storage.Put(ctx, resizePath, []byte("sku;nombre;categoria;presentacion;unidades;precio\nFOC-1;Foco;Iluminación;Pack x60;30;35,00\n")); err != nil {
		t.Fatal(err)
	}
	review := models.ImportReview{
		WorkspaceID: workspace.ID, PriceListID: list.ID, UploadedByMemberID: admin.ID,
		Filename: "resize.csv", StoragePath: resizePath,
	}
	if err := model.Create(ctx, &review); err != nil {
		t.Fatal(err)
	}

	var summary catalogimport.Summary
	var err error
	queries := rec.record(func() {
		summary, err = catalogimport.Summarize(ctx, review)
	})
	if err != nil {
		t.Fatalf("Summarize: %v", err)
	}

	scans := priceListScanQueries(queries)
	if len(scans) != 1 {
		t.Errorf("Summarize ran %d price_lists scan queries, want 1:\n%s", len(scans), strings.Join(scans, "\n"))
	} else if strings.Contains(scans[0], "*") {
		t.Errorf("price_lists scan projected *, want only id, name, currency: %s", scans[0])
	}

	var cross *catalogimport.PriceChange
	for i := range summary.PriceChanges.Rows {
		if summary.PriceChanges.Rows[i].List != nil {
			cross = &summary.PriceChanges.Rows[i]
		}
	}
	if cross == nil {
		t.Fatalf("expected a cross-list price change in %+v", summary.PriceChanges.Rows)
	}
	if cross.List.Name != "Minorista" || cross.List.Currency != string(models.USD) {
		t.Fatalf("cross-list = %+v, want {Name:Minorista Currency:USD}", *cross.List)
	}
	raw, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	const wantVersion = "3660a2a0c3e79244ee055fc1fbdea7f0361064f1a5ef8d2e58ed0267350ed12f"
	const wantJSON = `{"products":1,"new_products":0,"new_prices":0,"price_changes":{"count":2,"rows":[{"sku":"FOC-1","name":"Foco","list":null,"tier":"Pack x60","from":{"units_per_pack":60,"unit_price_cents":"3000","pack_price_cents":null},"to":{"units_per_pack":30,"unit_price_cents":"3500","pack_price_cents":null},"permille":166},{"sku":"FOC-1","name":"Foco","list":{"name":"Minorista","currency":"USD"},"tier":"Pack x60","from":{"units_per_pack":60,"unit_price_cents":"3333","pack_price_cents":"200000"},"to":{"units_per_pack":30,"unit_price_cents":"3333","pack_price_cents":null},"permille":0}]},"missing":{"count":0,"rows":[]},"inactive":{"count":0,"rows":[]},"rejected":{"count":0,"rows":[]},"version":"3660a2a0c3e79244ee055fc1fbdea7f0361064f1a5ef8d2e58ed0267350ed12f"}`
	if summary.Version != wantVersion {
		t.Errorf("summary.Version = %q, want %q", summary.Version, wantVersion)
	}
	if string(raw) != wantJSON {
		t.Errorf("summary JSON mismatch:\ngot:  %s\nwant: %s", raw, wantJSON)
	}
}

func BenchmarkSummarizeSingleList(b *testing.B) {
	const numRows = 500
	client := tests.New(b, laraveltest.FakeDisk("public"), laraveltest.FakeDisk("local"))
	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	list := client.Create(factories.PriceList.Recycle(workspace))
	for i := range 9 {
		client.Create(factories.PriceList.Recycle(workspace), func(l *models.PriceList) {
			l.Name = fmt.Sprintf("Lista %d", i+2)
		})
	}
	ctx := client.Context()

	buildCSV := func(version int) []byte {
		var sb strings.Builder
		sb.Grow(numRows * 64)
		sb.WriteString("sku;nombre;categoria;presentacion;unidades;precio\n")
		for i := range numRows {
			fmt.Fprintf(&sb, "SKU-%05d;Producto %d;Cat %d;Unidad;1;%d,00\n", i, i, i%8, 100+i+version)
		}
		return []byte(sb.String())
	}

	seedPath := "imports/bench-seed.csv"
	if err := storage.Put(ctx, seedPath, buildCSV(0)); err != nil {
		b.Fatal(err)
	}
	seedImp := models.CatalogImport{
		WorkspaceID: workspace.ID, PriceListID: list.ID, ImportedByMemberID: admin.ID,
		Filename: "seed.csv", StoragePath: seedPath, Status: models.ImportQueued,
	}
	if err := model.Create(ctx, &seedImp); err != nil {
		b.Fatal(err)
	}
	if err := (catalogimport.ImportCatalog{ImportID: seedImp.ID}).Handle(ctx); err != nil {
		b.Fatal(err)
	}

	reviewPath := "imports/bench-review.csv"
	if err := storage.Put(ctx, reviewPath, buildCSV(1)); err != nil {
		b.Fatal(err)
	}
	review := models.ImportReview{
		WorkspaceID: workspace.ID, PriceListID: list.ID, UploadedByMemberID: admin.ID,
		Filename: "review.csv", StoragePath: reviewPath,
	}
	if err := model.Create(ctx, &review); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := catalogimport.Summarize(ctx, review); err != nil {
			b.Fatal(err)
		}
	}
}
