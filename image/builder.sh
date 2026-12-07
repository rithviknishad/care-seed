#!/bin/bash
# CARE Seed image builder: customizes a board vendor's own OS image (boards/<board>.conf) instead of
# building an OS. Runs as root on Linux (image/build.sh runs it in a container):
#
#   download → check the SHA-256 → grow → loop mount → chroot "care up --image" (packages, the
#   images and the web app) → shrink → xz
#
# Usage: builder.sh <board> <care binary for the board> <out dir> [version]
# Env: WORK (default /work: the download cache and scratch space; needs ~10 GB),
#      IMAGE_URL (where the .img.xz will be published, for Raspberry Pi Imager's os_list.json).
#
# The chroot runs the board's own binaries: build on an arm64 machine (or one with qemu-user
# binfmt for arm64). Each build resolves the newest Care and web app, so two builds of the same
# commit differ only in those versions and the build time; the manifest names them.
set -euo pipefail

board="${1:?usage: builder.sh <board> <care binary> <out dir> [version]}"
bin="${2:?care binary}"
out="${3:?out dir}"
version="${4:-dev}"
src="$(cd "$(dirname "$0")/.." && pwd)"
work="${WORK:-/work}"
grow_mb=6144

log() { printf '[image %s] %s\n' "$(date -u +%H:%M:%S)" "$*"; }
die() { printf '[image] error: %s\n' "$*" >&2; exit 1; }

conf="$src/boards/$board.conf"
[ -f "$conf" ] || die "no board profile $conf"
# shellcheck source=/dev/null
. "$conf"
: "${NAME:?}" "${ARCH:?}" "${BASE_URL:?}" "${BASE_SHA256:?}" "${ROOT_PART:?}" "${STORAGE:?}"
[ -x "$bin" ] || die "$bin is not an executable"
host_arch="$(dpkg --print-architecture 2>/dev/null || uname -m)"
case "$host_arch" in aarch64) host_arch=arm64 ;; x86_64) host_arch=amd64 ;; esac
if [ "$host_arch" != "$ARCH" ] && [ ! -e "/proc/sys/fs/binfmt_misc/qemu-aarch64" ]; then
	die "the $board image runs $ARCH programs in its chroot: build on $ARCH, or register qemu-user binfmt"
fi

name="care-seed-$version-$board"
mkdir -p "$work/cache" "$out"
img="$work/$name.img"
mnt="$work/mnt-$board"

# ---------------------------------------------------------------- download and check
base="$work/cache/$(basename "$BASE_URL")"
if ! echo "$BASE_SHA256  $base" | sha256sum -c --status 2>/dev/null; then
	log "downloading $BASE_URL"
	curl -fL --retry 5 --retry-all-errors -o "$base.part" "$BASE_URL"
	echo "$BASE_SHA256  $base.part" | sha256sum -c --status || die "$(basename "$base") does not match BASE_SHA256 in $conf"
	mv "$base.part" "$base"
fi
log "base image $(basename "$base"): SHA-256 matches"

# ---------------------------------------------------------------- grow
log "unpacking and growing by $grow_mb MiB"
xz -T0 -dc "$base" > "$img"
truncate -s "+${grow_mb}M" "$img"
label="$(sfdisk -J "$img" | jq -r .partitiontable.label)"
[ "$label" = gpt ] && sfdisk -q --relocate gpt-bak-std "$img"
echo ", +" | sfdisk -q -N "$ROOT_PART" "$img"

part_offset() { sfdisk -J "$img" | jq ".partitiontable.partitions[$(($1 - 1))].start * 512"; }
part_size() { sfdisk -J "$img" | jq ".partitiontable.partitions[$(($1 - 1))].size * 512"; }

# In a container /dev holds only the loop devices that existed when it started: add the nodes.
for i in $(seq 0 63); do [ -e "/dev/loop$i" ] || mknod "/dev/loop$i" b 7 "$i" 2> /dev/null || true; done
loops=()
mounts=()
cleanup() {
	set +e
	for ((i = ${#mounts[@]} - 1; i >= 0; i--)); do umount -l "${mounts[i]}" 2>/dev/null; done
	for l in "${loops[@]}"; do losetup -d "$l" 2>/dev/null; done
}
trap cleanup EXIT

# Sets LOOP to a new loop device over partition $1 (not in a subshell: cleanup needs the list).
loop_part() {
	LOOP="$(losetup -f --show -o "$(part_offset "$1")" --sizelimit "$(part_size "$1")" "$img")"
	loops+=("$LOOP")
}
mount_at() {
	mkdir -p "$2"
	mount "$1" "$2"
	mounts+=("$2")
}

loop_part "$ROOT_PART"
root_loop="$LOOP"
e2fsck -fy "$root_loop" > /dev/null || [ $? -le 1 ] || die "e2fsck found errors in the base image"
resize2fs -p "$root_loop" > /dev/null
mount_at "$root_loop" "$mnt"
if [ -n "${BOOT_PART:-}" ]; then
	loop_part "$BOOT_PART"
	mount_at "$LOOP" "$mnt${BOOT_DIR:?BOOT_DIR}"
fi

# ---------------------------------------------------------------- chroot: care up --image
mount -t proc proc "$mnt/proc"
mounts+=("$mnt/proc")
for d in /dev /dev/pts /sys; do
	mount --bind "$d" "$mnt$d"
	mounts+=("$mnt$d")
done
mount -t tmpfs tmpfs "$mnt/run"
mounts+=("$mnt/run")
mkdir -p "$mnt/run/systemd/resolve"
cp -L /etc/resolv.conf "$mnt/run/systemd/resolve/stub-resolv.conf"
resolv_saved=""
if [ -e "$mnt/etc/resolv.conf" ] || [ -L "$mnt/etc/resolv.conf" ]; then
	mv "$mnt/etc/resolv.conf" "$mnt/etc/resolv.conf.care-seed"
	resolv_saved=1
fi
cp -L /etc/resolv.conf "$mnt/etc/resolv.conf"
# Services the packages bring must not start in the chroot.
printf '#!/bin/sh\nexit 101\n' > "$mnt/usr/sbin/policy-rc.d"
chmod 0755 "$mnt/usr/sbin/policy-rc.d"

install -D -m 0755 "$bin" "$mnt/usr/local/bin/care"
mkdir -p "$mnt/usr/lib/care"
{ cat "$conf"; echo "BOARD=$board"; } > "$mnt/usr/lib/care/board.conf"
# The default name on the network is care.local (Raspberry Pi Imager can set another).
echo care > "$mnt/etc/hostname"
sed -i -E 's/^(127\.0\.1\.1\s+).*/\1care/' "$mnt/etc/hosts"
grep -q '^127\.0\.1\.1' "$mnt/etc/hosts" || echo "127.0.1.1	care" >> "$mnt/etc/hosts"

log "care up --image"
chroot "$mnt" /usr/local/bin/care up --image 2>&1 | tee "$out/$name.log"
[ "${PIPESTATUS[0]}" -eq 0 ] || die "care up --image failed"

# Board quirks from the profile.
if [ -n "${CMDLINE_ADD:-}" ]; then
	cmdline="$mnt${BOOT_DIR:?}/cmdline.txt"
	for arg in $CMDLINE_ADD; do grep -qw -- "$arg" "$cmdline" || sed -i "1s|\$| $arg|" "$cmdline"; done
	log "cmdline.txt: $(cat "$cmdline")"
fi
for unit in ${DISABLE_UNITS:-}; do
	chroot "$mnt" systemctl disable "$unit" 2> /dev/null || true
done

rm -f "$mnt/usr/sbin/policy-rc.d" "$mnt/etc/resolv.conf"
[ -n "$resolv_saved" ] && mv "$mnt/etc/resolv.conf.care-seed" "$mnt/etc/resolv.conf"
rm -rf "$mnt/var/lib/apt/lists/"* "$mnt/var/cache/apt/"*.bin "$mnt/tmp/"* "$mnt/root/.cache"
seed="$(cat "$mnt/usr/lib/care/image.json")"
du -sh "$mnt/var/lib/containers/storage" "$mnt/usr/lib/care" 2> /dev/null || true

for ((i = ${#mounts[@]} - 1; i >= 0; i--)); do umount "${mounts[i]}"; done
mounts=()

# ---------------------------------------------------------------- shrink
log "shrinking"
e2fsck -fy "$root_loop" > /dev/null || [ $? -le 1 ] || die "e2fsck found errors after the build"
resize2fs -M "$root_loop" > /dev/null 2>&1
# Some room for the first start before the OS grows the root to the whole disk.
blocks="$(dumpe2fs -h "$root_loop" 2> /dev/null | awk -F: '/^Block count/ { gsub(/ /, "", $2); print $2 }')"
bsize="$(dumpe2fs -h "$root_loop" 2> /dev/null | awk -F: '/^Block size/ { gsub(/ /, "", $2); print $2 }')"
resize2fs "$root_loop" $((blocks + 256 * 1024 * 1024 / bsize)) > /dev/null
blocks="$(dumpe2fs -h "$root_loop" 2> /dev/null | awk -F: '/^Block count/ { gsub(/ /, "", $2); print $2 }')"
for l in "${loops[@]}"; do losetup -d "$l"; done
loops=()
sectors=$((blocks * bsize / 512))
start=$(($(part_offset "$ROOT_PART") / 512))
echo ", $sectors" | sfdisk -q -N "$ROOT_PART" "$img"
end=$((start + sectors))
if [ "$label" = gpt ]; then
	# Cutting the file drops the backup GPT, and the primary one still describes the larger disk:
	# write the same table again (disk and partition GUIDs kept) for the new size. It touches only
	# the first 34 sectors and the last 33; the boot loader sits in between.
	table="$(sfdisk -d "$img" | grep -v -E '^(device|last-lba):')"
	truncate -s $(((end + 34) * 512)) "$img"
	echo "$table" | sfdisk -q "$img"
	sfdisk --verify "$img" | grep -q 'No errors' || die "the shrunk image's partition table does not verify"
else
	truncate -s $((end * 512)) "$img"
fi

# ---------------------------------------------------------------- outputs
log "computing checksums"
extract_size="$(stat -c %s "$img")"
extract_sha256="$(sha256sum "$img" | cut -d' ' -f1)"
log "compressing (xz)"
xz -T0 -6 -f -c "$img" > "$out/$name.img.xz"
rm -f "$img"
download_size="$(stat -c %s "$out/$name.img.xz")"
(cd "$out" && sha256sum "$name.img.xz" > "$name.img.xz.sha256")
built_at="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
jq -n --arg board "$board" --arg name "$NAME" --arg version "$version" --arg base "$BASE_URL" \
	--arg base_sha256 "$BASE_SHA256" --arg storage "$STORAGE" --arg built_at "$built_at" \
	--argjson extract_size "$extract_size" --arg extract_sha256 "$extract_sha256" \
	--argjson download_size "$download_size" --argjson seed "$seed" \
	'{board: $board, name: $name, care_seed: $version, storage: $storage, base: $base, base_sha256: $base_sha256,
	  built_at: $built_at, extract_size: $extract_size, extract_sha256: $extract_sha256,
	  image_download_size: $download_size, pins: $seed.pins}' > "$out/$name.json"

# Raspberry Pi Imager's repository file: Imager customises (user, Wi-Fi, SSH, host name) only
# images it lists from a repository with init_format, through cloud-init on the boot partition.
if [ -n "${IMAGER_DEVICES:-}" ]; then
	url="${IMAGE_URL:-https://github.com/rithviknishad/care-seed/releases/download/$version/$name.img.xz}"
	jq -n --arg name "Care ($NAME)" --arg url "$url" --arg date "${built_at%%T*}" \
		--arg desc "Raspberry Pi OS Lite (64-bit) with Care, the open-source EMR of the Open Healthcare Network. Works without internet. After the first start, open https://<host name>.local (https://care.local by default) on a phone or computer on the same network." \
		--argjson extract_size "$extract_size" --arg extract_sha256 "$extract_sha256" \
		--argjson download_size "$download_size" --arg devices "$IMAGER_DEVICES" \
		'{os_list: [{name: $name, description: $desc, url: $url,
		  icon: "https://raw.githubusercontent.com/rithviknishad/care-seed/main/image/icon.png",
		  website: "https://github.com/rithviknishad/care-seed", release_date: $date,
		  extract_size: $extract_size, extract_sha256: $extract_sha256, image_download_size: $download_size,
		  init_format: "cloudinit-rpi", devices: ($devices | split(" ")), architecture: "armv8", capabilities: []}]}' \
		> "$out/os_list.json"
fi
log "done: $out/$name.img.xz ($download_size bytes; $extract_size unpacked, SHA-256 $extract_sha256)"
