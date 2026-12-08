package box

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A podman that fails twice, then pulls: pull runs it three times and succeeds.
func TestPullTriesAgain(t *testing.T) {
	saved := pullWaits
	pullWaits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	t.Cleanup(func() { pullWaits = saved })

	dir := t.TempDir()
	count := filepath.Join(dir, "count")
	script := "#!/bin/sh\necho x >> " + count + "\n[ $(wc -l < " + count + ") -ge 3 ]\n"
	if err := os.WriteFile(filepath.Join(dir, "podman"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	var logged []string
	b := &Box{Log: func(f string, a ...any) { logged = append(logged, f) }}
	if err := b.pull(context.Background(), "pull", "-q", "x"); err != nil {
		t.Fatal(err)
	}
	runs, _ := os.ReadFile(count)
	if n := strings.Count(string(runs), "x"); n != 3 {
		t.Errorf("podman ran %d times, want 3", n)
	}
	if len(logged) != 2 {
		t.Errorf("logged %q, want two retries", logged)
	}
}
