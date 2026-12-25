package buyervisit

import (
	"context"
	"fmt"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/intent"
	pricing "app/internal/catalog"
	"app/internal/phone"
	"app/models"
	"app/offers"
)

// QuoteInput is one buyer's submitted cart for this visit. BuyerName and
// BuyerPhone may be empty. BuyerNote is the raw form value; PlaceQuote
// trims it and stores nil when it is blank.
type QuoteInput struct {
	BuyerName  string
	BuyerPhone string
	BuyerNote  *string
	Lines      []offers.Line
}

// Receipt is a placed quote: the stored row plus the WhatsApp handoff
// for the rep.
type Receipt struct {
	ID          int64               `json:"id"`
	WhatsAppURL *string             `json:"whatsapp_url"`
	Message     string              `json:"message"`
	Quote       models.QuoteRequest `json:"-"`
}

// PlaceQuote prices the cart against this visit's offer, then stores
// the QuoteRequest and its buyer-intent events in one transaction.
// Prices are never trusted from the buyer, and the quote is
// attributed to the link's owner. It also builds the WhatsApp handoff:
// the order message for the rep and a wa.me URL for the first
// reachable number, trying the link owner's own number before the
// workspace default. When neither is reachable, a quote without a
// buyer phone answers ErrPhoneRequired and stores nothing.
//
// A locked buyer answers ErrLocked before anything is priced.
// Pricing failures are *offers.Error values passed through as-is, so
// the caller can map them onto form fields; any other error is
// infrastructure.
func (v Visit) PlaceQuote(ctx context.Context, in QuoteInput) (Receipt, error) {
	if err := v.RequireUnlocked(); err != nil {
		return Receipt{}, err
	}
	var saved Receipt
	err := db.Transaction(ctx, func(ctx context.Context) error {
		priced, err := v.Offer.Price(ctx, in.Lines)
		if err != nil {
			return err
		}
		handoff, reachable, err := v.handoffPhone(ctx)
		if err != nil {
			return err
		}
		if !reachable && in.BuyerPhone == "" {
			return ErrPhoneRequired
		}
		request := models.QuoteRequest{
			WorkspaceID: v.Link.WorkspaceID, CatalogLinkID: v.Link.ID, RepMemberID: v.Link.CreatedByMemberID,
			BuyerName: in.BuyerName, BuyerPhone: in.BuyerPhone,
			BuyerNote: note(in.BuyerNote), Currency: v.PriceList.Currency, Status: models.QuoteNew,
		}
		if !priced.Total.Hidden {
			request.TotalCents = priced.Total.UnitPrice.Cents
		}
		request.Items.V = priced.Items
		if err := model.Create(ctx, &request); err != nil {
			return err
		}
		saved.ID = request.ID
		saved.Quote = request
		if err := intent.RecordQuote(ctx, v.Link, v.Buyer, request.ID, priced.Items); err != nil {
			return err
		}

		order := pricing.Order{Quote: priced.Quote, BuyerName: request.BuyerName,
			Reference: fmt.Sprintf("Pedido #%d · %s", request.ID, v.Link.Title),
		}
		if request.BuyerNote != nil {
			order.BuyerNote = *request.BuyerNote
		}
		message, err := order.WhatsAppMessage()
		if err != nil {
			return err
		}
		saved.Message = message
		if reachable {
			url := handoff.WhatsAppURL(message)
			saved.WhatsAppURL = &url
		}
		return nil
	})
	if err != nil {
		return Receipt{}, err
	}
	return saved, nil
}

// PhoneRequired reports whether this visit's quotes need a buyer phone
// because no WhatsApp number can take them.
func (v Visit) PhoneRequired(ctx context.Context) (bool, error) {
	// The workspace is already loaded: most visits need no query.
	if _, ok := usablePhone(v.Workspace.WhatsappDefault); ok {
		return false, nil
	}
	_, reachable, err := v.handoffPhone(ctx)
	return !reachable, err
}

// handoffPhone is the number quotes open a chat with: the active link
// owner's own, or else the workspace default. It is false when neither
// is usable.
func (v Visit) handoffPhone(ctx context.Context) (phone.Phone, bool, error) {
	if owner := v.Link.CreatedByMember; owner != nil {
		if owner.Active {
			if number, ok := usablePhone(owner.WhatsappNumber); ok {
				return number, true, nil
			}
		}
		number, ok := usablePhone(v.Workspace.WhatsappDefault)
		return number, ok, nil
	}
	owner, err := model.Query[models.WorkspaceMember]().
		WhereEq("workspace_id", v.Link.WorkspaceID).WhereEq("id", v.Link.CreatedByMemberID).First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return phone.Phone{}, false, err
	}
	if err == nil && owner.Active {
		if number, ok := usablePhone(owner.WhatsappNumber); ok {
			return number, true, nil
		}
	}
	number, ok := usablePhone(v.Workspace.WhatsappDefault)
	return number, ok, nil
}

func usablePhone(raw *string) (phone.Phone, bool) {
	if raw == nil {
		return phone.Phone{}, false
	}
	number, err := phone.Parse(*raw)
	return number, err == nil
}

func note(raw *string) *string {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil
	}
	trimmed := strings.TrimSpace(*raw)
	return &trimmed
}
