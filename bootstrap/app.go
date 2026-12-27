package bootstrap

import (
	"context"
	"sync"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/internal/sqlite"
	"app/internal/sqlutil"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/resources"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:    routes.Web,
			Health: "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			// Production runs behind Kamal's kamal-proxy on a Docker network:
			// trust X-Forwarded-* (real IP, https scheme) only from those
			// private ranges, never from the internet at large.
			m.Proxies = []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}

			// The framework default re-reads storage/framework/down on
			// every request; the gate caches that read for a short TTL.
			installMaintenanceGate(m)

			m.Global.Append(newGzipCompress(cfg), staticCacheHeaders{})

			m.Web.Append(auth.Session[models.User]{})

			// After the session, so CurrentUser works: resolve the
			// route-workspace membership once for share() and the
			// admin handlers to share.
			m.Web.Append(activeMemberResolver{})

			m.Web.Append(inertia.Middleware{
				Share:          share,
				ErrorPage:      "Error",
				EncryptHistory: true,
			})
		},
		Views: resources.Views,

		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:  commands.All,
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
	}
}

func share(r *web.Request) (inertia.Props, error) {
	var (
		memberOnce sync.Once
		member     models.WorkspaceMember
		hasMember  bool
	)
	activeMember := func(ctx context.Context) (models.WorkspaceMember, bool) {
		memberOnce.Do(func() {
			user := models.CurrentUser(r)
			if user == nil {
				return
			}
			workspaceID, err := r.PathInt("workspace")
			if err != nil {
				return
			}
			m, err := models.ActiveMemberCached(ctx, user.ID, workspaceID)
			if err != nil {
				return
			}
			member = m
			hasMember = true
		})
		return member, hasMember
	}

	// many_workspaces and new_quotes are two badge counts on the same member;
	// one scalar query answers both, memoized per request like activeMember.
	// A failed query degrades both to their no-member shapes (false / nil),
	// exactly as the two separate fail-soft reads did.
	var (
		badgesOnce     sync.Once
		manyWorkspaces bool
		newQuotes      *int
	)
	badges := func(ctx context.Context) {
		badgesOnce.Do(func() {
			m, ok := activeMember(ctx)
			if !ok {
				return
			}
			many, count, err := sharedBadgeCounts(ctx, m)
			if err != nil {
				return
			}
			manyWorkspaces = many
			capped := min(count, 100)
			newQuotes = &capped
		})
	}

	return inertia.Props{
		"name":   config.From(r).App.Name,
		"status": r.Session().Get("status"),
		"auth":   map[string]any{"user": models.CurrentUser(r)},
		"member_role": inertia.Func(func(ctx context.Context) (any, error) {
			if m, ok := activeMember(ctx); ok {
				return m.Role, nil
			}
			return nil, nil
		}),
		"many_workspaces": inertia.Func(func(ctx context.Context) (any, error) {
			badges(ctx)
			return manyWorkspaces, nil
		}),
		"new_quotes": inertia.Func(func(ctx context.Context) (any, error) {
			badges(ctx)
			if newQuotes == nil {
				return nil, nil
			}
			return *newQuotes, nil
		}),
	}, nil
}

// sharedBadgeCounts answers both shared badges in one scalar trip: whether
// m belongs to any other active workspace (the "Empresas" switcher gate —
// EXISTS stops at the first matching row) and how many new quotes await m,
// counted over a LIMIT 101 subquery so the caller caps at 100 without
// counting the whole inbox. Reps count only their own quotes, mirroring
// quoteinbox's visible scope.
func sharedBadgeCounts(ctx context.Context, m models.WorkspaceMember) (many bool, newQuotes int, err error) {
	const existsPart = `case when exists (
		select 1 from workspace_members
		where workspace_members.user_id = ? and workspace_members.active = ?
			and workspace_members.workspace_id <> ?
	) then 1 else 0 end`
	query := `select ` + existsPart + `, (select count(*) from (select 1 from quote_requests
		where quote_requests.workspace_id = ? and quote_requests.status = ?`
	args := []any{m.UserID, true, m.WorkspaceID, m.WorkspaceID, string(models.QuoteNew)}
	if !m.IsAdmin() {
		query += ` and quote_requests.rep_member_id = ?`
		args = append(args, m.ID)
	}
	query += ` limit 101))`
	conn := db.From(ctx)
	var manyRaw, countRaw int64
	err = conn.QueryRowContext(ctx, sqlutil.RebindPlaceholders(conn.Dialect(), query), args...).
		Scan(&manyRaw, &countRaw)
	return manyRaw != 0, int(countRaw), err
}
