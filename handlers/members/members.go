package members

import (
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/models"
)

type memberForm struct {
	Email          string      `json:"email" transform:"lowercase"`
	Role           models.Role `json:"role"`
	WhatsappNumber *string     `json:"whatsapp_number"`
	Active         *bool       `json:"active"`
}

func (f *memberForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Email, rule.Max(255)),
		rule.Field(&f.Role, rule.Required, rule.In(models.RoleAdmin, models.RoleRep)),
		rule.Field(&f.WhatsappNumber, rule.Regex(`^\+?[1-9][0-9]{6,14}$`)),
		rule.Field(&f.Active, rule.Required),
	)
}

func Index(r *web.Request) *web.Response {
	workspace, err := admin.Workspace(r)
	if err != nil {
		return web.Fail(err)
	}
	members, err := admin.Scoped[models.WorkspaceMember](workspace).With("user").
		OrderBy("id").SimplePaginate(r, r.Page(30))
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Members", inertia.Props{"workspace": workspace, "members": members})
}

func Edit(r *web.Request) *web.Response {
	workspace, err := admin.Workspace(r)
	if err != nil {
		return web.Fail(err)
	}
	member, err := admin.Scoped[models.WorkspaceMember](workspace).With("user").FromRoute(r, "member")
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Members", inertia.Props{"workspace": workspace, "member": member})
}

func Store(r *web.Request) *web.Response {
	workspace, err := admin.Workspace(r)
	if err != nil {
		return web.Fail(err)
	}
	err = admin.Write(r, workspace, func(r *web.Request) error {
		if err := auth.Authorize(r, models.CreateWorkspaceMember(&workspace)); err != nil {
			return err
		}
		form, err := r.Validate[memberForm]()
		if err != nil {
			return err
		}
		if form.Email == "" {
			return admin.Invalid("email", "Ingresá el correo de una cuenta existente.")
		}
		user, err := model.Query[models.User]().WhereEq("email", form.Email).First(r)
		if db.IsNotFound(err) {
			return admin.Invalid("email", "No encontramos una cuenta con ese correo.")
		}
		if err != nil {
			return err
		}
		exists, err := admin.Scoped[models.WorkspaceMember](workspace).WhereEq("user_id", user.ID).Exists(r)
		if err != nil {
			return err
		}
		if exists {
			return admin.Invalid("email", "Esa cuenta ya es miembro de este espacio.")
		}
		return model.Create(r, &models.WorkspaceMember{
			WorkspaceID: workspace.ID, UserID: user.ID, Role: form.Role,
			WhatsappNumber: form.WhatsappNumber, Active: *form.Active,
		})
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.members.index", "workspace", workspace.ID).With("status", "Miembro agregado.")
}

func Update(r *web.Request) *web.Response {
	workspace, err := admin.Workspace(r)
	if err != nil {
		return web.Fail(err)
	}
	err = admin.Write(r, workspace, func(r *web.Request) error {
		member, err := admin.Scoped[models.WorkspaceMember](workspace).FromRoute(r, "member")
		if err != nil {
			return err
		}
		if err := auth.Authorize(r, models.UpdateWorkspaceMember(&member)); err != nil {
			return err
		}
		form, err := r.Validate[memberForm]()
		if err != nil {
			return err
		}
		if form.Role != models.RoleAdmin || !*form.Active {
			if err := keepAdmin(r, workspace, member, "role"); err != nil {
				return err
			}
		}
		return model.Update(r, &member, db.Values{
			"role": form.Role, "whatsapp_number": form.WhatsappNumber, "active": *form.Active,
		})
	})
	if err != nil {
		return web.Fail(err)
	}
	return memberRedirect(r, workspace, "Miembro guardado.")
}

func Destroy(r *web.Request) *web.Response {
	workspace, err := admin.Workspace(r)
	if err != nil {
		return web.Fail(err)
	}
	err = admin.Write(r, workspace, func(r *web.Request) error {
		member, err := admin.Scoped[models.WorkspaceMember](workspace).FromRoute(r, "member")
		if err != nil {
			return err
		}
		if err := auth.Authorize(r, models.DeleteWorkspaceMember(&member)); err != nil {
			return err
		}
		if err := keepAdmin(r, workspace, member, "delete"); err != nil {
			return err
		}
		links, err := admin.Scoped[models.CatalogLink](workspace).WhereEq("created_by_member_id", member.ID).Exists(r)
		if err != nil {
			return err
		}
		quotes, err := admin.Scoped[models.QuoteRequest](workspace).WhereEq("rep_member_id", member.ID).Exists(r)
		if err != nil {
			return err
		}
		if links || quotes {
			return admin.Invalid("delete", "Este miembro tiene enlaces o pedidos asociados. Podés desactivar su acceso.")
		}
		return model.Delete(r, &member)
	})
	if err != nil {
		return web.Fail(err)
	}
	return memberRedirect(r, workspace, "Miembro eliminado.")
}

func memberRedirect(r *web.Request, workspace models.Workspace, message string) *web.Response {
	allowed, err := auth.Can(r, models.UpdateWorkspace(&workspace))
	if err != nil {
		return web.Fail(err)
	}
	if !allowed {
		return web.RedirectRoute("admin.index").With("status", message)
	}
	return web.RedirectRoute("admin.members.index", "workspace", workspace.ID).With("status", message)
}

func keepAdmin(r *web.Request, workspace models.Workspace, member models.WorkspaceMember, field string) error {
	if !member.Active || !member.IsAdmin() {
		return nil
	}
	another, err := admin.Scoped[models.WorkspaceMember](workspace).
		WhereEq("active", true).WhereEq("role", models.RoleAdmin).WhereNe("id", member.ID).Exists(r)
	if err != nil {
		return err
	}
	if !another {
		return admin.Invalid(field, "El espacio necesita al menos un administrador activo.")
	}
	return nil
}
