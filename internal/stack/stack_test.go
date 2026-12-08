package stack

import (
	"os"
	"strings"
	"testing"

	"github.com/rithviknishad/care-seed/internal/config"
	"github.com/rithviknishad/care-seed/internal/paths"
	"github.com/rithviknishad/care-seed/internal/state"
)

func pins() state.Pins {
	p := state.Pins{Images: map[string]string{}, FE: "sha256:f"}
	for _, n := range []string{"care", "postgres", "redis", "s3", "caddy"} {
		p.Images[n] = "example.org/" + n + "@sha256:1"
	}
	return p
}

func TestRender(t *testing.T) {
	cfg := config.Default()
	cfg.Name = "clinic.lan"
	cfg.CareEnv = map[string]string{"USE_SMS": "True", "EXTRA": "1"}
	out, err := Render(NewModel(cfg, pins(), 4096))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		"/etc/containers/systemd/care-api.container", "/etc/containers/systemd/care.network",
		"/etc/systemd/system/care.target", "/etc/care/caddy/Caddyfile", "/etc/care/care.env",
	} {
		if len(out[p]) == 0 {
			t.Errorf("%s not rendered", p)
		}
	}
	caddy := string(out["/etc/care/caddy/Caddyfile"])
	for _, want := range []string{"redir * /_seed/hello/ 302", "/django-admin/*"} {
		if !strings.Contains(caddy, want) {
			t.Errorf("Caddyfile lacks %q", want)
		}
	}
	if strings.Contains(caddy, " /admin/*") {
		t.Error("Caddyfile sends /admin/* to the API; the web app owns it")
	}
	env := string(out["/etc/care/care.env"])
	for _, want := range []string{"USE_SMS=True", "EXTRA=1", "CURRENT_DOMAIN=https://clinic.lan", "GUNICORN_WORKERS=3",
		`CSRF_TRUSTED_ORIGINS=["https://*.local","https://localhost","https://clinic.lan"]`} {
		if !strings.Contains(env, want) {
			t.Errorf("care.env lacks %s", want)
		}
	}
	caddy = string(out["/etc/care/caddy/Caddyfile"])
	if !strings.Contains(caddy, "https://clinic.lan, ") || !strings.Contains(caddy, "/patient-bucket/*") {
		t.Errorf("Caddyfile:\n%s", caddy)
	}
	api := string(out["/etc/containers/systemd/care-api.container"])
	if !strings.Contains(api, "Image=example.org/care@sha256:1") || !strings.Contains(api, "MemoryMax=832M") {
		t.Errorf("api quadlet:\n%s", api)
	}
}

func TestSizeFor(t *testing.T) {
	if s := SizeFor(1900); s.Workers != 2 || s.Celery != 1 {
		t.Errorf("2 GB: %+v", s)
	}
	if s := SizeFor(7800); s.Workers != 3 || s.Celery != 2 {
		t.Errorf("8 GB: %+v", s)
	}
}

func TestAffected(t *testing.T) {
	restart, caddy := Affected([]string{
		paths.Quadlets + "/care-db.container", paths.CaddyDir + "/Caddyfile", paths.CareEnv,
	})
	if !caddy {
		t.Error("Caddyfile change must reload Caddy")
	}
	got := strings.Join(restart, " ")
	want := "care-api.service care-beat.service care-db.service care-worker.service"
	if got != want {
		t.Errorf("restart = %s, want %s", got, want)
	}
}

// A board whose boot disk stays read-only: Care's containers wait for the data disk, and those that
// keep data do not start without it (Caddy and the agent start before Hello sets the disk up).
func TestRenderReadOnlyRoot(t *testing.T) {
	paths.Root = t.TempDir()
	defer func() { paths.Root = "" }()
	if err := os.MkdirAll(paths.P(paths.ImageDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.P(paths.BoardFile), []byte("BOARD=radxa-zero3\nSTORAGE=ro-root\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := Render(NewModel(config.Default(), pins(), 2048))
	if err != nil {
		t.Fatal(err)
	}
	db := string(out["/etc/containers/systemd/care-db.container"])
	for _, want := range []string{"RequiresMountsFor=/var/lib/care /etc/care /var/lib/containers/storage\n", "ConditionPathIsMountPoint=/var/lib/care\n"} {
		if !strings.Contains(db, want) {
			t.Errorf("care-db lacks %q:\n%s", want, db)
		}
	}
	caddy := string(out["/etc/containers/systemd/care-caddy.container"])
	if !strings.Contains(caddy, "RequiresMountsFor=") || strings.Contains(caddy, "ConditionPathIsMountPoint") {
		t.Errorf("care-caddy must wait for the data disk but start without it:\n%s", caddy)
	}

	paths.Root = t.TempDir()
	out, err = Render(NewModel(config.Default(), pins(), 2048))
	if err != nil {
		t.Fatal(err)
	}
	if db := string(out["/etc/containers/systemd/care-db.container"]); strings.Contains(db, "RequiresMountsFor") {
		t.Errorf("a rw box needs no data disk:\n%s", db)
	}
}
