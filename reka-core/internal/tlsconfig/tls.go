package tlsconfig

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
)

// TLSInfo encapsulates the active server TLS configuration, the PEM-encoded X.509
// certificate, and the computed SubjectPublicKeyInfo (SPKI) fingerprint.
type TLSInfo struct {
	// Config provides standard crypto/tls server parameters requiring TLS 1.2 minimum.
	Config *tls.Config

	// CertPEM contains raw PEM bytes of the active certificate.
	CertPEM []byte

	// SPKIPin contains the stable public key pin in "sha256/<base64url>" format.
	SPKIPin string
}

// LoadTLS loads an operator-managed certificate for stable hosted HTTPS endpoints.
func LoadTLS(certPath, keyPath string) (*TLSInfo, error) {
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, fmt.Errorf("load TLS certificate: %w", err)
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return nil, err
	}
	pin, err := ComputeSPKIPin(leaf.PublicKey)
	if err != nil {
		return nil, err
	}
	pem, err := os.ReadFile(certPath)
	if err != nil {
		return nil, err
	}
	return &TLSInfo{Config: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}, CertPEM: pem, SPKIPin: pin}, nil
}
