package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/model"
	"go.laravel.com/storage"
	"go.laravel.com/webtest"

	"app/models"
)

func TestAdminSetsReplacesAndRemovesLogo(t *testing.T) {
	s := newLinksSetup(t)
	ctx := s.client.Context()
	link := s.createLink(t, nil)
	admin := s.client.ActingAs(s.admin.User)
	page := s.base + "/brand"
	put := url.Values{"_method": {"PUT"}}
	path := func() string {
		t.Helper()
		workspace, err := model.Find[models.Workspace](ctx, s.workspace.ID)
		if err != nil {
			t.Fatal(err)
		}
		if workspace.LogoPath == nil {
			return ""
		}
		return *workspace.LogoPath
	}
	exists := func(path string, want bool) {
		t.Helper()
		got, err := storage.Use("public").Exists(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("%s exists = %v, want %v", path, got, want)
		}
	}

	admin.Upload(page, put, webtest.FakeImage("logo", "logo.png", 800, 200)).AssertRedirect(page)
	first := path()
	exists(first, true)
	s.client.NewBrowser().Get("/c/"+link.Token).AssertOK().
		AssertProp("logo.url", "http://example.com/storage/"+first).
		AssertProp("logo.width", int64(512)).
		AssertProp("logo.height", int64(128)).
		AssertMeta("og:image", "http://example.com/storage/"+first)

	admin.Upload(page, put, webtest.FakeImage("logo", "otro.png", 100, 100)).AssertRedirect(page)
	second := path()
	exists(first, false)
	exists(second, true)

	admin.From(page).Upload(page, put, webtest.File{Field: "logo", Name: "logo.png", Content: []byte("no es imagen")})
	if got := path(); got != second {
		t.Fatalf("a bad upload changed the logo to %q", got)
	}
	s.repClient().Upload(page, put, webtest.FakeImage("logo", "rep.png", 10, 10)).AssertForbidden()

	s.client.ActingAs(s.admin.User).Delete(page).AssertRedirect(page)
	exists(second, false)
	s.client.NewBrowser().Get("/c/"+link.Token).AssertOK().AssertProp("logo", nil)
}
