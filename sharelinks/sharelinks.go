// Package sharelinks owns the share-link lifecycle: creating and editing
// catalog links (/c/{token}), their curated product picks, PIN and expiry
// rules, soft revocation, and resolving a public token to the link buyers
// may open. Everything it writes is scoped to one workspace; callers keep
// deciding who may see a link (models.CatalogLinksVisibleTo, reached
// through admin.Access.Links) and pass only links inside that scope here.
//
// Like catalogwrite, a Service never opens a transaction itself: callers
// run its writes inside the transaction that already serializes the
// request (the links handler inside admin.Transaction, onboarding inside
// admin.Write). Rule failures are sentinel errors (matching with
// errors.Is); HTTP adapters map them onto form fields. Anything else is
// infrastructure and passes through as-is.
package sharelinks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/models"
	"app/tokens"
)

var (
	ErrPriceListNotFound = errors.New("sharelinks: price list not found in this workspace")
	ErrLinkNotFound      = errors.New("sharelinks: link not found in this workspace")
	ErrInvalidExpiry     = errors.New("sharelinks: expiry must be a valid future date-time")
	ErrPicksOutOfRange   = errors.New("sharelinks: curated picks must number between 5 and 20")
	ErrPicksUnavailable  = errors.New("sharelinks: every pick must be an active product in this workspace")
	ErrTokenCollision    = errors.New("sharelinks: could not generate a unique token")
)

// Input is one create-or-edit payload for a share link. Pin is a pointer
// so updates can tell "keep the current PIN" (nil or empty) from "set a
// new one" (non-empty); ClearPin removes it instead. ExpiresAt arrives as
// a raw date-time string (RFC 3339 from the page's datetime input) and is
// parsed here; nil or empty clears the expiry. CreatedByMemberID is only
// used by Create.
type Input struct {
	Title             string
	ClientLabel       *string
	PriceListID       int64
	Scope             models.LinkScope
	ProductIDs        []int64
	Pin               *string
	ClearPin          bool
	ExpiresAt         *string
	Active            bool
	CreatedByMemberID int64
}

// Service is the share-link lifecycle for one workspace. The zero value
// is not usable; build one with New.
type Service struct {
	workspaceID int64
	now         func() time.Time
}

func New(workspaceID int64) Service {
	return Service{workspaceID: workspaceID, now: time.Now}
}

func (s Service) scoped() *model.Builder[models.CatalogLink] {
	return model.Query[models.CatalogLink]().WhereEq("workspace_id", s.workspaceID)
}

func (s Service) nowTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// Create stores a new link under a fresh random token (retrying on the
// rare collision), then records its curated picks. The price list and
// every pick must belong to this workspace, and the expiry must be in
// the future.
func (s Service) Create(ctx context.Context, in Input) (models.CatalogLink, error) {
	picks, pinHash, _, expiresAt, err := s.prepare(ctx, in, nil)
	if err != nil {
		return models.CatalogLink{}, err
	}
	link := models.CatalogLink{
		WorkspaceID: s.workspaceID, CreatedByMemberID: in.CreatedByMemberID,
		PriceListID: in.PriceListID, Title: in.Title, ClientLabel: in.ClientLabel,
		Scope: in.Scope, PinHash: pinHash, ExpiresAt: expiresAt, Active: in.Active,
	}
	if err := s.createWithToken(ctx, &link); err != nil {
		return models.CatalogLink{}, err
	}
	if err := s.replacePicks(ctx, link, picks); err != nil {
		return models.CatalogLink{}, err
	}
	return link, nil
}

// Update rewrites one of this workspace's links in place and replaces its
// curated picks. Editing an already-expired link may keep its existing
// expiry (to the minute); a new or changed expiry must be in the future.
// The PIN is kept unless the input sets a new one or clears it.
func (s Service) Update(ctx context.Context, link models.CatalogLink, in Input) (models.CatalogLink, error) {
	if link.WorkspaceID != s.workspaceID {
		return models.CatalogLink{}, ErrLinkNotFound
	}
	picks, pinHash, pinTouched, expiresAt, err := s.prepare(ctx, in, &link)
	if err != nil {
		return models.CatalogLink{}, err
	}
	values := db.Values{
		"price_list_id": in.PriceListID, "title": in.Title, "client_label": in.ClientLabel,
		"scope": in.Scope, "expires_at": expiresAt, "active": in.Active,
	}
	if pinTouched {
		values["pin_hash"] = pinHash
	}
	if err := model.Update(ctx, &link, values); err != nil {
		return models.CatalogLink{}, err
	}
	if err := s.replacePicks(ctx, link, picks); err != nil {
		return models.CatalogLink{}, err
	}
	return link, nil
}

// Revoke soft-revokes a link: it stays in the workspace (history and
// quote attribution survive) but buyers get a 404. The edit form can
// reactivate it with Update.
func (s Service) Revoke(ctx context.Context, link models.CatalogLink) error {
	if link.WorkspaceID != s.workspaceID {
		return ErrLinkNotFound
	}
	return model.Update(ctx, &link, db.Values{"active": false})
}

// Picks lists a link's curated product IDs in pick order.
func (s Service) Picks(ctx context.Context, linkID int64) ([]int64, error) {
	rows, err := model.Query[models.CatalogLinkProduct]().
		WhereEq("workspace_id", s.workspaceID).WhereEq("catalog_link_id", linkID).
		OrderBy("sort_order").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ProductID)
	}
	return ids, nil
}

// Choice is a product a curated link can pick. A hidden one is there only
// because the link already picked it; buyers do not see it.
type Choice struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	SKU    string `json:"sku"`
	Hidden bool   `json:"hidden,omitzero"`
}

// Choices lists the products a link can pick, by name: the active ones and,
// for an existing link, the hidden ones it already has.
func (s Service) Choices(ctx context.Context, link *models.CatalogLink) ([]Choice, error) {
	type row struct {
		ID     int64  `db:"id"`
		Name   string `db:"name"`
		SKU    string `db:"sku"`
		Active bool   `db:"active"`
	}
	picks := []int64{}
	if link != nil {
		stored, err := s.Picks(ctx, link.ID)
		if err != nil {
			return nil, err
		}
		picks = stored
	}
	rows, err := db.Table("products").Select("id", "name", "sku", "active").
		WhereEq("workspace_id", s.workspaceID).
		WhereGroup(func(q *db.Query) *db.Query {
			return q.WhereEq("active", true).
				OrWhereGroup(func(q *db.Query) *db.Query { return q.WhereIn("id", picks) })
		}).
		OrderBy("name").OrderBy("id").Get[row](ctx)
	if err != nil {
		return nil, err
	}
	choices := make([]Choice, 0, len(rows))
	for _, product := range rows {
		choices = append(choices, Choice{ID: product.ID, Name: product.Name, SKU: product.SKU, Hidden: !product.Active})
	}
	return choices, nil
}

// EnsureDefault returns the first link buyers can open, and opens the
// workspace's general catalog link when there is none. The new link is a
// full-catalog link on the given price list, created by memberID.
func (s Service) EnsureDefault(ctx context.Context, memberID, priceListID int64) (models.CatalogLink, error) {
	links, err := s.scoped().WhereEq("active", true).OrderBy("id").Get(ctx)
	if err != nil {
		return models.CatalogLink{}, err
	}
	now := time.Now()
	for _, link := range links {
		if link.AvailableAt(now) {
			return link, nil
		}
	}
	return s.Create(ctx, Input{
		Title: "Catálogo general", PriceListID: priceListID,
		Scope: models.ScopeFull, Active: true, CreatedByMemberID: memberID,
	})
}

// prepare validates one payload against this workspace and resolves the
// values Create and Update store: the deduplicated curated picks, the
// PIN hash (and whether it replaces the stored one), and the parsed
// expiry. A nil current means creating, so there is no stored PIN or
// expiry to keep.
func (s Service) prepare(ctx context.Context, in Input, current *models.CatalogLink) ([]int64, *string, bool, *time.Time, error) {
	found, err := model.Query[models.PriceList]().WhereEq("workspace_id", s.workspaceID).
		WhereEq("id", in.PriceListID).Exists(ctx)
	if err != nil {
		return nil, nil, false, nil, err
	}
	if !found {
		return nil, nil, false, nil, ErrPriceListNotFound
	}
	var currentExpiry *time.Time
	var currentPin *string
	if current != nil {
		currentExpiry, currentPin = current.ExpiresAt, current.PinHash
	}
	expiresAt, err := s.parseExpiry(in.ExpiresAt, currentExpiry)
	if err != nil {
		return nil, nil, false, nil, err
	}
	picks, err := s.pickedProducts(ctx, in, current)
	if err != nil {
		return nil, nil, false, nil, err
	}
	pinHash, pinTouched, err := pinHashFor(ctx, in, current == nil, currentPin)
	if err != nil {
		return nil, nil, false, nil, err
	}
	return picks, pinHash, pinTouched, expiresAt, nil
}

// pickedProducts deduplicates a curated payload (positive IDs, first
// occurrence wins), requires 5-20 picks, and requires every new pick to
// be an active product of this workspace. A pick the link already has may
// stay when its product was hidden since, and counts like any other: hiding
// a product must neither block an edit nor cost the link its pick. Full
// links pick nothing.
func (s Service) pickedProducts(ctx context.Context, in Input, current *models.CatalogLink) ([]int64, error) {
	if in.Scope != models.ScopeCurated {
		return nil, nil
	}
	seen := make(map[int64]bool, len(in.ProductIDs))
	ids := make([]int64, 0, len(in.ProductIDs))
	for _, id := range in.ProductIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) < 5 || len(ids) > 20 {
		return nil, ErrPicksOutOfRange
	}
	added := ids
	if current != nil {
		stored, err := s.Picks(ctx, current.ID)
		if err != nil {
			return nil, err
		}
		added = slices.DeleteFunc(slices.Clone(ids), func(id int64) bool { return slices.Contains(stored, id) })
	}
	count, err := model.Query[models.Product]().
		WhereEq("workspace_id", s.workspaceID).WhereEq("active", true).
		WhereIn("id", added).Count(ctx)
	if err != nil {
		return nil, err
	}
	if count != len(added) {
		return nil, ErrPicksUnavailable
	}
	return ids, nil
}

func (s Service) replacePicks(ctx context.Context, link models.CatalogLink, productIDs []int64) error {
	if _, err := model.Query[models.CatalogLinkProduct]().
		WhereEq("workspace_id", s.workspaceID).WhereEq("catalog_link_id", link.ID).
		Delete(ctx); err != nil {
		return err
	}
	if len(productIDs) == 0 {
		return nil
	}
	rows := make([]models.CatalogLinkProduct, 0, len(productIDs))
	for order, productID := range productIDs {
		rows = append(rows, models.CatalogLinkProduct{
			WorkspaceID: s.workspaceID, CatalogLinkID: link.ID, ProductID: productID, SortOrder: int64(order),
		})
	}
	return model.InsertMany(ctx, rows)
}

// parseExpiry reads a raw expiry: empty clears it, a parseable date-time
// must be in the future — except that editing an already-expired link
// may keep its existing expiry (compared to the minute, the precision
// the edit form round-trips).
func (s Service) parseExpiry(raw *string, current *time.Time) (*time.Time, error) {
	if raw == nil || *raw == "" {
		return nil, nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04"} {
		if parsed, err := time.Parse(layout, *raw); err == nil {
			if parsed.After(s.nowTime()) {
				return &parsed, nil
			}
			if current != nil && parsed.Truncate(time.Minute).Equal(current.Truncate(time.Minute)) {
				return &parsed, nil
			}
			return nil, fmt.Errorf("%w: %s is not in the future", ErrInvalidExpiry, *raw)
		}
	}
	return nil, fmt.Errorf("%w: %q is not a date-time", ErrInvalidExpiry, *raw)
}

// pinHashFor resolves the PIN to store. Clearing wins over setting; an
// absent PIN keeps the stored hash on update and stores none on create.
func pinHashFor(ctx context.Context, in Input, creating bool, current *string) (*string, bool, error) {
	if in.ClearPin {
		return nil, true, nil
	}
	if in.Pin == nil || *in.Pin == "" {
		if creating {
			return nil, true, nil
		}
		return current, false, nil
	}
	hashed, err := hash.Make(ctx, *in.Pin)
	if err != nil {
		return nil, false, err
	}
	return &hashed, true, nil
}

// createWithToken saves a new link under a fresh random token, retrying
// on the rare unique-token collision.
func (s Service) createWithToken(ctx context.Context, link *models.CatalogLink) error {
	_, err := insertWithToken(tokens.New,
		func(token string) error {
			link.Token = token
			return model.Create(ctx, link)
		},
		func(token string) (bool, error) {
			return model.Query[models.CatalogLink]().WhereEq("token", token).Exists(ctx)
		})
	return err
}

// insertWithToken calls create with a freshly generated token until one
// sticks: a create that fails because another link already holds the
// token retries with a new one, any other failure returns at once, and
// five collisions in a row answer ErrTokenCollision.
func insertWithToken(generate func() (string, error), create func(token string) error, exists func(token string) (bool, error)) (string, error) {
	for attempt := 0; attempt < 5; attempt++ {
		token, err := generate()
		if err != nil {
			return "", err
		}
		if err := create(token); err != nil {
			taken, existsErr := exists(token)
			if existsErr == nil && taken {
				continue
			}
			return "", err
		}
		return token, nil
	}
	return "", ErrTokenCollision
}

// Resolved is a public token's link with the workspace it belongs to and
// the price list its prices come from: everything a buyer page needs.
type Resolved struct {
	Link      models.CatalogLink
	Workspace models.Workspace
	PriceList models.PriceList
}

// ResolveAvailable loads the link for a public token and reports whether
// buyers may open it right now: the link exists, is active and unexpired
// at the moment the check runs (sampled after the loads, so a lookup that
// spans the expiry cannot slip through), and its workspace and price
// list are still there. Tokens are globally unique, so resolution is not
// workspace-scoped. An unavailable token answers (Resolved{}, false,
// nil); callers turn that into a 404.
func ResolveAvailable(ctx context.Context, token string) (Resolved, bool, error) {
	link, err := model.Query[models.CatalogLink]().WhereEq("token", token).First(ctx)
	if db.IsNotFound(err) {
		return Resolved{}, false, nil
	}
	if err != nil {
		return Resolved{}, false, err
	}
	// An inactive or already-expired link stays unavailable, so bail out
	// before paying for its workspace and price list loads.
	if !link.AvailableAt(time.Now()) {
		return Resolved{}, false, nil
	}
	workspace, err := model.Find[models.Workspace](ctx, link.WorkspaceID)
	if db.IsNotFound(err) {
		return Resolved{}, false, nil
	}
	if err != nil {
		return Resolved{}, false, err
	}
	priceList, err := model.Find[models.PriceList](ctx, link.PriceListID)
	if db.IsNotFound(err) {
		return Resolved{}, false, nil
	}
	if err != nil {
		return Resolved{}, false, err
	}
	if !link.AvailableAt(time.Now()) {
		return Resolved{}, false, nil
	}
	link.Workspace = &workspace
	link.PriceList = &priceList
	return Resolved{Link: link, Workspace: workspace, PriceList: priceList}, true, nil
}
