package quotes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/catalog"
	pricing "app/internal/catalog"
	"app/models"
	"app/offers"
)

type quoteForm struct {
	BuyerName  string      `json:"buyer_name"`
	BuyerPhone string      `json:"buyer_phone"`
	BuyerNote  *string     `json:"buyer_note"`
	Items      []quoteLine `json:"items"`
}

func (f *quoteForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.BuyerName, rule.Required, rule.Max(120)),
		rule.Field(&f.BuyerPhone, rule.Required, rule.Min(6), rule.Max(40)),
		rule.Field(&f.BuyerNote, rule.Max(1000)),
		rule.Field(&f.Items, rule.Required, rule.Max(100)),
	)
}

type quoteLine struct {
	TierID int64 `json:"tier_id"`
	Packs  int64 `json:"packs"`
}

func (l *quoteLine) Rules() validation.Rules {
	return validation.For(l,
		rule.Field(&l.TierID, rule.Required, rule.Min(1)),
		rule.Field(&l.Packs, rule.Required, rule.Min(1), rule.Max(1_000_000)),
	)
}

// receipt is flashed back to the catalog page so it can clear the cart and
// hand the buyer over to WhatsApp.
type receipt struct {
	ID          int64   `json:"id"`
	WhatsAppURL *string `json:"whatsapp_url"`
	Message     string  `json:"message"`
}

// Store logs the buyer's cart as a QuoteRequest attributed to the link's
// owner, priced on the server from the link's price list, and builds the
// wa.me URL that opens the order message in the rep's WhatsApp chat.
func Store(r *web.Request) *web.Response {
	link, workspace, priceList, ok, err := catalog.Available(r)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	if !catalog.Unlocked(r, link) {
		return web.Abort(http.StatusForbidden)
	}
	form, err := r.Validate[quoteForm]()
	if err != nil {
		return web.Fail(err)
	}
	buyerName := strings.TrimSpace(form.BuyerName)
	if buyerName == "" {
		return web.Fail(catalog.Invalid("buyer_name", "Ingresá tu nombre o comercio."))
	}
	buyerPhone := strings.TrimSpace(form.BuyerPhone)
	if len(buyerPhone) < 6 {
		return web.Fail(catalog.Invalid("buyer_phone", "Ingresá un teléfono de contacto válido."))
	}

	var saved receipt
	err = db.Transaction(r, func(ctx context.Context) error {
		lines := make([]offers.Line, 0, len(form.Items))
		for _, item := range form.Items {
			lines = append(lines, offers.Line{TierID: item.TierID, Packs: item.Packs})
		}
		priced, err := offers.New(link, priceList).Price(ctx, lines)
		if err != nil {
			return quoteFieldError(err)
		}
		request := models.QuoteRequest{
			WorkspaceID: link.WorkspaceID, CatalogLinkID: link.ID, RepMemberID: link.CreatedByMemberID,
			BuyerName: buyerName, BuyerPhone: buyerPhone,
			BuyerNote: note(form.BuyerNote), Currency: priceList.Currency, Status: models.QuoteNew,
		}
		if !priced.Total.Hidden {
			request.TotalCents = priced.Total.UnitPrice.Cents
		}
		request.Items.V = priced.Items
		if err := model.Create(ctx, &request); err != nil {
			return err
		}
		saved.ID = request.ID
		if err := recordQuoteEvents(ctx, r, link, request.ID, priced.Items); err != nil {
			return err
		}

		order := pricing.Order{Quote: priced.Quote, BuyerName: request.BuyerName,
			Reference: fmt.Sprintf("Pedido #%d · %s", request.ID, link.Title),
		}
		if request.BuyerNote != nil {
			order.BuyerNote = *request.BuyerNote
		}
		message, err := order.WhatsAppMessage()
		if err != nil {
			return err
		}
		saved.Message = message
		phones, err := repPhones(ctx, link, workspace)
		if err != nil {
			return err
		}
		for _, phone := range phones {
			if url, err := pricing.WhatsAppURL(phone, message); err == nil {
				saved.WhatsAppURL = &url
				break
			}
		}
		return nil
	})
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "quote", saved)
	return web.RedirectRoute("catalog.show", "token", link.Token)
}

// quoteFieldError maps an offers pricing failure onto the form field the
// buyer must fix. Failures that are not offer rules pass through as-is.
func quoteFieldError(err error) error {
	var lineErr *offers.Error
	if !errors.As(err, &lineErr) {
		return err
	}
	switch {
	case errors.Is(lineErr, offers.ErrDuplicateTier):
		return catalog.Invalid("items", "Cada presentación puede aparecer una sola vez en el pedido.")
	case errors.Is(lineErr, offers.ErrEmptyCart):
		return catalog.Invalid("items", "El pedido está vacío.")
	case errors.Is(lineErr, offers.ErrNotOffered):
		return catalog.Invalid(fmt.Sprintf("items.%d.tier_id", lineErr.Index), "Este producto ya no está disponible en el catálogo.")
	case errors.Is(lineErr, offers.ErrOutOfStock):
		return catalog.Invalid(fmt.Sprintf("items.%d.tier_id", lineErr.Index), "Este producto está sin stock.")
	case errors.Is(lineErr, offers.ErrBelowMOQ):
		return catalog.Invalid(fmt.Sprintf("items.%d.packs", lineErr.Index),
			fmt.Sprintf("El mínimo para %s es %d × %s.", lineErr.ProductName, lineErr.MinPacks, lineErr.TierLabel))
	case errors.Is(lineErr, offers.ErrNoPrice):
		return catalog.Invalid(fmt.Sprintf("items.%d.tier_id", lineErr.Index), "Esta presentación no tiene precio en tu lista.")
	case errors.Is(lineErr, offers.ErrOverflow) && lineErr.Index >= 0:
		return catalog.Invalid(fmt.Sprintf("items.%d.packs", lineErr.Index), "La cantidad es demasiado grande.")
	case errors.Is(lineErr, offers.ErrOverflow):
		return catalog.Invalid("items", "El pedido es demasiado grande para cotizarlo de una vez.")
	}
	return err
}

// repPhones lists the WhatsApp numbers to try, in order: the link owner's
// own number while they are an active member, then the workspace default.
func repPhones(ctx context.Context, link models.CatalogLink, workspace models.Workspace) ([]string, error) {
	phones := []string{}
	owner, err := model.Query[models.WorkspaceMember]().
		WhereEq("workspace_id", link.WorkspaceID).WhereEq("id", link.CreatedByMemberID).First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return nil, err
	}
	if err == nil && owner.Active && owner.WhatsappNumber != nil {
		phones = append(phones, *owner.WhatsappNumber)
	}
	if workspace.WhatsappDefault != nil {
		phones = append(phones, *workspace.WhatsappDefault)
	}
	return phones, nil
}

// recordQuoteEvents writes one quote_submit event per quoted product, in
// the same transaction as the quote, so product-level conversion signals
// never depend on a browser beacon surviving the WhatsApp handoff.
func recordQuoteEvents(ctx context.Context, r *web.Request, link models.CatalogLink, quoteID int64, items []models.QuoteItem) error {
	sessionHash := catalog.BuyerSessionHash(r)
	seen := map[int64]bool{}
	for _, item := range items {
		if seen[item.ProductID] {
			continue
		}
		seen[item.ProductID] = true
		hash := sessionHash
		if hash == "" {
			sum := sha256.Sum256([]byte(fmt.Sprintf("quote:%d:%d", quoteID, item.ProductID)))
			hash = hex.EncodeToString(sum[:])
		}
		productID := item.ProductID
		event := models.CatalogEvent{
			WorkspaceID: link.WorkspaceID, CatalogLinkID: link.ID, ProductID: &productID,
			EventType: models.EventQuoteSubmit, SessionHash: hash, OccurredAt: time.Now().UTC(),
		}
		event.Metadata.V = map[string]string{"quote_id": fmt.Sprint(quoteID)}
		if err := model.Create(ctx, &event); err != nil {
			return err
		}
	}
	return nil
}

func note(raw *string) *string {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil
	}
	trimmed := strings.TrimSpace(*raw)
	return &trimmed
}
