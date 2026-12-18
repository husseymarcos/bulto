// Package quoting places a buyer's cart as a quote request on a share
// link (/c/{token}).
//
// Place prices the cart against the link's offer, then stores the
// QuoteRequest and its buyer-intent events in one transaction, so a
// logged quote and its conversion signals land together or not at
// all. It also builds the WhatsApp handoff: the order message for the
// rep and a wa.me URL for the first reachable number, trying the link
// owner's own number before the workspace default.
package quoting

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

// Input is one buyer's submitted cart: who they are and what they
// picked. BuyerNote is the raw form value; Place trims it and stores
// nil when it is blank.
type Input struct {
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

// Placement places quotes for one share link: the link buyers opened,
// its workspace, and the price list its prices come from. Build it
// from the same triple the catalog handler loads for the route token.
type Placement struct {
	link      models.CatalogLink
	workspace models.Workspace
	priceList models.PriceList
}

func New(link models.CatalogLink, workspace models.Workspace, priceList models.PriceList) Placement {
	return Placement{link: link, workspace: workspace, priceList: priceList}
}

// Place prices input against offer (the link's offer, priced from its
// price list) and stores the quote attributed to the link's owner,
// never trusting buyer-supplied prices. The quote row and its
// quote_submit intent events commit together. Pricing failures are
// *offers.Error values passed through as-is, so the caller can map
// them onto form fields; any other error is infrastructure.
func (p Placement) Place(ctx context.Context, offer offers.Offer, buyer intent.Buyer, input Input) (Receipt, error) {
	var saved Receipt
	err := db.Transaction(ctx, func(ctx context.Context) error {
		priced, err := offer.Price(ctx, input.Lines)
		if err != nil {
			return err
		}
		request := models.QuoteRequest{
			WorkspaceID: p.link.WorkspaceID, CatalogLinkID: p.link.ID, RepMemberID: p.link.CreatedByMemberID,
			BuyerName: input.BuyerName, BuyerPhone: input.BuyerPhone,
			BuyerNote: note(input.BuyerNote), Currency: p.priceList.Currency, Status: models.QuoteNew,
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
		if err := intent.RecordQuote(ctx, p.link, buyer, request.ID, priced.Items); err != nil {
			return err
		}

		order := pricing.Order{Quote: priced.Quote, BuyerName: request.BuyerName,
			Reference: fmt.Sprintf("Pedido #%d · %s", request.ID, p.link.Title),
		}
		if request.BuyerNote != nil {
			order.BuyerNote = *request.BuyerNote
		}
		message, err := order.WhatsAppMessage()
		if err != nil {
			return err
		}
		saved.Message = message
		phones, err := p.repPhones(ctx)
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
func (p Placement) repPhones(ctx context.Context) ([]string, error) {
	phones := []string{}
	owner, err := model.Query[models.WorkspaceMember]().
		WhereEq("workspace_id", p.link.WorkspaceID).WhereEq("id", p.link.CreatedByMemberID).First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return nil, err
	}
	if err == nil && owner.Active && owner.WhatsappNumber != nil {
		phones = append(phones, *owner.WhatsappNumber)
	}
	if p.workspace.WhatsappDefault != nil {
		phones = append(phones, *p.workspace.WhatsappDefault)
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
