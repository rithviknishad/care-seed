#!/bin/sh
# CARE Seed: the read-only root of a ro-root board (initramfs-tools, init-bottom).
#
# Once Care has its data disk (its mount unit is in the root), this mounts the boot disk's root
# read-only at /run/care-sd and puts a RAM overlay over it as /: what the OS writes is gone at the
# next start, and Care writes only to its data disk. "sudo care os" changes the boot disk itself.
# To start once with a writable root, add care.rw to the kernel command line.
PREREQ=""
prereqs() { echo "$PREREQ"; }
case "$1" in
prereqs)
	prereqs
	exit 0
	;;
esac

# shellcheck source=/dev/null
. /scripts/functions
# rootmnt comes from the initramfs (init).
: "${rootmnt:?}"

[ -e "${rootmnt}/etc/systemd/system/var-lib-care.mount" ] || exit 0
# shellcheck disable=SC2013
for arg in $(cat /proc/cmdline); do
	[ "$arg" = care.rw ] && exit 0
done

# Messages go to the console and to the kernel log (dmesg, and the journal).
say() {
	echo "care-overlay: $1" > /dev/kmsg 2> /dev/null
}
fail() {
	log_warning_msg "care-overlay: $1; the root stays writable"
	say "$1; the root stays writable"
	exit 0
}

# Without busybox (Debian's and Armbian's default) the initramfs has klibc's few tools and no grep,
# sed, awk or rm: shell builtins, cat, mkdir, modprobe and klibc's mount only.
has_overlay() {
	while read -r a b; do
		if [ "$a" = overlay ] || [ "$b" = overlay ]; then
			return 0
		fi
	done < /proc/filesystems
	return 1
}
modprobe overlay 2> /dev/null
has_overlay || fail "the kernel has no overlay file system"

ram=/run/care-ram
sd=/run/care-sd
mkdir -p "$ram" "$sd"
mount -n -t tmpfs -o mode=0755,size=25% care-ram "$ram" || fail "cannot mount a RAM file system"
mkdir -p "$ram/upper" "$ram/work"
# klibc's mount wants a device even for a remount.
mount -n -o remount,ro none "${rootmnt}" || fail "cannot make the root read-only"
mount -n -o move "${rootmnt}" "$sd" || fail "cannot move the root"
if ! mount -n -t overlay -o "lowerdir=$sd,upperdir=$ram/upper,workdir=$ram/work" care-root "${rootmnt}"; then
	mount -n -o move "$sd" "${rootmnt}"
	fail "cannot mount the overlay"
fi

# fstab's root line is the boot disk's file system: systemd must neither check it nor remount the
# overlay with its options. The edit lives in RAM only.
fstab="${rootmnt}/etc/fstab"
if [ -f "$fstab" ]; then
	new=""
	set -f
	while IFS= read -r line || [ -n "$line" ]; do
		# shellcheck disable=SC2086
		set -- $line
		if [ "${2:-}" = / ] && [ "${1#\#}" = "$1" ]; then
			line="# $line (care-overlay: / is a RAM overlay over /run/care-sd)"
		fi
		new="$new$line
"
	done < "$fstab"
	set +f
	printf '%s' "$new" > "$fstab"
fi
log_success_msg "care-overlay: the boot disk is read-only; / is a RAM overlay"
say "the boot disk is read-only at /run/care-sd; / is a RAM overlay"
exit 0
