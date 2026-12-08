package board

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/rithviknishad/care-seed/internal/host"
	"github.com/rithviknishad/care-seed/internal/paths"
)

// The read-only root of a ro-root board. Once the box has its data disk, the initramfs mounts the
// boot disk's root read-only at /run/care-sd and puts a RAM overlay over it as / (overlay.sh): what
// the OS writes is gone at the next start, and Care writes only to its data disk. Care's own unit
// files still change sometimes (an update pins new versions): Persist writes them to the boot disk too.

// OverlayScript is the initramfs-tools script that makes the root read-only (init-bottom).
//
//go:embed overlay.sh
var OverlayScript []byte

// OverlayHook puts what the script needs into the initramfs.
//
//go:embed overlay-hook.sh
var OverlayHook []byte

// Where the image installs them.
const (
	OverlayScriptPath = "/etc/initramfs-tools/scripts/init-bottom/care-overlay"
	OverlayHookPath   = "/etc/initramfs-tools/hooks/care-overlay"
)

// Overlaid reports whether / is the RAM overlay over a read-only boot disk.
func Overlaid() bool { return IsMountPoint(paths.SDRoot) }

// Persist runs fn with the boot disk's root made writable for a moment, so fn can write what must
// outlive a restart. fn gets the root to write under. Without the overlay, nothing happens: the root
// is the boot disk itself.
func Persist(ctx context.Context, fn func(root string) error) error {
	if !Overlaid() {
		return nil
	}
	if _, err := host.Run(ctx, "mount", "-o", "remount,rw", paths.SDRoot); err != nil {
		return fmt.Errorf("cannot write to the boot disk: %w", err)
	}
	err := fn(paths.SDRoot)
	if rerr := remountRO(context.WithoutCancel(ctx)); rerr != nil && err == nil {
		err = rerr
	}
	return err
}

// remountRO makes the boot disk read-only again. The kernel refuses while a file deleted on it is
// still referenced, and the overlay keeps the old files it looked up: free those references first.
func remountRO(ctx context.Context) error {
	var err error
	for i := 0; i < 5; i++ {
		host.Run(ctx, "sync", "-f", paths.SDRoot)
		if _, err = host.Run(ctx, "mount", "-o", "remount,ro", paths.SDRoot); err == nil {
			return nil
		}
		os.WriteFile("/proc/sys/vm/drop_caches", []byte("2\n"), 0o200)
		time.Sleep(time.Second)
	}
	return fmt.Errorf("the boot disk stays writable until the next restart: %w", err)
}

// CopyFile copies the file or symlink at path on / to the same path under root, if it differs.
func CopyFile(root, path string) error {
	dst := filepath.Join(root, path)
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		os.Remove(dst)
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return err
		}
		if cur, err := os.Readlink(dst); err == nil && cur == target {
			return nil
		}
		os.Remove(dst)
		return os.Symlink(target, dst)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if cur, err := os.ReadFile(dst); err == nil && string(cur) == string(data) {
		return nil
	}
	// In place, not through a new file and a rename: the overlay holds the old file, and a deleted
	// file it still holds keeps the boot disk from going back to read-only.
	if dfi, err := os.Lstat(dst); err == nil && dfi.Mode().IsRegular() {
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_TRUNC, 0)
		if err != nil {
			return err
		}
		if _, err := f.Write(data); err != nil {
			f.Close()
			return err
		}
		if err := f.Chmod(fi.Mode().Perm()); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	}
	os.Remove(dst)
	return os.WriteFile(dst, data, fi.Mode().Perm())
}

// Shell runs a command (a shell by default) inside the boot disk's root, writable, so changes to
// the OS outlive a restart: passwords, Wi-Fi, "apt upgrade". They show from the next start.
func Shell(ctx context.Context, args []string) error {
	if !Overlaid() {
		return errors.New("the root is writable here: change the system as usual")
	}
	if len(args) == 0 {
		args = []string{"/bin/bash", "-l"}
	}
	if _, err := host.Run(ctx, "mount", "-o", "remount,rw", paths.SDRoot); err != nil {
		return err
	}
	var mounted []string
	defer func() {
		for i := len(mounted) - 1; i >= 0; i-- {
			host.Run(context.WithoutCancel(ctx), "umount", "-l", mounted[i])
		}
		if err := remountRO(context.WithoutCancel(ctx)); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}()
	for _, m := range []struct{ src, flag string }{{"/dev", "--rbind"}, {"/proc", "--bind"}, {"/sys", "--bind"}, {"/run", "--bind"}} {
		dst := paths.SDRoot + m.src
		if _, err := host.Run(ctx, "mount", m.flag, m.src, dst); err != nil {
			return err
		}
		mounted = append(mounted, dst)
	}
	cmd := exec.CommandContext(ctx, "chroot", append([]string{paths.SDRoot}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), "PS1=(boot disk) \\u@\\h:\\w\\$ ")
	return cmd.Run()
}
