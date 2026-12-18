// Package pricelists owns price lists and the prices stored in them:
// the one-default-per-workspace switch, the currency lock, the
// delete-while-linked guard, the register counts, and the single
// projection of "the price of a tier in a list". Everything is scoped
// to one workspace.
//
// Like catalogwrite and sharelinks, a Service never opens a transaction
// or takes the workspace lock itself: callers run its writes inside
// the transaction that already serializes workspace writes (admin
// handlers inside admin.Write, which locks the workspace row and
// re-checks admin membership). Keeping the lock with the caller keeps
// the default switch and the other writes in one transaction. Rule
// failures are sentinel errors (matching with errors.Is); HTTP
// adapters map them onto form fields. Anything else is infrastructure
// and passes through as-is.
package pricelists

import (
	"context"
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/model"

	pricing "app/internal/catalog"
	"app/models"
)

var (
	ErrListNotFound   = errors.New("pricelists: price list not found in this workspace")
	ErrTierNotFound   = errors.New("pricelists: packaging tier not found in this workspace")
	ErrInUse          = errors.New("pricelists: a catalog link uses this price list")
	ErrCurrencyLocked = errors.New("pricelists: remove the prices before changing the list currency")
	ErrNegativePrice  = errors.New("pricelists: price must not be negative")
	ErrPriceTooLarge  = errors.New("pricelists: price over maximum")
)

// MaxUnitPriceCents is the one maximum unit price, in minor units, for
// every entry point that stores a price: the price editor, the
// onboarding wizard, and catalog imports. It is 10 billion major units
// (pesos/dollars) per unit — far above any legitimate wholesale price,
// but a bound that keeps a typo from storing absurd money. The
// onboarding wizard previously enforced this cap alone while the
// editor accepted any int64; the stricter wizard cap now applies
// everywhere a price is written through this package.
const MaxUnitPriceCents int64 = 1_000_000_000_000

// ParsePrice converts typed major-unit text ("1.234,56") to integer
// cents via the shared money parser and enforces MaxUnitPriceCents.
// Empty text returns present=false, so callers can tell "no price
// typed" apart from a price of zero.
func ParsePrice(text string) (cents int64, present bool, err error) {
	cents, present, err = pricing.ParsePriceText(text)
	if err != nil || !present {
		return 0, present, err
	}
	if err := ValidateCents(cents); err != nil {
		return 0, true, err
	}
	return cents, true, nil
}

// ValidateCents reports whether an exact minor-unit amount may be
// stored as a unit price: not negative and at most MaxUnitPriceCents.
func ValidateCents(cents int64) error {
	if cents < 0 {
		return ErrNegativePrice
	}
	if cents > MaxUnitPriceCents {
		return ErrPriceTooLarge
	}
	return nil
}

// Input is one create-or-edit payload for a price list.
type Input struct {
	Name       string
	Currency   models.Currency
	ShowPrices bool
	IsDefault  bool
}

// Service is the price-list lifecycle for one workspace. The zero
// value is not usable; build one with New.
type Service struct {
	workspaceID int64
}

func New(workspaceID int64) Service {
	return Service{workspaceID: workspaceID}
}

func (s Service) scoped() *model.Builder[models.PriceList] {
	return model.Query[models.PriceList]().WhereEq("workspace_id", s.workspaceID)
}

func (s Service) scopedItems() *model.Builder[models.PriceListItem] {
	return model.Query[models.PriceListItem]().WhereEq("workspace_id", s.workspaceID)
}

// Create stores a new price list. When the input asks for the default,
// the workspace's previous default is cleared first (the partial
// unique index allows only one), so the switch lands atomically with
// the create inside the caller's transaction.
func (s Service) Create(ctx context.Context, in Input) (models.PriceList, error) {
	if in.IsDefault {
		if err := s.clearDefaults(ctx, 0); err != nil {
			return models.PriceList{}, err
		}
	}
	list := models.PriceList{
		WorkspaceID: s.workspaceID, Name: in.Name, Currency: in.Currency,
		ShowPrices: in.ShowPrices, IsDefault: in.IsDefault,
	}
	if err := model.Create(ctx, &list); err != nil {
		return models.PriceList{}, err
	}
	return list, nil
}

// Update rewrites one of this workspace's price lists in place. The
// currency may change only while the list holds no prices
// (ErrCurrencyLocked): stored cents would otherwise silently change
// meaning. Asking for the default clears the previous default first,
// as in Create.
func (s Service) Update(ctx context.Context, list models.PriceList, in Input) (models.PriceList, error) {
	if list.WorkspaceID != s.workspaceID {
		return models.PriceList{}, ErrListNotFound
	}
	if in.Currency != list.Currency {
		hasPrices, err := s.scopedItems().WhereEq("price_list_id", list.ID).Exists(ctx)
		if err != nil {
			return models.PriceList{}, err
		}
		if hasPrices {
			return models.PriceList{}, ErrCurrencyLocked
		}
	}
	if in.IsDefault {
		if err := s.clearDefaults(ctx, list.ID); err != nil {
			return models.PriceList{}, err
		}
	}
	if err := model.Update(ctx, &list, db.Values{
		"name": in.Name, "currency": in.Currency, "show_prices": in.ShowPrices, "is_default": in.IsDefault,
	}); err != nil {
		return models.PriceList{}, err
	}
	list.Name, list.Currency, list.ShowPrices, list.IsDefault = in.Name, in.Currency, in.ShowPrices, in.IsDefault
	return list, nil
}

// Delete removes one of this workspace's price lists, refusing while a
// catalog link uses it (ErrInUse): buyers of that link would lose
// their prices. Its price items go with it.
func (s Service) Delete(ctx context.Context, list models.PriceList) error {
	if list.WorkspaceID != s.workspaceID {
		return ErrListNotFound
	}
	inUse, err := model.Query[models.CatalogLink]().
		WhereEq("workspace_id", s.workspaceID).WhereEq("price_list_id", list.ID).Exists(ctx)
	if err != nil {
		return err
	}
	if inUse {
		return ErrInUse
	}
	return model.Delete(ctx, &list)
}

// clearDefaults unsets is_default on every list in this workspace
// except exceptID (zero clears all, for a create).
func (s Service) clearDefaults(ctx context.Context, exceptID int64) error {
	_, err := s.scoped().WhereEq("is_default", true).WhereNe("id", exceptID).
		Update(ctx, db.Values{"is_default": false})
	return err
}
