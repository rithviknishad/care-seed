# 11 — Onboarding: from power-on to signed in to Care

Written 2026-12-04. Status: **accepted** (the owner accepted the two-act flow on 2026-12-04, after the clickable
prototype in `design/onboarding/index.html`, and answered Q-2 to Q-6 the same day; see §11). **Built** the same day on
branch `care-seed-welcome` and tested end to end in the test box: §13 says what differs from this design. It refines plan 10 §5–§6 (welcome flow,
templates) and uses the new names (`care`, `/etc/care`, `/var/lib/care`, `care-*` containers, `/_seed/*`).

Evidence comes from `origin/develop`: care_fe `ef60eab`, care `cdc603d` (2026-12-02). It is cited as
`repo:path:line@origin/develop`. The old plugs are cited at `care-pi:<path>@f2c8902`, because the Phase 1 branch
deletes `plugs/`. Nothing here was run on a box; it all comes from reading code. Assumptions are listed in §12.

## 0. In short

- **Two acts, one origin, one visual language.**
  - **Act 1, "Hello":** a small Care-styled page that the `care` agent serves at `/_seed/hello`. It asks only what must come
    before Care can run or before an account exists: language, disk, solution, facility, and your account. It also
    asks whether to send error reports, and covers the device trust step. The first `migrate` runs behind these screens.
  - **Act 2, "Setup Assistant":** inside Care, as the `care_seed_fe` plug, after the operator is signed in. It covers the
    team, staff devices, and "done".
  - The box page (status, update, backup) becomes a Care admin page of the same plug.
- **Hand-off.** When the agent creates the operator's superuser, it mints that user's tokens inside the container. The
  Hello page puts them in `localStorage` (`care_access_token`, `care_refresh_token`) and opens Care.
- **What `care up` does not need:** a bootstrap user, a backend plug, or any extra container mount.
- **Setup script.** One Python script runs through `podman exec -i care-api python manage.py shell -c`. It ports the
  old plug's services, which still match develop. The catalog is extended so a pharmacy can dispense.

## 1. Recommendation and why

**Recommendation: (d) the two-act hybrid.** Act 1 is pre-Care and served by the agent. Act 2 runs inside Care as the
`care_seed_fe` FE plug, loaded from the box through `REACT_ENABLED_APPS`.

Why:

1. **No plug UI can run before sign-in.** Care attaches plugin routes only under the signed-in `/_app` layout
   (`care_fe:src/lib/router/pluginRoutes.tsx:16-17@origin/develop`, `care_fe:src/routes/_app.tsx:9-11@origin/develop`).
   The login page has no plugin slot (`care_fe:src/components/Auth/Login.tsx:1-84@origin/develop`). So the screens that
   come before an account exists cannot be a plug.
2. **Care's shell needs the API, and the API needs the first `migrate`.** The `migrate` takes minutes. Beat runs
   `migrate`, `sync_permissions_roles` and `sync_valueset` before it reports healthy
   (`care:scripts/celery_beat.sh:18-23@origin/develop`), and the API starts after that. Any design that renders
   inside Care from the first screen shows a spinner for minutes. Act 1 hides that time behind useful questions.
3. **The owner prefers the setup to happen inside Care, and with this split it does.** Everything after the account
   happens in Care: a full-screen assistant, the team, staff sign-in cards, and the box page. Act 1 reuses Care's
   sign-in frame and tokens, so it reads as Care's own welcome.
4. **One identity.** The operator's own superuser is created once, and nothing has to be revoked later.

Rejected:

| Option | Why not |
|---|---|
| (a) Public (pre-login) plug route | Not possible. Plugin routes get `/_app` as parent and inherit its `requireStaff` guard (`care_fe:src/lib/router/pluginRoutes.tsx:135-140,170-186@origin/develop`, `care_fe:src/lib/router/auth.ts:100-109@origin/develop`). |
| (b) Bootstrap superuser, and the first visitor gets its session | Care's shell cannot render until `migrate` finishes, so screen 1 would be minutes away. It also adds a second superuser to hand out and then deactivate (simplejwt rejects inactive users, but the audit trail names the bootstrap user). And a plug still cannot hide the shell or replace the dashboard. |
| (c) Everything in an agent page (plan 10 §5 as written) | Kept only for what must come before an account. The rest moves into Care, as the owner prefers. |
| (d′) Pre-login overlay mounted by the plug's manifest module, or by code in `runtime-env.js`, on top of Care's login page | Plugs do load before sign-in (`care_fe:src/App.tsx:42-48@origin/develop`), but rendering from import side effects is not a plugin contract. It would break silently if upstream deferred plug loading until after sign-in, on the most critical screen of a new box. |
| (e) Backend plug that adds a pre-login setup API inside Care | Possible without a build (Q3, §2.3). But the agent's `manage.py shell` does the same job and adds no risk at Care start. D7 stands. |
| (f) Use upstream `ohcnetwork/care_onboarding_fe` as it is | It runs after login and calls Care's REST API, with routes `/admin/onboarding`. But it is a long wizard that does not use templates, and its automatic start needs a build-time `UserDashboard` registration. Use it as a reference: its India data (MIT) and REST payloads. |

## 2. What care_fe and care allow (Q1–Q3)

### 2.1 What a runtime FE plug can add (Q1)

The manifest type is `care_fe:src/pluginTypes.ts:292-323@origin/develop`.

| Contribution | Status on develop | Evidence |
|---|---|---|
| `routes` (pages) | **Only under the signed-in layout.** Core paths win over plug paths. A plug route inherits the layout flags and `beforeLoad` guards of the deepest core layout whose path is a prefix of it. Example: `/admin/x` gets the admin sidebar and the superuser guard. | `pluginRoutes.tsx:56-103,158-186`, `care_fe:src/routes/_app/admin.tsx:6-10@origin/develop` |
| Full screen (no sidebar) | **Not through the router.** A plug cannot set `staticData.sidebar=false`, and no core full-screen route has children for a plug to inherit from. **Workaround:** the page draws a `fixed inset-0 z-50` surface; the shell stays mounted underneath it. | `pluginRoutes.tsx:79-86,176`, `care_fe:src/lib/router/staticData.ts:28-32,49@origin/develop`, `care_fe:src/Routers/AppShell.tsx:50-52@origin/develop` |
| Nav items | `navItems`, `billingNavItems` (facility sidebar), `adminNavItems`, `userNavItems` (user menu), and `hiddenNavItems` (hide core links by id, e.g. `facility.billing`). | `care_fe:src/components/ui/sidebar/facility/facility-nav.tsx:45-142,164-168@origin/develop`, `…/admin-nav.tsx:131`, `…/nav-user.tsx:44-46`, `…/nav-main.tsx:52-68,163-182` |
| Slots (`components`) | 20 named slots, for example `FacilityHomeActions` (`{facility}`), `UserProfileSections`, `PatientHomeActions`. | `pluginTypes.ts:81-84,172-193` |
| Tabs and widgets | `encounterTabs`, `encounterWidgets`, `encounterFileTabs`, `organizationTabs` (govt organisation pages), `devices`, `registeredQuestionGroups`. There is no facility-tab or patient-tab key. | `pluginTypes.ts:306-322` |
| `overrides` (replace core components) | **Unusable.** Only components registered at build time can be overridden, and the published build registers none. | `care_fe:docs/care-apps-plugin-overrides.md:77@origin/develop`, `care_fe:.env@origin/develop` (no `REACT_MFE_REGISTERED_COMPONENTS`), `care_fe:docs/runtime-configuration.md:78@origin/develop` |
| Login page | **Nothing pluggable.** Runtime branding only: `REACT_MAIN_LOGO`, `REACT_STATE_LOGO`, `REACT_CUSTOM_LOGO`, and the locales. | `care_fe:src/components/Auth/AuthLayout.tsx:27-49@origin/develop` |
| Plug loading | From `REACT_ENABLED_APPS` (runtime) merged with `GET /api/v1/plug_config/` (no authentication). It happens before sign-in. A relative URL is resolved against the page. | `care_fe:src/PluginEngine.tsx:45-55,75-86@origin/develop`, `care_fe:src/Utils/plugConfig.ts:12-63@origin/develop`, `care_fe:src/Utils/careApps.ts:16-18@origin/develop`, `care:care/users/api/viewsets/plug_config.py:36-44@origin/develop` |
| Shared modules | `react`, `react-dom`, `react-i18next`, `@tanstack/react-query`, `@tanstack/react-router`, `sonner`, `decimal.js`. **`raviger` is gone**, so the old FE plug, which shares it, is broken. | `care_fe:vite.config.mts:452-466@origin/develop`, `care-pi:plugs/care_pi_onboarding_fe/vite.config.ts:40@f2c8902` |

### 2.2 Session facts the hand-off relies on (Q2)

- **Token storage.** Tokens live in `localStorage` as `care_access_token` and `care_refresh_token`
  (`care_fe:src/common/constants.tsx:6-11@origin/develop`). They are read when the app mounts
  (`care_fe:src/Providers/AuthUserProvider.tsx:86-88,125-130@origin/develop`). The refresh token is used every 5 min
  while a tab is open (`AuthUserProvider.tsx:163-173`, `care_fe:care.config.ts:108-112@origin/develop`).
- **Language.** The language is `localStorage.i18nextLng` (`AuthLayout.tsx:69-72`).
- **Minting tokens.** Care's login view issues `RefreshToken.for_user(user)` (`care:config/auth_views.py:134-136@origin/develop`),
  so the setup script can mint the same pair without the login endpoint. That endpoint is rate-limited, and after
  5 failures it asks for a captcha that needs Google (`auth_views.py:46-80`).
- **Token lifetimes.** Access tokens last 10 min and refresh tokens 30 min. Refresh rotates, and
  `CHECK_REVOKE_TOKEN=True` means a password change revokes existing tokens (`care:config/settings/base.py:435-445@origin/develop`).

### 2.3 Backend plugs without an image build (Q3)

**Possible, but not needed.**

- `PlugManager` reads `ADDITIONAL_PLUGS` from the environment every time settings load
  (`care:plugs/manager.py:21-27@origin/develop`). It adds the plug apps to `INSTALLED_APPS` and mounts
  `api/<plug>/` (`care:config/settings/base.py:19,174-181@origin/develop`, `care:config/urls.py:111-112@origin/develop`).
- `pip install` happens only in the image build (`care:docker/prod.Dockerfile:39-44@origin/develop`). `start.sh`
  installs nothing (`care:scripts/start.sh:21-29@origin/develop`).
- So a pure-Python plug that is bind-mounted on `PYTHONPATH`, together with `ADDITIONAL_PLUGS`, would load at start
  without a build. This was not run.
- **The onboarding needs no backend plug.** Every step is either a Care REST call or ORM through `manage.py shell`
  (§5). D7 stands.

## 3. Architecture

| Piece | Lives in | Served at | Notes |
|---|---|---|---|
| **Hello** (Act 1) | `care` binary (embedded `web/dist/hello`) | `/_seed/hello`, `/_seed/trust` | React 19, Tailwind v4, a copy of the careui tokens (§9), self-hosted Figtree. Own React (no host). About 150 kB gzip budget. Works offline. |
| **`care_seed_fe` plug** (Act 2 and the box page) | `care` binary (embedded `web/dist/plug`) | `/_seed/plug/assets/remoteEntry.js` | Vite with `@originjs/vite-plugin-federation`, exposes `./manifest`, shares the host list in §2.1, and keeps CSS scoped (the old `postcss-scope-plugin`). One `web/` project with two entries, so Hello and the plug share components. |
| Setup API | `care serve` | `/_seed/setup/*` | §4 |
| Box API | `care serve` | `/_seed/box/*` | Bearer token of a Care superuser (§4.1). |
| Trust | `care serve` | `/_seed/ca.crt`, `/_seed/ca.mobileconfig` | Name-constrained root (plan 10 §3.3). |
| Setup script | `care` binary (embedded `setup/seed_setup.py`) | `podman exec -i care-api python manage.py shell -c "<script>"`, with JSON on stdin and JSON Lines on stdout | §5 |
| Templates | `care` binary (`templates/*.yaml`, `templates/packs/**`) | `GET /_seed/setup/templates` | §7 |
| Care settings | the agent's `fe` package | `/runtime-env.js` | §8 |

Plug manifest (sketch):

```ts
export default {
  plugin: "care_seed_fe",
  routes: {
    "/admin/seed": () => <BoxPage />,                 // admin sidebar + superuser guard, inherited
    "/admin/seed/welcome": () => <SetupAssistant />,  // draws its own full-screen surface
  },
  adminNavItems: [{ id: "seed.box", name: "This box", url: "/admin/seed", icon: <Server /> }], // lucide; Care's look (Q-6)
  components: { FacilityHomeActions: FinishSetupCard }, // superuser and assistant pending: "Finish setting up"
  hiddenNavItems: solution.hidden_nav_items,          // from /_seed/plug/solution.json (top-level await)
};
```

`REACT_ENABLED_APPS=seed/care_seed_fe@/_seed/plug/assets/remoteEntry.js` is always present in `runtime-env.js`. Because it
comes from the build or runtime configuration, it is read-only in Care's Apps admin page
(`care_fe:src/Utils/plugConfig.ts:15-22@origin/develop`), so an admin cannot remove it by mistake.

### 3.1 Setup state, in `state.json`

| `setup.state` | Meaning | Unauthenticated `/_seed/setup/*` | Caddy |
|---|---|---|---|
| `needs_disk` | `ro-root` board without a data disk; the stack cannot start | open, with claim | `/` and `/login` → `302 /_seed/hello` |
| `open` | The stack is starting or migrating; no Care user yet | open, with claim | same |
| `applying` | The script is running | `progress` only, to the claimer | same |
| `ready` | Account and facility exist; the hand-off is pending | `handoff`, to the claimer, once, within 30 min | redirects removed |
| `done` | Hand-off used or expired | closed (410). Only `GET /state` | — |

`setup.assistant` (`pending` → `done`) tracks Act 2. It changes no access rule: Act 2 only uses Care tokens.

## 4. HTTP API contract: `/_seed/setup/*`

Errors use one shape: `422 {"error":{"code":"invalid","fields":{"facility.phone":"…"}}}`. Other codes are `409`
(claimed or state conflict) and `410` (closed).

### 4.1 Authentication rules

- **`open`.** These endpoints are allowed only while the state is `needs_disk` or `open`.
  - `POST /claim` sets `seed_setup`, a 256-bit random value, as an `HttpOnly; Secure; SameSite=Strict;
    Path=/_seed/setup` cookie.
  - Every later call must carry it, plus the header `X-Seed: 1` and a same-origin `Origin`.
  - The claim lapses after 15 min idle. `care setup reset` on the host frees it.
  - The model is the first LAN visitor, as in Home Assistant (D4): whoever finishes H6 first becomes the superuser.
    There is no setup code (Q-2); the owner accepts this risk to keep setup simple.
- **`care`.** `Authorization: Bearer <care_access_token>`. The agent calls
  `GET http://127.0.0.1:9000/api/v1/users/getcurrentuser/` and requires `is_superuser: true`. It caches the answer
  for 60 s by `sha256(token)`. No cookies are involved, so there is no CSRF risk.

### 4.2 Endpoints

| Method and path | Auth | Request | Response |
|---|---|---|---|
| `GET /state` | none, always | — | `{"state":"open","claimed":true,"you":true,"board":{"profile":"radxa-zero3","needs_disk":false},"care":{"phase":"migrating","migrations":{"done":512,"total":850}},"clock":{"synced":true},"addresses":["https://care.local","https://192.168.1.20"],"assistant":"pending"}` |
| `POST /claim` | open | `{}` | `200 {"ok":true}` and the cookie, or `409 {"error":{"code":"claimed"}}` |
| `POST /clock` | open | `{"unix_ms":1796380800000}` | `200 {"synced":true}`. Only when NTP is not synced and the skew is over 5 min. The agent then reissues the Caddy certificates. |
| `GET /templates` | open | — | `[{"id":"clinic","label":"Clinic","summary":"…","icon":"stethoscope","preview":{"departments":5,"rooms":6,"forms":4,"medicines":30}}]` |
| `GET /regions` | open | — | `{"country":"IN","phone_prefix":"+91","pincode_pattern":"^[1-9][0-9]{5}$","states":[{"name":"Kerala","districts":["Ernakulam","…"]}]}` (from `locales/in.json`) |
| `GET /disks` | open | — | `[{"id":"usb-Samsung_T7_S5…","size_bytes":256060514304,"model":"Samsung T7","has_partitions":true}]` |
| `POST /storage` | open | `{"disk_id":"usb-Samsung_T7_S5…","erase":true}` | `202 {"job":"storage"}`. Formats, mounts, then starts the stack. Progress appears in `/state`. |
| `PUT /answers` | open | Partial answers, **no password**: `{"language":"hi","template":"clinic","facility":{"name":"Sunrise Clinic","phone":"+919876543210","state":"Kerala","district":"Ernakulam","pincode":"682001","address":"MG Road"},"account":{"first_name":"Asha","last_name":"K","username":"asha","phone":"+919812345678","email":"","gender":"female"},"error_reports":true}` | `200 {"answers":{…},"fields":{}}`, or `422` with field errors (Care's rules, §6). Saved to `/var/lib/care/setup/answers.json` (0600). |
| `POST /apply` | open | `{"password":"…"}` | `202 {"job":"apply"}`. Queued until beat is healthy, then the script runs (§5). The password is kept in memory only; if the agent restarts before the script runs, `/state` says `password_needed`. Idempotent: run it again after an error. |
| `GET /progress` | claimer | — | `{"steps":[{"id":"database","state":"done"},{"id":"migrate","state":"running","done":512,"total":850},{"id":"clinic","state":"pending"},{"id":"signin","state":"pending"}],"error":null}`. Poll every 2 s. An `error` looks like `{"step":"clinic","message":"…","details":"…"}`. |
| `POST /handoff` | claimer, `ready`, once, within 30 min | `{}` | `200 {"access":"…","refresh":"…","language":"hi","next":"/admin/seed/welcome"}`. The state becomes `done`, the cookie is cleared, and the agent forgets the tokens. |
| `GET /summary` | care | — | `{"facility":{"id":"<uuid>","name":"Sunrise Clinic"},"template":"clinic","departments":[{"key":"medicine","name":"General Medicine","id":"<uuid>"}],"locations":5,"forms":["Vitals","…"],"medicines":30,"roles":[{"key":"doctor","label":"Doctor"}]}` |
| `POST /team` | care | `{"members":[{"first_name":"Ravi","last_name":"M","role":"doctor","phone":"+919800000001","gender":"male","email":""}]}` | `200 {"members":[{"username":"ravi","password":"Xk7…","role":"doctor","department":"General Medicine"}]}`. Passwords are shown once and never stored. `422` gives per-row errors (`members[0].phone`). |
| `POST /finish` | care | `{}` | `200 {"assistant":"done"}` |

The trust endpoints `GET /_seed/ca.crt` and `GET /_seed/ca.mobileconfig` are public and always available.

## 5. The setup script (`seed_setup.py`) and Care on develop (Q4)

**How it runs.**

- Command: `podman exec -i care-api python manage.py shell -c "<embedded script>"`.
- **Input:** one JSON object on stdin, `{"mode":"apply|team|summary|check","template":{…},"answers":{…},"password":"…"}`.
  The agent parses the YAML and passes JSON.
- **Output:** JSON Lines on stdout: `{"event":"step","id":"facility","state":"done"}`, then
  `{"event":"result",…}` or `{"event":"error","field":"facility.phone","message":"…"}`.
- **Logging:** The agent never logs stdout, because it carries tokens and passwords.
- **Transactions and re-runs:** one `transaction.atomic()` per mode. Objects are found or made by natural key (rules
  of `care-pi:plugs/care_pi_onboarding/care_pi_onboarding/fixtures/README.md@f2c8902`), so a second run is safe.
- **Preconditions:** the run waits for beat healthy, which means `migrate`, `sync_permissions_roles` and
  `sync_valueset` are done (`care:scripts/celery_beat.sh:18-23@origin/develop`). It then checks that the `Facility
  Admin` role has permissions. Without roles, `Facility.save()` would create a bare role.
- **Offline catalog:** bound codings call the Snowstorm terminology server. For the curated template codes, the script
  replaces `validate_valueset` the same way upstream fixtures do
  (`care:care/fixtures/context.py:17@origin/develop`). A nightly CI job checks the same packs with validation on.
- **`apply` result:** `{"facility_id":…, "district_id":…, "location_ids":{…}, "access":…, "refresh":…}`. Tokens come
  from `RefreshToken.for_user(operator)`.

**Each step on develop.**

- "REST" names the endpoint the plug or a CI test can call.
- "Script" is what `seed_setup.py` does. It ports the old services, which a review against develop found have no
  hard breaks.
- Paths are `care:<path>@origin/develop`.

| Step | REST (permission) | Script (ORM / spec) | Old plug and fixtures |
|---|---|---|---|
| Govt organisations (state, district) | `POST /api/v1/organization/` `{name, org_type:"govt", parent, metadata}`. Superuser for govt and root organisations (`care/emr/api/viewsets/organization.py:157-170`). | `OrganizationWriteSpec`; `save()` fills the caches (`care/emr/models/organization.py:30-41`). Metadata `govt_org_type` `state`/`district`, matching `load_govt_organization_csv` (`care/emr/management/commands/load_govt_organization_csv.py:203-230`). That command downloads a CSV and needs ward rows, so it is not usable here. | `services/organization.py` matches; also set `system_generated`. `locales/in.json` still applies. |
| Operator (superuser) | None (no one exists yet) | `User.objects.create_superuser(username, email, password, phone_number=…)`. The manager forces `gender="non_binary"` (`care/users/models.py:38-41`), so set `gender` afterwards. `REQUIRED_FIELDS` are email and phone (`:144-147`). Email falls back to `<username>@seed.invalid`. | New (the plug assumed an existing user). |
| Facility | `POST /api/v1/facility/` (`FacilityCreateSpec`, `care/emr/resources/facility/spec.py:100-173`); superuser or `can_create_facility`. | Set `created_by=operator` before `save()`. `Facility.save()` creates the root "Administration" organisation and makes the creator its Facility Admin (`care/facility/models/facility.py:241-259`). Look `geo_organization` up yourself: the spec quietly sets an unknown UUID to `None` (`spec.py:169-172`). Run `mobile_or_landline_number_validator` on the phone, because `save()` does not (`care/utils/models/validators.py:93-123`). | Matches. `"Private Hospital"` and `"Other"` are valid types; there is no Clinic or Pharmacy type (`care/facility/models/facility.py:25-79`). |
| Departments | `POST /api/v1/facility/{fid}/organizations/` `{name, org_type:"dept"}`; superuser or Facility Admin (`care/emr/api/viewsets/facility_organization.py:65-111,157-175`). | `FacilityOrganizationWriteSpec` | Matches. |
| Roles | `POST /api/v1/role/` `{name, contexts, permissions}`; superuser (`care/security/api/viewsets/roles.py:30-54`). | Spec, then `RolePermission` bulk create, then clear the cache (as `services/roles.py` does). | Matches. Doctor, Nurse, Pharmacist and Facility Admin exist, and all 24 Receptionist slugs exist. **The system Pharmacist role cannot run a pharmacy alone:** it has no `can_read_facility`, catalog-write or supply-delivery permissions. The pharmacy template adds a custom role (§7). |
| Staff users | `POST /api/v1/users/` (`UserCreateSpec`, `care/emr/resources/user/spec.py:120-171`). Needs a unique, valid **email** and a unique **phone**. A null password makes Care send a reset email, and the create fails if the email fails. | ORM with the spec as in `services/staff.py`, with a generated password and the placeholder email. | Matches. Develop has no "must change password" flag. |
| Memberships | `POST /api/v1/facility/{fid}/organizations/{oid}/users/` `{user, role}`. Refused if the user is already in an ancestor or descendant organisation (`facility_organization.py:279-318`). | `FacilityOrganizationUser(organization, user, role)` | Matches (same branch rule). |
| Locations and rooms | `POST /api/v1/facility/{fid}/location/` (`FacilityLocationWriteSpec`, `care/emr/resources/location/spec.py:20-133`). **`organizations` on create are only permission-checked, not linked**: link with `POST …/location/{lid}/organizations_add/` (`care/emr/api/viewsets/location.py:132-161,217-234`). | Spec, then `FacilityLocationOrganization` | Matches (`ro`, `wa`, `bd`; beds are `instance` children of a `kind` ward). **New field `inventory_usage`** (`store|supplier|consumption|adjustment|none`) is not set; its effect in the FE is unverified. |
| Value sets | `POST /api/v1/valueset/`; instance level needs a superuser (`care/emr/api/viewsets/valueset.py:110-114`). Slug: 5–50 characters, no `system-` prefix. | `ValueSetSpec`, then set `auth_context` | Matches; no terminology call. |
| Questionnaires | `POST /api/v1/questionnaire/`, then `POST …/{id}/set_facility_organizations/` (`care/emr/api/viewsets/questionnaire/questionnaire.py:237-281,500-529`). | Spec as in `services/questionnaires.py` | Matches: 4 forms, UUID4 ids, valid types. `answer_value_set` is now an object (`{slug}`); the old forms do not use it. Questionnaires have no tags on develop. |
| Catalog: product knowledge | `POST /api/v1/product_knowledge/` (`care/emr/resources/inventory/product_knowledge/spec.py:94-130`); `can_write_facility_product_knowledge`. | Spec with `validate_valueset` patched (offline) | Fields and codes are valid (`care/fixtures/constants.py:49-53,147-170`). **But the plug stopped here, so nothing could be dispensed.** |
| Catalog: price and product | `POST /api/v1/facility/{fid}/charge_item_definition/` `{status, title, slug_value, price_components:[{monetary_component_type:"base", amount}], can_edit_charge_item, discount_configuration:null}`, then `POST /api/v1/facility/{fid}/product/` `{status, product_knowledge, charge_item_definition, extensions:{}}` (`care/emr/resources/charge_item_definition/spec.py:24-63`, `care/emr/resources/inventory/product/spec.py:28-57`). | Spec | **New** (pharmacy only, and the clinic's Pharmacy Store). |
| Pharmacy service | `POST /api/v1/facility/{fid}/healthcare_service/` `{name, internal_type:"pharmacy", locations, managing_organization, extra_details:"", styling_metadata}` (`care/emr/resources/healthcare_service/spec.py:18-55`). | Spec | **New.** Follows develop's own fixture order (`care/fixtures/scripts/default_fixtures.py:240-312`). |
| Stock | Delivery order, then supply delivery, then `PATCH status=completed`, which creates the `InventoryItem` (`care/emr/api/viewsets/inventory/supply_delivery.py:81-134`). | **Not in setup.** The operator receives real stock in Care. | — |
| Prerequisites | — | Beat already runs them. No identifier configs, tag configs, workspaces or `load_fixtures` are needed. Upstream has **no onboarding command**. `care/fixtures` is DEBUG-only, resets `admin/admin`, and imports `faker`, which the production image lacks (`care/fixtures/context.py:35-37`, `care/emr/management/commands/load_fixtures.py:28-31`, `docker/prod.Dockerfile:37`). | — |
| Tokens | `POST /api/v1/auth/login/` (rate-limited) | `RefreshToken.for_user(operator)` (`config/auth_views.py:134-136`) | New. |

Old artefacts:

| Artefact | On develop | Fate |
|---|---|---|
| `services/*.py` | No hard breaks | Ported into `seed_setup.py`. The DRF serializers, the step registry and the URLs are dropped. |
| `roles.json`, `facility_templates.json`, `valuesets.json`, `questionnaires.json` | Valid | Become template YAML and packs (§7). |
| `catalog.json` | Valid, but only product knowledge | Becomes `packs/medicines/*.yaml` with prices. |
| `demo.json` | Not reviewed | Dropped (no demo mode). |
| `locales/in.json` | Valid | Embedded in the `care` binary (served by `/regions`, used by the script). |
| `care_pi_onboarding_fe` | Broken: it shares `raviger`, and it relies on a `UserDashboard` override | Rewritten as `care_seed_fe`. Its wizard logic and staff validation carry over. |

## 6. Screen by screen

The look is Care's sign-in frame (§9), one question per screen, and a slide-and-fade between screens using careui's
`--ease-out`. Defaults come from the template and from earlier answers.

### Act 1 — Hello (`https://care.local/_seed/hello`, served by the agent)

| # | Screen (question) | Fields, defaults | Validation | Calls |
|---|---|---|---|---|
| H0 | *Only if the clock is wrong:* "Is it 4 Dec 2026, 10:42?" | One button: Yes, use this device's time | — | `GET /state`, `POST /clock` |
| H1 | **Hello.** "नमस्ते · வணக்கம் · Hello …", then "Choose your language" | Care's 6 locales (`care_fe:src/i18n.ts:13-20@origin/develop`); default from `navigator.language` | — | `GET /state`, `POST /claim`, `PUT /answers` |
| H2 | *Only boards with `needs_disk`:* "Where should Care keep its data?" | Disk cards (model, size); default the largest USB disk; checkbox "Erase Samsung T7 (256 GB)" | Checkbox required. Warn if under 32 GB. | `GET /disks`, `POST /storage`. **The stack and `migrate` start here.** |
| H3 | "What is this box for?" | Cards: Clinic, Pharmacy (Blank later), each with a one-line summary and a preview count; default Clinic | — | `GET /templates`, `PUT /answers` |
| H4 | "What is your clinic called?" | Name; placeholder from the template ("Sunrise Clinic") | 2–100 characters, trimmed | `PUT /answers` |
| H5 | "Where is it, and how do patients call you?" | State, then district (searchable); pincode; address (optional); phone (prefix `+91`) | Pincode `^[1-9][0-9]{5}$`. Phone passes Care's validator (`+91[6-9]\d{9}` or landline). | `GET /regions`, `PUT /answers` |
| H6 | "Create your account. You will run this Care." | First name, last name, phone (Care requires it), gender (optional), username (from the first name, editable), password with a show toggle; email under "More" | Username `^[a-zA-Z0-9_-]{3,}$`. Password: Django's validators mirrored in Go (8 or more characters, not only digits, not like the name or username, not in Django's common list). | `PUT /answers`, then `POST /apply {password}` on Continue |
| H7 | "Send error reports?" "If something goes wrong, Care can send a report to the Care team at Open Healthcare Network so they can fix it. Reports go only while this box is online. They say what went wrong and on which page." | **Send reports** (main button; upstream's default) and **Don't send**. "You can change this later on the box page." | — | `PUT /answers {"error_reports":true}` |
| H8 | "Make your devices trust this box" (shown while Care prepares) | Steps for this OS (detected), with "Download certificate"; QR code for a phone → `https://<LAN IP>/_seed/trust`; both addresses shown; "Skip for now" | — | `GET /_seed/ca.crt` / `.mobileconfig`, `GET /state` |
| H9 | *Only if not ready yet:* "Getting Care ready…" | Steps: Database ✓ · Preparing Care (512 of 850) · Setting up Sunrise Clinic · Signing you in. "This happens once." | On error: the message, **Try again** (re-runs `POST /apply`), and Details | `GET /progress` every 2 s |
| H10 | "Opening Care…" (about 1 s) | — | — | `POST /handoff`; sets `care_access_token`, `care_refresh_token` and `i18nextLng`; `location.replace(next)` |

Timing:

- H1–H8 take about 3–4 min, which covers the estimated first `migrate` on a Pi 5 (A1).
- On the curl path, `migrate` may already be done, and H9 never shows.
- If the plug's `remoteEntry.js` does not answer `200`, H10 uses `next=/facility/<id>/overview` instead, so the
  operator still lands signed in.

### Act 2 — Setup Assistant (in Care: `/admin/seed/welcome`, plug, full-screen surface, superuser)

| # | Screen | Fields, defaults | Validation | Calls |
|---|---|---|---|---|
| W1 | "Welcome to Care, Asha." What was set up: departments, rooms, forms, medicines | — | — | `GET /_seed/setup/summary` |
| W2 | "Who works with you?" (optional) | Rows: name, role (template roles; default the first clinical one), phone, gender; "Add person"; "Skip" | Phone unique and valid; at least a first name. Usernames are generated and made unique. | `POST /_seed/setup/team` |
| W3 | "Give these to your team" | One card each: username, one-time password, and a QR to `https://<LAN IP>/login` plus the trust steps; Print (`window.print`). "Ask them to change it in their profile." | — | — |
| W4 | "Sunrise Clinic is ready." | Main button **Register a patient** → `/facility/<id>/patient/create`; secondary **Open the clinic** → `/facility/<id>/overview` | — | `POST /_seed/setup/finish` |

Resuming: until `assistant=done`, the `FacilityHomeActions` slot shows superusers a "Finish setting up" card
(`care_fe:src/pluginTypes.ts:81-84,179@origin/develop`). The assistant can also be reopened from the box page
(`/admin/seed`, which also offers device trust later).

## 7. Solution templates

One YAML file per solution, plus shared **packs** (value sets, forms, medicines) so that clinic and pharmacy do not
copy data. The agent validates templates at build time (schema plus the Care enums above), and the nightly CI job applies
each template to `care:latest`.

```yaml
# templates/clinic.yaml
id: clinic
version: 1
label: {en: Clinic, hi: क्लिनिक}
summary: {en: "Consultations, nursing, a small pharmacy and sample collection."}
icon: stethoscope                        # lucide name
facility: {care_type: Private Hospital, features: [], placeholder: {en: Sunrise Clinic}}
departments:
  - {key: medicine, name: General Medicine}
  - {key: nursing, name: Nursing}
  - {key: desk, name: Front Desk}
  - {key: pharmacy, name: Pharmacy}
  - {key: lab, name: Laboratory}
locations:
  - {name: Reception, form: ro, mode: kind, departments: [desk]}
  - {name: Consultation Room 1, form: ro, mode: kind, departments: [medicine]}
  - name: Observation
    form: wa
    mode: kind
    departments: [nursing, medicine]
    children:
      - {name: Observation Bed 1, form: bd, mode: instance}
      - {name: Observation Bed 2, form: bd, mode: instance}
  - {name: Pharmacy Store, form: ro, mode: kind, inventory_usage: store, departments: [pharmacy]}
  - {name: Sample Collection, form: ro, mode: kind, departments: [lab]}
roles:                                   # offered on the Team screen, in this order
  - {key: doctor, label: {en: Doctor}, care_role: Doctor, department: medicine}
  - {key: nurse, label: {en: Nurse}, care_role: Nurse, department: nursing}
  - {key: receptionist, label: {en: Receptionist}, department: desk, custom: {use: receptionist}}
  - {key: pharmacist, label: {en: Pharmacist}, care_role: Pharmacist, department: pharmacy}
  - {key: admin, label: {en: Clinic administrator}, care_role: Facility Admin, department: Administration}
services:
  - {name: Pharmacy, internal_type: pharmacy, locations: [Pharmacy Store], department: pharmacy}
packs: [roles/receptionist, valuesets/clinic-common, forms/clinic-basic, medicines/essential-30]
prices: false                            # catalog only; the clinic sets prices later
care_settings:                           # merged into runtime-env.js (§8)
  REACT_ALLOWED_ENCOUNTER_CLASSES: amb,obsenc,emer
  REACT_DEFAULT_ENCOUNTER_TYPE: amb
  REACT_ENABLE_MINIMAL_PATIENT_REGISTRATION: "true"
  REACT_ENABLE_TOKEN_GENERATION_IN_PATIENT_HOME: "true"
plug: {hidden_nav_items: []}
```

```yaml
# templates/pharmacy.yaml
id: pharmacy
version: 1
label: {en: Pharmacy, hi: फ़ार्मेसी}
summary: {en: "A counter and a store: dispense, bill and keep stock."}
icon: pill
facility: {care_type: Other, features: [], placeholder: {en: Sunrise Pharmacy}}
departments:
  - {key: pharmacy, name: Pharmacy}
  - {key: desk, name: Front Desk}
locations:
  - {name: Counter, form: ro, mode: kind, departments: [pharmacy, desk]}
  - {name: Medicine Store, form: ro, mode: kind, inventory_usage: store, departments: [pharmacy]}
roles:
  - {key: pharmacist, label: {en: Pharmacist}, department: pharmacy, custom: {use: pharmacist-full}}
  - {key: cashier, label: {en: Cashier}, department: desk, custom: {use: receptionist}}
  - {key: admin, label: {en: Pharmacy owner}, care_role: Facility Admin, department: Administration}
services:
  - {name: Pharmacy, internal_type: pharmacy, locations: [Counter, Medicine Store], department: pharmacy}
packs: [roles/receptionist, roles/pharmacist-full, medicines/essential-30]
prices: true                             # charge item definition + product for each medicine
care_settings:
  REACT_ALLOWED_ENCOUNTER_CLASSES: amb
  REACT_DEFAULT_ENCOUNTER_TYPE: amb
  REACT_ENABLE_MINIMAL_PATIENT_REGISTRATION: "true"
  REACT_ENABLE_AUTO_INVOICE_AFTER_DISPENSE: "true"
  REACT_INVENTORY_DEFAULT_TAX_INCLUSIVE: "true"
  REACT_INVENTORY_EXPIRY_MONTH_OFFSET: "3"
plug: {hidden_nav_items: [facility.appointments, facility.queues, facility.referrals, facility.resources]}
```

```yaml
# templates/packs/medicines/essential-30.yaml (one entry)
- slug: paracetamol-500-mg
  name: Paracetamol 500 mg
  type: medication
  unit: tbl                 # → UCUM {tbl}            (from care/fixtures/constants.py)
  form: oral-tablet         # → SNOMED 421026006
  route: oral               # → SNOMED 26643006
  code: {sct: "90332006", display: Paracetamol-containing product}
  price: 2.00               # base price per unit; used when the template has prices: true
```

- `roles/pharmacist-full` is the system Pharmacist's slugs plus the facility, catalog-write and supply-delivery
  permissions. The exact list is checked against `care/security/permissions/*` in Phase 2.
- Packs follow the natural-key rules of the old fixtures: stable slugs and fixed UUID4 question ids.

## 8. Runtime settings (`runtime-env.js`) per template (Q5)

The agent writes three layers in this order: base (always), the template's `care_settings`, then per-box values after
`apply`. Values are strings, checked against `care_fe:scripts/validate-env.ts@origin/develop` before writing. An
invalid value stops Care from starting (`care_fe:docs/runtime-configuration.md:77@origin/develop`).

| Setting | Base | Clinic | Pharmacy | Why |
|---|---|---|---|---|
| `REACT_ENABLED_APPS` | `seed/care_seed_fe@/_seed/plug/assets/remoteEntry.js` | = | = | Act 2 and the box page |
| `REACT_CARE_API_URL` | `""` (same origin) | = | = | The build bakes in `careapi.ohc.network`; `""` is allowed (`validate-env.ts:119`) |
| `REACT_DISABLE_PATIENT_LOGIN` | `true` | = | = | Patient OTP login needs SMS. Anonymous `/` then goes to `/login` (`care_fe:src/routes/index.tsx:10-19@origin/develop`). |
| `REACT_ALLOWED_LOCALES` | `en,hi,ta,ml,mr,kn` | = | = | The H1 choice is written to `i18nextLng` |
| `REACT_DEFAULT_COUNTRY`, `_NAME` | from the locale (`IN`, `India`) | = | = | |
| `REACT_APP_STORE_API_URL` | `""` | = | = | No calls to the online app store (`validate-env.ts:126`) |
| `REACT_SENTRY_DSN`, `_ENVIRONMENT` | unset: upstream's DSN and `staging` | = | = | Only if H7 is **Don't send**: `https://off@sentry.invalid/0` and `off`. Below the table. |
| `REACT_PATIENT_REG_MIN_GEO_ORG_LEVELS_REQUIRED` | `2` | = | = | Only state and district are loaded |
| `REACT_PATIENT_REGISTRATION_DEFAULT_GEO_ORG` | per box: the district UUID | = | = | Prefills patient address (`care_fe:src/components/Patient/PatientRegistration.tsx:150-158@origin/develop`) |
| `REACT_ALLOWED_ENCOUNTER_CLASSES` | — | `amb,obsenc,emer` | `amb` | Classes: `care_fe:src/types/emr/encounter/encounterCodes.ts:8-15@origin/develop` |
| `REACT_DEFAULT_ENCOUNTER_TYPE` | — | `amb` | `amb` | |
| `REACT_ENABLE_MINIMAL_PATIENT_REGISTRATION` | — | `true` | `true` | Quick registration at the desk |
| `REACT_ENABLE_TOKEN_GENERATION_IN_PATIENT_HOME` | — | `true` | — | Queue tokens at reception |
| `REACT_ENABLE_AUTO_INVOICE_AFTER_DISPENSE` | — | — | `true` | |
| `REACT_INVENTORY_DEFAULT_TAX_INCLUSIVE` | — | — | `true` | MRP pricing |
| `REACT_INVENTORY_EXPIRY_MONTH_OFFSET` | — | — | `3` | Blocks near-expiry stock |
| `REACT_DEFAULT_PAYMENT_METHOD` | `cash` | = | = | |
| `REACT_PAYMENT_LOCATION_REQUIRED` | `false` | = | = | One-room sites |

The clinical effect of each template flag is a proposal, to be checked on lumine in Phase 2 (A6).

**Error reports (Q-3).** H7's answer is saved as `error_reports: true|false` in `/etc/care/config.yaml` (default
`true`, upstream's behaviour). The box page can change it later.

- **What a report holds.** care_fe calls `Sentry.init({dsn, environment})` with the browser SDK's defaults
  (`care_fe:src/Integrations/Sentry.tsx:18-20@origin/develop`), plus `captureException` in the error boundary. So a
  report has the error, the page address (which can hold a record's ID), the browser, and breadcrumbs of recent
  console lines, clicks and requests. `sendDefaultPii` stays off. H7's copy must not promise more than this.
- **Turning it off.** A blank DSN falls back to upstream's (R6), so **Don't send** writes a valid DSN on a `.invalid`
  host, which never resolves (RFC 6761). The pair is needed because `validate-env.ts:274-280` wants both or neither.
  Nothing is sent; at most the device makes a failed DNS lookup. Ask upstream to let `REACT_SENTRY_DSN=""` turn
  Sentry off (`??` instead of `||` in `care.config.ts:117`, and `""` allowed in `validate-env.ts:128`). Then the agent
  writes `""`.
- **Nothing else to ask.** care_fe at `ef60eab` has no usage analytics (no analytics script or SDK). Care's API sends
  nothing either: its Sentry starts only when `SENTRY_DSN` is set (`care:config/settings/deployment.py:104`), and
  the agent never sets it. If upstream adds usage analytics later, H7's switch covers them too.
- Reports from boxes arrive in OHC's Sentry as `staging`, upstream's default environment. Labelling them `seed`
  would mean copying upstream's DSN into `runtime-env.js`, so that is left out.

## 9. Care's visual language (for the prototype)

| Item | Value | Where |
|---|---|---|
| Fonts | **Figtree Variable** (sans), **Geist Mono Variable** (mono), via `@fontsource-variable` | `care_fe:src/style/index.css:5-6@origin/develop`, `care_fe:src/style/careui.css:7-8@origin/develop` |
| Primary palette | `--primary-50…950` = **emerald**. `--primary` = `primary-800` on light, `primary-400` on dark; `--ring` = `primary-600`. A blue scale is used for `[data-theme="protanopia"]`. | `careui.css:17-27,51-52,70,110,148-161` |
| Neutrals and surfaces | `--background` white / neutral-950; `--foreground` neutral-950; `--muted` neutral-100; `--muted-foreground` neutral-700; `--border` neutral-200; `--sidebar` neutral-100 | `careui.css:31-85,88-144` |
| Semantic scales | `secondary`=neutral, `warning`=amber, `alert`=violet, `danger`=red (`--color-*-50…900`); `--destructive` red-600 | `index.css:125-170`, `careui.css:60` |
| Radius | `--radius: 0.625rem`; `lg`=radius, `md`=−2px, `sm`=−4px | `careui.css:29`, `care_fe:tailwind.config.js:15-19@origin/develop` |
| Motion | `--ease-out: cubic-bezier(0.23,1,0.32,1)`, `--ease-in-out`, `--ease-drawer` | `careui.css:11-14` |
| Components | shadcn with style **`base-vega`** (Base UI primitives, `@base-ui/react` 1.9.0), base colour neutral, CSS variables, **lucide** icons, the **careui registry** `https://careui.ohc.network/registry/care-ui/{name}/{name}.json`; 84 primitives in `src/components/ui/` | `care_fe:components.json@origin/develop`, `care_fe:package.json@origin/develop` |
| Styling stack | Tailwind v4 (`@import "tailwindcss"`, `@config tailwind.config.js`), `tw-animate-css` | `index.css:1-11` |
| Sign-in frame (Hello copies it) | `AuthLayout`: emerald gradient frame (`bg-primary … via-primary-700`), white `main` with `rounded-b-2xl`, `PixelCanvas`, language select; careui block "staff-sign-in-01" | `care_fe:src/components/Auth/AuthLayout.tsx:109-120@origin/develop` |
| Logos (same origin, fixed paths) | `/images/care_logo_on_light.svg`, `/images/care_logo_on_dark.svg` | `AuthLayout.tsx:41-44` |

The Hello page keeps its own copy of these tokens, so it renders without Care's hashed CSS. The plug uses the host's
tokens through CSS variables and scopes its own utilities.

## 10. Changes to the Phase 1 agent design

1. **`care up` creates no Care user.** The first user is the operator, created by `apply`.
2. **Caddy routes.**
   - `/_seed/*` goes to the agent socket. This now includes `/_seed/hello`, `/_seed/plug/*` and `/_seed/ca.*`.
   - While `setup.state ∈ {needs_disk, open, applying}`: `/` and `/login` get `302 → /_seed/hello` with
     `Cache-Control: no-store`. The agent re-renders the Caddyfile and reloads Caddy when `apply` succeeds.
   - `remoteEntry.js` and `runtime-env.js` are served `no-cache`; hashed plug assets are immutable.
3. **Caddy and `care serve` must start without the data disk** (`ro-root` before H2), with Caddy's storage on tmpfs
   until then. Care containers wait for the disk.
   - The root CA must end up on the disk, or the H8 trust step installs a CA that a reboot throws away.
   - So either make the CA after H2 (with a throwaway certificate before it), or move it to the disk at H2.
4. **`runtime-env.js`** is base, then template, then per-box (§8). The `fe` package merges and validates the layers
   and rewrites the file. `REACT_ENABLED_APPS` is present from the first boot.
5. **No extra mounts and no `ADDITIONAL_PLUGS`.** The script travels as the argument of `manage.py shell -c`, and its
   input on stdin. This replaces the "mount the script" line of plan 10 §5.
6. **No separate box web UI.** The box page is a plug route, `/admin/seed`, and its API `/_seed/box/*` checks Care
   superuser tokens. The release CI needs Node to build `web/` (Hello plus the plug) before `go build` embeds it.
7. **Agent internals.**
   - The setup state machine (§3.1) in `state.json`.
   - The claim cookie.
   - A Go copy of Django's password validators.
   - Migration progress: count `Applying …` lines in the `care-beat` journal, against a total counted once per image
     digest; fall back to an indeterminate bar.
   - The Care token check with a 60 s cache.
   - The clock check, with a certificate reissue.
8. **Container environment.** `JWT_REFRESH_TOKEN_LIFETIME=720` (Q-4; already in Phase 1's `care.env`). Nothing else
   changes.
9. **Care branding only (Q-6).** Care's logo, wordmark, mark and palette are the brand everywhere staff look: Hello,
   the plug, the "getting ready" page, the box page, and the root certificate's name (`Care · <host>`; done in
   Phase 1). The project is named CARE Seed, but the name has no artwork, tagline or theme of its own (the owner,
   2026-12-04; a seed-themed version of the prototype was tried the same day and dropped). A re-brand is decided later.

## 11. Risks and open questions

| # | Risk | Mitigation |
|---|---|---|
| R1 | Full screen in Act 2 is a CSS surface over Care's shell. | Ask upstream for a plug route flag (`staticData` from the manifest); a few lines in `pluginRoutes.tsx`. |
| R2 | If the plug fails to load, Act 2 is missing. | H10 checks `remoteEntry.js` first and falls back to the facility page. Setup is already complete without Act 2. |
| R3 | The offline catalog patches Care's internal `validate_valueset`. | Curated codes only, plus a nightly CI job with validation on. |
| R4 | Setup is open to the first LAN visitor until `apply` (D4), and the first contact is a TLS interstitial (plan 07 §6). | Claim cookie, 15 min idle lapse, `care setup reset`. No setup code: an accepted risk (Q-2). |
| R5 | First `migrate` time is not measured (Pi 5 estimate about 4 min; RK3566 slower). | H9 shows real progress; measure in Phase 2. |
| R6 | Care sends FE errors to OHC's Sentry when online. The DSN cannot be blanked at runtime: `""` falls back to the default (`care_fe:care.config.ts:115-120@origin/develop`). | The operator chooses on H7 (Q-3); **Don't send** writes an unresolvable DSN (§8). Ask upstream to let `""` turn it off. |
| R7 | Login rate limit: after 5 failures in 10 min, Care asks for a Google captcha that cannot load offline. | The limit stays on: the sign-in error and the docs say "wait 10 minutes". Q-4 settled only the session length; turning the limit off is not decided. |
| R8 | A device that cached Care's service worker for the same origin gets `/` from its cache (`care_fe:src/service-worker.ts:13@origin/develop`). | The QR codes and docs point to `/_seed/hello` directly. |
| R9 | Care needs a unique phone for every user. | Clear per-row errors on W2; email gets the `.invalid` placeholder. |
| R10 | The Hello and plug strings need translation into hi, ta, ml, mr and kn. | Ship `en` first; Care itself is already translated. |

Questions for the owner:

- **Q-1** ~~Accept the two-act split: box and account before Care, then team and done inside Care?~~ **Accepted
  2026-12-04.** Phase 2 also settles the flow problems the prototype found (its "Notes" panel): no must-change flag for
  first staff passwords, one phone per user, the 30-minute session (settled by Q-4), the staff QR code opening `/login` before
  trust, and the clock question asked before the language.
- **Q-2** ~~When `care up` runs in a terminal, should it print a one-time setup link with a code
  (`https://care.local/_seed/hello#code=…`) and require it?~~ **No (2026-12-04).** There is no setup code. The first
  person to finish the account in Hello becomes the admin. The owner accepts this as a known risk (R4), to keep setup
  simple.
- **Q-3** ~~Sentry: point `REACT_SENTRY_DSN` at a local sink, or keep upstream's default?~~ **Keep upstream's default,
  and ask (2026-12-04).** H7 asks in plain words whether to send error reports, with **Send reports** as the main
  button. **Don't send** turns Sentry off as §8 describes. Care's web app has no usage analytics today, so error
  reports are the only thing to ask about.
- **Q-4** ~~Raise `JWT_REFRESH_TOKEN_LIFETIME` from 30 min so staff stay signed in across a clinic day?~~ **Raised
  (2026-12-04)** to 720 min (12 h). Phase 1's `care.env` already sets it, and `care_env` in `config.yaml` overrides it.
  The second half of the question, turning off the login rate limit, was not answered: it stays on (R7).
- **Q-5** ~~Ship a "Blank" solution in v1, or only Clinic and Pharmacy?~~ **Later (2026-12-04).** v1 has Clinic and
  Pharmacy; Blank is decided later.
- **Q-6** ~~Show the project's mark on Care's sign-in page, or keep pure Care branding?~~ **Care branding
  (2026-12-04)**, with no seed artwork or theme anywhere (the owner, the same day). §10 item 9.

## 12. Assumptions

| # | Assumption | Status |
|---|---|---|
| A1 | The first `migrate` takes about 4 min on a Pi 5 (plan 09 §8v). | Unmeasured |
| A2 | A static plug path `/admin/seed/...` wins over the core splat `/admin/$` in TanStack's ranking. | `care_onboarding_fe` relies on the same thing with `/admin/onboarding`; verify in Phase 2. |
| A3 | `manage.py shell -c` accepts a script of about 40 kB as an argument (ARG_MAX is 2 MB). The script holds no secrets, so it may appear in `ps`. | Not run |
| A4 | Chrome refuses a service worker on an origin whose certificate error was bypassed (plan 07 F6). | Unverified; it is why trust comes in H8, before Care. |
| A5 | `ADDITIONAL_PLUGS` with a bind-mounted plug loads without a build (§2.3). | Code reading only; not needed. |
| A6 | The clinical effect of the template flags in §8, and the meaning of `inventory_usage`. | To verify on lumine |

## 13. As built (2026-12-04, branch `care-seed-welcome`)

Hello, the setup script, the templates and the `care_seed_fe` plug are built as §3–§8 describe, except where the
table below says otherwise. About 2.0k lines of Go (with tests) in `internal/setup`, `internal/server/{setup,files}.go`
and `internal/webui`; the setup script is 0.7k lines of Python; `web/` is 2.3k lines of TypeScript.

| Piece | Where |
|---|---|
| Setup state (`open`, `applying`, `ready`, `done`; `assistant`) | `internal/setup/state.go`, in `/var/lib/care/setup.json` |
| Answers (0600, without the password), Care's phone and pincode rules, Django's four password validators in Go (with Django's own 20,000-password list, copied from the Care image) | `internal/setup/answers.go`, `password.go` |
| Templates `clinic` and `pharmacy` (YAML) and packs (JSON: roles, value sets, forms, medicines) | `internal/setup/templates/` |
| The setup script and its runner (`podman exec -i care-api python manage.py shell -c`, JSON on stdin, JSON Lines after `@@seed ` on stdout) | `internal/setup/seed_setup.py`, `script.go` |
| Setup API (claim, answers, apply job and progress, hand-off, summary, team, finish) and `GET/PUT /_seed/box/settings` | `internal/server/setup.go` |
| Hello at `/_seed/hello/` and `/_seed/trust`; the plug at `/_seed/plug/assets/remoteEntry.js`; `/_seed/plug/solution.json`; `/_seed/ca.mobileconfig` | `internal/server/files.go`, `internal/webui` (embeds `web/`'s build) |
| Hello and the plug | `web/` (one Vite project, two builds: `npm run build`) |
| `care setup reset` (frees the claim; the agent answers it on its socket only, at a path Caddy never forwards) | `cmd/care/main.go` |
| End-to-end walk-through (Playwright); every night on upstream's newest, with a check of what the template made (plan 10 §12b) | `test/box/welcome.cjs`, `test/box/check_setup.py`, `.github/workflows/setup.yml` |

What differs from §3–§10:

| Topic | Designed | Built | Why |
|---|---|---|---|
| Setup state | in `state.json` | its own file, `/var/lib/care/setup.json` | Only the agent writes it. `care update` and the backup timer save `state.json` from the copy they loaded, which would undo a setup that happened meanwhile. |
| How the script makes objects | ORM with Care's resource specs, as the old services did | Care's REST API, called in-process as the new operator with rest_framework's `APIClient` (as upstream's own fixtures do, `care/fixtures/context.py`); the ORM only finds objects by natural key | Care's viewsets set slugs, the facility, `created_by`, and check permissions. The old services' find-or-make rules carry over. |
| Hello's and the plug's styling | Tailwind v4 with a copy of the careui tokens | the prototype's CSS (itself a copy of careui's tokens and components), plain CSS; the plug's copy is scoped to `.care-seed` at build time, and its keyframes are named `seed-*` | The reviewed look, as it is; no Tailwind in the plug. |
| Vite | not said | Vite 6.4 with `@originjs/vite-plugin-federation`, as every ohcnetwork `care_*_fe` remote | Federation remotes are untested on Vite 8. |
| Plug's shared modules | the host's seven | `react`, `react-dom`, `@tanstack/react-router` | The plug uses no others. |
| Template labels | `{en: …, hi: …}` | plain English strings | R10: English first. |
| H0 (clock) and H2 (disk), `needs_disk`, `POST /clock`, `/disks`, `/storage` | | built in phase 3 (plan 10 §12c): `web/src/hello/Board.tsx`, `internal/server/board.go` | See the next rows. |
| `needs_disk` | a setup state | not a state: `/state` has `board: {profile, name, storage, disk, needs_disk}`; Hello shows H2 when `needs_disk`, and `POST /apply` answers `409 needs_disk` until then | The disk is a fact of the board, not a step of the setup. |
| H2's end | "Formats, mounts, then starts the stack" | formats, moves `/var/lib/care` and `/etc/care` onto the disk, then **restarts the box**: the SD card is read-only from that start. Hello shows "Restarting the box…", polls `/state`, claims Hello again and carries on with H3 (about a minute in QEMU). | Only a restart makes the root read-only; nothing of Care runs before the disk, so nothing is lost. |
| H2's disks | "default the largest USB disk" | whole disks of 4 GB or more with nothing mounted (never the boot disk), largest first; IDs from `/dev/disk/by-id`; "Under 32 GB" badge; "Look again" | |
| H6 on a box made from an image | the Care account only | also the box account `care` for SSH (plan 10 §12c): the same password unless turned off, and an optional SSH public key, both under **More options**; answers `box.password`, `box.ssh_key`; set up when `POST /apply` starts | The owner wants developers to be able to sign in to a box for maintenance, without root's password over SSH. |
| H0 | "One button: Yes, use this device's time" | that, and "No, I'll set it myself" (date and time), as the prototype; shown when the box's clock is not set by NTP and is more than 5 min from the browser's. Afterwards Caddy makes new certificates (its intermediate and leaves carry the old time) and Hello reloads; a browser that does not trust the box yet warns again. | |
| H7 | saved with the answers, applied by `apply` | applied when it is saved (config and `runtime-env.js` at once) | H7 comes after H6 starts `apply`, which can finish first. |
| `POST /apply` again after an error | needs the password | the agent keeps it in memory, with the claim, until the setup succeeds | "Try again" needs no retyping. After an agent restart, Hello asks for it again. |
| Migration progress | per image digest | "Applying" lines in beat's journal against the number of migration files in the image; none shown when unknown | Cheap, and enough for H9. |
| `/admin/*` | not said | Django's admin moves to `/django-admin/` (`DJANGO_ADMIN_URL`); Caddy sends `/admin/*` to the web app | Phase 1 proxied `/admin/*` to Django, so a reload of any of Care's admin pages (and Hello's hand-off to `/admin/seed/welcome`) showed Django's sign-in. |
| Resume card | in the `FacilityHomeActions` slot | a "Finish setting up" item in the facility's **Configurations** menu (that is where the slot is on develop), and a card on **This box** | |
| Box page | `/admin/seed` replaces `/_seed/` | `/admin/seed` ("This box": status, team, error reports, trust) is added; `/_seed/` stays | `/_seed/` works before sign-in. |
| Trust before trust | QR to `https://<IP>/_seed/trust` | QR to `http://<IP>/_seed/trust`: Caddy serves the trust page, its assets, both downloads and `/_seed/setup/state` over plain HTTP | A phone opens it without a certificate warning, then trusts the box. |
| Medicines | `essential-30` with codes | 30 oral tablets; SNOMED codes only for the three that Care's fixtures have (paracetamol, ibuprofen, amoxicillin), the others name and strength; the pharmacy's prices are rough starting points, and W1 says to check them | No invented codes. |
| `roles/pharmacist-full` | "checked in phase 2" | "Pharmacist in charge": Care's Pharmacist role plus 21 permissions (facility, departments' users, patients, encounters, catalog and prices, stock requests and deliveries, accounts, charge items, returns), all present in `cdc603d` | The script refuses unknown permissions. |
| First staff passwords | | `word-word-NNNN` (two of 120 words and four digits) | Readable aloud and typed on a phone; staff change it in their profile. |
| Gender | Care's manager forces `non_binary` on superusers | optional everywhere; "Prefer not to say" is stored as none | Care's user API needs one on create, so the script clears it afterwards. |
| Usernames | | from the first name; then with the last name's initial, then a number | |

Verified assumptions: A2 (the static plug path `/admin/seed/welcome` wins over `/admin/$`), A3 (`manage.py shell -c`
takes the 29 kB script; Django 6.0 prints "115 objects imported automatically", hence the marker), and R1 (the
Setup Assistant draws in a portal on `document.body`, in its own `.care-seed` root, above Care's shell).

Tested end to end in the test box, for both templates, a laptop-sized and a phone-sized screen, and staff signing in
with their cards: plan 10 §12b. Still open from §11 and §12: R5 and A1 (first-migrate time on a Pi 5; in the test box on
an Apple-silicon Mac, Hello's H9 waited about 75 s after H8), A4, A6 (the clinical effect of the template flags, to check on lumine), R7 (the login
rate limit), R10 (translations), and the upstream asks of R1 (a plug route flag for full screen) and R6
(`REACT_SENTRY_DSN=""` to turn reports off).
