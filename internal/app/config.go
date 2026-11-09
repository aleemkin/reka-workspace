package app

import (
	"encoding/base64"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/aleemkin/reka/internal/knowledge/notes/couchdb"
	"github.com/aleemkin/reka/internal/speech"
	"github.com/aleemkin/reka/internal/speech/recordings"
)

type Config struct {
	CouchDBURL           string
	CouchDBUser          string
	CouchDBPassword      string
	Development          bool
	Role                 string
	Recordings           recordings.Config
	RecordingStorage     RecordingStore
	WorkersAIURL         string
	DevelopmentAIURL     string
	ASR                  speech.ASREngine
	DownloadDirectory    string
	TTSURL               string
	ChatGPTCredentialKey string
	PublicBaseURL        string
	TrustedProxyCIDRs    []string
	CoreDBMaxConns       int
	WorkerInteractive    int
	WorkerBackground     int
	DatabaseURL          string
	NativeClientsJSON    string
	TelemetryEndpoint    string
	AudioMaxBytes        int64
	AudioConcurrency     int
	AudioPerTenant       int
	LLMProvider          LearningTasks
	HTTPAddr             string
	ServerID             string
	GoogleClientID       string
	GoogleClientSecret   string
	GoogleRedirectURL    string
	Version              string
	configErr            error
}

func DefaultConfig() Config {
	c := Config{
		CouchDBURL:           envString("COUCHDB_URL", "http://127.0.0.1:5984"),
		CouchDBUser:          envString("COUCHDB_USER", ""),
		CouchDBPassword:      envString("COUCHDB_PASSWORD", ""),
		Development:          envString("REKA_DEVELOPMENT", "") == "1",
		DownloadDirectory:    envString("DOWNLOAD_DIRECTORY", ""),
		TTSURL:               envString("TTS_URL", ""),
		ChatGPTCredentialKey: envString("CHATGPT_CREDENTIAL_KEY", ""),
		Role:                 RoleAPI,
		WorkersAIURL:         envString("WORKERS_AI_BASE_URL", ""),
		DevelopmentAIURL:     envString("REKA_DEV_AI_URL", ""),
		Recordings:           recordings.Config{Endpoint: envString("RECORDINGS_ENDPOINT", ""), Bucket: envString("RECORDINGS_BUCKET", ""), KeyID: envString("RECORDINGS_ACCESS_KEY_ID", ""), Secret: envString("RECORDINGS_SECRET_ACCESS_KEY", "")},
		PublicBaseURL:        envString("PUBLIC_BASE_URL", ""), TrustedProxyCIDRs: strings.FieldsFunc(envString("TRUSTED_PROXY_CIDRS", ""), func(r rune) bool { return r == ',' || r == ' ' }),
		DatabaseURL:       envString("DATABASE_URL", ""),
		NativeClientsJSON: envString("NATIVE_CLIENTS", "[]"), TelemetryEndpoint: envString("OTEL_EXPORTER_OTLP_ENDPOINT", ""),
		HTTPAddr: envString("HTTP_ADDR", ":8080"), ServerID: envString("SERVER_ID", ""),
		GoogleClientID: envString("GOOGLE_CLIENT_ID", ""), GoogleClientSecret: envString("GOOGLE_CLIENT_SECRET", ""), GoogleRedirectURL: envString("GOOGLE_REDIRECT_URL", ""), Version: "v0.0.1",
	}
	for _, v := range []struct {
		key, def string
		out      *int
	}{
		{"CORE_DB_MAX_CONNS", "8", &c.CoreDBMaxConns}, {"WORKER_INTERACTIVE", "4", &c.WorkerInteractive}, {"WORKER_BACKGROUND", "2", &c.WorkerBackground}, {"AUDIO_CONCURRENCY", "2", &c.AudioConcurrency}, {"AUDIO_PER_TENANT", "1", &c.AudioPerTenant},
	} {
		var err error
		*v.out, err = strconv.Atoi(envString(v.key, v.def))
		c.configErr = errors.Join(c.configErr, err)
	}
	var err error
	c.AudioMaxBytes, err = strconv.ParseInt(envString("AUDIO_MAX_BYTES", "33554432"), 10, 64)
	c.configErr = errors.Join(c.configErr, err)
	return c
}
func (c Config) Validate() error {
	if c.TTSURL != "" {
		endpoint, err := url.Parse(c.TTSURL)
		if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") ||
			endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" ||
			endpoint.Fragment != "" || (endpoint.Path != "" && endpoint.Path != "/") {
			return errors.New("TTS_URL must be an HTTP service origin")
		}
	}
	if c.Role == RoleAPI || c.Role == RoleIngest {
		if _, err := couchdb.New(c.CouchDBURL, c.CouchDBUser, c.CouchDBPassword); err != nil {
			return err
		}
	}
	if c.configErr != nil {
		return errors.New("invalid numeric configuration")
	}
	if c.Role == RoleAPI || c.Role == RoleWorker {
		if key, err := base64.StdEncoding.DecodeString(c.ChatGPTCredentialKey); err != nil || len(key) != 32 {
			return errors.New("CHATGPT_CREDENTIAL_KEY must be base64 of 32 bytes")
		}
	}
	if !strings.HasPrefix(c.DatabaseURL, "postgres://") && !strings.HasPrefix(c.DatabaseURL, "postgresql://") {
		return errors.New("PostgreSQL DATABASE_URL is required")
	}
	switch c.Role {
	case RoleAPI, RoleWorker, RoleIngest, RoleTranscribe:
	default:
		return errors.New("unknown service role")
	}
	if (c.Role == RoleAPI || c.Role == RoleTranscribe) && c.RecordingStorage == nil {
		if _, err := recordings.New(c.Recordings, c.Development); err != nil {
			return err
		}
	}
	if c.Role == RoleAPI {
		u, err := url.Parse(c.PublicBaseURL)
		if err != nil || (u.Scheme != "https" && !(c.Development && u.Scheme == "http" && loopbackHost(u.Hostname()))) || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" {
			return errors.New("PUBLIC_BASE_URL must be an HTTPS origin (loopback HTTP is allowed in development)")
		}
	}
	for _, prefix := range c.TrustedProxyCIDRs {
		if _, err := netip.ParsePrefix(prefix); err != nil {
			return errors.New("invalid TRUSTED_PROXY_CIDRS")
		}
	}
	if c.CoreDBMaxConns < 1 || c.CoreDBMaxConns > 1000 || c.WorkerInteractive < 0 || c.WorkerInteractive > 64 || c.WorkerBackground < 0 || c.WorkerBackground > 64 || (c.Role == RoleWorker && c.WorkerInteractive+c.WorkerBackground == 0) {
		return errors.New("invalid pool sizes")
	}
	if c.AudioMaxBytes < 1 || c.AudioMaxBytes > 32<<20 || c.AudioConcurrency < 1 || c.AudioConcurrency > 64 || c.AudioPerTenant < 1 || c.AudioPerTenant > 16 {
		return errors.New("invalid audio resource limits")
	}
	if c.Development && c.Role == RoleAPI {
		origin, _ := url.Parse(c.PublicBaseURL)
		if !loopbackHost(origin.Hostname()) || !loopbackAddress(c.HTTPAddr) {
			return errors.New("development login requires a loopback API")
		}
	}
	if c.DevelopmentAIURL != "" && (!c.Development || !loopbackHTTP(c.DevelopmentAIURL)) {
		return errors.New("development AI requires an explicit loopback endpoint")
	}
	if c.Role == RoleTranscribe && c.Development && c.ASR == nil && !loopbackHTTP(c.WorkersAIURL) {
		return errors.New("development transcription requires an explicit loopback endpoint")
	}
	return nil
}

const (
	RoleAPI        = "api"
	RoleWorker     = "worker"
	RoleIngest     = "ingest"
	RoleTranscribe = "transcribe"
)

func envString(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func loopbackHost(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

func loopbackAddress(address string) bool {
	host, _, err := net.SplitHostPort(address)
	return err == nil && loopbackHost(host)
}

func loopbackHTTP(endpoint string) bool {
	u, err := url.Parse(endpoint)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.User == nil && u.RawQuery == "" && u.Fragment == "" && loopbackHost(u.Hostname())
}
