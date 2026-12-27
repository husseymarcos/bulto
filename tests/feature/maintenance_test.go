package feature_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"app/tests"
)

// The down file is storage/framework/down under the app's storage path, as
// the framework's down command writes it. These tests pin the maintenance
// behavior Bulto gets from it today: every non-health request is refused
// while it exists, /up stays reachable, and removing it resumes serving.
// Transitions are polled, so the test holds whether the middleware reads
// the file per request (framework default) or on a short TTL.
func maintenanceDownPath(t *testing.T, client *laraveltest.Client) string {
	t.Helper()
	path := filepath.Join(config.From(client.Context()).App.StoragePath(), "framework", "down")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(path) })
	return path
}

func writeDown(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

// waitStatus polls path until it answers want, giving a cached maintenance
// check its TTL to notice the file changed. The deadline stays well above
// any TTL the middleware may use. It returns how long the change took to
// show, so a test can hold it inside the TTL bound.
func waitStatus(t *testing.T, get func(string) int, path string, want int) time.Duration {
	t.Helper()
	started := time.Now()
	deadline := started.Add(10 * time.Second)
	for {
		if got := get(path); got == want {
			return time.Since(started)
		} else if time.Now().After(deadline) {
			t.Fatalf("%s = %d, want %d after 10s of polling", path, got, want)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestMaintenanceModeRefusesRequestsUntilTheDownFileIsRemoved(t *testing.T) {
	client := tests.New(t)
	down := maintenanceDownPath(t, client)
	get := func(path string) int { return client.Get(path).Status }

	// Up: the catalog token and thumbnail don't exist, so both 404 through
	// the normal stack.
	if err := os.Remove(down); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	client.Get("/c/probe-token").AssertNotFound()
	client.Get("/storage/products/probe-400.jpg").AssertNotFound()
	client.Get("/up").AssertOK()

	// Down: every non-health request is refused, thumbnails included. The
	// file appearing mid-traffic takes effect within the gate's TTL (2s,
	// plus polling slack), not instantly and not never.
	writeDown(t, down, `{"except":[],"retry":42,"status":503}`)
	if took := waitStatus(t, get, "/c/probe-token", http.StatusServiceUnavailable); took > 3*time.Second {
		t.Fatalf("down file took %v to take effect, want within the 2s TTL plus slack", took)
	}
	res := client.Get("/c/probe-token")
	res.AssertStatus(http.StatusServiceUnavailable).AssertHeader("Retry-After", "42")
	client.Get("/storage/products/probe-400.jpg").AssertStatus(http.StatusServiceUnavailable)
	client.Get("/").AssertStatus(http.StatusServiceUnavailable)
	client.Get("/up").AssertOK()

	// The secret path sets the bypass cookie; a forged cookie doesn't pass.
	writeDown(t, down, `{"except":[],"secret":"let-me-in","status":503}`)
	waitStatus(t, func(path string) int {
		if path == "/let-me-in" {
			// The poll itself is a request the gate can answer with the
			// redirect once it has re-read the file.
			return client.WithoutRedirects().Get(path).Status
		}
		return get(path)
	}, "/let-me-in", http.StatusFound)
	visitor := client.WithoutRedirects()
	visitor.Get("/let-me-in").AssertRedirect("/").AssertCookiePresent("laravel_maintenance")
	visitor.Get("/").AssertOK()
	visitor.WithCookie("laravel_maintenance", "forged").Get("/").AssertStatus(http.StatusServiceUnavailable)

	// Except paths keep answering while everything else is refused. Poll
	// with a forged cookie: the jar may hold the valid bypass from the
	// secret phase, which would let the stale cached mode answer before
	// the re-read this phase waits for.
	writeDown(t, down, `{"except":["storage/products/*"],"status":503}`)
	blocked := func(path string) int {
		return client.WithCookie("laravel_maintenance", "forged").Get(path).Status
	}
	waitStatus(t, blocked, "/storage/products/probe-400.jpg", http.StatusNotFound)
	client.WithCookie("laravel_maintenance", "forged").Get("/c/probe-token").AssertStatus(http.StatusServiceUnavailable)
	client.Get("/up").AssertOK()

	// Removing the file brings the app back.
	if err := os.Remove(down); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, get, "/c/probe-token", http.StatusNotFound)
	client.Get("/").AssertOK()

	// A down file that doesn't parse is still down.
	writeDown(t, down, `not json`)
	waitStatus(t, get, "/c/probe-token", http.StatusServiceUnavailable)
	client.Get("/up").AssertOK()
}

// HandleCORS is left at the framework default: it opens api/* only, so
// non-API paths pay one pattern match and get no CORS headers, while a
// preflight under /api/* is answered before routing. Pin both halves so a
// future removal has to face them.
func TestCORSPreflightAnswersAPIPathsOnly(t *testing.T) {
	client := tests.New(t)

	preflight := httptest.NewRequest(http.MethodOptions, "/api/probe", nil)
	preflight.Header.Set("Origin", "https://spa.test")
	preflight.Header.Set("Access-Control-Request-Method", http.MethodGet)
	res := client.Do(preflight)
	res.AssertStatus(http.StatusNoContent).AssertHeader("Access-Control-Allow-Origin", "*")

	res = client.WithHeader("Origin", "https://spa.test").Get("/storage/products/probe-400.jpg")
	res.AssertNotFound().AssertHeaderMissing("Access-Control-Allow-Origin")
}
