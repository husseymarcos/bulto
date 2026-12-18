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

// QuoteInput is one buyer's submitted cart for this visit: who they
// are and what they picked. BuyerNote is the raw form value; PlaceQuote
// trims it and stores nil when it is blank.
type QuoteInput struct {
	BuyerName  string
	BuyerPhone string
	BuyerNote  *string
	Lines      []offers.Line
}

// Receipt is a placed quote: the stored row plus the WhatsApp handoff
// for the rep. It is flashed back to the catalog page, which reads ID,
// WhatsAppURL and Message to clear the cart and hand the buyer over to
// WhatsApp; Quote carries the stored row for callers that need it and
// is never part of the flash shape.
type Receipt struct {
	ID          int64               `json:"id"`
	WhatsAppURL *string             `json:"whatsapp_url"`
	Message     string              `json:"message"`
	Quote       models.QuoteRequest `json:"-"`
}

// PlaceQuote prices the cart against this visit's offer, then stores
// the QuoteRequest and its buyer-intent events in one transaction, so
// a logged quote and its conversion signals land together or not at
// all. Prices are never trusted from the buyer, and the quote is
// attributed to the link's owner. It also builds the WhatsApp handoff:
// the order message for the rep and a wa.me URL for the first
// reachable number, trying the link owner's own number before the
// workspace default.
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
		phones, err := v.repPhones(ctx)
		if err != nil {
			return err
		}
		for _, number := range phones {
			if url, err := phone.WhatsAppURL(number, message); err == nil {
				saved.WhatsAppURL = &url
				break
			}
		}
		return nil
	})
	if err != nil {
		return Receipt{}, err
	}
	return saved, nil
}

// repPhones lists the WhatsApp numbers to try, in order: the link owner's
// own number while they are an active member, then the workspace default.
func (v Visit) repPhones(ctx context.Context) ([]string, error) {
	phones := []string{}
	owner, err := model.Query[models.WorkspaceMember]().
		WhereEq("workspace_id", v.Link.WorkspaceID).WhereEq("id", v.Link.CreatedByMemberID).First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return nil, err
	}
	if err == nil && owner.Active && owner.WhatsappNumber != nil {
		phones = append(phones, *owner.WhatsappNumber)
	}
	if v.Workspace.WhatsappDefault != nil {
		phones = append(phones, *v.Workspace.WhatsappDefault)
	}
	return phones, nil
}

func note(raw *string) *string {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil
	}
	trimmed := strings.TrimSpace(*raw)
	return &trimmed
}
