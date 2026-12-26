// Package quoteinbox reads the quotes a workspace received, for one member.
// The member's role decides which ones: an admin sees them all and a rep only
// those that came in through their own share links. Every count and list of
// received quotes comes from here, so they always agree.
package quoteinbox

import (
	"cmp"
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/pagination"

	"app/internal/phone"
	"app/models"
)

// Statuses is every status a quote can have, in the order it goes through them.
var Statuses = []models.QuoteStatus{models.QuoteNew, models.QuoteContacted, models.QuoteClosed}

// Quote is a received quote as members read it.
type Quote struct {
	models.QuoteRequest
	BuyerLabel        string `json:"buyer_label"`
	BuyerPhoneDisplay string `json:"buyer_phone_display"`
	BuyerWhatsAppURL  string `json:"buyer_whatsapp_url"`
	// Priced is false while the rep still has to quote the order.
	Priced bool `json:"priced"`
}

// Counts tallies quotes per status. All is the sum of the others, so the
// inbox tabs always add up.
type Counts struct {
	All       int `json:"all"`
	New       int `json:"new"`
	Contacted int `json:"contacted"`
	Closed    int `json:"closed"`
}

// Inbox is the quotes one member may see. Build one with For.
type Inbox struct {
	member models.WorkspaceMember
}

func For(member models.WorkspaceMember) Inbox {
	return Inbox{member: member}
}

// Unanswered counts the quotes nobody has replied to yet.
func (i Inbox) Unanswered(ctx context.Context) (int, error) {
	return i.visible().WhereEq("status", models.QuoteNew).Count(ctx)
}

// UnansweredCapped counts unanswered quotes like Unanswered, but stops at
// limit: the result is min(actual, limit). The nav badge it feeds never
// shows more than 99, so an exact count is wasted work once a workspace
// accumulates thousands of abandoned new quotes. It reads one id per
// matching quote through the same visible() scope, one row past the cap,
// so the scan never walks more than limit+1 index entries.
func (i Inbox) UnansweredCapped(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		return 0, nil
	}
	type idRow struct {
		ID int64 `db:"id"`
	}
	rows, err := i.visible().WhereEq("status", models.QuoteNew).Select("id").Limit(limit + 1).Get[idRow](ctx)
	if err != nil {
		return 0, err
	}
	return min(len(rows), limit), nil
}

func (i Inbox) Counts(ctx context.Context) (Counts, error) {
	type statusRow struct {
		Status models.QuoteStatus `db:"status"`
		Total  int                `db:"total"`
	}
	rows, err := i.visible().
		Select("status").
		SelectRaw("COUNT(*) AS total").
		GroupBy("status").
		Get[statusRow](ctx)
	if err != nil {
		return Counts{}, err
	}
	var counts Counts
	for _, row := range rows {
		switch row.Status {
		case models.QuoteNew:
			counts.New = row.Total
		case models.QuoteContacted:
			counts.Contacted = row.Total
		case models.QuoteClosed:
			counts.Closed = row.Total
		}
	}
	counts.All = counts.New + counts.Contacted + counts.Closed
	return counts, nil
}

// LatestUnanswered returns up to limit unanswered quotes, newest first.
func (i Inbox) LatestUnanswered(ctx context.Context, limit int) ([]Quote, error) {
	rows, err := i.visible().WhereEq("status", models.QuoteNew).With("catalog_link").
		OrderByDesc("created_at").OrderByDesc("id").Limit(limit).Get(ctx)
	if err != nil {
		return nil, err
	}
	quotes := make([]Quote, len(rows))
	for n, row := range rows {
		quotes[n] = read(row)
	}
	return quotes, nil
}

// LatestUnansweredForLinks returns up to limit unanswered quotes, newest
// first, resolving each quote's CatalogLink from the caller's already-loaded
// links slice instead of eager-loading catalog_links again.
func (i Inbox) LatestUnansweredForLinks(ctx context.Context, limit int, links []models.CatalogLink) ([]Quote, error) {
	rows, err := i.visible().WhereEq("status", models.QuoteNew).
		OrderByDesc("created_at").OrderByDesc("id").Limit(limit).Get(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*models.CatalogLink, len(links))
	for idx := range links {
		byID[links[idx].ID] = &links[idx]
	}
	quotes := make([]Quote, len(rows))
	for n, row := range rows {
		if link, ok := byID[row.CatalogLinkID]; ok {
			row.CatalogLink = link
		}
		quotes[n] = read(row)
	}
	return quotes, nil
}

// Page returns one page of quotes, newest first, with their link and rep. An
// empty status lists them all.
func (i Inbox) Page(ctx context.Context, status models.QuoteStatus, page pagination.Page) (*pagination.SimplePaginator[Quote], error) {
	var rows *pagination.SimplePaginator[models.QuoteRequest]
	var err error
	if status == "" && i.member.IsAdmin() {
		rows, err = i.mergedPage(ctx, page)
	} else {
		query := i.visible()
		if status != "" {
			query = query.WhereEq("status", status)
		}
		rows, err = query.With("catalog_link", "rep_member.user").
			OrderByDesc("created_at").OrderByDesc("id").SimplePaginate(ctx, page)
	}
	if err != nil {
		return nil, err
	}
	return rows.Map(read), nil
}

func (i Inbox) visible() *model.Builder[models.QuoteRequest] {
	return models.QuoteRequestsVisibleTo(i.member)(model.Query[models.QuoteRequest]())
}

func read(quote models.QuoteRequest) Quote {
	var clientLabel *string
	if quote.CatalogLink != nil {
		clientLabel = quote.CatalogLink.ClientLabel
	}
	display, link := phone.DisplayAndURL(quote.BuyerPhone)
	return Quote{
		QuoteRequest:      quote,
		BuyerLabel:        cmp.Or(models.BuyerName(quote.BuyerName, clientLabel), "Sin nombre"),
		BuyerPhoneDisplay: display,
		BuyerWhatsAppURL:  link,
		Priced:            quote.Priced(),
	}
}

// mergedPage loads one unfiltered inbox page for an admin. Ordering the
// whole workspace by created_at in SQL cannot use the
// (workspace_id, status, created_at) index — status is not pinned — so
// the database sorts every quote row before applying the page limit.
// Instead one UNION ALL statement walks each status through that index
// newest-first, stopping each walk after offset+page+1 rows, and the
// outer order and limit apply the page. Sharing one statement gives the
// walks one snapshot on SQLite and PostgreSQL alike, so a quote that
// changes status while the page loads can neither appear twice nor
// vanish, exactly as with the single query this replaces. The page's
// ids then eager-load with their relations and restore the statement's
// order. Filtered and rep listings keep the single-query path: the
// status filter pins the same index, and a rep's scope pins
// (workspace_id, rep_member_id, created_at) instead.
func (i Inbox) mergedPage(ctx context.Context, page pagination.Page) (*pagination.SimplePaginator[models.QuoteRequest], error) {
	size := max(page.Size, 1)
	bound := page.Offset() + size + 1
	var walks *db.Query
	for n, status := range Statuses {
		branch := db.TableSub(
			db.Table("quote_requests").
				Select("id", "created_at").
				WhereEq("workspace_id", i.member.WorkspaceID).
				WhereEq("status", status).
				OrderByDesc("created_at").OrderByDesc("id").
				Limit(bound),
			"status_walk")
		if n == 0 {
			walks = branch
		} else {
			walks = walks.UnionAll(branch)
		}
	}
	type pageRow struct {
		ID        int64     `db:"id"`
		CreatedAt time.Time `db:"created_at"`
	}
	keys, err := walks.OrderByDesc("created_at").OrderByDesc("id").
		Limit(size + 1).Offset(page.Offset()).Get[pageRow](ctx)
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return pagination.NewSimple([]models.QuoteRequest{}, page), nil
	}
	ids := make([]int64, len(keys))
	for i, key := range keys {
		ids[i] = key.ID
	}
	rows, err := i.visible().WhereIn("id", ids).
		With("catalog_link", "rep_member.user").Get(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]models.QuoteRequest, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	ordered := make([]models.QuoteRequest, 0, len(ids))
	for _, id := range ids {
		if row, ok := byID[id]; ok {
			ordered = append(ordered, row)
		}
	}
	return pagination.NewSimple(ordered, page), nil
}
