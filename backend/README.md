# HOPS Backend

The backend for HOPS (Home Operations Portal System): one Go program that serves the REST API and the web
UI, which is built into it. Its version is the one in the `VERSION` file at the top of the repository
(`internal/version` carries the same number, and `scripts/check-versions.sh` checks they agree).

## Tech stack

- **Language**: Go (the version in `go.mod`)
- **HTTP**: the standard library's `net/http`, no framework
- **Database**: SQLite through `modernc.org/sqlite` (pure Go, no CGO), in WAL mode where the disk allows it, with foreign keys on
- **Sign-in**: one admin password; [the security model](../SECURITY.md#the-security-model-in-brief) says how the
  password, the session and every change are protected
- **Logging**: `log/slog`; how much HOPS writes is a setting (Settings › Global settings, "How much HOPS writes to
  its log"), and the latest lines are on Settings › Logs
- **Build**: `CGO_ENABLED=0`, so one static program for each platform, with no C toolchain

## Where things are

| Folder | What it holds |
|--------|---------------|
| `cmd/hops` | The program: its start, the data folder, the upgrade of older data at start, `hops reset-password` |
| `cmd/twinsgen` | A developer tool: writes the browser's copies of lists the server keeps (`frontend/src/lib/generated`) |
| `internal/api` | The routes (`router.go`), sign-in and CSRF checks, the browser's content security policy (`csp.go`), and every handler |
| `internal/store` | The database: its tables, saving and reading, backups, notices, import, export and the upgrade |
| `internal/settings` | Every setting: its kind, default, limits, words and check |
| `internal/auth` | The rules of the admin password, its reset, and the session tokens |
| `internal/assets` | The embedded Dashboard Icons and background presets |
| `internal/iconsets` | The other built-in icon sets |
| `internal/configdoc` | The dashboard document older versions saved, and its conversion from HOPS 2 |
| `internal/converters` | The imports from Homer, Dashy and Heimdall |
| `internal/discovery` | Network discovery |
| `internal/status` | The status checks of tiles |
| `internal/helpers` | The HOPS helper's side in HOPS (pairing, script runs) |
| `internal/netguard` | The guard on every connection HOPS makes to an address it is given (SSRF) |
| `internal/restoreswap` | Puts a restored database in place at start |
| `internal/safemode` | The "can't start safely" and "HOPS is updating" pages |
| `internal/selfinstall` | `hops install`: HOPS installing and upgrading itself |
| `internal/web` | The embedded web UI |

The rest are smaller packages.

## Getting started

[CONTRIBUTING.md](../CONTRIBUTING.md#development-setup) says what to install, how to run HOPS while you work,
and what the developer-only flags do. The flags every HOPS has are shown by `hops --help`; [Binary
download](../DEPLOY-DETAILS.md#binary-download) says how to use the 2 that people need.

Everything else, the port included, is a setting, kept in the database: see [Global
settings](../USER_GUIDE.md#global-settings) in the User Guide. HOPS reads no environment variables for its settings.

### Building

See [Building a release binary](../CONTRIBUTING.md#building-a-release-binary).

## The database

The tables are written once, in Go, in `internal/store` (`tables.go`, with `discovery_tables.go` and
`settings_schema.go`). In short:

- each fact is in one place, in normalised tables with typed columns and checks, and no JSON in any column;
- dashboards, tabs, folders and tiles are rows of their own; each picture file is kept once, named by its
  fingerprint, and the icons and backgrounds point at it;
- the settings are one row, one column for each setting (empty means its default), and the three lists
  (trusted proxies, Other names for HOPS, syslog certificates) are rows of their own tables;
- the admin, the sessions, the backups, the notices, the upgrade's list, Discovery's scans and the paired
  computers have tables of their own.

A fresh install makes every table at its first start. Data from an older release is upgraded automatically at
the first start, after a protected backup of it.

## API

Every answer is JSON, except files and pictures. A refusal or a failure is `{"error": "<what happened and what to
do>", "status": <code>}`. A few give a short code in `error` instead, with the words in `detail` (a dashboard that was
changed elsewhere, or a page that is out of date) or in `message` (script runs and the HOPS helper).

The lists below hold the main routes; `internal/api/router.go` registers every one.

A route that needs sign-in takes the `hops_session` cookie. A change (POST, PUT, PATCH or DELETE) also needs the
`X-CSRF-Token` header with the value of the `hops_csrf` cookie. Sign-in sets both cookies.

### Open to everyone

| Method | Path | What it does |
|--------|------|--------------|
| `GET` | `/api/health` | Health, version, uptime and the database's state |
| `GET` | `/api/version` | The version |
| `GET` | `/api/version/latest` | What the last **Check now** found on GitHub; reading it asks GitHub nothing |
| `GET` | `/api/config` | The dashboards (an admin-only dashboard only to the signed-in admin): `{format, dashboards, configRevision, signedOutButtons, dateStyle, timeZone, notices?}` |
| `GET` | `/api/config/dashboard/{id}` | One dashboard in full, by its id: `{format, dashboard, revision, configRevision}` (404 when there is none) |
| `GET` | `/api/status/{id}`, `/api/status?id=a&id=b` | The last status check of one tile, or of several |
| `GET`, `POST` | `/api/runs`, `/api/runs/…` | Script runs: start one with `{"dashboardId": "…", "tileId": "…"}`, list them, follow or stop one. A tile set to **Only people signed in to HOPS** needs the sign-in |
| `POST` | `/api/auth/login` | Sign in with `{"password": "…"}` |
| `GET` | `/api/auth/check` | `{authenticated, mustChangePassword}` |
| `GET` | `/api/icons/dashboard/{file}`, `/api/icons/iconify/{set}` | The built-in icons |
| `GET` | `/presets/{file}` | A built-in background |
| `GET` | `/pictures/{fingerprint}.{ext}` | One of your icons or backgrounds |

### Signed in

| Method | Path | What it does |
|--------|------|--------------|
| `POST` | `/api/auth/logout` | Sign out |
| `POST` | `/api/auth/change-password` | Change the admin password |
| `POST` | `/api/dashboards` | Make a dashboard |
| `PUT` | `/api/dashboards/order` | Put the dashboards in a new order |
| `PUT` | `/api/dashboards/{id}` | Save one dashboard `{format: 1, dashboard, revision}`: `format`, `dashboard` and `revision` as `GET /api/config/dashboard/{id}` gives them, with your changes made to `dashboard`; its own setting overrides are in `dashboard.settings`. 409 when it was changed elsewhere, or when `format` isn't this HOPS's |
| `DELETE` | `/api/dashboards/{id}?revision=n` | Delete one dashboard |
| `GET` | `/api/dashboards/{id}/settings` | One dashboard's own setting overrides |
| `POST` | `/api/dashboards/delete` | Delete several dashboards, all or none |
| `POST` | `/api/dashboards/{id}/duplicate` | Copy a dashboard |
| `POST` | `/api/dashboards/transfer` | Move or copy tiles and folders to another dashboard |
| `GET` | `/api/config/export?scope=dashboards`, `?dashboardId={id}` | Export every dashboard, or one, with your pictures they use |
| `POST` | `/api/config/import` | Import a file: a HOPS export (from this release or an older one), or a Homer, Dashy or Heimdall file |
| `POST` | `/api/config/reset` | Factory reset |
| `GET`, `POST` | `/api/backups` | List the backups, or make one |
| `GET`, `POST`, `PATCH`, `DELETE` | `/api/backups/{name}` | Download a backup, restore it, pin or unpin it, or delete it |
| `GET` | `/api/settings` | Every setting |
| `PUT`, `DELETE` | `/api/settings/{key}` | Save one setting, or put it back to its default |
| `POST` | `/api/restart` | Restart HOPS |
| `GET` | `/api/logs` | HOPS's latest log lines |
| `GET` | `/api/icons` | List your icons |
| `POST` | `/api/icons/upload` | Upload an icon |
| `GET`, `POST` | `/api/backgrounds` | List your backgrounds, or upload one |
| `PUT`, `DELETE` | `/api/icons/{id}`, `/api/backgrounds/{id}` | Change or delete one |
| `GET`, `POST` | `/api/icon-categories`, `/api/backgrounds/categories` | List the categories, or add one |
| `PUT`, `DELETE` | `/api/icon-categories/{id}`, `/api/backgrounds/categories/{id}` | Change or delete one |
| | `/api/discovery/…` | Network discovery: scans, their results, detectors and categories |
| `POST` | `/api/version/latest` | **Check now**: ask GitHub for the newest version |
| | `/api/helpers`, `/api/helpers/…` | The HOPS helpers page: pairing codes and the paired computers |

### For the HOPS helper

These need no sign-in cookie.

| Path | What it takes |
|------|---------------|
| `/api/helpers/pair` | A pairing code |
| `/api/helpers/link`, `/api/helpers/report`, `/api/helpers/unpair` | The helper's own key |
| `/api/helpers/install.sh`, `/api/helpers/install.ps1` and the helper downloads | A pairing code or an update key, in the address |
| `/api/helpers/uninstall.ps1` | Nothing |

`TestRouteAudit` fails on a route that isn't classified, or that doesn't keep its sign-in and CSRF rules.

### Example

```bash
# Sign in: keeps the hops_session and hops_csrf cookies
curl -c cookies.txt -X POST http://localhost:8080/api/auth/login \
  -H "Content-Type: application/json" -d '{"password":"your-password"}'

# A read needs only the cookies
curl -b cookies.txt -o hops-export.json "http://localhost:8080/api/config/export?scope=dashboards"

# A change needs the CSRF header too
CSRF=$(grep hops_csrf cookies.txt | awk '{print $7}')
curl -b cookies.txt -X POST http://localhost:8080/api/dashboards \
  -H "Content-Type: application/json" -H "X-CSRF-Token: $CSRF" \
  -d '{"name":"Media","path":"/media"}'
```

## Backups

The User Guide says [when HOPS makes one](../USER_GUIDE.md#when-hops-makes-one) and [how many are
kept](../USER_GUIDE.md#how-many-are-kept). In the code, the store makes them (`internal/store`, `BackupService`). Each is a copy
of the database, made table by table (`scrub.go` has the rule for each, and so what a backup leaves out), checked, then
compressed into `data/backups/` (`.db.gz`, named by its UTC time and what made it) and recorded in the database.

## Testing

[Running Tests](../CONTRIBUTING.md#running-tests) has the commands. `internal/store` tests the upgrade from every
released HOPS with the old tables in `internal/store/testdata/oldtables`.

## Contributing

The [guidelines for a change](../CONTRIBUTING.md#guidelines-for-a-change) apply. For the backend, also:

1. Follow the [code style](../CONTRIBUTING.md#code-style), wrap errors with `%w`, and write table-driven tests.
2. A new route that changes anything goes through `protected()`, which checks sign-in and CSRF.
3. Log with `slog`, with a `component` attribute.
4. Every message a person sees says, in plain words, what happened and what to do.
5. Update CHANGELOG.md, and this file when a route or the shape of the database changes.
