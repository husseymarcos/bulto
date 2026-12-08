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
		WhereEq("user_id", user.ID).WhereEq("active", true).WhereEq("role", models.RoleAdmin).
		With("workspace").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	workspaces := make([]models.Workspace, 0, len(memberships))
	for _, membership := range memberships {
		if membership.Workspace != nil {
			workspaces = append(workspaces, *membership.Workspace)
		}
	}
	return inertia.Render("Admin/Workspaces", inertia.Props{"workspaces": workspaces})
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
