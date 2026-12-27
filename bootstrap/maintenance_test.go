package bootstrap

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/middleware"
	"go.laravel.com/web"
)

func TestMaintenanceGateReadsOncePerTTL(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	reads := 0
	gate := &maintenanceGate{
		ttl: 2 * time.Second,
		now: func() time.Time { return now },
		read: func(string) (*downMode, error) {
			reads++
			return nil, nil
		},
	}

	for range 100 {
		if mode, err := gate.current("/app/storage/framework/down"); mode != nil || err != nil {
			t.Fatalf("current = (%v, %v), want up", mode, err)
		}
	}
	if reads != 1 {
		t.Fatalf("100 requests within the TTL read the file %d times, want 1", reads)
	}

	now = now.Add(2*time.Second + time.Millisecond)
	if _, err := gate.current("/app/storage/framework/down"); err != nil {
		t.Fatal(err)
	}
	if reads != 2 {
		t.Fatalf("first request after the TTL read %d times total, want 2", reads)
	}

	// Another app's down file in the same process is never served stale.
	if _, err := gate.current("/other/storage/framework/down"); err != nil {
		t.Fatal(err)
	}
	if reads != 3 {
		t.Fatalf("a new path read %d times total, want 3", reads)
	}
}

func TestReadDownFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "down")

	if mode, err := readDownFile(path); mode != nil || err != nil {
		t.Fatalf("missing file = (%v, %v), want (nil, nil)", mode, err)
	}

	// Laravel Classic's format, nulls and all.
	classic := `{"except":["users/*"],"redirect":null,"retry":null,"refresh":null,"secret":null,"status":503,"template":null}`
	if err := os.WriteFile(path, []byte(classic), 0o644); err != nil {
		t.Fatal(err)
	}
	mode, err := readDownFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode == nil || mode.Status != 503 || len(mode.Except) != 1 || mode.Except[0] != "users/*" {
		t.Fatalf("classic file = %+v, want status 503 excepting users/*", mode)
	}

	if err := os.WriteFile(path, []byte(`{"retry":42,"secret":"let-me-in"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	mode, err = readDownFile(path)
	if err != nil || mode == nil || mode.Retry != 42 || mode.Secret != "let-me-in" {
		t.Fatalf("down file = (%+v, %v), want retry 42 with secret", mode, err)
	}

	// A file that doesn't parse is still down, with the defaults.
	if err := os.WriteFile(path, []byte(`not json`), 0o644); err != nil {
		t.Fatal(err)
	}
	mode, err = readDownFile(path)
	if mode == nil || err == nil {
		t.Fatalf("corrupt file = (%v, %v), want a down mode and the parse error", mode, err)
	}
}

func TestMaintenanceBypassCookieRoundTrip(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cookie := maintenanceBypassCookie("let-me-in", now.Add(maintenanceBypassLifetime))

	if !validMaintenanceBypass(cookie.Value, "let-me-in", now) {
		t.Fatal("a fresh bypass cookie doesn't validate")
	}
	if validMaintenanceBypass(cookie.Value, "another-secret", now) {
		t.Fatal("a bypass cookie validates under the wrong secret")
	}
	if validMaintenanceBypass(cookie.Value, "let-me-in", now.Add(maintenanceBypassLifetime+time.Second)) {
		t.Fatal("an expired bypass cookie still validates")
	}
	if validMaintenanceBypass("forged", "let-me-in", now) {
		t.Fatal("garbage validates as a bypass cookie")
	}
}

func TestInstallMaintenanceGateReplacesTheFrameworkDefaultInPlace(t *testing.T) {
	m := &laravel.Middleware{Global: web.Stack{
		middleware.SecurityHeaders{},
		middleware.HandleCORS{},
		middleware.PreventRequestsDuringMaintenance{},
		middleware.SpoofMethods{},
	}}
	installMaintenanceGate(m)

	if len(m.Global) != 4 {
		t.Fatalf("global stack has %d entries, want 4", len(m.Global))
	}
	if _, ok := m.Global[2].(*maintenanceGate); !ok {
		t.Fatalf("global stack[2] = %T, want the maintenance gate in the framework default's place", m.Global[2])
	}
	for _, mw := range m.Global {
		if _, ok := mw.(middleware.PreventRequestsDuringMaintenance); ok {
			t.Fatal("the per-request framework middleware is still in the stack")
		}
	}
}

func TestInstallMaintenanceGateWithoutAFrameworkDefaultPrepends(t *testing.T) {
	m := &laravel.Middleware{Global: web.Stack{middleware.SecurityHeaders{}}}
	installMaintenanceGate(m)

	if len(m.Global) != 2 {
		t.Fatalf("global stack has %d entries, want 2", len(m.Global))
	}
	if _, ok := m.Global[0].(*maintenanceGate); !ok {
		t.Fatalf("global stack[0] = %T, want the maintenance gate first", m.Global[0])
	}
}
