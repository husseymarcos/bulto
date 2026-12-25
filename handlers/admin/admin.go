package admin

import (
	"context"
	"errors"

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

	memberships, err := model.Query[models.WorkspaceMember]().
		WhereEq("user_id", user.ID).WhereEq("active", true).
		With("workspace").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if len(memberships) == 1 {
		only := memberships[0]
		if only.IsAdmin() && only.Workspace != nil && only.Workspace.OnboardedAt == nil {
			return web.RedirectRoute("onboarding.company")
		}
		return web.RedirectRoute("admin.dashboard", "workspace", only.WorkspaceID)
	}

	companies := make([]company, 0, len(memberships))
	for _, membership := range memberships {
		if membership.Workspace == nil {
			continue
		}
		logo, err := companylogo.For(r, *membership.Workspace)
		if err != nil {
			return web.Fail(err)
		}
		companies = append(companies, company{
			ID: membership.Workspace.ID, Name: membership.Workspace.Name, Role: membership.Role, Logo: logo,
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

// NewAccess wraps a workspace and active membership that were already
// resolved together in a single query.
func NewAccess(workspace models.Workspace, member models.WorkspaceMember) Access {
	return Access{Workspace: workspace, Member: member, userID: member.UserID}
}

// Resolve loads the route workspace and the signed-in user's active
// membership in it in one INNER JOIN query. Non-members and inactive
// members answer 404 so tenants can't probe each other's IDs.
func Resolve(r *web.Request) (Access, error) {
	user := models.CurrentUser(r)
	if user == nil {
		return Access{}, auth.Deny("Iniciá sesión para continuar.")
	}
	workspaceID, err := r.PathInt("workspace")
	if err != nil {
		return Access{}, auth.DenyAsNotFound()
	}
	workspace, member, err := models.ActiveWorkspaceMember(r, user.ID, workspaceID)
	if db.IsNotFound(err) {
		seedMemberCache(r, user.ID, workspaceID, models.WorkspaceMember{}, false)
		return Access{}, auth.DenyAsNotFound()
	}
	if err != nil {
		return Access{}, err
	}
	seedMemberCache(r, user.ID, workspaceID, member, true)
	return Access{Workspace: workspace, Member: member, userID: user.ID}, nil
}

// For resolves the signed-in user's active membership in a workspace that
// was found some other way than the route, such as the setup wizard's.
func For(r *web.Request, workspace models.Workspace) (Access, error) {
	user := models.CurrentUser(r)
	if user == nil {
		return Access{}, auth.Deny("Iniciá sesión para continuar.")
	}
	member, err := models.ActiveMember(r, user.ID, workspace.ID)
	if db.IsNotFound(err) {
		seedMemberCache(r, user.ID, workspace.ID, models.WorkspaceMember{}, false)
		return Access{}, auth.DenyAsNotFound()
	}
	if err != nil {
		return Access{}, err
	}
	seedMemberCache(r, user.ID, workspace.ID, member, true)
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
