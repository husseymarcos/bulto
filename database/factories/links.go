package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

// CatalogLink makes an active full-catalog link. Its creator and price list
// must share a workspace, so create it with .Recycle(workspace), or pass both
// with For.
var CatalogLink = factory.New(func(fake *factory.Faker) models.CatalogLink {
	return models.CatalogLink{
		Token:  fake.Unique().Alphanumeric(32),
		Title:  fake.Words(3),
		Scope:  models.ScopeFull,
		Active: true,
	}
}).For("created_by_member", WorkspaceMember).For("price_list", PriceList).AfterMaking(func(link *models.CatalogLink) {
	if link.CreatedByMember != nil {
		link.WorkspaceID = link.CreatedByMember.WorkspaceID
	}
})

func Curated(_ *factory.Faker, link *models.CatalogLink) {
	link.Scope = models.ScopeCurated
}

// CatalogLinkProduct puts a product on a curated link. Create it with
// .Recycle(workspace), or pass both parents with For.
var CatalogLinkProduct = factory.New(func(_ *factory.Faker) models.CatalogLinkProduct {
	return models.CatalogLinkProduct{}
}).For("catalog_link", CatalogLink).For("product", Product).AfterMaking(func(lp *models.CatalogLinkProduct) {
	if lp.CatalogLink != nil {
		lp.WorkspaceID = lp.CatalogLink.WorkspaceID
	}
})

// QuoteRequest makes a new quote on a link, attributed to the link's creator.
var QuoteRequest = factory.New(func(fake *factory.Faker) models.QuoteRequest {
	return models.QuoteRequest{
		BuyerName:  fake.Name(),
		BuyerPhone: fake.PhoneNumber(),
		Currency:   models.ARS,
		Status:     models.QuoteNew,
	}
}).For("catalog_link", CatalogLink).AfterMaking(func(quote *models.QuoteRequest) {
	if quote.CatalogLink != nil {
		quote.WorkspaceID = quote.CatalogLink.WorkspaceID
		if quote.RepMemberID == 0 {
			quote.RepMemberID = quote.CatalogLink.CreatedByMemberID
		}
	}
	if quote.Items.V == nil {
		quote.Items.V = []models.QuoteItem{}
	}
})

var CatalogEvent = factory.New(func(fake *factory.Faker) models.CatalogEvent {
	return models.CatalogEvent{
		EventType:   models.EventLinkOpen,
		SessionHash: fake.Alphanumeric(32),
		OccurredAt:  fake.Now(),
	}
}).For("catalog_link", CatalogLink).AfterMaking(func(event *models.CatalogEvent) {
	if event.CatalogLink != nil {
		event.WorkspaceID = event.CatalogLink.WorkspaceID
	}
	if event.Metadata.V == nil {
		event.Metadata.V = map[string]string{}
	}
})
