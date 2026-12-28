package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

type Role string

const (
	RoleAdmin Role = "admin"
	RoleRep   Role = "rep"
)

type WorkspaceMember struct {
	ID             int64     `json:"id"`
	WorkspaceID    int64     `json:"workspace_id"`
	UserID         int64     `json:"user_id"`
	Role           Role      `json:"role"`
	WhatsappNumber *string   `json:"whatsapp_number"`
	Active         bool      `json:"active"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`

	Workspace *Workspace `json:"workspace,omitzero" model:"belongs_to"`
	User      *User      `json:"user,omitzero" model:"belongs_to"`
}

func (m WorkspaceMember) IsAdmin() bool {
	return m.Role == RoleAdmin
}

// ActiveMember returns the user's active membership in a workspace. It returns
// a not-found error when the user is not an active member there.
func ActiveMember(ctx context.Context, userID, workspaceID int64) (WorkspaceMember, error) {
	return model.Query[WorkspaceMember]().
		WhereEq("workspace_id", workspaceID).
		WhereEq("user_id", userID).
		WhereEq("active", true).
		First(ctx)
}

// workspaceMemberRow is one ActiveWorkspaceMember JOIN row: the workspace
// columns under ws_ aliases and the member columns under m_ aliases, so
// both scan without colliding.
type workspaceMemberRow struct {
	WSID                    int64      `db:"ws_id"`
	WSName                  string     `db:"ws_name"`
	WSSlug                  string     `db:"ws_slug"`
	WSDefaultCurrency       Currency   `db:"ws_default_currency"`
	WSWhatsappDefault       *string    `db:"ws_whatsapp_default"`
	WSLogoPath              *string    `db:"ws_logo_path"`
	WSLogoWidth             *int64     `db:"ws_logo_width"`
	WSLogoHeight            *int64     `db:"ws_logo_height"`
	WSBrandColor            *string    `db:"ws_brand_color"`
	WSOnboardedAt           *time.Time `db:"ws_onboarded_at"`
	WSCatalogVersion        int64      `db:"ws_catalog_version"`
	WSReferredByWorkspaceID *int64     `db:"ws_referred_by_workspace_id"`
	WSSignupSource          *string    `db:"ws_signup_source"`
	WSSignupPlacement       *string    `db:"ws_signup_placement"`
	WSCreatedAt             time.Time  `db:"ws_created_at"`
	WSUpdatedAt             time.Time  `db:"ws_updated_at"`

	MID             int64     `db:"m_id"`
	MWorkspaceID    int64     `db:"m_workspace_id"`
	MUserID         int64     `db:"m_user_id"`
	MRole           Role      `db:"m_role"`
	MWhatsappNumber *string   `db:"m_whatsapp_number"`
	MActive         bool      `db:"m_active"`
	MCreatedAt      time.Time `db:"m_created_at"`
	MUpdatedAt      time.Time `db:"m_updated_at"`
}

func (row workspaceMemberRow) unpack() (Workspace, WorkspaceMember) {
	return Workspace{
		ID:                    row.WSID,
		Name:                  row.WSName,
		Slug:                  row.WSSlug,
		DefaultCurrency:       row.WSDefaultCurrency,
		WhatsappDefault:       row.WSWhatsappDefault,
		LogoPath:              row.WSLogoPath,
		LogoWidth:             row.WSLogoWidth,
		LogoHeight:            row.WSLogoHeight,
		BrandColor:            row.WSBrandColor,
		OnboardedAt:           row.WSOnboardedAt,
		CatalogVersion:        row.WSCatalogVersion,
		ReferredByWorkspaceID: row.WSReferredByWorkspaceID,
		SignupSource:          row.WSSignupSource,
		SignupPlacement:       row.WSSignupPlacement,
		CreatedAt:             row.WSCreatedAt,
		UpdatedAt:             row.WSUpdatedAt,
	}, WorkspaceMember{
		ID:             row.MID,
		WorkspaceID:    row.MWorkspaceID,
		UserID:         row.MUserID,
		Role:           row.MRole,
		WhatsappNumber: row.MWhatsappNumber,
		Active:         row.MActive,
		CreatedAt:      row.MCreatedAt,
		UpdatedAt:      row.MUpdatedAt,
	}
}

// ActiveWorkspaceMember returns the user's active membership in a workspace
// together with the workspace, in one INNER JOIN. It returns a not-found
// error when the user is not an active member there or the workspace does
// not exist. The unique (workspace_id, user_id) key caps the join at one
// row, with the same three conditions ActiveMember filters on.
func ActiveWorkspaceMember(ctx context.Context, userID, workspaceID int64) (Workspace, WorkspaceMember, error) {
	row, err := db.Table("workspace_members").
		Join("workspaces", "workspaces.id", "=", "workspace_members.workspace_id").
		WhereEq("workspace_members.workspace_id", workspaceID).
		WhereEq("workspace_members.user_id", userID).
		WhereEq("workspace_members.active", true).
		Select(
			"workspaces.id as ws_id",
			"workspaces.name as ws_name",
			"workspaces.slug as ws_slug",
			"workspaces.default_currency as ws_default_currency",
			"workspaces.whatsapp_default as ws_whatsapp_default",
			"workspaces.logo_path as ws_logo_path",
			"workspaces.logo_width as ws_logo_width",
			"workspaces.logo_height as ws_logo_height",
			"workspaces.brand_color as ws_brand_color",
			"workspaces.onboarded_at as ws_onboarded_at",
			"workspaces.catalog_version as ws_catalog_version",
			"workspaces.referred_by_workspace_id as ws_referred_by_workspace_id",
			"workspaces.signup_source as ws_signup_source",
			"workspaces.signup_placement as ws_signup_placement",
			"workspaces.created_at as ws_created_at",
			"workspaces.updated_at as ws_updated_at",
			"workspace_members.id as m_id",
			"workspace_members.workspace_id as m_workspace_id",
			"workspace_members.user_id as m_user_id",
			"workspace_members.role as m_role",
			"workspace_members.whatsapp_number as m_whatsapp_number",
			"workspace_members.active as m_active",
			"workspace_members.created_at as m_created_at",
			"workspace_members.updated_at as m_updated_at",
		).
		First[workspaceMemberRow](ctx)
	if err != nil {
		return Workspace{}, WorkspaceMember{}, err
	}
	workspace, member := row.unpack()
	return workspace, member, nil
}

// activeMemberKey carries the one ActiveWorkspaceMember result resolved
// for a request. It lives only in that request's context, so membership
// changes are re-read on the next request and never leak across users or
// workspaces.
type activeMemberKey struct{}

type activeMemberStash struct {
	userID      int64
	workspaceID int64
	workspace   Workspace
	member      WorkspaceMember
	err         error
}

// WithActiveWorkspaceMember returns a context carrying workspace, member
// and err as the ActiveWorkspaceMember result for userID in workspaceID.
// The bootstrap middleware stashes the route-workspace lookup once per
// request; err is kept as returned (a not-found stays a not-found) so
// callers map it exactly as they would the direct query's.
func WithActiveWorkspaceMember(ctx context.Context, userID, workspaceID int64, workspace Workspace, member WorkspaceMember, err error) context.Context {
	return context.WithValue(ctx, activeMemberKey{}, activeMemberStash{
		userID:      userID,
		workspaceID: workspaceID,
		workspace:   workspace,
		member:      member,
		err:         err,
	})
}

// StashedActiveWorkspace returns the middleware-stashed workspace, member
// and err for userID in workspaceID, with ok false when no matching stash
// exists (guest, no route workspace, or a different user/workspace) so
// callers fall back to resolving it themselves.
func StashedActiveWorkspace(ctx context.Context, userID, workspaceID int64) (Workspace, WorkspaceMember, error, bool) {
	if stash, ok := ctx.Value(activeMemberKey{}).(activeMemberStash); ok &&
		stash.userID == userID && stash.workspaceID == workspaceID {
		return stash.workspace, stash.member, stash.err, true
	}
	return Workspace{}, WorkspaceMember{}, nil, false
}

// ActiveMemberCached is ActiveMember served from the request's stash when
// one matches this user and workspace, and the direct query otherwise —
// routes without a workspace parameter (the setup wizard, whose workspace
// is found another way) and callers outside a request still query.
func ActiveMemberCached(ctx context.Context, userID, workspaceID int64) (WorkspaceMember, error) {
	if stash, ok := ctx.Value(activeMemberKey{}).(activeMemberStash); ok &&
		stash.userID == userID && stash.workspaceID == workspaceID {
		return stash.member, stash.err
	}
	return ActiveMember(ctx, userID, workspaceID)
}

// pendingOnboardingRow is one FirstPendingOnboarding JOIN row: every
// workspace column plus every membership column, prefixed so the two
// tables' id/created_at/updated_at columns cannot collide.
type pendingOnboardingRow struct {
	WSID                    int64      `db:"ws_id"`
	WSName                  string     `db:"ws_name"`
	WSSlug                  string     `db:"ws_slug"`
	WSDefaultCurrency       Currency   `db:"ws_default_currency"`
	WSWhatsappDefault       *string    `db:"ws_whatsapp_default"`
	WSLogoPath              *string    `db:"ws_logo_path"`
	WSLogoWidth             *int64     `db:"ws_logo_width"`
	WSLogoHeight            *int64     `db:"ws_logo_height"`
	WSBrandColor            *string    `db:"ws_brand_color"`
	WSOnboardedAt           *time.Time `db:"ws_onboarded_at"`
	WSCatalogVersion        int64      `db:"ws_catalog_version"`
	WSReferredByWorkspaceID *int64     `db:"ws_referred_by_workspace_id"`
	WSSignupSource          *string    `db:"ws_signup_source"`
	WSSignupPlacement       *string    `db:"ws_signup_placement"`
	WSCreatedAt             time.Time  `db:"ws_created_at"`
	WSUpdatedAt             time.Time  `db:"ws_updated_at"`

	MID             int64     `db:"m_id"`
	MWorkspaceID    int64     `db:"m_workspace_id"`
	MUserID         int64     `db:"m_user_id"`
	MRole           Role      `db:"m_role"`
	MWhatsappNumber *string   `db:"m_whatsapp_number"`
	MActive         bool      `db:"m_active"`
	MCreatedAt      time.Time `db:"m_created_at"`
	MUpdatedAt      time.Time `db:"m_updated_at"`
}

func (row pendingOnboardingRow) unpack() (Workspace, WorkspaceMember) {
	return Workspace{
		ID:                    row.WSID,
		Name:                  row.WSName,
		Slug:                  row.WSSlug,
		DefaultCurrency:       row.WSDefaultCurrency,
		WhatsappDefault:       row.WSWhatsappDefault,
		LogoPath:              row.WSLogoPath,
		LogoWidth:             row.WSLogoWidth,
		LogoHeight:            row.WSLogoHeight,
		BrandColor:            row.WSBrandColor,
		OnboardedAt:           row.WSOnboardedAt,
		CatalogVersion:        row.WSCatalogVersion,
		ReferredByWorkspaceID: row.WSReferredByWorkspaceID,
		SignupSource:          row.WSSignupSource,
		SignupPlacement:       row.WSSignupPlacement,
		CreatedAt:             row.WSCreatedAt,
		UpdatedAt:             row.WSUpdatedAt,
	}, WorkspaceMember{
		ID:             row.MID,
		WorkspaceID:    row.MWorkspaceID,
		UserID:         row.MUserID,
		Role:           row.MRole,
		WhatsappNumber: row.MWhatsappNumber,
		Active:         row.MActive,
		CreatedAt:      row.MCreatedAt,
		UpdatedAt:      row.MUpdatedAt,
	}
}

// FirstPendingOnboarding loads the first workspace the user actively
// administers that has not finished onboarding, ordered by membership ID,
// in one INNER JOIN query. It returns a not-found error when there is none.
func FirstPendingOnboarding(ctx context.Context, userID int64) (Workspace, WorkspaceMember, error) {
	row, err := db.Table("workspace_members").
		Join("workspaces", "workspaces.id", "=", "workspace_members.workspace_id").
		WhereEq("workspace_members.user_id", userID).
		WhereEq("workspace_members.active", true).
		WhereEq("workspace_members.role", RoleAdmin).
		WhereNull("workspaces.onboarded_at").
		OrderBy("workspace_members.id").
		Select(
			"workspaces.id as ws_id",
			"workspaces.name as ws_name",
			"workspaces.slug as ws_slug",
			"workspaces.default_currency as ws_default_currency",
			"workspaces.whatsapp_default as ws_whatsapp_default",
			"workspaces.logo_path as ws_logo_path",
			"workspaces.logo_width as ws_logo_width",
			"workspaces.logo_height as ws_logo_height",
			"workspaces.brand_color as ws_brand_color",
			"workspaces.onboarded_at as ws_onboarded_at",
			"workspaces.catalog_version as ws_catalog_version",
			"workspaces.referred_by_workspace_id as ws_referred_by_workspace_id",
			"workspaces.signup_source as ws_signup_source",
			"workspaces.signup_placement as ws_signup_placement",
			"workspaces.created_at as ws_created_at",
			"workspaces.updated_at as ws_updated_at",
			"workspace_members.id as m_id",
			"workspace_members.workspace_id as m_workspace_id",
			"workspace_members.user_id as m_user_id",
			"workspace_members.role as m_role",
			"workspace_members.whatsapp_number as m_whatsapp_number",
			"workspace_members.active as m_active",
			"workspace_members.created_at as m_created_at",
			"workspace_members.updated_at as m_updated_at",
		).
		First[pendingOnboardingRow](ctx)
	if err != nil {
		return Workspace{}, WorkspaceMember{}, err
	}
	workspace, member := row.unpack()
	return workspace, member, nil
}
