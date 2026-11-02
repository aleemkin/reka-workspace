// The launcher gives Collector's native AF_UNIX listener protected permissions
// and recovers only an inode-verified, connection-refused stale socket.
package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const collectorSocket = "/run/reka/otel.sock"

func configuredSocket() (string, error) {
	path, present := os.LookupEnv("OTEL_SOCKET")
	if !present {
		return collectorSocket, nil
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.Contains(path, "://") {
		return "", errors.New("OTEL_SOCKET must be a clean absolute native Unix socket path")
	}
	return path, nil
}

func prepareSocket(path string) error {
	parent, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return err
	}
	if !parent.IsDir() || parent.Mode().Perm()&0007 != 0 {
		return fmt.Errorf("collector runtime directory must deny other users")
	}
	before, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if before.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("refusing to replace a non-socket collector path")
	}
	connection, err := net.DialTimeout("unix", path, 250*time.Millisecond)
	if err == nil {
		connection.Close()
		return fmt.Errorf("collector socket is active")
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("unable to establish that collector socket is stale: %w", err)
	}
	after, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(before, after) || after.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("collector socket changed during stale-socket check")
	}
	return os.Remove(path)
}

func main() {
	path, err := configuredSocket()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0770); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := prepareSocket(path); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	syscall.Umask(0117) // AF_UNIX sockets are created as 0660, never world-accessible.
	args := append([]string{"/otelcol-contrib"}, os.Args[1:]...)
	if err := syscall.Exec(args[0], args, os.Environ()); err != nil {
		fmt.Fprintln(os.Stderr, "starting collector:", err)
		os.Exit(1)
	}
}
