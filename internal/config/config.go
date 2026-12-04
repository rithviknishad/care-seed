// Package config reads and writes /etc/care/config.yaml and /etc/care/secrets.env.
package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/rithviknishad/care-seed/internal/files"
	"github.com/rithviknishad/care-seed/internal/paths"
)

// Config is the operator's file. Everything has a default, so the file can be empty.
type Config struct {
	// Name is the address staff type, and the one Care puts in links and file URLs.
	// Default: <hostname>.local.
	Name string `yaml:"name,omitempty"`
	// Names are more addresses to serve (besides Name, localhost and the box's LAN IPs).
	Names []string `yaml:"names,omitempty"`

	// Images are the references CARE Seed follows. "care update" resolves them to digests.
	Images Images `yaml:"images"`

	Backup Backup `yaml:"backup"`
	Update Update `yaml:"update"`

	// ErrorReports sends the Care web app's error reports to the Care team (upstream's default).
	// Hello asks; false turns them off. Unset means true.
	ErrorReports *bool `yaml:"error_reports,omitempty"`

	// CareEnv adds to or overrides Care's settings (care.env).
	CareEnv map[string]string `yaml:"care_env,omitempty"`
	// FEEnv adds to or overrides the REACT_* settings in /runtime-env.js.
	FEEnv map[string]any `yaml:"fe_env,omitempty"`
}

type Images struct {
	Care     string `yaml:"care"`
	FE       string `yaml:"fe"`
	Postgres string `yaml:"postgres"`
	Redis    string `yaml:"redis"`
	S3       string `yaml:"s3"`
	Caddy    string `yaml:"caddy"`
}

// Map returns the container images by unit name (the FE bundle is not a container image).
func (i Images) Map() map[string]string {
	return map[string]string{
		"care": i.Care, "postgres": i.Postgres, "redis": i.Redis, "s3": i.S3, "caddy": i.Caddy,
	}
}

type Backup struct {
	Dir  string `yaml:"dir"`
	Keep int    `yaml:"keep"`
	// At is the daily time, as a systemd OnCalendar time (HH:MM).
	At string `yaml:"at"`
}

type Update struct {
	// Auto installs updates at At every day. Off by default.
	Auto bool   `yaml:"auto"`
	At   string `yaml:"at"`
}

// Default returns the configuration of a new box.
func Default() Config {
	return Config{
		Images: Images{
			Care:     "ghcr.io/ohcnetwork/care:latest",
			FE:       "ghcr.io/ohcnetwork/care_fe-build:develop",
			Postgres: "docker.io/library/postgres:17-alpine",
			Redis:    "docker.io/library/redis:8-alpine",
			S3:       "docker.io/versity/versitygw:latest",
			Caddy:    "docker.io/library/caddy:2-alpine",
		},
		Backup: Backup{Dir: paths.Backups, Keep: 14, At: "02:30"},
		Update: Update{Auto: false, At: "03:30"},
	}
}

// SendsErrorReports reports whether Care's web app may send error reports.
func (c Config) SendsErrorReports() bool { return c.ErrorReports == nil || *c.ErrorReports }

// Load reads the config file over the defaults. A missing file gives the defaults.
func Load() (Config, error) {
	c := Default()
	b, err := os.ReadFile(paths.P(paths.Config))
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s: %w", paths.Config, err)
	}
	return c, c.Validate()
}

var (
	hostRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
	timeRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	envRe  = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
)

// Validate checks the values an operator may have typed.
func (c Config) Validate() error {
	var errs []string
	for _, n := range append([]string{c.Name}, c.Names...) {
		if n != "" && !hostRe.MatchString(n) {
			errs = append(errs, fmt.Sprintf("%q is not a host name", n))
		}
	}
	for _, t := range []string{c.Backup.At, c.Update.At} {
		if !timeRe.MatchString(t) {
			errs = append(errs, fmt.Sprintf("%q is not a time (HH:MM)", t))
		}
	}
	if c.Backup.Keep < 1 {
		errs = append(errs, "backup.keep must be 1 or more")
	}
	for k, v := range c.CareEnv {
		if !envRe.MatchString(k) || strings.ContainsAny(v, "\n\r") {
			errs = append(errs, fmt.Sprintf("care_env: %q is not a valid setting", k))
		}
	}
	for k := range c.FEEnv {
		if !strings.HasPrefix(k, "REACT_") {
			errs = append(errs, fmt.Sprintf("fe_env: %q does not start with REACT_", k))
		}
	}
	for name, ref := range c.Images.Map() {
		if ref == "" {
			errs = append(errs, "images."+name+" is empty")
		}
	}
	if c.Images.FE == "" {
		errs = append(errs, "images.fe is empty")
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s: %s", paths.Config, strings.Join(errs, "; "))
	}
	return nil
}

const header = `# CARE Seed settings. Run "sudo care up" after a change to apply it.
# Every key has a default; see https://github.com/rithviknishad/care-seed/blob/main/docs/configure.md
`

// Save writes the config file.
func (c Config) Save() error {
	b, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	_, err = files.Write(paths.P(paths.Config), append([]byte(header), b...), 0o644)
	return err
}
