#!/bin/sh
# CARE Seed installer: puts Care on this Linux machine.
#
#   curl -fsSL get-care.rithviknishad.dev | sh
#   curl -fsSL https://github.com/rithviknishad/care-seed/releases/latest/download/install.sh | sh
#
# It asks for sudo when it is not run as root.
# It downloads the care binary for this machine from GitHub Releases, checks its SHA-256, and
# runs "care up", which installs podman and starts Care. Running it again repairs a box.
# Settings: SEED_VERSION=v0.4.0 (default: the latest release), SEED_REPO=owner/name.
set -eu

repo="${SEED_REPO:-rithviknishad/care-seed}"
version="${SEED_VERSION:-latest}"

fail() { echo "care-seed: $*" >&2; exit 1; }

[ "$(uname -s)" = Linux ] || fail "CARE Seed runs on Linux."
sudo=""
if [ "$(id -u)" -ne 0 ]; then
  command -v sudo >/dev/null 2>&1 || fail "run it as root (sudo is not installed)."
  sudo=sudo
fi

case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) fail "$(uname -m) is not supported (amd64 and arm64 are)." ;;
esac

if [ "$version" = latest ]; then
  base="https://github.com/$repo/releases/latest/download"
else
  base="https://github.com/$repo/releases/download/$version"
fi

if command -v curl >/dev/null 2>&1; then
  get() { curl -fsSL --retry 3 -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
  get() { wget -q -O "$2" "$1"; }
else
  fail "curl or wget is needed."
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "Downloading care ($version, linux/$arch)…"
get "$base/care-seed_linux_$arch" "$tmp/care" || fail "cannot download $base/care-seed_linux_$arch"
get "$base/SHA256SUMS" "$tmp/SHA256SUMS" || fail "cannot download $base/SHA256SUMS"

want="$(grep " care-seed_linux_$arch\$" "$tmp/SHA256SUMS" | cut -d' ' -f1)"
have="$(sha256sum "$tmp/care" | cut -d' ' -f1)"
if [ -z "$want" ] || [ "$want" != "$have" ]; then
  fail "the download does not match SHA256SUMS; try again."
fi

chmod 0755 "$tmp/care"
$sudo install -m 0755 "$tmp/care" /usr/local/bin/care
rm -rf "$tmp"
trap - EXIT
exec $sudo /usr/local/bin/care up "$@"
