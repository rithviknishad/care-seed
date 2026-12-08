package fe

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rithviknishad/care-seed/internal/paths"
)

func tgz(t *testing.T, names ...string) []byte {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for _, n := range names {
		body := []byte("x")
		tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write(body)
	}
	tw.Close()
	gz.Close()
	return b.Bytes()
}

func TestUntarRejectsEscapes(t *testing.T) {
	for _, bad := range []string{"../x", "/etc/passwd", "a/../../x"} {
		if err := untar(bytes.NewReader(tgz(t, bad)), t.TempDir()); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	dir := t.TempDir()
	if err := untar(bytes.NewReader(tgz(t, "./index.html", "assets/a.js")), dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "assets", "a.js")); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeEnvSwitchPrune(t *testing.T) {
	paths.Root = t.TempDir()
	defer func() { paths.Root = "" }()
	for _, d := range []string{"sha256:aa", "sha256:bb", "sha256:cc"} {
		os.MkdirAll(Dir(d), 0o755)
		os.WriteFile(filepath.Join(Dir(d), "index.html"), []byte("<html>"), 0o644)
	}
	if _, err := WriteRuntimeEnv("sha256:bb", map[string]any{"REACT_ENABLED_APPS": "a/b@/plugs/x", "REACT_CARE_API_URL": "https://x"}); err != nil {
		t.Fatal(err)
	}
	js, _ := os.ReadFile(filepath.Join(Dir("sha256:bb"), "runtime-env.js"))
	if !strings.Contains(string(js), `"REACT_ENABLED_APPS": "a/b@/plugs/x"`) || !strings.Contains(string(js), `"REACT_CARE_API_URL": "https://x"`) {
		t.Fatalf("runtime-env.js:\n%s", js)
	}
	if err := Switch("sha256:bb"); err != nil || Current() != "sha256:bb" {
		t.Fatal(err, Current())
	}
	if err := Switch("sha256:zz"); err == nil {
		t.Fatal("switched to a missing bundle")
	}
	if err := Prune("sha256:bb", "sha256:cc"); err != nil {
		t.Fatal(err)
	}
	if Have("sha256:aa") || !Have("sha256:bb") || !Have("sha256:cc") || Current() != "sha256:bb" {
		t.Fatal("prune removed the wrong bundles")
	}
}

// The first start of an image takes the web app from the image's copy: no registry, no network.
func TestFetchFromSeed(t *testing.T) {
	paths.Root = t.TempDir()
	defer func() { paths.Root = "" }()
	const digest = "sha256:abc123"
	seed := SeedDir(digest)
	if err := os.MkdirAll(filepath.Join(seed, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(seed, "index.html"), []byte("<html>"), 0o644)
	os.WriteFile(filepath.Join(seed, "assets", "app.js"), []byte("js"), 0o644)
	// A nil client: any download would fail.
	if err := Fetch(t.Context(), nil, "ghcr.io/ohcnetwork/care_fe-build:develop", digest); err != nil {
		t.Fatal(err)
	}
	if !Have(digest) {
		t.Fatal("the bundle is not in place")
	}
	if b, _ := os.ReadFile(filepath.Join(Dir(digest), "assets", "app.js")); string(b) != "js" {
		t.Errorf("assets/app.js = %q", b)
	}
}
