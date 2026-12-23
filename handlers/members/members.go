package members

import (
	"context"
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/admin"
	"app/httperr"
	"app/internal/phone"
	"app/members"
	"app/models"
)

type memberForm struct {
	Email          string      `json:"email" transform:"lowercase"`
	Role           models.Role `json:"role"`
	WhatsappNumber *string     `json:"whatsapp_number"`
	Active         *bool       `json:"active"`
}

var whatsappRule = rule.Func(func(_ context.Context, field validation.Field) error {
	if _, _, err := phone.ParseOptional(field.String()); err != nil {
		return field.Fail(whatsappMessage)
	}
	return nil
})

const whatsappMessage = "Ingresá el WhatsApp con código de país, por ejemplo +54 9 11 5555 0142."

func (f *memberForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Email, rule.Max(255)),
		rule.Field(&f.Role, rule.Required, rule.In(models.RoleAdmin, models.RoleRep)),
		rule.Field(&f.WhatsappNumber, rule.Max(32), whatsappRule),
		rule.Field(&f.Active, rule.Required),
	)
}

func (f memberForm) input() members.Input {
	return members.Input{Role: f.Role, Whatsapp: f.WhatsappNumber, Active: *f.Active}
}

// refusal words the reason a change was refused, on the field that caused it.
// keepAdminField is where losing the last admin is shown.
func refusal(err error, keepAdminField string) error {
	switch {
	case errors.Is(err, members.ErrNoAccount):
		return httperr.Invalid("email", "No encontramos una cuenta con ese correo.")
	case errors.Is(err, members.ErrAlreadyMember):
		return httperr.Invalid("email", "Esa cuenta ya es miembro de esta empresa.")
	case errors.Is(err, members.ErrInvalidWhatsapp):
		return httperr.Invalid("whatsapp_number", whatsappMessage)
	case errors.Is(err, members.ErrLastAdmin):
		return httperr.Invalid(keepAdminField, "La empresa necesita al menos un administrador activo.")
	case errors.Is(err, members.ErrHasHistory):
		return httperr.Invalid("delete", "Este miembro tiene enlaces o pedidos asociados. Podés desactivar su acceso.")
	}
	return err
}

func Index(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	rows, err := admin.Scoped[models.WorkspaceMember](access).With("user").
		OrderBy("id").SimplePaginate(r, r.Page(30))
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Members", inertia.Props{"workspace": workspace, "members": rows})
}

func Edit(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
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
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	err = access.Write(r, func(r *web.Request) error {
		form, err := r.Validate[memberForm]()
		if err != nil {
			return err
		}
		if form.Email == "" {
			return httperr.Invalid("email", "Ingresá el correo de una cuenta existente.")
		}
		return refusal(members.New(workspace.ID).Add(r, form.Email, form.input()), "role")
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.members.index", "workspace", workspace.ID).With("status", "Miembro agregado.")
}

func Update(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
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
		return refusal(members.New(access.Workspace.ID).Change(r, member, form.input()), "role")
	})
	if err != nil {
		return web.Fail(err)
	}
	return memberRedirect(access.Workspace.ID, "Miembro guardado.")
}

func Destroy(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	err = access.Write(r, func(r *web.Request) error {
		member, err := admin.ScopedRoute[models.WorkspaceMember](access, r, "member")
		if err != nil {
			return err
		}
		return refusal(members.New(access.Workspace.ID).Remove(r, member), "delete")
	})
	if err != nil {
		return web.Fail(err)
	}
	return memberRedirect(access.Workspace.ID, "Miembro eliminado.")
}

func memberRedirect(workspaceID int64, message string) *web.Response {
	return web.RedirectRoute("admin.members.index", "workspace", workspaceID).With("status", message)
}
