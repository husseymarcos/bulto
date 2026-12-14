package quotes

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/intent"
	"app/offers"
	"app/quoting"
	"app/sharelinks"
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

// Store logs the buyer's cart as a QuoteRequest attributed to the link's
// owner, priced on the server from the link's price list, and builds the
// wa.me URL that opens the order message in the rep's WhatsApp chat.
func Store(r *web.Request) *web.Response {
	resolved, ok, err := sharelinks.ResolveAvailable(r, r.PathValue("token"))
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	link, workspace, priceList := resolved.Link, resolved.Workspace, resolved.PriceList
	buyer := intent.BuyerFromRequest(r, link)
	if !buyer.Unlocked {
		return web.Abort(http.StatusForbidden)
	}
	form, err := r.Validate[quoteForm]()
	if err != nil {
		return web.Fail(err)
	}
	buyerName := strings.TrimSpace(form.BuyerName)
	if buyerName == "" {
		return web.Fail(invalid("buyer_name", "Ingresá tu nombre o comercio."))
	}
	buyerPhone := strings.TrimSpace(form.BuyerPhone)
	if len(buyerPhone) < 6 {
		return web.Fail(invalid("buyer_phone", "Ingresá un teléfono de contacto válido."))
	}
	lines := make([]offers.Line, 0, len(form.Items))
	for _, item := range form.Items {
		lines = append(lines, offers.Line{TierID: item.TierID, Packs: item.Packs})
	}
	saved, err := quoting.New(link, workspace, priceList).Place(r, offers.New(link, priceList), buyer, quoting.Input{
		BuyerName: buyerName, BuyerPhone: buyerPhone, BuyerNote: form.BuyerNote, Lines: lines,
	})
	if err != nil {
		return web.Fail(quoteFieldError(err))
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
		return invalid("items", "Cada presentación puede aparecer una sola vez en el pedido.")
	case errors.Is(lineErr, offers.ErrEmptyCart):
		return invalid("items", "El pedido está vacío.")
	case errors.Is(lineErr, offers.ErrNotOffered):
		return invalid(fmt.Sprintf("items.%d.tier_id", lineErr.Index), "Este producto ya no está disponible en el catálogo.")
	case errors.Is(lineErr, offers.ErrOutOfStock):
		return invalid(fmt.Sprintf("items.%d.tier_id", lineErr.Index), "Este producto está sin stock.")
	case errors.Is(lineErr, offers.ErrBelowMOQ):
		return invalid(fmt.Sprintf("items.%d.packs", lineErr.Index),
			fmt.Sprintf("El mínimo para %s es %d × %s.", lineErr.ProductName, lineErr.MinPacks, lineErr.TierLabel))
	case errors.Is(lineErr, offers.ErrNoPrice):
		return invalid(fmt.Sprintf("items.%d.tier_id", lineErr.Index), "Esta presentación no tiene precio en tu lista.")
	case errors.Is(lineErr, offers.ErrOverflow) && lineErr.Index >= 0:
		return invalid(fmt.Sprintf("items.%d.packs", lineErr.Index), "La cantidad es demasiado grande.")
	case errors.Is(lineErr, offers.ErrOverflow):
		return invalid("items", "El pedido es demasiado grande para cotizarlo de una vez.")
	}
	return err
}

func invalid(field, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
}
