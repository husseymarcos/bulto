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
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/quoteinbox"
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
			m, ok := activeMember(ctx)
			if !ok {
				return false, nil
			}
			return belongsToManyWorkspaces(ctx, m), nil
		}),
		"new_quotes": inertia.Func(func(ctx context.Context) (any, error) {
			m, ok := activeMember(ctx)
			if !ok {
				return nil, nil
			}
			count, err := quoteinbox.For(m).UnansweredCapped(ctx, 100)
			if err != nil {
				return nil, nil
			}
			return count, nil
		}),
	}, nil
}

// belongsToManyWorkspaces gates the "Empresas" switcher: since m is already a
// verified active membership in m.WorkspaceID, checking whether any other
// active workspace exists is equivalent to COUNT(*) > 1 and stops at the first
// matching row.
func belongsToManyWorkspaces(ctx context.Context, m models.WorkspaceMember) bool {
	exists, err := db.Table("workspace_members").
		WhereEq("user_id", m.UserID).
		WhereEq("active", true).
		WhereNe("workspace_id", m.WorkspaceID).
		Exists(ctx)
	return err == nil && exists
}
