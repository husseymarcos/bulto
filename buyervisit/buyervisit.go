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
	// now: unknown, inactive, or expired.
	ErrNotFound = errors.New("buyervisit: link not found or unavailable")
	// ErrLocked means the link is PIN-protected and this buyer has not
	// unlocked it.
	ErrLocked   = errors.New("buyervisit: link is locked for this buyer")
	ErrWrongPIN = errors.New("buyervisit: incorrect PIN")
	// ErrPhoneRequired means the quote opens no WhatsApp chat, so without
	// a phone the rep could never answer the buyer.
	ErrPhoneRequired = errors.New("buyervisit: buyer phone is required")
)

type Visit struct {
	Link      models.CatalogLink
	Workspace models.Workspace
	PriceList models.PriceList
	Buyer     intent.Buyer
	Offer     offers.Offer
}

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

// ResolveLink loads a lightweight visit for a route token using only the
// catalog_links row (no workspace or price list join), for callers like
// the buyer-intent beacon that never read Workspace or PriceList. An
// unavailable token answers ErrNotFound.
func ResolveLink(r *web.Request, token string) (Visit, error) {
	link, ok, err := sharelinks.ResolveAvailableLink(r, token)
	if err != nil {
		return Visit{}, err
	}
	if !ok {
		return Visit{}, ErrNotFound
	}
	return New(link, models.Workspace{}, models.PriceList{},
		intent.BuyerFromRequest(r, link)), nil
}

// Locked reports whether this buyer still has to prove the link's PIN
// before seeing products and prices.
func (v Visit) Locked() bool {
	return v.Link.PinHash != nil && !v.Buyer.Unlocked
}

// RequireUnlocked answers ErrLocked when the buyer has not unlocked a
// PIN-protected link.
func (v Visit) RequireUnlocked() error {
	if v.Locked() {
		return ErrLocked
	}
	return nil
}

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

// EnsureCookies prepares the visit's response cookies: the unlock
// cookie for an already-unlocked buyer, and a fresh buyer session
// cookie for a first-time visitor.
func (v Visit) EnsureCookies(r *web.Request, resp *web.Response) *web.Response {
	return intent.EnsureSessionCookie(r, v.Buyer.EnsureUnlockCookie(resp, v.Link))
}

// GrantUnlock records a PIN-verified unlock on the response: session
// first, unlock cookie mirrored for session-free requests.
func (v Visit) GrantUnlock(r *web.Request, resp *web.Response) *web.Response {
	return intent.GrantUnlock(r, v.Link, resp)
}

// Fail maps a visit failure onto its HTTP response: ErrNotFound
// answers 404, ErrLocked 403, and anything else passes through
// web.Fail unchanged.
func Fail(err error) *web.Response {
	switch {
	case errors.Is(err, ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, ErrLocked):
		return web.Abort(http.StatusForbidden)
	}
	return web.Fail(err)
}
