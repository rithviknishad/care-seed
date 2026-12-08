package board

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rithviknishad/care-seed/internal/files"
	"github.com/rithviknishad/care-seed/internal/host"
	"github.com/rithviknishad/care-seed/internal/paths"
)

// Care's data disk on a ro-root board: one ext4 partition, mounted by UUID at DataMount. Care's
// settings, the containers' storage and the system journal live in directories on it, bind-mounted
// where the system expects them. Hello's H2 sets the disk up (Attach).

// Label is the file system label of a data disk.
const Label = "care-data"

// MinDisk is the smallest disk Hello offers; under WarnDisk it warns.
const (
	MinDisk  = 4 << 30
	WarnDisk = 32 << 30
)

// Bind is a directory of the data disk mounted elsewhere.
type Bind struct{ Where, Dir string }

// Binds are mounted from the data disk after the disk itself.
var Binds = []Bind{
	{"/etc/care", "etc"},
	{"/var/lib/containers/storage", "containers"},
	{"/var/log/journal", "journal"},
}

// MountPaths are the paths Care's units need on the data disk (RequiresMountsFor=).
func MountPaths() []string {
	out := []string{DataMount}
	for _, b := range Binds {
		if b.Where != "/var/log/journal" {
			out = append(out, b.Where)
		}
	}
	return out
}

// UnitName is the systemd mount unit of path (paths here have no characters that need escaping).
func UnitName(path string) string {
	return strings.ReplaceAll(strings.Trim(path, "/"), "/", "-") + ".mount"
}

// DiskUnit is the file that mounts the data disk. While it exists, the initramfs keeps the boot disk
// read-only (see overlay.sh).
var DiskUnit = paths.Units + "/" + UnitName(DataMount)

// Units returns the mount units for the data disk with uuid, by their path on the box.
func Units(uuid string) map[string][]byte {
	out := map[string][]byte{}
	out[DiskUnit] = fmt.Appendf(nil, `# Written by CARE Seed when this disk was set up for Care (Hello, "Where should Care keep its data?").
# While this file exists, the boot disk stays read-only: the initramfs puts a RAM overlay over it.
[Unit]
Description=Care's data disk

[Mount]
What=/dev/disk/by-uuid/%s
Where=%s
Type=ext4
Options=noatime,nofail

[Install]
WantedBy=local-fs.target
`, uuid, DataMount)
	disk := UnitName(DataMount)
	for _, b := range Binds {
		out[paths.Units+"/"+UnitName(b.Where)] = fmt.Appendf(nil, `# Written by CARE Seed: %[1]s lives on Care's data disk.
[Unit]
Description=Care's data disk: %[1]s
Requires=%[2]s
After=%[2]s

[Mount]
What=%[3]s
Where=%[1]s
Type=none
Options=bind,nofail

[Install]
WantedBy=local-fs.target
`, b.Where, disk, DataMount+"/"+b.Dir)
	}
	return out
}

// Disk states for Hello.
const (
	DiskNone    = ""        // the board needs no data disk
	DiskNeeded  = "needed"  // a ro-root board without a data disk yet: Hello asks for one (H2)
	DiskOK      = "ok"      // the data disk is mounted
	DiskMissing = "missing" // the box has a data disk, but it is not there
)

// DiskState says whether this box has its data disk.
func (b Board) DiskState() string {
	switch {
	case !b.ReadOnlyRoot():
		return DiskNone
	case !files.Exists(paths.P(DiskUnit)):
		return DiskNeeded
	case IsMountPoint(DataMount):
		return DiskOK
	}
	return DiskMissing
}

// IsMountPoint reports whether path is a mount point.
func IsMountPoint(path string) bool {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		// 36 35 98:0 /mnt1 /mnt2 rw,noatime master:1 - ext3 /dev/root rw,errors=continue
		if fl := strings.Fields(sc.Text()); len(fl) > 4 && unescape(fl[4]) == path {
			return true
		}
	}
	return false
}

func unescape(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}

// Disk is a disk Hello can offer for Care's data.
type Disk struct {
	ID            string `json:"id"` // its name in /dev/disk/by-id, or the kernel's name
	Path          string `json:"-"`
	Size          int64  `json:"size_bytes"`
	Model         string `json:"model"`
	Transport     string `json:"transport"` // usb, nvme, sata, …
	HasPartitions bool   `json:"has_partitions"`
}

type lsblkDev struct {
	Name        string     `json:"name"`
	Path        string     `json:"path"`
	Size        int64      `json:"size"`
	Model       string     `json:"model"`
	Vendor      string     `json:"vendor"`
	Tran        string     `json:"tran"`
	Type        string     `json:"type"`
	Mountpoints []*string  `json:"mountpoints"`
	Children    []lsblkDev `json:"children"`
}

func (d lsblkDev) inUse() bool {
	for _, m := range d.Mountpoints {
		if m != nil && *m != "" {
			return true
		}
	}
	for _, c := range d.Children {
		if c.inUse() {
			return true
		}
	}
	return false
}

// Disks lists the disks Care may use: whole disks of MinDisk or more, with nothing mounted (so
// never the boot disk), not RAM or loop devices.
func Disks(ctx context.Context) ([]Disk, error) {
	out, err := host.Run(ctx, "lsblk", "-J", "-b", "-o", "NAME,PATH,SIZE,MODEL,VENDOR,TRAN,TYPE,MOUNTPOINTS")
	if err != nil {
		return nil, err
	}
	disks, err := parseLsblk([]byte(out))
	if err != nil {
		return nil, err
	}
	ids := byID()
	for i := range disks {
		if id := ids[disks[i].Path]; id != "" {
			disks[i].ID = id
		}
	}
	return disks, nil
}

func parseLsblk(data []byte) ([]Disk, error) {
	var doc struct {
		Blockdevices []lsblkDev `json:"blockdevices"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("lsblk: %w", err)
	}
	var disks []Disk
	for _, d := range doc.Blockdevices {
		if d.Type != "disk" || d.Size < MinDisk || d.inUse() || strings.HasPrefix(d.Name, "zram") ||
			strings.HasPrefix(d.Name, "mtd") || strings.Contains(d.Name, "boot") {
			continue
		}
		model := strings.TrimSpace(strings.TrimSpace(d.Vendor) + " " + strings.TrimSpace(d.Model))
		if model == "" {
			model = "Disk " + d.Name
		}
		disks = append(disks, Disk{ID: d.Name, Path: d.Path, Size: d.Size, Model: model, Transport: d.Tran, HasPartitions: len(d.Children) > 0})
	}
	// Largest first: Hello offers the first one.
	sort.SliceStable(disks, func(i, j int) bool { return disks[i].Size > disks[j].Size })
	return disks, nil
}

// byID maps /dev/sdX to its most telling name in /dev/disk/by-id (usb-…, nvme-…, ata-…).
func byID() map[string]string {
	out := map[string]string{}
	entries, _ := os.ReadDir("/dev/disk/by-id")
	rank := func(n string) int {
		for i, p := range []string{"usb-", "nvme-", "ata-", "scsi-", "virtio-"} {
			if strings.HasPrefix(n, p) {
				return i
			}
		}
		return 9
	}
	for _, e := range entries {
		n := e.Name()
		if strings.Contains(n, "-part") || strings.HasPrefix(n, "wwn-") || strings.HasPrefix(n, "nvme-eui") {
			continue
		}
		dev, err := filepath.EvalSymlinks(filepath.Join("/dev/disk/by-id", n))
		if err != nil {
			continue
		}
		if cur, ok := out[dev]; !ok || rank(n) < rank(cur) {
			out[dev] = n
		}
	}
	return out
}

// Attach erases the disk id, makes it Care's data disk, moves this box's settings and data onto it,
// and writes the mount units. step names each stage as it starts: erase, copy, restart. The caller
// restarts the box afterwards: the boot disk is read-only from the next start.
func Attach(ctx context.Context, id string, step func(string)) error {
	if b := Load(); b.DiskState() != DiskNeeded {
		return errors.New("this box does not need a data disk now")
	}
	disks, err := Disks(ctx)
	if err != nil {
		return err
	}
	var d *Disk
	for i := range disks {
		if disks[i].ID == id {
			d = &disks[i]
		}
	}
	if d == nil {
		return fmt.Errorf("the disk %s is not there, or is in use", id)
	}

	step("erase")
	if _, err := host.Run(ctx, "wipefs", "-a", d.Path); err != nil {
		return err
	}
	// udev probes the disk after each change; sfdisk cannot make the kernel re-read a disk it holds.
	host.Run(ctx, "udevadm", "settle")
	if err := run(ctx, "label: gpt\n,,L\n", "sfdisk", "-q", "-W", "always", d.Path); err != nil {
		return err
	}
	var part string
	for i := 0; i < 20; i++ {
		host.Run(ctx, "udevadm", "settle")
		if part, err = firstPartition(ctx, d.Path); err == nil {
			break
		}
		host.Run(ctx, "partx", "-u", d.Path)
		time.Sleep(time.Second)
	}
	if err != nil {
		return err
	}
	if _, err := host.Run(ctx, "mkfs.ext4", "-F", "-q", "-L", Label, "-m", "1", part); err != nil {
		return err
	}
	out, err := host.Run(ctx, "blkid", "-p", "-s", "UUID", "-o", "value", part)
	uuid := strings.TrimSpace(out)
	if err != nil || uuid == "" {
		return fmt.Errorf("the new file system has no UUID: %v", err)
	}

	step("copy")
	mnt := paths.P(paths.Run + "/disk")
	if err := os.MkdirAll(mnt, 0o700); err != nil {
		return err
	}
	if _, err := host.Run(ctx, "mount", part, mnt); err != nil {
		return err
	}
	defer host.Run(context.WithoutCancel(ctx), "umount", mnt)
	// Care's data, then its settings; the containers' storage starts empty (the images stay on the
	// boot disk, a read-only store), and journald makes its own directory.
	if _, err := host.Run(ctx, "cp", "-a", paths.P(paths.Var)+"/.", mnt+"/"); err != nil {
		return err
	}
	for _, b := range Binds {
		if err := os.MkdirAll(filepath.Join(mnt, b.Dir), 0o755); err != nil {
			return err
		}
	}
	if _, err := host.Run(ctx, "cp", "-a", paths.P(paths.Etc)+"/.", mnt+"/etc/"); err != nil {
		return err
	}
	host.Run(ctx, "chown", "root:systemd-journal", mnt+"/journal")
	os.Chmod(mnt+"/journal", 0o2755)
	if _, err := host.Run(ctx, "sync", "-f", mnt); err != nil {
		return err
	}
	for p, data := range Units(uuid) {
		if _, err := files.Write(paths.P(p), data, 0o644); err != nil {
			return err
		}
	}
	units := []string{UnitName(DataMount)}
	for _, b := range Binds {
		units = append(units, UnitName(b.Where))
	}
	if _, err := host.Run(ctx, "systemctl", append([]string{"enable"}, units...)...); err != nil {
		return err
	}
	step("restart")
	return nil
}

// Forget removes the copies on the boot disk of what Attach moved to the data disk: Care's settings
// (with the root certificate's key and the secrets) and data. Call it after Attach, with Care
// stopped, just before the restart.
func Forget(ctx context.Context) {
	for _, dir := range []string{paths.Etc, paths.Var, "/var/lib/containers/storage"} {
		entries, _ := os.ReadDir(paths.P(dir))
		for _, e := range entries {
			os.RemoveAll(filepath.Join(paths.P(dir), e.Name()))
		}
	}
	host.Run(ctx, "sync")
}

func firstPartition(ctx context.Context, dev string) (string, error) {
	// -l: a flat list (without NAME, lsblk prints no tree anyway).
	out, err := host.Run(ctx, "lsblk", "-J", "-l", "-o", "PATH,TYPE", dev)
	if err != nil {
		return "", err
	}
	if p := partitionOf([]byte(out)); p != "" {
		return p, nil
	}
	return "", fmt.Errorf("%s has no partition after partitioning", dev)
}

// partitionOf returns the first partition in lsblk -J -l -o PATH,TYPE output.
func partitionOf(data []byte) string {
	var doc struct {
		Blockdevices []struct {
			Path string `json:"path"`
			Type string `json:"type"`
		} `json:"blockdevices"`
	}
	if json.Unmarshal(data, &doc) == nil {
		for _, d := range doc.Blockdevices {
			if d.Type == "part" {
				return d.Path
			}
		}
	}
	return ""
}

func run(ctx context.Context, stdin, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, out)
	}
	return nil
}
