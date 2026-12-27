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
		if err != nil && !errors.Is(err, intent.ErrNoSession) {
			return err
		}
		return v.recordProbed(ctx, in, offered, recorded, err)
	case models.EventSearch:
		if in.Query != nil {
			event.Query = *in.Query
		}
	}
	return intent.Record(ctx, v.Link, v.Buyer, event)
}

// RecordProbedEvent stores one beacon event whose folded probe
// (intent.ProbeBeacon) already resolved the link and answered the
// offered and already-recorded questions, so the handler path needs
// no trip beyond the probe and the insert. The probe bits are read
// only after the quote-submit, locked, and missing-product checks
// pass — locked from the scanned PIN hash BuyerFromRequest paired
// with the probe's link subset — and the session or empty-query
// failure precedes the recorded bit, matching RecordEvent's order.
// InsertBeacon's atomic NOT EXISTS stays authoritative when the
// probe's fast path misses a racing duplicate.
func (v Visit) RecordProbedEvent(ctx context.Context, in EventInput, probe intent.BeaconProbe) error {
	return v.recordProbed(ctx, in, probe.Offered, probe.Recorded, probe.SessErr)
}

func (v Visit) recordProbed(ctx context.Context, in EventInput, offered, recorded bool, sessErr error) error {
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
		if !offered {
			return ErrProductNotOffered
		}
	case models.EventSearch:
		if in.Query != nil {
			event.Query = *in.Query
		}
	}
	if sessErr != nil {
		return sessErr
	}
	if recorded {
		return nil
	}
	return intent.InsertBeacon(ctx, v.Link, v.Buyer, event)
}
