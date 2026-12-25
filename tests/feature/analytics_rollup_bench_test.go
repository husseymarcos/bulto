package feature_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/intent"
	"app/models"
	"app/tests"
)

type rollupBenchFixture struct {
	ctx       context.Context
	workspace models.Workspace
	admin     models.WorkspaceMember
	rep       models.WorkspaceMember
	allLinks  []models.CatalogLink
	repLinks  []models.CatalogLink
	now       time.Time
	rng30d    intent.Range
}

func seedRollupBenchFixture(tb testing.TB, eventsIn30d, quotesIn30d int) rollupBenchFixture {
	tb.Helper()
	client := tests.New(tb)
	ctx := client.Context()

	workspace := client.Create(factories.Workspace)
	admin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	reps := make([]models.WorkspaceMember, 5)
	for i := range reps {
		reps[i] = client.Create(factories.WorkspaceMember.Recycle(workspace))
	}
	priceList := client.Create(factories.PriceList.Recycle(workspace))

	products := make([]models.Product, 50)
	for i := range products {
		products[i] = client.Create(factories.Product.Recycle(workspace), func(p *models.Product) {
			p.SKU = fmt.Sprintf("BENCH-SKU-%03d", i)
			p.Name = fmt.Sprintf("Benchmark Product %03d", i)
		})
	}

	allLinks := make([]models.CatalogLink, 0, 25)
	repLinks := make([]models.CatalogLink, 0, 5)
	for rIdx, rep := range reps {
		for lIdx := range 5 {
			link := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(priceList), func(l *models.CatalogLink) {
				l.CreatedByMemberID = rep.ID
				l.CreatedByMember = &rep
				l.Token = fmt.Sprintf("bench-link-%d-%d", rIdx, lIdx)
				l.Title = fmt.Sprintf("Catalog Link %d-%d", rIdx, lIdx)
			})
			allLinks = append(allLinks, link)
			if rIdx == 0 {
				repLinks = append(repLinks, link)
			}
		}
	}

	// Reload links with created_by_member.user so Dashboard names match production.
	loadedAll, err := model.Query[models.CatalogLink]().
		WhereEq("workspace_id", workspace.ID).
		With("created_by_member.user").
		OrderBy("id").Get(ctx)
	if err != nil {
		tb.Fatal(err)
	}
	allLinks = loadedAll
	repLinks = nil
	for _, l := range allLinks {
		if l.CreatedByMemberID == reps[0].ID {
			repLinks = append(repLinks, l)
		}
	}

	loc := intent.Location()
	now := time.Date(2026, 6, 15, 15, 0, 0, 0, loc)
	today := intent.DayStart(now)
	from30d := today.AddDate(0, 0, -29)
	rng30d, err := intent.ParseRange(from30d.Format(time.DateOnly), today.Format(time.DateOnly), now)
	if err != nil {
		tb.Fatal(err)
	}

	prng := rand.New(rand.NewPCG(20260615, 42))

	// Seed events across 60 days: eventsIn30d inside the 30-day window plus 25% more in days 31..60.
	totalEvents := eventsIn30d + eventsIn30d/4
	eventBatch := make([]models.CatalogEvent, 0, 500)
	flushEvents := func() {
		if len(eventBatch) == 0 {
			return
		}
		if err := model.InsertMany(ctx, eventBatch); err != nil {
			tb.Fatal(err)
		}
		eventBatch = eventBatch[:0]
	}

	sessionCount := max(eventsIn30d/8, 100)
	eventTypes := []models.EventType{
		models.EventLinkOpen,
		models.EventProductView,
		models.EventProductView,
		models.EventProductView,
		models.EventAddToCart,
		models.EventSearch,
	}

	err = db.Transaction(ctx, func(txCtx context.Context) error {
		ctx = txCtx
		for i := range totalEvents {
			var dayOffset int
			if i < eventsIn30d {
				dayOffset = prng.IntN(30)
			} else {
				dayOffset = 30 + prng.IntN(30)
			}
			secOfDay := prng.IntN(86400)
			at := today.AddDate(0, 0, -dayOffset).Add(time.Duration(secOfDay) * time.Second).UTC()
			link := allLinks[prng.IntN(len(allLinks))]
			evType := eventTypes[prng.IntN(len(eventTypes))]
			var prodID *int64
			meta := map[string]string{}
			switch evType {
			case models.EventProductView, models.EventAddToCart:
				id := products[prng.IntN(len(products))].ID
				prodID = &id
			case models.EventSearch:
				meta["query"] = fmt.Sprintf("term-%d", prng.IntN(50))
			}
			session := fmt.Sprintf("sess-%06d", prng.IntN(sessionCount))
			ev := models.CatalogEvent{
				WorkspaceID:   workspace.ID,
				CatalogLinkID: link.ID,
				ProductID:     prodID,
				EventType:     evType,
				SessionHash:   session,
				OccurredAt:    at,
			}
			ev.Metadata.V = meta
			eventBatch = append(eventBatch, ev)
			if len(eventBatch) >= 500 {
				flushEvents()
			}
		}
		flushEvents()

		// Seed quotes across 60 days: quotesIn30d inside the 30-day window plus 25% more in days 31..60.
		totalQuotes := quotesIn30d + quotesIn30d/4
		statuses := []models.QuoteStatus{models.QuoteNew, models.QuoteContacted, models.QuoteClosed}
		quoteBatch := make([]models.QuoteRequest, 0, 200)
		flushQuotes := func() {
			if len(quoteBatch) == 0 {
				return
			}
			if err := model.InsertMany(ctx, quoteBatch); err != nil {
				tb.Fatal(err)
			}
			quoteBatch = quoteBatch[:0]
		}
		for i := range totalQuotes {
			var dayOffset int
			if i < quotesIn30d {
				dayOffset = prng.IntN(30)
			} else {
				dayOffset = 30 + prng.IntN(30)
			}
			secOfDay := prng.IntN(86400)
			at := today.AddDate(0, 0, -dayOffset).Add(time.Duration(secOfDay) * time.Second).UTC()
			link := allLinks[prng.IntN(len(allLinks))]
			itemCount := 1 + prng.IntN(4)
			items := make([]models.QuoteItem, itemCount)
			for j := range itemCount {
				p := products[prng.IntN(len(products))]
				items[j] = models.QuoteItem{
					ProductID: p.ID,
					SKU:       p.SKU,
					Name:      p.Name,
					Packs:     int64(1 + prng.IntN(5)),
				}
			}
			currency := models.ARS
			if prng.IntN(10) == 0 {
				currency = models.USD
			}
			totalCents := int64(1+prng.IntN(500)) * 1000
			if prng.IntN(20) == 0 {
				totalCents = 0
			}
			q := models.QuoteRequest{
				WorkspaceID:   workspace.ID,
				CatalogLinkID: link.ID,
				RepMemberID:   link.CreatedByMemberID,
				BuyerName:     "Buyer Bench",
				BuyerPhone:    "5491112345678",
				Currency:      currency,
				TotalCents:    totalCents,
				Status:        statuses[prng.IntN(len(statuses))],
				CreatedAt:     at,
				UpdatedAt:     at,
			}
			q.Items.V = items
			quoteBatch = append(quoteBatch, q)
			if len(quoteBatch) >= 200 {
				flushQuotes()
			}
		}
		flushQuotes()
		return nil
	})
	if err != nil {
		tb.Fatal(err)
	}

	return rollupBenchFixture{
		ctx:       client.Context(),
		workspace: workspace,
		admin:     admin,
		rep:       reps[0],
		allLinks:  allLinks,
		repLinks:  repLinks,
		now:       now,
		rng30d:    rng30d,
	}
}

func BenchmarkAnalyticsAndDashboard80kEvents10kQuotes(b *testing.B) {
	f := seedRollupBenchFixture(b, 80_000, 10_000)

	adminMetrics := intent.NewMetrics(f.admin, f.allLinks).AllWorkspaceLinks()
	repMetrics := intent.NewMetrics(f.rep, f.repLinks)
	singleMetrics := intent.NewMetrics(f.admin, f.allLinks[:1])

	// Benchmark only reads that are right at this size.
	assertMatchesOracle(b, f.ctx, "admin", f.admin, f.allLinks, f.rng30d, f.now)
	assertMatchesOracle(b, f.ctx, "rep", f.rep, f.repLinks, f.rng30d, f.now)
	assertMatchesOracle(b, f.ctx, "single link", f.admin, f.allLinks[:1], f.rng30d, f.now)

	b.Run("AnalyticsAdmin30d", func(b *testing.B) {
		for b.Loop() {
			if _, err := adminMetrics.Analytics(f.ctx, f.rng30d); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("AnalyticsRep30d", func(b *testing.B) {
		for b.Loop() {
			if _, err := repMetrics.Analytics(f.ctx, f.rng30d); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("AnalyticsSingleLink30d", func(b *testing.B) {
		for b.Loop() {
			if _, err := singleMetrics.Analytics(f.ctx, f.rng30d); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("DashboardAdmin", func(b *testing.B) {
		for b.Loop() {
			if _, err := adminMetrics.Dashboard(f.ctx, f.now, models.ARS); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("DashboardRep", func(b *testing.B) {
		for b.Loop() {
			if _, err := repMetrics.Dashboard(f.ctx, f.now, models.ARS); err != nil {
				b.Fatal(err)
			}
		}
	})
}
