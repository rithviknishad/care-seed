package oci

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	cases := map[string]string{
		"postgres:17-alpine":                       "docker.io/library/postgres:17-alpine",
		"docker.io/versity/versitygw":              "docker.io/versity/versitygw:latest",
		"ghcr.io/ohcnetwork/care:latest":           "ghcr.io/ohcnetwork/care:latest",
		"ghcr.io/ohcnetwork/care_fe-build:develop": "ghcr.io/ohcnetwork/care_fe-build:develop",
		"localhost:5000/x/y":                       "localhost:5000/x/y:latest",
		"ghcr.io/a/b@sha256:abc":                   "ghcr.io/a/b@sha256:abc",
		"ghcr.io/a/b:t@sha256:abc":                 "ghcr.io/a/b:t@sha256:abc",
	}
	for in, want := range cases {
		r, err := Parse(in)
		if err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		if r.String() != want {
			t.Errorf("Parse(%q) = %q, want %q", in, r.String(), want)
		}
	}
	r, _ := Parse("postgres:17-alpine")
	if got := r.Pin("sha256:1"); got != "docker.io/library/postgres@sha256:1" {
		t.Errorf("Pin = %s", got)
	}
	if r.host() != "registry-1.docker.io" {
		t.Errorf("host = %s", r.host())
	}
	if _, err := Parse("a/b@md5:x"); err == nil {
		t.Error("md5 digest accepted")
	}
}

// registry starts a registry that answers each request with answer(n), n counting from 1,
// and returns a reference to an image on it and a client that trusts it.
func registry(t *testing.T, answer func(w http.ResponseWriter, n int32)) (string, *Client, *atomic.Int32) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		answer(w, hits.Add(1))
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "https://") + "/x/y:1", &Client{HTTP: srv.Client()}, &hits
}

// Docker Hub's limit on anonymous pulls: two 429s, then the answer. Resolve waits and tries
// again, the second time as long as Retry-After says.
func TestResolveWaitsOutTooManyRequests(t *testing.T) {
	saved := busyWaits
	busyWaits = []time.Duration{10 * time.Millisecond}
	t.Cleanup(func() { busyWaits = saved })

	ref, c, hits := registry(t, func(w http.ResponseWriter, n int32) {
		switch n {
		case 1:
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.Header().Set("Docker-Content-Digest", "sha256:abc")
		}
	})
	start := time.Now()
	d, err := c.Resolve(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	if d != "sha256:abc" {
		t.Errorf("digest = %s", d)
	}
	if n := hits.Load(); n != 3 {
		t.Errorf("%d requests, want 3", n)
	}
	if time.Since(start) < time.Second {
		t.Errorf("did not wait for Retry-After: done in %s", time.Since(start))
	}
}

// A registry that asks for a longer wait than we are willing to give: Resolve gives up at
// once with the registry's answer.
func TestResolveGivesUpOnLongRetryAfter(t *testing.T) {
	ref, c, hits := registry(t, func(w http.ResponseWriter, _ int32) {
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	_, err := c.Resolve(context.Background(), ref)
	if err == nil || !strings.Contains(err.Error(), "answered 429 Too Many Requests") {
		t.Errorf("err = %v", err)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}
