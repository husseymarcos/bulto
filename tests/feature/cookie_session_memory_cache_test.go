package feature_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/cookie"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func newCookieMemoryClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	return tests.New(t, laraveltest.Env(map[string]string{
		"SESSION_DRIVER": "cookie",
		"CACHE_STORE":    "memory",
	}))
}

func TestCookieSessionAndMemoryCacheFlows(t *testing.T) {
	client := newCookieMemoryClient(t)

	// 1. EncryptCookies is active and encrypts the session cookie payload.
	browser := client.NewBrowser()
	res := browser.Get("/login").AssertOK()

	var sessionCookieValue string
	for _, rawCookie := range res.Header.Values("Set-Cookie") {
		name, rest, ok := strings.Cut(rawCookie, "=")
		if !ok || !strings.HasSuffix(name, "_session") {
			continue
		}
		sessionCookieValue, _, _ = strings.Cut(rest, ";")
		break
	}
	if sessionCookieValue == "" {
		t.Fatal("expected a non-empty encrypted session cookie on GET /login")
	}
	var raw map[string]any
	if json.Unmarshal([]byte(sessionCookieValue), &raw) == nil {
		t.Fatalf("session cookie value must be encrypted, got plaintext JSON: %s", sessionCookieValue)
	}

	// 2. Auth flow (login, authenticated GET /admin, logout) persists via encrypted cookie session.
	user := client.Create(factories.User, func(u *models.User) { u.Email = "cookie@example.com" })
	ws := client.Create(factories.Workspace)
	rep := client.Create(factories.WorkspaceMember.Recycle(ws).State(factories.Admin), func(m *models.WorkspaceMember) {
		m.UserID = user.ID
	})

	browser.PostJSON("/login", map[string]any{
		"email":    "cookie@example.com",
		"password": "password",
	}).AssertRedirect("/admin")
	browser.Get("/admin").AssertOK().
		AssertProp("auth.user.email", "cookie@example.com")

	browser.PostJSON("/logout", nil).AssertRedirect("/login")
	browser.Get("/admin").AssertRedirect("/login")

	// 3. CSRF enforcement: cross-site POST without token fails with 419;
	// with valid X-XSRF-TOKEN (raw encrypted XSRF-TOKEN cookie value) it succeeds.
	csrfClient := client.NewBrowser()
	loginPage := csrfClient.Get("/login").AssertOK()
	var rawXSRF string
	for _, rawCookie := range loginPage.Header.Values("Set-Cookie") {
		name, rest, ok := strings.Cut(rawCookie, "=")
		if !ok || name != "XSRF-TOKEN" {
			continue
		}
		rawXSRF, _, _ = strings.Cut(rest, ";")
		break
	}
	if rawXSRF == "" {
		t.Fatal("expected XSRF-TOKEN cookie on GET /login")
	}
	csrfClient.WithHeader("Sec-Fetch-Site", "cross-site").
		WithHeader("X-CSRF-TOKEN", "").
		WithHeader("X-XSRF-TOKEN", "").
		PostJSON("/login", map[string]any{"email": "cookie@example.com", "password": "password"}).
		AssertStatus(419)

	csrfClient.WithHeader("Sec-Fetch-Site", "cross-site").
		WithHeader("X-XSRF-TOKEN", cookie.Unescape(rawXSRF)).
		PostJSON("/login", map[string]any{"email": "cookie@example.com", "password": "password"}).
		AssertRedirect("/admin")

	// 4. PIN unlock, flash receipt on quote submission, and beacon events.
	list := client.Create(factories.PriceList.Recycle(ws))
	product := client.Create(factories.Product.Recycle(ws))
	tier := client.Create(factories.PackagingTier.Recycle(ws).
		For("product", product).State(factories.Units("Caja x12", 12, 1)))
	if err := model.Create(client.Context(), &models.PriceListItem{
		WorkspaceID: ws.ID, PriceListID: list.ID, PackagingTierID: tier.ID, UnitPriceCents: 1500,
	}); err != nil {
		t.Fatal(err)
	}
	pinHash, err := hash.Make(client.Context(), "4321")
	if err != nil {
		t.Fatal(err)
	}
	link := models.CatalogLink{
		WorkspaceID:       ws.ID,
		CreatedByMemberID: rep.ID,
		PriceListID:       list.ID,
		Token:             "cookie-pin-link",
		Title:             "Catálogo Cookie",
		Scope:             models.ScopeFull,
		PinHash:           &pinHash,
		Active:            true,
	}
	if err := model.Create(client.Context(), &link); err != nil {
		t.Fatal(err)
	}

	buyer := client.NewBrowser()
	buyer.Get("/c/"+link.Token).AssertOK().AssertInertia("Catalog/Show").AssertProp("locked", true)

	// Wrong PIN fails validation.
	buyer.PostJSON("/c/"+link.Token+"/unlock", map[string]any{"pin": "0000"}).AssertUnprocessable()
	buyer.Get("/c/"+link.Token).AssertOK().AssertInertia("Catalog/Show").AssertProp("locked", true)

	// Right PIN unlocks and persists across requests via cookie session + unlock cookie.
	buyer.PostJSON("/c/"+link.Token+"/unlock", map[string]any{"pin": "4321"}).
		AssertRedirect("/c/" + link.Token)
	buyer.Get("/c/"+link.Token).AssertOK().AssertInertia("Catalog/Show").AssertProp("locked", false)

	// Beacon works with the encrypted unlock + buyer cookies.
	buyer.PostJSON("/c/"+link.Token+"/events", beacon("link_open", nil)).AssertNoContent()
	rows, err := model.Query[models.CatalogEvent]().
		WhereEq("catalog_link_id", link.ID).
		WhereEq("event_type", models.EventLinkOpen).
		Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("link_open rows = %d, want 1", len(rows))
	}

	// Flash receipt on quote submission survives the redirect in the cookie session.
	submitted := buyer.PostJSON("/c/"+link.Token+"/quotes", map[string]any{
		"buyer_name":  "Kiosco Central",
		"buyer_phone": "+54 11 5555-1234",
		"items":       []map[string]any{{"tier_id": tier.ID, "packs": 2}},
	}).AssertRedirect("/c/" + link.Token)
	quote, err := model.Query[models.QuoteRequest]().WhereEq("workspace_id", ws.ID).Sole(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	submitted.AssertFlash("quote.id", quote.ID)
	// A subsequent GET sees the flash aged out.
	afterFlash := buyer.Get("/c/" + link.Token).AssertOK().AssertInertia("Catalog/Show")
	if strings.Contains(afterFlash.Body, "Kiosco Central") {
		t.Fatal("expected flashed quote receipt to age out after the redirect")
	}

	// 5. In-memory throttling enforces per-IP rate limits (10/min on /c/{token}/unlock).
	// Use a fresh client so earlier requests from webtest's default RemoteAddr don't share the bucket.
	throttleClient := newCookieMemoryClient(t)
	tws := throttleClient.Create(factories.Workspace)
	trep := throttleClient.Create(factories.WorkspaceMember.Recycle(tws).State(factories.Admin))
	tlist := throttleClient.Create(factories.PriceList.Recycle(tws))
	tlink := models.CatalogLink{
		WorkspaceID:       tws.ID,
		CreatedByMemberID: trep.ID,
		PriceListID:       tlist.ID,
		Token:             "throttle-pin-link",
		Title:             "Catálogo Throttle",
		Scope:             models.ScopeFull,
		PinHash:           &pinHash,
		Active:            true,
	}
	if err := model.Create(throttleClient.Context(), &tlink); err != nil {
		t.Fatal(err)
	}
	throttled := throttleClient.NewBrowser()
	throttled.Get("/c/" + tlink.Token).AssertOK()
	for range 10 {
		throttled.PostJSON("/c/"+tlink.Token+"/unlock", map[string]any{"pin": "9999"}).
			AssertUnprocessable()
	}
	throttled.PostJSON("/c/"+tlink.Token+"/unlock", map[string]any{"pin": "9999"}).
		AssertStatus(http.StatusTooManyRequests)
}
