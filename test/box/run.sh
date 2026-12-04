#!/bin/sh
# Start a fresh test box and install Care in it: with the locally built care binary, or (RELEASE=1) the latest release.
#   test/box/run.sh [debian:trixie|ubuntu:24.04]
#   CONFIG=path/to/config.yaml test/box/run.sh   # install with these settings
#   RELEASE=1 test/box/run.sh   # install the latest release with the public one-liner, as users do
# The image cache (volume seed-box-containers) is kept between runs; Care's data is not.
# Then: docker exec -it seed-box care status;  open https://localhost:8443
# Remove: docker rm -f seed-box && docker volume rm seed-box-containers seed-box-data
set -eu
base="${1:-debian:trixie}"
here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"
engine="${ENGINE:-docker}"
arch="$($engine info --format '{{.Architecture}}' 2>/dev/null || uname -m)"
case "$arch" in x86_64 | amd64) arch=amd64 ;; *) arch=arm64 ;; esac

if [ -z "${RELEASE:-}" ]; then
  # Hello and the plug (web/) are embedded in the binary: build them first.
  (cd "$root/web" && { [ -d node_modules ] || npm ci --no-audit --no-fund; } && npm run build)
  (cd "$root" && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -o "$root/dist/care-seed_linux_$arch" ./cmd/care)
fi
$engine build -q -t seed-box --build-arg "BASE=docker.io/library/$base" -f "$here/Containerfile" "$here"
$engine rm -f seed-box >/dev/null 2>&1 || true
$engine volume rm seed-box-data >/dev/null 2>&1 || true
$engine run -d --name seed-box --hostname seed-test --privileged \
  --tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
  -v seed-box-containers:/var/lib/containers -v seed-box-data:/var/lib/care \
  -p 8080:80 -p 8443:443 seed-box >/dev/null
[ -n "${RELEASE:-}" ] || $engine cp "$root/dist/care-seed_linux_$arch" seed-box:/root/care
if [ -n "${CONFIG:-}" ]; then
  $engine exec seed-box mkdir -p /etc/care
  $engine cp "$CONFIG" seed-box:/etc/care/config.yaml
fi
# shellcheck disable=SC2016 # expanded inside the box
$engine exec seed-box sh -c 'until systemctl is-system-running --wait >/dev/null 2>&1 || [ "$(systemctl is-system-running)" = degraded ]; do sleep 1; done'
if [ -n "${RELEASE:-}" ]; then
  $engine exec seed-box sh -c 'curl -fsSL get-care.rithviknishad.dev | sh'
else
  $engine exec seed-box /root/care up
fi
