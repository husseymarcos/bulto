// Package reviews shows what an uploaded price list would change before it
// is imported.
package reviews

import (
	"errors"
	"strconv"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/catalogimport"
	"app/handlers/admin"
	"app/httperr"
	"app/internal/spreadsheet"
	"app/models"
)

type reviewForm struct {
	File        *web.Upload `json:"file"`
	PriceListID int64       `json:"price_list_id"`
}

func (f *reviewForm) Rules() validation.Rules {
	return validation.For(f,
		catalogimport.Spreadsheet(&f.File),
		rule.Field(&f.PriceListID, rule.Required, rule.Min(1)),
	)
}

func Store(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[reviewForm]()
	if err != nil {
		return web.Fail(err)
	}
	exists, err := admin.Scoped[models.PriceList](access).WhereEq("id", form.PriceListID).Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if !exists {
		return web.Fail(httperr.Invalid("price_list_id", "Elegí una lista de precios de esta empresa."))
	}
	review, err := catalogimport.Upload(r, access.Member, form.PriceListID, form.File)
	var unreadable *spreadsheet.FileError
	if errors.As(err, &unreadable) {
		return web.Fail(httperr.Invalid("file", unreadable.Message))
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.import-reviews.show", "workspace", access.Workspace.ID, "review", review.ID)
}

// reviewRow is the joined review+list scan: every column of both tables
// under r_/l_ aliases (id, workspace_id, and timestamps collide).
type reviewRow struct {
	RID                 int64     `db:"r_id"`
	RWorkspaceID        int64     `db:"r_workspace_id"`
	RPriceListID        int64     `db:"r_price_list_id"`
	RUploadedByMemberID int64     `db:"r_uploaded_by_member_id"`
	RFilename           string    `db:"r_filename"`
	RStoragePath        string    `db:"r_storage_path"`
	RCreatedAt          time.Time `db:"r_created_at"`
	RUpdatedAt          time.Time `db:"r_updated_at"`

	LID          int64           `db:"l_id"`
	LWorkspaceID int64           `db:"l_workspace_id"`
	LName        string          `db:"l_name"`
	LCurrency    models.Currency `db:"l_currency"`
	LShowPrices  bool            `db:"l_show_prices"`
	LIsDefault   bool            `db:"l_is_default"`
	LCreatedAt   time.Time       `db:"l_created_at"`
	LUpdatedAt   time.Time       `db:"l_updated_at"`
}

func Show(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	workspaceID := access.Workspace.ID
	id, err := strconv.ParseInt(r.PathValue("review"), 10, 64)
	if err != nil {
		return web.Fail(&db.NotFoundError{Table: "import_reviews"})
	}
	// Review and its price list in one trip. Both tables are scoped to the
	// workspace (the composite FK already guarantees the pair, but the
	// scope does not rely on it); zero rows is the old route-load 404.
	rows, err := db.Table("import_reviews").
		Join("price_lists", "price_lists.id", "=", "import_reviews.price_list_id").
		WhereColumn("price_lists.workspace_id", "=", "import_reviews.workspace_id").
		WhereEq("import_reviews.workspace_id", workspaceID).
		WhereEq("price_lists.workspace_id", workspaceID).
		WhereEq("import_reviews.id", id).
		Select("import_reviews.id as r_id", "import_reviews.workspace_id as r_workspace_id",
			"import_reviews.price_list_id as r_price_list_id", "import_reviews.uploaded_by_member_id as r_uploaded_by_member_id",
			"import_reviews.filename as r_filename", "import_reviews.storage_path as r_storage_path",
			"import_reviews.created_at as r_created_at", "import_reviews.updated_at as r_updated_at",
			"price_lists.id as l_id", "price_lists.workspace_id as l_workspace_id", "price_lists.name as l_name",
			"price_lists.currency as l_currency", "price_lists.show_prices as l_show_prices",
			"price_lists.is_default as l_is_default", "price_lists.created_at as l_created_at",
			"price_lists.updated_at as l_updated_at").
		Limit(1).
		Get[reviewRow](r)
	if err != nil {
		return web.Fail(err)
	}
	if len(rows) == 0 {
		return web.Fail(&db.NotFoundError{Table: "import_reviews"})
	}
	row := rows[0]
	review := models.ImportReview{
		ID: row.RID, WorkspaceID: row.RWorkspaceID, PriceListID: row.RPriceListID,
		UploadedByMemberID: row.RUploadedByMemberID, Filename: row.RFilename,
		StoragePath: row.RStoragePath, CreatedAt: row.RCreatedAt, UpdatedAt: row.RUpdatedAt,
	}
	list := models.PriceList{
		ID: row.LID, WorkspaceID: row.LWorkspaceID, Name: row.LName, Currency: row.LCurrency,
		ShowPrices: row.LShowPrices, IsDefault: row.LIsDefault,
		CreatedAt: row.LCreatedAt, UpdatedAt: row.LUpdatedAt,
	}
	summary, err := catalogimport.Summarize(r, review)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/ImportReview", inertia.Props{
		"workspace": access.Workspace, "review": review, "list": list, "summary": summary,
	})
}

func Destroy(r *web.Request) *web.Response {
	access, err := admin.ResolveAdmin(r)
	if err != nil {
		return web.Fail(err)
	}
	review, err := admin.ScopedRoute[models.ImportReview](access, r, "review")
	if err != nil {
		return web.Fail(err)
	}
	if err := catalogimport.Discard(r, review); err != nil {
		return web.Fail(err)
	}
	return web.RedirectRoute("admin.imports.index", "workspace", access.Workspace.ID).
		With("status", "No se cambió nada.")
}
