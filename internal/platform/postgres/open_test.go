package postgres

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestTransientDialErrorClassificationAndTimeout(t *testing.T) {
	if !isTransientDialError(&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}) {
		t.Fatal("expected net.OpError to be classified as transient")
	}
	if !isTransientDialError(&net.DNSError{Err: "no such host", Name: "reka-postgres"}) {
		t.Fatal("expected net.DNSError to be classified as transient")
	}
	if isTransientDialError(errors.New("password authentication failed")) {
		t.Fatal("non-network error misclassified as transient")
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_ = listener.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	if _, err := OpenContext(ctx, "postgres://reka:secret@"+addr+"/reka?sslmode=disable", nil); err == nil {
		t.Fatal("expected closed port connection to fail")
	}
}
