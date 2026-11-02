package app

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/aleemkin/reka-core/internal/envconfig"
	"github.com/aleemkin/reka-core/internal/llm"
	"github.com/aleemkin/reka-core/internal/tlsconfig"
)

// Config contains only Core-owned runtime settings. Gateway and pricing settings belong to Commerce.
type Config struct {
	LLMRPCTarget       string
	WhisperRPCTarget   string
	CommerceRPCTarget  string
	PublicBaseURL      string
	TrustedProxyCIDRs  []string
	CoreDBMaxConns     int
	WorkerInteractive  int
	WorkerBackground   int
	WorkerMaintenance  int
	TLSCertFile        string
	TLSKeyFile         string
	DatabaseURL        string
	StarterModel       string
	BalancedModel      string
	FlagshipModel      string
	NativeClientsJSON  string
	TelemetrySocket    string
	LogPath            string
	AudioMaxBytes      int64
	AudioConcurrency   int
	AudioPerTenant     int
	LLMProvider        llm.LLMProvider
	DataDir            string
	HTTPSAddr          string
	FFmpegPath         string
	ServerID           string
	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURL  string
	Version            string
	configErr          error
}

func DefaultConfig() Config {
	c := Config{
		LLMRPCTarget: envconfig.String("LLM_RPC_TARGET", ""), WhisperRPCTarget: envconfig.String("WHISPER_RPC_TARGET", ""), CommerceRPCTarget: envconfig.String("COMMERCE_RPC_TARGET", ""),
		PublicBaseURL: envconfig.String("PUBLIC_BASE_URL", ""), TrustedProxyCIDRs: strings.FieldsFunc(envconfig.String("TRUSTED_PROXY_CIDRS", ""), func(r rune) bool { return r == ',' || r == ' ' }),
		TLSCertFile: envconfig.String("TLS_CERT_FILE", ""), TLSKeyFile: envconfig.String("TLS_KEY_FILE", ""), DatabaseURL: envconfig.String("DATABASE_URL", ""),
		StarterModel: envconfig.String("STARTER_MODEL", ""), BalancedModel: envconfig.String("BALANCED_MODEL", ""), FlagshipModel: envconfig.String("FLAGSHIP_MODEL", ""),
		NativeClientsJSON: envconfig.String("NATIVE_CLIENTS", "[]"), TelemetrySocket: envconfig.String("OTEL_SOCKET", ""), LogPath: envconfig.String("LOG_PATH", ""),
		DataDir: envconfig.String("DATA_DIR", "/var/lib/reka"), HTTPSAddr: envconfig.String("HTTPS_ADDR", ":8443"), FFmpegPath: envconfig.String("FFMPEG_PATH", "ffmpeg"), ServerID: envconfig.String("SERVER_ID", ""),
		GoogleClientID: envconfig.String("GOOGLE_CLIENT_ID", ""), GoogleClientSecret: envconfig.String("GOOGLE_CLIENT_SECRET", ""), GoogleRedirectURL: envconfig.String("GOOGLE_REDIRECT_URL", ""), Version: "v0.0.1",
	}
	for _, v := range []struct {
		key, def string
		out      *int
	}{
		{"CORE_DB_MAX_CONNS", "8", &c.CoreDBMaxConns}, {"WORKER_INTERACTIVE", "4", &c.WorkerInteractive}, {"WORKER_BACKGROUND", "2", &c.WorkerBackground}, {"WORKER_MAINTENANCE", "1", &c.WorkerMaintenance}, {"AUDIO_CONCURRENCY", "2", &c.AudioConcurrency}, {"AUDIO_PER_TENANT", "1", &c.AudioPerTenant},
	} {
		var err error
		*v.out, err = strconv.Atoi(envconfig.String(v.key, v.def))
		c.configErr = errors.Join(c.configErr, err)
	}
	var err error
	c.AudioMaxBytes, err = strconv.ParseInt(envconfig.String("AUDIO_MAX_BYTES", "33554432"), 10, 64)
	c.configErr = errors.Join(c.configErr, err)
	return c
}
func (c Config) Validate() error {
	if c.configErr != nil {
		return errors.New("invalid numeric configuration")
	}
	if !strings.HasPrefix(c.DatabaseURL, "postgres://") && !strings.HasPrefix(c.DatabaseURL, "postgresql://") {
		return errors.New("PostgreSQL DATABASE_URL is required")
	}
	if c.TLSCertFile == "" || c.TLSKeyFile == "" {
		return errors.New("TLS_CERT_FILE and TLS_KEY_FILE are required")
	}
	for _, target := range []string{c.LLMRPCTarget, c.WhisperRPCTarget, c.CommerceRPCTarget} {
		host, port, err := net.SplitHostPort(target)
		if err != nil || host == "" || port == "" || strings.Contains(target, "://") {
			return errors.New("all three gRPC host:port targets are required")
		}
	}
	u, err := url.Parse(c.PublicBaseURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" {
		return errors.New("PUBLIC_BASE_URL must be an HTTPS origin")
	}
	for _, prefix := range c.TrustedProxyCIDRs {
		if _, err := netip.ParsePrefix(prefix); err != nil {
			return errors.New("invalid TRUSTED_PROXY_CIDRS")
		}
	}
	for mode, model := range c.ModelProfiles() {
		if strings.TrimSpace(model) == "" {
			return fmt.Errorf("%s model is required", mode)
		}
	}
	if c.CoreDBMaxConns < 1 || c.CoreDBMaxConns > 1000 || c.WorkerInteractive < 1 || c.WorkerInteractive > 64 || c.WorkerBackground < 1 || c.WorkerBackground > 64 || c.WorkerMaintenance < 1 || c.WorkerMaintenance > 16 {
		return errors.New("invalid pool sizes")
	}
	if c.AudioMaxBytes < 1 || c.AudioMaxBytes > 32<<20 || c.AudioConcurrency < 1 || c.AudioPerTenant < 1 {
		return errors.New("invalid audio resource limits")
	}
	if c.TelemetrySocket != "" {
		if _, err := tlsconfig.ParseUnixSocketAddress(c.TelemetrySocket); err != nil {
			return fmt.Errorf("telemetry socket: %w", err)
		}
	}
	return nil
}
func (c Config) ModelProfiles() map[string]string {
	balanced := c.BalancedModel
	starter := c.StarterModel
	if starter == "" {
		starter = balanced
	}
	flagship := c.FlagshipModel
	if flagship == "" {
		flagship = balanced
	}
	return map[string]string{"starter": starter, "balanced": balanced, "flagship": flagship}
}
