package registrations

import (
	"context"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/str"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogwrite"
	"app/mails"
	"app/models"
	"app/referral"
)

type SignUp struct {
	Name     string `json:"name"`
	Company  string `json:"company"`
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
}

func (f *SignUp) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required.Message("Escribí tu nombre."), rule.Max(255).Message("Usá un nombre más corto.")),
		rule.Field(&f.Company, rule.Required.Message("Escribí el nombre de tu empresa."), rule.Max(255).Message("Usá un nombre más corto.")),
		rule.Field(&f.Email,
			rule.Required.Message("Escribí tu email."),
			rule.Email.Message("Revisá el email, parece incompleto."),
			rule.Max(255).Message("Ese email es demasiado largo."),
			model.Unique[models.User]().Message("Ya hay una cuenta con ese email."),
		),
		rule.Field(&f.Password,
			rule.Required.Message("Escribí tu contraseña."),
			rule.Min(8).Message("Usá 8 caracteres o más."),
			hash.Password.Message("Usá una contraseña más corta."),
		),
	)
}

func Create(r *web.Request) *web.Response {
	return inertia.Render("Auth/Register", inertia.Props{})
}

// Store opens an account together with its first workspace and sends the
// new wholesaler into the setup wizard, which waits behind email
// verification and is where the verification link brings them back to.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[SignUp]()
	if err != nil {
		return web.Fail(err)
	}

	hashed, err := hash.Make(r, form.Password)
	if err != nil {
		return web.Fail(err)
	}

	referredBy, err := referral.WorkspaceID(r, referral.Slug(r))
	if err != nil {
		return web.Fail(err)
	}

	source, placement := referral.Origin(r)

	user := models.User{Name: form.Name, Email: form.Email, Password: hashed}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := model.Create(ctx, &user); err != nil {
			return err
		}
		workspace := models.Workspace{
			Name:            form.Company,
			Slug:            slugPrefix(form.Company) + "-" + strings.ToLower(str.Random(6)),
			DefaultCurrency: models.ARS,

			ReferredByWorkspaceID: referredBy,
			SignupSource:          source,
			SignupPlacement:       placement,
		}
		if err := model.Create(ctx, &workspace); err != nil {
			return err
		}
		member := models.WorkspaceMember{
			WorkspaceID: workspace.ID, UserID: user.ID, Role: models.RoleAdmin, Active: true,
		}
		return model.Create(ctx, &member)
	})
	if err != nil {
		return web.Fail(err)
	}

	if err := auth.Login(r, &user, false); err != nil {
		return web.Fail(err)
	}

	if err := mails.SendVerificationLink(r, &user); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("onboarding.company")
}

func slugPrefix(company string) string {
	slug := catalogwrite.Slug(company)
	if len(slug) > 200 {
		slug = strings.TrimRight(slug[:200], "-")
	}
	return slug
}
