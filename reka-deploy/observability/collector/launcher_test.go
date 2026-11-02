package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestConfiguredSocketAllowsProtectedPodSubdirectory(t *testing.T) {
	t.Setenv("OTEL_SOCKET", "/run/reka/uds/otel.sock")
	path, err := configuredSocket()
	if err != nil || path != "/run/reka/uds/otel.sock" {
		t.Fatalf("configured socket = %q, %v", path, err)
	}
	for _, value := range []string{"", "otel.sock", "tcp://localhost:4318", "/run/reka/../otel.sock"} {
		t.Setenv("OTEL_SOCKET", value)
		if _, err := configuredSocket(); err == nil {
			t.Fatalf("accepted invalid socket %q", value)
		}
	}
}

func TestPrepareSocketProtectsActiveAndNonSocketPaths(t *testing.T) {
	directory := t.TempDir()
	if err := os.Chmod(directory, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "otel.sock")
	if err := os.WriteFile(path, []byte("operator data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepareSocket(path); err == nil {
		t.Fatal("non-socket replaced")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	listener.SetUnlinkOnClose(false)
	if err := prepareSocket(path); err == nil {
		t.Fatal("active socket removed")
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := prepareSocket(path); err != nil {
		t.Fatalf("verified stale socket could not be recovered: %v", err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("stale socket remains: %v", err)
	}
}
