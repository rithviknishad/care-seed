#!/bin/sh
# Packages the care binary as a .deb (plan 10 §9): sudo apt install ./care-seed_<version>_<arch>.deb,
# then sudo care up. The package holds only the binary; "care up" does the rest, as with install.sh.
#
# Usage: packaging/deb.sh <care binary> <amd64|arm64> <version, e.g. v0.6.0> <out dir>
set -eu
bin="${1:?care binary}"
arch="${2:?amd64 or arm64}"
version="${3:?version}"
out="${4:?out dir}"
version="${version#v}"
pkg="$(mktemp -d)"
trap 'rm -rf "$pkg"' EXIT
chmod 0755 "$pkg"

# /usr/local/bin/care is where install.sh puts it and what Care's units run.
install -D -m 0755 "$bin" "$pkg/usr/local/bin/care"
mkdir -p "$pkg/DEBIAN"
cat > "$pkg/DEBIAN/control" <<EOT
Package: care-seed
Version: $version
Architecture: $arch
Maintainer: CARE Seed <https://github.com/rithviknishad/care-seed>
Homepage: https://github.com/rithviknishad/care-seed
Section: admin
Priority: optional
Depends: podman (>= 4.9), netavark, aardvark-dns, catatonit, nftables | iptables, avahi-daemon, libnss-mdns, rsync, ca-certificates
Installed-Size: $(($(stat -c %s "$bin") / 1024))
Description: Care, the open-source EMR, on a small Linux box
 CARE Seed runs Care (the open-source EMR of the Open Healthcare Network) on a
 small Linux box with podman: "sudo care up" sets it up, then staff open
 https://<box>.local from any phone or computer on the network.
EOT
cat > "$pkg/DEBIAN/postinst" <<'EOT'
#!/bin/sh
set -e
if [ "$1" = configure ]; then
	if [ -f /var/lib/care/state.json ]; then
		# An upgrade: the agent serves its pages from the binary.
		systemctl try-restart care-seed.service 2>/dev/null || true
	else
		echo "CARE Seed is installed. Set Care up with: sudo care up"
	fi
fi
EOT
chmod 0755 "$pkg/DEBIAN/postinst"
mkdir -p "$out"
dpkg-deb --root-owner-group -Zxz --build "$pkg" "$out/care-seed_${version}_${arch}.deb" > /dev/null
echo "$out/care-seed_${version}_${arch}.deb"
