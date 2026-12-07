// Package stack renders and runs Care's containers: podman quadlets, Caddy's config, Care's
// settings, and CARE Seed's own systemd units.
package stack

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"sort"
	"strings"
	"text/template"

	"github.com/rithviknishad/care-seed/internal/board"
	"github.com/rithviknishad/care-seed/internal/config"
	"github.com/rithviknishad/care-seed/internal/files"
	"github.com/rithviknishad/care-seed/internal/host"
	"github.com/rithviknishad/care-seed/internal/paths"
	"github.com/rithviknishad/care-seed/internal/state"
)

//go:embed templates
var templates embed.FS

// Buckets and region. versitygw's region must equal BUCKET_REGION.
const (
	Region         = "ap-south-1"
	PatientBucket  = "patient-bucket"
	FacilityBucket = "facility-bucket"
)

// Containers in start order. Each runs as care-<name>.service.
var Containers = []string{"db", "redis", "s3", "beat", "api", "worker", "caddy"}

// CareUnits run the Care image; they stop for updates and restores.
var CareUnits = []string{"care-api.service", "care-worker.service", "care-beat.service"}

// EnvVar is one line of care.env.
type EnvVar struct{ Name, Value string }

// Model is everything the templates use.
type Model struct {
	P struct {
		Bin, Secrets, CareEnv, CaddyDir, CADir               string
		DBData, S3Data, RedisData, CaddyData, FE, Plugs, Run string
	}
	Images    map[string]string // pinned references by container image name
	Name      string            // the canonical address
	Sites     []string          // https://… site addresses Caddy serves
	PrimaryIP string

	DBName, DBUser                string
	Region                        string
	PatientBucket, FacilityBucket string

	PGBuffersMB int
	Mem         map[string]string
	CareEnv     []EnvVar

	BackupAt, UpdateAt string

	// DataDisk is the data disk's mount point on a board whose boot disk stays read-only, else "":
	// Care's containers wait for it, and those that keep data do not start without it.
	DataDisk   string
	DataMounts string // DataDisk and the paths bind-mounted from it, for RequiresMountsFor=
}

// Sizing follows the measured numbers of plans/01 §8: 2 GB boards get 2 gunicorn workers and
// one Celery child; 4 GB and more get 3 and 2.
type Sizing struct {
	Workers, Celery, PGBuffersMB int
	Mem                          map[string]string
}

func SizeFor(memMB int) Sizing {
	if memMB > 0 && memMB < 3000 {
		return Sizing{Workers: 2, Celery: 1, PGBuffersMB: 128, Mem: map[string]string{
			"api": "576M", "worker": "384M", "beat": "512M", "db": "384M", "redis": "96M", "s3": "256M", "caddy": "128M",
		}}
	}
	return Sizing{Workers: 3, Celery: 2, PGBuffersMB: 256, Mem: map[string]string{
		"api": "832M", "worker": "512M", "beat": "512M", "db": "512M", "redis": "128M", "s3": "256M", "caddy": "128M",
	}}
}

// Addresses returns the canonical name and every address the box answers on.
func Addresses(cfg config.Config) (name string, all []string, primaryIP string) {
	name = cfg.Name
	if name == "" {
		name = host.Hostname() + ".local"
	}
	seen := map[string]bool{}
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			all = append(all, s)
		}
	}
	add(name)
	add(host.Hostname() + ".local")
	for _, n := range cfg.Names {
		add(n)
	}
	add("localhost")
	ips := host.LANIPs()
	for _, ip := range ips {
		add(ip)
	}
	if len(ips) > 0 {
		primaryIP = ips[0]
	}
	return name, all, primaryIP
}

// NewModel builds the model from the config and the pinned versions.
func NewModel(cfg config.Config, pins state.Pins, memMB int) Model {
	var m Model
	m.P.Bin, m.P.Secrets, m.P.CareEnv, m.P.CaddyDir, m.P.CADir = paths.Bin, paths.Secrets, paths.CareEnv, paths.CaddyDir, paths.CADir
	m.P.DBData, m.P.S3Data, m.P.RedisData, m.P.CaddyData = paths.DBData, paths.S3Data, paths.RedisData, paths.CaddyData
	m.P.FE, m.P.Plugs, m.P.Run = paths.FE, paths.Plugs, paths.Run

	m.Images = pins.Images
	var all []string
	m.Name, all, m.PrimaryIP = Addresses(cfg)
	for _, a := range all {
		m.Sites = append(m.Sites, "https://"+a)
	}
	m.DBName, m.DBUser = config.DBName, config.DBUser
	m.Region, m.PatientBucket, m.FacilityBucket = Region, PatientBucket, FacilityBucket

	sz := SizeFor(memMB)
	m.PGBuffersMB, m.Mem = sz.PGBuffersMB, sz.Mem
	m.BackupAt, m.UpdateAt = cfg.Backup.At, cfg.Update.At
	if m.DataDisk = board.Load().DataDisk(); m.DataDisk != "" {
		m.DataMounts = strings.Join(board.MountPaths(), " ")
	}

	origins := []string{"https://*.local", "https://localhost"}
	for _, n := range append([]string{m.Name}, cfg.Names...) {
		if !strings.HasSuffix(n, ".local") {
			origins = append(origins, "https://"+n)
		}
	}
	env := map[string]string{
		"DJANGO_SETTINGS_MODULE":                "config.settings.production",
		"DJANGO_SECURE_SSL_REDIRECT":            "False",
		"DJANGO_SECURE_HSTS_INCLUDE_SUBDOMAINS": "False",
		"DJANGO_SECURE_HSTS_PRELOAD":            "False",
		// Caddy answers only for the box's own names, so Django need not check Host again; this
		// keeps Care running when DHCP hands the box a new address.
		"DJANGO_ALLOWED_HOSTS": `["*"]`,
		// The web app owns /admin/… (its admin pages, and the plug's /admin/seed); Django's own
		// admin moves aside, since both share one origin here.
		"DJANGO_ADMIN_URL":     "django-admin",
		"CSRF_TRUSTED_ORIGINS": mustJSON(origins),
		"CURRENT_DOMAIN":       "https://" + m.Name,

		"POSTGRES_HOST":     "care-db",
		"POSTGRES_PORT":     "5432",
		"POSTGRES_DB":       config.DBName,
		"POSTGRES_USER":     config.DBUser,
		"REDIS_URL":         "redis://care-redis:6379/0",
		"CELERY_BROKER_URL": "redis://care-redis:6379/0",

		"BUCKET_PROVIDER":          "MINIO",
		"BUCKET_REGION":            Region,
		"BUCKET_ENDPOINT":          "http://care-s3:7070",
		"BUCKET_EXTERNAL_ENDPOINT": "https://" + m.Name,
		"FILE_UPLOAD_BUCKET":       PatientBucket,
		"FACILITY_S3_BUCKET":       FacilityBucket,

		"USE_SMS": "False",
		// Minutes. Care's default is 30. An open tab refreshes every 5 min, so this is how long a
		// closed tab stays signed in: 12 h covers a clinic day.
		"JWT_REFRESH_TOKEN_LIFETIME": "720",
		"GUNICORN_WORKERS":           fmt.Sprint(sz.Workers),
		"CELERY_WORKER_CONCURRENCY":  fmt.Sprint(sz.Celery),
	}
	for k, v := range cfg.CareEnv {
		env[k] = v
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		m.CareEnv = append(m.CareEnv, EnvVar{k, env[k]})
	}
	return m
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// Render returns every generated file by its path on the box.
func Render(m Model) (map[string][]byte, error) {
	out := map[string][]byte{}
	entries, err := fs.ReadDir(templates, "templates")
	if err != nil {
		return nil, err
	}
	funcs := template.FuncMap{"join": strings.Join}
	for _, e := range entries {
		name := e.Name()
		src, err := templates.ReadFile("templates/" + name)
		if err != nil {
			return nil, err
		}
		t, err := template.New(name).Funcs(funcs).Option("missingkey=error").Parse(string(src))
		if err != nil {
			return nil, err
		}
		var b bytes.Buffer
		if err := t.Execute(&b, m); err != nil {
			return nil, fmt.Errorf("render %s: %w", name, err)
		}
		out[Destination(name)] = b.Bytes()
	}
	return out, nil
}

// Destination is where a template's output goes.
func Destination(name string) string {
	switch {
	case name == "Caddyfile":
		return path.Join(paths.CaddyDir, name)
	case name == "care.env":
		return paths.CareEnv
	case strings.HasSuffix(name, ".container") || strings.HasSuffix(name, ".network"):
		return path.Join(paths.Quadlets, name)
	default:
		return path.Join(paths.Units, name)
	}
}

// UnitFiles are the quadlet and systemd files CARE Seed writes, by their path on the box.
func UnitFiles() []string {
	var out []string
	entries, _ := fs.ReadDir(templates, "templates")
	for _, e := range entries {
		if d := Destination(e.Name()); strings.HasPrefix(d, paths.Quadlets+"/") || strings.HasPrefix(d, paths.Units+"/") {
			out = append(out, d)
		}
	}
	return out
}

// Write puts the rendered files on the disk and returns the paths that changed.
func Write(out map[string][]byte) ([]string, error) {
	var changed []string
	keys := make([]string, 0, len(out))
	for k := range out {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, p := range keys {
		ok, err := files.Write(paths.P(p), out[p], 0o644)
		if err != nil {
			return changed, err
		}
		if ok {
			changed = append(changed, p)
		}
	}
	return changed, nil
}

// Affected returns the units to restart after files changed (container units and our own).
// A changed Caddyfile only needs a reload; that is reported separately.
func Affected(changed []string) (restart []string, reloadCaddy bool) {
	set := map[string]bool{}
	for _, p := range changed {
		base := path.Base(p)
		switch {
		case base == "Caddyfile":
			reloadCaddy = true
		case p == paths.CareEnv:
			for _, u := range CareUnits {
				set[u] = true
			}
		case p == paths.Secrets:
			// PostgreSQL reads its password only when it makes the data directory: no restart.
			for _, u := range append(CareUnits, "care-s3.service") {
				set[u] = true
			}
		case base == "care.network":
			for _, c := range Containers {
				set["care-"+c+".service"] = true
			}
		case strings.HasSuffix(base, ".container"):
			set[strings.TrimSuffix(base, ".container")+".service"] = true
		case base == "care-seed.service", p == paths.Bin:
			// A new binary needs the agent restarted to serve its pages.
			set["care-seed.service"] = true
		case strings.HasSuffix(base, ".timer"):
			set[base] = true
		}
	}
	for u := range set {
		restart = append(restart, u)
	}
	sort.Strings(restart)
	return restart, reloadCaddy
}

// Systemctl runs systemctl.
func Systemctl(ctx context.Context, args ...string) error {
	_, err := host.Run(ctx, "systemctl", args...)
	return err
}

// ReloadCaddy makes Caddy read its config again.
func ReloadCaddy(ctx context.Context) error {
	_, err := host.Run(ctx, "podman", "exec", "care-caddy",
		"caddy", "reload", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile")
	return err
}

// Active reports whether a unit is active.
func Active(ctx context.Context, unit string) bool {
	out, _ := host.Run(ctx, "systemctl", "is-active", unit)
	return strings.TrimSpace(out) == "active"
}

// CheckGenerated makes sure podman's quadlet generator made a unit for every container. When a
// quadlet file has an error the unit is simply missing, so say why.
func CheckGenerated(ctx context.Context) error {
	var missing []string
	for _, c := range Containers {
		if _, err := host.Run(ctx, "systemctl", "cat", "care-"+c+".service"); err != nil {
			missing = append(missing, "care-"+c)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	// The generator prints the units on stdout and its complaints on stderr: keep the latter.
	why := "(no podman quadlet generator found)"
	for _, gen := range []string{"/usr/libexec/podman/quadlet", "/usr/lib/podman/quadlet"} {
		if _, err := os.Stat(gen); err != nil {
			continue
		}
		var stderr bytes.Buffer
		cmd := exec.CommandContext(ctx, gen, "-dryrun")
		cmd.Stdout, cmd.Stderr = io.Discard, &stderr
		cmd.Run()
		why = strings.TrimSpace(stderr.String())
		break
	}
	return fmt.Errorf("podman did not make units for %s; quadlet says:\n%s", strings.Join(missing, ", "), tail(why, 20))
}

func tail(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
