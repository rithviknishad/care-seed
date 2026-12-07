#!/bin/sh
# CARE Seed: puts the overlay module into the initramfs for care-overlay (init-bottom).
PREREQ=""
prereqs() { echo "$PREREQ"; }
case "$1" in
prereqs)
	prereqs
	exit 0
	;;
esac
# shellcheck source=/dev/null
. /usr/share/initramfs-tools/hook-functions
manual_add_modules overlay
