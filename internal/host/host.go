// Package host knows the machine: its OS, memory, addresses, and how to install packages.
package host

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// OS is the part of /etc/os-release that CARE Seed uses.
type OS struct {
	ID, IDLike, VersionID, Pretty string
}

// ReadOS parses /etc/os-release.
func ReadOS() OS {
	var o OS
	b, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return o
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"'`)
		switch k {
		case "ID":
			o.ID = v
		case "ID_LIKE":
			o.IDLike = v
		case "VERSION_ID":
			o.VersionID = v
		case "PRETTY_NAME":
			o.Pretty = v
		}
	}
	return o
}

// Family returns "debian", "fedora" or "" for the package manager to use.
func (o OS) Family() string {
	ids := o.ID + " " + o.IDLike
	switch {
	case strings.Contains(ids, "debian") || strings.Contains(ids, "ubuntu"):
		return "debian"
	case strings.Contains(ids, "fedora") || strings.Contains(ids, "rhel") || strings.Contains(ids, "centos"):
		return "fedora"
	}
	return ""
}

// Arch returns amd64 or arm64.
func Arch() string { return runtime.GOARCH }

// MemoryMB returns the total RAM.
func MemoryMB() int {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == "MemTotal:" {
			kb, _ := strconv.Atoi(f[1])
			return kb / 1024
		}
	}
	return 0
}

// Hostname returns the short host name as a valid DNS label (what avahi publishes as
// <name>.local). Characters a label cannot hold become dashes; an empty name becomes "care".
func Hostname() string {
	h, _ := os.Hostname()
	h, _, _ = strings.Cut(strings.ToLower(h), ".")
	var b strings.Builder
	for _, r := range h {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 63 {
		out = strings.Trim(out[:63], "-")
	}
	if out == "" {
		return "care"
	}
	return out
}

// skipIface matches interfaces that are not the LAN: containers, VPNs, bridges.
var skipIface = regexp.MustCompile(`^(lo|podman|veth|cni|docker|br-|virbr|tun|tap|wg|tailscale|zt)`)

// LANIPs returns the IPv4 addresses of the box on its real interfaces, sorted.
func LANIPs() []string {
	var out []string
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || skipIface.MatchString(i.Name) {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || n.IP.IsLinkLocalUnicast() {
				continue
			}
			out = append(out, n.IP.String())
		}
	}
	sort.Strings(out)
	return out
}

// Run runs a command and returns its combined output. The error names the command and holds
// the last lines of output.
func Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, tail(string(out), 15))
	}
	return string(out), nil
}

// RunTo runs a command with its output on the terminal (for long steps like apt-get).
func RunTo(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// Has reports whether a command is on PATH.
func Has(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// PodmanVersion returns podman's version as [major, minor], or nil if podman is missing.
func PodmanVersion(ctx context.Context) []int {
	// "podman version 5.4.2": --version needs no runtime (it also works in an image's chroot).
	out, err := Run(ctx, "podman", "--version")
	f := strings.Fields(out)
	if err != nil || len(f) == 0 {
		return nil
	}
	parts := strings.SplitN(f[len(f)-1], ".", 3)
	if len(parts) < 2 {
		return nil
	}
	maj, _ := strconv.Atoi(parts[0])
	min, _ := strconv.Atoi(parts[1])
	return []int{maj, min}
}

// MinPodman is the oldest podman CARE Seed runs on: quadlet .network files and Notify=healthy work
// there, and it is the podman of Ubuntu 24.04 LTS. Debian 12 (podman 4.3) has no quadlets.
var MinPodman = []int{4, 9}

// PodmanOK reports whether v is MinPodman or newer.
func PodmanOK(v []int) bool {
	return v != nil && (v[0] > MinPodman[0] || (v[0] == MinPodman[0] && v[1] >= MinPodman[1]))
}

// Packages CARE Seed needs, per package manager.
var packages = map[string][]string{
	// netavark runs nft (or iptables on older releases) for the container network and ports.
	// catatonit is the init RunInit=true uses for Care's containers.
	"debian": {"podman", "netavark", "aardvark-dns", "catatonit", "nftables", "iptables", "avahi-daemon", "libnss-mdns", "rsync", "ca-certificates"},
	"fedora": {"podman", "netavark", "aardvark-dns", "catatonit", "nftables", "iptables", "avahi", "nss-mdns", "rsync", "ca-certificates"},
}

// InstallPackages installs what CARE Seed needs with the distro's package manager, and extra.
func InstallPackages(ctx context.Context, o OS, extra ...string) error {
	pk, ok := packages[o.Family()]
	pk = append(append([]string{}, pk...), extra...)
	if !ok {
		return fmt.Errorf("%s is not supported yet: install podman 4.9 or newer, avahi-daemon and rsync, then run care up again", o.Pretty)
	}
	switch o.Family() {
	case "debian":
		env := []string{"DEBIAN_FRONTEND=noninteractive"}
		if err := runEnv(ctx, env, "apt-get", "update", "-q"); err != nil {
			return err
		}
		return runEnv(ctx, env, "apt-get", append([]string{"install", "-y", "-q", "--no-install-recommends"}, pk...)...)
	default:
		return RunTo(ctx, "dnf", append([]string{"install", "-y"}, pk...)...)
	}
}

func runEnv(ctx context.Context, env []string, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

// PortUser returns the process that listens on a TCP port, or "".
func PortUser(ctx context.Context, port int) string {
	out, err := Run(ctx, "ss", "-Htlnp", fmt.Sprintf("sport = :%d", port))
	if err != nil || strings.TrimSpace(out) == "" {
		return ""
	}
	if m := regexp.MustCompile(`users:\(\("([^"]+)"`).FindStringSubmatch(out); m != nil {
		return m[1]
	}
	return "another program"
}

// HasCatatonit reports whether podman's init (for RunInit=true) is installed.
func HasCatatonit() bool {
	for _, p := range []string{"/usr/libexec/podman/catatonit", "/usr/bin/catatonit", "/usr/libexec/catatonit/catatonit"} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return Has("catatonit")
}
