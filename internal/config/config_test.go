package config

import (
	"os"
	"strings"
	"testing"

	"github.com/rithviknishad/care-seed/internal/paths"
)

func TestLoadDefaultsAndOverride(t *testing.T) {
	paths.Root = t.TempDir()
	defer func() { paths.Root = "" }()
	c, err := Load()
	if err != nil || c.Images.Care != "ghcr.io/ohcnetwork/care:latest" || c.Backup.Keep != 14 {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	os.MkdirAll(paths.P(paths.Etc), 0o755)
	os.WriteFile(paths.P(paths.Config), []byte("name: clinic.local\nbackup:\n  keep: 3\nfe_env:\n  REACT_ENABLED_APPS: x\n"), 0o644)
	c, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "clinic.local" || c.Backup.Keep != 3 || c.Backup.At != "02:30" || c.FEEnv["REACT_ENABLED_APPS"] != "x" {
		t.Fatalf("override: %+v", c)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if c2, err := Load(); err != nil || c2.Name != "clinic.local" {
		t.Fatalf("round trip: %+v %v", c2, err)
	}
}

func TestValidate(t *testing.T) {
	c := Default()
	c.Name = "Not A Host"
	c.Backup.At = "25:00"
	c.FEEnv = map[string]any{"API": 1}
	c.CareEnv = map[string]string{"X": "a\nb"}
	err := c.Validate()
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"not a host name", "25:00", "REACT_", `"X"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestSecretsEnsureKeepsValues(t *testing.T) {
	paths.Root = t.TempDir()
	defer func() { paths.Root = "" }()
	s := Secrets{"POSTGRES_PASSWORD": "keep"}
	added, err := s.Ensure()
	if err != nil || !added {
		t.Fatal(added, err)
	}
	if s["POSTGRES_PASSWORD"] != "keep" || !strings.Contains(s["DATABASE_URL"], ":keep@care-db:5432/care") {
		t.Fatalf("password not kept: %v", s["DATABASE_URL"])
	}
	if s["ROOT_ACCESS_KEY"] != s["BUCKET_KEY"] || s["JWKS_BASE64"] == "" {
		t.Fatal("derived values missing")
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(paths.P(paths.Secrets))
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	s2, _ := LoadSecrets()
	if again, _ := s2.Ensure(); again {
		t.Fatal("Ensure changed a complete set")
	}
}
