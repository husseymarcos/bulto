package bootstrap

import (
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"go.laravel.com/config"
	"go.laravel.com/web"

	"app/internal/compress"
)

// gzipCompress compresses compressible buffered responses (HTML, JSON, JS, CSS,
// SVG) with gzip, and serves pre-compressed copies of hashed Vite assets
// under /build/assets/: brotli when the client accepts it, gzip otherwise.
// Brotli is only for those cached-once assets; the per-request path stays
// gzip, whose encode cost is paid on every request.
type gzipCompress struct {
	publicDir string
	assets    *sync.Map
}

type assetCacheKey struct {
	path     string
	encoding string // "gzip" or "br"
}

func newGzipCompress(cfg *config.Config) gzipCompress {
	return gzipCompress{
		publicDir: cfg.App.PublicPath(),
		assets:    &sync.Map{},
	}
}

type cachedAsset struct {
	body        []byte
	contentType string
}

func (m gzipCompress) Handle(r *web.Request, next web.Next) *web.Response {
	acceptEncoding := r.Header.Get("Accept-Encoding")
	wantsBrotli := compress.AcceptsBrotli(acceptEncoding)
	wantsGzip := compress.AcceptsGzip(acceptEncoding)
	if !wantsBrotli && !wantsGzip {
		return next(r)
	}

	// Serve pre-compressed, memory-cached immutable Vite assets for GET/HEAD.
	// Each encoding is encoded once, on the first request that accepts it,
	// so a gzip-only client never pays for brotli and vice versa.
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
		r.Header.Get("Range") == "" &&
		strings.HasPrefix(r.URL.Path, "/build/assets/") &&
		isCompressibleExt(filepath.Ext(r.URL.Path)) {
		for _, encoding := range []string{"br", "gzip"} {
			if encoding == "br" && !wantsBrotli {
				continue
			}
			if encoding == "gzip" && !wantsGzip {
				continue
			}
			if asset, ok := m.loadCompressedAsset(r.URL.Path, encoding); ok {
				res := &web.Response{
					Status: http.StatusOK,
					Header: http.Header{
						"Content-Type":     {asset.contentType},
						"Content-Encoding": {encoding},
						"Vary":             {"Accept-Encoding"},
						"Cache-Control":    {"public, max-age=31536000, immutable"},
					},
				}
				if r.Method == http.MethodGet {
					res.Body = asset.body
				}
				return res
			}
		}
	}

	if !wantsGzip {
		return next(r)
	}

	res := next(r)
	if res == nil || len(res.Body) < 256 {
		return res
	}
	if res.Header.Get("Content-Encoding") != "" {
		return res
	}
	if res.Status != 0 && (res.Status < 200 || res.Status >= 300) {
		return res
	}
	if !isCompressibleContentType(res.Header.Get("Content-Type")) {
		return res
	}

	compressed, err := compress.Gzip(res.Body)
	if err != nil || len(compressed) >= len(res.Body) {
		return res
	}

	res.Body = compressed
	compress.MarkGzip(res.Header)
	return res
}

func (m gzipCompress) loadCompressedAsset(urlPath, encoding string) (cachedAsset, bool) {
	if strings.Contains(urlPath, "..") || m.publicDir == "" {
		return cachedAsset{}, false
	}
	key := assetCacheKey{path: urlPath, encoding: encoding}
	if v, ok := m.assets.Load(key); ok {
		return v.(cachedAsset), true
	}

	fullPath := filepath.Join(m.publicDir, filepath.FromSlash(urlPath))
	raw, err := os.ReadFile(fullPath)
	if err != nil || len(raw) < 256 {
		return cachedAsset{}, false
	}
	var compressed []byte
	if encoding == "br" {
		compressed, err = compress.Brotli(raw)
	} else {
		compressed, err = compress.Gzip(raw)
	}
	if err != nil || len(compressed) >= len(raw) {
		return cachedAsset{}, false
	}

	ct := mime.TypeByExtension(filepath.Ext(fullPath))
	if ct == "" {
		ct = http.DetectContentType(raw)
	}
	asset := cachedAsset{body: compressed, contentType: ct}
	m.assets.Store(key, asset)
	return asset, true
}

func isCompressibleExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".js", ".mjs", ".css", ".svg", ".json", ".webmanifest", ".html", ".txt", ".xml":
		return true
	default:
		return false
	}
}

func isCompressibleContentType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	return strings.HasPrefix(ct, "text/") ||
		ct == "application/json" ||
		ct == "application/javascript" ||
		ct == "application/manifest+json" ||
		ct == "image/svg+xml"
}
