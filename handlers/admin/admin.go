package admin

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/companylogo"
	"app/models"
)

func Index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user == nil {
		return web.Fail(auth.Deny("Iniciá sesión para administrar una empresa."))
	}

	// One LEFT JOIN reads the memberships with their workspaces in a
	// single trip, replacing the members query plus the With("workspace")
	// eager load. The workspace columns are pointers: a membership whose
	// workspace is gone reads NULLs (the FK prevents that, and the
	// branches below still skip it). Slug stays unselected; nothing here
	// reads it.
	type membershipRow struct {
		MemberID      int64       `db:"member_id"`
		WorkspaceID   int64       `db:"workspace_id"`
		Role          models.Role `db:"role"`
		WSID          *int64      `db:"ws_id"`
		WSName        *string     `db:"ws_name"`
		WSOnboardedAt *time.Time  `db:"ws_onboarded_at"`
		WSLogoPath    *string     `db:"ws_logo_path"`
		WSLogoWidth   *int64      `db:"ws_logo_width"`
		WSLogoHeight  *int64      `db:"ws_logo_height"`
	}
	memberships, err := db.Table("workspace_members").
		LeftJoinOn("workspaces", func(q *db.Query) *db.Query {
			return q.WhereColumn("workspaces.id", "=", "workspace_members.workspace_id")
		}).
		WhereEq("workspace_members.user_id", user.ID).
		WhereEq("workspace_members.active", true).
		Select(
			"workspace_members.id as member_id",
			"workspace_members.workspace_id as workspace_id",
			"workspace_members.role as role",
			"workspaces.id as ws_id",
			"workspaces.name as ws_name",
			"workspaces.onboarded_at as ws_onboarded_at",
			"workspaces.logo_path as ws_logo_path",
			"workspaces.logo_width as ws_logo_width",
			"workspaces.logo_height as ws_logo_height",
		).
		OrderBy("workspace_members.id").
		Get[membershipRow](r)
	if err != nil {
		return web.Fail(err)
	}
	if len(memberships) == 1 {
		only := memberships[0]
		if only.Role == models.RoleAdmin && only.WSID != nil && only.WSOnboardedAt == nil {
			return web.RedirectRoute("onboarding.company")
		}
		return web.RedirectRoute("admin.dashboard", "workspace", only.WorkspaceID)
	}

	companies := make([]company, 0, len(memberships))
	for _, membership := range memberships {
		if membership.WSID == nil {
			continue
		}
		workspace := models.Workspace{
			ID: *membership.WSID, Name: *membership.WSName,
			LogoPath: membership.WSLogoPath, LogoWidth: membership.WSLogoWidth, LogoHeight: membership.WSLogoHeight,
		}
		logo, err := companylogo.For(r, workspace)
		if err != nil {
			return web.Fail(err)
		}
		companies = append(companies, company{
			ID: workspace.ID, Name: workspace.Name, Role: membership.Role, Logo: logo,
		})
	}
	return inertia.Render("Admin/Workspaces", inertia.Props{
		"companies":       companies,
		"many_workspaces": len(companies) > 1,
	})
}

// company is one row of the list a member of several workspaces picks from.
type company struct {
	ID   int64             `json:"id"`
	Name string            `json:"name"`
	Role models.Role       `json:"role"`
	Logo *companylogo.View `json:"logo"`
}

// Access is the workspace a request acts in and the member acting there,
// resolved once per request. Every admin handler starts from Resolve and
// gets both from it, so membership is looked up a single time and the
// admin-versus-rep rule lives only here and in the models' visible-to
// scopes (see Links).
type Access struct {
	Workspace models.Workspace
	Member    models.WorkspaceMember

	userID int64
}

// Resolve loads the route workspace and the signed-in user's active
// membership in it, served from the middleware's one-JOIN stash when it
// ran and falling back to the route load plus For otherwise (guest, no
// route workspace). Non-members and inactive members answer 404 so
// tenants can't probe each other's IDs.
func Resolve(r *web.Request) (Access, error) {
	if user := models.CurrentUser(r); user != nil {
		if workspaceID, err := r.PathInt("workspace"); err == nil {
			workspace, member, stashErr, ok := models.StashedActiveWorkspace(r, user.ID, workspaceID)
			if ok {
				if db.IsNotFound(stashErr) {
					return Access{}, auth.DenyAsNotFound()
				}
				if stashErr != nil {
					return Access{}, stashErr
				}
				return Access{Workspace: workspace, Member: member, userID: user.ID}, nil
			}
		}
	}
	workspace, err := model.FromRoute[models.Workspace](r, "workspace")
	if err != nil {
		return Access{}, err
	}
	return For(r, workspace)
}

// For resolves the signed-in user's active membership in a workspace that
// was found some other way than the route, such as the setup wizard's.
func For(r *web.Request, workspace models.Workspace) (Access, error) {
	user := models.CurrentUser(r)
	if user == nil {
		return Access{}, auth.Deny("Iniciá sesión para continuar.")
	}
	member, err := models.ActiveMemberCached(r, user.ID, workspace.ID)
	if db.IsNotFound(err) {
		return Access{}, auth.DenyAsNotFound()
	}
	if err != nil {
		return Access{}, err
	}
	return Access{Workspace: workspace, Member: member, userID: user.ID}, nil
}

func (a Access) IsAdmin() bool {
	return a.Member.IsAdmin()
}

// RequireAdmin refuses reps. Resolve has already answered 404 for
// non-members, so the only members left to refuse are reps.
func (a Access) RequireAdmin() error {
	if !a.IsAdmin() {
		return auth.Deny("Only workspace admins can do this.")
	}
	return nil
}

// ResolveAdmin is Resolve for admin-only handlers: it additionally
// refuses reps, so authorization stays explicit at the handler entry
// point in a single call.
func ResolveAdmin(r *web.Request) (Access, error) {
	access, err := Resolve(r)
	if err != nil {
		return Access{}, err
	}
	if err := access.RequireAdmin(); err != nil {
		return Access{}, err
	}
	return access, nil
}

// Scoped limits a query to this workspace's rows.
func Scoped[T any](a Access) *model.Builder[T] {
	return model.Query[T]().WhereEq("workspace_id", a.Workspace.ID)
}

// ScopedRoute loads the route record within this workspace, answering 404
// for records of other workspaces.
func ScopedRoute[T any](a Access, r model.Request, param string) (T, error) {
	return Scoped[T](a).FromRoute(r, param)
}

// Links is every catalog link the member may see.
func (a Access) Links() *model.Builder[models.CatalogLink] {
	return models.CatalogLinksVisibleTo(a.Member)(model.Query[models.CatalogLink]())
}

// LinkFromRoute loads the route link within the visible scope, answering
// 404 for another rep's link.
func (a Access) LinkFromRoute(r model.Request, param string) (models.CatalogLink, error) {
	return a.Links().FromRoute(r, param)
}

// QuoteFromRoute loads the route quote within the visible scope, answering
// 404 for another rep's quote.
func (a Access) QuoteFromRoute(r model.Request, param string) (models.QuoteRequest, error) {
	return models.QuoteRequestsVisibleTo(a.Member)(model.Query[models.QuoteRequest]()).FromRoute(r, param)
}

// Write serializes changes that share workspace constraints, including
// default price list switches and category assignment versus deletion. It
// locks the workspace row first and re-checks admin membership inside the
// transaction, so a role change that landed after Resolve still refuses.
func (a Access) Write(r *web.Request, apply func(*web.Request) error) error {
	err := models.WithWorkspaceAdminByUser(r, a.userID, a.Workspace.ID, func(ctx context.Context, _ models.WorkspaceMember) error {
		return apply(r.WithContext(ctx))
	})
	if errors.Is(err, models.ErrMemberNotActive) {
		return auth.DenyAsNotFound()
	}
	if errors.Is(err, models.ErrMemberNotAdmin) {
		return auth.Deny("Only workspace admins can do this.")
	}
	return err
}

// Transaction runs work for any member in a database transaction, without
// the workspace lock or the admin re-check Write performs.
func (a Access) Transaction(r *web.Request, apply func(*web.Request) error) error {
	return db.Transaction(r, func(ctx context.Context) error {
		return apply(r.WithContext(ctx))
	})
}
