package config

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"sort"
	"strings"

	"github.com/rithviknishad/care-seed/internal/files"
	"github.com/rithviknishad/care-seed/internal/paths"
)

// Database names. The user owns the database; the password is a secret.
const (
	DBName = "care"
	DBUser = "care"
)

// Secrets are the values in /etc/care/secrets.env. The containers read the file with
// EnvironmentFile=, so each line is a variable that Care, PostgreSQL or versitygw reads.
type Secrets map[string]string

// LoadSecrets reads the secrets file; a missing file gives an empty set.
func LoadSecrets() (Secrets, error) {
	s := Secrets{}
	b, err := os.ReadFile(paths.P(paths.Secrets))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok {
			s[k] = v
		}
	}
	return s, sc.Err()
}

// Ensure fills in every missing secret and reports whether it added any. Existing values are
// kept: changing the database password or the JWKS would lock Care out of its own data.
func (s Secrets) Ensure() (bool, error) {
	added := false
	set := func(k string, gen func() (string, error)) error {
		if s[k] != "" {
			return nil
		}
		v, err := gen()
		if err != nil {
			return fmt.Errorf("cannot generate %s: %w", k, err)
		}
		s[k], added = v, true
		return nil
	}
	steps := []struct {
		k   string
		gen func() (string, error)
	}{
		{"DJANGO_SECRET_KEY", func() (string, error) { return token(32) }},
		{"JWKS_BASE64", GenerateJWKS},
		{"POSTGRES_PASSWORD", func() (string, error) { return token(24) }},
		{"BUCKET_KEY", func() (string, error) { return token(12) }},
		{"BUCKET_SECRET", func() (string, error) { return token(24) }},
	}
	for _, st := range steps {
		if err := set(st.k, st.gen); err != nil {
			return false, err
		}
	}
	// Derived values: always rewritten from the ones above.
	derived := map[string]string{
		"DATABASE_URL":    fmt.Sprintf("postgres://%s:%s@care-db:5432/%s", DBUser, s["POSTGRES_PASSWORD"], DBName),
		"ROOT_ACCESS_KEY": s["BUCKET_KEY"],
		"ROOT_SECRET_KEY": s["BUCKET_SECRET"],
	}
	for k, v := range derived {
		if s[k] != v {
			s[k], added = v, true
		}
	}
	return added, nil
}

// Save writes the secrets file with mode 0600.
func (s Secrets) Save() error {
	keys := make([]string, 0, len(s))
	for k := range s {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# CARE Seed secrets. Generated at install; keep this file private (0600).\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%s\n", k, s[k])
	}
	_, err := files.Write(paths.P(paths.Secrets), []byte(b.String()), 0o600)
	return err
}

// token returns n random bytes as hex. Hex keeps every value safe in env files and URLs.
func token(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// GenerateJWKS returns a base64 JWK set with one RSA 2048 private key, the shape of
// care.utils.jwks.generate_jwk.generate_encoded_jwks upstream; kid is the RFC 7638 thumbprint.
func GenerateJWKS() (string, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", err
	}
	key.Precompute()
	b64 := func(n *big.Int) string { return base64.RawURLEncoding.EncodeToString(n.Bytes()) }
	e, n := b64(big.NewInt(int64(key.E))), b64(key.N)
	thumb, _ := json.Marshal(struct {
		E   string `json:"e"`
		Kty string `json:"kty"`
		N   string `json:"n"`
	}{e, "RSA", n})
	sum := sha256.Sum256(thumb)
	jwk := map[string]string{
		"n": n, "e": e, "d": b64(key.D),
		"p": b64(key.Primes[0]), "q": b64(key.Primes[1]),
		"dp": b64(key.Precomputed.Dp), "dq": b64(key.Precomputed.Dq), "qi": b64(key.Precomputed.Qinv),
		"kty": "RSA", "kid": base64.RawURLEncoding.EncodeToString(sum[:]), "alg": "RS256",
	}
	doc, err := json.Marshal(map[string]any{"keys": []any{jwk}})
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(doc), nil
}
