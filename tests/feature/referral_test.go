package feature_test

import (
	"fmt"
	"strings"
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
			"password": "secreto-largo",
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

func TestSignUpsRememberTheAppThatSentThem(t *testing.T) {
	client := tests.New(t)

	origin := func(landing, company, email string) (source, placement string) {
		t.Helper()
		browser := client.NewBrowser()
		for _, path := range strings.Fields(landing) {
			browser.Get(path).AssertOK()
		}
		browser.PostJSON("/register", map[string]any{
			"name": "Ana", "company": company, "email": email,
			"password": "secreto-largo",
		}).AssertRedirect("/bienvenida/empresa")
		workspace, err := model.Query[models.Workspace]().WhereEq("name", company).Sole(client.Context())
		if err != nil {
			t.Fatal(err)
		}
		if workspace.SignupSource != nil {
			source = *workspace.SignupSource
		}
		if workspace.SignupPlacement != nil {
			placement = *workspace.SignupPlacement
		}
		return source, placement
	}

	for i, test := range []struct{ landing, source, placement string }{
		{"/?from=liquida&at=cierre /register", "liquida", "cierre"},
		{"/?from=liquida&at=cierre /?from=instagram", "instagram", ""},
		{"/?from=<b>x</b>&at=cierre", "", ""},
		{"/", "", ""},
	} {
		source, placement := origin(test.landing, fmt.Sprintf("Empresa %d", i), fmt.Sprintf("origen%d@example.com", i))
		if source != test.source || placement != test.placement {
			t.Errorf("%s: origin %q/%q, want %q/%q", test.landing, source, placement, test.source, test.placement)
		}
	}
}
