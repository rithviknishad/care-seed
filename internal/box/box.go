// Package box puts the pieces together: it resolves versions, fetches them, and applies a
// set of pinned versions to the running box. install, update and restore all go through it.
package box

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rithviknishad/care-seed/internal/board"
	"github.com/rithviknishad/care-seed/internal/config"
	"github.com/rithviknishad/care-seed/internal/fe"
	"github.com/rithviknishad/care-seed/internal/files"
	"github.com/rithviknishad/care-seed/internal/host"
	"github.com/rithviknishad/care-seed/internal/oci"
	"github.com/rithviknishad/care-seed/internal/paths"
	"github.com/rithviknishad/care-seed/internal/setup"
	"github.com/rithviknishad/care-seed/internal/stack"
	"github.com/rithviknishad/care-seed/internal/state"
)

// Box is a loaded box.
type Box struct {
	Cfg   config.Config
	State state.State
	OCI   *oci.Client
	// Log prints progress for people. Nil means quiet.
	Log func(format string, args ...any)
}

// Load reads the config and state.
func Load() (*Box, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	st, err := state.Load()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", paths.State, err)
	}
	return &Box{Cfg: cfg, State: st, OCI: &oci.Client{}}, nil
}

func (b *Box) logf(format string, args ...any) {
	if b.Log != nil {
		b.Log(format, args...)
	}
}

// Resolve asks the registries what the configured references point to now.
func (b *Box) Resolve(ctx context.Context) (state.Pins, error) {
	p := state.Pins{Images: map[string]string{}}
	for name, ref := range b.Cfg.Images.Map() {
		d, err := b.OCI.Resolve(ctx, ref)
		if err != nil {
			return p, fmt.Errorf("cannot look up %s: %w", ref, err)
		}
		r, _ := oci.Parse(ref)
		p.Images[name] = r.Pin(d)
	}
	d, err := b.OCI.Resolve(ctx, b.Cfg.Images.FE)
	if err != nil {
		return p, fmt.Errorf("cannot look up %s: %w", b.Cfg.Images.FE, err)
	}
	p.FE = d
	return p, nil
}

// Fetch pulls the images and the FE bundle of pins. Care keeps running meanwhile.
func (b *Box) Fetch(ctx context.Context, pins state.Pins) error {
	for _, name := range []string{"postgres", "redis", "s3", "caddy", "care"} {
		ref := pins.Images[name]
		if _, err := host.Run(ctx, "podman", "image", "exists", ref); err == nil {
			continue
		}
		b.logf("Downloading %s", short(ref))
		if err := b.pull(ctx, "pull", "-q", ref); err != nil {
			return err
		}
	}
	if !fe.Have(pins.FE) {
		if files.Exists(filepath.Join(fe.SeedDir(pins.FE), "index.html")) {
			b.logf("Unpacking the Care web app the image carries (%s)", short(b.Cfg.Images.FE+"@"+pins.FE))
		} else {
			b.logf("Downloading the Care web app (%s)", short(b.Cfg.Images.FE+"@"+pins.FE))
		}
		if err := fe.Fetch(ctx, b.OCI, b.Cfg.Images.FE, pins.FE); err != nil {
			return err
		}
	}
	return nil
}

// pullWaits are the waits between tries of a podman pull.
var pullWaits = []time.Duration{5 * time.Second, 15 * time.Second, 45 * time.Second}

// pull runs podman with args (a pull) and, when it fails (Docker Hub's limit on anonymous
// pulls, a bad minute on the network), waits and runs it again a few times.
func (b *Box) pull(ctx context.Context, args ...string) error {
	for try := 0; ; try++ {
		_, err := host.Run(ctx, "podman", args...)
		if err == nil || try == len(pullWaits) || ctx.Err() != nil {
			return err
		}
		b.logf("That failed; trying again in %s", pullWaits[try])
		select {
		case <-ctx.Done():
			return err
		case <-time.After(pullWaits[try]):
		}
	}
}

func short(ref string) string {
	if i := strings.Index(ref, "@sha256:"); i >= 0 && len(ref) > i+20 {
		return ref[:i+20]
	}
	return ref
}

// Apply writes everything for pins and the config, and starts or restarts what changed.
// alsoChanged names files changed outside the templates (secrets.env, the binary). It does not wait for
// Care; see WaitReady.
func (b *Box) Apply(ctx context.Context, pins state.Pins, alsoChanged ...string) error {
	for _, d := range []string{paths.DBData, paths.S3Data, paths.RedisData, paths.CaddyData, paths.FE, paths.Plugs, paths.Backups, paths.Run} {
		if err := os.MkdirAll(paths.P(d), 0o755); err != nil {
			return err
		}
	}
	if _, err := WriteRuntimeEnv(b.Cfg, pins.FE); err != nil {
		return err
	}
	if err := fe.Switch(pins.FE); err != nil {
		return err
	}

	m := stack.NewModel(b.Cfg, pins, host.MemoryMB())
	out, err := stack.Render(m)
	if err != nil {
		return err
	}
	changed, err := stack.Write(out)
	if err != nil {
		return err
	}
	restart, reloadCaddy := stack.Affected(append(changed, alsoChanged...))

	if err := stack.Systemctl(ctx, "daemon-reload"); err != nil {
		return err
	}
	// A read-only box keeps its unit files on the boot disk too, so a restart runs these versions.
	if err := board.Persist(ctx, func(root string) error { return persistUnits(ctx, root, out, b.Cfg.Update.Auto) }); err != nil {
		return err
	}
	if err := stack.CheckGenerated(ctx); err != nil {
		return err
	}
	if err := stack.Systemctl(ctx, "enable", "care.target", "care-seed.service", "care-backup.timer"); err != nil {
		return err
	}
	if b.Cfg.Update.Auto {
		err = stack.Systemctl(ctx, "enable", "--now", "care-update.timer")
	} else {
		err = stack.Systemctl(ctx, "disable", "--now", "care-update.timer")
	}
	if err != nil {
		return err
	}
	// A repair: units stuck failing get a fresh start (which also resets their restart count).
	if failing := stack.Failing(ctx); len(failing) > 0 {
		b.logf("Restarting %s, which kept failing", strings.Join(failing, ", "))
		stack.Systemctl(ctx, append([]string{"reset-failed"}, failing...)...)
		if err := stack.Systemctl(ctx, append([]string{"restart", "--no-block"}, failing...)...); err != nil {
			return err
		}
	}
	var running []string
	for _, u := range restart {
		if stack.Active(ctx, u) {
			running = append(running, u)
		}
	}
	if len(running) > 0 {
		b.logf("Restarting %s", strings.Join(running, ", "))
		if err := stack.Systemctl(ctx, append([]string{"try-restart", "--no-block"}, restart...)...); err != nil {
			return err
		}
	}
	if err := stack.Systemctl(ctx, "start", "--no-block", "care.target", "care-backup.timer"); err != nil {
		return err
	}
	if reloadCaddy && stack.Active(ctx, "care-caddy.service") {
		if err := stack.ReloadCaddy(ctx); err != nil {
			b.logf("Caddy did not take the new config: %v", err)
		}
	}
	b.State.Current = pins
	return b.State.Save()
}

// persistUnits writes the unit files, their enablement and the binary under root (the boot disk of
// a read-only box).
func persistUnits(ctx context.Context, root string, out map[string][]byte, autoUpdate bool) error {
	for p := range out {
		if strings.HasPrefix(p, paths.Quadlets+"/") || strings.HasPrefix(p, paths.Units+"/") {
			if err := board.CopyFile(root, p); err != nil {
				return err
			}
		}
	}
	if err := board.CopyFile(root, paths.Bin); err != nil {
		return err
	}
	if _, err := host.Run(ctx, "systemctl", "--root", root, "enable", "care.target", "care-seed.service", "care-backup.timer"); err != nil {
		return err
	}
	verb := "disable"
	if autoUpdate {
		verb = "enable"
	}
	_, err := host.Run(ctx, "systemctl", "--root", root, verb, "care-update.timer")
	return err
}

// WriteRuntimeEnv writes the web app's runtime-env.js into the bundle with digest: CARE Seed's
// defaults, the solution's settings, this box's setup, the error-reports choice, then the
// operator's fe_env (plan 11 §8).
func WriteRuntimeEnv(cfg config.Config, digest string) (bool, error) {
	var layers []map[string]any
	if st, err := setup.Load(); err == nil {
		if t := setup.Get(st.Template); t != nil {
			solution := map[string]any{}
			for k, v := range t.Settings {
				solution[k] = v
			}
			layers = append(layers, solution)
		}
		if st.District != "" {
			// New patients' address starts at the clinic's district.
			layers = append(layers, map[string]any{"REACT_PATIENT_REGISTRATION_DEFAULT_GEO_ORG": st.District})
		}
	}
	if !cfg.SendsErrorReports() {
		layers = append(layers, fe.ErrorReportsOff)
	}
	layers = append(layers, cfg.FEEnv)
	return fe.WriteRuntimeEnv(digest, layers...)
}

// ErrNotReady is returned when Care does not come up in time.
var ErrNotReady = errors.New("Care did not become ready in time")

// crashGrace is how long WaitReady lets units fail before it calls a crash loop. On a fresh box the first starts
// can fail for a while and then recover by themselves (seen: crun found no pids controller for ~40 s).
const crashGrace = 2 * time.Minute

// WaitReady waits until Care's API answers, printing what it waits for.
func (b *Box) WaitReady(ctx context.Context, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	last := ""
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		if stack.CareReady(ctx) {
			return nil
		}
		if time.Since(start) >= crashGrace {
			if u, why := stack.CrashLooping(ctx, 5); u != "" {
				return fmt.Errorf("%w: %s keeps failing to start:\n%s", ErrNotReady, u, why)
			}
		}
		msg := waitingFor(ctx)
		if msg != last {
			b.logf("%s", msg)
			last = msg
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w (%s); see: sudo care logs", ErrNotReady, last)
		case <-tick.C:
		}
	}
}

func waitingFor(ctx context.Context) string {
	units := stack.Units(ctx)
	for _, u := range units {
		if u.State == "failed" {
			return u.Name + " failed; see: sudo care logs " + strings.TrimPrefix(u.Name, "care-")
		}
	}
	for _, u := range units {
		switch {
		case u.Name == "care-beat" && u.Health != "healthy":
			return "Preparing the database (the first start takes several minutes)…"
		case u.Name == "care-api" && u.Health != "healthy":
			return "Starting Care…"
		}
	}
	return "Waiting for Care…"
}
