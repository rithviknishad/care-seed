// Command care (CARE Seed) puts Care on a small Linux box and keeps it running.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/rithviknishad/care-seed/internal/backup"
	"github.com/rithviknishad/care-seed/internal/board"
	"github.com/rithviknishad/care-seed/internal/box"
	"github.com/rithviknishad/care-seed/internal/buildinfo"
	"github.com/rithviknishad/care-seed/internal/config"
	"github.com/rithviknishad/care-seed/internal/oci"
	"github.com/rithviknishad/care-seed/internal/paths"
	"github.com/rithviknishad/care-seed/internal/pki"
	"github.com/rithviknishad/care-seed/internal/server"
	"github.com/rithviknishad/care-seed/internal/stack"
	"github.com/rithviknishad/care-seed/internal/state"
)

const usage = `care: CARE Seed puts Care on a small Linux box.

Usage: sudo care <command> [flags]

  up             Set up Care on this machine and start it, or repair it (safe to run again);
                 --image prepares a board image instead (the image builder runs it in a chroot)
  down           Stop Care (keeps everything; "care up" starts it again)
  status         What runs, and the versions
  logs [part]    Logs of Care's parts (api, worker, beat, db, redis, s3, caddy, seed); -f follows
  doctor         Check the box and say what to fix
  update         Install the latest Care (asks first; --check only looks; --yes does not ask)
  backup         Back up the database, files and settings now
  backups        List the backups
  restore <dir>  Put a backup back ("latest" for the newest)
  rollback       Go back to the versions and data from before the last update
  manage <args>  Run a Care management command, e.g. "care manage createsuperuser"
  setup reset    Let another device take over the welcome flow (Hello)
  uninstall      Stop Care and remove CARE Seed's units (keeps the data; --purge removes it)
  os [command]   On a box whose boot disk stays read-only: run a command (a shell by default)
                 that changes the boot disk itself, e.g. "care os apt upgrade"
  serve          Run the agent (systemd does this)
  version        Print the version
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "up":
		err = up(ctx, args)
	case "down":
		err = down(ctx)
	case "serve":
		err = server.Serve(ctx)
	case "status":
		err = status(ctx, args)
	case "logs":
		err = logs(args)
	case "doctor":
		err = doctor(ctx)
	case "update":
		err = update(ctx, args)
	case "backup":
		err = backupCmd(ctx, args)
	case "backups":
		err = listBackups()
	case "restore":
		err = restore(ctx, args)
	case "rollback":
		err = rollback(ctx, args)
	case "manage":
		err = manage(args)
	case "setup":
		err = setupCmd(ctx, args)
	case "uninstall":
		err = uninstall(ctx, args)
	case "os":
		err = osShell(ctx, args)
	case "render":
		err = render(args)
	case "wait-healthy":
		err = waitHealthy(ctx, args)
	case "version", "--version", "-v":
		fmt.Println(buildinfo.Version)
	case "help", "--help", "-h":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "care: unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "care %s: %v\n", cmd, err)
		os.Exit(1)
	}
}

func say(format string, args ...any) { fmt.Printf(format+"\n", args...) }

func load() (*box.Box, error) {
	b, err := box.Load()
	if err != nil {
		return nil, err
	}
	b.Log = say
	return b, nil
}

func needRoot() error {
	if os.Geteuid() != 0 {
		return errors.New("run it as root (sudo)")
	}
	return nil
}

func up(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("up", flag.ExitOnError)
	skip := fs.Bool("skip-packages", false, "do not install packages (podman must be there)")
	noWait := fs.Bool("no-wait", false, "do not wait for Care to be ready")
	image := fs.Bool("image", false, "prepare a board image (inside its root) instead of this machine; starts nothing")
	parse(fs, args)
	b, err := load()
	if err != nil {
		return err
	}
	if *image {
		return b.PrepareImage(ctx)
	}
	return b.Install(ctx, box.InstallOptions{SkipPackages: *skip, NoWait: *noWait})
}

// osShell runs a command in the boot disk's own root, on a box whose root is a RAM overlay.
func osShell(ctx context.Context, args []string) error {
	if err := needRoot(); err != nil {
		return err
	}
	say("Changes made here are kept on the boot disk and show after a restart (sudo reboot).")
	return board.Shell(ctx, args)
}

func down(ctx context.Context) error {
	if err := needRoot(); err != nil {
		return err
	}
	// Name every unit, so systemctl returns once all of them have stopped.
	units := []string{"care.target"}
	for _, c := range stack.Containers {
		units = append(units, "care-"+c+".service")
	}
	if err := stack.Systemctl(ctx, append([]string{"stop"}, units...)...); err != nil {
		return err
	}
	say("Care is stopped. Its data is kept; start it again with: sudo care up")
	return nil
}

func status(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	parse(fs, args)
	s := server.CurrentStatus(ctx)
	if *asJSON {
		e := json.NewEncoder(os.Stdout)
		e.SetIndent("", "  ")
		return e.Encode(s)
	}
	state := "getting ready"
	if s.Ready {
		state = "running"
	}
	say("Care is %s at https://%s", state, s.Name)
	if len(s.Addresses) > 1 {
		say("  also at %s", strings.Join(s.Addresses[1:], ", "))
	}
	say("")
	for _, u := range s.Units {
		h := ""
		if u.Health != "" {
			h = " (" + u.Health + ")"
		}
		say("  %-12s %s%s", u.Name, u.State, h)
	}
	say("")
	say("  care     %s", s.Current.Images["care"])
	say("  web app  %s", s.Current.FE)
	say("  seed     %s", s.Version)
	if !s.BackupAt.IsZero() {
		say("  backup   %s", s.BackupAt.Local().Format(time.DateTime))
	}
	if s.Available {
		say("\nAn update is available: sudo care update")
	}
	return nil
}

func logs(args []string) error {
	fs := flag.NewFlagSet("logs", flag.ExitOnError)
	follow := fs.Bool("f", false, "follow")
	lines := fs.Int("n", 200, "lines")
	parse(fs, args)
	jargs := []string{"--no-pager", "-n", fmt.Sprint(*lines)}
	if *follow {
		jargs = append(jargs, "-f")
	}
	parts := fs.Args()
	if len(parts) == 0 {
		jargs = append(jargs, "-u", "care*")
	}
	for _, p := range parts {
		jargs = append(jargs, "-u", "care-"+strings.TrimPrefix(p, "care-")+".service")
	}
	c := exec.Command("journalctl", jargs...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	return c.Run()
}

func confirm(q string) bool {
	if fi, err := os.Stdin.Stat(); err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	fmt.Printf("%s [y/N] ", q)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "y")
}

func update(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	check := fs.Bool("check", false, "only look for an update")
	yes := fs.Bool("yes", false, "do not ask")
	noBackup := fs.Bool("no-backup", false, "skip the backup before the update")
	fs.Bool("scheduled", false, "run by the timer")
	parse(fs, args)
	if err := needRoot(); err != nil {
		return err
	}
	b, err := load()
	if err != nil {
		return err
	}
	changes, pins, err := b.Check(ctx)
	if err != nil {
		return err
	}
	if len(changes) == 0 {
		say("Up to date.")
		return nil
	}
	say("New versions:")
	for _, c := range changes {
		say("  %-9s %s", c.Part, c.To)
	}
	if *check {
		return nil
	}
	if !*yes && !confirm("Install them now? Care is offline for a few minutes.") {
		return errors.New("not installed (use --yes to skip the question)")
	}
	return b.Update(ctx, pins, *noBackup)
}

func backupCmd(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("backup", flag.ExitOnError)
	scheduled := fs.Bool("scheduled", false, "run by the timer")
	parse(fs, args)
	if err := needRoot(); err != nil {
		return err
	}
	b, err := load()
	if err != nil {
		return err
	}
	reason := ""
	if !*scheduled {
		reason = "manual"
	}
	bk, err := backup.Create(ctx, b.Cfg.Backup.Dir, reason, b.State)
	if err != nil {
		return err
	}
	b.State.BackupAt = bk.Created
	if err := b.State.Save(); err != nil {
		return err
	}
	removed, err := backup.Prune(b.Cfg.Backup.Dir, b.Cfg.Backup.Keep)
	if err != nil {
		return err
	}
	say("Backed up to %s (database %d KB)", bk.Dir, bk.DBBytes/1024)
	if len(removed) > 0 {
		say("Removed %d old backups (keeping %d)", len(removed), b.Cfg.Backup.Keep)
	}
	return nil
}

func listBackups() error {
	b, err := load()
	if err != nil {
		return err
	}
	all, err := backup.List(b.Cfg.Backup.Dir)
	if err != nil {
		return err
	}
	if len(all) == 0 {
		say("No backups in %s yet.", b.Cfg.Backup.Dir)
		return nil
	}
	for _, bk := range all {
		say("%s  %-10s  database %6d KB  %s", bk.Created.Local().Format(time.DateTime), bk.Reason, bk.DBBytes/1024, bk.Dir)
	}
	return nil
}

func pickBackup(dir, which string) (backup.Backup, error) {
	if which == "latest" || which == "" {
		all, err := backup.List(dir)
		if err != nil {
			return backup.Backup{}, err
		}
		if len(all) == 0 {
			return backup.Backup{}, errors.New("no backups")
		}
		return all[0], nil
	}
	if !filepath.IsAbs(which) {
		if _, err := os.Stat(which); err != nil {
			which = filepath.Join(dir, which)
		}
	}
	return backup.Open(which)
}

func restore(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("restore", flag.ExitOnError)
	yes := fs.Bool("yes", false, "do not ask")
	parse(fs, args)
	if err := needRoot(); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("which backup? care restore <dir|latest> (see: care backups)")
	}
	b, err := load()
	if err != nil {
		return err
	}
	bk, err := pickBackup(b.Cfg.Backup.Dir, fs.Arg(0))
	if err != nil {
		return err
	}
	say("Backup of %s from %s.", bk.Host, bk.Created.Local().Format(time.DateTime))
	say("Restoring replaces Care's current database and files with the backup's.")
	if !*yes && !confirm("Restore it?") {
		return errors.New("not restored")
	}
	if b.State.InstalledAt.IsZero() {
		return errors.New("Care is not installed here yet: run care up first, then restore")
	}
	if stack.Active(ctx, "care-db.service") {
		say("Backing up the current data first…")
		if _, err := backup.Create(ctx, b.Cfg.Backup.Dir, "pre-restore", b.State); err != nil {
			return fmt.Errorf("could not back up the current data, so nothing changed: %w", err)
		}
	}
	if err := b.Restore(ctx, bk); err != nil {
		return err
	}
	say("Restored.")
	return nil
}

func rollback(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("rollback", flag.ExitOnError)
	yes := fs.Bool("yes", false, "do not ask")
	parse(fs, args)
	if err := needRoot(); err != nil {
		return err
	}
	b, err := load()
	if err != nil {
		return err
	}
	all, err := backup.List(b.Cfg.Backup.Dir)
	if err != nil {
		return err
	}
	for _, bk := range all {
		if bk.Reason == "pre-update" {
			say("Going back to %s (from before the update): data written since then is lost,", bk.Created.Local().Format(time.DateTime))
			say("but stays in a pre-restore backup.")
			if !*yes && !confirm("Go back?") {
				return errors.New("nothing changed")
			}
			if _, err := backup.Create(ctx, b.Cfg.Backup.Dir, "pre-restore", b.State); err != nil {
				return fmt.Errorf("could not back up the current data, so nothing changed: %w", err)
			}
			return b.Restore(ctx, bk)
		}
	}
	return errors.New("no backup from before an update")
}

func manage(args []string) error {
	if len(args) == 0 {
		return errors.New("which command? e.g. care manage createsuperuser")
	}
	pargs := []string{"exec"}
	if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		pargs = append(pargs, "-it")
	} else {
		pargs = append(pargs, "-i")
	}
	pargs = append(pargs, "care-api", "python", "manage.py")
	c := exec.Command("podman", append(pargs, args...)...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Run()
}

// setupCmd frees Hello's claim, so another phone or computer can set the box up.
func setupCmd(ctx context.Context, args []string) error {
	if len(args) != 1 || args[0] != "reset" {
		return errors.New("usage: care setup reset")
	}
	if err := needRoot(); err != nil {
		return err
	}
	c := http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", paths.P(paths.Socket))
	}}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://seed/local/setup/reset", nil)
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("the agent does not answer (sudo systemctl status care-seed): %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the agent answered %s", resp.Status)
	}
	say("Done. Open Hello again on the phone or computer you want to use.")
	return nil
}

// render writes the box's files for the default config under dir, with placeholder digests
// and a fresh CA. CI checks them with podman's quadlet generator and caddy validate.
func render(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: care render <dir>")
	}
	paths.Root = args[0]
	cfg := config.Default()
	zero := "sha256:" + strings.Repeat("0", 64)
	pins := state.Pins{Images: map[string]string{}, FE: zero}
	for name, ref := range cfg.Images.Map() {
		r, err := oci.Parse(ref)
		if err != nil {
			return err
		}
		pins.Images[name] = r.Pin(zero)
	}
	if _, err := pki.Ensure("ci"); err != nil {
		return err
	}
	out, err := stack.Render(stack.NewModel(cfg, pins, 2048))
	if err != nil {
		return err
	}
	_, err = stack.Write(out)
	return err
}

// parse parses flags wherever they are: "care restore latest --yes" and "care logs api -f".
func parse(fs *flag.FlagSet, args []string) {
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			rest = append(rest, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if f := fs.Lookup(name); f != nil && !strings.Contains(a, "=") {
			if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !bf.IsBoolFlag() {
				if i+1 < len(args) {
					i++
					flags = append(flags, args[i])
				}
			}
		}
	}
	fs.Parse(append(flags, rest...))
}

// waitHealthy waits until a container's health check passes. Units run it before they start
// (see care-api.container); systemd's TimeoutStartSec bounds it.
func waitHealthy(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: care wait-healthy <container>")
	}
	for {
		if exec.CommandContext(ctx, "podman", "healthcheck", "run", args[0]).Run() == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}
