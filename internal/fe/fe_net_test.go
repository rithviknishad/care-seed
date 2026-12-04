package fe

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rithviknishad/care-seed/internal/oci"
	"github.com/rithviknishad/care-seed/internal/paths"
)

// TestFetchUpstream downloads the real bundle. It needs the network: SEED_NET_TESTS=1.
func TestFetchUpstream(t *testing.T) {
	if os.Getenv("SEED_NET_TESTS") == "" {
		t.Skip("set SEED_NET_TESTS=1 to download from ghcr.io")
	}
	paths.Root = t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	c := &oci.Client{}
	ref := "ghcr.io/ohcnetwork/care_fe-build:develop"
	d, err := c.Resolve(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	if err := Fetch(ctx, c, ref, d); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteRuntimeEnv(d, map[string]any{"REACT_ENABLED_APPS": ""}); err != nil {
		t.Fatal(err)
	}
	if err := Switch(d); err != nil {
		t.Fatal(err)
	}
	if Current() != d {
		t.Fatalf("current = %s, want %s", Current(), d)
	}
	js, err := os.ReadFile(filepath.Join(paths.P(paths.FE), "current", "runtime-env.js"))
	if err != nil || !strings.Contains(string(js), `"REACT_CARE_API_URL": ""`) {
		t.Fatalf("runtime-env.js: %v\n%s", err, js)
	}
	for _, name := range []string{"index.html", "assets", "build-meta.json"} {
		if _, err := os.Stat(filepath.Join(Dir(d), name)); err != nil {
			t.Errorf("bundle has no %s: %v", name, err)
		}
	}
	t.Logf("bundle %s ok", d)
}
