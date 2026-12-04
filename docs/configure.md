# Configure

`/etc/care/config.yaml`. Every key has a default, so the file can stay empty. After a change, apply it:

```bash
sudo care up
```

```yaml
# The address staff type, and the one Care puts in links and file URLs. Default: <hostname>.local
name: clinic.local
# More addresses to answer on (the LAN IPs and localhost are always included).
names: [care.home.arpa]

# What CARE Seed follows. "care update" moves to their newest digests.
images:
  care: ghcr.io/ohcnetwork/care:latest
  fe: ghcr.io/ohcnetwork/care_fe-build:develop
  postgres: docker.io/library/postgres:17-alpine
  redis: docker.io/library/redis:8-alpine
  s3: docker.io/versity/versitygw:latest
  caddy: docker.io/library/caddy:2-alpine

backup:
  dir: /var/lib/care/backups
  keep: 14
  at: "02:30"

update:
  auto: false      # true: install updates every night at "at"
  at: "03:30"

# Whether Care's web app sends error reports to the Care team (upstream's default: yes). The welcome
# asks; Admin → This box changes it. false writes an unresolvable Sentry address into runtime-env.js.
error_reports: true

# Care's settings (care.env). CARE Seed's own values can be overridden here.
care_env:
  CONN_MAX_AGE: "60"
  # Minutes a closed Care tab stays signed in. CARE Seed sets 720 (12 h); Care's own default is 30.
  JWT_REFRESH_TOKEN_LIFETIME: "480"

# The web app's runtime settings (REACT_*), written to /runtime-env.js. Build-time settings
# (title, cover image, component overrides) cannot be changed here.
fe_env:
  REACT_DEFAULT_COUNTRY: IN
```

`runtime-env.js` is written in layers, later ones winning: CARE Seed's defaults (the same-origin API, the
`care_seed_fe` plug, no patient OTP sign-in, …), the solution chosen in the welcome (for example the pharmacy's
billing settings, from `internal/setup/templates/*.yaml`), this box's district for new patients' addresses, the
error-reports choice, then `fe_env`.

## Names and certificates

The root certificate in `/etc/care/ca/` is limited to names under `.local`, `.home.arpa`, `.internal`, `.lan` and
`localhost`, and to private IP addresses. A name outside these (for example a public domain) gets a certificate that
browsers reject; public names with real certificates are a later phase.

Care's file links use `name`: devices must reach the box under that name (mDNS for `.local`, or a DNS entry on the
router).

## Changing images

To follow a release instead of `develop`, change the tag (or set a digest: `…/care@sha256:…`) and run
`sudo care update`. `care up` keeps the running versions unless an image's name changed.
