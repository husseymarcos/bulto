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
)

type SignUp struct {
	Name     string `json:"name"`
	Company  string `json:"company"`
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
}

func (f *SignUp) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(255)),
		rule.Field(&f.Company, rule.Required, rule.Max(255)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255), model.Unique[models.User]()),
		rule.Field(&f.Password, rule.Required, rule.Min(8), hash.Password, rule.Confirmed),
	)
}

func Create(r *web.Request) *web.Response {
	return inertia.Render("Auth/Register", inertia.Props{})
}

// Store opens an account together with its first workspace, so a new
// wholesaler lands on a dashboard they administer instead of an empty list.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[SignUp]()
	if err != nil {
		return web.Fail(err)
	}

	hashed, err := hash.Make(r, form.Password)
	if err != nil {
		return web.Fail(err)
	}

	user := models.User{Name: form.Name, Email: form.Email, Password: hashed}
	var workspace models.Workspace
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := model.Create(ctx, &user); err != nil {
			return err
		}
		workspace = models.Workspace{
			Name:            form.Company,
			Slug:            slugPrefix(form.Company) + "-" + strings.ToLower(str.Random(6)),
			DefaultCurrency: models.ARS,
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

	return web.RedirectRoute("admin.dashboard", "workspace", workspace.ID)
}

func slugPrefix(company string) string {
	slug := catalogwrite.Slug(company)
	if len(slug) > 200 {
		slug = strings.TrimRight(slug[:200], "-")
	}
	return slug
}
