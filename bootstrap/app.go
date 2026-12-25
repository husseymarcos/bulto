package bootstrap

import (
	"context"
	"sync"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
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
			Web:      routes.Web,
			API:      routes.API,
			Channels: routes.Channels,
			Health:   "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			// Production runs behind Kamal's kamal-proxy on a Docker network:
			// trust X-Forwarded-* (real IP, https scheme) only from those
			// private ranges, never from the internet at large.
			m.Proxies = []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}

			m.Global.Append(newGzipCompress(cfg), staticCacheHeaders{})

			m.Web.Append(auth.Session[models.User]{})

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
			m, err := models.ActiveMember(ctx, user.ID, workspaceID)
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
			return belongsToManyWorkspaces(ctx, r), nil
		}),
		"new_quotes": inertia.Func(func(ctx context.Context) (any, error) {
			m, ok := activeMember(ctx)
			if !ok {
				return nil, nil
			}
			count, err := quoteinbox.For(m).Unanswered(ctx)
			if err != nil {
				return nil, nil
			}
			return count, nil
		}),
	}, nil
}

// belongsToManyWorkspaces gates the "Empresas" switcher: with a single
// workspace /admin redirects straight back to its dashboard.
func belongsToManyWorkspaces(ctx context.Context, r *web.Request) bool {
	user := models.CurrentUser(r)
	if user == nil {
		return false
	}
	count, err := model.Query[models.WorkspaceMember]().
		WhereEq("user_id", user.ID).WhereEq("active", true).Count(ctx)
	return err == nil && count > 1
}
