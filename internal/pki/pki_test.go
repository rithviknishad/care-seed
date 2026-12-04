package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"testing"
	"time"

	"github.com/rithviknishad/care-seed/internal/paths"
)

// A root made by Ensure vouches for local names and private IPs, and for nothing public.
func TestNameConstraints(t *testing.T) {
	paths.Root = t.TempDir()
	defer func() { paths.Root = "" }()
	root, err := Ensure("box")
	if err != nil {
		t.Fatal(err)
	}
	again, err := Ensure("box")
	if err != nil || !again.Equal(root) {
		t.Fatal("Ensure made a second root")
	}
	kb, _ := os.ReadFile(paths.P(paths.CAKey))
	blk, _ := pem.Decode(kb)
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(root)
	leaf := func(dns string, ip string) *x509.Certificate {
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		tmpl := &x509.Certificate{
			SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: dns},
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		}
		if dns != "" {
			tmpl.DNSNames = []string{dns}
		}
		if ip != "" {
			tmpl.IPAddresses = []net.IP{net.ParseIP(ip)}
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, root, &key.PublicKey, k)
		if err != nil {
			t.Fatal(err)
		}
		c, _ := x509.ParseCertificate(der)
		return c
	}
	ok := func(c *x509.Certificate) bool {
		_, err := c.Verify(x509.VerifyOptions{Roots: pool})
		return err == nil
	}
	for _, good := range []*x509.Certificate{leaf("box.local", ""), leaf("localhost", ""), leaf("", "192.168.1.20"), leaf("", "10.1.2.3")} {
		if !ok(good) {
			t.Errorf("%v %v rejected", good.DNSNames, good.IPAddresses)
		}
	}
	for _, bad := range []*x509.Certificate{leaf("example.com", ""), leaf("bank.local.example.com", ""), leaf("", "8.8.8.8")} {
		if ok(bad) {
			t.Errorf("%v %v accepted", bad.DNSNames, bad.IPAddresses)
		}
	}
}
