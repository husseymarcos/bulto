package buyervisit

import (
	"context"
	"errors"

	"app/intent"
	"app/models"
)

var (
	// ErrQuoteSubmitBeacon means the beacon claimed a quote_submit.
	ErrQuoteSubmitBeacon = errors.New("buyervisit: quote_submit is recorded when a quote is placed")
	// ErrMissingProduct means a product event carried no usable
	// product id.
	ErrMissingProduct = errors.New("buyervisit: event needs a product from this catalog")
	// ErrProductNotOffered means the event's product is not one this
	// link offers its buyers.
	ErrProductNotOffered = errors.New("buyervisit: product is not offered by this link")
)

type EventInput struct {
	Type                 models.EventType
	ProductID            *int64
	Query                *string
	FallbackSessionToken *string
}

// RecordEvent stores one beacon event for this visit.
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
	event := intent.Event{Type: in.Type, SessionToken: in.FallbackSessionToken}
	switch in.Type {
	case models.EventProductView, models.EventAddToCart:
		if in.ProductID == nil || *in.ProductID < 1 {
			return ErrMissingProduct
		}
		event.ProductID = in.ProductID
		// One probe trip answers offered + already-recorded (the atomic
		// insert below stays authoritative). Not-offered still precedes
		// the session failure, as the sequential checks ordered them.
		offered, recorded, err := intent.ProbeProductBeacon(ctx, v.Link, v.Buyer, event)
		if err != nil {
			return err
		}
		if !offered {
			return ErrProductNotOffered
		}
		if recorded {
			return nil
		}
		return intent.InsertBeacon(ctx, v.Link, v.Buyer, event)
	case models.EventSearch:
		if in.Query != nil {
			event.Query = *in.Query
		}
	}
	return intent.Record(ctx, v.Link, v.Buyer, event)
}
