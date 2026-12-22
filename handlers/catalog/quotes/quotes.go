package quotes

import (
	"errors"
	"fmt"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/buyervisit"
	"app/httperr"
	"app/internal/phone"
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
		rule.Field(&f.BuyerName, rule.Max(120)),
		rule.Field(&f.BuyerPhone, rule.Max(40)),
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

// Store logs the buyer's cart as a QuoteRequest attributed to the link's
// owner, priced on the server from the link's price list, and builds the
// wa.me URL that opens the order message in the rep's WhatsApp chat.
func Store(r *web.Request) *web.Response {
	visit, err := buyervisit.Resolve(r, r.PathValue("token"))
	if err != nil {
		return buyervisit.Fail(err)
	}
	if err := visit.RequireUnlocked(); err != nil {
		return buyervisit.Fail(err)
	}
	form, err := r.Validate[quoteForm]()
	if err != nil {
		return web.Fail(err)
	}
	buyerPhone := ""
	if strings.TrimSpace(form.BuyerPhone) != "" {
		parsed, err := phone.Parse(form.BuyerPhone)
		if err != nil {
			return web.Fail(httperr.Invalid("buyer_phone", "Ingresá un teléfono de contacto válido."))
		}
		buyerPhone = parsed.Digits()
	}
	lines := make([]offers.Line, 0, len(form.Items))
	for _, item := range form.Items {
		lines = append(lines, offers.Line{TierID: item.TierID, Packs: item.Packs})
	}
	saved, err := visit.PlaceQuote(r, buyervisit.QuoteInput{
		BuyerName: strings.TrimSpace(form.BuyerName), BuyerPhone: buyerPhone, BuyerNote: form.BuyerNote, Lines: lines,
	})
	if errors.Is(err, buyervisit.ErrPhoneRequired) {
		return web.Fail(httperr.Invalid("buyer_phone", "Dejá un teléfono para que tu vendedor pueda contactarte."))
	}
	if err != nil {
		return buyervisit.Fail(quoteFieldError(err))
	}
	inertia.Flash(r, "quote", saved)
	return web.RedirectRoute("catalog.show", "token", visit.Link.Token)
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
		return httperr.Invalid("items", "Cada presentación puede aparecer una sola vez en el pedido.")
	case errors.Is(lineErr, offers.ErrEmptyCart):
		return httperr.Invalid("items", "El pedido está vacío.")
	case errors.Is(lineErr, offers.ErrNotOffered):
		return httperr.Invalid(fmt.Sprintf("items.%d.tier_id", lineErr.Index), "Este producto ya no está disponible en el catálogo.")
	case errors.Is(lineErr, offers.ErrOutOfStock):
		return httperr.Invalid(fmt.Sprintf("items.%d.tier_id", lineErr.Index), "Este producto está sin stock.")
	case errors.Is(lineErr, offers.ErrBelowMOQ):
		return httperr.Invalid(fmt.Sprintf("items.%d.packs", lineErr.Index),
			fmt.Sprintf("El mínimo para %s es %d × %s.", lineErr.ProductName, lineErr.MinPacks, lineErr.TierLabel))
	case errors.Is(lineErr, offers.ErrNoPrice):
		return httperr.Invalid(fmt.Sprintf("items.%d.tier_id", lineErr.Index), "Esta presentación no tiene precio en tu lista.")
	case errors.Is(lineErr, offers.ErrOverflow) && lineErr.Index >= 0:
		return httperr.Invalid(fmt.Sprintf("items.%d.packs", lineErr.Index), "La cantidad es demasiado grande.")
	case errors.Is(lineErr, offers.ErrOverflow):
		return httperr.Invalid("items", "El pedido es demasiado grande para cotizarlo de una vez.")
	}
	return err
}
