package board

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	v := Parse([]byte("# a comment\nNAME=\"Radxa ZERO 3E\"\nSTORAGE=ro-root\n  ARCH = arm64 \nX='y z'\nbroken\n"))
	if v["NAME"] != "Radxa ZERO 3E" || v["STORAGE"] != "ro-root" || v["ARCH"] != "arm64" || v["X"] != "y z" {
		t.Errorf("Parse = %v", v)
	}
}

func TestUnits(t *testing.T) {
	u := Units("1234-abcd")
	disk := string(u["/etc/systemd/system/var-lib-care.mount"])
	if !strings.Contains(disk, "What=/dev/disk/by-uuid/1234-abcd\n") || !strings.Contains(disk, "Where=/var/lib/care\n") {
		t.Errorf("disk unit:\n%s", disk)
	}
	etc := string(u["/etc/systemd/system/etc-care.mount"])
	for _, want := range []string{"Requires=var-lib-care.mount", "What=/var/lib/care/etc\n", "Where=/etc/care\n", "Options=bind,nofail"} {
		if !strings.Contains(etc, want) {
			t.Errorf("etc-care.mount lacks %q:\n%s", want, etc)
		}
	}
	if len(u) != 1+len(Binds) {
		t.Errorf("%d units", len(u))
	}
	if got := UnitName("/var/lib/containers/storage"); got != "var-lib-containers-storage.mount" {
		t.Errorf("UnitName = %s", got)
	}
}

// lsblk -J -b -o NAME,PATH,SIZE,MODEL,VENDOR,TRAN,TYPE,MOUNTPOINTS on a Radxa ZERO 3E with an SSD, a
// small stick, and the SD card it boots from.
const lsblkOut = `{"blockdevices": [
  {"name":"sda","path":"/dev/sda","size":256060514304,"model":"Portable SSD T7","vendor":"Samsung ","tran":"usb","type":"disk","mountpoints":[null],
   "children":[{"name":"sda1","path":"/dev/sda1","size":256059465728,"model":null,"vendor":null,"tran":null,"type":"part","mountpoints":[null]}]},
  {"name":"sdb","path":"/dev/sdb","size":16008609792,"model":"Flash Disk","vendor":"USB","tran":"usb","type":"disk","mountpoints":[null]},
  {"name":"sdc","path":"/dev/sdc","size":1000000000,"model":"Tiny","vendor":"","tran":"usb","type":"disk","mountpoints":[null]},
  {"name":"mmcblk1","path":"/dev/mmcblk1","size":31914983424,"model":null,"vendor":null,"tran":null,"type":"disk","mountpoints":[null],
   "children":[{"name":"mmcblk1p1","path":"/dev/mmcblk1p1","size":31897681920,"model":null,"vendor":null,"tran":null,"type":"part","mountpoints":["/run/care-sd"]}]},
  {"name":"mmcblk1boot0","path":"/dev/mmcblk1boot0","size":4194304,"type":"disk","mountpoints":[null]},
  {"name":"zram0","path":"/dev/zram0","size":8000000000,"type":"disk","mountpoints":["[SWAP]"]}
]}`

func TestDisks(t *testing.T) {
	disks, err := parseLsblk([]byte(lsblkOut))
	if err != nil {
		t.Fatal(err)
	}
	if len(disks) != 2 {
		t.Fatalf("disks = %+v, want the SSD and the stick (not the SD card, the tiny disk, boot areas or zram)", disks)
	}
	if d := disks[0]; d.Path != "/dev/sda" || d.Model != "Samsung Portable SSD T7" || !d.HasPartitions || d.Transport != "usb" {
		t.Errorf("first = %+v", d)
	}
	if d := disks[1]; d.Path != "/dev/sdb" || d.HasPartitions {
		t.Errorf("second = %+v", d)
	}
}

func TestPartitionOf(t *testing.T) {
	// lsblk -J -l -o PATH,TYPE /dev/sda, as Armbian trixie's util-linux prints it.
	out := `{"blockdevices": [{"path": "/dev/sda", "type": "disk"},{"path": "/dev/sda1", "type": "part"}]}`
	if got := partitionOf([]byte(out)); got != "/dev/sda1" {
		t.Errorf("partitionOf = %q", got)
	}
	if got := partitionOf([]byte(`{"blockdevices": [{"path": "/dev/sda", "type": "disk"}]}`)); got != "" {
		t.Errorf("no partition: %q", got)
	}
}

// CopyFile updates an existing file in place (the same inode) and copies symlinks as symlinks.
func TestCopyFile(t *testing.T) {
	src, root := t.TempDir(), t.TempDir()
	f := filepath.Join(src, "unit")
	os.WriteFile(f, []byte("new"), 0o644)
	dst := filepath.Join(root, f)
	os.MkdirAll(filepath.Dir(dst), 0o755)
	os.WriteFile(dst, []byte("old, longer"), 0o644)
	before, _ := os.Stat(dst)
	if err := CopyFile(root, f); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(dst)
	if b, _ := os.ReadFile(dst); string(b) != "new" || !os.SameFile(before, after) {
		t.Errorf("content %q, same file %v", b, os.SameFile(before, after))
	}
	link := filepath.Join(src, "link")
	os.Symlink("/usr/lib/x", link)
	if err := CopyFile(root, link); err != nil {
		t.Fatal(err)
	}
	if target, _ := os.Readlink(filepath.Join(root, link)); target != "/usr/lib/x" {
		t.Errorf("symlink -> %q", target)
	}
	os.Remove(link)
	if err := CopyFile(root, link); err != nil || fileExists(filepath.Join(root, link)) {
		t.Errorf("a removed file stays: %v", err)
	}
}

func fileExists(p string) bool { _, err := os.Lstat(p); return err == nil }

func TestBoxAccountFiles(t *testing.T) {
	dir := t.TempDir()
	passwd := filepath.Join(dir, "passwd")
	os.WriteFile(passwd, []byte("root:x:0:0:root:/root:/bin/bash\ncare:x:1001:1001:Care box account:/home/care:/bin/bash\n"), 0o644)
	if f := passwdEntry(passwd, "care"); f == nil || f[2] != "1001" || f[4] != boxComment || f[5] != "/home/care" {
		t.Errorf("passwdEntry = %v", f)
	}
	if passwdEntry(passwd, "pi") != nil {
		t.Error("found a missing user")
	}
	home := filepath.Join(dir, "home")
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample dev@laptop"
	for i := 0; i < 2; i++ {
		if err := addKey(home, key, os.Getuid(), os.Getgid()); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(filepath.Join(home, ".ssh", "authorized_keys"))
	if string(b) != key+"\n" {
		t.Errorf("authorized_keys = %q (the key once)", b)
	}
	if fi, _ := os.Stat(filepath.Join(home, ".ssh", "authorized_keys")); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	if !strings.Contains(string(SSHDropIn), "\nPermitRootLogin prohibit-password\n") {
		t.Error("the image's sshd drop-in")
	}
}
