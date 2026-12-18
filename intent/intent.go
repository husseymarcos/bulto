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
// dashboard rollup over a link set in the dashboard timezone. Both
// entry points own their bucketing, joins, and concurrency, so
// handlers only resolve access and map the report to props.
package intent

import (
	"context"
	"crypto/rand"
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
	token, err := newBuyerToken()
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
// product, or repeating the same normalized search records one row,
// and the link row is locked so concurrent tabs cannot both pass the
// dedup check. quote_submit events are never deduplicated; they join
// the caller's transaction (see RecordQuote).
func Record(ctx context.Context, link models.CatalogLink, buyer Buyer, e Event) error {
	if e.Type == models.EventQuoteSubmit {
		return recordQuote(ctx, link, buyer, e)
	}
	sessionHash := buyer.SessionHash
	if sessionHash == "" {
		if e.SessionToken == nil || !validSuppliedSession(*e.SessionToken) {
			return ErrNoSession
		}
		sessionHash = hashSession(*e.SessionToken)
	}
	var productID *int64
	metadata := map[string]string{}
	switch e.Type {
	case models.EventProductView, models.EventAddToCart:
		productID = e.ProductID
	case models.EventSearch:
		query := normalizeQuery(e.Query)
		if query == "" {
			return ErrEmptyQuery
		}
		metadata["query"] = query
	}
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := model.Query[models.CatalogLink]().LockForUpdate().Find(ctx, link.ID); err != nil {
			return err
		}
		recorded, err := alreadyRecorded(ctx, link, sessionHash, e.Type, productID, metadata["query"])
		if err != nil || recorded {
			return err
		}
		event := models.CatalogEvent{
			WorkspaceID: link.WorkspaceID, CatalogLinkID: link.ID, ProductID: productID,
			EventType: e.Type, SessionHash: sessionHash, OccurredAt: time.Now().UTC(),
		}
		event.Metadata.V = metadata
		return model.Create(ctx, &event)
	})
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

func newBuyerToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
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
// adds, and the same normalized query for searches.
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
