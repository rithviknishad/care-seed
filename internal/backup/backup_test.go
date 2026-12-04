package backup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func fake(t *testing.T, dir, name string, created time.Time) {
	d := filepath.Join(dir, name)
	os.MkdirAll(d, 0o700)
	os.WriteFile(filepath.Join(d, "db.dump"), []byte("x"), 0o600)
	b, _ := json.Marshal(Manifest{Version: 1, Created: created})
	os.WriteFile(filepath.Join(d, "manifest.json"), b, 0o600)
}

func TestListAndPrune(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	fake(t, dir, "20261201-020000", now.Add(-72*time.Hour))
	fake(t, dir, "20261202-020000", now.Add(-48*time.Hour))
	fake(t, dir, "20261203-020000-pre-update", now.Add(-24*time.Hour))
	os.MkdirAll(filepath.Join(dir, ".20261204-020000.partial"), 0o700)
	os.MkdirAll(filepath.Join(dir, "not-a-backup"), 0o700)

	all, err := List(dir)
	if err != nil || len(all) != 3 || filepath.Base(all[0].Dir) != "20261203-020000-pre-update" {
		t.Fatalf("List: %v %+v", err, all)
	}
	removed, err := Prune(dir, 2)
	if err != nil || len(removed) != 1 || filepath.Base(removed[0]) != "20261201-020000" {
		t.Fatalf("Prune: %v %v", err, removed)
	}
	if _, err := os.Stat(filepath.Join(dir, ".20261204-020000.partial")); !os.IsNotExist(err) {
		t.Fatal("partial backup left behind")
	}
	if _, err := os.Stat(filepath.Join(dir, "not-a-backup")); err != nil {
		t.Fatal("Prune removed a directory it does not own")
	}
}
