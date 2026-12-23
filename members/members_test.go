package members_test

import (
	"errors"
	"testing"

	"app/database/factories"
	"app/members"
	"app/models"
	"app/tests"
)

func TestTheLastActiveAdminStays(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	member := func(role models.Role, active bool) models.WorkspaceMember {
		return client.Create(factories.WorkspaceMember.Recycle(workspace), func(m *models.WorkspaceMember) {
			m.Role, m.Active = role, active
		})
	}
	admin := member(models.RoleAdmin, true)
	member(models.RoleAdmin, false)
	client.Create(factories.WorkspaceMember, func(m *models.WorkspaceMember) { m.Role = models.RoleAdmin })
	svc := members.New(workspace.ID)

	refusals := map[string]error{
		"demote":     svc.Change(ctx, admin, members.Input{Role: models.RoleRep, Active: true}),
		"deactivate": svc.Change(ctx, admin, members.Input{Role: models.RoleAdmin, Active: false}),
		"remove":     svc.Remove(ctx, admin),
	}
	for name, err := range refusals {
		if !errors.Is(err, members.ErrLastAdmin) {
			t.Errorf("%s the only active admin: err = %v, want ErrLastAdmin", name, err)
		}
	}

	member(models.RoleAdmin, true)
	if err := svc.Change(ctx, admin, members.Input{Role: models.RoleRep, Active: true}); err != nil {
		t.Errorf("demoting one of two active admins: %v", err)
	}
}

func TestMembersWithLinksOrQuotesCannotBeRemoved(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	list := client.Create(factories.PriceList.Recycle(workspace))
	rep := func() models.WorkspaceMember { return client.Create(factories.WorkspaceMember.Recycle(workspace)) }
	withLink, withQuote, fresh := rep(), rep(), rep()
	link := client.Create(factories.CatalogLink.Recycle(workspace).Recycle(list).For("created_by_member", withLink))
	client.Create(factories.QuoteRequest.For("catalog_link", link), func(q *models.QuoteRequest) { q.RepMemberID = withQuote.ID })
	svc := members.New(workspace.ID)

	for name, member := range map[string]models.WorkspaceMember{"link": withLink, "quote": withQuote} {
		if err := svc.Remove(ctx, member); !errors.Is(err, members.ErrHasHistory) {
			t.Errorf("removing a member with a %s: err = %v, want ErrHasHistory", name, err)
		}
	}
	if err := svc.Remove(ctx, fresh); err != nil {
		t.Errorf("removing a member with nothing: %v", err)
	}
}
