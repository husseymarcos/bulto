package models_test

import (
	"context"
	"errors"
	"testing"

	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

type lockSetup struct {
	workspace models.Workspace
	admin     models.WorkspaceMember
	rep       models.WorkspaceMember
	inactive  models.WorkspaceMember
	outsider  models.WorkspaceMember
	stranger  models.User
	ctx       context.Context
}

func newLockSetup(t *testing.T) lockSetup {
	t.Helper()
	client := tests.New(t)
	workspace := client.Create(factories.Workspace)
	other := client.Create(factories.Workspace)
	return lockSetup{
		workspace: workspace,
		admin:     client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin)),
		rep:       client.Create(factories.WorkspaceMember.Recycle(workspace)),
		inactive:  client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin).State(factories.Inactive)),
		outsider:  client.Create(factories.WorkspaceMember.Recycle(other).State(factories.Admin)),
		stranger:  client.Create(factories.User),
		ctx:       client.Context(),
	}
}

func TestWorkspaceAdminByUserRunsForActiveAdmin(t *testing.T) {
	s := newLockSetup(t)
	ran := false
	err := models.WithWorkspaceAdminByUser(s.ctx, s.admin.UserID, s.workspace.ID, func(_ context.Context, member models.WorkspaceMember) error {
		ran = true
		if member.ID != s.admin.ID {
			t.Fatalf("member = %d, want the admin %d", member.ID, s.admin.ID)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !ran {
		t.Fatal("apply did not run for an active admin")
	}
}

func TestWorkspaceAdminByMemberIDRunsForActiveAdmin(t *testing.T) {
	s := newLockSetup(t)
	ran := false
	err := models.WithWorkspaceAdminByMemberID(s.ctx, s.admin.ID, s.workspace.ID, func(_ context.Context, member models.WorkspaceMember) error {
		ran = true
		if member.ID != s.admin.ID {
			t.Fatalf("member = %d, want the admin %d", member.ID, s.admin.ID)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !ran {
		t.Fatal("apply did not run for an active admin")
	}
}

func TestWorkspaceAdminRefusesNonAdminsInsideLock(t *testing.T) {
	s := newLockSetup(t)
	cases := []struct {
		name string
		run  func(apply func(context.Context, models.WorkspaceMember) error) error
		want error
	}{
		{
			name: "rep by user",
			run: func(apply func(context.Context, models.WorkspaceMember) error) error {
				return models.WithWorkspaceAdminByUser(s.ctx, s.rep.UserID, s.workspace.ID, apply)
			},
			want: models.ErrMemberNotAdmin,
		},
		{
			name: "rep by member id",
			run: func(apply func(context.Context, models.WorkspaceMember) error) error {
				return models.WithWorkspaceAdminByMemberID(s.ctx, s.rep.ID, s.workspace.ID, apply)
			},
			want: models.ErrMemberNotAdmin,
		},
		{
			name: "inactive admin by user",
			run: func(apply func(context.Context, models.WorkspaceMember) error) error {
				return models.WithWorkspaceAdminByUser(s.ctx, s.inactive.UserID, s.workspace.ID, apply)
			},
			want: models.ErrMemberNotActive,
		},
		{
			name: "inactive admin by member id",
			run: func(apply func(context.Context, models.WorkspaceMember) error) error {
				return models.WithWorkspaceAdminByMemberID(s.ctx, s.inactive.ID, s.workspace.ID, apply)
			},
			want: models.ErrMemberNotActive,
		},
		{
			name: "non-member user",
			run: func(apply func(context.Context, models.WorkspaceMember) error) error {
				return models.WithWorkspaceAdminByUser(s.ctx, s.stranger.ID, s.workspace.ID, apply)
			},
			want: models.ErrMemberNotActive,
		},
		{
			name: "admin of another workspace by member id",
			run: func(apply func(context.Context, models.WorkspaceMember) error) error {
				return models.WithWorkspaceAdminByMemberID(s.ctx, s.outsider.ID, s.workspace.ID, apply)
			},
			want: models.ErrMemberNotActive,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ran := false
			err := tc.run(func(_ context.Context, _ models.WorkspaceMember) error {
				ran = true
				return nil
			})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if ran {
				t.Fatal("apply ran for a refused member")
			}
		})
	}
}

func TestWorkspaceAdminRollsBackWhenApplyFails(t *testing.T) {
	s := newLockSetup(t)
	boom := errors.New("boom")
	err := models.WithWorkspaceAdminByMemberID(s.ctx, s.admin.ID, s.workspace.ID, func(tx context.Context, _ models.WorkspaceMember) error {
		if err := model.Create(tx, &models.Category{WorkspaceID: s.workspace.ID, Name: "Bazar", Slug: "bazar"}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	count, err := model.Query[models.Category]().WhereEq("workspace_id", s.workspace.ID).Count(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("categories after rollback = %d, want 0", count)
	}
}
