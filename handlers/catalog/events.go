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
// links.
func RecordEvent(r *web.Request) *web.Response {
	// Bind captures type and parse failures without answering them
	// yet: the folded probe runs next, so an unavailable token keeps
	// its 404 ahead of any 422, as the resolve-then-validate order
	// did. Input parses once, so the ValidateInto below re-decodes
	// the same values safely.
	form, bindErr := r.Bind[eventForm]()
	event := intent.Event{
		Type:         models.EventType(form.EventType),
		ProductID:    form.ProductID,
		SessionToken: form.SessionHash,
	}
	if form.Query != nil {
		event.Query = *form.Query
	}
	probe, err := intent.ProbeBeacon(r, r.PathValue("token"), event)
	if err != nil {
		return buyervisit.Fail(err)
	}
	if !probe.Found {
		return buyervisit.Fail(buyervisit.ErrNotFound)
	}
	if bindErr != nil {
		return web.Fail(bindErr)
	}
	if err := r.ValidateInto(&form); err != nil {
		return web.Fail(err)
	}
	visit := buyervisit.New(probe.Link, models.Workspace{}, models.PriceList{},
		intent.BuyerFromRequest(r, probe.Link))
	err = visit.RecordProbedEvent(r, buyervisit.EventInput{
		Type:                 models.EventType(form.EventType),
		ProductID:            form.ProductID,
		Query:                form.Query,
		FallbackSessionToken: form.SessionHash,
	}, probe)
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
