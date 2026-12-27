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

// PageQuote includes just the link and seller details shown in the inbox.
type PageQuote struct {
	Quote
	CatalogLink *linkSummary `json:"catalog_link,omitzero"`
	RepMember   *repSummary  `json:"rep_member,omitzero"`
}

type linkSummary struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type repSummary struct {
	ID   int64        `json:"id"`
	User *userSummary `json:"user,omitzero"`
}

type userSummary struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// countsPivot aggregates the visible inbox into the single row Page drives
// FROM for its Counts: per-status sums plus MAX(workspace_id) as the join
// key (the aggregate always yields one row; its key is NULL exactly when
// the visible set is empty, and the sums are NULL over an empty set, so
// Page reads zero Counts from the guard row that case produces).
func (i Inbox) countsPivot() *db.Query {
	query := db.Table("quote_requests").
		SelectRaw("max(quote_requests.workspace_id) as workspace_id").
		SelectRaw("sum(case when quote_requests.status = ? then 1 else 0 end) as cnt_new", models.QuoteNew).
		SelectRaw("sum(case when quote_requests.status = ? then 1 else 0 end) as cnt_contacted", models.QuoteContacted).
		SelectRaw("sum(case when quote_requests.status = ? then 1 else 0 end) as cnt_closed", models.QuoteClosed).
		WhereEq("quote_requests.workspace_id", i.member.WorkspaceID)
	if !i.member.IsAdmin() {
		query = query.WhereEq("quote_requests.rep_member_id", i.member.ID)
	}
	return query
}

// Page returns one page of quotes, newest first, with their link and rep,
// plus the inbox Counts (all statuses, visible scope) read from the same
// statement's pivot. An empty status lists them all. The pivot drives FROM
// and the page set LEFT JOINs onto it, so the pivot row always survives:
// when the page is empty (nothing visible, a filter matching none of the
// member's quotes, or a page past the end) it stands alone as a guard row
// carrying the Counts with NULL quote columns, filtered out before the
// paginator is built. The page limit lives inside the page set; the outer
// query carries none, so it cannot truncate the guard row plus its page.
func (i Inbox) Page(ctx context.Context, status models.QuoteStatus, page pagination.Page) (*pagination.SimplePaginator[PageQuote], Counts, error) {
	raw, err := db.TableSub(i.countsPivot(), "counts").
		LeftJoinSub(i.pageSet(status, page), "page", "page.workspace_id", "=", "counts.workspace_id").
		LeftJoinOn("catalog_links", func(q *db.Query) *db.Query {
			return q.WhereColumn("catalog_links.id", "=", "page.catalog_link_id").
				WhereColumn("catalog_links.workspace_id", "=", "page.workspace_id")
		}).
		LeftJoinOn("workspace_members", func(q *db.Query) *db.Query {
			return q.WhereColumn("workspace_members.id", "=", "page.rep_member_id").
				WhereColumn("workspace_members.workspace_id", "=", "page.workspace_id")
		}).
		LeftJoin("users", "users.id", "=", "workspace_members.user_id").
		Select("page.*", "catalog_links.title as link_title", "catalog_links.client_label as link_client_label",
			"workspace_members.user_id as rep_user_id", "users.name as rep_user_name",
			"counts.cnt_new as cnt_new", "counts.cnt_contacted as cnt_contacted", "counts.cnt_closed as cnt_closed").
		OrderByDesc("page.created_at").OrderByDesc("page.id").
		Get[guardRow](ctx)
	if err != nil {
		return nil, Counts{}, err
	}
	// The pivot aggregate always yields one row and the LEFT JOIN keeps
	// it, so raw is never empty: raw[0] carries the Counts whether it is
	// a page row or the lone guard row.
	var counts Counts
	if len(raw) > 0 {
		counts = Counts{
			New:       deref(raw[0].CntNew),
			Contacted: deref(raw[0].CntContacted),
			Closed:    deref(raw[0].CntClosed),
		}
		counts.All = counts.New + counts.Contacted + counts.Closed
	}
	rows := make([]pageRow, 0, len(raw))
	for _, row := range raw {
		if row.ID == nil {
			continue
		}
		rows = append(rows, row.toPageRow())
	}
	return pagination.NewSimple(rows, page).Map(pageQuoteOf), counts, nil
}

// pageSet is the derived page of quote rows Page LEFT JOINs onto the
// counts pivot: the visible quotes for one status (all statuses when
// empty), newest first, bounded to one row past the page inside the
// subquery. The unfiltered admin page keeps its pageKeys walks, which
// bound the set the same way.
func (i Inbox) pageSet(status models.QuoteStatus, page pagination.Page) *db.Query {
	query := db.Table("quote_requests").
		Select("quote_requests.*").
		WhereEq("quote_requests.workspace_id", i.member.WorkspaceID)
	if status == "" && i.member.IsAdmin() {
		return query.JoinSub(i.pageKeys(page), "page_keys", "quote_requests.id", "=", "page_keys.id")
	}
	if !i.member.IsAdmin() {
		query = query.WhereEq("quote_requests.rep_member_id", i.member.ID)
	}
	if status != "" {
		query = query.WhereEq("quote_requests.status", status)
	}
	return query.
		OrderByDesc("quote_requests.created_at").OrderByDesc("quote_requests.id").
		Limit(max(page.Size, 1) + 1).Offset(page.Offset())
}

func deref[T any](v *T) T {
	if v == nil {
		var zero T
		return zero
	}
	return *v
}

func pageQuoteOf(row pageRow) PageQuote {
	item := PageQuote{Quote: readWithLabel(row.QuoteRequest, row.LinkClientLabel)}
	if row.LinkTitle != nil {
		item.CatalogLink = &linkSummary{ID: row.CatalogLinkID, Title: *row.LinkTitle}
	}
	if row.RepUserID != nil {
		item.RepMember = &repSummary{ID: row.RepMemberID}
		if row.RepUserName != nil {
			item.RepMember.User = &userSummary{ID: *row.RepUserID, Name: *row.RepUserName}
		}
	}
	return item
}

func (i Inbox) visible() *model.Builder[models.QuoteRequest] {
	return models.QuoteRequestsVisibleTo(i.member)(model.Query[models.QuoteRequest]())
}

func read(quote models.QuoteRequest) Quote {
	var clientLabel *string
	if quote.CatalogLink != nil {
		clientLabel = quote.CatalogLink.ClientLabel
	}
	return readWithLabel(quote, clientLabel)
}

func readWithLabel(quote models.QuoteRequest, clientLabel *string) Quote {
	display, link := phone.DisplayAndURL(quote.BuyerPhone)
	return Quote{
		QuoteRequest:      quote,
		BuyerLabel:        cmp.Or(models.BuyerName(quote.BuyerName, clientLabel), "Sin nombre"),
		BuyerPhoneDisplay: display,
		BuyerWhatsAppURL:  link,
		Priced:            quote.Priced(),
	}
}

type pageRow struct {
	models.QuoteRequest
	LinkTitle       *string `db:"link_title"`
	LinkClientLabel *string `db:"link_client_label"`
	RepUserID       *int64  `db:"rep_user_id"`
	RepUserName     *string `db:"rep_user_name"`
	CntNew          *int    `db:"cnt_new"`
	CntContacted    *int    `db:"cnt_contacted"`
	CntClosed       *int    `db:"cnt_closed"`
}

// guardRow is Page's scan shape: a pointer mirror of every quote column
// plus the link, rep and counts columns pageRow carries. Page drives FROM
// the counts pivot, so an empty page yields one guard row whose quote
// columns are all NULL — the non-pointer QuoteRequest in pageRow cannot
// scan those. The sentinel is a NULL ID; Page filters guard rows out and
// converts real rows with toPageRow, leaving the hot-path decode
// (pageRow, pageQuoteOf) unchanged.
type guardRow struct {
	ID            *int64                       `db:"id"`
	WorkspaceID   *int64                       `db:"workspace_id"`
	CatalogLinkID *int64                       `db:"catalog_link_id"`
	RepMemberID   *int64                       `db:"rep_member_id"`
	BuyerName     *string                      `db:"buyer_name"`
	BuyerPhone    *string                      `db:"buyer_phone"`
	BuyerNote     *string                      `db:"buyer_note"`
	Currency      *models.Currency             `db:"currency"`
	TotalCents    *int64                       `db:"total_cents"`
	Items         *db.JSON[[]models.QuoteItem] `db:"items_json"`
	Status        *models.QuoteStatus          `db:"status"`
	CreatedAt     *time.Time                   `db:"created_at"`
	UpdatedAt     *time.Time                   `db:"updated_at"`

	LinkTitle       *string `db:"link_title"`
	LinkClientLabel *string `db:"link_client_label"`
	RepUserID       *int64  `db:"rep_user_id"`
	RepUserName     *string `db:"rep_user_name"`
	CntNew          *int    `db:"cnt_new"`
	CntContacted    *int    `db:"cnt_contacted"`
	CntClosed       *int    `db:"cnt_closed"`
}

// toPageRow converts a real page row (non-NULL ID) into the hot-path shape.
func (r guardRow) toPageRow() pageRow {
	return pageRow{
		QuoteRequest: models.QuoteRequest{
			ID:            deref(r.ID),
			WorkspaceID:   deref(r.WorkspaceID),
			CatalogLinkID: deref(r.CatalogLinkID),
			RepMemberID:   deref(r.RepMemberID),
			BuyerName:     deref(r.BuyerName),
			BuyerPhone:    deref(r.BuyerPhone),
			BuyerNote:     r.BuyerNote,
			Currency:      deref(r.Currency),
			TotalCents:    deref(r.TotalCents),
			Items:         deref(r.Items),
			Status:        deref(r.Status),
			CreatedAt:     deref(r.CreatedAt),
			UpdatedAt:     deref(r.UpdatedAt),
		},
		LinkTitle:       r.LinkTitle,
		LinkClientLabel: r.LinkClientLabel,
		RepUserID:       r.RepUserID,
		RepUserName:     r.RepUserName,
		CntNew:          r.CntNew,
		CntContacted:    r.CntContacted,
		CntClosed:       r.CntClosed,
	}
}

// pageKeys bounds the unfiltered admin page before joining the quote details.
// Each status walks the (workspace_id, status, created_at) index newest first.
// UNION ALL keeps all walks in one snapshot if a quote changes status.
func (i Inbox) pageKeys(page pagination.Page) *db.Query {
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
	return walks.
		OrderByDesc("created_at").OrderByDesc("id").
		Limit(size + 1).Offset(page.Offset())
}
