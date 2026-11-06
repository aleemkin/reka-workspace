package httpapi

import (
	"net/http"
	"path/filepath"
)

// registerDownloads exposes static download endpoints for companion apps, plugins, and hashes.
func registerDownloads(mux *http.ServeMux, directory string) {
	if directory == "" {
		return
	}
	for _, name := range []string{"reka.apk", "reka-obsidian.zip", "SHA256SUMS", "release.json"} {
		mux.HandleFunc("GET /downloads/"+name, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "no-store, max-age=0")
			w.Header().Set("CDN-Cache-Control", "no-store")
			w.Header().Set("Cloudflare-CDN-Cache-Control", "no-store")
			w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
			http.ServeFile(w, r, filepath.Join(directory, name))
		})
	}
}
