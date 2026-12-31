// Package web serves the self-contained administration dashboard. It does not
// handle or store bearer tokens; the browser sends them directly to the API.
package web

import (
	"bytes"
	"embed"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed index.html assets/*
var files embed.FS

func New() (http.Handler, error) {
	tpl, err := template.ParseFS(files, "index.html")
	if err != nil {
		return nil, err
	}
	var index bytes.Buffer
	if err := tpl.ExecuteTemplate(&index, "index.html", struct{ Title string }{"Open LLM Router"}); err != nil {
		return nil, err
	}
	assets, err := fs.Sub(files, "assets")
	if err != nil {
		return nil, err
	}

	// Explicit paths only: no directory listing, path traversal, or arbitrary
	// embedded asset exposure. Content types are fixed (nosniff enabled).
	types := map[string]string{
		"app.js":            "text/javascript; charset=utf-8",
		"alpine-csp.min.js": "text/javascript; charset=utf-8",
		"style.css":         "text/css; charset=utf-8",
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; font-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'; object-src 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		w.Header().Set("Cache-Control", "no-cache")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path == "/dashboard" {
			http.Redirect(w, r, "/dashboard/", http.StatusPermanentRedirect)
			return
		}
		if r.URL.Path == "/dashboard/" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			// Don't retain the dashboard's page in proxies or shared caches.
			w.Header().Set("Cache-Control", "no-store")
			if r.Method == http.MethodGet {
				_, _ = w.Write(index.Bytes())
			}
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/dashboard/assets/")
		contentType, ok := types[name]
		if !strings.HasPrefix(r.URL.Path, "/dashboard/assets/") || !ok {
			http.NotFound(w, r)
			return
		}
		body, err := fs.ReadFile(assets, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentType)
		if r.Method == http.MethodGet {
			_, _ = w.Write(body)
		}
	}), nil
}
