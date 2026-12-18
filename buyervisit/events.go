package buyervisit

import (
	"context"
	"errors"

	"app/intent"
	"app/models"
)

var (
	// ErrQuoteSubmitBeacon means the beacon claimed a quote_submit.
	// Those are recorded server-side when a quote is placed (see
	// PlaceQuote), so a beacon claim is rejected rather than counted
	// from an unverified claim.
	ErrQuoteSubmitBeacon = errors.New("buyervisit: quote_submit is recorded when a quote is placed")
	// ErrMissingProduct means a product event carried no usable
	// product id.
	ErrMissingProduct = errors.New("buyervisit: event needs a product from this catalog")
	// ErrProductNotOffered means the event's product is not one this
	// link offers its buyers.
	ErrProductNotOffered = errors.New("buyervisit: product is not offered by this link")
)

// EventInput is one parsed beacon payload: the event type plus its
// optional product, search term, and client-supplied fallback session.
type EventInput struct {
	Type         models.EventType
	ProductID    *int64
	Query        *string
	SessionToken *string
}

// RecordEvent stores one beacon event for this visit. Events are
// deduplicated per buyer session inside intent.Record: the same
// session opening the same link, viewing or adding the same product,
// or repeating the same search records one row.
//
// A locked buyer may record only link_open; every other event answers
// ErrLocked before any product lookup. Product events must name a
// product this link offers. intent's session and empty-query failures
// (ErrNoSession, ErrEmptyQuery) pass through for the handler to map
// onto form fields.
func (v Visit) RecordEvent(ctx context.Context, in EventInput) error {
	if in.Type == models.EventQuoteSubmit {
		return ErrQuoteSubmitBeacon
	}
	if in.Type != models.EventLinkOpen && v.Locked() {
		return ErrLocked
	}
	event := intent.Event{Type: in.Type, SessionToken: in.SessionToken}
	switch in.Type {
	case models.EventProductView, models.EventAddToCart:
		if in.ProductID == nil || *in.ProductID < 1 {
			return ErrMissingProduct
		}
		offered, err := v.Offer.Offers(ctx, *in.ProductID)
		if err != nil {
			return err
		}
		if !offered {
			return ErrProductNotOffered
		}
		event.ProductID = in.ProductID
	case models.EventSearch:
		if in.Query != nil {
			event.Query = *in.Query
		}
	}
	return intent.Record(ctx, v.Link, v.Buyer, event)
}
