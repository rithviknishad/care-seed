package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/rithviknishad/care-seed/internal/board"
	"github.com/rithviknishad/care-seed/internal/box"
	"github.com/rithviknishad/care-seed/internal/host"
	"github.com/rithviknishad/care-seed/internal/paths"
	"github.com/rithviknishad/care-seed/internal/pki"
	"github.com/rithviknishad/care-seed/internal/stack"
)

type finding struct {
	ok   bool
	warn bool
	what string
	fix  string
}

func doctor(ctx context.Context) error {
	var fs []finding
	add := func(ok bool, what, fix string) { fs = append(fs, finding{ok: ok, what: what, fix: fix}) }
	warn := func(ok bool, what, fix string) { fs = append(fs, finding{ok: ok, warn: true, what: what, fix: fix}) }

	o := host.ReadOS()
	v := host.PodmanVersion(ctx)
	ver := "missing"
	if v != nil {
		ver = fmt.Sprintf("%d.%d", v[0], v[1])
	}
	add(host.PodmanOK(v), fmt.Sprintf("%s, podman %s", o.Pretty, ver),
		fmt.Sprintf("CARE Seed needs podman %d.%d or newer (Debian 13, Ubuntu 24.04 or newer)", host.MinPodman[0], host.MinPodman[1]))
	if v != nil {
		nb, _ := host.Run(ctx, "podman", "info", "--format", "{{.Host.NetworkBackend}}")
		nb = strings.TrimSpace(nb)
		add(nb == "netavark", "container network: "+nb, "install netavark and aardvark-dns (podman uses them when no CNI networks exist), then: sudo care up")
	}
	mem := host.MemoryMB()
	warn(mem >= 1800, fmt.Sprintf("memory: %d MB", mem), "Care needs 2 GB of RAM or more")

	// A board whose boot disk stays read-only: the data disk, and the RAM overlay over the boot disk.
	if bd := board.Load(); bd.ReadOnlyRoot() {
		switch bd.DiskState() {
		case board.DiskNeeded:
			add(false, "Care's data disk", "plug in a USB SSD and open the welcome (https://<box>.local) to set it up")
		case board.DiskMissing:
			add(false, "Care's data disk at "+board.DataMount, "plug the data disk back in and restart the box")
		default:
			add(true, "Care's data disk at "+board.DataMount, "")
			add(board.Overlaid(), "the boot disk is read-only (/ is a RAM overlay over "+paths.SDRoot+")",
				"restart the box; if / stays writable, see why: journalctl -k -b | grep care-overlay")
		}
	}

	var st syscall.Statfs_t
	if err := syscall.Statfs(paths.Var, &st); err == nil {
		free := int64(st.Bavail) * int64(st.Bsize) >> 30
		add(free >= 1, fmt.Sprintf("free disk for %s: %d GB", paths.Var, free), "free some space; Care stops when the disk is full")
		warn(free >= 5, "free disk 5 GB or more", "backups and updates need room")
	}

	ntp, _ := host.Run(ctx, "timedatectl", "show", "-p", "NTPSynchronized", "--value")
	warn(strings.TrimSpace(ntp) == "yes", "clock synchronized ("+time.Now().Format(time.DateTime)+")",
		"connect the box to the internet once, or set the time: sudo timedatectl set-time 'YYYY-MM-DD HH:MM'")
	warn(stack.Active(ctx, "avahi-daemon.service"), "avahi-daemon (the .local name)", "sudo systemctl enable --now avahi-daemon")

	b, err := box.Load()
	add(err == nil, "settings in "+paths.Config, fmt.Sprint(err))
	if c, err := pki.Load(); err == nil {
		days := int(time.Until(c.NotAfter).Hours() / 24)
		add(days > 30, fmt.Sprintf("root certificate valid for %d more days", days), "sudo care up makes a new one after you remove "+paths.CADir)
	} else {
		add(false, "root certificate", "run sudo care up")
	}
	add(stack.Active(ctx, "care-seed.service"), "agent (care-seed.service)", "sudo systemctl restart care-seed.service; then: sudo care logs seed")

	for _, u := range stack.Units(ctx) {
		ok := u.State == "active" && (u.Health == "" || u.Health == "healthy")
		label := u.Name + ": " + u.State
		if u.Health != "" {
			label += ", " + u.Health
		}
		add(ok, label, "sudo care logs "+strings.TrimPrefix(u.Name, "care-"))
	}
	add(stack.CareReady(ctx), "Care answers on its API", "wait a few minutes after a start; else: sudo care logs api beat")
	conn, err := net.DialTimeout("tcp", "127.0.0.1:443", 3*time.Second)
	if err == nil {
		conn.Close()
	}
	add(err == nil, "HTTPS on port 443", "sudo care logs caddy")

	if b != nil {
		ok := !b.State.BackupAt.IsZero() && time.Since(b.State.BackupAt) < 48*time.Hour
		warn(ok, "a backup in the last 2 days", "sudo care backup; check: systemctl status care-backup.timer")
	}

	bad := 0
	for _, f := range fs {
		mark := "✓"
		if !f.ok {
			mark = "✗"
			if f.warn {
				mark = "!"
			} else {
				bad++
			}
		}
		fmt.Printf("%s %s\n", mark, f.what)
		if !f.ok && f.fix != "" {
			fmt.Printf("    → %s\n", f.fix)
		}
	}
	if bad > 0 {
		return fmt.Errorf("%d problems", bad)
	}
	return nil
}

func uninstall(ctx context.Context, args []string) error {
	purge := len(args) > 0 && args[0] == "--purge"
	if err := needRoot(); err != nil {
		return err
	}
	if !confirm("Stop Care and remove CARE Seed's services from this machine?") {
		return errors.New("nothing changed")
	}
	units := []string{"care.target", "care-seed.service", "care-backup.timer", "care-update.timer"}
	for _, c := range stack.Containers {
		units = append(units, "care-"+c+".service")
	}
	stack.Systemctl(ctx, append([]string{"disable", "--now"}, units...)...)
	stack.Systemctl(ctx, append([]string{"stop"}, units...)...)
	// Only the unit files CARE Seed wrote: other units named care* are not ours.
	for _, f := range stack.UnitFiles() {
		os.Remove(paths.P(f))
	}
	stack.Systemctl(ctx, "daemon-reload")
	host.Run(ctx, "podman", "network", "rm", "systemd-care")
	fmt.Println("Removed CARE Seed's services. Care's data stays in", paths.Var, "and", paths.Etc)
	if !purge {
		return nil
	}
	if !confirm("Delete ALL of Care's data on this machine: the database, files, backups in " + paths.Var + ", and " + paths.Etc + "? This cannot be undone.") {
		return errors.New("data kept")
	}
	for _, p := range []string{paths.Var, paths.Etc, paths.Bin} {
		if err := os.RemoveAll(p); err != nil {
			return err
		}
	}
	fmt.Println("Deleted. Container images stay; remove them with: sudo podman image prune -a")
	return nil
}
