# Upgrade proof (3.2 layout change)

Proves that data made by HOPS 2.2.1, 3.0.1 and 3.1.0, upgraded by this tree (layoutVersion 3,
48 columns) in place and by import, draws **pixel-identically** to what HOPS 3.1.0 draws for the
same data. 3.1.0 is the baseline because it is what production runs.

**Chromium only.** Firefox and WebKit are untested.

## Run

```sh
export PATH="$HOME/.local/hops-node/bin:$PATH"
tests/prerelease/upgrade/prepare-old.sh          # once: builds/downloads the old binaries
cd tests/prerelease && npm run test:upgrade      # builds the candidate, then runs upgrade.spec.ts
```

It takes a few minutes. `npm run test:upgrade` runs `build-new.sh` (`scripts/build.sh` and then
the same embedded tree with `-tags dev`) and then
`playwright test -c upgrade/playwright.upgrade.config.ts`. The normal suite (`npm test`) skips
this folder except `track-spike.spec.ts`.

## What it does

- `prepare-old.sh` builds v3.0.1 and v3.1.0 from their tags in worktrees under
  `/home/user/dev/hops-upgrade-wt/<tag>` with `-tags dev`, so they accept
  `--no-lan-multicast`. The binaries go in `/home/user/dev/hops-upgrade-wt/bin`. It also
  downloads the v2.2.1 `hops-linux-amd64` release asset into
  `/home/user/dev/hops-upgrade-cache/v2.2.1`, checks it against the release's
  `SHA256SUMS.txt` and prints each binary's build info. These builds have no `--version` flag,
  so the spec checks `/api/version` of every process it starts. If any step fails, the script
  stops.
- For each source X (2.2.1, 3.0.1, 3.1.0), the spec seeds a data folder: a fresh install of X
  (the Sample for 3.x) plus a synthetic fixture (`fixtures/v3-layouts.json` for 3.x,
  `fixtures/v2-layouts.json` for 2.2.1). It then copies that folder twice:
  - **In place:** 3.1.0 starts on copy A (the baseline) and the candidate on copy B.
  - The candidate must show exactly one protected `pre-3.2-upgrade` backup (3.x) or
    `pre-v3-migration` backup (2.2.1).
  - A second start of the candidate must leave the stored document unchanged and take no
    second upgrade backup.
  - **By import:** X's export (full export for 3.x, the v2 export for 2.2.1) is imported into a
    fresh 3.1.0 and into a fresh candidate.
  - Also: the v2 fixture is imported directly. No 2.2.1 process is involved, so this test runs
    even where 2.2.1 cannot.
  - 3.1.0 must refuse a candidate export with a 400 that says `newer HOPS`.
- **Screenshots:** every tab of every dashboard, taken as a logged-out viewer at widths 1920,
  1280 and 1024 (height 1080). The settings are `reducedMotion: 'reduce'`, the dark colour
  scheme and device scale 1. Before each capture the spec waits until the network is idle,
  `document.fonts` is ready, images are decoded and every finite animation or transition has
  finished.
  - The `.tab-canvas` box is captured from the full page at scroll 0, so the sticky top bar
    never covers it. An empty tab has a zero-size canvas, so its box is compared instead.
  - Shots must be byte-identical, or identical in decoded RGBA. When they are not, the spec
    writes `baseline-3.1.0`, `candidate` and `diff` PNGs (red marks the pixels that differ) to
    `<run>/diffs/` and the test fails. Nothing is masked.

## Safety

- Every process binds `127.0.0.1` on port 18380 and uses its own fresh data folder under
  `/home/user/dev/hops-upgrade-runs/run-<time>/`. That folder is never in /tmp, and each
  run removes the previous one. The dev instance and production are never touched.
- 3.x processes (old and candidate) run with `--no-lan-multicast`.
- 2.2.1 has no multicast switch, so it runs only inside a Docker container started with
  `--network none`, `--rm` and `--user <you>`, using the `node:24-alpine` image.
  - The verified binary is bind-mounted read-only, and the fresh data folder read-write.
  - Before 2.2.1 starts, the spec asserts that the container has only `lo` and no routes.
  - 2.2.1 binds 127.0.0.1 inside the container. `seed-221.mjs` runs inside the container too
    and talks to it over that loopback: it signs in, imports the v2 fixture and writes the v2
    export.
  - 2.2.1 is then stopped cleanly and the container is removed.
  - If Docker is not usable, the 2.2.1 tests fail. 2.2.1 is never run with network access.
- Fixtures are synthetic. They use only `.example.lan` and `.invalid` hosts and carry no status
  checks; the spec asserts both before every import.
- The downloaded binary, the worktrees and the run folders are not committed.
