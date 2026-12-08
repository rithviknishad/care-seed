# Boards and images

A board is a profile in [`boards/`](../boards): the vendor's OS image (URL and SHA-256), the architecture, the root
partition, and a storage profile. One builder turns the vendor's image into a CARE Seed image; there is no OS of our
own. Each release attaches an image per board.

| Board | Profile | Base | Storage |
|---|---|---|---|
| Raspberry Pi 4 and Pi 5 | `rpi` | Raspberry Pi OS Lite (64-bit, trixie) | `rw`: everything on the boot disk. An SD card works for trying Care; a clinic should boot from an SSD or NVMe. |
| Radxa ZERO 3E, 2 GB or more | `radxa-zero3` | Armbian trixie minimal (mainline kernel) | `ro-root`: the SD card stays read-only; Care's data, settings, containers and logs live on a USB disk. |
| Anything else (amd64, other arm64) | none | Debian 13, Ubuntu 24.04 or newer | `rw`: use [`install.sh`](install.md) |

## Flash and start

1. Download `care-seed-<version>-<board>.img.xz` from the [latest release](https://github.com/rithviknishad/care-seed/releases/latest).
2. Write it to the card or disk:
   - **Raspberry Pi:** use Raspberry Pi Imager with CARE Seed's repository, so Imager can set the host name, a user
     and password, Wi-Fi and SSH (its "customisation"):
     ```bash
     rpi-imager --repo https://github.com/rithviknishad/care-seed/releases/latest/download/os_list.json
     ```
     On Windows and macOS, start Imager with the same `--repo` option from a terminal. Any other tool (balenaEtcher,
     `dd`) works too, without the customisation.
   - **Radxa ZERO 3E:** balenaEtcher, Raspberry Pi Imager ("Use custom"), or `xz -dc <image> | sudo dd of=/dev/<card> bs=4M`.
3. Start the box with a network cable. The first start takes a few minutes: the OS grows to fill the card, then Care
   sets itself up from what the image carries (no internet needed).
4. On a phone or computer on the same network, open **`https://care.local`** (or the name you gave in Imager, or the
   box's IP address). Care's welcome takes it from there.

## Sign in to the box (SSH)

For maintenance, the welcome sets up an account on the box itself, **`care`**, when you create your Care account (H6):

- it signs in with the same password as your Care account (turn that off under **More options**);
- under **More options** you can also paste an SSH public key (one line from a `.pub` file); it signs in as `care` too;
- it may use `sudo` without a password, and the welcome turns SSH on.

```bash
ssh care@care.local
```

Changing your password in Care later does not change the box's; change it on the box (`sudo passwd care`, and on a
board whose SD card stays read-only, `sudo care os passwd care`).

Root never signs in with a password over SSH: every image has `PermitRootLogin prohibit-password`
(`/etc/ssh/sshd_config.d/10-care-seed.conf`). Armbian's own image would allow `root` with the password `1234` until
its first login; with CARE Seed that works on the console only. The vendor's other accounts stay as they are: on
Raspberry Pi OS, the user you set in Imager.

## What the image has

The vendor's image, plus what `care up --image` adds in its chroot: `podman` and the other packages `care up`
installs, `/usr/local/bin/care`, and in `/usr/lib/care/`:

| Path | Holds |
|---|---|
| `board.conf` | The board profile |
| `image.json` | The versions the image was built with (Care, its web app, PostgreSQL, Redis, versitygw, Caddy, by digest) |
| `fe/<digest>/` | The web app |
| `images/` | `ro-root` boards: the container images, a read-only podman store (`/etc/containers/storage.conf`) |

On `rw` boards the container images are in podman's own store (`/var/lib/containers/storage`).
`care-firstboot.service` runs `care up` once, at the first start, after Imager's customisation (cloud-init): it makes
this box's secrets and root certificate with its own name, and starts Care with the image's versions. Nothing of the box
itself (secrets, keys, settings) is in the image.

## Boards whose boot disk stays read-only (`ro-root`)

SD cards wear out and break when power is cut while they write. On a `ro-root` board, Care never writes to the SD card:

1. **Before the data disk.** The first start is like any other board's, except that Care's database and services wait
   for their disk. Only the welcome runs.
2. **The welcome asks for a disk** (after the language): "Where should Care keep its data?". It lists the USB and NVMe
   disks that are plugged in (never the SD card). The chosen disk is erased, gets one ext4 partition labelled
   `care-data`, and Care's settings and data move onto it. The box then restarts, and the welcome carries on by itself.
3. **From then on**, the box starts with:
   - the SD card's root mounted read-only at `/run/care-sd`, with a RAM overlay as `/`: what the OS writes (logs of
     other programs, temporary files) is gone at the next start;
   - the data disk at `/var/lib/care`, mounted by UUID (`var-lib-care.mount`); `/etc/care`, the containers' storage
     (`/var/lib/containers/storage`) and the system journal (`/var/log/journal`) are directories on it,
     bind-mounted where the system expects them;
   - Care's containers require these mounts: without the disk, Care does not start.

Check it with `findmnt /` (an `overlay`), `findmnt /run/care-sd` (`ro`) and `findmnt /var/lib/care`.

| You want to | Do |
|---|---|
| Change the OS for good (passwords, Wi-Fi, more SSH keys, `apt upgrade`) | `sudo care os` opens a shell on the SD card itself (writable while it runs), or `sudo care os apt upgrade` runs one command; restart afterwards. |
| Start once with a writable root | add `care.rw` to `extraargs=` in `/boot/armbianEnv.txt` (with `sudo care os`), and restart |
| Update Care | `sudo care update`, as on any box: the new images go to the data disk, the new versions' units to the SD card |

Power: the Radxa ZERO 3E's USB 3.0 port supplies at most 500 mA, too little for most SSDs. Use an SSD in a
self-powered enclosure, or behind a powered USB hub. 1 GB boards are too small for Care.

## Build an image

On an arm64 machine (an Apple-silicon Mac with Docker Desktop, or arm64 Linux with Docker):

```bash
image/build.sh rpi
```

It builds `care` for linux/arm64, then runs [`image/builder.sh`](../image/builder.sh) in a privileged Debian
container: download the base image (cached) → check its SHA-256 → grow it → loop-mount it → `care up --image` in a
chroot (packages, the latest Care and web app by digest, the container images) → shrink → xz. The output is in
`image/out/`: the `.img.xz`, its `.sha256`, a `.json` manifest (base image, versions by digest, sizes and SHA-256 of
the unpacked image), the build log, and `os_list.json` for Raspberry Pi Imager. The download cache and scratch space
live in the Docker volume `care-seed-image-work` (`docker volume rm care-seed-image-work` when done).

CI builds both images on an arm64 runner for each release (`.github/workflows/image.yml`, called by `release.yml`), and
for pull requests that change them.

An image pins the newest Care and web app at build time: two builds of the same commit differ in those versions only,
and the manifest names them.

A new board is a new profile: copy one of `boards/*.conf`, point it at the vendor's image and its SHA-256, and say
which partition is the root (the last one; the builder grows it) and which storage profile it uses.

## Try an image in QEMU

[`test/image/qemu.sh`](../test/image/qemu.sh) boots an image in QEMU's arm64 `virt` machine with Debian's generic
kernel, without network access for the guest:

```bash
test/image/run.sh image/out/care-seed-dev-rpi.img.xz        # Hello at https://localhost:8443
test/image/run.sh image/out/care-seed-dev-radxa-zero3.img.xz ssd   # with an empty USB disk for the welcome's disk step
RTC=2025-01-01 test/image/run.sh image/out/care-seed-dev-rpi.img.xz   # a wrong clock: the welcome asks for the time
REUSE=1 test/image/run.sh image/out/care-seed-dev-radxa-zero3.img.xz ssd   # restart the same disks
NODE_PATH=<playwright>/node_modules node test/box/welcome.cjs https://localhost:8443   # walk the welcome
```

The guest is emulated (no KVM in Docker Desktop): it starts in a few minutes, but Care's first migrate takes an hour
or more. It checks the image's OS, Care's first start, Imager's customisation (cloud-init) and, for `ro-root` boards, the
data disk and the read-only root. It does not check the board's own kernel, boot loader or hardware: that needs the
board.
