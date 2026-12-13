package members

import (
	"context"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	pricing "app/internal/catalog"
	"app/models"
)

type memberForm struct {
	Email          string      `json:"email" transform:"lowercase"`
	Role           models.Role `json:"role"`
	WhatsappNumber *string     `json:"whatsapp_number"`
	Active         *bool       `json:"active"`
}

// whatsappRule gates the optional WhatsApp number with the canonical
// catalog rule, so every saved number can build a wa.me link at quote
// time. Blank stays valid: the field is optional.
var whatsappRule = rule.Func(func(_ context.Context, field validation.Field) error {
	if _, err := pricing.NormalizePhone(field.String()); err != nil {
		return field.Fail("Ingresá el WhatsApp con código de país, por ejemplo +54 9 11 5555 0142.")
	}
	return nil
})

func (f *memberForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Email, rule.Max(255)),
		rule.Field(&f.Role, rule.Required, rule.In(models.RoleAdmin, models.RoleRep)),
		rule.Field(&f.WhatsappNumber, rule.Max(32), whatsappRule),
		rule.Field(&f.Active, rule.Required),
	)
}

// memberWhatsapp stores the canonical digits-only form of the typed
// number; blank means no number. Validation has already gated the input,
// so an error here is only a defensive duplicate of whatsappRule.
func memberWhatsapp(raw *string) (*string, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, nil
	}
	normalized, err := pricing.NormalizePhone(*raw)
	if err != nil {
		return nil, admin.Invalid("whatsapp_number", "Ingresá el WhatsApp con código de país, por ejemplo +54 9 11 5555 0142.")
	}
	return &normalized, nil
}

func Index(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	members, err := admin.Scoped[models.WorkspaceMember](access).With("user").
		OrderBy("id").SimplePaginate(r, r.Page(30))
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Members", inertia.Props{"workspace": workspace, "members": members})
}

func Edit(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	member, err := admin.Scoped[models.WorkspaceMember](access).With("user").FromRoute(r, "member")
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Members", inertia.Props{"workspace": workspace, "member": member})
}

func Store(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	err = access.Write(r, func(r *web.Request) error {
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
		exists, err := admin.Scoped[models.WorkspaceMember](access).WhereEq("user_id", user.ID).Exists(r)
		if err != nil {
			return err
		}
		if exists {
			return admin.Invalid("email", "Esa cuenta ya es miembro de esta empresa.")
		}
		whatsapp, err := memberWhatsapp(form.WhatsappNumber)
		if err != nil {
			return err
		}
		return model.Create(r, &models.WorkspaceMember{
			WorkspaceID: workspace.ID, UserID: user.ID, Role: form.Role,
			WhatsappNumber: whatsapp, Active: *form.Active,
		})
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.members.index", "workspace", workspace.ID).With("status", "Miembro agregado.")
}

func Update(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
		return web.Fail(err)
	}
	err = access.Write(r, func(r *web.Request) error {
		member, err := admin.ScopedRoute[models.WorkspaceMember](access, r, "member")
		if err != nil {
			return err
		}
		form, err := r.Validate[memberForm]()
		if err != nil {
			return err
		}
		if form.Role != models.RoleAdmin || !*form.Active {
			if err := keepAdmin(r, access, member, "role"); err != nil {
				return err
			}
		}
		whatsapp, err := memberWhatsapp(form.WhatsappNumber)
		if err != nil {
			return err
		}
		return model.Update(r, &member, db.Values{
			"role": form.Role, "whatsapp_number": whatsapp, "active": *form.Active,
		})
	})
	if err != nil {
		return web.Fail(err)
	}
	return memberRedirect(access.Workspace.ID, "Miembro guardado.")
}

func Destroy(r *web.Request) *web.Response {
	access, err := admin.Resolve(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := access.RequireAdmin(); err != nil {
		return web.Fail(err)
	}
	err = access.Write(r, func(r *web.Request) error {
		member, err := admin.ScopedRoute[models.WorkspaceMember](access, r, "member")
		if err != nil {
			return err
		}
		if err := keepAdmin(r, access, member, "delete"); err != nil {
			return err
		}
		links, err := admin.Scoped[models.CatalogLink](access).WhereEq("created_by_member_id", member.ID).Exists(r)
		if err != nil {
			return err
		}
		quotes, err := admin.Scoped[models.QuoteRequest](access).WhereEq("rep_member_id", member.ID).Exists(r)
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
	return memberRedirect(access.Workspace.ID, "Miembro eliminado.")
}

func memberRedirect(workspaceID int64, message string) *web.Response {
	return web.RedirectRoute("admin.members.index", "workspace", workspaceID).With("status", message)
}

func keepAdmin(r *web.Request, access admin.Access, member models.WorkspaceMember, field string) error {
	if !member.Active || !member.IsAdmin() {
		return nil
	}
	another, err := admin.Scoped[models.WorkspaceMember](access).
		WhereEq("active", true).WhereEq("role", models.RoleAdmin).WhereNe("id", member.ID).Exists(r)
	if err != nil {
		return err
	}
	if !another {
		return admin.Invalid(field, "La empresa necesita al menos un administrador activo.")
	}
	return nil
}
