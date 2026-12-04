package oci

import "testing"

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
