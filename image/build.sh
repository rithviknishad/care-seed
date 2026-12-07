#!/bin/sh
# Builds a CARE Seed board image with Docker (or podman): image/builder.sh in a privileged Debian
# container, on an arm64 machine (an Apple-silicon Mac with Docker Desktop, or Linux on arm64).
#
#   image/build.sh <board> [version]        e.g. image/build.sh rpi
#
# It builds care for linux/arm64 first (web pages included when web/ is built). The image lands in
# image/out/; downloads and scratch space live in the volume care-seed-image-work (remove it with
# "docker volume rm care-seed-image-work").
set -eu
board="${1:?usage: image/build.sh <board> [version]}"
version="${2:-dev}"
cd "$(dirname "$0")/.."
[ -f "boards/$board.conf" ] || { echo "no board profile boards/$board.conf" >&2; exit 1; }
engine="${ENGINE:-docker}"

mkdir -p image/out
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath \
  -ldflags "-s -w -X github.com/rithviknishad/care-seed/internal/buildinfo.Version=$version" \
  -o image/out/care-linux-arm64 ./cmd/care

"$engine" build -q -t care-seed-image-builder -f image/Containerfile image > /dev/null
"$engine" run --rm --privileged --platform linux/arm64 \
  -v "$PWD:/src:ro" -v "$PWD/image/out:/out" -v care-seed-image-work:/work \
  -e IMAGE_URL="${IMAGE_URL:-}" \
  care-seed-image-builder /src/image/builder.sh "$board" /out/care-linux-arm64 /out "$version"
