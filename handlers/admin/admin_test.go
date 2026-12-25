package admin_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"testing"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/database/factories"
	"app/handlers/admin"
	"app/models"
	"app/tests"
)

func TestResolveRoundTripsAllNonRelationFields(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	referrer := client.Create(factories.Workspace)
	now := time.Now().UTC().Truncate(time.Second)
	wa := "5491155550142"
	logoPath := "logos/ws.png"
	logoW := int64(320)
	logoH := int64(120)
	brandColor := "#112233"
	signupSource := "catalog"
	signupPlacement := "footer"
	memberWA := "5491166660199"

	ws := client.Create(factories.Workspace, func(w *models.Workspace) {
		w.Name = "Bazar Completo"
		w.Slug = "bazar-completo"
		w.DefaultCurrency = models.USD
		w.WhatsappDefault = &wa
		w.LogoPath = &logoPath
		w.LogoWidth = &logoW
		w.LogoHeight = &logoH
		w.BrandColor = &brandColor
		w.OnboardedAt = &now
		w.ReferredByWorkspaceID = &referrer.ID
		w.SignupSource = &signupSource
		w.SignupPlacement = &signupPlacement
	})
	if _, err := db.Table("workspaces").WhereEq("id", ws.ID).Update(ctx, db.Values{"catalog_version": 7}); err != nil {
		t.Fatal(err)
	}

	member := client.Create(factories.WorkspaceMember.Recycle(ws).State(factories.Admin), func(m *models.WorkspaceMember) {
		m.WhatsappNumber = &memberWA
		m.Active = true
	})

	wantWS, err := model.Find[models.Workspace](ctx, ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantMember, err := model.Find[models.WorkspaceMember](ctx, member.ID)
	if err != nil {
		t.Fatal(err)
	}

	assertAllNonRelationFieldsNonZero(t, "Workspace", wantWS)
	assertAllNonRelationFieldsNonZero(t, "WorkspaceMember", wantMember)

	httpReq := httptest.NewRequest(http.MethodGet, "/admin/"+strconv.FormatInt(ws.ID, 10), nil)
	httpReq.SetPathValue("workspace", strconv.FormatInt(ws.ID, 10))
	req := web.NewRequest(httpReq).WithContext(auth.WithUser(ctx, member.User))

	access, err := admin.Resolve(req)
	if err != nil {
		t.Fatalf("admin.Resolve failed: %v", err)
	}

	assertNonRelationFieldsEqual(t, "Workspace", access.Workspace, wantWS)
	assertNonRelationFieldsEqual(t, "WorkspaceMember", access.Member, wantMember)
}

func TestResolveAuthAndInvalidParamErrors(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	ws := client.Create(factories.Workspace)
	member := client.Create(factories.WorkspaceMember.Recycle(ws).State(factories.Admin))

	t.Run("unauthenticated returns auth.Deny 403", func(t *testing.T) {
		httpReq := httptest.NewRequest(http.MethodGet, "/admin/"+strconv.FormatInt(ws.ID, 10), nil)
		httpReq.SetPathValue("workspace", strconv.FormatInt(ws.ID, 10))
		_, err := admin.Resolve(web.NewRequest(httpReq).WithContext(auth.WithUser[models.User](ctx, nil)))
		var denied *auth.Denial
		if !errors.As(err, &denied) || denied.Status != http.StatusForbidden {
			t.Fatalf("err = %v, want 403 *auth.Denial", err)
		}
	})

	t.Run("invalid workspace param returns auth.DenyAsNotFound 404", func(t *testing.T) {
		httpReq := httptest.NewRequest(http.MethodGet, "/admin/not-an-id", nil)
		httpReq.SetPathValue("workspace", "not-an-id")
		_, err := admin.Resolve(web.NewRequest(httpReq).WithContext(auth.WithUser(ctx, member.User)))
		var denied *auth.Denial
		if !errors.As(err, &denied) || denied.Status != http.StatusNotFound {
			t.Fatalf("err = %v, want 404 *auth.Denial", err)
		}
	})
}

func assertAllNonRelationFieldsNonZero(t *testing.T, label string, v any) {
	t.Helper()
	rv := reflect.ValueOf(v)
	rt := rv.Type()
	for i := range rt.NumField() {
		sf := rt.Field(i)
		if !sf.IsExported() || sf.Tag.Get("model") != "" {
			continue
		}
		if rv.Field(i).IsZero() {
			t.Fatalf("%s.%s is zero in test fixture; populate it so the drift guard verifies its JOIN column", label, sf.Name)
		}
	}
}

func assertNonRelationFieldsEqual(t *testing.T, label string, got, want any) {
	t.Helper()
	gv := reflect.ValueOf(got)
	wv := reflect.ValueOf(want)
	rt := gv.Type()
	for i := range rt.NumField() {
		sf := rt.Field(i)
		if !sf.IsExported() || sf.Tag.Get("model") != "" {
			continue
		}
		gf := gv.Field(i).Interface()
		wf := wv.Field(i).Interface()
		if gt, ok := gf.(time.Time); ok {
			wt := wf.(time.Time)
			if !gt.Equal(wt) {
				t.Errorf("%s.%s = %v, want %v", label, sf.Name, gt, wt)
			}
			continue
		}
		if gtp, ok := gf.(*time.Time); ok {
			wtp := wf.(*time.Time)
			if (gtp == nil) != (wtp == nil) || (gtp != nil && !gtp.Equal(*wtp)) {
				t.Errorf("%s.%s = %v, want %v", label, sf.Name, gtp, wtp)
			}
			continue
		}
		if !reflect.DeepEqual(gf, wf) {
			t.Errorf("%s.%s = %#v, want %#v", label, sf.Name, gf, wf)
		}
	}
}
