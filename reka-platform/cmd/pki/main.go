// pki creates a private deployment CA and distinct workload identities offline.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

func serial() *big.Int {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		panic(err)
	}
	return n
}
func write(path, kind string, data []byte) error {
	return os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: data}), 0600)
}
func run() error {
	dir := flag.String("out", ".secrets/pki", "protected PKI directory")
	renew := flag.Bool("renew", false, "renew workloads using existing CA")
	flag.Parse()
	if err := os.MkdirAll(*dir, 0700); err != nil {
		return err
	}
	if err := os.Chmod(*dir, 0700); err != nil {
		return err
	}
	var ca *x509.Certificate
	var key *ecdsa.PrivateKey
	if *renew {
		b, err := os.ReadFile(filepath.Join(*dir, "ca.key"))
		if err != nil {
			return err
		}
		block, _ := pem.Decode(b)
		if block == nil {
			return errors.New("invalid CA key")
		}
		k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return err
		}
		var ok bool
		key, ok = k.(*ecdsa.PrivateKey)
		if !ok {
			return errors.New("invalid CA key")
		}
		b, err = os.ReadFile(filepath.Join(*dir, "ca.crt"))
		if err != nil {
			return err
		}
		block, _ = pem.Decode(b)
		if block == nil {
			return errors.New("invalid CA")
		}
		ca, err = x509.ParseCertificate(block.Bytes)
		if err != nil {
			return err
		}
	} else {
		if _, err := os.Stat(filepath.Join(*dir, "ca.key")); err == nil {
			return errors.New("CA exists; use --renew")
		}
		var err error
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return err
		}
		ca = &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: "Reka private deployment CA"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(10, 0, 0), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
		der, err := x509.CreateCertificate(rand.Reader, ca, ca, &key.PublicKey, key)
		if err != nil {
			return err
		}
		if err = write(filepath.Join(*dir, "ca.crt"), "CERTIFICATE", der); err != nil {
			return err
		}
		k, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return err
		}
		if err = write(filepath.Join(*dir, "ca.key"), "PRIVATE KEY", k); err != nil {
			return err
		}
		ca, err = x509.ParseCertificate(der)
		if err != nil {
			return err
		}
	}
	for _, role := range []string{"core", "llm", "whisper", "commerce", "operator", "postgres", "telemetry"} {
		d := filepath.Join(*dir, role)
		if err := os.MkdirAll(d, 0700); err != nil {
			return err
		}
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return err
		}
		u, _ := url.Parse("spiffe://reka/" + role)
		c := &x509.Certificate{SerialNumber: serial(), Subject: pkix.Name{CommonName: "reka-" + role}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(0, 3, 0), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth}, URIs: []*url.URL{u}, DNSNames: []string{"localhost", "reka-" + role, "reka-" + role + ".reka", "reka-" + role + ".reka.svc", "reka-" + role + ".reka.svc.cluster.local"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}}
		if role == "postgres" {
			c.IPAddresses = append(c.IPAddresses, net.ParseIP("10.10.0.1"))
		}
		der, err := x509.CreateCertificate(rand.Reader, c, ca, &k.PublicKey, key)
		if err != nil {
			return err
		}
		if err = write(filepath.Join(d, "tls.crt"), "CERTIFICATE", der); err != nil {
			return err
		}
		kb, err := x509.MarshalPKCS8PrivateKey(k)
		if err != nil {
			return err
		}
		if err = write(filepath.Join(d, "tls.key"), "PRIVATE KEY", kb); err != nil {
			return err
		}
	}
	return nil
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
