package tests

import (
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/laraveltest"

	"app/bootstrap"
)

func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	env := map[string]string{
		"APP_ENV":              "testing",
		"APP_DEBUG":            "true",
		"BCRYPT_ROUNDS":        "4",
		"BROADCAST_CONNECTION": "discard",
		"CACHE_STORE":          "memory",
		"FEATURE_STORE":        "memory",
		"INERTIA_SSR":          "false",
		"MAIL_MAILER":          "log",
		"OTEL_SDK_DISABLED":    "true",
		"QUEUE_CONNECTION":     "sync",
		"SEARCH_ENGINE":        "database",
		"SESSION_DRIVER":       "memory",
		"SMS_SENDER":           "log",
		"WORKFLOW_STORE":       "memory",
	}
	if os.Getenv("DATABASE_URL") == "" {
		env["DATABASE_URL"] = "sqlite:" + filepath.Join(t.TempDir(), "test.sqlite") + "?_pragma=synchronous(OFF)&_pragma=temp_store(MEMORY)"
	}

	with = append([]laraveltest.Option{
		laraveltest.Env(env),
		laraveltest.RefreshDatabase,
	}, with...)

	return laraveltest.New(t, bootstrap.Options(), with...)
}
