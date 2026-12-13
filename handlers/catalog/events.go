package catalog

import (
	"errors"
	"net/http"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/httperr"
	"app/intent"
	"app/models"
	"app/offers"
)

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
				string(models.EventAddToCart), string(models.EventSearch),
				string(models.EventQuoteSubmit))),
	)
}

// RecordEvent is the lightweight buyer-intent beacon for public catalog
// links. Events are deduplicated per buyer session hash: the same session
// opening the same link, viewing or adding the same product, or repeating
// the same search records one row. quote_submit is recorded server-side
// when a quote is stored (see handlers/catalog/quotes), so a beacon
// quote_submit is rejected rather than counted from an unverified claim.
func RecordEvent(r *web.Request) *web.Response {
	resolved, ok, err := resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	link, priceList := resolved.Link, resolved.PriceList
	form, err := r.Validate[eventForm]()
	if err != nil {
		return web.Fail(err)
	}
	eventType := models.EventType(form.EventType)
	if eventType == models.EventQuoteSubmit {
		return web.Fail(httperr.Invalid("event_type", "El pedido se registra al enviar el formulario."))
	}
	buyer := intent.BuyerFromRequest(r, link)
	if eventType != models.EventLinkOpen && !buyer.Unlocked {
		return web.Abort(http.StatusForbidden)
	}

	event := intent.Event{Type: eventType, SessionToken: form.SessionHash}
	switch eventType {
	case models.EventProductView, models.EventAddToCart:
		if form.ProductID == nil || *form.ProductID < 1 {
			return web.Fail(httperr.Invalid("product_id", "Elegí un producto del catálogo."))
		}
		offered, err := offers.New(link, priceList).Offers(r, *form.ProductID)
		if err != nil {
			return web.Fail(err)
		}
		if !offered {
			return web.Fail(httperr.Invalid("product_id", "Este producto no está en este catálogo."))
		}
		event.ProductID = form.ProductID
	case models.EventSearch:
		if form.Query != nil {
			event.Query = *form.Query
		}
	}

	if err := intent.Record(r, link, buyer, event); err != nil {
		switch {
		case errors.Is(err, intent.ErrNoSession):
			return web.Fail(httperr.Invalid("session_hash", "Falta la sesión del comprador."))
		case errors.Is(err, intent.ErrEmptyQuery):
			return web.Fail(httperr.Invalid("query", "Escribí qué buscaste."))
		}
		return web.Fail(err)
	}
	return web.NoContent()
}
