package imports

import (
	"context"
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogimport"
	"app/handlers/admin"
	"app/httperr"
	"app/models"
)

// maxShippedErrors caps the errors shipped per import. FailedRows always
// carries the true count, and errors_json in the database stays complete:
// this trims only what the page carries.
const maxShippedErrors = 200

type importForm struct {
	ReviewID    int64  `json:"review_id"`
	Version     string `json:"version"`
	HideMissing bool   `json:"hide_missing"`
}

func (f *importForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ReviewID, rule.Required, rule.Min(1)),
		rule.Field(&f.Version, rule.Required),
	)
}

func Index(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspace := access.Workspace
	imports, err := admin.Scoped[models.CatalogImport](access).
		OrderByDesc("created_at").OrderByDesc("id").SimplePaginate(r, r.Page(30))
	if err != nil {
		return web.Fail(err)
	}
	// Items returns the paginator's own slice, so trimming each import here
	// bounds the wire without touching what is stored.
	for i := range imports.Items() {
		if errs := imports.Items()[i].Errors.V; len(errs) > maxShippedErrors {
			imports.Items()[i].Errors.V = errs[:maxShippedErrors]
		}
	}
	return inertia.Render("Admin/Import", inertia.Props{
		"workspace": workspace,
		"lists": inertia.Func(func(ctx context.Context) (any, error) {
			return admin.Scoped[models.PriceList](access).OrderBy("name").OrderBy("id").Get(ctx)
		}),
		"imports": imports,
	})
}

// Store imports a price list the member has reviewed.
func Store(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[importForm]()
	if err != nil {
		return web.Fail(err)
	}
	done := web.RedirectRoute("admin.imports.index", "workspace", access.Workspace.ID)
	var ended bool
	review, err := admin.Scoped[models.ImportReview](access).WhereEq("id", form.ReviewID).First(r)
	if err == nil {
		ended, err = catalogimport.Confirm(r, access.Member, review, form.Version, form.HideMissing)
	}
	// A second tap on the button finds its import already in the history.
	if db.IsNotFound(err) || errors.Is(err, catalogimport.ErrReviewGone) {
		return done
	}
	if errors.Is(err, catalogimport.ErrReviewChanged) {
		return web.Fail(httperr.Invalid("version", "Tu catálogo cambió mientras revisabas. Mirá de nuevo y tocá Importar."))
	}
	if err != nil {
		return web.Fail(err)
	}
	if ended {
		return done.With("status", "Importación terminada: mirá el resultado en esta lista.")
	}
	return done.With("status", "Importación en curso: el resultado aparece en esta lista.")
}
