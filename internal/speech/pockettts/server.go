package pockettts

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aleemkin/reka/internal/platform/telemetry"
	"github.com/aleemkin/reka/internal/speech/tts"
)

const defaultAssets = "/opt/pocket-tts"

func Serve(ctx context.Context, assets string) error {
	observability, err := telemetry.Init(ctx, telemetry.Config{ServiceName: "reka-tts"}, nil)
	if err != nil {
		return err
	}
	defer func() {
		flush, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_ = observability.Shutdown(flush)
	}()
	if assets == "" {
		assets = defaultAssets
	}
	voices := http.NewServeMux()
	voices.HandleFunc("GET /{voice}", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimSuffix(r.PathValue("voice"), ".safetensors")
		if !tts.ValidVoice(name) || r.PathValue("voice") != name+".safetensors" {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(assets, "voices", name+".safetensors"))
	})
	listener, err := net.Listen("tcp", "127.0.0.1:9094")
	if err != nil {
		return err
	}
	local := &http.Server{Handler: voices, ReadHeaderTimeout: 5 * time.Second}
	defer local.Close()
	go func() { _ = local.Serve(listener) }()
	cmd := exec.CommandContext(ctx, "nice", "-n", "19", assets+"/pocket-tts", "serve",
		"--host", "127.0.0.1", "--port", "9093", "--config", assets+"/english.yaml",
		"--default-voice", assets+"/voices/alba.safetensors")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	h := &speechServer{client: &http.Client{Timeout: 70 * time.Second}, accounts: make(map[string]int)}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /tts", h.synthesize)
	mux.HandleFunc("GET /health", h.health)
	mux.HandleFunc("GET /previews/{voice}", func(w http.ResponseWriter, r *http.Request) {
		voice := r.PathValue("voice")
		if !tts.ValidVoice(voice) {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(assets, "previews", voice+".wav"))
	})
	server := &http.Server{Addr: ":9092", Handler: telemetry.HTTP(mux), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 75 * time.Second}
	defer server.Close()
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	select {
	case <-ctx.Done():
		<-exited
		return nil
	case err := <-failed:
		_ = cmd.Process.Kill()
		<-exited
		return err
	case err := <-exited:
		if ctx.Err() != nil {
			return nil
		}
		if err == nil {
			return errors.New("unexpected Pocket TTS exit")
		}
		return err
	}
}

type speechServer struct {
	client   *http.Client
	mu       sync.Mutex
	active   bool
	window   time.Time
	accounts map[string]int
}

func (s *speechServer) admit(account string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if now.Sub(s.window) >= time.Minute {
		clear(s.accounts)
		s.window = now
	}
	if s.active || s.accounts[account] >= 6 {
		return false
	}
	s.accounts[account]++
	s.active = true
	return true
}

func (s *speechServer) release() {
	s.mu.Lock()
	s.active = false
	s.mu.Unlock()
}

func (s *speechServer) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:9093/health", nil)
	resp, err := s.client.Do(req)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer resp.Body.Close()
	w.WriteHeader(resp.StatusCode)
}

func (s *speechServer) synthesize(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 3*tts.MaxTextBytes+128)
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(400)
		return
	}
	text, voice := r.PostForm.Get("text"), r.PostForm.Get("voice")
	account := r.Header.Get("X-Reka-Account")
	if !tts.ValidVoice(voice) || strings.TrimSpace(text) == "" || len(text) > tts.MaxTextBytes || account == "" || len(account) > 128 {
		w.WriteHeader(400)
		return
	}
	if !s.admit(account) {
		w.WriteHeader(429)
		return
	}
	defer s.release()
	form := url.Values{"text": {text}}
	if voice != "alba" {
		form.Set("voice_url", "http://127.0.0.1:9094/"+voice+".safetensors")
	}
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, "http://127.0.0.1:9093/tts", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := s.client.Do(req)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer response.Body.Close()
	if response.StatusCode != 200 || response.Header.Get("Content-Type") != "audio/wav" {
		w.WriteHeader(502)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	flush := http.NewResponseController(w).Flush
	buf := make([]byte, 16384)
	for {
		n, readErr := response.Body.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil || flush() != nil {
				return
			}
		}
		if readErr != nil {
			if readErr != io.EOF && r.Context().Err() == nil {
				panic(http.ErrAbortHandler)
			}
			return
		}
	}
}
