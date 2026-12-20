package bootstrap

import (
	"bytes"
	"compress/gzip"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"go.laravel.com/config"
	"go.laravel.com/web"
)

// gzipCompress compresses compressible buffered responses (HTML, JSON, JS, CSS,
// SVG) and serves gzip-compressed copies of hashed Vite assets under
// /build/assets/ when the client accepts gzip.
type gzipCompress struct {
	publicDir string
	assets    *sync.Map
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
	if !acceptsGzip(r.Header.Get("Accept-Encoding")) {
		return next(r)
	}

	// Serve pre-compressed, memory-cached immutable Vite assets for GET/HEAD.
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
		r.Header.Get("Range") == "" &&
		strings.HasPrefix(r.URL.Path, "/build/assets/") &&
		isCompressibleExt(filepath.Ext(r.URL.Path)) {
		if asset, ok := m.loadCompressedAsset(r.URL.Path); ok {
			res := &web.Response{
				Status: http.StatusOK,
				Header: http.Header{
					"Content-Type":     {asset.contentType},
					"Content-Encoding": {"gzip"},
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

	compressed, err := gzipBytes(res.Body)
	if err != nil || len(compressed) >= len(res.Body) {
		return res
	}

	res.Body = compressed
	res.Header.Set("Content-Encoding", "gzip")
	res.Header.Del("Content-Length")
	appendVary(res.Header, "Accept-Encoding")
	return res
}

func (m gzipCompress) loadCompressedAsset(urlPath string) (cachedAsset, bool) {
	if strings.Contains(urlPath, "..") || m.publicDir == "" {
		return cachedAsset{}, false
	}
	if v, ok := m.assets.Load(urlPath); ok {
		return v.(cachedAsset), true
	}

	fullPath := filepath.Join(m.publicDir, filepath.FromSlash(urlPath))
	raw, err := os.ReadFile(fullPath)
	if err != nil || len(raw) < 256 {
		return cachedAsset{}, false
	}
	compressed, err := gzipBytes(raw)
	if err != nil || len(compressed) >= len(raw) {
		return cachedAsset{}, false
	}

	ct := mime.TypeByExtension(filepath.Ext(fullPath))
	if ct == "" {
		ct = http.DetectContentType(raw)
	}
	asset := cachedAsset{body: compressed, contentType: ct}
	m.assets.Store(urlPath, asset)
	return asset, true
}

func gzipBytes(raw []byte) ([]byte, error) {
	var buf bytes.Buffer
	w, err := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(raw); err != nil {
		_ = w.Close()
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func acceptsGzip(header string) bool {
	for part := range strings.SplitSeq(header, ",") {
		encoding := strings.TrimSpace(strings.Split(part, ";")[0])
		if strings.EqualFold(encoding, "gzip") {
			return !strings.Contains(strings.ToLower(part), "q=0")
		}
	}
	return false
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

func appendVary(h http.Header, token string) {
	for _, existing := range h.Values("Vary") {
		for part := range strings.SplitSeq(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return
			}
		}
	}
	h.Add("Vary", token)
}
