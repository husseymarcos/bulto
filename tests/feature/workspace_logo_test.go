package feature_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestAdminManagesCompanyLogoAndBuyersSeeIt(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	ctx := client.Context()

	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))
	list := client.Create(factories.PriceList.Recycle(workspace))
	link := models.CatalogLink{
		WorkspaceID: workspace.ID, CreatedByMemberID: adminMember.ID, PriceListID: list.ID,
		Token: "logo-catalog-link", Title: "Catálogo Mayorista", Scope: models.ScopeFull, Active: true,
	}
	if err := model.Create(ctx, &link); err != nil {
		t.Fatal(err)
	}

	adminClient := client.ActingAs(adminMember.User)
	settingsURL := fmt.Sprintf("/admin/%d/settings", workspace.ID)
	logoURL := settingsURL + "/logo"

	// Initially no logo is set.
	adminClient.Get(settingsURL).AssertOK().
		AssertInertia("Admin/Settings").
		AssertProp("workspace.id", workspace.ID).
		AssertProp("logo_url", nil)

	guest := client.NewBrowser()
	guest.Get("/c/"+link.Token).AssertOK().
		AssertInertia("Catalog/Show").
		AssertProp("workspace.logo_url", nil).
		AssertMeta("og:image", "http://example.com/og-default.png")

	// Admin uploads a logo.
	adminClient.Upload(logoURL, url.Values{},
		webtest.FakeImage("logo", "empresa.png", 400, 400)).
		AssertRedirect(settingsURL)

	updated, err := model.Find[models.Workspace](ctx, workspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.LogoPath == nil || *updated.LogoPath == "" {
		t.Fatal("expected logo_path to be set after upload")
	}
	firstPath := *updated.LogoPath
	if !strings.HasPrefix(firstPath, fmt.Sprintf("logos/%d/", workspace.ID)) {
		t.Fatalf("logo_path = %q, want prefix logos/%d/", firstPath, workspace.ID)
	}
	exists, err := storage.Use("public").Exists(ctx, firstPath)
	if err != nil || !exists {
		t.Fatalf("expected uploaded logo %q to exist on public disk (exists=%v, err=%v)", firstPath, exists, err)
	}

	firstPublicURL := "http://example.com/storage/" + firstPath
	adminClient.Get(settingsURL).AssertOK().
		AssertInertia("Admin/Settings").
		AssertProp("logo_url", firstPublicURL)

	guest.Get("/c/"+link.Token).AssertOK().
		AssertInertia("Catalog/Show").
		AssertProp("workspace.logo_url", firstPublicURL).
		AssertMeta("og:image", firstPublicURL)

	// Admin replaces the logo; old file is deleted and new file is served.
	adminClient.Upload(logoURL, url.Values{},
		webtest.FakeImage("logo", "empresa-v2.png", 512, 512)).
		AssertRedirect(settingsURL)

	replaced, err := model.Find[models.Workspace](ctx, workspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	if replaced.LogoPath == nil || *replaced.LogoPath == "" || *replaced.LogoPath == firstPath {
		t.Fatalf("expected a new logo_path after replacement, got %v", replaced.LogoPath)
	}
	secondPath := *replaced.LogoPath
	if exists, err := storage.Use("public").Exists(ctx, firstPath); err != nil || exists {
		t.Fatalf("expected previous logo %q to be deleted (exists=%v, err=%v)", firstPath, exists, err)
	}
	if exists, err := storage.Use("public").Exists(ctx, secondPath); err != nil || !exists {
		t.Fatalf("expected replacement logo %q to exist (exists=%v, err=%v)", secondPath, exists, err)
	}

	// Admin removes the logo; DB column is cleared and file is deleted.
	adminClient.Delete(logoURL).AssertRedirect(settingsURL)

	cleared, err := model.Find[models.Workspace](ctx, workspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cleared.LogoPath != nil {
		t.Fatalf("expected logo_path to be nil after delete, got %q", *cleared.LogoPath)
	}
	if exists, err := storage.Use("public").Exists(ctx, secondPath); err != nil || exists {
		t.Fatalf("expected deleted logo %q to be removed from disk (exists=%v, err=%v)", secondPath, exists, err)
	}
	guest.Get("/c/"+link.Token).AssertOK().
		AssertInertia("Catalog/Show").
		AssertProp("workspace.logo_url", nil).
		AssertMeta("og:image", "http://example.com/og-default.png")

	// Deleting again when no logo is set is a safe no-op.
	adminClient.Delete(logoURL).AssertRedirect(settingsURL)
}

func TestCompanyLogoValidationRejectsMissingOrInvalidFiles(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	workspace := client.Create(factories.Workspace)
	adminMember := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin))

	adminClient := client.ActingAs(adminMember.User)
	logoURL := fmt.Sprintf("/admin/%d/settings/logo", workspace.ID)

	// Missing file.
	adminClient.Upload(logoURL, url.Values{}).
		AssertInvalid("logo")

	// Non-image file.
	adminClient.Upload(logoURL, url.Values{},
		webtest.File{Field: "logo", Name: "not-an-image.txt", Content: []byte("plain text, not an image")}).
		AssertInvalid("logo")
}

func TestOnlyWorkspaceAdminCanManageCompanyLogo(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("public"))
	ctx := client.Context()

	existing := "logos/existing/keep.png"
	workspace := client.Create(factories.Workspace, func(ws *models.Workspace) {
		ws.LogoPath = &existing
	})
	if err := storage.Use("public").Put(ctx, existing, []byte("keep-me")); err != nil {
		t.Fatal(err)
	}
	repMember := client.Create(factories.WorkspaceMember.Recycle(workspace))
	inactiveAdmin := client.Create(factories.WorkspaceMember.Recycle(workspace).State(factories.Admin), func(m *models.WorkspaceMember) {
		m.Active = false
	})

	otherWorkspace := client.Create(factories.Workspace)
	otherAdmin := client.Create(factories.WorkspaceMember.Recycle(otherWorkspace).State(factories.Admin))

	settingsURL := fmt.Sprintf("/admin/%d/settings", workspace.ID)
	logoURL := settingsURL + "/logo"

	// Rep (vendedor) in the same workspace is forbidden everywhere.
	repClient := client.ActingAs(repMember.User)
	repClient.Get(settingsURL).AssertForbidden()
	repClient.Upload(logoURL, url.Values{},
		webtest.FakeImage("logo", "rep.png", 200, 200)).AssertForbidden()
	repClient.Delete(logoURL).AssertForbidden()

	// Admin of another workspace gets 404 (no tenant probing).
	otherClient := client.ActingAs(otherAdmin.User)
	otherClient.Get(settingsURL).AssertNotFound()
	otherClient.Upload(logoURL, url.Values{},
		webtest.FakeImage("logo", "other.png", 200, 200)).AssertNotFound()
	otherClient.Delete(logoURL).AssertNotFound()

	// Inactive admin gets 404.
	inactiveClient := client.ActingAs(inactiveAdmin.User)
	inactiveClient.Get(settingsURL).AssertNotFound()
	inactiveClient.Upload(logoURL, url.Values{},
		webtest.FakeImage("logo", "inactive.png", 200, 200)).AssertNotFound()
	inactiveClient.Delete(logoURL).AssertNotFound()

	// Unauthenticated user is redirected to login.
	guest := client.NewBrowser()
	guest.Get(settingsURL).AssertRedirect("/login")
	guest.Delete(logoURL).AssertRedirect("/login")

	// Existing logo was never touched.
	stillThere, err := model.Find[models.Workspace](ctx, workspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stillThere.LogoPath == nil || *stillThere.LogoPath != existing {
		t.Fatalf("expected logo_path to remain %q, got %v", existing, stillThere.LogoPath)
	}
	if exists, err := storage.Use("public").Exists(ctx, existing); err != nil || !exists {
		t.Fatalf("expected existing logo file to remain untouched")
	}
}
