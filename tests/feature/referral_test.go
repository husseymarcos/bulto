package feature_test

import (
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestSignUpsAreCreditedToTheCatalogThatBroughtThem(t *testing.T) {
	client := tests.New(t)
	referrer := client.Create(factories.Workspace)

	signUp := func(browser *laraveltest.Client, company, email string) models.Workspace {
		t.Helper()
		browser.PostJSON("/register", map[string]any{
			"name": "Ana", "company": company, "email": email,
			"password": "secreto-largo", "password_confirmation": "secreto-largo",
		}).AssertRedirect("/bienvenida/empresa")
		workspace, err := model.Query[models.Workspace]().WhereEq("name", company).Sole(client.Context())
		if err != nil {
			t.Fatal(err)
		}
		return workspace
	}

	credited := client.NewBrowser()
	credited.Get("/?ref=" + referrer.Slug).AssertOK()
	credited.Get("/register").AssertOK()
	if got := signUp(credited, "Con firma", "a@example.com").ReferredByWorkspaceID; got == nil || *got != referrer.ID {
		t.Errorf("referred by %v, want %d", got, referrer.ID)
	}

	unknown := client.NewBrowser()
	unknown.Get("/?ref=no-existe").AssertOK()
	if got := signUp(unknown, "Ref rota", "b@example.com").ReferredByWorkspaceID; got != nil {
		t.Errorf("unknown ref credited workspace %d", *got)
	}
	if got := signUp(client.NewBrowser(), "Directa", "c@example.com").ReferredByWorkspaceID; got != nil {
		t.Errorf("direct sign-up credited workspace %d", *got)
	}
}
