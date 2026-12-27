// Package intent records buyer-intent signals on public catalog links
// and reads their metrics back.
//
// Writing: Record owns event construction, per-session dedup, session
// hashing, and the quote-submit fallback hash, so the beacon and quote
// submission record signals the same way. Buyer is the one place that
// resolves a visitor's session hash and PIN-unlock state, on page
// routes and on the session-free beacon alike.
//
// Reading: Metrics answers the analytics page rollup and the home
// dashboard rollup over a link set in the dashboard timezone.
package intent

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/cookie"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/tokens"
)

// buyerCookieName holds the random buyer session token. It is a browser
// session cookie, so a new visit in a new browser session counts as a new
// open while reloads inside one visit do not.
const buyerCookieName = "bulto_buyer_session"

var (
	// ErrNoSession means a beacon event carried neither the buyer
	// cookie nor a valid client-supplied session token.
	ErrNoSession = errors.New("intent: no buyer session")
	// ErrEmptyQuery means a search event's term is blank once
	// whitespace is collapsed.
	ErrEmptyQuery = errors.New("intent: empty search query")
)

// Buyer is one public-catalog visitor. SessionHash is the hashed buyer
// cookie, or "" before the catalog page issues one. Unlocked reports
// whether the visitor proved the link's PIN, when the link has one.
type Buyer struct {
	SessionHash string
	Unlocked    bool
}

// BuyerFromRequest resolves the buyer for link from r. The session hash
// comes from the buyer cookie. Unlock proof is read from the session
// when the route carries one and from the unlock cookie either way, so
// the page handlers and the session-free beacon share this one reading.
func BuyerFromRequest(r *web.Request, link models.CatalogLink) Buyer {
	buyer := Buyer{SessionHash: sessionHashFromCookie(r), Unlocked: link.PinHash == nil}
	if link.PinHash == nil {
		return buyer
	}
	pinHash := []byte(*link.PinHash)
	if r.HasSession() {
		if value, ok := r.Session().Value[string](unlockSessionKey(link)); ok &&
			subtle.ConstantTimeCompare([]byte(value), pinHash) == 1 {
			buyer.Unlocked = true
			return buyer
		}
	}
	c, err := r.Cookie(unlockCookieName(link))
	if err == nil && subtle.ConstantTimeCompare([]byte(c.Value), pinHash) == 1 {
		buyer.Unlocked = true
	}
	return buyer
}

// EnsureSessionCookie gives a visitor with no buyer cookie yet the
// session token later events deduplicate on.
func EnsureSessionCookie(r *web.Request, resp *web.Response) *web.Response {
	if sessionHashFromCookie(r) != "" {
		return resp
	}
	token, err := tokens.New()
	if err != nil {
		return resp
	}
	return resp.WithCookie(cookie.Session(buyerCookieName, token))
}

// GrantUnlock records a PIN-verified unlock in the session and mirrors
// it into the unlock cookie the session-free beacon reads.
func GrantUnlock(r *web.Request, link models.CatalogLink, resp *web.Response) *web.Response {
	if link.PinHash == nil {
		return resp
	}
	r.Session().Put(unlockSessionKey(link), *link.PinHash)
	return resp.WithCookie(cookie.Session(unlockCookieName(link), *link.PinHash))
}

// EnsureUnlockCookie issues the unlock cookie for an already-unlocked
// buyer, so visitors unlocked through the session before the beacon
// existed keep recording product views.
func (b Buyer) EnsureUnlockCookie(resp *web.Response, link models.CatalogLink) *web.Response {
	if link.PinHash == nil || !b.Unlocked {
		return resp
	}
	return resp.WithCookie(cookie.Session(unlockCookieName(link), *link.PinHash))
}

func unlockSessionKey(link models.CatalogLink) string {
	return fmt.Sprintf("catalog_unlock_%d", link.ID)
}

func unlockCookieName(link models.CatalogLink) string {
	return fmt.Sprintf("bulto_unlock_%d", link.ID)
}

func sessionHashFromCookie(r *web.Request) string {
	c, err := r.Cookie(buyerCookieName)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return ""
	}
	return hashSession(c.Value)
}

// Event is one buyer-intent signal to record. Query is the raw search
// term for search events. SessionToken is a client-supplied fallback
// session, hashed before storage, for clients whose buyer cookie did
// not survive the page load. QuoteID identifies the submitted quote
// for quote_submit events.
type Event struct {
	Type         models.EventType
	ProductID    *int64
	Query        string
	SessionToken *string
	QuoteID      int64
}

// Record stores one event for link on behalf of buyer. Beacon events
// (link_open, product_view, add_to_cart, search) are deduplicated per
// buyer session: opening the same link, viewing or adding the same
// product, or repeating the same normalized search records one row.
// quote_submit events are never deduplicated; they join the caller's
// transaction (see RecordQuote).
func Record(ctx context.Context, link models.CatalogLink, buyer Buyer, e Event) error {
	if e.Type == models.EventQuoteSubmit {
		return recordQuote(ctx, link, buyer, e)
	}
	sessionHash, productID, query, err := beaconParts(buyer, e)
	if err != nil {
		return err
	}
	// Most beacons are duplicates, and a duplicate costs one read: if
	// this session already recorded the same signal, succeed without
	// touching the writer. The check is only a fast path, never the
	// authority — it can miss a racing tab or read a stale replica —
	// so the insert below re-decides atomically.
	if recorded, err := alreadyRecorded(ctx, link, sessionHash, e.Type, productID, query); err != nil || recorded {
		return err
	}
	return insertBeacon(ctx, link, sessionHash, e.Type, productID, query)
}

// beaconParts resolves everything about a beacon event that needs no
// database trip: the session hash (buyer cookie, or the validated
// fallback token), the dedup product, and the normalized search query.
func beaconParts(buyer Buyer, e Event) (sessionHash string, productID *int64, query string, err error) {
	sessionHash = buyer.SessionHash
	if sessionHash == "" {
		if e.SessionToken == nil || !validSuppliedSession(*e.SessionToken) {
			return "", nil, "", ErrNoSession
		}
		sessionHash = hashSession(*e.SessionToken)
	}
	switch e.Type {
	case models.EventProductView, models.EventAddToCart:
		productID = e.ProductID
	case models.EventSearch:
		query = normalizeQuery(e.Query)
		if query == "" {
			return "", nil, "", ErrEmptyQuery
		}
	}
	return sessionHash, productID, query, nil
}

// insertBeacon is the authoritative half of dedup: one atomic statement
// inserts the event only when this session has not recorded the same
// signal yet — same link and workspace, same type, same product (or
// none), and for searches the same normalized query. It runs on the
// writer outside any transaction, and SQLite serializes writers, so
// concurrent tabs cannot both pass the NOT EXISTS; the row lands
// together with its rollup triggers or not at all. A racing duplicate
// inserts nothing and succeeds.
func insertBeacon(ctx context.Context, link models.CatalogLink, sessionHash string, eventType models.EventType, productID *int64, query string) error {
	metadata := map[string]string{}
	if eventType == models.EventSearch {
		metadata["query"] = query
	}
	condition := "product_id is null"
	dedup := []any{link.WorkspaceID, link.ID, sessionHash, string(eventType)}
	var productArg any
	if productID != nil {
		condition = "product_id = ?"
		dedup = append(dedup, *productID)
		productArg = *productID
	}
	if eventType == models.EventSearch {
		condition += ` and json_extract(metadata_json, '$."query"') = ?`
		dedup = append(dedup, query)
	}
	args := []any{
		link.WorkspaceID, link.ID, productArg, string(eventType), sessionHash,
		db.JSON[map[string]string]{V: metadata}, time.Now().UTC(),
	}
	_, err := db.Exec(ctx, `insert into catalog_events
		(workspace_id, catalog_link_id, product_id, event_type, session_hash, metadata_json, occurred_at)
		select ?, ?, ?, ?, ?, ?, ?
		where not exists (select 1 from catalog_events
			where workspace_id = ? and catalog_link_id = ? and session_hash = ? and event_type = ?
			and `+condition+`)`, append(args, dedup...)...)
	if err != nil {
		// A missing link leaves no recorded event to suppress the
		// insert, so the foreign key rejects it. Report the
		// NotFoundError the locked link lookup used to return; other
		// foreign key failures keep their original error.
		if db.FailureOf(err) == db.ForeignKeyViolation {
			if _, findErr := model.Query[models.CatalogLink]().Find(ctx, link.ID); findErr != nil {
				var notFound *db.NotFoundError
				if errors.As(findErr, &notFound) {
					return findErr
				}
			}
		}
		return err
	}
	return nil
}

// InsertBeacon stores a beacon event whose dedup probe already ran (see
// ProbeProductBeacon): it re-resolves the pure-Go session parts and goes
// straight to the authoritative atomic insert.
func InsertBeacon(ctx context.Context, link models.CatalogLink, buyer Buyer, e Event) error {
	sessionHash, productID, query, err := beaconParts(buyer, e)
	if err != nil {
		return err
	}
	return insertBeacon(ctx, link, sessionHash, e.Type, productID, query)
}

// ProbeProductBeacon answers, in one scalar trip, the two questions a
// product beacon needs before recording: whether this link offers the
// product (full-scope active product, or a curated pick on an active
// product — the offers.Offers rule) and whether this session already
// recorded the signal. Verdict bits: 1 = offered, 2 = already recorded.
//
// Error precedence matches the sequential checks it replaces: an
// infrastructure failure returns err; a product that is not offered
// reports offered=false with a nil error (the caller answers
// not-offered before any session failure); ErrNoSession surfaces only
// for an offered product. With no usable session the recorded bit is
// computed against an empty hash — which matches no stored event — and
// discarded by that precedence. e must be a product event with a
// product ID. The probe is a fast path only; InsertBeacon's atomic
// NOT EXISTS stays authoritative.
func ProbeProductBeacon(ctx context.Context, link models.CatalogLink, buyer Buyer, e Event) (offered, recorded bool, err error) {
	sessionHash, _, _, sessErr := beaconParts(buyer, e)
	productID := *e.ProductID
	recordedCase := `(case when exists (select 1 from catalog_events
		where workspace_id = ? and catalog_link_id = ? and session_hash = ? and event_type = ? and product_id = ?)
		then 2 else 0 end)`
	recordedArgs := []any{link.WorkspaceID, link.ID, sessionHash, string(e.Type), productID}
	var verdict int
	if link.Scope != models.ScopeFull {
		verdict, err = db.SelectOne[int](ctx, `
			select (case when exists (select 1 from catalog_link_products
				join products on products.id = catalog_link_products.product_id
				where catalog_link_products.workspace_id = ? and catalog_link_products.catalog_link_id = ?
					and catalog_link_products.product_id = ? and products.workspace_id = ? and products.active = ?)
				then 1 else 0 end) + `+recordedCase,
			append([]any{link.WorkspaceID, link.ID, productID, link.WorkspaceID, true}, recordedArgs...)...)
	} else {
		verdict, err = db.SelectOne[int](ctx, `
			select (case when exists (select 1 from products
				where workspace_id = ? and id = ? and active = ?) then 1 else 0 end)
				+ `+recordedCase,
			append([]any{link.WorkspaceID, productID, true}, recordedArgs...)...)
	}
	if err != nil {
		return false, false, err
	}
	offered = verdict&1 != 0
	recorded = verdict&2 != 0
	if !offered {
		return false, recorded, nil
	}
	if sessErr != nil {
		return true, recorded, sessErr
	}
	return true, recorded, nil
}

// BeaconProbe is the verdict of ProbeBeacon: the available link behind
// a token (only the subset the beacon path reads — ID, workspace,
// scope, PIN hash), whether it offers the event's product, whether
// this session already recorded the signal, and the session or
// empty-query failure beaconParts found, if any. Found is false when
// the token names no link buyers may open right now. The caller
// applies the precedence the sequential checks ordered — quote-submit,
// locked, missing-product, and not-offered before SessErr, SessErr
// before Recorded — so the bits mean nothing until those checks pass.
// The probe is a fast path only; InsertBeacon's atomic NOT EXISTS
// stays authoritative.
type BeaconProbe struct {
	Link     models.CatalogLink
	Offered  bool
	Recorded bool
	SessErr  error
	Found    bool
}

type beaconLinkRow struct {
	LinkID          int64            `db:"link_id"`
	LinkWorkspaceID int64            `db:"link_workspace_id"`
	LinkScope       models.LinkScope `db:"link_scope"`
	LinkPinHash     *string          `db:"link_pin_hash"`
	OfferedBit      int              `db:"offered_bit"`
	RecordedBit     int              `db:"recorded_bit"`
}

// ProbeBeacon resolves token and answers the beacon's pre-insert
// questions — offered, already recorded — in one SELECT, folding the
// available-link lookup into the probe. Availability runs in SQL
// (active, and expiry null or strictly after now — AvailableAt's
// rule), so an unknown, inactive, or expired token reports Found
// false. The offered CASE branches on the row's scope in SQL,
// replicating the offers.Offers Exists pair correlated to the link
// row; the recorded CASE replicates alreadyRecorded's three shapes
// (product, search query, null product). With no usable session the
// recorded bit is computed against an empty hash — which matches no
// stored event — and discarded by the caller's precedence, as
// ProbeProductBeacon did.
func ProbeBeacon(r *web.Request, token string, e Event) (BeaconProbe, error) {
	buyer := Buyer{SessionHash: sessionHashFromCookie(r)}
	sessionHash, _, query, sessErr := beaconParts(buyer, e)
	var productID int64
	if e.ProductID != nil {
		productID = *e.ProductID
	}
	recordedCond := "ce.product_id is null"
	recordedArgs := []any{sessionHash, string(e.Type)}
	switch e.Type {
	case models.EventProductView, models.EventAddToCart:
		recordedCond = "ce.product_id = ?"
		recordedArgs = append(recordedArgs, productID)
	case models.EventSearch:
		recordedCond = `ce.product_id is null and json_extract(ce.metadata_json, '$."query"') = ?`
		recordedArgs = append(recordedArgs, query)
	}
	args := append([]any{productID, true, productID, true}, recordedArgs...)
	args = append(args, token, true, time.Now())
	row, err := db.SelectOne[beaconLinkRow](r, `
		select l.id as link_id, l.workspace_id as link_workspace_id,
			l.scope as link_scope, l.pin_hash as link_pin_hash,
			(case when l.scope = 'full'
				then (case when exists (select 1 from products p
					where p.workspace_id = l.workspace_id and p.id = ? and p.active = ?)
					then 1 else 0 end)
				else (case when exists (select 1 from catalog_link_products clp
					join products p on p.id = clp.product_id
					where clp.workspace_id = l.workspace_id and clp.catalog_link_id = l.id
						and clp.product_id = ? and p.workspace_id = l.workspace_id and p.active = ?)
					then 1 else 0 end)
			 end) as offered_bit,
			(case when exists (select 1 from catalog_events ce
				where ce.workspace_id = l.workspace_id and ce.catalog_link_id = l.id
					and ce.session_hash = ? and ce.event_type = ? and `+recordedCond+`)
				then 1 else 0 end) as recorded_bit
		from catalog_links l
		where l.token = ? and l.active = ? and (l.expires_at is null or l.expires_at > ?)`, args...)
	if db.IsNotFound(err) {
		return BeaconProbe{SessErr: sessErr}, nil
	}
	if err != nil {
		return BeaconProbe{}, err
	}
	return BeaconProbe{
		Link: models.CatalogLink{
			ID: row.LinkID, WorkspaceID: row.LinkWorkspaceID,
			Scope: row.LinkScope, PinHash: row.LinkPinHash,
		},
		Offered:  row.OfferedBit != 0,
		Recorded: row.RecordedBit != 0,
		SessErr:  sessErr,
		Found:    true,
	}, nil
}

// RecordQuote stores one quote_submit event per distinct quoted
// product, in the caller's transaction, so product-level conversion
// signals never depend on a browser beacon surviving the WhatsApp
// handoff. Each order is a fresh conversion, never a duplicate.
func RecordQuote(ctx context.Context, link models.CatalogLink, buyer Buyer, quoteID int64, items []models.QuoteItem) error {
	seen := map[int64]bool{}
	events := make([]models.CatalogEvent, 0, len(items))
	occurredAt := time.Now().UTC()
	for _, item := range items {
		if seen[item.ProductID] {
			continue
		}
		seen[item.ProductID] = true
		events = append(events, quoteEvent(link, buyer, quoteID, item.ProductID, occurredAt))
	}
	return model.InsertMany(ctx, events)
}

func recordQuote(ctx context.Context, link models.CatalogLink, buyer Buyer, e Event) error {
	if e.ProductID == nil {
		return errors.New("intent: quote_submit event needs a product")
	}
	event := quoteEvent(link, buyer, e.QuoteID, *e.ProductID, time.Now().UTC())
	return model.Create(ctx, &event)
}

// quoteEvent builds one quote_submit event for a quoted product. With
// no buyer cookie survived, the session hash falls back to a hash only
// this quote and product can produce, so the products of one order
// still share no session with any other order.
func quoteEvent(link models.CatalogLink, buyer Buyer, quoteID, productID int64, occurredAt time.Time) models.CatalogEvent {
	hash := buyer.SessionHash
	if hash == "" {
		sum := sha256.Sum256([]byte(fmt.Sprintf("quote:%d:%d", quoteID, productID)))
		hash = hex.EncodeToString(sum[:])
	}
	event := models.CatalogEvent{
		WorkspaceID: link.WorkspaceID, CatalogLinkID: link.ID, ProductID: &productID,
		EventType: models.EventQuoteSubmit, SessionHash: hash, OccurredAt: occurredAt,
	}
	event.Metadata.V = map[string]string{"quote_id": fmt.Sprint(quoteID)}
	return event
}

func validSuppliedSession(value string) bool {
	if len(value) < 8 || len(value) > 128 {
		return false
	}
	for _, ch := range value {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= 'A' && ch <= 'Z', ch >= '0' && ch <= '9', ch == '-', ch == '_':
		default:
			return false
		}
	}
	return true
}

func hashSession(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func normalizeQuery(query string) string {
	normalized := strings.ToLower(strings.Join(strings.Fields(query), " "))
	runes := []rune(normalized)
	if len(runes) > 100 {
		normalized = string(runes[:100])
	}
	return normalized
}

// alreadyRecorded reports whether this session already recorded the same
// signal on this link: same type, same product for product views and cart
// adds, and the same normalized query for searches. Record consults it
// only as a duplicate fast path; the atomic insert decides when it misses.
func alreadyRecorded(ctx context.Context, link models.CatalogLink, sessionHash string, eventType models.EventType, productID *int64, query string) (bool, error) {
	q := model.Query[models.CatalogEvent]().
		WhereEq("workspace_id", link.WorkspaceID).
		WhereEq("catalog_link_id", link.ID).
		WhereEq("session_hash", sessionHash).
		WhereEq("event_type", eventType)
	if productID != nil {
		q = q.WhereEq("product_id", *productID)
	} else {
		q = q.WhereNull("product_id")
	}
	if eventType == models.EventSearch {
		q = q.WhereEq("metadata_json->query", query)
	}
	return q.Exists(ctx)
}
