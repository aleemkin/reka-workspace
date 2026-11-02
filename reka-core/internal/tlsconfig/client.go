package tlsconfig

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// ParseUnixSocketAddress validates that raw is a valid UNIX domain socket target
// and returns the clean filesystem path.
// It strictly rejects HTTP/HTTPS, TCP, loopback (127.0.0.1, localhost, ::1, 0.0.0.0),
// and non-UNIX protocols, returning an explicit error with zero fallback permitted.
func ParseUnixSocketAddress(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("unix socket address cannot be empty")
	}

	lower := strings.ToLower(trimmed)

	// Strictly reject HTTP, HTTPS, TCP, UDP protocols
	if strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "tcp://") ||
		strings.HasPrefix(lower, "udp://") {
		return "", fmt.Errorf("microservice must communicate strictly over a UNIX domain socket; protocol scheme in %q is prohibited (zero TCP/loopback fallback permitted)", raw)
	}

	// Strictly reject loopback and TCP host:port addresses
	if strings.Contains(lower, "localhost") ||
		strings.Contains(lower, "127.0.0.1") ||
		strings.Contains(lower, "0.0.0.0") ||
		strings.Contains(lower, "[::1]") {
		return "", fmt.Errorf("microservice must communicate strictly over a UNIX domain socket; TCP/loopback address %q is prohibited (zero TCP/loopback fallback permitted)", raw)
	}

	var socketPath string
	if strings.HasPrefix(trimmed, "unix://") {
		socketPath = strings.TrimPrefix(trimmed, "unix://")
	} else {
		socketPath = trimmed
	}
	socketPath = strings.TrimRight(socketPath, "/")

	// If the path looks like a network port (e.g. ":8178" or "host:8178" without a slash or .sock)
	if !strings.Contains(socketPath, "/") && !strings.HasSuffix(socketPath, ".sock") {
		return "", fmt.Errorf("microservice must communicate strictly over a UNIX domain socket; %q does not look like a filesystem socket path (zero TCP/loopback fallback permitted)", raw)
	}

	if !filepath.IsAbs(socketPath) || socketPath == "/" || strings.Contains(socketPath, "://") || strings.IndexByte(socketPath, 0) >= 0 {
		return "", errors.New("socket must be an absolute filesystem path")
	}
	return filepath.Clean(socketPath), nil
}
