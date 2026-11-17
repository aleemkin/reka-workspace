package fakes

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/aleemkin/reka/internal/speech/recordings"
)

type Recordings struct {
	Endpoint string
	mu       sync.Mutex
	objects  map[string][]byte
}

const fakeETag = `"fixture"`

func (f *Recordings) UploadURL(_ context.Context, key string, _ int64, _ time.Duration) (string, error) {
	return f.Endpoint + "/" + key, nil
}

func (f *Recordings) Put(key string, data []byte) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.objects == nil {
		f.objects = map[string][]byte{}
	}
	if _, exists := f.objects[key]; exists {
		return false
	}
	f.objects[key] = data
	return true
}

func (f *Recordings) Head(_ context.Context, key string) (int64, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.objects[key]
	if !ok {
		return 0, "", recordings.ErrMissing
	}
	return int64(len(data)), fakeETag, nil
}

func (f *Recordings) Read(_ context.Context, key, etag string, size int64) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	data, ok := f.objects[key]
	if !ok {
		return nil, recordings.ErrMissing
	}
	if int64(len(data)) != size || etag != fakeETag {
		return nil, recordings.ErrInvalid
	}
	return data, nil
}

func (f *Recordings) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut || r.Header.Get("If-None-Match") != "*" {
		http.Error(w, "expected create-only PUT", http.StatusBadRequest)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<20))
	if err != nil {
		http.Error(w, "invalid recording", http.StatusBadRequest)
		return
	}
	if !f.Put(r.URL.Path[1:], data) {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	w.WriteHeader(http.StatusOK)
}
