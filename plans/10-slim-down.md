# 10 — CARE Seed: Care on any small Linux box

**CARE Seed** (repository `care-seed`, CLI `care`). A seed is small, cheap and planted locally, and it grows into
something larger: millions of tiny deployments, each one a node of the Open Healthcare Network. In use:
`curl -fsSL get.ohc.network | sh`, then `care up`. Named by the owner on 2026-12-04 (first as Diya, the same day renamed
CARE Seed). "Seed" is the project's name only: no tagline, artwork or theme of its own. Everything staff see carries
Care's own branding (plan 11 §10 item 9).

Until the repository is renamed and `get.ohc.network` is set up, the installer is served at `get-care.rithviknishad.dev`
by a small Cloudflare Worker (`get/`).

Written 2026-12-03; renamed and phase 1 started 2026-12-04. This plan replaces plans 00–09 as the direction of the project. Plans 00–09 stay in git history
for their measurements (memory numbers, Care runtime facts). Where this file disagrees with them, this file wins.

## 1. What changed upstream

| Fact | Evidence (checked 2026-12-03) | Consequence |
|---|---|---|
| care_fe reads its `REACT_*` settings at runtime from `/runtime-env.js` | ohcnetwork/care_fe#17239, merged 2026-11-22 | No per-clinic FE build. We write one small file. |
| care_fe publishes its build as an OCI artifact | ohcnetwork/care_fe#17245, merged 2026-11-23. `ghcr.io/ohcnetwork/care_fe-build:develop` is public: one 14.7 MB `tar.gz` layer, revision `ef60eab` (develop head), 23 MB unpacked, ships an empty `runtime-env.js` | No FE build, on the device or in our CI. |
| `REACT_ENABLED_APPS` is runtime and accepts root-relative URLs (`org/repo@/plugs/x`) | `src/Utils/careApps.ts` on develop | FE plugs can be turned on without a build, and O7 (host-bound plug URLs) is gone. Component overrides (`REACT_MFE_REGISTERED_COMPONENTS`) stay build-time, so we use none. |
| Care 3.1 lives on `develop` | `ghcr.io/ohcnetwork/care:latest` = develop `cdc603d`, built 2026-12-02, `linux/arm64` + `linux/amd64` | No Care image of our own. |

So everything we built to get Care onto a box (FE builds, solution images, plug bundles, locks) is now upstream's job.

## 2. Goals

1. **Setup in minutes, without a terminal.** Flash an image (or run one command), open `https://care.local`, answer a
   few questions in a welcome flow, and land in Care signed in, with a facility that suits a clinic or a pharmacy.
2. **Any board, any Debian-family Linux.** The board is a profile, not a code path. First new board: Radxa ZERO 3E
   (read-only root on the SD card, all writes on a USB SSD).
3. **Few parts.** Upstream images only. One binary of ours. No service we have to operate for a box to work.

Non-goals for now: multi-node, PITR, off-site backup, remote access, Wi-Fi management, telemetry, WAF. Each can come
back later as an optional piece, if a clinic needs it.

## 3. Target architecture

```mermaid
flowchart LR
    B["Staff browser"] -->|https :443| C
    subgraph Box["Any Linux box (podman ≥ 4.4, systemd)"]
        A["care (Go binary)\nCLI + setup/box API\n/run/care/seed.sock"]
        subgraph Net["podman network: care"]
            C["caddy:2-alpine\nTLS (own name-constrained CA)\nFE files, runtime-env.js, proxy"]
            API["care:latest api"]
            W["care:latest worker"]
            BT["care:latest beat (migrates)"]
            DB["postgres:17-alpine"]
            R["redis:8-alpine"]
            S3["versitygw"]
        end
        FE["/var/lib/care/fe/current\n(care_fe-build:develop)"]
    end
    C -->|/api, /static| API
    C -->|/buckets| S3
    C -->|/_seed/*| A
    C --> FE
    API --> DB & R & S3
```

### 3.1 Containers (all upstream)

| Unit | Image | Notes carried over from plans 01/08 |
|---|---|---|
| `care-db` | `postgres:17-alpine` | `max_connections` ≤ 40, small `work_mem`; `MemorySwapMax=0` |
| `care-redis` | `redis:8-alpine` | alpine uses libc malloc: no 16 KB page problem (SP1) |
| `care-s3` | `versity/versitygw` | posix backend; `VGW_REGION` must equal `BUCKET_REGION`; the agent creates the two buckets (patient, facility; develop's report files use the patient bucket); the facility bucket gets anonymous `GetObject` |
| `care-api` / `care-worker` / `care-beat` | `ghcr.io/ohcnetwork/care:latest` | upstream `start.sh`, `celery_worker.sh`, `celery_beat.sh`; beat runs `migrate` first, so api/worker start after beat is healthy |
| `care-caddy` | `caddy:2-alpine` | publishes 80/443; serves the FE bundle; `default_sni <LAN IP>` so "type the IP" works; `flush_interval -1` for S3 |

Network: one podman network `care` (`.network` quadlet) instead of a pod. Reason: quadlet `.pod` needs podman 5.0,
and Ubuntu 24.04 LTS ships podman 4.9. Containers reach each other by name. Only Caddy publishes ports; the API is
also published on `127.0.0.1:9000` for the agent. (A host network was rejected: upstream gunicorn binds `0.0.0.0:9000`.)

Memory caps scale from RAM at install time, using the measured numbers of plan 01 §8 (2 GB → 2 gunicorn workers and
1 celery child; 4 GB and more → 3 and 2). No sizing question in the setup flow.

### 3.2 On the disk

| Path | Holds |
|---|---|
| `/usr/local/bin/care` | the binary |
| `/etc/care/config.yaml` | about 10 keys: hostname, channel (image refs), backup schedule, FE runtime overrides |
| `/etc/care/secrets.env` | 0600: Django secret key, JWKS, database password, S3 keys |
| `/etc/containers/systemd/care-*.{container,network}` | rendered quadlets |
| `/var/lib/care/{db,s3,redis}` | data (bind mounts) |
| `/var/lib/care/fe/<digest>/`, `fe/current` | FE bundles; `runtime-env.js` is written into each |
| `/var/lib/care/backups/` | local backups (or a mounted backup disk) |
| `/var/lib/care/state.json` | resolved image digests, setup done, last update and backup |

Units of ours: `care-seed.service` (the agent), `care-backup.timer`, optional `care-update.timer`. About 10 in all, down
from about 30.

### 3.3 HTTPS

HTTPS stays mandatory: care_fe needs a secure context (service worker, `crypto` APIs, camera). The agent makes a
name-constrained root CA (`.local`, the LAN IPs) and gives it to Caddy (`pki` with our root; Caddy issues the leaf
certificates). The setup flow has a "Trust this box on your devices" step with a QR code, the root download, and
steps per OS.

Public names with real certificates (no trust step on each device) come back in phase 4 as an option, see §11.

## 4. The `care` binary

One static Go binary for `linux/amd64` and `linux/arm64`. Budget: about 5k lines, down from 54k.

| Command | Does |
|---|---|
| `care up` | Checks the OS, installs `podman`, `avahi-daemon`, `rsync` with the distro package manager, writes config, secrets, quadlets, pulls images, fetches the FE bundle, starts. Idempotent: the same command repairs a box. `--image <root>` prepares an OS image offline (no start). |
| `care serve` | The setup and box API on `/run/care/seed.sock` (Caddy proxies `/_seed/*`), with the web UI embedded. |
| `care status` / `logs` / `doctor` | What runs, what failed, and what to do. |
| `care update` | §7. |
| `care backup` / `restore` | §8. |

Packages: `host` (OS detection, packages, disks), `stack` (render quadlets and Caddyfile, apply, health),
`oci` (registry digest lookup and blob download, no skopeo or oras), `fe` (bundle and `runtime-env.js`),
`setup` (templates, the setup script runner), `backup`, `update`, `server`.

## 5. First-run experience

> **Superseded by [plan 11](11-onboarding.md)** (2026-12-04): the owner prefers the setup inside Care. Plan 11 splits it
> into a short pre-login "Hello" served by the `care` agent and a Setup Assistant inside Care (an FE plug), and runs the setup
> script through `manage.py shell -c` without a mount. The text below is the original proposal.

A welcome flow at `https://<box>/_seed/setup`, in the spirit of a new Mac: one question per screen, motion between
screens, nothing technical unless asked.

1. **Welcome** — language.
2. **What is this box for?** — Clinic, Pharmacy, or Blank (the solution templates, §6).
3. **Your facility** — name, phone, address, state and district.
4. **Your account** — name, username, password. It becomes the Care superuser and the facility admin.
5. **Your team** (optional) — staff with a role each; initial passwords shown once.
6. **Storage** (only on boards that need it) — "Use this 256 GB SSD for Care? It will be erased." Explicit confirm.
7. **Devices** — the address (`https://care.local` and the IP), a QR code, and the trust step.
8. **Setting up** — real progress: database, Care preparing (first migrate), creating your facility.
9. **Done** — "Open Care" lands in Care already signed in (the agent signs in with the new account and hands the
   tokens to the browser the way care_fe stores them).

Timing: the stack starts at first boot, so the first `migrate` (about 850 migrations; estimated at about 4 min on
a Pi 5 and not yet measured, plan 09 §8v; slower on an RK3566) runs while the operator fills screens 1–7.

Access: the setup endpoints are open only until setup is done, like Home Assistant's onboarding (first visitor
on the LAN sets the box up). After that, the box page (`/_seed/`: status, update, backup, restart) accepts any Care
superuser: the browser sends the Care access token from `localStorage` and the agent checks it against
`/api/v1/users/getcurrentuser/`. No second account system.

How the facility is made: the agent mounts a Python setup script (embedded in the binary) and the chosen template
into `care-api`, and runs it with `manage.py shell`. It is the logic of `plugs/care_pi_onboarding/services/`
without the plug: no image build, no migrations, no URLs, one transaction. The script uses Care's ORM and resource
specs, so it follows `develop`; a nightly CI job runs it against `care:latest` to catch breaks early.

## 6. Solution templates

One YAML file per solution, embedded in the binary (`templates/clinic.yaml`, `templates/pharmacy.yaml`):
facility type, departments, rooms, roles, questionnaires, value sets, starter catalog, and FE runtime settings
(`REACT_ENABLED_APPS`, locales, feature flags). Adding a solution is adding a file. The data starts from the fixtures
of `care_pi_onboarding` (roles, questionnaires, value sets, catalog, facility templates).

## 7. Updates

Track `develop` for both parts: `ghcr.io/ohcnetwork/care:latest` and `ghcr.io/ohcnetwork/care_fe-build:develop`.
The channel is two image references in `config.yaml`, so a release tag can replace them later.

`care update`: resolve both digests → if changed, pull the image and fetch the bundle while Care runs → backup →
stop api, worker, beat → point the quadlets at the new digest, switch `fe/current` → start (beat migrates) → health
check → keep the previous digests for rollback. On failure: previous digests, previous FE, restore the pre-update
backup. Quadlets always reference digests, so a reboot never changes the version. Auto-update (a nightly timer) is
off by default.

## 8. Backups

`care backup`: `pg_dump -Fc` from `care-db`, the S3 directory with `rsync --link-dest` (incremental, hard links),
and `/etc/care`. To `/var/lib/care/backups/<time>/` or a backup disk. Keep 14 by default. Daily timer and before each
update. `care restore <dir>` puts a box (or a new box) back.

Dropped: pgBackRest, restic, WAL archiving, SFTP and S3 destinations, the recovery key. A clinic loses at most one
day; that is the price of the simplicity, and off-site backup can come back in phase 4.

## 9. Install paths

1. **`curl -fsSL <url>/install.sh | sudo sh`** — about 60 lines: detect the architecture, download the binary from
   GitHub Releases, check its SHA-256, run `care up`. Works on Debian 13, Raspberry Pi OS and Armbian trixie,
   Ubuntu 24.04 and newer, Fedora (later).
2. **`.deb` (and `.rpm`)** — the same binary packaged with nfpm, `Depends: podman`, attached to each release:
   `sudo apt install ./care-seed_<v>_arm64.deb`. A hosted apt repository (`sudo apt install care-seed` with no file) needs a
   signed repository we would host; not now.
3. **Board images** — §10.

Answer to "apt package or curl script": the binary is the product, and both are thin wrappers around `care up`.
The curl script comes first because it needs no repository and works on every distro. The `.deb` is a cheap
follow-up from the same release.

## 10. Boards and images

A board is a profile in `boards/<board>.conf`: base image URL and SHA-256, architecture, root partition, and a
storage profile. One builder customizes the vendor's own image instead of building an OS (pi-gen goes):
download → grow → loop mount → chroot → `care up --image` → pre-pull images and the FE bundle → shrink → xz.

| Board | Base | Storage profile | Notes |
|---|---|---|---|
| `rpi` (Pi 4, Pi 5) | Raspberry Pi OS Lite trixie arm64 | `rw`: everything on the boot disk (SSD/NVMe recommended) | Keeps Imager customization (cloud-init) and the Imager repository JSON |
| `radxa-zero3` (ZERO 3E, 2 GB or more) | Armbian trixie minimal | `ro-root`: SD read-only, data on a USB SSD | The USB 3.0 port supplies at most 500 mA: use a self-powered SSD enclosure or hub. 1 GB boards are too small for Care. |
| `generic` (x86-64, other arm64) | none | `rw` | `install.sh` on a Debian or Ubuntu install |

`ro-root` design (proved in the phase 3 spike; as built in §12c):

- The root file system on the SD is read-only, with a RAM overlay for the OS's own writes. Built with a small
  initramfs script of our own (§12c: `overlayroot` is in Debian trixie but brings cryptsetup and a 26 kB script;
  `systemd.volatile=overlay` needs a systemd initramfs, which Armbian does not use).
- The image carries the pre-pulled images in a read-only podman `additionalimagestores` on the SD. Writable container
  storage, `/var/lib/care`, `/etc/care`, and the journal live on the SSD.
- At first boot without an SSD, the setup flow asks for one (plan 11 H2). The SSD is mounted by UUID with a
  `.mount` unit that the Care units require. The root turns read-only from the restart that follows.
- OS changes: `care os [command]` runs a shell or a command (`apt upgrade`) on the SD's own root, writable while it
  runs (instead of `care update --os`).

## 11. What goes, and what replaces it

| Goes | Size today | Replaced by |
|---|---|---|
| Console (React) | 47.6k lines | the welcome flow and a one-page box page (budget about 4k lines) |
| Agent (Go) | 54k lines + 19.6k test lines, 40 packages | `care`, about 5k lines |
| Own images: `care` (solution), `caddy` (acmedns, Coraza), `postgres-pgbackrest`, `care-test` | 4 | upstream images |
| FE builds on the device and in CI, FE bundles, plug bundles, GitHub Pages | | `care_fe-build` + `runtime-env.js` |
| Solution locks, the index, minisign, calendar versions | | two image references + digests in `state.json` |
| `plugs/care_pi_onboarding` and `_fe` | | the setup script + templates + the welcome flow |
| Agent auth (argon2id, recovery codes, TOTP, sessions, claim codes) | 2.3k lines | open setup, then Care superuser tokens |
| pgBackRest + restic + destinations + recovery key, PITR restore | 5.8k lines | `pg_dump` + `rsync` |
| Firewall management, rollback timer, allow-ports | | nothing: only 80/443 (and SSH) listen |
| WAF, telemetry (vmagent, node_exporter), metrics endpoint | | nothing |
| Clock gate, RTC detection | | `After=time-sync.target`, plus "set the time from this browser" in setup if NTP is not synced |
| Privilege-split helper | 1.2k lines | nothing (the agent listens only on a unix socket behind Caddy) |
| Tailscale, Wi-Fi, multihost | | nothing for now |
| DNS/ACME Worker (`services/dns`) | 50 files | phase 4 option, see below |
| pi-gen image build | | the generic image customizer |
| CI: 13 workflows | | `ci`, `release` (binary, `.deb`), `image` (per board), `setup-nightly` |
| Docs 12.2k lines, plans 00–09 | | `README`, `docs/install.md`, `docs/boards.md`, `docs/operate.md`, this plan |

Kept as knowledge (copied into the new code, not as code): the Care environment variables, the versitygw region
and bucket-policy quirks, the Caddy routes, the measured memory caps, the onboarding fixtures and their idempotent
"find or make" rules, and the Imager repository JSON.

## 12. Phases

| Phase | Delivers | Done when |
|---|---|---|
| 1. Core | `care` binary (`install`, `status`, `update`, `backup`, `restore`), quadlets, Caddy, FE bundle, `install.sh`, release workflow. Old trees deleted on the branch. | `curl … \| sh` on a fresh Pi OS trixie (lumine) and on Ubuntu 24.04 amd64 gives a working Care at `https://<host>.local` in one command; `care update` and a backup/restore round trip work. |
| 2. Welcome | setup script + `clinic` and `pharmacy` templates, the welcome flow, the box page, the nightly setup CI job | A person who never saw Care sets up a clinic on lumine in under 10 minutes (stopwatch), ends signed in, staff can sign in from a phone. Built and tested in the test box, and set up every night against upstream (§12b); lumine is still to do. |
| 3. Boards | image customizer, `rpi` and `radxa-zero3` profiles, `ro-root` spike and implementation, `.deb` | Both images boot to the welcome flow offline; the Radxa root stays read-only after a week of use (`findmnt /`), the SSD holds all writes. Built and checked in QEMU (§12c); the boards are still to do. |
| 4. Options | public names with real certificates, off-site backup, auto-update, remote access | each optional and off by default |

Phase 4 note on public names: the Worker in `services/dns` already gives a name and DNS-01 challenges. To keep the
upstream Caddy, the device would send a CSR and get the certificate back (the key never leaves the box), instead of
running Caddy's acmedns module. Until then the Worker can be kept running or stopped; nothing in phases 1–3 needs it.

## 12a. Phase 1 as built (2026-12-04, branch `care-seed`, first named `diya`)

About 3.7k lines of Go (plus 0.4k of tests) in `cmd/care` and `internal/{paths,files,config,state,host,oci,fe,pki,stack,box,backup,server}`;
one dependency (`gopkg.in/yaml.v3`). Where it differs from the sections above:

| Topic | As built | Why |
|---|---|---|
| podman | 4.9 or newer (not 4.4) | `Notify=healthy` and `.network` quadlets as tested; 4.9 is Ubuntu 24.04's; Debian 12 (4.3) is out either way |
| Secrets | `/etc/care/secrets.env` (0600) read with `EnvironmentFile=`, not podman secrets | one file, no secret store to keep in step |
| Starting page | the agent keeps `/run/care/starting` while the API does not answer; Caddy then serves `/_seed/starting` | staff see "Care is getting ready" during the first migrate and updates, not errors |
| `DJANGO_ALLOWED_HOSTS` | `["*"]`; `CSRF_TRUSTED_ORIGINS` `https://*.local` + names | Caddy only answers for the box's names; a new DHCP address must not need an API restart |
| New addresses | the agent re-renders the Caddyfile every minute and reloads Caddy if the LAN IPs changed | |
| Backups | also hold the root CA, secrets and config; restore keeps this box's database login and pins the backup's versions | a restored or replacement box keeps device trust; the schema matches the code |
| Rollback | `care rollback` = restore the newest `pre-update` backup; a failed `care update` does it by itself | one mechanism for both |
| First account | `sudo care manage createsuperuser` (any `manage.py` command) | the welcome flow is phase 2 (now built, §12b) |
| Extra commands | `care render <dir>` (CI renders the files and checks them with podman 4.9's quadlet generator and `caddy validate`), `care uninstall [--purge]` | |
| Test box | `test/box/run.sh [debian:trixie\|ubuntu:24.04]`: a privileged systemd container running the real install | no hardware needed for the install path |
| Start order on podman 4.9 | its quadlet ignores `Notify=healthy` (the unit is active at once), so `care-api` and `care-worker` run `ExecStartPre=care wait-healthy care-beat`; "ready" = the API answers **and** podman sees beat and the API healthy | found on Ubuntu 24.04: Care answered while migrations still ran |
| Stops | Care's containers run with `RunInit=true` (catatonit) and `--stop-timeout=30` (`StopTimeout=` needs podman 5) | upstream's scripts run gunicorn/celery under `bash`, which ignores SIGTERM as PID 1 |
| Packages | `podman netavark aardvark-dns catatonit nftables iptables avahi-daemon libnss-mdns rsync`, without recommends | netavark needs `nft`; `RunInit` needs catatonit |
| Failures | `care up` checks that quadlet made every unit (and shows quadlet's error if not); waiting stops early when a unit keeps crashing, with its log; `care up` restarts units stuck failing | no 40-minute waits on a broken box |

### Phase 1 test results (2026-12-04, arm64 test boxes on Docker Desktop)

| Check | Debian 13 (podman 5.4) | Ubuntu 24.04 (podman 4.9.3) |
|---|---|---|
| `care up` on a fresh box to "Care is ready" (images cached; apt not counted on Ubuntu) | 115 s | 81 s from an empty database |
| HTTPS with the box's CA (leaf from Caddy's intermediate), HTTP → HTTPS, CA download over HTTP, starting page during migrate | pass | pass |
| Care's web app (upstream bundle + `runtime-env.js`) loads and calls the API on the same origin; login + `getcurrentuser` through Caddy | pass | pass (API) |
| S3: buckets made by the agent, Care's signed URLs through Caddy, facility bucket public, patient bucket 403 | pass | pass |
| Backup → change → `care restore latest` → data back | pass, 18–22 s | pass, 22 s |
| `care update` from `care:latest-1323` to `latest` (migrations, data kept, pre-update backup, pins) | pass, 29 s | not run |
| `care rollback` | pass | not run |
| Broken update (an image that cannot run) rolls back by itself | pass, 82 s | not run |
| `care doctor` after all of the above | pass | pass |

The runs above used the earlier names (`diya install`, `diya-*`). After the rename to CARE Seed the Debian box was
run again from scratch: `care up` to "Care is ready" in 112 s; status, doctor, the root named `Care · <host>`, the box
and "getting ready" pages, and backup → restore (27 s) pass. `care down` stops every unit and `care up` starts them
again, and a `care up` with a new binary restarts the agent (only then).

The curl one-liner (`curl -fsSL get-care.rithviknishad.dev | sh`), 2026-12-04:

| Where | Release | Result |
|---|---|---|
| Ubuntu 24.04.5 amd64, a fresh GitHub `ubuntu-24.04` VM (the release workflow's `install` job, every release) | v0.4.2 | pass: "Care is ready" 2 min 56 s after the download; `care doctor` all green but "no backup yet" |
| Debian 13 arm64, the nested Docker test box with no image cache (`RELEASE=1 test/box/run.sh`) | v0.4.0, v0.4.1 | Care reaches "running" by itself, but `care up` reports a crash loop first |

In the nested box, on the first install only, every container fails with crun's "controller `pids` is not available"
until `care up` exits (40 s, then 2 min); a second `care up` in the same box is ready in 30 s with no such error, and
the real VM never shows it. The cause inside the nested box is not pinned down. v0.4.1 makes `care up` wait 2 minutes
before it calls a crash loop, which is enough for a real machine but not for that box.

Not yet tested: real hardware (lumine; needs the owner's go-ahead, D8), first-migrate time on a Pi 5 or an RK3566.

## 12b. Phase 2 as built (2026-12-04, branch `care-seed-welcome`)

The welcome of plan 11: **Hello** (served by the agent before Care has an account), the **setup script** (inside
`care-api`, through `manage.py shell -c`), the `clinic` and `pharmacy` **templates**, and the **`care_seed_fe` plug**
(the Setup Assistant and "This box" inside Care). What differs from plan 11's design is in plan 11 §13.

| Change to phase 1 | Why |
|---|---|
| Caddy sends `/` and `/login` to `/_seed/hello/` while `/run/care/hello` exists (the agent keeps it in step with `setup.json`, as it does `starting`) | Care's front door is the welcome until the first account exists. |
| `DJANGO_ADMIN_URL=django-admin`; Caddy sends `/django-admin/*` to the API and `/admin/*` to the web app | With one origin, phase 1 sent every reload of Care's `/admin/...` pages to Django. |
| The trust page, its assets, the certificate downloads and `/_seed/setup/state` answer over plain HTTP | A phone opens the trust steps before it trusts the box. |
| `runtime-env.js` in layers: CARE Seed's defaults (now also the plug, no patient OTP sign-in, no app store, two address levels, cash), the solution's settings, the district, `error_reports`, then `fe_env` | plan 11 §8 |
| `care up` decides the setup state of a box that has none: done if Care already has a superuser, open if not; a restore closes Hello when the backup's Care has a superuser | Phase 1 boxes and restored boxes never show Hello. |
| `state.json`'s unused `setup_done` (and the backup's) is gone; `config.yaml` has `error_reports` | |
| `care setup reset` | Hands the welcome to another device. |
| CI and the release build `web/` (Node, `npm ci`) before `go build`; without that build the binary still builds and says its pages are missing | |

### Phase 2 test results (2026-12-04, arm64 test box on Docker Desktop, Debian 13, podman 5.4, Care `cdc603d`, care_fe `develop`)

Each run: a fresh test box (`test/box/run.sh`, images cached), `care up` with the branch's binary, then
`test/box/welcome.cjs` (Playwright, Chromium) walks it as a newcomer, starting while Care still migrates.

| Check | Result |
|---|---|
| While `care up` still migrates, `/` and `/login` answer `302 → /_seed/hello/`; Hello answers; `/_seed/trust`, both certificate downloads and the plug's `remoteEntry.js` answer | pass |
| Hello H1–H8 on a laptop-sized screen during the first migrate; H6 refuses `password123` with Django's list ("This password is too common") | pass |
| H9 shows real progress (for example "324 done" migrations; the total is not known, so no bar), then sets the clinic up: Care was ready about 75 s after H8, and the setup script then took 2–3 s | pass |
| H10 hands off: Care opens at `/admin/seed/welcome` signed in as the new operator (no sign-in page) | pass |
| Setup Assistant W1 (what was set up), W2 (two staff), W3 (sign-in cards with QR codes), W4 → the clinic's overview | pass |
| A staff member signs in at `/login` with the username and first password from their card, and sees the facility | pass (clinic: a receptionist added later from **This box**, on a phone-sized screen; pharmacy: the pharmacist) |
| A second phone number already in Care is refused on that person's row | pass |
| **Clinic** (`clinic`): 5 departments, 5 rooms and 2 beds, 4 forms, 2 value sets, 30 medicines, Receptionist role, pharmacy service; `runtime-env.js` has the clinic's settings and the district | pass |
| **Pharmacy** (`pharmacy`), with "Don't send" on H7: 2 departments, 2 rooms, 30 medicines with prices and products, "Pharmacist in charge"; Care's sidebar hides appointments, queues, referrals and resources; `runtime-env.js` has `REACT_SENTRY_DSN=https://off@sentry.invalid/0` | pass |
| Hello is closed after the hand-off: `/` goes to Care's sign-in, `/_seed/setup/state` says `done`, Hello says "Care is set up" | pass |
| Another device while Hello is held: "Someone is setting up this box"; `sudo care setup reset` frees it | pass |
| The setup script run twice on the same box (clinic, then pharmacy) finds what exists and makes the rest | pass |
| `care up` again on a set-up box (new binary): Hello stays closed; the Caddyfile and `care.env` move Django's admin to `/django-admin/` | pass |
| The whole clinic walk-through again on a phone-sized touch screen (390 × 844), from a fresh `care up`, with the final build: Hello, hand-off, W1–W4, This box, a doctor signing in with his card | pass, no unexpected browser errors |

Found and fixed on the way: Caddy read `redir /_seed/hello/ 302` as a path matcher (it needs `redir * …`); phase 1's
`/admin/*` route sent the hand-off to Django's admin; the pharmacy has no forms or beds, and the summary sent `null`
lists, which stopped the Setup Assistant.

### The nightly setup check (`.github/workflows/setup.yml`)

CARE Seed follows upstream's moving tags, so every night (01:30 UTC), and on pull requests that change the setup, each
template gets its own fresh `ubuntu-24.04` VM: build `care` from the branch, `care up` with the newest `care:latest`
and `care_fe-build:develop`, walk Hello and the Setup Assistant headless with `test/box/welcome.cjs`, then check what
the template made: `test/box/check_setup.py` (inside `care-api`) looks for each department, room and bed (linked to its
departments), custom role (with its permissions), value set, form, medicine, price and product, and service, and
`runtime-env.js` must have the template's settings. The log names Care's commit and the web app's digest.

A failed run uploads the screenshots and the journal, and GitHub emails a failed scheduled run to whoever last changed
its schedule; no issue is opened. When the setup fails, `welcome.cjs` now stops at once with H9's error (the script's
message and details) instead of waiting 15 minutes for the hand-off. A schedule runs only from the default branch, so
it starts once `care-seed` is merged into `main`; and GitHub turns a public repository's schedules off after 60 days without a
commit (turn it back on in the Actions tab).

| Run (2026-12-04, PR #2) | Result |
|---|---|
| Care `cdc603d`, care_fe `develop` (`sha256:2e0cb4b1…`) | both templates pass, 4 min 40 s each (`care up` about 3½ min) |
| The same, with a permission Care lacks added to `roles/receptionist` | both fail at H9 about 4½ min in, right after `care up`: "The role Receptionist uses permissions this Care does not have. unknown permissions: can_book_patient_flight"; screenshots and journal uploaded. Reverted: both pass again. |

Not done: the stopwatch test on lumine with a person who never saw Care (needs the owner, D8), translations of Hello
and the plug (R10), and the clock and disk screens (H0, H2: phase 3).

## 12c. Phase 3 as built (2026-12-07, branch `care-seed-boards`)

Board profiles, one image builder, the `ro-root` storage profile, Hello's H0 (clock) and H2 (data disk), `care os`,
and a `.deb`. User guide: [docs/boards.md](../docs/boards.md).

| Piece | Where |
|---|---|
| Board profiles: base image URL and SHA-256, architecture, partitions, storage profile, board quirks | `boards/rpi.conf` (Raspberry Pi OS Lite trixie arm64 2026-12-05, `rw`), `boards/radxa-zero3.conf` (Armbian 26.11.3 trixie minimal, mainline 6.18 kernel, `ro-root`) |
| The builder: download (cached) → SHA-256 → grow 6 GB → loop mount → chroot `care up --image` → shrink (`resize2fs -M` + 256 MB) → xz; a `.json` manifest (base, versions by digest, sizes, SHA-256 of the unpacked image) and, for `rpi`, Imager's `os_list.json` | `image/builder.sh`; `image/build.sh` runs it in a privileged Debian container (an Apple-silicon Mac or arm64 Linux) |
| `care up --image`: inside the image's chroot, installs the packages, pins the newest versions, downloads the web app to `/usr/lib/care/fe/`, pulls the images (into podman's store on `rw` boards, into the read-only store `/usr/lib/care/images` on `ro-root` boards), writes `/usr/lib/care/image.json`, enables `care-firstboot.service`; on `ro-root` boards also `storage.conf` and the initramfs script. No secrets, keys or settings. | `internal/box/image.go` |
| First start: `care-firstboot.service` runs `care up --no-wait` once (until `/var/lib/care/state.json` exists), after cloud-init (Imager's host name, user, Wi-Fi). `care up` takes the image's pins and web app, so it needs no network. | `internal/box/care-firstboot.service`, `install.go`, `fe.Fetch` |
| `ro-root`: Hello's data disk, the mount units, the read-only root, `care os` | `internal/board/` |
| H0 and H2: `POST /clock`, `GET /disks`, `POST /storage`; `/state` has `board`, `clock`, `storage` | `internal/server/board.go`, `web/src/hello/Board.tsx` |
| CI: both images on an arm64 runner for each release (attached with `os_list.json`) and for pull requests that change them | `.github/workflows/image.yml`, called by `release.yml` |
| `.deb` (`dpkg-deb`; the binary at `/usr/local/bin/care`, `Depends: podman (>= 4.9)` and the rest of `care up`'s packages) | `packaging/deb.sh`, `release.yml` |
| QEMU check of an image: Debian's generic arm64 kernel with an initramfs of Debian trixie's initramfs-tools (klibc, no busybox, as on Armbian) and CARE Seed's script, guest without network, an empty USB disk on request | `test/image/` |

### The `ro-root` spike: what works on Armbian trixie

| Question | Finding |
|---|---|
| `overlayroot`? | It is packaged in Debian trixie itself (`overlayroot 0.18.debian14`, from cloud-initramfs-tools, Debian Cloud), so it installs on Armbian trixie. It depends on `cryptsetup` and `cryptsetup-bin`, adds its own initramfs hooks, and its script is 26 kB with crypt and device modes. Not booted here, and not used: 60 lines of our own do the one thing needed. |
| systemd mounts? | `systemd.volatile=overlay` runs in a systemd initramfs (dracut); Armbian uses initramfs-tools, so it does nothing. `systemd.volatile=state` (only `/var` in RAM) leaves `/etc` read-only: host name, passwords and network changes fail. Not used. |
| What we use | Our own initramfs-tools script, `care-overlay` (init-bottom, about 60 lines): it mounts the SD's root read-only at `/run/care-sd`, a tmpfs (25 % of RAM) at `/run/care-ram`, and the overlay as `/`, and comments out fstab's root line in RAM. It uses only shell builtins, `cat`, `mkdir`, `mount` and `modprobe`: Armbian's initramfs has klibc's tools and no `grep`, `sed`, `awk` or `rm`. A first version that called `grep` fell back to a writable root in QEMU, which is how this was found. |
| When the root turns read-only | Once the box has its data disk: the script acts only when `/etc/systemd/system/var-lib-care.mount` exists, and `care.rw` on the kernel command line skips it. Before H2 the SD is writable, so the OS's own first start (resize, SSH keys, machine-id, Armbian's first login) is kept. |
| Pre-pulled images in a read-only store | Work. `/usr/lib/care/images` (1.1 GB) is an `additionalimagestores` of podman 5.4; `podman images` lists them read-only; containers start from them with their writable layers on the SSD. Through the RAM overlay the store's layers are an overlay below an overlay (depth 2), which the kernel allows (checked in QEMU). |
| The SSD | One GPT partition, ext4, label `care-data`, mounted by UUID at `/var/lib/care` (`var-lib-care.mount`, `nofail`). `/etc/care`, `/var/lib/containers/storage` and `/var/log/journal` are directories on it, bind-mounted (`etc-care.mount`, …). Care's data units have `RequiresMountsFor=` and `ConditionPathIsMountPoint=/var/lib/care` (before H2 they do not start); Caddy and the agent only `RequiresMountsFor=` (they run before H2 to serve Hello). |
| H2 | Lists whole disks with nothing mounted (never the SD), 4 GB or more, largest first; erase → `sfdisk` → `mkfs.ext4` → copy `/var/lib/care` and `/etc/care` onto the disk → mount units → stop Care → delete the SD's copies (the root key and secrets must not stay on the card) → restart. |
| Unit files after H2 | `care up`, `care update`, restores and rollbacks write the quadlets (new pins) and the binary to the SD too: `board.Persist` remounts `/run/care-sd` read-write for a moment, rewrites changed files in place, and remounts it read-only. Everything else Care writes is on the SSD. |
| OS changes | `sudo care os` (a shell) or `sudo care os apt upgrade` chroots into `/run/care-sd`, remounted read-write while it runs; changes show after a restart. |
| The clock | The Radxa ZERO 3E has no battery clock, and fake-hwclock's and timesyncd's files are in RAM: the agent keeps the last time it saw in `/var/lib/care/clock` and moves the clock forward to it at start when NTP has not set it. |
| RAM | Armbian's `armbian-ramlog`, `rsyslog` and apt's daily timers are disabled in the image (`DISABLE_UNITS`): they would only fill the RAM root. |

### Phase 3 test results (2026-12-07, QEMU arm64 `virt` on Docker Desktop, Apple silicon, TCG; Care `c56557c`, care_fe `develop` `sha256:8a2f15af…`)

Each image ran in QEMU's `virt` machine with Debian's generic kernel (`test/image/`), the guest without network
access, emulated (no KVM in Docker Desktop): a few minutes to Hello, about an hour for Care's first migrate.

| Check | `rpi` | `radxa-zero3` |
|---|---|---|
| Build on a Mac (Docker, arm64) and in CI (`ubuntu-24.04-arm`) | 6 min each; about 950 MB as `.img.xz`, 4.1 GB unpacked | the same |
| CI and local builds of the same commit | the same pins (Care `c56557c…`, web app `8a2f15af…`), sizes within 0.5 %; not bit-identical (time stamps) | the same |
| Base image SHA-256 checked; nothing of a box in the image (no `/etc/care`, no `/var/lib/care`) | pass | pass |
| Partition table after the shrink (`sfdisk --verify`) | pass (MBR) | pass, after a fix: cutting the file left a GPT that described the larger disk |
| Armbian's initramfs and the `uInitrd` u-boot loads carry `care-overlay` and `overlay.ko` | — | pass (`update-initramfs` in the chroot; Armbian's hook makes the `uInitrd`) |
| First start offline: `care-firstboot` → `care up` with the image's pins and web app → Hello | pass: Hello 5½ min after power-on | pass: Hello 4 min after power-on |
| Raspberry Pi Imager's customisation (cloud-init files on the boot partition): host name, user, SSH | pass: `carebox.local`, user `tester` signs in over SSH | — |
| `/` → Hello; the trust page and `ca.crt` over HTTP; a certificate from the box's own CA | pass | pass |
| H0: the box's clock 2 days behind → "Is it …?" → clock set; Caddy makes new certificates; Hello reloads and carries on (to H8) | pass, after a fix: Hello reloaded before Caddy had restarted (`clock.restarting` now says when it has) | — |
| H2: lists the USB disk (not the SD), refuses without the tick, erases, moves Care, restarts; Hello carries on with H3 | — | pass, about a minute, after two fixes: the kernel re-reads the new partition table (`partx -u`), and `lsblk -J` prints no tree without `NAME` |
| After the restart: `/` is the RAM overlay over `/run/care-sd` (read-only, writes refused); `/var/lib/care`, `/etc/care`, container storage and the journal on the USB disk | — | pass, after two fixes in `care-overlay`: Armbian's initramfs has no `grep`, and klibc's `mount` needs a device for a remount |
| Containers from the read-only image store on the SD, through the RAM overlay; their writable layers on the SSD (200 KB) | — | pass |
| The whole welcome on the read-only box: Hello H3–H10, the clinic set up, Asha signed in to Care, Setup Assistant W1–W4 with two staff cards, a staff member signs in with a card (`test/box/welcome.cjs`) | H1–H8 (Care was still migrating) | pass |
| Restart after setup: Hello stays closed, Care comes back with its data, `care doctor` all green but the clock (no network) | — | pass; **0 KB written to the SD** in that start, RAM root 200 KB |
| On the read-only box, `care up` after a settings change (the backup time) and with a new binary: the timer and the binary reach the SD, which is read-only again afterwards | — | pass, after a fix: replacing a file by rename left the overlay holding a deleted file, and the kernel refused `remount,ro` ("busy"); files are now rewritten in place, and the remount retries after dropping cached dentries |
| `sudo care os <command>`: writes to the SD itself; read-only again afterwards | — | pass |
| SSH (2026-12-08): `root` with Armbian's `1234` refused (`permitrootlogin without-password`); after H6 with a test key, `care` signs in with the key and with the Care password and uses sudo without a password; the account, its key and its sudoers file are on the SD too; after a restart all of that still works, with 0 KB written to the SD | — | pass |
| `.deb` in a Debian trixie container: `apt install ./care-seed_…deb` pulls podman and the rest; `care version` | pass | |

Found on the way: the builder's loop devices were never released (a subshell); a power cut while the root was still
writable left Armbian's `/etc/armbian-release` (which `armbian-hardware-optimization` rewrites with `sed -i` at every
start) with NULs and another file's contents: the SD damage the read-only root exists to prevent.

What QEMU cannot check, and needs the boards: the vendors' boot chains and kernels (Pi 4 and Pi 5 firmware, Armbian's
u-boot and its 6.18 rockchip64 kernel with the `uInitrd` the builder regenerated), the Pi's `resize` at first start,
Wi-Fi, the Radxa's USB 3.0 port with a self-powered SSD, real SD and SSD speeds, first-migrate time on a Pi 5 and an
RK3566, and a week of use (`findmnt /` still an overlay, the SD unchanged).

Open:

- ~~**Armbian's default `root` password.**~~ **Decided 2026-12-08 (the owner): off, with a way in for developers.**
  Every image has `PermitRootLogin prohibit-password` in an sshd drop-in, so Armbian's `root`/`1234` works on the
  console only. When the welcome creates the operator's Care account (H6), the agent sets up a box account, `care`:
  the same password as the Care account (on by default, off under **More options**), an optional SSH public key
  pasted in H6, passwordless sudo, and SSH turned on. On a read-only box it is written to the SD too. Only on boxes
  made from an image. `board.SetUpAccount`; checked in QEMU on the Radxa image (results above).
- A data disk that dies: Care does not start without it; setting up a new one (H2 again) needs the old mount unit
  removed with `sudo care os`. Restoring a backup to a new disk is not built.
- `care update --os` (plan §10) became `care os apt upgrade`.

## 13. Decisions taken (override any)

| # | Decision | Why |
|---|---|---|
| D1 | The project is **CARE Seed** (`care-seed`); the CLI and binary are `care` (`care up` sets up, repairs and starts; `care down` stops); the package is `care-seed`; paths are `/etc/care`, `/var/lib/care` and `/run/care`; units and containers are `care-*`, with `care.target` and the agent `care-seed.service`; the agent's URLs are `/_seed/*` and the plug is `care_seed_fe`. The GitHub repository is renamed by the owner (the Go module and `install.sh` already say `rithviknishad/care-seed`), and `get.ohc.network` is to serve the latest `install.sh`. | The owner's names (2026-12-04, replacing Diya the same day). `care up` says what it does; on the box, everything is Care's. |
| D2 | Rewrite on a branch; delete old trees there once the new path works. | The coupling in the old agent (render model, service layer) makes pruning slower than a rewrite. `main` at `f2c8902` keeps the old code (the old agent had no `v*` tags). |
| D3 | Podman network, not a pod. | Ubuntu 24.04 LTS (podman 4.9). |
| D4 | Setup open to the first visitor until done; Care superuser auth afterwards. | One account system; the same model as Home Assistant. |
| D5 | Daily `pg_dump` backups, no PITR. | Simplicity; §8. |
| D6 | Local name-constrained CA now; public certificates in phase 4. | No service to operate for a box to work. |
| D7 | No backend plugs. FE plugs only through `REACT_ENABLED_APPS`. | Backend plugs need an image build. |
| D8 | Existing devices (lumine, care.local, "clinic") are reflashed or reinstalled, with a `pg_dump` import if their data matters. No in-place migration from 0.3.x. | They are the owner's test devices. |
