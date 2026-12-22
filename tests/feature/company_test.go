package feature_test

import (
	"testing"

	"go.laravel.com/db"
)

func TestAdminEditsCompanyAfterSetup(t *testing.T) {
	client, workspace, base := adminCatalog(t)
	page := base + "/company"

	client.PutJSON(page, map[string]any{
		"name": "Bazar Andino", "whatsapp": "011 5555-0142", "default_currency": "USD",
	}).AssertRedirect(page)
	client.AssertDatabaseHas("workspaces", db.Values{
		"id": workspace.ID, "name": "Bazar Andino", "slug": workspace.Slug,
		"whatsapp_default": "5491155550142", "default_currency": "USD",
	})
	client.Get(page).AssertInertia("Admin/Company").
		AssertProp("workspace.name", "Bazar Andino").
		AssertProp("whatsapp_local", "11 5555 0142")

	client.PutJSON(page, map[string]any{
		"name": "", "whatsapp": "123", "default_currency": "EUR",
	}).AssertUnprocessable().AssertInvalid("name").AssertInvalid("default_currency")
	client.PutJSON(page, map[string]any{
		"name": "Otro", "whatsapp": "123", "default_currency": "ARS",
	}).AssertUnprocessable().AssertInvalid("whatsapp")
	client.AssertDatabaseHas("workspaces", db.Values{"id": workspace.ID, "name": "Bazar Andino"})

	client.PutJSON(page, map[string]any{
		"name": "Bazar Andino", "whatsapp": "", "default_currency": "ARS",
	}).AssertRedirect(page)
	client.AssertDatabaseHas("workspaces", db.Values{"id": workspace.ID, "whatsapp_default": nil})
}
