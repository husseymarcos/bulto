// Package sharelinks owns the share-link lifecycle: creating and editing
// catalog links (/c/{token}), their curated product picks, PIN and expiry
// rules, soft revocation, and resolving a public token to the link buyers
// may open. Everything it writes is scoped to one workspace. Revoke also
// takes the acting member and applies models.CatalogLinksVisibleTo
// itself, so a rep revokes only their own links; Create and Update still
// receive links the caller loaded inside that scope (through
// admin.Access.Links).
//
// Like catalogwrite, a Service never opens a transaction itself: callers
// run its writes inside the transaction that already serializes the
// request (the links handler inside admin.Transaction, onboarding inside
// admin.Write). Rule failures are sentinel errors (matching with
// errors.Is); HTTP adapters map them onto form fields. Anything else is
// infrastructure and passes through as-is.
package sharelinks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/pagination"

	"app/models"
	"app/tokens"
)

var (
	ErrPriceListNotFound = errors.New("sharelinks: price list not found in this workspace")
	ErrLinkNotFound      = errors.New("sharelinks: link not found in this workspace")
	ErrInvalidExpiry     = errors.New("sharelinks: expiry must be a valid future date-time")
	ErrPicksOutOfRange   = errors.New("sharelinks: curated picks must number between 5 and 20")
	ErrPicksUnavailable  = errors.New("sharelinks: every pick must be an active product in this workspace")
	ErrTokenCollision    = errors.New("sharelinks: could not generate a unique token")
)

// Input is one create-or-edit payload for a share link. Pin is a pointer
// so updates can tell "keep the current PIN" (nil or empty) from "set a
// new one" (non-empty); ClearPin removes it instead. ExpiresAt arrives as
// a raw date-time string (RFC 3339 from the page's datetime input) and is
// parsed here; nil or empty clears the expiry. CreatedByMemberID is only
// used by Create.
type Input struct {
	Title             string
	ClientLabel       *string
	PriceListID       int64
	Scope             models.LinkScope
	ProductIDs        []int64
	Pin               *string
	ClearPin          bool
	ExpiresAt         *string
	Active            bool
	CreatedByMemberID int64
}

// Service is the share-link lifecycle for one workspace. The zero value
// is not usable; build one with New.
type Service struct {
	workspaceID int64
}

func New(workspaceID int64) Service {
	return Service{workspaceID: workspaceID}
}

func (s Service) scoped() *model.Builder[models.CatalogLink] {
	return model.Query[models.CatalogLink]().WhereEq("workspace_id", s.workspaceID)
}

// Create stores a new link under a fresh random token (retrying on the
// rare collision), then records its curated picks. The price list and
// every pick must belong to this workspace, and the expiry must be in
// the future.
func (s Service) Create(ctx context.Context, in Input) (models.CatalogLink, error) {
	picks, pinHash, _, expiresAt, _, err := s.prepare(ctx, in, nil)
	if err != nil {
		return models.CatalogLink{}, err
	}
	link := models.CatalogLink{
		WorkspaceID: s.workspaceID, CreatedByMemberID: in.CreatedByMemberID,
		PriceListID: in.PriceListID, Title: in.Title, ClientLabel: in.ClientLabel,
		Scope: in.Scope, PinHash: pinHash, ExpiresAt: expiresAt, Active: in.Active,
	}
	if err := s.createWithToken(ctx, &link); err != nil {
		return models.CatalogLink{}, err
	}
	if err := s.insertPicks(ctx, link, picks); err != nil {
		return models.CatalogLink{}, err
	}
	return link, nil
}

// Update rewrites one of this workspace's links in place and replaces
// its curated picks when they changed. Editing an already-expired link
// may keep its existing expiry (to the minute); a new or changed expiry
// must be in the future.
// The PIN is kept unless the input sets a new one or clears it.
func (s Service) Update(ctx context.Context, link models.CatalogLink, in Input) (models.CatalogLink, error) {
	if link.WorkspaceID != s.workspaceID {
		return models.CatalogLink{}, ErrLinkNotFound
	}
	picks, pinHash, pinTouched, expiresAt, storedPickCount, err := s.prepare(ctx, in, &link)
	if err != nil {
		return models.CatalogLink{}, err
	}
	values := db.Values{
		"price_list_id": in.PriceListID, "title": in.Title, "client_label": in.ClientLabel,
		"scope": in.Scope, "expires_at": expiresAt, "active": in.Active,
	}
	if pinTouched {
		values["pin_hash"] = pinHash
	}
	if err := model.Update(ctx, &link, values); err != nil {
		return models.CatalogLink{}, err
	}
	// A full payload picks nothing (picks is nil), so comparing
	// against the stored picks only ever asked whether any rows
	// exist — and prepare's scalar already counted them, before
	// this row UPDATE and inside the caller's transaction. Zero
	// needs no rewrite; a positive count goes straight to the
	// DELETE replacePicks runs. Keying on the payload scope (never
	// the stored link's) keeps legacy picks sitting on a full link
	// clearing here.
	if in.Scope == models.ScopeFull {
		if storedPickCount > 0 {
			if err := s.replacePicks(ctx, link, picks); err != nil {
				return models.CatalogLink{}, err
			}
		}
		return link, nil
	}
	// Picks compare order-sensitively: Picks reads in sort_order
	// order, the order replacePicks writes, so an equal slice means
	// the stored rows already say what this save would write.
	// Skipping the rewrite keeps the pick row ids and avoids the
	// per-row catalog-version triggers a DELETE plus reinsert fires.
	stored, err := s.Picks(ctx, link.ID)
	if err != nil {
		return models.CatalogLink{}, err
	}
	if !slices.Equal(stored, picks) {
		if err := s.replacePicks(ctx, link, picks); err != nil {
			return models.CatalogLink{}, err
		}
	}
	return link, nil
}

// Revoke soft-revokes one link the member may see in a single update:
// it stays in the workspace (history and quote attribution survive) but
// buyers get a 404. The edit form can reactivate it with Update.
//
// Visibility is models.CatalogLinksVisibleTo(member) within this
// workspace — every workspace link for an admin, only their own for a
// rep — so no matching row (another rep's link, another workspace's
// link, or no such ID) answers ErrLinkNotFound. An already-revoked link
// still matches: active stays false (updated_at moves), so a repeated
// revoke succeeds just like the old load-then-update path.
func (s Service) Revoke(ctx context.Context, member models.WorkspaceMember, linkID int64) error {
	n, err := s.scoped().Scope(models.CatalogLinksVisibleTo(member)).
		WhereEq("id", linkID).Update(ctx, db.Values{"active": false})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrLinkNotFound
	}
	return nil
}

// Picks lists a link's curated product IDs in pick order.
func (s Service) Picks(ctx context.Context, linkID int64) ([]int64, error) {
	rows, err := model.Query[models.CatalogLinkProduct]().
		WhereEq("workspace_id", s.workspaceID).WhereEq("catalog_link_id", linkID).
		OrderBy("sort_order").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ProductID)
	}
	return ids, nil
}

// Choice is a product a curated link can pick. A hidden one is there only
// because the link already picked it; buyers do not see it.
type Choice struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	SKU    string `json:"sku"`
	Hidden bool   `json:"hidden,omitzero"`
}

// Choices lists the products a link can pick, by name: the active ones and,
// for an existing link, the hidden ones it already has.
func (s Service) Choices(ctx context.Context, link *models.CatalogLink) ([]Choice, error) {
	var picks []int64
	if link != nil {
		stored, err := s.Picks(ctx, link.ID)
		if err != nil {
			return nil, err
		}
		picks = stored
	}
	return s.ChoicesWithPicks(ctx, picks)
}

// ChoicesWithPicks lists the products a link can pick, by name: the active
// ones and any hidden products already in picks. Passing nil or an empty
// slice returns only active products.
//
// It loads every matching product, so it is only for small callers (tests);
// the links editor pages through ChoicesPage instead of shipping the whole
// catalog on every open.
func (s Service) ChoicesWithPicks(ctx context.Context, picks []int64) ([]Choice, error) {
	if picks == nil {
		picks = []int64{}
	}
	rows, err := db.Table("products").Select("id", "name", "sku", "active").
		WhereEq("workspace_id", s.workspaceID).
		WhereGroup(func(q *db.Query) *db.Query {
			return q.WhereEq("active", true).
				OrWhereGroup(func(q *db.Query) *db.Query { return q.WhereIn("id", picks) })
		}).
		OrderBy("name").OrderBy("id").Get[choiceRow](ctx)
	if err != nil {
		return nil, err
	}
	return choicesOf(rows), nil
}

type choiceRow struct {
	ID     int64  `db:"id"`
	Name   string `db:"name"`
	SKU    string `db:"sku"`
	Active bool   `db:"active"`
}

func choicesOf(rows []choiceRow) []Choice {
	choices := make([]Choice, 0, len(rows))
	for _, product := range rows {
		choices = append(choices, Choice{ID: product.ID, Name: product.Name, SKU: product.SKU, Hidden: !product.Active})
	}
	return choices
}

// ChoicePageSize is how many products one picker page carries.
const ChoicePageSize = 50

// MaxChoiceQueryLength caps a picker search, as catalogsearch caps member
// searches.
const MaxChoiceQueryLength = 100

// ChoicePage is one page of picker choices plus the link's current picks
// in full, so a pick stays visible and removable whatever the search or
// page. Data holds only active products matching the query, ordered by
// (name, id) as ChoicesWithPicks ordered them; Picks holds every picked
// product of this workspace (hidden ones flagged), likewise ordered.
type ChoicePage struct {
	Data        []Choice `json:"data"`
	Picks       []Choice `json:"picks"`
	Query       string   `json:"query"`
	CurrentPage int      `json:"current_page"`
	PerPage     int      `json:"per_page"`
	HasMore     bool     `json:"has_more"`
	NextPage    *int     `json:"next_page"`
}

// ChoicesPage returns one page of ChoicesPageSize active products matching
// query, plus every product in picks. Page is 1-based; values below 1 read
// as page 1.
//
// Search semantics are deliberately simpler than catalogsearch and the
// picker's old client-side filter: the query is split on whitespace and
// every term must occur, as a case-insensitive substring (SQL LIKE
// "%term%"), in the product's name or SKU. There is no accent folding and
// no plural stemming, and a "%" or "_" typed by the member keeps its LIKE
// wildcard meaning. Picker search is best-effort filtering; the picks are
// always returned in full alongside it. One extra row is fetched to tell
// whether a next page exists, avoiding a COUNT over the catalog (the
// SimplePaginate trade-off).
func (s Service) ChoicesPage(ctx context.Context, picks []int64, query string, page int) (ChoicePage, error) {
	query = strings.TrimSpace(query)
	if page < 1 {
		page = 1
	}
	pageReq := pagination.Page{Number: page, Size: ChoicePageSize}

	queryDB := db.Table("products").Select("id", "name", "sku", "active").
		WhereEq("workspace_id", s.workspaceID).WhereEq("active", true)
	for _, term := range strings.Fields(query) {
		pattern := "%" + term + "%"
		queryDB = queryDB.WhereGroup(func(q *db.Query) *db.Query {
			return q.WhereLike("name", pattern, false).OrWhereLike("sku", pattern, false)
		})
	}
	var pagedRows, pickRows []choiceRow
	if len(picks) == 0 {
		rows, err := queryDB.OrderBy("name").OrderBy("id").
			Offset(pageReq.Offset()).Limit(ChoicePageSize + 1).Get[choiceRow](ctx)
		if err != nil {
			return ChoicePage{}, err
		}
		pagedRows = rows
	} else {
		// Page and picks in one statement: two TableSub branches (each
		// keeps its own ORDER/LIMIT inside — the union compiler moves the
		// first branch's to the combined result) marked 1/2, split in Go.
		// UNION ALL keeps a product that is both picked and on the page in
		// both slices, as the two separate queries did.
		type branchRow struct {
			choiceRow
			Branch int `db:"branch"`
		}
		paged := db.TableSub(queryDB.SelectRaw("1 as branch").
			OrderBy("name").OrderBy("id").
			Offset(pageReq.Offset()).Limit(ChoicePageSize+1), "paged")
		pickBranch := db.TableSub(db.Table("products").Select("id", "name", "sku", "active").
			SelectRaw("2 as branch").
			WhereEq("workspace_id", s.workspaceID).WhereIn("id", picks).
			OrderBy("name").OrderBy("id"), "pick_rows")
		combined, err := paged.UnionAll(pickBranch).
			OrderBy("branch").OrderBy("name").OrderBy("id").
			Get[branchRow](ctx)
		if err != nil {
			return ChoicePage{}, err
		}
		for _, row := range combined {
			if row.Branch == 1 {
				pagedRows = append(pagedRows, row.choiceRow)
			} else {
				pickRows = append(pickRows, row.choiceRow)
			}
		}
	}
	hasMore := len(pagedRows) > ChoicePageSize
	if hasMore {
		pagedRows = pagedRows[:ChoicePageSize]
	}

	pageOut := ChoicePage{
		Data:        choicesOf(pagedRows),
		Picks:       choicesOf(pickRows),
		Query:       query,
		CurrentPage: page,
		PerPage:     ChoicePageSize,
		HasMore:     hasMore,
	}
	if hasMore {
		next := page + 1
		pageOut.NextPage = &next
	}
	return pageOut, nil
}

// EnsureDefault returns the first link buyers can open, and opens the
// workspace's general catalog link when there is none. The new link is a
// full-catalog link on the given price list, created by memberID.
func (s Service) EnsureDefault(ctx context.Context, memberID, priceListID int64) (models.CatalogLink, error) {
	// The availability filter runs in SQL (no expiry, or expiry strictly
	// after now — AvailableAt's rule), so only the chosen link is read
	// instead of every active link in the workspace.
	now := time.Now()
	link, err := s.scoped().WhereEq("active", true).
		WhereGroup(func(q *model.Builder[models.CatalogLink]) *model.Builder[models.CatalogLink] {
			return q.WhereNull("expires_at").OrWhereGt("expires_at", now)
		}).
		OrderBy("id").First(ctx)
	if err == nil {
		return link, nil
	}
	if !db.IsNotFound(err) {
		return models.CatalogLink{}, err
	}
	return s.Create(ctx, Input{
		Title: "Catálogo general", PriceListID: priceListID,
		Scope: models.ScopeFull, Active: true, CreatedByMemberID: memberID,
	})
}

// prepare validates one payload against this workspace and resolves the
// values Create and Update store: the deduplicated curated picks, the
// PIN hash (and whether it replaces the stored one), and the parsed
// expiry. A nil current means creating, so there is no stored PIN or
// expiry to keep. Precedence is unchanged — a missing price list beats
// a bad expiry, which beats the pick rules — except that an
// infrastructure failure on the scalar below now surfaces before the
// expiry is parsed, where the picks reads used to run after it.
//
// For a non-curated payload it also returns how many picks the current
// link stores (0 when creating): fullValidation reads that count here,
// before Update rewrites the row, inside the caller's transaction —
// the same snapshot timing the curated scalar's overlap count uses.
// Update keys its no-read path for full payloads on that count, and
// ignores it on create and on every curated path.
func (s Service) prepare(ctx context.Context, in Input, current *models.CatalogLink) ([]int64, *string, bool, *time.Time, int, error) {
	var currentExpiry *time.Time
	var currentPin *string
	if current != nil {
		currentExpiry, currentPin = current.ExpiresAt, current.PinHash
	}
	// Dedupe and range-check in Go without raising yet: the length
	// picks the read shape, and an out-of-range error still decodes
	// after the price-list and expiry verdicts below. Full links pick
	// nothing and never reach SQL with their ProductIDs, which the
	// form leaves uncapped.
	curated := in.Scope == models.ScopeCurated
	var ids []int64
	if curated {
		ids = dedupePicks(in.ProductIDs)
	}
	if curated && len(ids) >= 5 && len(ids) <= 20 {
		row, err := s.linkValidation(ctx, in.PriceListID, current, ids)
		if err != nil {
			return nil, nil, false, nil, 0, err
		}
		if row.PriceExists == 0 {
			return nil, nil, false, nil, 0, ErrPriceListNotFound
		}
		expiresAt, err := s.parseExpiry(in.ExpiresAt, currentExpiry)
		if err != nil {
			return nil, nil, false, nil, 0, err
		}
		if row.ActiveAdded != len(ids)-row.Overlap {
			return nil, nil, false, nil, 0, ErrPicksUnavailable
		}
		pinHash, pinTouched, err := pinHashFor(ctx, in, current == nil, currentPin)
		if err != nil {
			return nil, nil, false, nil, 0, err
		}
		return ids, pinHash, pinTouched, expiresAt, 0, nil
	}
	row, err := s.fullValidation(ctx, in.PriceListID, current)
	if err != nil {
		return nil, nil, false, nil, 0, err
	}
	if row.PriceExists == 0 {
		return nil, nil, false, nil, 0, ErrPriceListNotFound
	}
	expiresAt, err := s.parseExpiry(in.ExpiresAt, currentExpiry)
	if err != nil {
		return nil, nil, false, nil, 0, err
	}
	if curated {
		return nil, nil, false, nil, 0, ErrPicksOutOfRange
	}
	pinHash, pinTouched, err := pinHashFor(ctx, in, current == nil, currentPin)
	if err != nil {
		return nil, nil, false, nil, 0, err
	}
	return nil, pinHash, pinTouched, expiresAt, row.StoredPickCount, nil
}

// dedupePicks keeps the positive IDs of a curated payload, first
// occurrence wins.
func dedupePicks(productIDs []int64) []int64 {
	seen := make(map[int64]bool, len(productIDs))
	ids := make([]int64, 0, len(productIDs))
	for _, id := range productIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

type linkValidationRow struct {
	PriceExists int `db:"price_exists"`
	ActiveAdded int `db:"active_added"`
	Overlap     int `db:"overlap"`
}

// linkValidation reads the verdicts prepare decodes for an in-range
// curated payload in one scalar: whether the price list is this
// workspace's, how many payload picks are active products of this
// workspace the link does not already hold, and how many payload
// picks it already holds. A pick the link already has may stay when
// its product was hidden since, and counts like any other — prepare
// accepts exactly when active-added plus overlap covers the payload
// — so hiding a product neither blocks an edit nor costs the link
// its pick. Stored picks are unique per product, so the overlap
// count is the distinct intersection. Creating passes link 0, which
// no stored pick names, so overlap is naturally zero. Every subquery
// is workspace-scoped; the caller guarantees 5-20 binds.
func (s Service) linkValidation(ctx context.Context, priceListID int64, current *models.CatalogLink, ids []int64) (linkValidationRow, error) {
	var linkID int64
	if current != nil {
		linkID = current.ID
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	query := `select (case when exists (select 1 from price_lists where workspace_id = ? and id = ?) then 1 else 0 end) as price_exists,
		(select count(*) from products where workspace_id = ? and active = ? and id in (` + placeholders + `)
			and not exists (select 1 from catalog_link_products
				where workspace_id = ? and catalog_link_id = ?
					and catalog_link_products.product_id = products.id)) as active_added,
		(select count(*) from catalog_link_products where workspace_id = ? and catalog_link_id = ? and product_id in (` + placeholders + `)) as overlap`
	args := []any{s.workspaceID, priceListID, s.workspaceID, true}
	for _, id := range ids {
		args = append(args, id)
	}
	args = append(args, s.workspaceID, linkID, s.workspaceID, linkID)
	for _, id := range ids {
		args = append(args, id)
	}
	return db.SelectOne[linkValidationRow](ctx, query, args...)
}

type fullValidationRow struct {
	PriceExists     int `db:"price_exists"`
	StoredPickCount int `db:"stored_pick_count"`
}

// fullValidation reads the verdicts prepare decodes for a non-curated
// payload in one scalar: whether the price list is this workspace's,
// and how many picks the current link stores. The count lets Update
// skip its stored-picks read for full payloads, which pick nothing:
// zero means no rewrite, positive means the DELETE. Creating passes
// link 0, which no stored pick names, so the count is naturally zero
// and Create ignores it. No product ids are bound — full payloads
// leave ProductIDs uncapped. Every subquery is workspace-scoped.
func (s Service) fullValidation(ctx context.Context, priceListID int64, current *models.CatalogLink) (fullValidationRow, error) {
	var linkID int64
	if current != nil {
		linkID = current.ID
	}
	query := `select (case when exists (select 1 from price_lists where workspace_id = ? and id = ?) then 1 else 0 end) as price_exists,
		(select count(*) from catalog_link_products where workspace_id = ? and catalog_link_id = ?) as stored_pick_count`
	args := []any{s.workspaceID, priceListID, s.workspaceID, linkID}
	return db.SelectOne[fullValidationRow](ctx, query, args...)
}

func (s Service) replacePicks(ctx context.Context, link models.CatalogLink, productIDs []int64) error {
	if _, err := model.Query[models.CatalogLinkProduct]().
		WhereEq("workspace_id", s.workspaceID).WhereEq("catalog_link_id", link.ID).
		Delete(ctx); err != nil {
		return err
	}
	return s.insertPicks(ctx, link, productIDs)
}

// insertPicks writes picks without deleting first. Create uses it for a
// just-inserted link, which has no picks to clear, so the DELETE
// replacePicks runs would only ever match zero rows.
func (s Service) insertPicks(ctx context.Context, link models.CatalogLink, productIDs []int64) error {
	if len(productIDs) == 0 {
		return nil
	}
	rows := make([]models.CatalogLinkProduct, 0, len(productIDs))
	for order, productID := range productIDs {
		rows = append(rows, models.CatalogLinkProduct{
			WorkspaceID: s.workspaceID, CatalogLinkID: link.ID, ProductID: productID, SortOrder: int64(order),
		})
	}
	return model.InsertMany(ctx, rows)
}

// parseExpiry reads a raw expiry: empty clears it, a parseable date-time
// must be in the future — except that editing an already-expired link
// may keep its existing expiry (compared to the minute, the precision
// the edit form round-trips).
func (s Service) parseExpiry(raw *string, current *time.Time) (*time.Time, error) {
	if raw == nil || *raw == "" {
		return nil, nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04"} {
		if parsed, err := time.Parse(layout, *raw); err == nil {
			if parsed.After(time.Now()) {
				return &parsed, nil
			}
			if current != nil && parsed.Truncate(time.Minute).Equal(current.Truncate(time.Minute)) {
				return &parsed, nil
			}
			return nil, fmt.Errorf("%w: %s is not in the future", ErrInvalidExpiry, *raw)
		}
	}
	return nil, fmt.Errorf("%w: %q is not a date-time", ErrInvalidExpiry, *raw)
}

// pinHashFor resolves the PIN to store. Clearing wins over setting; an
// absent PIN keeps the stored hash on update and stores none on create.
func pinHashFor(ctx context.Context, in Input, creating bool, current *string) (*string, bool, error) {
	if in.ClearPin {
		return nil, true, nil
	}
	if in.Pin == nil || *in.Pin == "" {
		if creating {
			return nil, true, nil
		}
		return current, false, nil
	}
	hashed, err := hash.Make(ctx, *in.Pin)
	if err != nil {
		return nil, false, err
	}
	return &hashed, true, nil
}

// createWithToken saves a new link under a fresh random token, retrying
// on the rare unique-token collision.
func (s Service) createWithToken(ctx context.Context, link *models.CatalogLink) error {
	_, err := insertWithToken(tokens.New,
		func(token string) error {
			link.Token = token
			return model.Create(ctx, link)
		},
		func(token string) (bool, error) {
			return model.Query[models.CatalogLink]().WhereEq("token", token).Exists(ctx)
		})
	return err
}

// insertWithToken calls create with a freshly generated token until one
// sticks: a create that fails because another link already holds the
// token retries with a new one, any other failure returns at once, and
// five collisions in a row answer ErrTokenCollision.
func insertWithToken(generate func() (string, error), create func(token string) error, exists func(token string) (bool, error)) (string, error) {
	for attempt := 0; attempt < 5; attempt++ {
		token, err := generate()
		if err != nil {
			return "", err
		}
		if err := create(token); err != nil {
			taken, existsErr := exists(token)
			if existsErr == nil && taken {
				continue
			}
			return "", err
		}
		return token, nil
	}
	return "", ErrTokenCollision
}

// Resolved is a public token's link with the workspace it belongs to and
// the price list its prices come from: everything a buyer page needs.
type Resolved struct {
	Link      models.CatalogLink
	Workspace models.Workspace
	PriceList models.PriceList
}

type resolvedRow struct {
	LinkID                int64            `db:"link_id"`
	LinkWorkspaceID       int64            `db:"link_workspace_id"`
	LinkCreatedByMemberID int64            `db:"link_created_by_member_id"`
	LinkPriceListID       int64            `db:"link_price_list_id"`
	LinkToken             string           `db:"link_token"`
	LinkTitle             string           `db:"link_title"`
	LinkClientLabel       *string          `db:"link_client_label"`
	LinkPinHash           *string          `db:"link_pin_hash"`
	LinkScope             models.LinkScope `db:"link_scope"`
	LinkExpiresAt         *time.Time       `db:"link_expires_at"`
	LinkActive            bool             `db:"link_active"`
	LinkCreatedAt         time.Time        `db:"link_created_at"`
	LinkUpdatedAt         time.Time        `db:"link_updated_at"`

	WSID                    int64           `db:"ws_id"`
	WSName                  string          `db:"ws_name"`
	WSSlug                  string          `db:"ws_slug"`
	WSDefaultCurrency       models.Currency `db:"ws_default_currency"`
	WSWhatsappDefault       *string         `db:"ws_whatsapp_default"`
	WSLogoPath              *string         `db:"ws_logo_path"`
	WSLogoWidth             *int64          `db:"ws_logo_width"`
	WSLogoHeight            *int64          `db:"ws_logo_height"`
	WSBrandColor            *string         `db:"ws_brand_color"`
	WSOnboardedAt           *time.Time      `db:"ws_onboarded_at"`
	WSCatalogVersion        int64           `db:"ws_catalog_version"`
	WSReferredByWorkspaceID *int64          `db:"ws_referred_by_workspace_id"`
	WSSignupSource          *string         `db:"ws_signup_source"`
	WSSignupPlacement       *string         `db:"ws_signup_placement"`
	WSCreatedAt             time.Time       `db:"ws_created_at"`
	WSUpdatedAt             time.Time       `db:"ws_updated_at"`

	PLID          int64           `db:"pl_id"`
	PLWorkspaceID int64           `db:"pl_workspace_id"`
	PLName        string          `db:"pl_name"`
	PLCurrency    models.Currency `db:"pl_currency"`
	PLShowPrices  bool            `db:"pl_show_prices"`
	PLIsDefault   bool            `db:"pl_is_default"`
	PLCreatedAt   time.Time       `db:"pl_created_at"`
	PLUpdatedAt   time.Time       `db:"pl_updated_at"`

	MemberID             *int64       `db:"member_id"`
	MemberWorkspaceID    *int64       `db:"member_workspace_id"`
	MemberUserID         *int64       `db:"member_user_id"`
	MemberRole           *models.Role `db:"member_role"`
	MemberWhatsappNumber *string      `db:"member_whatsapp_number"`
	MemberActive         *bool        `db:"member_active"`
	MemberCreatedAt      *time.Time   `db:"member_created_at"`
	MemberUpdatedAt      *time.Time   `db:"member_updated_at"`
}

const resolveAvailableSQL = `select
	catalog_links.id as link_id,
	catalog_links.workspace_id as link_workspace_id,
	catalog_links.created_by_member_id as link_created_by_member_id,
	catalog_links.price_list_id as link_price_list_id,
	catalog_links.token as link_token,
	catalog_links.title as link_title,
	catalog_links.client_label as link_client_label,
	catalog_links.pin_hash as link_pin_hash,
	catalog_links.scope as link_scope,
	catalog_links.expires_at as link_expires_at,
	catalog_links.active as link_active,
	catalog_links.created_at as link_created_at,
	catalog_links.updated_at as link_updated_at,
	workspaces.id as ws_id,
	workspaces.name as ws_name,
	workspaces.slug as ws_slug,
	workspaces.default_currency as ws_default_currency,
	workspaces.whatsapp_default as ws_whatsapp_default,
	workspaces.logo_path as ws_logo_path,
	workspaces.logo_width as ws_logo_width,
	workspaces.logo_height as ws_logo_height,
	workspaces.brand_color as ws_brand_color,
	workspaces.onboarded_at as ws_onboarded_at,
	workspaces.catalog_version as ws_catalog_version,
	workspaces.referred_by_workspace_id as ws_referred_by_workspace_id,
	workspaces.signup_source as ws_signup_source,
	workspaces.signup_placement as ws_signup_placement,
	workspaces.created_at as ws_created_at,
	workspaces.updated_at as ws_updated_at,
	price_lists.id as pl_id,
	price_lists.workspace_id as pl_workspace_id,
	price_lists.name as pl_name,
	price_lists.currency as pl_currency,
	price_lists.show_prices as pl_show_prices,
	price_lists.is_default as pl_is_default,
	price_lists.created_at as pl_created_at,
	price_lists.updated_at as pl_updated_at,
	workspace_members.id as member_id,
	workspace_members.workspace_id as member_workspace_id,
	workspace_members.user_id as member_user_id,
	workspace_members.role as member_role,
	workspace_members.whatsapp_number as member_whatsapp_number,
	workspace_members.active as member_active,
	workspace_members.created_at as member_created_at,
	workspace_members.updated_at as member_updated_at
from catalog_links
inner join workspaces on workspaces.id = catalog_links.workspace_id
inner join price_lists on price_lists.id = catalog_links.price_list_id
left join workspace_members on workspace_members.id = catalog_links.created_by_member_id and workspace_members.workspace_id = catalog_links.workspace_id
where catalog_links.token = ?
limit 1`

// ResolveAvailable loads the link, workspace, price list, and link owner
// for a public token in one query and reports whether buyers may open it
// right now: the link exists, is active and unexpired at the moment the
// check runs, and its workspace and price list are still there. Tokens
// are globally unique, so resolution is not workspace-scoped. An
// unavailable token answers (Resolved{}, false, nil); callers turn that
// into a 404.
func ResolveAvailable(ctx context.Context, token string) (Resolved, bool, error) {
	row, err := db.SelectOne[resolvedRow](ctx, resolveAvailableSQL, token)
	if db.IsNotFound(err) {
		return Resolved{}, false, nil
	}
	if err != nil {
		return Resolved{}, false, err
	}
	link := models.CatalogLink{
		ID:                row.LinkID,
		WorkspaceID:       row.LinkWorkspaceID,
		CreatedByMemberID: row.LinkCreatedByMemberID,
		PriceListID:       row.LinkPriceListID,
		Token:             row.LinkToken,
		Title:             row.LinkTitle,
		ClientLabel:       row.LinkClientLabel,
		PinHash:           row.LinkPinHash,
		Scope:             row.LinkScope,
		ExpiresAt:         row.LinkExpiresAt,
		Active:            row.LinkActive,
		CreatedAt:         row.LinkCreatedAt,
		UpdatedAt:         row.LinkUpdatedAt,
	}
	if !link.AvailableAt(time.Now()) {
		return Resolved{}, false, nil
	}
	workspace := models.Workspace{
		ID:                    row.WSID,
		Name:                  row.WSName,
		Slug:                  row.WSSlug,
		DefaultCurrency:       row.WSDefaultCurrency,
		WhatsappDefault:       row.WSWhatsappDefault,
		LogoPath:              row.WSLogoPath,
		LogoWidth:             row.WSLogoWidth,
		LogoHeight:            row.WSLogoHeight,
		BrandColor:            row.WSBrandColor,
		OnboardedAt:           row.WSOnboardedAt,
		CatalogVersion:        row.WSCatalogVersion,
		ReferredByWorkspaceID: row.WSReferredByWorkspaceID,
		SignupSource:          row.WSSignupSource,
		SignupPlacement:       row.WSSignupPlacement,
		CreatedAt:             row.WSCreatedAt,
		UpdatedAt:             row.WSUpdatedAt,
	}
	priceList := models.PriceList{
		ID:          row.PLID,
		WorkspaceID: row.PLWorkspaceID,
		Name:        row.PLName,
		Currency:    row.PLCurrency,
		ShowPrices:  row.PLShowPrices,
		IsDefault:   row.PLIsDefault,
		CreatedAt:   row.PLCreatedAt,
		UpdatedAt:   row.PLUpdatedAt,
	}
	link.Workspace = &workspace
	link.PriceList = &priceList
	if row.MemberID != nil {
		member := models.WorkspaceMember{
			ID:             *row.MemberID,
			WhatsappNumber: row.MemberWhatsappNumber,
		}
		if row.MemberWorkspaceID != nil {
			member.WorkspaceID = *row.MemberWorkspaceID
		}
		if row.MemberUserID != nil {
			member.UserID = *row.MemberUserID
		}
		if row.MemberRole != nil {
			member.Role = *row.MemberRole
		}
		if row.MemberActive != nil {
			member.Active = *row.MemberActive
		}
		if row.MemberCreatedAt != nil {
			member.CreatedAt = *row.MemberCreatedAt
		}
		if row.MemberUpdatedAt != nil {
			member.UpdatedAt = *row.MemberUpdatedAt
		}
		link.CreatedByMember = &member
	}
	return Resolved{Link: link, Workspace: workspace, PriceList: priceList}, true, nil
}

// ResolveAvailableLink loads only the catalog_links row for a public
// token and reports whether buyers may open it right now: the link
// exists, is active, and is unexpired. Use this when the caller does not
// need the link's workspace or price list (such as the buyer-intent
// beacon).
func ResolveAvailableLink(ctx context.Context, token string) (models.CatalogLink, bool, error) {
	link, err := model.Query[models.CatalogLink]().WhereEq("token", token).First(ctx)
	if db.IsNotFound(err) {
		return models.CatalogLink{}, false, nil
	}
	if err != nil {
		return models.CatalogLink{}, false, err
	}
	if !link.AvailableAt(time.Now()) {
		return models.CatalogLink{}, false, nil
	}
	return link, true, nil
}
