package bootstrap

import (
	"net/http"
	"strings"

	"go.laravel.com/web"
)

// staticCacheHeaders attaches long-lived immutable Cache-Control headers to
// content-hashed Vite build assets, fonts and uploaded images, and sensible
// cache lifetimes to static icons in public/.
//
// An uploaded image never changes under its path: originals and logos have
// random names, and a thumbnail is named after its width and its photo's row
// ID, which the database never reuses. Thumbnails made in another way need another name.
type staticCacheHeaders struct{}

func (staticCacheHeaders) Handle(r *web.Request, next web.Next) *web.Response {
	res := next(r)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return res
	}
	if res == nil || res.Header.Get("Cache-Control") != "" {
		return res
	}
	if res.Status != 0 && (res.Status < 200 || res.Status >= 300) {
		return res
	}

	path := r.URL.Path
	switch {
	case strings.HasPrefix(path, "/build/assets/"), strings.HasPrefix(path, "/fonts/"),
		strings.HasPrefix(path, "/storage/products/"), strings.HasPrefix(path, "/storage/logos/"):
		res.Header.Set("Cache-Control", "public, max-age=31536000, immutable")
	case path == "/favicon.ico" ||
		strings.HasPrefix(path, "/favicon-") ||
		path == "/apple-touch-icon.png" ||
		strings.HasPrefix(path, "/icon-") ||
		path == "/site.webmanifest" ||
		path == "/og-default.png":
		res.Header.Set("Cache-Control", "public, max-age=86400")
	}
	return res
}
