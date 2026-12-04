// Package backup makes and restores whole-box backups: a pg_dump of the database, the files
// (versitygw's directory, incremental with hard links), the CA, the secrets and the config.
//
// A backup is a directory <dir>/<time>[-<reason>]/ with db.dump, s3/, etc/ and manifest.json.
package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/rithviknishad/care-seed/internal/config"
	"github.com/rithviknishad/care-seed/internal/host"
	"github.com/rithviknishad/care-seed/internal/paths"
	"github.com/rithviknishad/care-seed/internal/state"
)

// Manifest describes a backup.
type Manifest struct {
	Version   int        `json:"version"`
	Created   time.Time  `json:"created"`
	Host      string     `json:"host"`
	Reason    string     `json:"reason,omitempty"`
	Pins      state.Pins `json:"pins"`
	SetupDone bool       `json:"setup_done"`
	DBBytes   int64      `json:"db_bytes"`
}

// Backup is one backup on the disk.
type Backup struct {
	Dir string
	Manifest
}

const timeFmt = "20060102-150405"

var nameRe = regexp.MustCompile(`^\d{8}-\d{6}(-[a-z-]+)?$`)

// List returns the complete backups in dir, newest first.
func List(dir string) ([]Backup, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Backup
	for _, e := range entries {
		if !e.IsDir() || !nameRe.MatchString(e.Name()) {
			continue
		}
		b, err := Open(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out, nil
}

// Open reads a backup directory.
func Open(dir string) (Backup, error) {
	b := Backup{Dir: dir}
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return b, fmt.Errorf("%s is not a CARE Seed backup: %w", dir, err)
	}
	if err := json.Unmarshal(raw, &b.Manifest); err != nil {
		return b, fmt.Errorf("%s/manifest.json: %w", dir, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "db.dump")); err != nil {
		return b, fmt.Errorf("%s has no db.dump", dir)
	}
	return b, nil
}

// Create makes a backup in dir while Care runs. pg_dump gives a consistent snapshot of the
// database; files written during the copy may be missed, which a later backup picks up.
func Create(ctx context.Context, dir, reason string, st state.State) (Backup, error) {
	now := time.Now()
	name := now.Format(timeFmt)
	if reason != "" {
		name += "-" + reason
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Backup{}, err
	}
	final := filepath.Join(dir, name)
	tmp := filepath.Join(dir, "."+name+".partial")
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return Backup{}, err
	}
	fail := func(err error) (Backup, error) {
		os.RemoveAll(tmp)
		return Backup{}, err
	}

	dump := filepath.Join(tmp, "db.dump")
	if err := pgDump(ctx, dump); err != nil {
		return fail(err)
	}
	fi, _ := os.Stat(dump)

	rs := []string{"-aX", "--delete"}
	if prev, _ := List(dir); len(prev) > 0 {
		rs = append(rs, "--link-dest="+filepath.Join(prev[0].Dir, "s3"))
	}
	rs = append(rs, paths.P(paths.S3Data)+"/", filepath.Join(tmp, "s3")+"/")
	if _, err := host.Run(ctx, "rsync", rs...); err != nil {
		return fail(fmt.Errorf("cannot copy the files: %w", err))
	}
	if _, err := host.Run(ctx, "rsync", "-a", paths.P(paths.Etc)+"/", filepath.Join(tmp, "etc")+"/"); err != nil {
		return fail(fmt.Errorf("cannot copy %s: %w", paths.Etc, err))
	}

	m := Manifest{
		Version: 1, Created: now.UTC(), Host: host.Hostname(), Reason: reason,
		Pins: st.Current, SetupDone: st.SetupDone, DBBytes: fi.Size(),
	}
	raw, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(tmp, "manifest.json"), append(raw, '\n'), 0o600); err != nil {
		return fail(err)
	}
	if err := os.Rename(tmp, final); err != nil {
		return fail(err)
	}
	return Backup{Dir: final, Manifest: m}, nil
}

func pgDump(ctx context.Context, to string) error {
	f, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	cmd := exec.CommandContext(ctx, "podman", "exec", "care-db",
		"pg_dump", "-U", config.DBUser, "-d", config.DBName, "-Fc", "--no-owner")
	cmd.Stdout = f
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("pg_dump: %w: %s (is care-db running?)", err, strings.TrimSpace(stderr.String()))
	}
	return f.Sync()
}

// Prune keeps the newest keep backups and removes the rest, and any unfinished ones.
func Prune(dir string, keep int) ([]string, error) {
	all, err := List(dir)
	if err != nil {
		return nil, err
	}
	var removed []string
	for i, b := range all {
		if i < keep {
			continue
		}
		if err := os.RemoveAll(b.Dir); err != nil {
			return removed, err
		}
		removed = append(removed, b.Dir)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".partial") {
			os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	return removed, nil
}

// RestoreData puts the database and files of b back. Care's units must be stopped; care-db and
// care-s3 may run. The CA, secrets (except the database login, which belongs to this box's
// database) and the config come back too, so devices and sessions keep working.
func RestoreData(ctx context.Context, b Backup) error {
	psql := func(args ...string) error {
		_, err := host.Run(ctx, "podman", append([]string{"exec", "care-db"}, args...)...)
		return err
	}
	if err := psql("psql", "-U", config.DBUser, "-d", "postgres", "-v", "ON_ERROR_STOP=1",
		"-c", "DROP DATABASE IF EXISTS "+config.DBName+" WITH (FORCE)",
		"-c", "CREATE DATABASE "+config.DBName+" OWNER "+config.DBUser); err != nil {
		return fmt.Errorf("cannot recreate the database: %w", err)
	}
	f, err := os.Open(filepath.Join(b.Dir, "db.dump"))
	if err != nil {
		return err
	}
	defer f.Close()
	cmd := exec.CommandContext(ctx, "podman", "exec", "-i", "care-db",
		"pg_restore", "-U", config.DBUser, "-d", config.DBName, "--no-owner", "--exit-on-error")
	cmd.Stdin = f
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("pg_restore: %w: %s", err, strings.TrimSpace(string(out)))
	}

	if _, err := host.Run(ctx, "rsync", "-aX", "--delete", filepath.Join(b.Dir, "s3")+"/", paths.P(paths.S3Data)+"/"); err != nil {
		return fmt.Errorf("cannot restore the files: %w", err)
	}
	return restoreEtc(filepath.Join(b.Dir, "etc"))
}

func restoreEtc(from string) error {
	if _, err := os.Stat(from); err != nil {
		return nil
	}
	if _, err := host.Run(context.Background(), "rsync", "-a",
		"--exclude=secrets.env", "--exclude=care.env", "--exclude=caddy/",
		from+"/", paths.P(paths.Etc)+"/"); err != nil {
		return err
	}
	// Secrets: keep this box's database login.
	cur, err := config.LoadSecrets()
	if err != nil {
		return err
	}
	old := config.Secrets{}
	if raw, err := os.ReadFile(filepath.Join(from, "secrets.env")); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if k, v, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(k, "#") {
				old[k] = v
			}
		}
	}
	for k, v := range old {
		switch k {
		case "POSTGRES_PASSWORD", "DATABASE_URL":
		default:
			cur[k] = v
		}
	}
	if _, err := cur.Ensure(); err != nil {
		return err
	}
	return cur.Save()
}
