package recordings

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestUploadURLSignsObjectSizeAndCreateOnlyCondition(t *testing.T) {
	store, err := New(Config{
		Endpoint: "https://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.r2.cloudflarestorage.com",
		Bucket:   "private-answers", KeyID: "test-key", Secret: "test-secret",
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := store.UploadURL(t.Context(), "answers/attempt/1/grant", 720, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(signed)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Path != "/private-answers/answers/attempt/1/grant" || q.Get("X-Amz-Expires") != "300" ||
		q.Get("X-Amz-SignedHeaders") != "content-length;host;if-none-match" || q.Get("X-Amz-Signature") == "" {
		t.Fatal("presigned upload has the wrong object, expiry, or header constraints")
	}
}

func TestConfirmedObjectReadFencesIdentityAndSize(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("object request is unsigned")
		}
		if r.Method == http.MethodGet && r.Header.Get("If-Match") != `"fixture"` {
			t.Error("GET did not require the confirmed object")
		}
		w.Header().Set("ETag", `"fixture"`)
		w.Header().Set("Content-Length", "12")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte("RIFF....WAVE"))
		}
	}))
	defer server.Close()
	store, err := New(Config{Endpoint: server.URL, Bucket: "private-answers", KeyID: "test", Secret: "secret"}, true)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	size, etag, err := store.Head(ctx, "answer")
	if err != nil || size != 12 || etag != `"fixture"` {
		t.Fatalf("object metadata: %d %q %v", size, etag, err)
	}
	data, err := store.Read(ctx, "answer", etag, size)
	if err != nil || string(data) != "RIFF....WAVE" {
		t.Fatalf("object read: %q %v", data, err)
	}
	if _, err := store.Read(ctx, "answer", etag, size-1); err != ErrInvalid {
		t.Fatalf("wrong object size: %v", err)
	}
}
