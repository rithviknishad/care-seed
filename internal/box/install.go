package box

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/rithviknishad/care-seed/internal/board"
	"github.com/rithviknishad/care-seed/internal/config"
	"github.com/rithviknishad/care-seed/internal/files"
	"github.com/rithviknishad/care-seed/internal/host"
	"github.com/rithviknishad/care-seed/internal/oci"
	"github.com/rithviknishad/care-seed/internal/paths"
	"github.com/rithviknishad/care-seed/internal/pki"
	"github.com/rithviknishad/care-seed/internal/setup"
	"github.com/rithviknishad/care-seed/internal/stack"
	"github.com/rithviknishad/care-seed/internal/state"
)

// InstallOptions change what install does.
type InstallOptions struct {
	SkipPackages bool          // do not run apt-get/dnf (podman must already be there)
	NoWait       bool          // return once the units are started
	Wait         time.Duration // how long to wait for Care (default 40 min)
}

// Preflight checks the machine before anything is written.
func Preflight(ctx context.Context) error {
	if runtime.GOOS != "linux" {
		return errors.New("CARE Seed runs on Linux")
	}
	if os.Geteuid() != 0 {
		return errors.New("run it as root: sudo care up")
	}
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return errors.New("systemd is not running; CARE Seed needs it to run Care's containers")
	}
	for _, port := range []int{80, 443} {
		if u := host.PortUser(ctx, port); u != "" && !strings.Contains(u, "conmon") && !strings.Contains(u, "rootlessport") {
			return fmt.Errorf("port %d is taken by %s; Care's web server needs it. Stop that service and try again", port, u)
		}
	}
	return nil
}

// Install sets up or repairs the box. Running it again is safe: it keeps the data, secrets and
// versions, and applies config changes.
func (b *Box) Install(ctx context.Context, opt InstallOptions) error {
	if err := Preflight(ctx); err != nil {
		return err
	}
	osr := host.ReadOS()
	b.logf("Installing CARE Seed on %s (%s, %d MB RAM)", firstNonEmpty(osr.Pretty, "Linux"), host.Arch(), host.MemoryMB())
	if mem := host.MemoryMB(); mem > 0 && mem < 1500 {
		b.logf("Warning: this machine has %d MB of RAM; Care needs 2 GB or more and may not start.", mem)
	}

	if err := b.ensurePackages(ctx, osr, opt.SkipPackages); err != nil {
		return err
	}
	var also []string
	newBin, err := installSelf()
	if err != nil {
		return err
	}
	if newBin {
		also = append(also, paths.Bin)
	}

	if !files.Exists(paths.P(paths.Config)) {
		if err := b.Cfg.Save(); err != nil {
			return err
		}
	}
	sec, err := config.LoadSecrets()
	if err != nil {
		return err
	}
	added, err := sec.Ensure()
	if err != nil {
		return err
	}
	if added {
		if err := sec.Save(); err != nil {
			return err
		}
		also = append(also, paths.Secrets)
	}
	ca, err := pki.Ensure(host.Hostname())
	if err != nil {
		return fmt.Errorf("cannot make the root certificate: %w", err)
	}

	// The first start of an image: run the versions it carries, so no network is needed.
	if len(b.State.Current.Images) == 0 {
		if seed, ok := LoadSeed(); ok {
			b.State.Current = seed.Pins
		}
	}
	pins, err := b.pinsForConfig(ctx)
	if err != nil {
		return err
	}
	if err := b.Fetch(ctx, pins); err != nil {
		return err
	}
	if b.State.InstalledAt.IsZero() {
		b.State.InstalledAt = time.Now().UTC()
		SetStarting(true)
	}
	// A new box opens Hello; a box that already has a Care superuser does not.
	st, err := setup.Begin(ctx)
	if err != nil {
		return err
	}
	setup.SyncHello(st)
	b.logf("Writing the configuration…")
	if err := b.Apply(ctx, pins, also...); err != nil {
		return err
	}
	if host.Has("avahi-daemon") {
		stack.Systemctl(ctx, "enable", "--now", "avahi-daemon.service")
	}

	name, all, _ := stack.Addresses(b.Cfg)
	if board.Load().DiskState() == board.DiskNeeded {
		b.logf("")
		b.logf("Care needs its data disk: plug in a USB SSD, then open https://%s on a phone or computer", name)
		b.logf("on this network. Care's welcome sets the disk up and starts Care.")
		return nil
	}
	if !opt.NoWait {
		wait := opt.Wait
		if wait == 0 {
			wait = 40 * time.Minute
		}
		if err := b.WaitReady(ctx, wait); err != nil {
			return err
		}
	}
	b.logf("")
	b.logf("Care is %s at https://%s", map[bool]string{true: "starting", false: "ready"}[opt.NoWait], name)
	b.logf("  Also at: %s", strings.Join(all[1:], ", "))
	b.logf("  Devices trust this box once: http://%s/_seed/ca.crt", name)
	b.logf("  Root certificate SHA-256: %s", pki.Fingerprint(ca))
	if st, _ := setup.Begin(ctx); st.HelloOpen() {
		b.logf("")
		b.logf("Open https://%s on a phone or computer on this network to set up your clinic.", name)
	}
	return nil
}

// pinsForConfig returns the pinned versions to run: the current ones, except where the config
// now names another image (then that one is resolved again).
func (b *Box) pinsForConfig(ctx context.Context) (state.Pins, error) {
	cur := b.State.Current.Clone()
	want := b.Cfg.Images.Map()
	stale := len(cur.Images) == 0 || cur.FE == ""
	for name, ref := range want {
		r, _ := oci.Parse(ref)
		p, ok := cur.Images[name]
		if !ok || !strings.HasPrefix(p, r.Name()+"@") || (r.Digest != "" && p != r.Pin(r.Digest)) {
			stale = true
		}
	}
	if !stale {
		return cur, nil
	}
	b.logf("Looking up the latest versions…")
	fresh, err := b.Resolve(ctx)
	if err != nil {
		return cur, err
	}
	// Keep the pins whose reference did not change, so a repair never updates by surprise.
	for name, ref := range want {
		r, _ := oci.Parse(ref)
		if p, ok := cur.Images[name]; ok && strings.HasPrefix(p, r.Name()+"@") && r.Digest == "" {
			fresh.Images[name] = p
		}
	}
	if cur.FE != "" {
		fresh.FE = cur.FE
	}
	return fresh, nil
}

func (b *Box) ensurePackages(ctx context.Context, osr host.OS, skip bool) error {
	v := host.PodmanVersion(ctx)
	if host.PodmanOK(v) && host.Has("rsync") && host.Has("avahi-daemon") && host.HasCatatonit() &&
		(host.Has("nft") || host.Has("iptables")) {
		return nil
	}
	if skip {
		if !host.PodmanOK(v) {
			return fmt.Errorf("podman %d.%d or newer is needed", host.MinPodman[0], host.MinPodman[1])
		}
		return nil
	}
	b.logf("Installing podman, avahi and rsync with the system's package manager…")
	if err := host.InstallPackages(ctx, osr); err != nil {
		return err
	}
	v = host.PodmanVersion(ctx)
	if !host.PodmanOK(v) {
		have := "none"
		if v != nil {
			have = fmt.Sprintf("%d.%d", v[0], v[1])
		}
		return fmt.Errorf("%s ships podman %s; CARE Seed needs %d.%d or newer (Debian 13, Raspberry Pi OS trixie, Ubuntu 24.04 or newer)",
			osr.Pretty, have, host.MinPodman[0], host.MinPodman[1])
	}
	return nil
}

// installSelf copies the running binary to /usr/local/bin/care, which the units run, and
// reports whether it changed.
func installSelf() (bool, error) {
	self, err := os.Executable()
	if err != nil {
		return false, err
	}
	self, _ = filepath.EvalSymlinks(self)
	dst := paths.P(paths.Bin)
	if self == dst {
		return false, nil
	}
	in, err := os.Open(self)
	if err != nil {
		return false, err
	}
	defer in.Close()
	data, err := io.ReadAll(in)
	if err != nil {
		return false, err
	}
	return files.Write(dst, data, 0o755)
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}
