package tlsconfig_test

import (
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"os"
	"testing"

	"github.com/aleemkin/reka/internal/core/tlsconfig"
	"github.com/aleemkin/reka/internal/platform/transport/testkit"
)

func TestHTTPSRenewalPreservesPublishedPin(t *testing.T) {
	pki := testkit.New(t)
	pki.Role("core")
	certPath, keyPath := os.Getenv("RPC_CERT_FILE"), os.Getenv("RPC_KEY_FILE")
	info, err := tlsconfig.LoadTLS(certPath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	original, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(original.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	leaf.SerialNumber = new(big.Int).Add(leaf.SerialNumber, big.NewInt(100))
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, leaf.PublicKey, original.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	renewed, err := info.Config.GetCertificate(nil)
	if err != nil {
		t.Fatal(err)
	}
	current, err := x509.ParseCertificate(renewed.Certificate[0])
	if err != nil || current.SerialNumber.Cmp(leaf.SerialNumber) != 0 {
		t.Fatal("renewed certificate was not loaded", err)
	}
	pin, err := tlsconfig.ComputeSPKIPin(current.PublicKey)
	if err != nil || pin != info.SPKIPin {
		t.Fatal("renewal changed public pin", err)
	}
	pki.Role("inference")
	for dst, src := range map[string]string{certPath: os.Getenv("RPC_CERT_FILE"), keyPath: os.Getenv("RPC_KEY_FILE")} {
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(dst, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = info.Config.GetCertificate(nil); err == nil {
		t.Fatal("rotated key silently invalidated advertised pin")
	}
}
