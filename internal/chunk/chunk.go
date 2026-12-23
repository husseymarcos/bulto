// Package chunk renders Inertia pages whose biggest prop is cached already
// encoded and compressed, so a visit pays only for the rest of the page.
package chunk

import (
	"bytes"
	"crypto/rand"
	"encoding/json/jsontext"

	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/internal/compress"
)

// Render is [inertia.Render] with value as the prop named key. The page
// renders around a placeholder, which value then replaces. value.Raw must
// be JSON escaped for HTML.
func Render(r *web.Request, component string, props inertia.Props, key string, value compress.Chunk) *web.Response {
	if config.From(r).Inertia.SSR {
		// The server-side renderer needs the real prop.
		props[key] = jsontext.Value(value.Raw)
		return inertia.Render(component, props)
	}
	// Random, so no text a user typed can be taken for the placeholder.
	placeholder := "chunk:" + rand.Text()
	props[key] = placeholder
	// Runs after the hook that inertia.Render registers to fill the body.
	return inertia.Render(component, props).Then(func(r *web.Request, res *web.Response) error {
		before, after, found := bytes.Cut(res.Body, []byte(`"`+placeholder+`"`))
		if !found {
			// A partial reload that didn't ask for the prop.
			return nil
		}
		if !compress.AcceptsGzip(r.Header.Get("Accept-Encoding")) {
			res.Body = bytes.Join([][]byte{before, value.Raw, after}, nil)
			return nil
		}
		body, err := compress.GzipAround(before, value, after)
		if err != nil {
			return err
		}
		res.Body = body
		compress.MarkGzip(res.Header)
		return nil
	})
}
