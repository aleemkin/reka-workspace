package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestStableDownloadsServeReplacedReleaseWithoutCaching(t *testing.T) {
	directory := t.TempDir()
	file := filepath.Join(directory, "reka.apk")
	if err := os.WriteFile(file, []byte("previous release"), 0600); err != nil {
		t.Fatal(err)
	}
	mux := NewRouter(RouterConfig{DownloadDirectory: directory})
	fetch := func(expected string) {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest("GET", "/downloads/reka.apk", nil))
		if response.Code != 200 || response.Body.String() != expected {
			t.Fatalf("wrong artifact: %d %q", response.Code, response.Body.String())
		}
		for name, value := range map[string]string{"Cache-Control": "no-store, max-age=0", "CDN-Cache-Control": "no-store", "Cloudflare-CDN-Cache-Control": "no-store"} {
			if response.Header().Get(name) != value {
				t.Fatalf("%s = %q", name, response.Header().Get(name))
			}
		}
	}
	fetch("previous release")
	if err := os.WriteFile(file, []byte("current release"), 0600); err != nil {
		t.Fatal(err)
	}
	fetch("current release")
	for _, name := range []string{"reka-obsidian.zip", "SHA256SUMS", "release.json"} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte("release"), 0600); err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/downloads/"+name, nil))
		if response.Code != http.StatusOK {
			t.Fatalf("public download %s: %d", name, response.Code)
		}
	}
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/downloads/private.txt", nil))
	if response.Code != http.StatusUnauthorized {
		t.Fatal("download exemption must cover only named release files")
	}
}
