# Install

## What you need

| | |
|---|---|
| OS | Debian 13, Raspberry Pi OS trixie, Armbian trixie, Ubuntu 24.04 or newer (amd64 or arm64), with systemd |
| podman | 4.9 or newer (installed by CARE Seed with the distro's package manager). Debian 12 has 4.3: too old. |
| RAM | 2 GB or more (4 GB for a busy clinic) |
| Disk | 16 GB or more; an SSD is better than an SD card |
| Ports | 80 and 443 free |
| Network | The internet for the install and updates; Care itself works offline on the LAN |

## One command

```bash
curl -fsSL get-care.rithviknishad.dev | sh
```

`get-care.rithviknishad.dev` serves the latest release's `install.sh`, through a small Cloudflare Worker (`get/`); the
same file is at `https://github.com/rithviknishad/care-seed/releases/latest/download/install.sh`. The script asks for
sudo when it is not run as root. It downloads `care-seed_linux_<arch>` and `SHA256SUMS` from the latest GitHub release,
checks the SHA-256, installs the binary at `/usr/local/bin/care`, and runs `care up`. A given version:
`SEED_VERSION=v0.4.0`.

`care up`:

1. checks the machine (Linux, systemd, root, ports 80 and 443);
2. installs `podman`, `netavark`, `aardvark-dns`, `avahi-daemon` and `rsync` if they are missing;
3. writes `/etc/care/config.yaml` (defaults), `/etc/care/secrets.env` (generated, 0600) and the box's root
   certificate in `/etc/care/ca/`;
4. looks up the current digests of the images and the web app, downloads them, and pins them;
5. writes the quadlets, Caddy's config and Care's settings, and starts `care.target`;
6. waits until Care answers (the first start migrates the database: several minutes; longer on slow boards).

Running it again is safe: it keeps the data, secrets and versions, and applies changes to `config.yaml`.

## After the install

- **First account:** `sudo care manage createsuperuser`. (The welcome flow that does this from the browser comes in
  phase 2.)
- **Trust the box on each device:** open `http://<box>.local/_seed/ca.crt`, save it, and install it as a CA
  certificate. The box page `https://<box>.local/_seed/` has the steps per OS and the certificate's fingerprint. The
  certificate can only vouch for `.local` names and private IP addresses.
- **Address:** `https://<hostname>.local` (mDNS), or the IP address. Set another name with `name:` in
  `/etc/care/config.yaml`.

## Remove

```bash
sudo care uninstall           # stops Care and removes the units; keeps the data
sudo care uninstall --purge   # also deletes /var/lib/care and /etc/care (asks first)
```
