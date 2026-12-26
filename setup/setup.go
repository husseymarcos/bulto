// Package setup takes a new workspace to its first shareable catalog: a
// default price list, products, and a link buyers can open. The wizard's steps
// ask it what exists already, so they all agree on how far setup got.
//
// A Setup never opens a transaction or takes the workspace lock itself:
// callers run its writes inside the transaction that already serializes
// workspace writes.
package setup

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/catalogimport"
	"app/catalogwrite"
	"app/models"
	"app/pricelists"
	"app/sharelinks"
)

// ErrNothingToShare means setup still lacks a product.
var ErrNothingToShare = errors.New("setup: no product yet")

// The wizard sells one product by the unit and, optionally, by the box and by
// the bulk pack. The tier labels start with these names.
const (
	unitName = "Unidad"
	boxName  = "Caja"
	packName = "Bulto"
)

// Product is the one product typed in the wizard. Prices are per unit.
type Product struct {
	Name      string `json:"name"`
	SKU       string `json:"sku"`
	UnitCents *int64 `json:"unit_cents"`
	Box       *Pack  `json:"box"`
	Pack      *Pack  `json:"pack"`
}

type Pack struct {
	Units int64  `json:"units"`
	Cents *int64 `json:"cents"`
}

// Share is what the last step hands the admin.
type Share struct {
	Token       string
	ProductName string
}

// Setup is one workspace being set up by one of its admins.
type Setup struct {
	workspace models.Workspace
	member    models.WorkspaceMember
}

func For(workspace models.Workspace, member models.WorkspaceMember) Setup {
	return Setup{workspace: workspace, member: member}
}

// Currency is the one typed prices are stored in. The default list keeps the
// currency it was made with even when the company's changes later.
func (s Setup) Currency(ctx context.Context) (models.Currency, error) {
	list, err := pricelists.New(s.workspace.ID).Default(ctx)
	if db.IsNotFound(err) {
		return s.workspace.DefaultCurrency, nil
	}
	return list.Currency, err
}

// OpenCatalog makes sure there is a default price list and a link buyers can
// open, and returns the list.
func (s Setup) OpenCatalog(ctx context.Context) (models.PriceList, error) {
	list, _, err := s.openCatalog(ctx)
	return list, err
}

func (s Setup) openCatalog(ctx context.Context) (models.PriceList, models.CatalogLink, error) {
	list, err := pricelists.New(s.workspace.ID).EnsureDefault(ctx, s.workspace.DefaultCurrency)
	if err != nil {
		return models.PriceList{}, models.CatalogLink{}, err
	}
	link, err := sharelinks.New(s.workspace.ID).EnsureDefault(ctx, s.member.ID, list.ID)
	return list, link, err
}

// TypedProduct returns the product typed in the wizard, or nil when there is
// none that may still be edited.
func (s Setup) TypedProduct(ctx context.Context) (*Product, error) {
	stored, err := s.typed(ctx)
	if err != nil || stored.ID == 0 {
		return nil, err
	}
	tiers, err := model.Query[models.PackagingTier]().
		WhereEq("workspace_id", s.workspace.ID).WhereEq("product_id", stored.ID).
		OrderBy("sort_order").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(tiers))
	for i, tier := range tiers {
		ids[i] = tier.ID
	}
	prices, err := pricelists.New(s.workspace.ID).DefaultPrices(ctx, ids)
	if err != nil {
		return nil, err
	}
	find := func(name string) *Pack {
		for _, tier := range tiers {
			if strings.HasPrefix(tier.Label, name) {
				pack := Pack{Units: tier.UnitsPerPack}
				if cents, priced := prices[tier.ID]; priced {
					pack.Cents = &cents
				}
				return &pack
			}
		}
		return nil
	}
	product := Product{Name: stored.Name, SKU: stored.SKU, Box: find(boxName), Pack: find(packName)}
	if unit := find(unitName); unit != nil {
		product.UnitCents = unit.Cents
	}
	return &product, nil
}

// SaveProduct stores the typed product with its prices, replacing the one
// typed before, and opens the catalog. It returns catalogwrite.ErrSKUInUse
// when another product has the SKU.
func (s Setup) SaveProduct(ctx context.Context, in Product) error {
	list, err := s.OpenCatalog(ctx)
	if err != nil {
		return err
	}
	stored, err := s.typed(ctx)
	if err != nil {
		return err
	}
	writes := catalogwrite.New(s.workspace.ID)
	stored, err = writes.SaveProduct(ctx, stored, catalogwrite.ProductInput{
		SKU: in.SKU, Name: in.Name, StockStatus: models.InStock, Active: true,
	})
	if err != nil {
		return err
	}
	tiers := []catalogwrite.TierInput{{Label: unitName, UnitsPerPack: 1, MinPacks: 1}}
	prices := []*int64{in.UnitCents}
	for _, pack := range []struct {
		name string
		in   *Pack
	}{{boxName, in.Box}, {packName, in.Pack}} {
		if pack.in == nil {
			continue
		}
		tiers = append(tiers, catalogwrite.TierInput{
			Label: fmt.Sprintf("%s x%d", pack.name, pack.in.Units), UnitsPerPack: pack.in.Units, MinPacks: 1,
		})
		prices = append(prices, pack.in.Cents)
	}
	saved, err := writes.SetTiers(ctx, stored, tiers)
	if err != nil {
		return err
	}
	for i, tier := range saved {
		if err := pricelists.New(s.workspace.ID).SetPriceForTier(ctx, list, tier, prices[i]); err != nil {
			return err
		}
	}
	return nil
}

// Share returns the link to send and the product to show with it, or
// ErrNothingToShare while there is no product. It opens a new link when the
// earlier one was revoked or expired, so this step never sends the admin back.
func (s Setup) Share(ctx context.Context) (Share, error) {
	product, err := s.firstProduct(ctx)
	if err != nil {
		return Share{}, err
	}
	if product.ID == 0 {
		return Share{}, ErrNothingToShare
	}
	_, link, err := s.openCatalog(ctx)
	if err != nil {
		return Share{}, err
	}
	return Share{Token: link.Token, ProductName: product.Name}, nil
}

// Finish ends setup, whether or not every step was done. The workspace never
// goes back to the wizard.
func (s Setup) Finish(ctx context.Context) error {
	return model.Update(ctx, &s.workspace, db.Values{"onboarded_at": time.Now()})
}

// typed is the product this wizard created and may still edit, or a zero
// Product. Once an import may have added products, the oldest one is no
// longer known to be the typed one, so nothing is edited in place.
func (s Setup) typed(ctx context.Context) (models.Product, error) {
	imported, err := catalogimport.MayHaveAddedProducts(ctx, s.workspace.ID)
	if err != nil || imported {
		return models.Product{}, err
	}
	return s.firstProduct(ctx)
}

func (s Setup) firstProduct(ctx context.Context) (models.Product, error) {
	product, err := model.Query[models.Product]().WhereEq("workspace_id", s.workspace.ID).OrderBy("id").First(ctx)
	if db.IsNotFound(err) {
		return models.Product{}, nil
	}
	return product, err
}
