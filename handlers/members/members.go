package members

import (
	"context"
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/pagination"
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

// memberUser is the account shown beside a member: only the name and email
// the page renders (the full user model used to ship timestamps too).
type memberUser struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// memberRow is the JSON shape for one member on the index and edit pages.
type memberRow struct {
	ID             int64       `json:"id"`
	Role           models.Role `json:"role"`
	WhatsappNumber *string     `json:"whatsapp_number"`
	Active         bool        `json:"active"`
	User           *memberUser `json:"user,omitzero"`
}

// memberScan is one joined row: the member columns plus its user's
// name/email (null when the user row is gone).
type memberScan struct {
	ID             int64
	Role           models.Role
	WhatsappNumber *string `db:"whatsapp_number"`
	Active         bool
	UserName       *string `db:"user_name"`
	UserEmail      *string `db:"user_email"`
}

func (s memberScan) row() memberRow {
	row := memberRow{ID: s.ID, Role: s.Role, WhatsappNumber: s.WhatsappNumber, Active: s.Active}
	if s.UserName != nil {
		row.User = &memberUser{Name: *s.UserName, Email: valueOrEmpty(s.UserEmail)}
	}
	return row
}

func valueOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// memberQuery reads a workspace's members with their users in one trip,
// replacing the paginate/route query plus the With("user") eager load.
func memberQuery(workspaceID int64) *db.Query {
	return db.Table("workspace_members").
		LeftJoin("users", "users.id", "=", "workspace_members.user_id").
		WhereEq("workspace_members.workspace_id", workspaceID).
		Select("workspace_members.id", "workspace_members.role", "workspace_members.whatsapp_number", "workspace_members.active",
			"users.name as user_name", "users.email as user_email")
}

func Index(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	page := r.Page(30)
	rows, err := memberQuery(workspace.ID).
		OrderBy("workspace_members.id").
		Limit(max(page.Size, 1) + 1).Offset(page.Offset()).
		Get[memberScan](r)
	if err != nil {
		return web.Fail(err)
	}
	members := pagination.NewSimple(rows, page).Map(func(s memberScan) memberRow { return s.row() })
	return inertia.Render("Admin/Members", inertia.Props{"workspace": workspace, "members": members})
}

func Edit(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	id, err := r.PathInt("member")
	if err != nil {
		return web.Fail(&db.NotFoundError{Table: "workspace_members"})
	}
	rows, err := memberQuery(workspace.ID).
		WhereEq("workspace_members.id", id).Limit(1).
		Get[memberScan](r)
	if err != nil {
		return web.Fail(err)
	}
	if len(rows) == 0 {
		return web.Fail(&db.NotFoundError{Table: "workspace_members"})
	}
	return inertia.Render("Admin/Members", inertia.Props{"workspace": workspace, "member": rows[0].row()})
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
