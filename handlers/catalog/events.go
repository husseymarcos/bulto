package catalog

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/cookie"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

// buyerCookieName holds the random buyer session token. It is a browser
// session cookie, so a new visit in a new browser session counts as a new
// open while reloads inside one visit do not.
const buyerCookieName = "bulto_buyer_session"

type eventForm struct {
	EventType   string  `json:"event_type"`
	ProductID   *int64  `json:"product_id"`
	SessionHash *string `json:"session_hash"`
	Query       *string `json:"query"`
}

func (f *eventForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.EventType, rule.Required,
			rule.In(string(models.EventLinkOpen), string(models.EventProductView),
				string(models.EventSearch), string(models.EventQuoteSubmit))),
	)
}

// RecordEvent is the lightweight buyer-intent beacon for public catalog
// links. Events are deduplicated per buyer session hash: the same session
// opening the same link, viewing the same product, or repeating the same
// search records one row. quote_submit is server-recorded when a quote is
// stored (see handlers/catalog/quotes), so a beacon quote_submit is
// rejected rather than counted from an unverified claim.
func RecordEvent(r *web.Request) *web.Response {
	link, _, _, ok, err := Available(r)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	form, err := r.Validate[eventForm]()
	if err != nil {
		return web.Fail(err)
	}
	eventType := models.EventType(form.EventType)
	if eventType == models.EventQuoteSubmit {
		return web.Fail(Invalid("event_type", "El pedido se registra al enviar el formulario."))
	}
	sessionHash, err := resolveSessionHash(r, form.SessionHash)
	if err != nil {
		return web.Fail(err)
	}
	if eventType != models.EventLinkOpen && !beaconUnlocked(r, link) {
		return web.Abort(http.StatusForbidden)
	}

	var productID *int64
	metadata := map[string]string{}
	switch eventType {
	case models.EventProductView:
		if form.ProductID == nil || *form.ProductID < 1 {
			return web.Fail(Invalid("product_id", "Elegí un producto del catálogo."))
		}
		offered, err := productOffered(r, link, *form.ProductID)
		if err != nil {
			return web.Fail(err)
		}
		if !offered {
			return web.Fail(Invalid("product_id", "Este producto no está en este catálogo."))
		}
		productID = form.ProductID
	case models.EventSearch:
		query := ""
		if form.Query != nil {
			query = normalizeQuery(*form.Query)
		}
		if query == "" {
			return web.Fail(Invalid("query", "Escribí qué buscaste."))
		}
		metadata["query"] = query
	}

	// Lock the link row so concurrent tabs in one buyer session cannot
	// both pass the dedup check and record the same signal twice.
	err = db.Transaction(r, func(ctx context.Context) error {
		if _, err := model.Query[models.CatalogLink]().LockForUpdate().Find(ctx, link.ID); err != nil {
			return err
		}
		recorded, err := alreadyRecorded(ctx, link, sessionHash, eventType, productID, metadata["query"])
		if err != nil || recorded {
			return err
		}
		event := models.CatalogEvent{
			WorkspaceID: link.WorkspaceID, CatalogLinkID: link.ID, ProductID: productID,
			EventType: eventType, SessionHash: sessionHash, OccurredAt: time.Now().UTC(),
		}
		event.Metadata.V = metadata
		return model.Create(ctx, &event)
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.NoContent()
}

// beaconUnlocked checks the unlock cookie instead of the session: the
// beacon route runs without StartSession (see routes/web.go), so it must
// not read the session. The cookie holds the PIN hash that was current at
// unlock time, mirroring the session value Unlocked compares.
func beaconUnlocked(r *web.Request, link models.CatalogLink) bool {
	if link.PinHash == nil {
		return true
	}
	c, err := r.Cookie(unlockCookieName(link))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(*link.PinHash)) == 1
}

// BuyerSessionHash returns the stored session hash for this buyer's cookie,
// or "" when the buyer has no session cookie yet.
func BuyerSessionHash(r *web.Request) string {
	c, err := r.Cookie(buyerCookieName)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return ""
	}
	return hashSession(c.Value)
}

func ensureBuyerCookie(r *web.Request, resp *web.Response) *web.Response {
	if BuyerSessionHash(r) != "" {
		return resp
	}
	token, err := newBuyerToken()
	if err != nil {
		return resp
	}
	return resp.WithCookie(cookie.Session(buyerCookieName, token))
}

// resolveSessionHash prefers the buyer cookie and falls back to a
// client-supplied session token (hashed before storage) for clients whose
// cookies did not survive the catalog page load.
func resolveSessionHash(r *web.Request, supplied *string) (string, error) {
	if hash := BuyerSessionHash(r); hash != "" {
		return hash, nil
	}
	if supplied != nil && validSuppliedSession(*supplied) {
		return hashSession(*supplied), nil
	}
	return "", Invalid("session_hash", "Falta la sesión del comprador.")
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
// signal on this link: same type, same product for product views, and the
// same normalized query for searches.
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
	if eventType != models.EventSearch {
		return q.Exists(ctx)
	}
	rows, err := q.Get(ctx)
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		if row.Metadata.V["query"] == query {
			return true, nil
		}
	}
	return false, nil
}

// productOffered reports whether buyers of this link can see the product:
// an active product of the workspace, picked for curated links.
func productOffered(r *web.Request, link models.CatalogLink, productID int64) (bool, error) {
	found, err := model.Query[models.Product]().
		WhereEq("workspace_id", link.WorkspaceID).
		WhereEq("id", productID).
		WhereEq("active", true).
		Exists(r)
	if err != nil || !found || link.Scope == models.ScopeFull {
		return found, err
	}
	return model.Query[models.CatalogLinkProduct]().
		WhereEq("workspace_id", link.WorkspaceID).
		WhereEq("catalog_link_id", link.ID).
		WhereEq("product_id", productID).
		Exists(r)
}
