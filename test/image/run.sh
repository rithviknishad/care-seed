#!/bin/sh
# Boots a CARE Seed board image in QEMU, in a container named care-seed-qemu (test/image/qemu.sh
# says what it checks). The guest's HTTPS is at https://localhost:8443, SSH at localhost:2222.
#
#   test/image/run.sh <image .img.xz> [ssd]
#   docker exec care-seed-qemu tail -f /work/qemu-<image name>.log     # the console
#   docker rm -f care-seed-qemu                                         # stop it
#   REUSE=1 test/image/run.sh <image .img.xz> [ssd]                     # start the same disks again
set -eu
image="${1:?usage: test/image/run.sh <image .img.xz> [ssd]}"
dir="$(cd "$(dirname "$image")" && pwd)"
cd "$(dirname "$0")/../.."
engine="${ENGINE:-docker}"
"$engine" build -q -t care-seed-qemu -f test/image/Containerfile . > /dev/null
"$engine" rm -f care-seed-qemu > /dev/null 2>&1 || true
"$engine" run -d --name care-seed-qemu --privileged -p 8443:8443 -p 8080:8080 -p 2222:2222 \
  -e CPUS="${CPUS:-4}" -e MEM="${MEM:-4096}" -e RESTRICT="${RESTRICT:-on}" \
  -e REUSE="${REUSE:-0}" -e INITRD="${INITRD:-}" -e APPEND="${APPEND:-}" -e RTC="${RTC:-utc}" \
  -v "$PWD:/src:ro" -v "$dir:/images:ro" -v care-seed-image-work:/work \
  care-seed-qemu /src/test/image/qemu.sh "/images/$(basename "$image")" "${2:-}"
echo "Started. Console: $engine exec care-seed-qemu tail -f /work/qemu-$(basename "$image" .img.xz).log"
