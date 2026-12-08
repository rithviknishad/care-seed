#!/bin/bash
# Boots a CARE Seed board image in QEMU (arm64 "virt" machine), without network access for the
# guest: the first start must need none. Runs in the container of test/image/Containerfile
# (test/image/run.sh starts it). The board's own kernel and firmware are not used: QEMU cannot
# emulate a Raspberry Pi 5 or an RK3566, so this checks the image's own OS, Care's first start,
# Raspberry Pi Imager's customisation (cloud-init) and, for ro-root boards, the data disk and the
# read-only root, but not the board's boot chain or hardware.
#
# Usage: qemu.sh <image .img.xz> [ssd]
#   ssd: attach an empty 64 GB USB disk (for Hello's data-disk step on ro-root boards).
# REUSE=1 starts the disks of the last run again (a restart), INITRD=<file> another initramfs,
# APPEND=<args> more kernel arguments, RTC=2025-01-01 a wrong clock (for Hello's H0).
# The guest's HTTPS is on port 8443 of this container, HTTP on 8080, SSH on 2222. The serial console
# goes to /work/qemu-<name>.log. The disk images stay in /work until the next run.
set -euo pipefail
image="${1:?usage: qemu.sh <image .img.xz> [ssd]}"
name="$(basename "$image" .img.xz)"
work="${WORK:-/work}"
img="$work/qemu-$name.img"
ssd_img="$work/qemu-ssd.img"
# In a container /dev holds only the loop devices that existed when it started: add the nodes.
for i in $(seq 0 63); do [ -e "/dev/loop$i" ] || mknod "/dev/loop$i" b 7 "$i" 2> /dev/null || true; done
log() { printf '[qemu] %s\n' "$*"; }
part() { sfdisk -J "$img" | jq -r ".partitiontable.partitions[$(($1 - 1))].$2"; }
root_part() { sfdisk -J "$img" | jq '.partitiontable.partitions | length'; }
loop_part() { losetup -f --show -o $(($(part "$1" start) * 512)) --sizelimit $(($(part "$1" size) * 512)) "$img"; }

# A fresh copy of the image, grown by 8 GB, with the generic kernel's modules and, on Raspberry Pi OS,
# what Raspberry Pi Imager writes for its customisation.
prepare() {
	log "unpacking $name and growing it by 8 GB"
	xz -T0 -dc "$image" > "$img"
	truncate -s +8G "$img"
	if [ "$(sfdisk -J "$img" | jq -r .partitiontable.label)" = gpt ]; then
		sfdisk -q --relocate gpt-bak-std "$img"
	fi
	local rp loop mnt="$work/qemu-mnt"
	rp="$(root_part)"
	echo ", +" | sfdisk -q -N "$rp" "$img"
	loop="$(loop_part "$rp")"
	mkdir -p "$mnt"
	e2fsck -fy "$loop" > /dev/null || true
	resize2fs "$loop" > /dev/null
	mount "$loop" "$mnt"
	# The guest needs the generic kernel's modules (virtio, netfilter, overlay): only this copy gets them.
	cp -a "/lib/modules/$(ls /lib/modules)" "$mnt/lib/modules/"
	if [ "$rp" -gt 1 ] && [ -d "$mnt/boot/firmware" ]; then
		imager_customisation
	fi
	umount "$mnt"
	losetup -d "$loop"
}

# Raspberry Pi Imager 2 writes cloud-init files to the boot partition: a host name, a user with a
# password, SSH.
imager_customisation() {
	local bl boot="$work/qemu-boot"
	bl="$(loop_part 1)"
	mkdir -p "$boot"
	mount "$bl" "$boot"
	cat > "$boot/user-data" <<EOT
#cloud-config
hostname: carebox
manage_etc_hosts: true
users:
  - name: tester
    groups: users,adm,dialout,audio,netdev,video,plugdev,cdrom,games,input,gpio,spi,i2c,render,sudo
    shell: /bin/bash
    lock_passwd: false
    passwd: $(openssl passwd -6 'care-test-only')
    sudo: ALL=(ALL) NOPASSWD:ALL
ssh_pwauth: true
enable_ssh: true
timezone: Asia/Kolkata
EOT
	echo "instance-id: care-seed-qemu-$(date +%s)" > "$boot/meta-data"
	umount "$boot"
	losetup -d "$bl"
	log "wrote Imager-like cloud-init (host name carebox, user tester)"
}

if [ "${REUSE:-0}" = 1 ]; then
	[ -f "$img" ] || { echo "no disk of an earlier run: $img" >&2; exit 1; }
	log "starting the disks of the last run again"
else
	prepare
fi
uuid="$(blkid -p -s UUID -o value -O $(($(part "$(root_part)" start) * 512)) "$img")"

ssd=()
if [ "${2:-}" = ssd ]; then
	if [ "${REUSE:-0}" != 1 ]; then
		rm -f "$ssd_img"
		truncate -s 64G "$ssd_img"
		log "attached an empty 64 GB USB disk"
	fi
	ssd=(-device qemu-xhci -drive "if=none,id=ssd,format=raw,file=$ssd_img" -device "usb-storage,drive=ssd,serial=CARETEST01")
fi

# With restrict=on the guest answers forwarded connections only when they come from this
# container's loopback: relay the published ports to QEMU's.
for p in 8443 8080 2222; do
	socat "TCP-LISTEN:$p,fork,reuseaddr" "TCP:127.0.0.1:1$p" &
done

log "booting (root UUID $uuid); console in $work/qemu-$name.log"
exec qemu-system-aarch64 -M virt -cpu max -smp "${CPUS:-4}" -m "${MEM:-4096}" -nographic -rtc "base=${RTC:-utc}" \
	-kernel /boot/vmlinuz.qemu -initrd "${INITRD:-/boot/initrd.qemu}" \
	-append "root=UUID=$uuid rootwait console=ttyAMA0 ${APPEND:-}" \
	-drive "if=virtio,format=raw,file=$img" "${ssd[@]}" \
	-netdev "user,id=n0,restrict=${RESTRICT:-on},hostfwd=tcp:127.0.0.1:18443-:443,hostfwd=tcp:127.0.0.1:18080-:80,hostfwd=tcp:127.0.0.1:12222-:22" \
	-device virtio-net-pci,netdev=n0 \
	-serial "file:$work/qemu-$name.log" -monitor "unix:$work/qemu-monitor.sock,server,nowait"
