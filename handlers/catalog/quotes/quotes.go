package quotes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/catalog"
	pricing "app/internal/catalog"
	"app/models"
)

type quoteForm struct {
	BuyerName  string      `json:"buyer_name"`
	BuyerPhone string      `json:"buyer_phone"`
	BuyerNote  *string     `json:"buyer_note"`
	Items      []quoteLine `json:"items"`
}

func (f *quoteForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.BuyerName, rule.Required, rule.Max(120)),
		rule.Field(&f.BuyerPhone, rule.Required, rule.Min(6), rule.Max(40)),
		rule.Field(&f.BuyerNote, rule.Max(1000)),
		rule.Field(&f.Items, rule.Required, rule.Max(100)),
	)
}

type quoteLine struct {
	TierID int64 `json:"tier_id"`
	Packs  int64 `json:"packs"`
}

func (l *quoteLine) Rules() validation.Rules {
	return validation.For(l,
		rule.Field(&l.TierID, rule.Required, rule.Min(1)),
		rule.Field(&l.Packs, rule.Required, rule.Min(1), rule.Max(1_000_000)),
	)
}

// receipt is flashed back to the catalog page so it can clear the cart and
// hand the buyer over to WhatsApp.
type receipt struct {
	ID          int64   `json:"id"`
	WhatsAppURL *string `json:"whatsapp_url"`
	Message     string  `json:"message"`
}

// Store logs the buyer's cart as a QuoteRequest attributed to the link's
// owner, priced on the server from the link's price list, and builds the
// wa.me URL that opens the order message in the rep's WhatsApp chat.
func Store(r *web.Request) *web.Response {
	link, workspace, priceList, ok, err := catalog.Available(r)
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abort(http.StatusNotFound)
	}
	if !catalog.Unlocked(r, link) {
		return web.Abort(http.StatusForbidden)
	}
	form, err := r.Validate[quoteForm]()
	if err != nil {
		return web.Fail(err)
	}
	buyerName := strings.TrimSpace(form.BuyerName)
	if buyerName == "" {
		return web.Fail(catalog.Invalid("buyer_name", "Ingresá tu nombre o comercio."))
	}
	buyerPhone := strings.TrimSpace(form.BuyerPhone)
	if len(buyerPhone) < 6 {
		return web.Fail(catalog.Invalid("buyer_phone", "Ingresá un teléfono de contacto válido."))
	}

	var saved receipt
	err = db.Transaction(r, func(ctx context.Context) error {
		quote, items, err := price(ctx, link, priceList, form.Items)
		if err != nil {
			return err
		}
		total, err := quote.Total()
		if errors.Is(err, pricing.ErrOverflow) {
			return catalog.Invalid("items", "El pedido es demasiado grande para cotizarlo de una vez.")
		}
		if err != nil {
			return err
		}
		request := models.QuoteRequest{
			WorkspaceID: link.WorkspaceID, CatalogLinkID: link.ID, RepMemberID: link.CreatedByMemberID,
			BuyerName: buyerName, BuyerPhone: buyerPhone,
			BuyerNote: note(form.BuyerNote), Currency: priceList.Currency, Status: models.QuoteNew,
		}
		if !total.Hidden {
			request.TotalCents = total.UnitPrice.Cents
		}
		request.Items.V = items
		if err := model.Create(ctx, &request); err != nil {
			return err
		}
		saved.ID = request.ID
		if err := recordQuoteEvents(ctx, r, link, request.ID, items); err != nil {
			return err
		}

		order := pricing.Order{Quote: quote, BuyerName: request.BuyerName,
			Reference: fmt.Sprintf("Pedido #%d · %s", request.ID, link.Title),
		}
		if request.BuyerNote != nil {
			order.BuyerNote = *request.BuyerNote
		}
		message, err := order.WhatsAppMessage()
		if err != nil {
			return err
		}
		saved.Message = message
		phones, err := repPhones(ctx, link, workspace)
		if err != nil {
			return err
		}
		for _, phone := range phones {
			if url, err := pricing.WhatsAppURL(phone, message); err == nil {
				saved.WhatsAppURL = &url
				break
			}
		}
		return nil
	})
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "quote", saved)
	return web.RedirectRoute("catalog.show", "token", link.Token)
}

// price resolves every cart line against what this link actually offers:
// active products on the link, their tiers, and the link's price list.
// Prices from the browser are never trusted.
func price(ctx context.Context, link models.CatalogLink, priceList models.PriceList, lines []quoteLine) (*pricing.Quote, []models.QuoteItem, error) {
	tierIDs := make([]int64, 0, len(lines))
	seen := make(map[int64]bool, len(lines))
	for _, line := range lines {
		if seen[line.TierID] {
			return nil, nil, catalog.Invalid("items", "Cada presentación puede aparecer una sola vez en el pedido.")
		}
		seen[line.TierID] = true
		tierIDs = append(tierIDs, line.TierID)
	}

	tiers, err := model.Query[models.PackagingTier]().
		WhereEq("workspace_id", link.WorkspaceID).WhereIn("id", tierIDs).Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	tiersByID := make(map[int64]models.PackagingTier, len(tiers))
	productIDs := make([]int64, 0, len(tiers))
	for _, tier := range tiers {
		tiersByID[tier.ID] = tier
		productIDs = append(productIDs, tier.ProductID)
	}
	products, err := offeredProducts(ctx, link, productIDs)
	if err != nil {
		return nil, nil, err
	}
	resolved, err := priceListFor(ctx, priceList, tierIDs)
	if err != nil {
		return nil, nil, err
	}
	quote, err := pricing.NewQuote(resolved)
	if err != nil {
		return nil, nil, err
	}

	items := make([]models.QuoteItem, 0, len(lines))
	for i, line := range lines {
		tier, found := tiersByID[line.TierID]
		product, offered := products[tier.ProductID]
		if !found || !offered {
			return nil, nil, catalog.Invalid(fmt.Sprintf("items.%d.tier_id", i), "Este producto ya no está disponible en el catálogo.")
		}
		if product.StockStatus == models.OutOfStock {
			return nil, nil, catalog.Invalid(fmt.Sprintf("items.%d.tier_id", i), "Este producto está sin stock.")
		}
		added, err := quote.Add(product.SKU, product.Name, pricing.Tier{
			ID: tier.ID, Label: tier.Label, UnitsPerPack: tier.UnitsPerPack, MinPacks: tier.MinPacks,
		}, line.Packs)
		switch {
		case errors.Is(err, pricing.ErrBelowMOQ):
			return nil, nil, catalog.Invalid(fmt.Sprintf("items.%d.packs", i),
				fmt.Sprintf("El mínimo para %s es %d × %s.", product.Name, tier.MinPacks, tier.Label))
		case errors.Is(err, pricing.ErrNoPrice):
			return nil, nil, catalog.Invalid(fmt.Sprintf("items.%d.tier_id", i), "Esta presentación no tiene precio en tu lista.")
		case errors.Is(err, pricing.ErrOverflow):
			return nil, nil, catalog.Invalid(fmt.Sprintf("items.%d.packs", i), "La cantidad es demasiado grande.")
		case err != nil:
			return nil, nil, err
		}
		subtotal, err := added.Subtotal()
		if err != nil {
			return nil, nil, err
		}
		item := models.QuoteItem{
			ProductID: product.ID, PackagingTierID: tier.ID, SKU: product.SKU, Name: product.Name,
			TierLabel: tier.Label, UnitsPerPack: tier.UnitsPerPack, Packs: line.Packs,
			PricesHidden: added.Price.Hidden,
		}
		if !added.Price.Hidden {
			item.UnitPriceCents = added.Price.UnitPrice.Cents
			item.LineTotalCents = subtotal.UnitPrice.Cents
		}
		items = append(items, item)
	}
	return quote, items, nil
}

// offeredProducts returns the active products among ids that buyers of this
// link can see: any in the workspace for a full link, only the picks for a
// curated one.
func offeredProducts(ctx context.Context, link models.CatalogLink, ids []int64) (map[int64]models.Product, error) {
	offered := map[int64]models.Product{}
	if len(ids) == 0 {
		return offered, nil
	}
	query := model.Query[models.Product]().
		WhereEq("workspace_id", link.WorkspaceID).WhereEq("active", true).WhereIn("id", ids)
	if link.Scope != models.ScopeFull {
		picks, err := model.Query[models.CatalogLinkProduct]().
			WhereEq("workspace_id", link.WorkspaceID).WhereEq("catalog_link_id", link.ID).
			WhereIn("product_id", ids).Get(ctx)
		if err != nil {
			return nil, err
		}
		if len(picks) == 0 {
			return offered, nil
		}
		picked := make([]int64, 0, len(picks))
		for _, pick := range picks {
			picked = append(picked, pick.ProductID)
		}
		query = query.WhereIn("id", picked)
	}
	products, err := query.Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, product := range products {
		offered[product.ID] = product
	}
	return offered, nil
}

func priceListFor(ctx context.Context, priceList models.PriceList, tierIDs []int64) (pricing.PriceList, error) {
	resolved := pricing.PriceList{
		Name: priceList.Name, Currency: pricing.Currency(priceList.Currency),
		ShowPrices: priceList.ShowPrices, UnitCents: map[int64]int64{},
	}
	if !priceList.ShowPrices {
		return resolved, nil
	}
	items, err := model.Query[models.PriceListItem]().
		WhereEq("workspace_id", priceList.WorkspaceID).WhereEq("price_list_id", priceList.ID).
		WhereIn("packaging_tier_id", tierIDs).Get(ctx)
	if err != nil {
		return resolved, err
	}
	for _, item := range items {
		resolved.UnitCents[item.PackagingTierID] = item.UnitPriceCents
	}
	return resolved, nil
}

// repPhones lists the WhatsApp numbers to try, in order: the link owner's
// own number while they are an active member, then the workspace default.
func repPhones(ctx context.Context, link models.CatalogLink, workspace models.Workspace) ([]string, error) {
	phones := []string{}
	owner, err := model.Query[models.WorkspaceMember]().
		WhereEq("workspace_id", link.WorkspaceID).WhereEq("id", link.CreatedByMemberID).First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return nil, err
	}
	if err == nil && owner.Active && owner.WhatsappNumber != nil {
		phones = append(phones, *owner.WhatsappNumber)
	}
	if workspace.WhatsappDefault != nil {
		phones = append(phones, *workspace.WhatsappDefault)
	}
	return phones, nil
}

// recordQuoteEvents writes one quote_submit event per quoted product, in
// the same transaction as the quote, so product-level conversion signals
// never depend on a browser beacon surviving the WhatsApp handoff.
func recordQuoteEvents(ctx context.Context, r *web.Request, link models.CatalogLink, quoteID int64, items []models.QuoteItem) error {
	sessionHash := catalog.BuyerSessionHash(r)
	seen := map[int64]bool{}
	for _, item := range items {
		if seen[item.ProductID] {
			continue
		}
		seen[item.ProductID] = true
		hash := sessionHash
		if hash == "" {
			sum := sha256.Sum256([]byte(fmt.Sprintf("quote:%d:%d", quoteID, item.ProductID)))
			hash = hex.EncodeToString(sum[:])
		}
		productID := item.ProductID
		event := models.CatalogEvent{
			WorkspaceID: link.WorkspaceID, CatalogLinkID: link.ID, ProductID: &productID,
			EventType: models.EventQuoteSubmit, SessionHash: hash, OccurredAt: time.Now().UTC(),
		}
		event.Metadata.V = map[string]string{"quote_id": fmt.Sprint(quoteID)}
		if err := model.Create(ctx, &event); err != nil {
			return err
		}
	}
	return nil
}

func note(raw *string) *string {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil
	}
	trimmed := strings.TrimSpace(*raw)
	return &trimmed
}
