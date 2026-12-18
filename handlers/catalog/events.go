package catalog

import (
	"errors"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/buyervisit"
	"app/httperr"
	"app/intent"
	"app/models"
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
// when a quote is stored (see buyervisit.PlaceQuote), so a beacon
// quote_submit is rejected rather than counted from an unverified claim.
func RecordEvent(r *web.Request) *web.Response {
	visit, err := buyervisit.Resolve(r, r.PathValue("token"))
	if err != nil {
		return buyervisit.Fail(err)
	}
	form, err := r.Validate[eventForm]()
	if err != nil {
		return web.Fail(err)
	}
	err = visit.RecordEvent(r, buyervisit.EventInput{
		Type:         models.EventType(form.EventType),
		ProductID:    form.ProductID,
		Query:        form.Query,
		SessionToken: form.SessionHash,
	})
	if err != nil {
		switch {
		case errors.Is(err, buyervisit.ErrQuoteSubmitBeacon):
			return web.Fail(httperr.Invalid("event_type", "El pedido se registra al enviar el formulario."))
		case errors.Is(err, buyervisit.ErrMissingProduct):
			return web.Fail(httperr.Invalid("product_id", "Elegí un producto del catálogo."))
		case errors.Is(err, buyervisit.ErrProductNotOffered):
			return web.Fail(httperr.Invalid("product_id", "Este producto no está en este catálogo."))
		case errors.Is(err, intent.ErrNoSession):
			return web.Fail(httperr.Invalid("session_hash", "Falta la sesión del comprador."))
		case errors.Is(err, intent.ErrEmptyQuery):
			return web.Fail(httperr.Invalid("query", "Escribí qué buscaste."))
		}
		return buyervisit.Fail(err)
	}
	return web.NoContent()
}
