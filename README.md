# CARE Seed

*Plant CARE anywhere.*

CARE Seed puts [CARE](https://github.com/ohcnetwork/care), the open-source EMR of the Open Healthcare Network, on a small
Linux box: a Raspberry Pi, a Radxa board, an old PC. One command sets it up; staff open `https://<box>.local` from any
phone or computer on the clinic's network.

A seed is small, cheap and planted locally, and it grows into something larger. Every clinic runs a seed: one of many
small deployments, each a node of the Open Healthcare Network.

## Install

On Debian 13, Raspberry Pi OS (trixie), Armbian (trixie) or Ubuntu 24.04 and newer, with 2 GB of RAM or more:

```bash
curl -fsSL get.ohc.network | sh
```

Until `get.ohc.network` serves the installer, use
`curl -fsSL https://github.com/rithviknishad/care-seed/releases/latest/download/install.sh | sh`. The script asks for
sudo, checks the download's SHA-256 and runs `care up`, which installs podman, starts Care and prints its
address. The first start prepares the database and takes several minutes. Then make the first account:

```bash
sudo care manage createsuperuser
```

Each device trusts the box once, so Care opens without a warning: open `http://<box>.local/_seed/ca.crt` on the
device, or see the box page at `https://<box>.local/_seed/`.

## Use

| Command | Does |
|---|---|
| `care status` | What runs, the versions, the last backup |
| `care logs [api\|worker\|beat\|db\|redis\|s3\|caddy] [-f]` | Logs |
| `care doctor` | Checks the box and says what to fix |
| `care update` | Installs the latest Care; backs up first and goes back by itself if Care does not start |
| `care backup` / `care backups` / `care restore <dir\|latest>` | Backups (also daily at 02:30) |
| `care rollback` | Back to the versions and data from before the last update |
| `care up` | Repairs the box and applies changes to `/etc/care/config.yaml` |
| `sudo care down` | Stops Care; `care up` starts it again |

More: [docs/install.md](docs/install.md), [docs/operate.md](docs/operate.md), [docs/configure.md](docs/configure.md).

## How it works

CARE Seed runs upstream's own artifacts and nothing else of its own but one Go binary:

- `ghcr.io/ohcnetwork/care:latest` (the API, the worker and the scheduler), with `postgres:17-alpine`,
  `redis:8-alpine`, `versity/versitygw` (S3 files on the disk) and `caddy:2-alpine` (HTTPS);
- `ghcr.io/ohcnetwork/care_fe-build:develop`, care_fe's prebuilt web app, with a `runtime-env.js` written by CARE Seed;
- `care`, which writes podman quadlets, Caddy's config and Care's settings, pins every image by digest, and runs
  backups and updates.

Plan and decisions: [plans/10-slim-down.md](plans/10-slim-down.md). Onboarding inside Care:
[plans/11-onboarding.md](plans/11-onboarding.md).

## Develop

```bash
go test ./...
test/box/run.sh          # a full install in a throwaway systemd container (Docker, privileged)
```

CARE Seed is an independent project, not an official part of the Open Healthcare Network.
