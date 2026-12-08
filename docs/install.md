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

A board image (Raspberry Pi 4 and 5, Radxa ZERO 3E) needs no install: flash it and start the box
([boards.md](boards.md)).

## One command

```bash
curl -fsSL get-care.rithviknishad.dev | sh
```

`get-care.rithviknishad.dev` serves the latest release's `install.sh`, through a small Cloudflare Worker (`get/`); the
same file is at `https://github.com/rithviknishad/care-seed/releases/latest/download/install.sh`. The script asks for
sudo when it is not run as root. It downloads `care-seed_linux_<arch>` and `SHA256SUMS` from the latest GitHub release,
checks the SHA-256, installs the binary at `/usr/local/bin/care`, and runs `care up`. A given version:
`SEED_VERSION=v0.4.0`.

Or with the release's `.deb` (it holds only the binary, at `/usr/local/bin/care`, and depends on podman 4.9 or
newer and the other packages below):

```bash
sudo apt install ./care-seed_<version>_<arch>.deb
sudo care up
```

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

- **The welcome:** open `https://<box>.local` (or the box's IP address) on a phone or computer on the clinic's
  network. Until Care has its first account, Care's front door is the welcome ("Hello", served by the agent at
  `/_seed/hello/`): language, what the box is for (Clinic or Pharmacy), the clinic's name, place and phone, and your
  account, which becomes Care's administrator. It then asks whether Care may send error reports, shows how to trust
  the box, sets the clinic up inside Care, and signs you in. Inside Care, the Setup Assistant (`/admin/seed/welcome`)
  adds your team and prints their sign-in cards; **Admin → This box** (`/admin/seed`) has it later.
- **Who can do it:** the first person to open the welcome holds it; another device sees "Someone is setting up this
  box". There is no setup code. To hand over to another device: `sudo care setup reset`. The hold also lapses after
  15 idle minutes.
- **Without the welcome:** a box that already has a Care superuser (for example one made with
  `sudo care manage createsuperuser`, or restored from a backup) never shows it.
- **Trust the box on each device:** open `http://<box>.local/_seed/trust` (plain HTTP, so it opens before the device
  trusts the box), or scan the QR code the welcome and **This box** show. It has the steps for each kind of device and
  the downloads (`/_seed/ca.crt`, and `/_seed/ca.mobileconfig` for iPhone and iPad). The certificate can only vouch for
  `.local` names and private IP addresses.
- **Address:** `https://<hostname>.local` (mDNS), or the IP address. Set another name with `name:` in
  `/etc/care/config.yaml`.

## Remove

```bash
sudo care uninstall           # stops Care and removes the units; keeps the data
sudo care uninstall --purge   # also deletes /var/lib/care and /etc/care (asks first)
```
