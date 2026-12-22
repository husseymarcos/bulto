package feature_test

import (
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/partnerinvite"
)

func TestAdminsWithASellingTeamAreInvitedToLiquidaUntilTheyDismissIt(t *testing.T) {
	s := newLinksSetup(t)
	admin := s.client.ActingAs(s.admin.User)
	invited := func(want bool) {
		t.Helper()
		admin.Get(s.base).AssertOK().AssertProp("invite_to_liquida", want)
	}
	invite := func() models.PartnerInvite {
		t.Helper()
		invite, err := model.Query[models.PartnerInvite]().WhereEq("user_id", s.admin.UserID).Sole(s.client.Context())
		if err != nil {
			t.Fatal(err)
		}
		return invite
	}

	invited(false)
	link := s.createLink(t, func(*models.CatalogLink) {})
	quote := s.client.Create(factories.QuoteRequest.For("catalog_link", link))
	invited(false)
	if err := model.Update(s.client.Context(), &quote, db.Values{"status": models.QuoteClosed}); err != nil {
		t.Fatal(err)
	}
	invited(true)
	s.repClient().Get(s.base).AssertOK().AssertProp("invite_to_liquida", false)

	admin = s.client.ActingAs(s.admin.User)
	admin.Get("/invitaciones/liquida").AssertRedirect(partnerinvite.URL)
	if invite().OpenedAt == nil {
		t.Error("opening the invitation was not recorded")
	}
	invited(true)

	admin.Delete("/invitaciones/liquida").AssertRedirect(s.base)
	if invite().DismissedAt == nil {
		t.Error("dismissing the invitation was not recorded")
	}
	invited(false)
}

func TestASingleRepIsNotATeamToInviteToLiquida(t *testing.T) {
	s := newLinksSetup(t)
	link := s.createLink(t, func(*models.CatalogLink) {})
	s.client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) {
		q.Status = models.QuoteClosed
	})
	if err := model.Update(s.client.Context(), &s.otherRep, db.Values{"active": false}); err != nil {
		t.Fatal(err)
	}

	s.client.ActingAs(s.admin.User).Get(s.base).AssertOK().AssertProp("invite_to_liquida", false)
}
