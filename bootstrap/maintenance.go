package bootstrap

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/middleware"
	"go.laravel.com/web"
)

// maintenanceTTL bounds how long one read of storage/framework/down stands
// in for the framework's per-request read. The framework re-reads the file
// on every request so `down`/`up` from another process apply at once;
// caching trades that for one failed open per TTL instead of one per
// request, thumbnails and static assets included. Two seconds keeps a
// manual `app down` effectively immediate (deploys never write the file)
// while a request storm stops paying a syscall each.
const maintenanceTTL = 2 * time.Second

const (
	maintenanceCookieName     = "laravel_maintenance"
	maintenanceBypassLifetime = 12 * time.Hour
)

// installMaintenanceGate swaps the framework's per-request
// PreventRequestsDuringMaintenance for maintenanceGate in place, keeping
// its position in the global stack. If a future framework moves or drops
// the default, the gate is prepended instead so maintenance still applies.
func installMaintenanceGate(m *laravel.Middleware) {
	gate := &maintenanceGate{}
	replaced := replaceMaintenanceIn(&m.Global, gate)
	replaced = replaceMaintenanceIn(&m.Web, gate) || replaced
	replaced = replaceMaintenanceIn(&m.API, gate) || replaced
	if !replaced {
		m.Global.Prepend(gate)
	}
}

func replaceMaintenanceIn(stack *web.Stack, gate *maintenanceGate) bool {
	replaced := false
	for i, mw := range *stack {
		switch mw.(type) {
		case middleware.PreventRequestsDuringMaintenance, *middleware.PreventRequestsDuringMaintenance:
			(*stack)[i] = gate
			replaced = true
		}
	}
	return replaced
}

// maintenanceGate is PreventRequestsDuringMaintenance with a TTL-cached
// read of the down file. The responses mirror the framework's exactly:
// secret path, bypass cookie, excepted paths, redirect, retry/refresh
// headers, prerendered template, and a corrupt down file still means down.
// The health check never reaches global middleware (the kernel answers
// /up first), so it stays reachable during maintenance as before.
type maintenanceGate struct {
	except []string
	ttl    time.Duration
	now    func() time.Time
	read   func(path string) (*downMode, error)

	mu      sync.Mutex
	path    string
	loaded  bool
	mode    *downMode
	readErr error
	expires time.Time
}

func (g *maintenanceGate) Handle(r *web.Request, next web.Next) *web.Response {
	mode, err := g.current(downFilePath(config.From(r).App.BasePath))
	if mode == nil {
		return next(r)
	}
	if err != nil {
		r.Report(err)
	}

	path := strings.Trim(r.URL.Path, "/")
	now := date.Now(r)
	if mode.Secret != "" && path == strings.Trim(mode.Secret, "/") {
		return web.Redirect("/").WithCookie(maintenanceBypassCookie(mode.Secret, now.Add(maintenanceBypassLifetime)))
	}
	if mode.Secret != "" {
		if c, err := r.Cookie(maintenanceCookieName); err == nil && validMaintenanceBypass(c.Value, mode.Secret, now) {
			return next(r)
		}
	}
	if r.Is(g.except...) || r.Is(mode.Except...) {
		return next(r)
	}

	if mode.Redirect != "" && path != strings.Trim(mode.Redirect, "/") {
		return web.Redirect("/" + strings.TrimLeft(mode.Redirect, "/"))
	}

	status := cmp.Or(mode.Status, http.StatusServiceUnavailable)
	header := http.Header{}
	if mode.Retry > 0 {
		header.Set("Retry-After", strconv.Itoa(mode.Retry))
	}
	if mode.Refresh > 0 {
		header.Set("Refresh", strconv.Itoa(mode.Refresh))
	}

	if mode.Template != "" {
		res := web.HTML(mode.Template).WithStatus(status)
		for key, values := range header {
			res.Header[key] = values
		}
		return res
	}

	return web.Fail(&web.Error{Status: status, Header: header})
}

// current returns the cached down-file read for path, re-reading it once
// the TTL lapses. A path change (another app in the same process) re-reads
// at once.
func (g *maintenanceGate) current(path string) (*downMode, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	now := g.nowTime()
	if g.loaded && g.path == path && now.Before(g.expires) {
		return g.mode, g.readErr
	}
	mode, err := g.readFile(path)
	g.path, g.loaded, g.mode, g.readErr = path, true, mode, err
	g.expires = now.Add(g.ttlOrDefault())
	return mode, err
}

func (g *maintenanceGate) nowTime() time.Time {
	if g.now != nil {
		return g.now()
	}
	return time.Now()
}

func (g *maintenanceGate) ttlOrDefault() time.Duration {
	if g.ttl > 0 {
		return g.ttl
	}
	return maintenanceTTL
}

func (g *maintenanceGate) readFile(path string) (*downMode, error) {
	if g.read != nil {
		return g.read(path)
	}
	return readDownFile(path)
}

func downFilePath(base string) string {
	return filepath.Join(config.App{BasePath: base}.StoragePath(), "framework", "down")
}

// downMode mirrors the framework's maintenance Mode and its on-disk JSON,
// Laravel Classic's format included (null fields unmarshal to zero values).
type downMode struct {
	Except   []string `json:"except"`
	Redirect string   `json:"redirect"`
	Retry    int      `json:"retry"`
	Refresh  int      `json:"refresh"`
	Secret   string   `json:"secret"`
	Status   int      `json:"status"`
	Template string   `json:"template"`
}

// readDownFile returns the mode in the down file at path, or nil when there
// is no file. A file that doesn't parse is still down, with the defaults.
func readDownFile(path string) (*downMode, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return &downMode{}, err
	}

	mode := &downMode{}
	if err := json.Unmarshal(data, mode); err != nil {
		return &downMode{}, err
	}
	return mode, nil
}

type maintenanceBypass struct {
	ExpiresAt int64  `json:"expires_at"`
	MAC       string `json:"mac"`
}

func maintenanceBypassCookie(secret string, expires time.Time) *http.Cookie {
	payload, _ := json.Marshal(maintenanceBypass{expires.Unix(), maintenanceMAC(secret, expires.Unix())})
	return &http.Cookie{
		Name:     maintenanceCookieName,
		Value:    base64.StdEncoding.EncodeToString(payload),
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
}

func validMaintenanceBypass(value, secret string, now time.Time) bool {
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return false
	}
	var payload maintenanceBypass
	if json.Unmarshal(decoded, &payload) != nil {
		return false
	}
	signed := hmac.Equal([]byte(maintenanceMAC(secret, payload.ExpiresAt)), []byte(payload.MAC))
	return signed && payload.ExpiresAt >= now.Unix()
}

func maintenanceMAC(secret string, expires int64) string {
	hash := hmac.New(sha256.New, []byte(secret))
	hash.Write([]byte(strconv.FormatInt(expires, 10)))
	return hex.EncodeToString(hash.Sum(nil))
}
