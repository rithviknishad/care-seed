// Package oci reads public OCI registries: it resolves a tag to a digest and downloads blobs.
// Anonymous pulls only, which is what ghcr.io and Docker Hub give public images.
package oci

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Ref is a parsed image reference.
type Ref struct {
	Registry string // ghcr.io, docker.io
	Repo     string // ohcnetwork/care, library/postgres
	Tag      string
	Digest   string // sha256:…
}

// Parse reads references like ghcr.io/ohcnetwork/care:latest, postgres:17-alpine or
// docker.io/versity/versitygw@sha256:….
func Parse(s string) (Ref, error) {
	var r Ref
	rest := s
	if i := strings.Index(rest, "@"); i >= 0 {
		r.Digest, rest = rest[i+1:], rest[:i]
		if !strings.HasPrefix(r.Digest, "sha256:") {
			return r, fmt.Errorf("%s: only sha256 digests are supported", s)
		}
	}
	if i := strings.LastIndex(rest, ":"); i >= 0 && !strings.Contains(rest[i:], "/") {
		r.Tag, rest = rest[i+1:], rest[:i]
	}
	first, after, ok := strings.Cut(rest, "/")
	if ok && (strings.ContainsAny(first, ".:") || first == "localhost") {
		r.Registry, r.Repo = first, after
	} else {
		r.Registry, r.Repo = "docker.io", rest
	}
	if r.Registry == "docker.io" && !strings.Contains(r.Repo, "/") {
		r.Repo = "library/" + r.Repo
	}
	if r.Tag == "" && r.Digest == "" {
		r.Tag = "latest"
	}
	if r.Repo == "" {
		return r, fmt.Errorf("%q is not an image reference", s)
	}
	return r, nil
}

// Name is registry/repo, without tag or digest.
func (r Ref) Name() string { return r.Registry + "/" + r.Repo }

// String is the full reference.
func (r Ref) String() string {
	s := r.Name()
	if r.Tag != "" {
		s += ":" + r.Tag
	}
	if r.Digest != "" {
		s += "@" + r.Digest
	}
	return s
}

// Pin returns the reference fixed to digest: registry/repo@digest.
func (r Ref) Pin(digest string) string { return r.Name() + "@" + digest }

func (r Ref) host() string {
	if r.Registry == "docker.io" {
		return "registry-1.docker.io"
	}
	return r.Registry
}

func (r Ref) reference() string {
	if r.Digest != "" {
		return r.Digest
	}
	return r.Tag
}

// Client talks to registries. The zero value is ready to use.
type Client struct {
	HTTP   *http.Client
	mu     sync.Mutex
	tokens map[string]string // repo name → bearer token
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 10 * time.Minute}
}

// Media types of manifests and indexes CARE Seed accepts.
const (
	MediaOCIIndex    = "application/vnd.oci.image.index.v1+json"
	MediaOCIManifest = "application/vnd.oci.image.manifest.v1+json"
	MediaDockerList  = "application/vnd.docker.distribution.manifest.list.v2+json"
	MediaDockerV2    = "application/vnd.docker.distribution.manifest.v2+json"
)

var accept = strings.Join([]string{MediaOCIIndex, MediaDockerList, MediaOCIManifest, MediaDockerV2}, ", ")

// Resolve returns the digest a tag points to now (for a multi-arch image: the index digest).
func (c *Client) Resolve(ctx context.Context, ref string) (string, error) {
	r, err := Parse(ref)
	if err != nil {
		return "", err
	}
	if r.Digest != "" {
		return r.Digest, nil
	}
	url := fmt.Sprintf("https://%s/v2/%s/manifests/%s", r.host(), r.Repo, r.reference())
	resp, err := c.do(ctx, r, http.MethodHead, url, accept)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if d := resp.Header.Get("Docker-Content-Digest"); strings.HasPrefix(d, "sha256:") {
		return d, nil
	}
	// Some registries leave the header out of HEAD answers: hash the manifest instead.
	_, _, d, err := c.Manifest(ctx, ref)
	return d, err
}

// Manifest returns the manifest of ref, its media type and its digest.
func (c *Client) Manifest(ctx context.Context, ref string) ([]byte, string, string, error) {
	r, err := Parse(ref)
	if err != nil {
		return nil, "", "", err
	}
	url := fmt.Sprintf("https://%s/v2/%s/manifests/%s", r.host(), r.Repo, r.reference())
	resp, err := c.do(ctx, r, http.MethodGet, url, accept)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, "", "", err
	}
	sum := sha256.Sum256(b)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	if r.Digest != "" && r.Digest != digest {
		return nil, "", "", fmt.Errorf("%s: the registry sent a manifest with digest %s", ref, digest)
	}
	return b, resp.Header.Get("Content-Type"), digest, nil
}

// Descriptor is an entry of a manifest's layers or an index's manifests.
type Descriptor struct {
	MediaType string            `json:"mediaType"`
	Digest    string            `json:"digest"`
	Size      int64             `json:"size"`
	Platform  *Platform         `json:"platform,omitempty"`
	Annots    map[string]string `json:"annotations,omitempty"`
}

type Platform struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
}

// ManifestDoc covers both image manifests and indexes.
type ManifestDoc struct {
	MediaType    string            `json:"mediaType"`
	ArtifactType string            `json:"artifactType"`
	Layers       []Descriptor      `json:"layers"`
	Manifests    []Descriptor      `json:"manifests"`
	Annots       map[string]string `json:"annotations"`
}

// Blob opens a blob of ref's repository. The caller checks the digest while reading (Verify).
func (c *Client) Blob(ctx context.Context, ref, digest string) (io.ReadCloser, error) {
	r, err := Parse(ref)
	if err != nil {
		return nil, err
	}
	url := fmt.Sprintf("https://%s/v2/%s/blobs/%s", r.host(), r.Repo, digest)
	resp, err := c.do(ctx, r, http.MethodGet, url, "")
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// Verify wraps rd so that reading it to the end fails unless the content has the digest.
func Verify(rd io.Reader, digest string) io.Reader {
	return &verifier{r: rd, h: sha256.New(), want: strings.TrimPrefix(digest, "sha256:")}
}

type verifier struct {
	r io.Reader
	h interface {
		Write([]byte) (int, error)
		Sum([]byte) []byte
	}
	want string
}

func (v *verifier) Read(p []byte) (int, error) {
	n, err := v.r.Read(p)
	v.h.Write(p[:n])
	if err == io.EOF && hex.EncodeToString(v.h.Sum(nil)) != v.want {
		return n, fmt.Errorf("the download does not match digest sha256:%s", v.want)
	}
	return n, err
}

// Waits between tries of a request. Network errors and 5xx answers get a few short waits:
// clinic networks and registries both have bad minutes. 429 Too Many Requests (Docker Hub's
// limit on anonymous pulls) and 503 Service Unavailable mean the registry wants us to slow
// down: we wait as long as its Retry-After says, or else 5 s, 15 s, 45 s and 45 s again, and
// give up once the next wait would take us past busyFor.
var (
	shortWaits = []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second}
	busyWaits  = []time.Duration{5 * time.Second, 15 * time.Second, 45 * time.Second}
	busyFor    = 2 * time.Minute
)

// do sends a request, logging in once on a 401 and trying again after network errors, 429
// and 5xx answers (see the waits above).
func (c *Client) do(ctx context.Context, r Ref, method, url, accept string) (*http.Response, error) {
	giveUp := time.Now().Add(busyFor)
	var resp *http.Response
	var err error
	for try := 0; ; try++ {
		resp, err = c.once(ctx, r, method, url, accept)
		wait, again := retryWait(try, resp, err)
		if !again || ctx.Err() != nil || time.Now().Add(wait).After(giveUp) {
			break
		}
		if resp != nil {
			resp.Body.Close()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		resp.Body.Close()
		return nil, fmt.Errorf("%s: %s answered %s", r.String(), r.host(), resp.Status)
	}
	return resp, nil
}

// retryWait says whether a request is worth trying again after this answer, and how long to
// wait first.
func retryWait(try int, resp *http.Response, err error) (time.Duration, bool) {
	if err == nil && (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable) {
		if d, ok := retryAfter(resp.Header.Get("Retry-After")); ok {
			return d, true
		}
		return busyWaits[min(try, len(busyWaits)-1)], true
	}
	if (err != nil || resp.StatusCode >= 500) && try < len(shortWaits) {
		return shortWaits[try], true
	}
	return 0, false
}

// retryAfter reads a Retry-After header, which gives either seconds or a date. It waits at
// least a second, so that "Retry-After: 0" does not make us ask again and again at once.
func retryAfter(h string) (time.Duration, bool) {
	if s, err := strconv.Atoi(strings.TrimSpace(h)); err == nil && s >= 0 {
		return max(time.Duration(s)*time.Second, time.Second), true
	}
	if t, err := http.ParseTime(h); err == nil {
		return max(time.Until(t), time.Second), true
	}
	return 0, false
}

func (c *Client) once(ctx context.Context, r Ref, method, url, accept string) (*http.Response, error) {
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, url, nil)
		if err != nil {
			return nil, err
		}
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		req.Header.Set("User-Agent", "care-seed")
		c.mu.Lock()
		tok := c.tokens[r.Name()]
		c.mu.Unlock()
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := c.http().Do(req)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", r.Name(), err)
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			challenge := resp.Header.Get("WWW-Authenticate")
			resp.Body.Close()
			if err := c.login(ctx, r, challenge); err != nil {
				return nil, err
			}
			continue
		}
		return resp, nil
	}
	return nil, fmt.Errorf("%s: the registry refused an anonymous pull", r.String())
}

var challengeRe = regexp.MustCompile(`(\w+)="([^"]*)"`)

// login gets an anonymous pull token from the realm in a Bearer challenge.
func (c *Client) login(ctx context.Context, r Ref, challenge string) error {
	if !strings.HasPrefix(strings.ToLower(challenge), "bearer ") {
		return fmt.Errorf("%s: the registry wants %q, not an anonymous token", r.Name(), challenge)
	}
	p := map[string]string{}
	for _, m := range challengeRe.FindAllStringSubmatch(challenge, -1) {
		p[m[1]] = m[2]
	}
	if p["realm"] == "" {
		return fmt.Errorf("%s: no realm in %q", r.Name(), challenge)
	}
	scope := p["scope"]
	if scope == "" {
		scope = "repository:" + r.Repo + ":pull"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p["realm"], nil)
	if err != nil {
		return err
	}
	q := req.URL.Query()
	if p["service"] != "" {
		q.Set("service", p["service"])
	}
	q.Set("scope", scope)
	req.URL.RawQuery = q.Encode()
	resp, err := c.http().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: token request answered %s", r.Name(), resp.Status)
	}
	var t struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&t); err != nil {
		return err
	}
	if t.Token == "" {
		t.Token = t.AccessToken
	}
	c.mu.Lock()
	if c.tokens == nil {
		c.tokens = map[string]string{}
	}
	c.tokens[r.Name()] = t.Token
	c.mu.Unlock()
	return nil
}
