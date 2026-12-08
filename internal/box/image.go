package box

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/rithviknishad/care-seed/internal/board"
	"github.com/rithviknishad/care-seed/internal/buildinfo"
	"github.com/rithviknishad/care-seed/internal/fe"
	"github.com/rithviknishad/care-seed/internal/files"
	"github.com/rithviknishad/care-seed/internal/host"
	"github.com/rithviknishad/care-seed/internal/paths"
	"github.com/rithviknishad/care-seed/internal/state"
)

// FirstBootUnit sets Care up on the first start of an image (care-firstboot.service).
//
//go:embed care-firstboot.service
var FirstBootUnit []byte

// FirstBootPath is where the image has the first-boot unit.
const FirstBootPath = paths.Units + "/care-firstboot.service"

// Seed is what an image was built with (/usr/lib/care/image.json).
type Seed struct {
	Board   string     `json:"board"`
	Version string     `json:"care_seed"`
	BuiltAt time.Time  `json:"built_at"`
	Pins    state.Pins `json:"pins"`
}

// LoadSeed reads the image's seed; ok is false on a box without one.
func LoadSeed() (Seed, bool) {
	var s Seed
	b, err := os.ReadFile(paths.P(paths.ImageSeed))
	if err != nil || json.Unmarshal(b, &s) != nil || len(s.Pins.Images) == 0 {
		return s, false
	}
	return s, true
}

// storageConf points podman of a ro-root board at the images the boot disk carries.
const storageConf = `# Written by CARE Seed ("care up --image") for a board whose boot disk stays read-only.
# Care's images came with the boot disk: a read-only store. Containers run from
# /var/lib/containers/storage, which is on Care's data disk once it has one.
[storage]
driver = "overlay"
runroot = "/run/containers/storage"
graphroot = "/var/lib/containers/storage"

[storage.options]
additionalimagestores = ["` + paths.ImageStore + `"]
`

// PrepareImage readies an OS image for its board ("care up --image"). It runs inside the image's
// root (a chroot) and makes nothing of the box itself: no secrets, root certificate or settings,
// which the first start makes with the box's own name. It installs the packages, pins the latest
// versions, puts the container images and the web app in the image (so the first start needs no
// network), enables care-firstboot.service, and keeps root's password off SSH. Nothing starts.
func (b *Box) PrepareImage(ctx context.Context) error {
	if os.Geteuid() != 0 {
		return errors.New("run it as root, inside the image's root (the image builder does)")
	}
	bd := board.Load()
	if bd.ID == "" {
		return fmt.Errorf("%s is missing: the image builder writes the board profile there first", paths.BoardFile)
	}
	osr := host.ReadOS()
	b.logf("Preparing an image for %s: %s, %s", bd.Name, firstNonEmpty(osr.Pretty, "Linux"), host.Arch())
	// sudo for the box account the welcome sets up (board.SetUpAccount).
	extra := []string{"sudo"}
	if bd.ReadOnlyRoot() {
		// Hello's data-disk step partitions and formats the disk; the initramfs makes the root read-only.
		extra = append(extra, "fdisk", "e2fsprogs", "initramfs-tools")
	}
	if err := host.InstallPackages(ctx, osr, extra...); err != nil {
		return err
	}
	if v := host.PodmanVersion(ctx); !host.PodmanOK(v) {
		return fmt.Errorf("%s ships podman %v; CARE Seed needs %d.%d or newer", osr.Pretty, v, host.MinPodman[0], host.MinPodman[1])
	}
	if _, err := installSelf(); err != nil {
		return err
	}

	b.logf("Looking up the latest versions…")
	pins, err := b.Resolve(ctx)
	if err != nil {
		return err
	}
	b.logf("Downloading the Care web app (%s)", short(b.Cfg.Images.FE+"@"+pins.FE))
	if err := fe.FetchSeed(ctx, b.OCI, b.Cfg.Images.FE, pins.FE); err != nil {
		return err
	}

	// rw boards keep the images where podman keeps its own; ro-root boards in a read-only store
	// that the data disk's container storage reads from.
	store := "/var/lib/containers/storage"
	if bd.ReadOnlyRoot() {
		store = paths.ImageStore
	}
	run := "/run/care-image-podman"
	defer os.RemoveAll(run)
	for _, name := range []string{"postgres", "redis", "s3", "caddy", "care"} {
		ref := pins.Images[name]
		b.logf("Downloading %s", short(ref))
		if _, err := host.Run(ctx, "podman", "--root", store, "--runroot", run, "--storage-driver", "overlay", "pull", "-q", ref); err != nil {
			return err
		}
	}
	// podman's blob cache is no use on the box.
	os.RemoveAll("/var/lib/containers/cache")

	seed := Seed{Board: bd.ID, Version: buildinfo.Version, BuiltAt: time.Now().UTC(), Pins: pins}
	data, _ := json.MarshalIndent(seed, "", "  ")
	if _, err := files.Write(paths.P(paths.ImageSeed), append(data, '\n'), 0o644); err != nil {
		return err
	}
	if _, err := files.Write(paths.P(FirstBootPath), FirstBootUnit, 0o644); err != nil {
		return err
	}
	// Root never signs in with a password over SSH (Armbian's image allows root/1234 until its
	// first login); the welcome sets up the box account "care" instead.
	if _, err := files.Write(paths.P(board.SSHDropInPath), board.SSHDropIn, 0o644); err != nil {
		return err
	}
	if _, err := host.Run(ctx, "systemctl", "enable", "care-firstboot.service"); err != nil {
		return err
	}
	if bd.ReadOnlyRoot() {
		if err := prepareReadOnly(ctx, b); err != nil {
			return err
		}
	}
	host.Run(ctx, "apt-get", "clean")
	b.logf("The image is ready: Care %s, web app %s.", short(pins.Images["care"]), short(pins.FE))
	return nil
}

// prepareReadOnly sets up what a ro-root board needs before it has a data disk: podman reads the
// image's store, and the initramfs can make the root read-only once the data disk exists.
func prepareReadOnly(ctx context.Context, b *Box) error {
	if _, err := files.Write(paths.P("/etc/containers/storage.conf"), []byte(storageConf), 0o644); err != nil {
		return err
	}
	if _, err := files.Write(paths.P(board.OverlayScriptPath), board.OverlayScript, 0o755); err != nil {
		return err
	}
	if _, err := files.Write(paths.P(board.OverlayHookPath), board.OverlayHook, 0o755); err != nil {
		return err
	}
	b.logf("Rebuilding the initramfs (read-only root)…")
	_, err := host.Run(ctx, "update-initramfs", "-u", "-k", "all")
	return err
}
