# Pre-release test suite

Heavier than the per-commit CI tests — this suite spins up a fresh HOPS
process (clean tempdir, isolated DB) and drives it through Chromium via
Playwright to catch the class of bug that "all unit tests pass but the
deployed app is broken in a different feature than the one you
changed."

Run it before tagging a release.

## What's covered

| Area | File | Catches |
|------|------|---------|
| Dashboard hierarchy + colours | `e2e/dashboards.spec.ts` | A folder's colour silently lost on save → reload |
| Tile CRUD round-trip | `e2e/tiles.spec.ts` | Edit modal losing fields between save and reload |
| Config save pipeline | `e2e/import-export.spec.ts` | GET → PUT round-trip dropping fields; export bundle shape regression |
| Settings | `e2e/settings.spec.ts` | Settings page renders + setting PUTs persist |
| Discovery | `e2e/discovery.spec.ts` | Scan create / detector list / draft page rendering |
| API contracts | `api/contracts.spec.ts` | Response field disappeared from a key endpoint |
| Auth boundaries | `api/boundaries.spec.ts` | Unauth getting in; CSRF middleware bypassed; rate limit not firing |
| Upgrade safety | `backend/internal/store/oldtables_test.go`, `upgrade_test.go` (Go) | An upgrade from an older release losing data, or leaving it half converted |

2 folders here hold tests that are run on their own:

- `upgrade/`: [the upgrade proof](upgrade/README.md), that dashboards made by older releases come through an upgrade right.
- `stress/`: [the stress test](stress/README.md), run by hand on very big dashboards.

## Run

[The Playwright suite](../../CONTRIBUTING.md#the-playwright-suite) in
CONTRIBUTING.md has the commands: what to install first, the main tests in one
go, only this suite, or one file of it.

Useful flags of `npx playwright test`:

- `--ui` — opens Playwright's UI Mode, to run and look into tests one by one
- `--headed` — runs in a visible browser window
- `--grep "regression class"` — narrow by test name

After a failed run, traces and screenshots are in `test-results/`.
View with `npx playwright show-trace test-results/.../trace.zip`.

## How the harness works

`playwright.config.ts` declares a `webServer` block that runs
`start-test-server.sh` before tests start. That script:

1. Builds what is missing or older than its source: the HOPS program (a
   `dev` build, `backend/hops-testdev`, when a `.go` file is newer), the web
   pages (`frontend/build`) and the HOPS helper. After a change to Go code or
   the web pages there is nothing to build yourself.
2. Creates a fresh tempdir for the data directory.
3. Pre-seeds the port (18080), the HOPS time zone and a raised sign-in
   limit with `seed-settings.py`, the one settings-first seed (port is
   normally a GUI setting, not a CLI flag). A spec that starts its own HOPS
   seeds its settings the same way, through `helpers.ts` `seedSettings`.
4. Starts hops listening on 127.0.0.1:18080.
5. On exit, cleans up the tempdir.

The `setup` project (`setup.ts`) authenticates as the default admin,
walks the forced-password-change modal, and saves the storage state
to `auth.json`. All other specs `dependsOn: ['setup']` so they reuse
the authenticated session — except `api/boundaries.spec.ts`, which
overrides `storageState` to test unauthenticated paths.

The whole suite runs serially (`fullyParallel: false`) — parallel
tests fighting over the same SQLite DB produce flakes that aren't
real bugs. That takes longer, which is fine for a pre-release gate.

## Adding a new test

1. Pick a file under `e2e/` or `api/` (or add a new one).
2. Start with `import { test, expect } from '@playwright/test'`. The
   setup project guarantees you're logged in.
3. Use unique names (`uniqueName('Foo')` from `../helpers`) for any
   created fixtures so re-runs don't collide.
4. For API mutations, use the `apiRequest` helper or pull a CSRF token
   via `getCsrfToken(context)`.

Bias toward tests that exercise *cross-feature* paths — those are
what unit tests can't catch.

## Excluded by design

- Visual-regression / screenshot diffs. Maintaining baselines is real
  work and the cost/benefit isn't worth it for a single-dev project.
  Reconsider if false-negatives ever bite.
- Cross-browser (Firefox / WebKit). Chromium covers ~95% of the bug
  surface for an admin tool, and adding browsers triples runtime.
- Accessibility audits (axe-core). Worth doing once on a major release;
  noisy as a per-release gate.

## Running against the real release build

`HOPS_TEST_BUILD=release` (the command is in [The Playwright suite](../../CONTRIBUTING.md#the-playwright-suite)) builds the shipped artifact (`scripts/build.sh`: UI embedded, no `-tags dev`, no `--frontend`), when `backend/hops` is missing or older than the Go code or the web pages' source, and runs the whole suite against it, including the specs that spawn their own HOPS. Harness-only switch, not an app setting. Specs that need the dev build skip visibly with a reason (see `hops-bin.ts`).
