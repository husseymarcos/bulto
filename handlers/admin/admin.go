package admin

import (
	"context"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"app/models"
)

func Index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	if user == nil {
		return web.Fail(auth.Deny("Iniciá sesión para administrar un espacio de trabajo."))
	}

	memberships, err := model.Query[models.WorkspaceMember]().
		WhereEq("user_id", user.ID).WhereEq("active", true).
		With("workspace").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if len(memberships) == 1 {
		return web.RedirectRoute("admin.dashboard", "workspace", memberships[0].WorkspaceID)
	}

	workspaces := make([]models.Workspace, 0, len(memberships))
	for _, membership := range memberships {
		if membership.Workspace != nil {
			workspaces = append(workspaces, *membership.Workspace)
		}
	}
	return inertia.Render("Admin/Workspaces", inertia.Props{"workspaces": workspaces, "memberships": memberships})
}

// MemberWorkspace resolves the route workspace for any active member, admin
// or rep. Non-members answer 404 so tenants can't probe each other's IDs.
func MemberWorkspace(r *web.Request) (models.Workspace, models.WorkspaceMember, error) {
	var member models.WorkspaceMember
	workspace, err := model.FromRoute[models.Workspace](r, "workspace")
	if err != nil {
		return workspace, member, err
	}
	user := models.CurrentUser(r)
	if user == nil {
		return workspace, member, auth.Deny("Iniciá sesión para continuar.")
	}
	member, err = models.ActiveMember(r, user.ID, workspace.ID)
	if db.IsNotFound(err) {
		return workspace, member, auth.DenyAsNotFound()
	}
	return workspace, member, err
}

func Workspace(r *web.Request) (models.Workspace, error) {
	workspace, err := model.FromRoute[models.Workspace](r, "workspace")
	if err != nil {
		return workspace, err
	}
	return workspace, auth.Authorize(r, models.UpdateWorkspace(&workspace))
}

func Scoped[T any](workspace models.Workspace) *model.Builder[T] {
	return model.Query[T]().WhereEq("workspace_id", workspace.ID)
}

// Write serializes changes that share workspace constraints, including default
// price list switches and category assignment versus deletion.
func Write(r *web.Request, workspace models.Workspace, apply func(*web.Request) error) error {
	return db.Transaction(r, func(ctx context.Context) error {
		if _, err := model.Query[models.Workspace]().LockForUpdate().Find(ctx, workspace.ID); err != nil {
			return err
		}
		if err := auth.Authorize(ctx, models.UpdateWorkspace(&workspace)); err != nil {
			return err
		}
		return apply(r.WithContext(ctx))
	})
}

func Invalid(field, message string) error {
	return &web.InputError{Fields: validation.Errors{{Field: field, Messages: []string{message}}}}
}
