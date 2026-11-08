package tlsconfig

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
)

// TLSInfo holds the active server TLS configuration and its public key pin.
type TLSInfo struct {
	// Config provides standard crypto/tls server parameters requiring TLS 1.2 minimum.
	Config *tls.Config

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
	config := &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		renewed, err := tls.LoadX509KeyPair(certPath, keyPath)
		if err != nil {
			return nil, err
		}
		currentPin, err := ComputeSPKIPin(renewed.Leaf.PublicKey)
		if err != nil {
			return nil, err
		}
		if currentPin != pin {
			return nil, fmt.Errorf("HTTPS key changed; restart required to publish its new pin")
		}
		return &renewed, nil
	}}
	return &TLSInfo{Config: config, SPKIPin: pin}, nil
}
