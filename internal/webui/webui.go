// Package webui embeds the built-in Chinese web frontend.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed all:files
var files embed.FS

// FS is the static frontend (index.html, css, js).
func FS() fs.FS {
	sub, err := fs.Sub(files, "files")
	if err != nil {
		return files
	}
	return sub
}

// Handler serves the embedded SPA, falling back to index.html for client routes.
func Handler() http.Handler {
	root := FS()
	fileServer := http.FileServer(http.FS(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p != "/" {
			if f, err := root.Open(p[1:]); err == nil {
				stat, _ := f.(fs.File).Stat()
				_ = f.Close()
				if stat != nil && !stat.IsDir() {
					fileServer.ServeHTTP(w, r)
					return
				}
			}
		}
		http.ServeFileFS(w, r, root, "index.html")
	})
}
