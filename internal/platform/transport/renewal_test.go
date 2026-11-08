package transport_test

import (
	"context"
	"crypto/tls"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/platform/transport"
	"github.com/aleemkin/reka/internal/platform/transport/testkit"
)

func TestTLSReloadsLeafCertificatesWithoutChangingCapturedIdentityPaths(t *testing.T) {
	pki := testkit.New(t)
	pki.Role("core")
	originalCert, originalKey := os.Getenv("RPC_CERT_FILE"), os.Getenv("RPC_KEY_FILE")
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	copyFile := func(dst, src string) {
		t.Helper()
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(dst, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	copyFile(certPath, originalCert)
	copyFile(keyPath, originalKey)
	t.Setenv("RPC_CERT_FILE", certPath)
	t.Setenv("RPC_KEY_FILE", keyPath)
	server, err := transport.TLSFromEnv(true)
	if err != nil {
		t.Fatal(err)
	}
	pki.Role("operator")
	client, err := transport.TLSFromEnv(false)
	if err != nil {
		t.Fatal(err)
	}
	client.ServerName = "localhost"
	handshake := func(want string) {
		t.Helper()
		a, b := net.Pipe()
		defer a.Close()
		defer b.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		s, c := tls.Server(a, server), tls.Client(b, client)
		done := make(chan error, 1)
		go func() { done <- s.HandshakeContext(ctx) }()
		if err := c.HandshakeContext(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if got := c.ConnectionState().PeerCertificates[0].URIs[0].String(); got != "spiffe://reka/"+want {
			t.Fatal("stale server leaf", got)
		}
		if got := s.ConnectionState().PeerCertificates[0].URIs[0].String(); got != "spiffe://reka/operator" {
			t.Fatal("client captured wrong identity", got)
		}
	}
	handshake("core")
	pki.Role("inference")
	copyFile(certPath, os.Getenv("RPC_CERT_FILE"))
	copyFile(keyPath, os.Getenv("RPC_KEY_FILE"))
	handshake("inference")
}
