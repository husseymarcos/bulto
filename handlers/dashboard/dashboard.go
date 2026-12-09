package dashboard

import (
	"sort"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/handlers/analytics"
	"app/models"
)

const (
	seriesDays    = 30
	activityWeeks = 7
	breakdownSize = 4
)

type kpi struct {
	Current  int64 `json:"current"`
	Previous int64 `json:"previous"`
}

type point struct {
	Date       string `json:"date"`
	TotalCents int64  `json:"total_cents"`
}

type revenue struct {
	Currency      models.Currency `json:"currency"`
	TotalCents    int64           `json:"total_cents"`
	PreviousCents int64           `json:"previous_cents"`
	Points        []point         `json:"points"`
}

type share struct {
	Label  string `json:"label"`
	Quotes int64  `json:"quotes"`
}

type week struct {
	Start  string `json:"start"`
	Opens  int64  `json:"opens"`
	Views  int64  `json:"views"`
	Quotes int64  `json:"quotes"`
}

// Show is a workspace's home: the last week against the one before, quoted
// value over the last 30 days, and where quotes stand. Reps see the same page
// computed over their own links and quotes only.
func Show(r *web.Request) *web.Response {
	workspace, member, err := admin.MemberWorkspace(r)
	if err != nil {
		return web.Fail(err)
	}

	links, err := models.CatalogLinksVisibleTo(member)(model.Query[models.CatalogLink]()).
		With("created_by_member.user").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	linkIDs := make([]int64, 0, len(links))
	for _, link := range links {
		linkIDs = append(linkIDs, link.ID)
	}

	loc := analytics.Location()
	now := time.Now().In(loc)
	tomorrow := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, loc)
	weekAgo := tomorrow.AddDate(0, 0, -7)
	twoWeeksAgo := tomorrow.AddDate(0, 0, -14)
	seriesStart := tomorrow.AddDate(0, 0, -seriesDays)
	previousSeriesStart := seriesStart.AddDate(0, 0, -seriesDays)
	activityStart := tomorrow.AddDate(0, 0, -7*activityWeeks)

	quotes, err := models.QuoteRequestsVisibleTo(member)(model.Query[models.QuoteRequest]()).
		WhereGe("created_at", earliest(previousSeriesStart, activityStart)).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	events := func(from, to time.Time) *model.Builder[models.CatalogEvent] {
		return model.Query[models.CatalogEvent]().
			WhereEq("workspace_id", workspace.ID).
			WhereIn("catalog_link_id", linkIDs).
			WhereGe("occurred_at", from).
			WhereLt("occurred_at", to)
	}
	sessions := func(from, to time.Time) (int64, error) {
		n, err := events(from, to).CountDistinct(r, "session_hash")
		return int64(n), err
	}
	sessionsNow, err := sessions(weekAgo, tomorrow)
	if err != nil {
		return web.Fail(err)
	}
	sessionsBefore, err := sessions(twoWeeksAgo, weekAgo)
	if err != nil {
		return web.Fail(err)
	}

	weeks := make([]week, activityWeeks)
	for i := range weeks {
		start := activityStart.AddDate(0, 0, 7*i)
		end := start.AddDate(0, 0, 7)
		weeks[i].Start = start.Format(time.DateOnly)
		for eventType, total := range map[models.EventType]*int64{
			models.EventLinkOpen: &weeks[i].Opens, models.EventProductView: &weeks[i].Views,
		} {
			n, err := events(start, end).WhereEq("event_type", eventType).Count(r)
			if err != nil {
				return web.Fail(err)
			}
			*total = int64(n)
		}
	}

	var quotesNow, quotesBefore, valueNow, valueBefore, countedNow, countedBefore int64
	series := revenue{Currency: workspace.DefaultCurrency, Points: make([]point, seriesDays)}
	for i := range series.Points {
		series.Points[i].Date = seriesStart.AddDate(0, 0, i).Format(time.DateOnly)
	}
	statuses := map[models.QuoteStatus]int64{}
	byRep := map[int64]int64{}
	byLink := map[int64]int64{}
	for _, quote := range quotes {
		at := quote.CreatedAt.In(loc)
		if !at.Before(tomorrow) {
			continue
		}
		sameCurrency := quote.Currency == workspace.DefaultCurrency && quote.TotalCents > 0

		switch {
		case !at.Before(weekAgo):
			quotesNow++
			if sameCurrency {
				valueNow += quote.TotalCents
				countedNow++
			}
		case !at.Before(twoWeeksAgo):
			quotesBefore++
			if sameCurrency {
				valueBefore += quote.TotalCents
				countedBefore++
			}
		}

		if !at.Before(activityStart) {
			weeks[int(at.Sub(activityStart).Hours()/24)/7].Quotes++
		}

		if at.Before(seriesStart) {
			if sameCurrency {
				series.PreviousCents += quote.TotalCents
			}
			continue
		}
		statuses[quote.Status]++
		byRep[quote.RepMemberID]++
		byLink[quote.CatalogLinkID]++
		if sameCurrency {
			series.TotalCents += quote.TotalCents
			day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, loc)
			series.Points[int(day.Sub(seriesStart).Hours()/24+0.5)].TotalCents += quote.TotalCents
		}
	}

	repNames := map[int64]string{}
	linkNames := map[int64]string{}
	for _, link := range links {
		linkNames[link.ID] = link.Title
		if link.ClientLabel != nil && *link.ClientLabel != "" {
			linkNames[link.ID] = *link.ClientLabel
		}
		if link.CreatedByMember != nil && link.CreatedByMember.User != nil {
			repNames[link.CreatedByMemberID] = link.CreatedByMember.User.Name
		}
	}

	return inertia.Render("Admin/Dashboard", inertia.Props{
		"workspace":   workspace,
		"member_role": member.Role,
		"kpis": map[string]kpi{
			"quotes":     {Current: quotesNow, Previous: quotesBefore},
			"conversion": {Current: percent(quotesNow, sessionsNow), Previous: percent(quotesBefore, sessionsBefore)},
			"average":    {Current: average(valueNow, countedNow), Previous: average(valueBefore, countedBefore)},
		},
		"revenue": series,
		"statuses": []share{
			{Label: string(models.QuoteNew), Quotes: statuses[models.QuoteNew]},
			{Label: string(models.QuoteContacted), Quotes: statuses[models.QuoteContacted]},
			{Label: string(models.QuoteClosed), Quotes: statuses[models.QuoteClosed]},
		},
		"by_rep":   top(byRep, repNames),
		"by_link":  top(byLink, linkNames),
		"activity": weeks,
	})
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func percent(part, whole int64) int64 {
	if whole == 0 {
		return 0
	}
	return part * 100 / whole
}

func average(total, count int64) int64 {
	if count == 0 {
		return 0
	}
	return total / count
}

func top(counts map[int64]int64, names map[int64]string) []share {
	out := make([]share, 0, len(counts))
	for id, n := range counts {
		label := names[id]
		if label == "" {
			label = "Sin nombre"
		}
		out = append(out, share{Label: label, Quotes: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Quotes != out[j].Quotes {
			return out[i].Quotes > out[j].Quotes
		}
		return out[i].Label < out[j].Label
	})
	if len(out) > breakdownSize {
		rest := share{Label: "Otros"}
		for _, row := range out[breakdownSize-1:] {
			rest.Quotes += row.Quotes
		}
		out = append(out[:breakdownSize-1], rest)
	}
	return out
}
