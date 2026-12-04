// Package pki makes the box's root certificate authority. Caddy signs the HTTPS certificates
// with it (Caddy's pki app); staff devices trust it once.
//
// The root is name-constrained: it can only vouch for local names and private addresses, so a
// device that trusts it is not exposed for any public site, even if the key leaked.
package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"strings"
	"time"

	"github.com/rithviknishad/care-seed/internal/files"
	"github.com/rithviknishad/care-seed/internal/paths"
)

// Names a root may vouch for. A constraint "local" covers "x.local" (RFC 5280 §4.2.1.10).
var permittedDNS = []string{"local", "localhost", "home.arpa", "internal", "lan"}

// Private, loopback, link-local and CGNAT ranges.
var permittedIPs = []string{
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16", "127.0.0.0/8",
	"fc00::/7", "fe80::/10", "::1/128",
}

// Lifetime of the root. Devices trust it once, so it lives long.
const Lifetime = 20 * 365 * 24 * time.Hour

// Ensure makes the root if it is missing and returns its certificate.
func Ensure(host string) (*x509.Certificate, error) {
	if c, err := Load(); err == nil {
		return c, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, err
	}
	var ranges []*net.IPNet
	for _, s := range permittedIPs {
		_, n, _ := net.ParseCIDR(s)
		ranges = append(ranges, n)
	}
	now := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			// The name every device shows in its trust settings: Care's, not the project's.
			CommonName:   "Care · " + host,
			Organization: []string{"Care on " + host},
		},
		NotBefore:                   now,
		NotAfter:                    now.Add(Lifetime),
		IsCA:                        true,
		BasicConstraintsValid:       true,
		MaxPathLen:                  1,
		KeyUsage:                    x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         permittedDNS,
		PermittedIPRanges:           ranges,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	kder, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	if _, err := files.Write(paths.P(paths.CAKey), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kder}), 0o600); err != nil {
		return nil, err
	}
	if _, err := files.Write(paths.P(paths.CACert), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return nil, err
	}
	return x509.ParseCertificate(der)
}

// Load reads the root certificate.
func Load() (*x509.Certificate, error) {
	b, err := os.ReadFile(paths.P(paths.CACert))
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(paths.P(paths.CAKey)); err != nil {
		return nil, err
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		return nil, fmt.Errorf("%s: not PEM", paths.CACert)
	}
	return x509.ParseCertificate(blk.Bytes)
}

// Fingerprint is the SHA-256 of the certificate, in the colon form OSes show.
func Fingerprint(c *x509.Certificate) string {
	sum := sha256.Sum256(c.Raw)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// DER returns the certificate in DER form, the format phones import most easily.
func DER(c *x509.Certificate) []byte { return c.Raw }
