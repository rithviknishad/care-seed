# Operate

## What runs

| Unit | Is |
|---|---|
| `care.target` | Care and everything it needs |
| `care-db`, `care-redis`, `care-s3` | PostgreSQL 17, Redis 8, versitygw (Care's files, as plain files) |
| `care-beat` | Celery beat; migrates the database first, so `care-api` and `care-worker` start after it |
| `care-api`, `care-worker` | Care's API and background tasks |
| `care-caddy` | HTTPS, the web app, and the routes to the API, the files and the agent |
| `care-seed.service` | The agent: the welcome (`/_seed/hello/`) and its setup API, the `care_seed_fe` plug, the trust page, the "getting ready" page, the S3 buckets, and new LAN addresses |
| `care-backup.timer` | The daily backup |
| `care-update.timer` | The nightly update, only with `update.auto: true` |

The containers share the podman network `systemd-care` and find each other by name. Only Caddy publishes ports
(80, 443); the API (9000) and versitygw (7070) are also published on 127.0.0.1 for the agent.

Caddy sends `/api/`, `/static/` and Django's own admin, `/django-admin/`, to Care's API; the web app has every other
path, `/admin/…` included (Care's admin pages and **This box**, `/admin/seed`). `/_seed/…` is the agent's.

| Path | Holds |
|---|---|
| `/etc/care/config.yaml` | the settings ([configure.md](configure.md)) |
| `/etc/care/secrets.env` | generated secrets (0600) |
| `/etc/care/ca/` | the box's root certificate and key |
| `/etc/care/care.env`, `/etc/care/caddy/` | generated; do not edit |
| `/var/lib/care/{db,s3,redis,caddy}` | data |
| `/var/lib/care/fe/<digest>/`, `fe/current` | web app bundles |
| `/var/lib/care/backups/` | backups |
| `/var/lib/care/state.json` | pinned versions, the previous versions, last backup and update |
| `/var/lib/care/setup.json` | the welcome's state: open, done, the solution and the facility it set up |

## Status and problems

```bash
care status            # or: care status --json
sudo care doctor       # checks and fixes to try
sudo care logs api -f  # api, worker, beat, db, redis, s3, caddy, seed (the agent); no part: all of them
```

## Stop and start

```bash
sudo care down   # stops Care; the data, settings and versions stay
sudo care up     # starts it again (and repairs anything missing)
```

## Updates

CARE Seed follows `ghcr.io/ohcnetwork/care:latest` and `ghcr.io/ohcnetwork/care_fe-build:develop` (Care 3.1 lives on
`develop`). Versions are pinned by digest, so a reboot never changes them.

```bash
sudo care update --check   # what is new
sudo care update           # asks, then: download while Care runs, back up, switch, wait
```

If Care does not come back within 40 minutes, `care update` goes back by itself: the previous versions, and (when Care
itself changed) the database and files from the backup it made just before. `sudo care rollback` does the same by
hand later; data written after the update is lost, but stays in a `pre-restore` backup.

## Backups

A backup is a directory `/var/lib/care/backups/<time>[-reason]/` with:

| | |
|---|---|
| `db.dump` | `pg_dump -Fc` of the database |
| `s3/` | Care's files, copied with `rsync -aX --link-dest`: unchanged files are hard links to the previous backup |
| `etc/` | `/etc/care`: settings, the root certificate, secrets |
| `manifest.json` | when, which versions made it |

Daily at `backup.at` (02:30), before each update, and with `sudo care backup`. The newest `backup.keep` (14) stay. A
backup on the same disk does not survive a dead disk: copy `/var/lib/care/backups` elsewhere, or set `backup.dir` to
a mounted USB disk (ext4: versitygw keeps file details in extended attributes).

```bash
sudo care backups
sudo care restore latest              # or a directory
```

A restore puts back the database, the files, the root certificate (devices keep trusting the box), the secrets
except the database login, the settings, and the versions that made the backup; then Care starts. It backs up the
current data first (`pre-restore`). To move to a new box: install CARE Seed there, copy a backup directory into
`/var/lib/care/backups/`, and restore it.
