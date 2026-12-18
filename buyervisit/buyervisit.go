// Package buyervisit is the one deep module behind a buyer's visit to
// a public share link (/c/{token}).
//
// Resolve turns a route token into a Visit: the link buyers may open
// right now (sharelinks.ResolveAvailable: present, active, unexpired,
// with its workspace and price list still there), the visitor's buyer
// session and PIN-unlock state (intent.BuyerFromRequest), and the
// link's offer priced from its price list (offers.New). Everything a
// buyer can do on the page then hangs off the Visit: Page loads what
// the catalog renders, RecordEvent stores one intent beacon, and
// PlaceQuote prices and stores a quote with its WhatsApp handoff (the
// former quoting package, folded in so a placement never needs the
// link, workspace, price list, offer, and buyer threaded through two
// constructors).
//
// Availability and lock failures are typed sentinels: ErrNotFound for
// a token buyers may not open, ErrLocked for a PIN-protected link this
// buyer has not unlocked. Fail maps them onto 404/403 in the one place
// every public handler shares; anything else is infrastructure and
// passes through as-is. Handlers keep only request parsing (form
// validation and field-error wording) and responses (Inertia props,
// head tags, cookies, redirects).
package buyervisit

import (
	"context"
	"errors"
	"net/http"

	"go.laravel.com/hash"
	"go.laravel.com/web"

	"app/intent"
	"app/models"
	"app/offers"
	"app/sharelinks"
)

var (
	// ErrNotFound means the token names no link buyers may open right
	// now: unknown, inactive, or expired. Handlers answer 404.
	ErrNotFound = errors.New("buyervisit: link not found or unavailable")
	// ErrLocked means the link is PIN-protected and this buyer has not
	// unlocked it. Handlers answer 403.
	ErrLocked = errors.New("buyervisit: link is locked for this buyer")
	// ErrWrongPIN means a submitted PIN does not match the link's PIN.
	ErrWrongPIN = errors.New("buyervisit: incorrect PIN")
)

// Visit is one buyer's resolved presence on one share link: the triple
// the catalog page runs on (link, workspace, price list), who the
// buyer is, and what the link offers them at the link's prices.
type Visit struct {
	Link      models.CatalogLink
	Workspace models.Workspace
	PriceList models.PriceList
	Buyer     intent.Buyer
	Offer     offers.Offer
}

// New builds a Visit from an already-resolved triple and buyer — for
// callers that resolved (or constructed) the pieces themselves, such
// as domain tests placing quotes without an HTTP request. The offer
// is priced from priceList.
func New(link models.CatalogLink, workspace models.Workspace, priceList models.PriceList, buyer intent.Buyer) Visit {
	return Visit{
		Link: link, Workspace: workspace, PriceList: priceList,
		Buyer: buyer, Offer: offers.New(link, priceList),
	}
}

// Resolve loads the visit for a route token from the request: the
// available link behind the token plus the buyer the request's
// cookies and session prove. An unavailable token answers
// ErrNotFound.
func Resolve(r *web.Request, token string) (Visit, error) {
	resolved, ok, err := sharelinks.ResolveAvailable(r, token)
	if err != nil {
		return Visit{}, err
	}
	if !ok {
		return Visit{}, ErrNotFound
	}
	return New(resolved.Link, resolved.Workspace, resolved.PriceList,
		intent.BuyerFromRequest(r, resolved.Link)), nil
}

// ResolveContext is Resolve without an HTTP request, for callers that
// already know the buyer: it loads the available link behind token
// and pairs it with buyer. An unavailable token answers ErrNotFound.
func ResolveContext(ctx context.Context, token string, buyer intent.Buyer) (Visit, error) {
	resolved, ok, err := sharelinks.ResolveAvailable(ctx, token)
	if err != nil {
		return Visit{}, err
	}
	if !ok {
		return Visit{}, ErrNotFound
	}
	return New(resolved.Link, resolved.Workspace, resolved.PriceList, buyer), nil
}

// Locked reports whether this buyer still has to prove the link's PIN
// before seeing products and prices.
func (v Visit) Locked() bool {
	return v.Link.PinHash != nil && !v.Buyer.Unlocked
}

// RequireUnlocked answers ErrLocked when the buyer has not unlocked a
// PIN-protected link, so mutating endpoints can refuse before doing
// any other work.
func (v Visit) RequireUnlocked() error {
	if v.Locked() {
		return ErrLocked
	}
	return nil
}

// HasPIN reports whether the link asks buyers for a PIN at all.
func (v Visit) HasPIN() bool {
	return v.Link.PinHash != nil
}

// CheckPIN proves a submitted PIN against the link's stored hash. It
// answers ErrWrongPIN for a mismatch; callers only invoke it on links
// that HasPIN.
func (v Visit) CheckPIN(pin string) error {
	if v.Link.PinHash == nil || !hash.Check(pin, *v.Link.PinHash) {
		return ErrWrongPIN
	}
	return nil
}

// EnsureCookies prepares the visit's response cookies the way the
// catalog page always has: the unlock cookie for an already-unlocked
// buyer, and a fresh buyer session cookie for a first-time visitor.
func (v Visit) EnsureCookies(r *web.Request, resp *web.Response) *web.Response {
	return intent.EnsureSessionCookie(r, v.Buyer.EnsureUnlockCookie(resp, v.Link))
}

// GrantUnlock records a PIN-verified unlock on the response: session
// first, unlock cookie mirrored for session-free requests.
func (v Visit) GrantUnlock(r *web.Request, resp *web.Response) *web.Response {
	return intent.GrantUnlock(r, v.Link, resp)
}

// Fail maps a visit failure onto its HTTP response in the one place
// the public handlers share: ErrNotFound answers 404, ErrLocked 403,
// and anything else passes through web.Fail unchanged.
func Fail(err error) *web.Response {
	switch {
	case errors.Is(err, ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, ErrLocked):
		return web.Abort(http.StatusForbidden)
	}
	return web.Fail(err)
}
