package sharelinks_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/sharelinks"
	"app/tests"
)

type linkSetup struct {
	client    *laraveltest.Client
	workspace models.Workspace
	member    models.WorkspaceMember
	list      models.PriceList
	svc       sharelinks.Service
}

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

// countPickStatements counts recorded statements against
// catalog_link_products whose SQL contains verb ("select", "insert" or
// "delete").
func countPickStatements(queries []db.ExecutedQuery, verb string) int {
	count := 0
	for _, q := range queries {
		sql := strings.ToLower(q.SQL)
		if strings.Contains(sql, "catalog_link_products") && strings.Contains(sql, verb) {
			count++
		}
	}
	return count
}

// countPicksReads counts recorded statements shaped like Picks():
// a catalog_link_products SELECT ordered by sort_order. The
// validation scalars also select from catalog_link_products but
// never order by sort_order, so they do not count here — unlike
// countPickStatements, which matches the scalar too.
func countPicksReads(queries []db.ExecutedQuery) int {
	count := 0
	for _, q := range queries {
		sql := strings.ToLower(q.SQL)
		if strings.Contains(sql, "catalog_link_products") && strings.Contains(sql, "sort_order") && strings.Contains(sql, "select") {
			count++
		}
	}
	return count
}

func logPickQueries(t *testing.T, queries []db.ExecutedQuery) {
	t.Helper()
	for i, q := range queries {
		t.Logf("query[%d]: %s", i, q.SQL)
	}
}

func newLinkSetup(t *testing.T) linkSetup {
	t.Helper()
	return newLinkSetupForClient(t, tests.New(t))
}

func newLinkSetupWithRecorder(t *testing.T, rec *queryRecorder) linkSetup {
	t.Helper()
	return newLinkSetupForClient(t, tests.New(t, rec))
}

func newLinkSetupForClient(t *testing.T, client *laraveltest.Client) linkSetup {
	t.Helper()
	workspace := client.Create(factories.Workspace)
	member := client.Create(factories.WorkspaceMember.Recycle(workspace))
	list := client.Create(factories.PriceList.Recycle(workspace))
	return linkSetup{
		client: client, workspace: workspace, member: member, list: list,
		svc: sharelinks.New(workspace.ID),
	}
}

func (s linkSetup) ctx() context.Context { return s.client.Context() }

func (s linkSetup) products(t *testing.T, n int) []models.Product {
	t.Helper()
	products := make([]models.Product, 0, n)
	for i := range n {
		product := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
			p.SKU = fmt.Sprintf("SKU-LINK-%d", i)
			p.Name = fmt.Sprintf("Producto link %d", i)
		})
		products = append(products, product)
	}
	return products
}

func idsOf(products []models.Product) []int64 {
	ids := make([]int64, 0, len(products))
	for _, product := range products {
		ids = append(ids, product.ID)
	}
	return ids
}

func (s linkSetup) fullInput() sharelinks.Input {
	return sharelinks.Input{
		Title: "Catálogo general", PriceListID: s.list.ID,
		Scope: models.ScopeFull, Active: true, CreatedByMemberID: s.member.ID,
	}
}

func (s linkSetup) curatedInput(productIDs []int64) sharelinks.Input {
	in := s.fullInput()
	in.Title = "Selección"
	in.Scope = models.ScopeCurated
	in.ProductIDs = productIDs
	return in
}

func (s linkSetup) picks(t *testing.T, linkID int64) []int64 {
	t.Helper()
	got, err := s.svc.Picks(s.ctx(), linkID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func (s linkSetup) pickRows(t *testing.T, linkID int64) []models.CatalogLinkProduct {
	t.Helper()
	rows, err := model.Query[models.CatalogLinkProduct]().
		WhereEq("catalog_link_id", linkID).OrderBy("sort_order").OrderBy("id").Get(s.ctx())
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func assertIDs(t *testing.T, got, want []int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("ids = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ids = %v, want %v", got, want)
		}
	}
}

func TestCreateFullLinkStoresFieldsWithFreshToken(t *testing.T) {
	s := newLinkSetup(t)
	label := "Ferretería Sur"
	in := s.fullInput()
	in.ClientLabel = &label

	link, err := s.svc.Create(s.ctx(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(link.Token) != 64 {
		t.Fatalf("token = %q, want 64 hex chars", link.Token)
	}
	if link.WorkspaceID != s.workspace.ID || link.CreatedByMemberID != s.member.ID ||
		link.PriceListID != s.list.ID || link.Title != "Catálogo general" ||
		link.ClientLabel == nil || *link.ClientLabel != "Ferretería Sur" ||
		link.Scope != models.ScopeFull || !link.Active || link.PinHash != nil || link.ExpiresAt != nil {
		t.Fatalf("link = %+v", link)
	}
	stored, err := model.Find[models.CatalogLink](s.ctx(), link.ID)
	if err != nil || stored.Token != link.Token {
		t.Fatalf("stored = %+v, err %v", stored, err)
	}
	if picks := s.picks(t, link.ID); len(picks) != 0 {
		t.Fatalf("picks = %v, want none for a full link", picks)
	}
}

func TestCreateCuratedLinkDeduplicatesPicksInOrder(t *testing.T) {
	s := newLinkSetup(t)
	products := s.products(t, 6)
	ids := idsOf(products)
	// Duplicates collapse to their first occurrence and non-positive
	// IDs are dropped before the 5-20 bound is checked.
	withDupes := []int64{ids[2], ids[0], ids[2], 0, ids[1], -7, ids[3], ids[4]}
	want := []int64{ids[2], ids[0], ids[1], ids[3], ids[4]}

	link, err := s.svc.Create(s.ctx(), s.curatedInput(withDupes))
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, s.picks(t, link.ID), want)

	rows, err := model.Query[models.CatalogLinkProduct]().
		WhereEq("catalog_link_id", link.ID).OrderBy("sort_order").OrderBy("id").Get(s.ctx())
	if err != nil || len(rows) != len(want) {
		t.Fatalf("pick rows = %v, err %v", rows, err)
	}
	for order, row := range rows {
		if row.ProductID != want[order] || row.SortOrder != int64(order) || row.WorkspaceID != s.workspace.ID {
			t.Fatalf("pick %d = %+v, want product %d order %d", order, row, want[order], order)
		}
	}
}

func TestCuratedPickBounds(t *testing.T) {
	s := newLinkSetup(t)
	products := s.products(t, 21)
	ids := idsOf(products)

	for _, tc := range []struct {
		name string
		pick []int64
	}{
		{"four picks", ids[:4]},
		{"duplicates do not reach five", []int64{ids[0], ids[0], ids[1], ids[1], ids[2]}},
		{"empty", nil},
		{"twenty-one picks", ids[:21]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.svc.Create(s.ctx(), s.curatedInput(tc.pick))
			if !errors.Is(err, sharelinks.ErrPicksOutOfRange) {
				t.Fatalf("err = %v, want ErrPicksOutOfRange", err)
			}
		})
	}
	// Both bounds themselves are accepted.
	if _, err := s.svc.Create(s.ctx(), s.curatedInput(ids[:5])); err != nil {
		t.Fatalf("5 picks err = %v, want nil", err)
	}
	if _, err := s.svc.Create(s.ctx(), s.curatedInput(ids[:20])); err != nil {
		t.Fatalf("20 picks err = %v, want nil", err)
	}
	count, err := model.Query[models.CatalogLink]().WhereEq("workspace_id", s.workspace.ID).Count(s.ctx())
	if err != nil || count != 2 {
		t.Fatalf("links = %d, err %v, want only the two accepted creates", count, err)
	}
}

func TestCreateRejectsUnavailablePicksAndForeignPriceList(t *testing.T) {
	s := newLinkSetup(t)
	products := s.products(t, 5)
	ids := idsOf(products)
	foreign := s.client.Create(factories.Product)
	inactive := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.Active = false
	})

	for _, tc := range []struct {
		name string
		pick []int64
	}{
		{"foreign product", append(append([]int64{}, ids[:4]...), foreign.ID)},
		{"inactive product", append(append([]int64{}, ids[:4]...), inactive.ID)},
		{"missing product", append(append([]int64{}, ids[:4]...), 999_999)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.svc.Create(s.ctx(), s.curatedInput(tc.pick))
			if !errors.Is(err, sharelinks.ErrPicksUnavailable) {
				t.Fatalf("err = %v, want ErrPicksUnavailable", err)
			}
		})
	}

	foreignList := s.client.Create(factories.PriceList)
	in := s.curatedInput(ids)
	in.PriceListID = foreignList.ID
	if _, err := s.svc.Create(s.ctx(), in); !errors.Is(err, sharelinks.ErrPriceListNotFound) {
		t.Fatalf("foreign price list err = %v, want ErrPriceListNotFound", err)
	}
	count, err := model.Query[models.CatalogLink]().WhereEq("workspace_id", s.workspace.ID).Count(s.ctx())
	if err != nil || count != 0 {
		t.Fatalf("links = %d, err %v, want none stored from rejected creates", count, err)
	}
}

func TestUpdateReplacesPicksAndScopeSwitchClearsThem(t *testing.T) {
	s := newLinkSetup(t)
	products := s.products(t, 6)
	ids := idsOf(products)

	link, err := s.svc.Create(s.ctx(), s.curatedInput(ids))
	if err != nil {
		t.Fatal(err)
	}
	reordered := []int64{ids[5], ids[3], ids[3], ids[1], ids[0], ids[2], ids[4]}
	want := []int64{ids[5], ids[3], ids[1], ids[0], ids[2], ids[4]}
	updated, err := s.svc.Update(s.ctx(), link, s.curatedInput(reordered))
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != link.ID {
		t.Fatalf("updated ID = %d, want %d", updated.ID, link.ID)
	}
	assertIDs(t, s.picks(t, link.ID), want)

	// Switching to a full link drops every pick.
	full := s.fullInput()
	full.ProductIDs = ids
	if _, err := s.svc.Update(s.ctx(), link, full); err != nil {
		t.Fatal(err)
	}
	if picks := s.picks(t, link.ID); len(picks) != 0 {
		t.Fatalf("picks after switch to full = %v, want none", picks)
	}

	// A rejected update leaves the stored picks untouched.
	if _, err := s.svc.Create(s.ctx(), s.curatedInput(ids)); err != nil {
		t.Fatal(err)
	}
	curated, err := model.Query[models.CatalogLink]().WhereEq("workspace_id", s.workspace.ID).
		WhereNe("id", link.ID).Sole(s.ctx())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.Update(s.ctx(), curated, s.curatedInput(ids[:4])); !errors.Is(err, sharelinks.ErrPicksOutOfRange) {
		t.Fatalf("err = %v, want ErrPicksOutOfRange", err)
	}
	assertIDs(t, s.picks(t, curated.ID), ids)
}

func TestCreateIssuesNoPickDelete(t *testing.T) {
	rec := &queryRecorder{}
	s := newLinkSetupWithRecorder(t, rec)
	products := s.products(t, 5)
	ids := idsOf(products)

	var curated models.CatalogLink
	var err error
	queries := rec.record(func() { curated, err = s.svc.Create(s.ctx(), s.curatedInput(ids)) })
	if err != nil {
		t.Fatal(err)
	}
	if got := countPickStatements(queries, "delete"); got != 0 {
		t.Errorf("curated create: catalog_link_products DELETEs = %d, want 0", got)
		logPickQueries(t, queries)
	}
	assertIDs(t, s.picks(t, curated.ID), ids)

	queries = rec.record(func() { _, err = s.svc.Create(s.ctx(), s.fullInput()) })
	if err != nil {
		t.Fatal(err)
	}
	if got := countPickStatements(queries, "delete"); got != 0 {
		t.Errorf("full create: catalog_link_products DELETEs = %d, want 0", got)
		logPickQueries(t, queries)
	}
	if got := countPickStatements(queries, "insert"); got != 0 {
		t.Errorf("full create: catalog_link_products INSERTs = %d, want 0", got)
		logPickQueries(t, queries)
	}
	// The validation scalar replaces the price-list Exists, so a
	// full create stays at two statements: scalar + link INSERT.
	if got := len(queries); got != 2 {
		t.Errorf("full create: total statements = %d, want 2", got)
		logPickQueries(t, queries)
	}
}

func TestUpdateUnchangedPicksSkipsRewrite(t *testing.T) {
	rec := &queryRecorder{}
	s := newLinkSetupWithRecorder(t, rec)
	products := s.products(t, 5)
	ids := idsOf(products)

	link, err := s.svc.Create(s.ctx(), s.curatedInput(ids))
	if err != nil {
		t.Fatal(err)
	}
	before := s.pickRows(t, link.ID)

	in := s.curatedInput(ids)
	in.Title = "Renombrado"
	queries := rec.record(func() { _, err = s.svc.Update(s.ctx(), link, in) })
	if err != nil {
		t.Fatal(err)
	}
	if got := countPickStatements(queries, "delete"); got != 0 {
		t.Errorf("rename-only update: catalog_link_products DELETEs = %d, want 0", got)
		logPickQueries(t, queries)
	}
	if got := countPickStatements(queries, "insert"); got != 0 {
		t.Errorf("rename-only update: catalog_link_products INSERTs = %d, want 0", got)
		logPickQueries(t, queries)
	}
	// Curated path unchanged: validation scalar + row UPDATE + the
	// Picks read the order-sensitive comparison still needs.
	if got := len(queries); got != 3 {
		t.Errorf("rename-only update: total statements = %d, want 3", got)
		logPickQueries(t, queries)
	}
	if got := countPicksReads(queries); got != 1 {
		t.Errorf("rename-only update: Picks reads = %d, want 1", got)
		logPickQueries(t, queries)
	}
	after := s.pickRows(t, link.ID)
	if len(after) != len(before) {
		t.Fatalf("pick rows after rename = %d, want %d", len(after), len(before))
	}
	for i := range before {
		if after[i].ID != before[i].ID || after[i].ProductID != before[i].ProductID || after[i].SortOrder != before[i].SortOrder {
			t.Fatalf("pick row %d changed across rename-only update: before %+v, after %+v", i, before[i], after[i])
		}
	}
	assertIDs(t, s.picks(t, link.ID), ids)

	// Full to full: both sides empty, so the rewrite is skipped too.
	full, err := s.svc.Create(s.ctx(), s.fullInput())
	if err != nil {
		t.Fatal(err)
	}
	fullIn := s.fullInput()
	fullIn.Title = "Otro catálogo"
	queries = rec.record(func() { _, err = s.svc.Update(s.ctx(), full, fullIn) })
	if err != nil {
		t.Fatal(err)
	}
	if got := countPickStatements(queries, "delete"); got != 0 {
		t.Errorf("full-to-full update: catalog_link_products DELETEs = %d, want 0", got)
		logPickQueries(t, queries)
	}
	if got := countPickStatements(queries, "insert"); got != 0 {
		t.Errorf("full-to-full update: catalog_link_products INSERTs = %d, want 0", got)
		logPickQueries(t, queries)
	}
	// Stored picks are empty and the payload picks nothing, so the
	// validation scalar's count replaces the Picks read: scalar +
	// row UPDATE (was price Exists + row UPDATE + Picks read).
	if got := len(queries); got != 2 {
		t.Errorf("full-to-full update: total statements = %d, want 2", got)
		logPickQueries(t, queries)
	}
	if got := countPicksReads(queries); got != 0 {
		t.Errorf("full-to-full update: Picks reads = %d, want 0", got)
		logPickQueries(t, queries)
	}
	if picks := s.picks(t, full.ID); len(picks) != 0 {
		t.Fatalf("full link picks = %v, want none", picks)
	}

	// A no-op full update (fresh row, identical values) still emits
	// model.Update's expires_at/updated_at write, so the scalar
	// plus that UPDATE is all that remains (was price Exists + row
	// UPDATE + Picks read).
	fresh, err := model.Find[models.CatalogLink](s.ctx(), full.ID)
	if err != nil {
		t.Fatal(err)
	}
	queries = rec.record(func() { _, err = s.svc.Update(s.ctx(), fresh, fullIn) })
	if err != nil {
		t.Fatal(err)
	}
	if got := len(queries); got != 2 {
		t.Errorf("full no-op update: total statements = %d, want 2", got)
		logPickQueries(t, queries)
	}
	if got := countPicksReads(queries); got != 0 {
		t.Errorf("full no-op update: Picks reads = %d, want 0", got)
		logPickQueries(t, queries)
	}
	if got := countPickStatements(queries, "delete"); got != 0 {
		t.Errorf("full no-op update: catalog_link_products DELETEs = %d, want 0", got)
		logPickQueries(t, queries)
	}
}

func TestUpdateReorderedPicksRewritesSortOrder(t *testing.T) {
	rec := &queryRecorder{}
	s := newLinkSetupWithRecorder(t, rec)
	products := s.products(t, 5)
	ids := idsOf(products)

	link, err := s.svc.Create(s.ctx(), s.curatedInput(ids))
	if err != nil {
		t.Fatal(err)
	}
	reordered := slices.Clone(ids)
	slices.Reverse(reordered)

	var updateErr error
	queries := rec.record(func() { _, updateErr = s.svc.Update(s.ctx(), link, s.curatedInput(reordered)) })
	if updateErr != nil {
		t.Fatal(updateErr)
	}
	if got := countPickStatements(queries, "delete"); got < 1 {
		t.Errorf("reorder update: catalog_link_products DELETEs = %d, want >= 1", got)
		logPickQueries(t, queries)
	}
	if got := countPickStatements(queries, "insert"); got < 1 {
		t.Errorf("reorder update: catalog_link_products INSERTs = %d, want >= 1", got)
		logPickQueries(t, queries)
	}
	rows := s.pickRows(t, link.ID)
	if len(rows) != len(reordered) {
		t.Fatalf("pick rows = %d, want %d", len(rows), len(reordered))
	}
	for order, row := range rows {
		if row.ProductID != reordered[order] || row.SortOrder != int64(order) {
			t.Fatalf("pick row %d = %+v, want product %d order %d", order, row, reordered[order], order)
		}
	}
	assertIDs(t, s.picks(t, link.ID), reordered)
}

func TestUpdateCuratedToFullStillClearsPicks(t *testing.T) {
	rec := &queryRecorder{}
	s := newLinkSetupWithRecorder(t, rec)
	products := s.products(t, 5)
	ids := idsOf(products)

	link, err := s.svc.Create(s.ctx(), s.curatedInput(ids))
	if err != nil {
		t.Fatal(err)
	}
	var updateErr error
	queries := rec.record(func() { _, updateErr = s.svc.Update(s.ctx(), link, s.fullInput()) })
	if updateErr != nil {
		t.Fatal(updateErr)
	}
	if got := countPickStatements(queries, "delete"); got < 1 {
		t.Errorf("curated-to-full update: catalog_link_products DELETEs = %d, want >= 1", got)
		logPickQueries(t, queries)
	}
	// The count is positive, so the DELETE still runs — but the
	// Picks read is skipped: scalar + row UPDATE + DELETE (was
	// price Exists + row UPDATE + Picks read + DELETE).
	if got := len(queries); got != 3 {
		t.Errorf("curated-to-full update: total statements = %d, want 3", got)
		logPickQueries(t, queries)
	}
	if got := countPicksReads(queries); got != 0 {
		t.Errorf("curated-to-full update: Picks reads = %d, want 0", got)
		logPickQueries(t, queries)
	}
	if picks := s.picks(t, link.ID); len(picks) != 0 {
		t.Fatalf("picks after switch to full = %v, want none", picks)
	}
	if rows := s.pickRows(t, link.ID); len(rows) != 0 {
		t.Fatalf("pick rows after switch to full = %v, want none", rows)
	}
}

// A full link carrying leftover pick rows (written directly, as a
// legacy curated save could leave behind) must still clear them on
// a full-to-full update: the skip keys on the payload scope and the
// stored count, never on the stored link's scope.
func TestUpdateFullWithLegacyPicksStillClearsThem(t *testing.T) {
	rec := &queryRecorder{}
	s := newLinkSetupWithRecorder(t, rec)
	products := s.products(t, 2)
	ids := idsOf(products)

	full, err := s.svc.Create(s.ctx(), s.fullInput())
	if err != nil {
		t.Fatal(err)
	}
	legacy := []models.CatalogLinkProduct{
		{WorkspaceID: s.workspace.ID, CatalogLinkID: full.ID, ProductID: ids[0], SortOrder: 0},
		{WorkspaceID: s.workspace.ID, CatalogLinkID: full.ID, ProductID: ids[1], SortOrder: 1},
	}
	if err := model.InsertMany(s.ctx(), legacy); err != nil {
		t.Fatal(err)
	}
	assertIDs(t, s.picks(t, full.ID), ids)

	// No-op payload (identical values): model.Update still writes
	// expires_at/updated_at, leaving scalar + row UPDATE + DELETE
	// (was price Exists + row UPDATE + Picks read + DELETE).
	queries := rec.record(func() { _, err = s.svc.Update(s.ctx(), full, s.fullInput()) })
	if err != nil {
		t.Fatal(err)
	}
	if got := countPickStatements(queries, "delete"); got < 1 {
		t.Errorf("legacy full update: catalog_link_products DELETEs = %d, want >= 1", got)
		logPickQueries(t, queries)
	}
	if got := len(queries); got != 3 {
		t.Errorf("legacy full update: total statements = %d, want 3", got)
		logPickQueries(t, queries)
	}
	if got := countPicksReads(queries); got != 0 {
		t.Errorf("legacy full update: Picks reads = %d, want 0", got)
		logPickQueries(t, queries)
	}
	if picks := s.picks(t, full.ID); len(picks) != 0 {
		t.Fatalf("picks after legacy full update = %v, want none", picks)
	}
	if rows := s.pickRows(t, full.ID); len(rows) != 0 {
		t.Fatalf("pick rows after legacy full update = %v, want none", rows)
	}
}

func TestUpdateAndRevokeRejectForeignWorkspaceLink(t *testing.T) {
	s := newLinkSetup(t)
	foreign := s.client.Create(factories.Workspace)
	foreignMember := s.client.Create(factories.WorkspaceMember.Recycle(foreign))
	foreignList := s.client.Create(factories.PriceList.Recycle(foreign))
	link := models.CatalogLink{
		WorkspaceID: foreign.ID, CreatedByMemberID: foreignMember.ID, PriceListID: foreignList.ID,
		Token: "foreign-link-token", Title: "Ajena", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(s.ctx(), &link); err != nil {
		t.Fatal(err)
	}
	if _, err := s.svc.Update(s.ctx(), link, s.fullInput()); !errors.Is(err, sharelinks.ErrLinkNotFound) {
		t.Fatalf("Update err = %v, want ErrLinkNotFound", err)
	}
	if err := s.svc.Revoke(s.ctx(), s.member, link.ID); !errors.Is(err, sharelinks.ErrLinkNotFound) {
		t.Fatalf("Revoke err = %v, want ErrLinkNotFound", err)
	}
	stored, err := model.Find[models.CatalogLink](s.ctx(), link.ID)
	if err != nil || !stored.Active {
		t.Fatalf("stored = %+v, err %v, want untouched and active", stored, err)
	}
}

func TestExpiryRules(t *testing.T) {
	s := newLinkSetup(t)
	future := time.Now().Add(48 * time.Hour).Truncate(time.Minute)

	// A future expiry is stored; the no-zone layout parses too.
	in := s.fullInput()
	in.ExpiresAt = new(future.Format(time.RFC3339))
	link, err := s.svc.Create(s.ctx(), in)
	if err != nil {
		t.Fatal(err)
	}
	if link.ExpiresAt == nil || !link.ExpiresAt.Equal(future) {
		t.Fatalf("expiry = %v, want %v", link.ExpiresAt, future)
	}
	in.ExpiresAt = new(future.Format("2006-01-02T15:04"))
	if _, err := s.svc.Create(s.ctx(), in); err != nil {
		t.Fatalf("no-zone expiry err = %v, want nil", err)
	}

	// Past and malformed expiries are rejected on create.
	for _, raw := range []string{
		time.Now().Add(-time.Hour).Format(time.RFC3339), "not-a-date", "2020-13-40T99:99",
	} {
		bad := s.fullInput()
		bad.ExpiresAt = new(raw)
		if _, err := s.svc.Create(s.ctx(), bad); !errors.Is(err, sharelinks.ErrInvalidExpiry) {
			t.Fatalf("expiry %q err = %v, want ErrInvalidExpiry", raw, err)
		}
	}

	// Clearing the expiry works on update.
	clear := s.fullInput()
	if _, err := s.svc.Update(s.ctx(), link, clear); err != nil {
		t.Fatal(err)
	}
	stored, err := model.Find[models.CatalogLink](s.ctx(), link.ID)
	if err != nil || stored.ExpiresAt != nil {
		t.Fatalf("stored expiry = %v, err %v, want cleared", stored.ExpiresAt, err)
	}
}

func TestExpiredLinkEditCanKeepItsExpiry(t *testing.T) {
	s := newLinkSetup(t)
	past := time.Now().Add(-2 * time.Hour).Truncate(time.Minute)
	link := models.CatalogLink{
		WorkspaceID: s.workspace.ID, CreatedByMemberID: s.member.ID, PriceListID: s.list.ID,
		Token: "expired-link-token", Title: "Vencido", Scope: models.ScopeFull,
		Active: true, ExpiresAt: &past,
	}
	if err := model.Create(s.ctx(), &link); err != nil {
		t.Fatal(err)
	}

	// Keeping the same (already past) expiry while editing is allowed,
	// down to the minute the form round-trips.
	keep := s.fullInput()
	keep.Title = "Renombrado"
	keep.ExpiresAt = new(past.Format(time.RFC3339))
	updated, err := s.svc.Update(s.ctx(), link, keep)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Title != "Renombrado" {
		t.Fatalf("title = %q, want Renombrado", updated.Title)
	}

	// A different past expiry is still rejected.
	changed := s.fullInput()
	changed.ExpiresAt = new(past.Add(-time.Hour).Format(time.RFC3339))
	if _, err := s.svc.Update(s.ctx(), link, changed); !errors.Is(err, sharelinks.ErrInvalidExpiry) {
		t.Fatalf("changed past expiry err = %v, want ErrInvalidExpiry", err)
	}

	// Moving it to a new future expiry works.
	revived := s.fullInput()
	revived.ExpiresAt = new(time.Now().Add(time.Hour).Format(time.RFC3339))
	if _, err := s.svc.Update(s.ctx(), link, revived); err != nil {
		t.Fatalf("future expiry err = %v, want nil", err)
	}
}

func TestPINHashKeepSetAndClear(t *testing.T) {
	s := newLinkSetup(t)
	ctx := s.ctx()

	in := s.fullInput()
	in.Pin = new("2468")
	link, err := s.svc.Create(s.ctx(), in)
	if err != nil {
		t.Fatal(err)
	}
	if link.PinHash == nil || *link.PinHash == "2468" {
		t.Fatalf("pin must be stored hashed, got %v", link.PinHash)
	}
	if !hash.Check("2468", *link.PinHash) || hash.Check("0000", *link.PinHash) {
		t.Fatal("stored hash must check only the submitted PIN")
	}
	original := *link.PinHash

	// An update without a PIN keeps the current one.
	keep := s.fullInput()
	kept, err := s.svc.Update(s.ctx(), link, keep)
	if err != nil {
		t.Fatal(err)
	}
	if kept.PinHash == nil || *kept.PinHash != original {
		t.Fatalf("kept pin = %v, want the original hash", kept.PinHash)
	}
	empty := s.fullInput()
	empty.Pin = new("")
	kept, err = s.svc.Update(s.ctx(), link, empty)
	if err != nil || kept.PinHash == nil || *kept.PinHash != original {
		t.Fatalf("empty pin kept = %v, err %v, want the original hash kept", kept.PinHash, err)
	}

	// A new PIN replaces the hash.
	reset := s.fullInput()
	reset.Pin = new("1357")
	changed, err := s.svc.Update(ctx, link, reset)
	if err != nil {
		t.Fatal(err)
	}
	if changed.PinHash == nil || *changed.PinHash == original || !hash.Check("1357", *changed.PinHash) {
		t.Fatalf("changed pin = %v, want a fresh hash of the new PIN", changed.PinHash)
	}

	// Clearing removes it, and stays removed on a later keep update.
	clear := s.fullInput()
	clear.ClearPin = true
	cleared, err := s.svc.Update(ctx, link, clear)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.PinHash != nil {
		t.Fatalf("cleared pin = %v, want nil", cleared.PinHash)
	}
	stored, err := model.Find[models.CatalogLink](ctx, link.ID)
	if err != nil || stored.PinHash != nil {
		t.Fatalf("stored pin = %v, err %v, want nil in the row too", stored.PinHash, err)
	}
}

func TestRevokeSoftRevokesAndUpdateReactivates(t *testing.T) {
	s := newLinkSetup(t)
	link, err := s.svc.Create(s.ctx(), s.fullInput())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.svc.Revoke(s.ctx(), s.member, link.ID); err != nil {
		t.Fatal(err)
	}
	stored, err := model.Find[models.CatalogLink](s.ctx(), link.ID)
	if err != nil {
		t.Fatalf("revoked row must survive: %v", err)
	}
	if stored.Active {
		t.Fatal("revoked link must be inactive")
	}
	if _, ok, err := sharelinks.ResolveAvailable(s.ctx(), link.Token); err != nil || ok {
		t.Fatalf("revoked resolve = ok %v, err %v, want unavailable", ok, err)
	}

	// The edit form reactivates it, keeping attribution and token.
	back, err := s.svc.Update(s.ctx(), stored, s.fullInput())
	if err != nil {
		t.Fatal(err)
	}
	if !back.Active || back.Token != link.Token || back.CreatedByMemberID != s.member.ID {
		t.Fatalf("reactivated = %+v, want active with the same token and creator", back)
	}
	if _, ok, err := sharelinks.ResolveAvailable(s.ctx(), link.Token); err != nil || !ok {
		t.Fatalf("reactivated resolve = ok %v, err %v, want available", ok, err)
	}
}

func TestRevokeScopesToOwningMember(t *testing.T) {
	s := newLinkSetup(t)
	otherRep := s.client.Create(factories.WorkspaceMember.Recycle(s.workspace))
	admin := s.client.Create(factories.WorkspaceMember.Recycle(s.workspace).State(factories.Admin))
	link, err := s.svc.Create(s.ctx(), s.fullInput())
	if err != nil {
		t.Fatal(err)
	}

	// Another rep gets ErrLinkNotFound and the link stays active.
	if err := s.svc.Revoke(s.ctx(), otherRep, link.ID); !errors.Is(err, sharelinks.ErrLinkNotFound) {
		t.Fatalf("other rep revoke err = %v, want ErrLinkNotFound", err)
	}
	stored, err := model.Find[models.CatalogLink](s.ctx(), link.ID)
	if err != nil || !stored.Active {
		t.Fatalf("stored = %+v, err %v, want untouched and active", stored, err)
	}

	// The owner revokes; a second revoke of the already-revoked link
	// still succeeds (the single UPDATE matches the row again).
	if err := s.svc.Revoke(s.ctx(), s.member, link.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.Revoke(s.ctx(), s.member, link.ID); err != nil {
		t.Fatalf("second revoke err = %v, want nil (already revoked)", err)
	}

	// An admin may revoke any link in the workspace.
	second, err := s.svc.Create(s.ctx(), s.fullInput())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.svc.Revoke(s.ctx(), admin, second.ID); err != nil {
		t.Fatal(err)
	}
	stored, err = model.Find[models.CatalogLink](s.ctx(), second.ID)
	if err != nil || stored.Active {
		t.Fatalf("admin-revoked = %+v, err %v, want inactive", stored, err)
	}

	// A missing ID is the same ErrLinkNotFound, never a silent success.
	if err := s.svc.Revoke(s.ctx(), s.member, 999_999); !errors.Is(err, sharelinks.ErrLinkNotFound) {
		t.Fatalf("missing revoke err = %v, want ErrLinkNotFound", err)
	}
}

func TestResolveAvailable(t *testing.T) {
	s := newLinkSetup(t)
	ctx := s.ctx()

	open, err := s.svc.Create(ctx, s.fullInput())
	if err != nil {
		t.Fatal(err)
	}
	resolved, ok, err := sharelinks.ResolveAvailable(ctx, open.Token)
	if err != nil || !ok {
		t.Fatalf("open resolve = ok %v, err %v, want available", ok, err)
	}
	if resolved.Link.ID != open.ID || resolved.Workspace.ID != s.workspace.ID || resolved.PriceList.ID != s.list.ID {
		t.Fatalf("resolved = %+v, want the link with its workspace and price list", resolved)
	}

	// A link whose expiry is still ahead resolves; one already past it
	// does not.
	exp := s.fullInput()
	exp.ExpiresAt = new(time.Now().Add(time.Hour).Format(time.RFC3339))
	expiring, err := s.svc.Create(ctx, exp)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := sharelinks.ResolveAvailable(ctx, expiring.Token); err != nil || !ok {
		t.Fatalf("before expiry = ok %v, err %v, want available", ok, err)
	}
	past := time.Now().Add(-time.Hour)
	expired := models.CatalogLink{
		WorkspaceID: s.workspace.ID, CreatedByMemberID: s.member.ID, PriceListID: s.list.ID,
		Token: "expired-resolve-token", Title: "Vencido", Scope: models.ScopeFull,
		Active: true, ExpiresAt: &past,
	}
	if err := model.Create(ctx, &expired); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := sharelinks.ResolveAvailable(ctx, expired.Token); err != nil || ok {
		t.Fatalf("after expiry = ok %v, err %v, want unavailable", ok, err)
	}

	// Inactive and unknown tokens are unavailable without an error.
	inactive := s.fullInput()
	inactive.Active = false
	off, err := s.svc.Create(ctx, inactive)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{off.Token, "no-such-token"} {
		resolved, ok, err := sharelinks.ResolveAvailable(ctx, token)
		if err != nil || ok {
			t.Fatalf("token %q resolve = ok %v, err %v, want unavailable", token, ok, err)
		}
		if resolved.Link.ID != 0 || resolved.Workspace.ID != 0 || resolved.PriceList.ID != 0 {
			t.Fatalf("unavailable resolve = %+v, want the zero Resolved", resolved)
		}
	}
}

func TestResolveAvailablePopulatesLinkRelations(t *testing.T) {
	s := newLinkSetup(t)
	ctx := s.ctx()

	const repPhone = "+54 9 11 1234-5678"
	if err := model.Update(ctx, &s.member, db.Values{"whatsapp_number": repPhone, "active": true}); err != nil {
		t.Fatal(err)
	}
	storedMember, err := model.Find[models.WorkspaceMember](ctx, s.member.ID)
	if err != nil {
		t.Fatal(err)
	}

	open, err := s.svc.Create(ctx, s.fullInput())
	if err != nil {
		t.Fatal(err)
	}
	resolved, ok, err := sharelinks.ResolveAvailable(ctx, open.Token)
	if err != nil || !ok {
		t.Fatalf("resolve = ok %v, err %v, want available", ok, err)
	}
	if resolved.Link.Workspace == nil || resolved.Link.Workspace.ID != s.workspace.ID ||
		resolved.Link.PriceList == nil || resolved.Link.PriceList.ID != s.list.ID {
		t.Fatalf("link relations = workspace %v, price list %v, want both loaded", resolved.Link.Workspace, resolved.Link.PriceList)
	}
	owner := resolved.Link.CreatedByMember
	if owner == nil {
		t.Fatal("link.CreatedByMember = nil, want populated member")
	}
	if owner.ID != storedMember.ID ||
		owner.WorkspaceID != storedMember.WorkspaceID ||
		owner.UserID != storedMember.UserID ||
		owner.Role != storedMember.Role ||
		owner.WhatsappNumber == nil || *owner.WhatsappNumber != repPhone ||
		owner.Active != storedMember.Active ||
		!owner.CreatedAt.Equal(storedMember.CreatedAt) ||
		!owner.UpdatedAt.Equal(storedMember.UpdatedAt) {
		t.Fatalf("link.CreatedByMember = %+v, want %+v", *owner, storedMember)
	}

	// An expired link resolves to the zero Resolved without loading its
	// relations.
	past := time.Now().Add(-time.Hour)
	expired := models.CatalogLink{
		WorkspaceID: s.workspace.ID, CreatedByMemberID: s.member.ID, PriceListID: s.list.ID,
		Token: "expired-relations-token", Title: "Vencido", Scope: models.ScopeFull,
		Active: true, ExpiresAt: &past,
	}
	if err := model.Create(ctx, &expired); err != nil {
		t.Fatal(err)
	}
	resolved, ok, err = sharelinks.ResolveAvailable(ctx, expired.Token)
	if err != nil || ok {
		t.Fatalf("expired resolve = ok %v, err %v, want unavailable", ok, err)
	}
	if resolved.Link.ID != 0 || resolved.Workspace.ID != 0 || resolved.PriceList.ID != 0 ||
		resolved.Link.Workspace != nil || resolved.Link.PriceList != nil || resolved.Link.CreatedByMember != nil {
		t.Fatalf("expired resolve = %+v, want the zero Resolved", resolved)
	}
}

func TestResolveAvailableLink(t *testing.T) {
	s := newLinkSetup(t)
	ctx := s.ctx()

	open, err := s.svc.Create(ctx, s.fullInput())
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := sharelinks.ResolveAvailableLink(ctx, open.Token)
	if err != nil || !ok {
		t.Fatalf("open ResolveAvailableLink = ok %v, err %v, want available", ok, err)
	}
	if got.ID != open.ID || got.WorkspaceID != s.workspace.ID || got.PriceListID != s.list.ID ||
		got.Token != open.Token || got.Scope != open.Scope || !got.Active {
		t.Fatalf("got = %+v, want %+v", got, open)
	}
	if got.Workspace != nil || got.PriceList != nil || got.CreatedByMember != nil {
		t.Fatalf("ResolveAvailableLink should not preload relations, got workspace=%v priceList=%v member=%v",
			got.Workspace, got.PriceList, got.CreatedByMember)
	}

	exp := s.fullInput()
	exp.ExpiresAt = new(time.Now().Add(time.Hour).Format(time.RFC3339))
	expiring, err := s.svc.Create(ctx, exp)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := sharelinks.ResolveAvailableLink(ctx, expiring.Token); err != nil || !ok {
		t.Fatalf("before expiry = ok %v, err %v, want available", ok, err)
	}

	past := time.Now().Add(-time.Hour)
	expired := models.CatalogLink{
		WorkspaceID: s.workspace.ID, CreatedByMemberID: s.member.ID, PriceListID: s.list.ID,
		Token: "expired-resolve-link-token", Title: "Vencido", Scope: models.ScopeFull,
		Active: true, ExpiresAt: &past,
	}
	if err := model.Create(ctx, &expired); err != nil {
		t.Fatal(err)
	}
	inactive := s.fullInput()
	inactive.Active = false
	off, err := s.svc.Create(ctx, inactive)
	if err != nil {
		t.Fatal(err)
	}

	for _, token := range []string{expired.Token, off.Token, "no-such-link-token"} {
		link, ok, err := sharelinks.ResolveAvailableLink(ctx, token)
		if err != nil || ok {
			t.Fatalf("token %q ResolveAvailableLink = ok %v, err %v, want unavailable", token, ok, err)
		}
		if link.ID != 0 {
			t.Fatalf("unavailable ResolveAvailableLink = %+v, want zero CatalogLink", link)
		}
	}
}

func TestEnsureDefaultCreatesOnce(t *testing.T) {
	s := newLinkSetup(t)
	first, err := s.svc.EnsureDefault(s.ctx(), s.member.ID, s.list.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Title != "Catálogo general" || first.Scope != models.ScopeFull || !first.Active ||
		first.PriceListID != s.list.ID || first.CreatedByMemberID != s.member.ID || len(first.Token) != 64 {
		t.Fatalf("default link = %+v", first)
	}
	second, err := s.svc.EnsureDefault(s.ctx(), s.member.ID, s.list.ID)
	if err != nil || second.ID != first.ID {
		t.Fatalf("second EnsureDefault = %+v, err %v, want the same link %d", second, err, first.ID)
	}
	count, err := model.Query[models.CatalogLink]().WhereEq("workspace_id", s.workspace.ID).Count(s.ctx())
	if err != nil || count != 1 {
		t.Fatalf("links = %d, err %v, want exactly one", count, err)
	}

	// A foreign price list rejects the create when no link exists yet.
	foreignList := s.client.Create(factories.PriceList)
	fresh := sharelinks.New(s.client.Create(factories.Workspace).ID)
	if _, err := fresh.EnsureDefault(s.ctx(), s.member.ID, foreignList.ID); !errors.Is(err, sharelinks.ErrPriceListNotFound) {
		t.Fatalf("foreign list err = %v, want ErrPriceListNotFound", err)
	}
}

// The SQL expiry filter must match AvailableAt exactly: strictly after
// now counts, expiring now (or earlier) does not.
func TestEnsureDefaultExpiryBoundary(t *testing.T) {
	s := newLinkSetup(t)
	past, err := s.svc.Create(s.ctx(), s.fullInput())
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(s.ctx(), &past, db.Values{"expires_at": time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	boundary, err := s.svc.Create(s.ctx(), s.fullInput())
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(s.ctx(), &boundary, db.Values{"expires_at": time.Now().Truncate(time.Second)}); err != nil {
		t.Fatal(err)
	}
	future, err := s.svc.Create(s.ctx(), s.fullInput())
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(s.ctx(), &future, db.Values{"expires_at": time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	got, err := s.svc.EnsureDefault(s.ctx(), s.member.ID, s.list.ID)
	if err != nil || got.ID != future.ID {
		t.Fatalf("EnsureDefault = %+v, err %v, want the future-expiry link %d", got, err, future.ID)
	}

	// With no available link left, EnsureDefault creates a fresh one.
	if err := model.Update(s.ctx(), &future, db.Values{"expires_at": time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	created, err := s.svc.EnsureDefault(s.ctx(), s.member.ID, s.list.ID)
	if err != nil || created.ID == future.ID || created.Title != "Catálogo general" {
		t.Fatalf("EnsureDefault after all expired = %+v, err %v, want a new general link", created, err)
	}
}

func TestEditingKeepsPicksHiddenSince(t *testing.T) {
	s := newLinkSetup(t)
	products := s.products(t, 7)
	ids := idsOf(products)
	link, err := s.svc.Create(s.ctx(), s.curatedInput(ids[:5]))
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 6} {
		if err := model.Update(s.ctx(), &products[i], db.Values{"active": false}); err != nil {
			t.Fatal(err)
		}
	}

	choices, err := s.svc.Choices(s.ctx(), &link)
	if err != nil {
		t.Fatal(err)
	}
	if len(choices) != 6 {
		t.Fatalf("choices = %+v, want the five shown products and the hidden pick", choices)
	}
	for _, choice := range choices {
		if choice.Hidden != (choice.ID == ids[0]) {
			t.Fatalf("choice %+v: only the pick hidden since is hidden", choice)
		}
	}

	in := s.curatedInput(ids[:5])
	in.Title = "Otro título"
	if _, err := s.svc.Update(s.ctx(), link, in); err != nil {
		t.Fatalf("renaming a link with a hidden pick: %v", err)
	}
	assertIDs(t, s.picks(t, link.ID), ids[:5])

	in.ProductIDs = append([]int64{ids[6]}, ids[:5]...)
	if _, err := s.svc.Update(s.ctx(), link, in); !errors.Is(err, sharelinks.ErrPicksUnavailable) {
		t.Fatalf("adding a hidden product: err = %v, want ErrPicksUnavailable", err)
	}
	// Taking the hidden pick out is the member's choice, and final.
	in.ProductIDs = ids[1:6]
	if _, err := s.svc.Update(s.ctx(), link, in); err != nil {
		t.Fatal(err)
	}
	in.ProductIDs = ids[:5]
	if _, err := s.svc.Update(s.ctx(), link, in); !errors.Is(err, sharelinks.ErrPicksUnavailable) {
		t.Fatalf("picking it again while hidden: err = %v, want ErrPicksUnavailable", err)
	}
}

// TestLinkValidationPrecedence pins the decode order both read shapes
// share: price list, then expiry, then the pick rules.
func TestLinkValidationPrecedence(t *testing.T) {
	s := newLinkSetup(t)
	products := s.products(t, 6)
	ids := idsOf(products)
	foreignProduct := s.client.Create(factories.Product)
	foreignList := s.client.Create(factories.PriceList)
	past := time.Now().Add(-time.Hour).Format(time.RFC3339)

	cases := []struct {
		name   string
		mutate func(in *sharelinks.Input)
		want   error
	}{
		{"foreign list beats bad expiry (scalar path)", func(in *sharelinks.Input) {
			in.PriceListID = foreignList.ID
			in.ExpiresAt = &past
		}, sharelinks.ErrPriceListNotFound},
		{"bad expiry beats unavailable pick (scalar path)", func(in *sharelinks.Input) {
			in.ProductIDs = append(append([]int64{}, ids[:4]...), foreignProduct.ID)
			in.ExpiresAt = &past
		}, sharelinks.ErrInvalidExpiry},
		{"bad expiry beats out of range (sequential path)", func(in *sharelinks.Input) {
			in.ProductIDs = ids[:4]
			in.ExpiresAt = &past
		}, sharelinks.ErrInvalidExpiry},
		{"foreign list beats out of range (sequential path)", func(in *sharelinks.Input) {
			in.PriceListID = foreignList.ID
			in.ProductIDs = ids[:4]
		}, sharelinks.ErrPriceListNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := s.curatedInput(ids[:5])
			tc.mutate(&in)
			if _, err := s.svc.Create(s.ctx(), in); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

// TestFullLinkNeverBindsProductIDs pins that a full-scope payload's
// ProductIDs are ignored before SQL: 40k IDs would exceed SQLite's
// variable limit if bound, and the stored link picks nothing.
func TestFullLinkNeverBindsProductIDs(t *testing.T) {
	s := newLinkSetup(t)
	in := s.fullInput()
	in.ProductIDs = make([]int64, 40_000)
	for i := range in.ProductIDs {
		in.ProductIDs[i] = int64(i + 1)
	}
	link, err := s.svc.Create(s.ctx(), in)
	if err != nil {
		t.Fatalf("full link with 40k ProductIDs err = %v, want nil", err)
	}
	if picks := s.picks(t, link.ID); len(picks) != 0 {
		t.Fatalf("picks = %v, want none for a full link", picks)
	}
}

func choiceIDs(choices []sharelinks.Choice) []int64 {
	ids := make([]int64, 0, len(choices))
	for _, choice := range choices {
		ids = append(ids, choice.ID)
	}
	return ids
}

func TestChoicesPagePagesSearchesAndAlwaysReturnsPicks(t *testing.T) {
	s := newLinkSetup(t)
	ctx := s.ctx()

	active := make([]models.Product, 0, 55)
	for i := range 55 {
		active = append(active, s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
			p.SKU = fmt.Sprintf("TORN-%03d", i+1)
			p.Name = fmt.Sprintf("Tornillo %03d", i+1)
			p.Active = true
		}))
	}
	hiddenPick := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.SKU = "TOR-HIDDEN"
		p.Name = "Tornillo oculto"
		p.Active = false
	})
	inactive := s.client.Create(factories.Product.Recycle(s.workspace), func(p *models.Product) {
		p.SKU = "TOR-INACTIVE"
		p.Name = "Tornillo inactivo"
		p.Active = false
	})
	foreign := s.client.Create(factories.Product, func(p *models.Product) {
		p.SKU = "TOR-FOREIGN"
		p.Name = "Tornillo ajeno"
		p.Active = true
	})
	// A pick on the last page and a hidden pick: both must ride along on
	// every page and search, or the editor could not remove them.
	picks := []int64{active[54].ID, hiddenPick.ID, foreign.ID}

	page1, err := s.svc.ChoicesPage(ctx, picks, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(page1.Data) != sharelinks.ChoicePageSize || !page1.HasMore ||
		page1.NextPage == nil || *page1.NextPage != 2 || page1.CurrentPage != 1 ||
		page1.PerPage != sharelinks.ChoicePageSize || page1.Query != "" {
		t.Fatalf("page1 = %+v, want a full first page with a next page", page1)
	}
	assertIDs(t, choiceIDs(page1.Data), idsOf(active[:50]))
	// Picks are name-ordered and workspace-scoped: the foreign pick is out.
	if len(page1.Picks) != 2 || page1.Picks[0].ID != active[54].ID || page1.Picks[1].ID != hiddenPick.ID ||
		page1.Picks[0].Hidden || !page1.Picks[1].Hidden {
		t.Fatalf("page1 picks = %+v, want the last-page pick and the hidden pick", page1.Picks)
	}

	page2, err := s.svc.ChoicesPage(ctx, picks, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page2.Data) != 5 || page2.HasMore || page2.NextPage != nil {
		t.Fatalf("page2 = %+v, want the last 5 rows and no next page", page2)
	}
	assertIDs(t, choiceIDs(page2.Data), idsOf(active[50:]))
	assertIDs(t, choiceIDs(page2.Picks), choiceIDs(page1.Picks))

	// Page 0 reads as page 1, and a page past the end is empty, not an error.
	page0, err := s.svc.ChoicesPage(ctx, nil, "", 0)
	if err != nil || page0.CurrentPage != 1 || len(page0.Data) != 50 {
		t.Fatalf("page0 = %+v, err %v, want page 1", page0, err)
	}
	pastEnd, err := s.svc.ChoicesPage(ctx, picks, "", 99)
	if err != nil || len(pastEnd.Data) != 0 || len(pastEnd.Picks) != 2 {
		t.Fatalf("pastEnd = %+v, err %v, want no rows but the picks", pastEnd, err)
	}

	// Every whitespace term must hit name or SKU, case-insensitively.
	found, err := s.svc.ChoicesPage(ctx, picks, "tornillo 003", 1)
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, choiceIDs(found.Data), []int64{active[2].ID})
	if found.Query != "tornillo 003" {
		t.Fatalf("query echo = %q, want the trimmed search", found.Query)
	}
	bySKU, err := s.svc.ChoicesPage(ctx, nil, "torn-004", 1)
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, choiceIDs(bySKU.Data), []int64{active[3].ID})

	// A search with no hits still returns the picks, so they stay removable;
	// inactive and foreign products never appear anywhere.
	none, err := s.svc.ChoicesPage(ctx, picks, "inexistente", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(none.Data) != 0 || len(none.Picks) != 2 {
		t.Fatalf("no-hit page = %+v, want empty data and both picks", none)
	}
	for _, choice := range append(append([]sharelinks.Choice{}, page1.Data...), page1.Picks...) {
		if choice.ID == inactive.ID || choice.ID == foreign.ID {
			t.Fatalf("choice %+v must never be listed", choice)
		}
	}
}
