# Upgrade proof (3.2 layout change)

Proves that data made by HOPS 2.2.1, 3.0.1 and 3.1.0, upgraded by this tree (layoutVersion 3,
48 columns) in place and by import, draws **pixel-identically** to what HOPS 3.1.0 draws for the
same data, except for the listed, accepted differences (see "Accepted differences" below). 3.1.0 is the baseline because it is what production runs.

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

The candidate it tests is therefore a `-tags dev` build, not the release binary: the tag is
needed only for `--no-lan-multicast`. The upgrade code itself (`configdoc`'s layout upgrade, the
start-up conversion and the import upgrade) has no `dev` tag, so it is the same code the release
binary runs.

## What it does

- `prepare-old.sh` builds v3.0.1 and v3.1.0 from their tags in worktrees under
  `~/dev/hops-upgrade-wt/<tag>` with `-tags dev`, so they accept
  `--no-lan-multicast`. The binaries go in `~/dev/hops-upgrade-wt/bin`. It also
  downloads the v2.2.1 `hops-linux-amd64` release asset into
  `~/dev/hops-upgrade-cache/v2.2.1`, checks it against the release's
  `SHA256SUMS.txt` and prints each binary's build info. These builds have no `--version` flag,
  so the spec checks `/api/version` of every process it starts. If any step fails, the script
  stops.
- For each source X (2.2.1, 3.0.1, 3.1.0), the spec seeds a data folder: a fresh install of X
  (the Sample for 3.x) plus a synthetic fixture (`fixtures/v3-layouts.json` for 3.x,
  `fixtures/v2-layouts.json` for 2.2.1). Those two files are made by `fixtures/generate.py`:
  change the fixtures there, then run `python3 tests/prerelease/upgrade/fixtures/generate.py
  tests/prerelease/upgrade/fixtures` from the repository root (it prints `ok`) and commit all three
  files. Run unchanged, it writes both files exactly as they are committed (`fixtures/below-one-item.json`
  is written by hand). The spec then copies the seeded data folder twice:
  - **In place:** 3.1.0 starts on copy A (the baseline) and the candidate on copy B.
  - The candidate must show exactly one protected `pre-3.2-upgrade` backup (3.x) or
    `pre-v3-migration` backup (2.2.1).
  - A second start of the candidate must leave the stored document unchanged and take no
    second upgrade backup.
  - **By import:** X's export (full export for 3.x, the v2 export for 2.2.1) is imported into a
    fresh 3.1.0 and into a fresh candidate.
  - Also: the v2 fixture is imported directly. No 2.2.1 process is involved, so this test runs
    even where 2.2.1 cannot.
  - Also: `fixtures/below-one-item.json`, whose boxes are served smaller than one item (an old
    save; an import would enlarge them), to both builds alike. They must draw identically: a box
    with nothing open inside and nothing to say keeps its stored size.
  - 3.1.0 must refuse a candidate export with a 400 that says `newer HOPS`.
- **Screenshots:** every tab of every dashboard, taken as a logged-out viewer at widths 1920,
  1280 and 1024 (height 1080).
  - Settings: `reducedMotion: 'reduce'`, the dark colour scheme and device scale 1. Captures use
    Playwright's `animations: 'disabled'`.
  - Before each capture the spec waits until the network is idle, `document.fonts` is ready,
    images are decoded and every finite animation or transition has finished.
  - Each tab must draw exactly as many top-level items as its config lists. A zero-size canvas
    is allowed only for a tab whose config is empty; its box is compared instead of pixels and
    it is counted in the summary.
  - The `.tab-canvas` box is captured from the full page at scroll 0, so the sticky top bar
    never covers it.
  - The spec captures repeatedly until two captures in a row are identical, at most 10 times.
    A tab that never settles fails the test, and any tab that needed more than two captures is
    logged in the summary. This only waits for the page to settle.
  - Shots compared with 3.1.0 must be byte-identical, or identical in decoded RGBA. When they
    are not, the spec writes `baseline-3.1.0`, `candidate` and `diff` PNGs (red marks the pixels
    that differ) to `<run>/diffs/`. Nothing is masked.
  - **Accepted differences** (`ACCEPTED_RULES` in the spec, each with its reason and decision):
    a shot that differs passes only if it is fully explained by one of these rules.
    - The spec walks the candidate's stored config and lists every item a rule changes, using the
      app's own rule (`frontend/src/lib/utils/colorContrast.ts`) against 3.1.0's, which is frozen
      in `rule-3.1.ts`.
    - It then captures the candidate again with a stylesheet that forces 3.1.0's text colour and
      fill on exactly those items (selected by node or tab id). That capture must be
      pixel-identical to 3.1.0. So a difference can only be the text colour or fill of a listed
      item; anything else fails the test as "NOT EXPLAINED".
    - A differing shot must also be on a tab where an item is listed. The summary lists every
      differing shot and every accepted item.
    - Current rules: B1 (Auto text on a folder with no colour is the theme text, not inherited)
      and B2 (Auto picks white or black by APCA; the drawn colour moves so that text reaches
      4.5:1). Both are from 3.2 checkpoint A, batch B (2026-11-05).
    - B4 (a folder is drawn at its saved size, where 3.1 drew it taller on a narrower screen) is
      judged by `b4.ts`: pure code, fed the drawn rectangles, the two captures' pixels and the
      folders as the page was **served** them (`applyServed`, the same function the route that
      serves the page uses). Its unit test is `frontend/src/lib/layout/upgradeB4.test.ts`
      (`npx vitest run src/lib/layout/upgradeB4.test.ts` in `frontend/`), which runs without any
      old binary. `ACCEPTED_RULES` in the spec has every rule's full wording (B1–B6).
- **Identity:** before a process starts, nothing may already answer on the port. Once it is up,
  it must still be alive and must own the listening socket.
  - Old builds must report their exact version.
  - The candidate must serve layout version 3.
  - The candidate binary must be built from `HEAD`, with no source newer than it. The summary
    records the commit and whether the working tree had uncommitted changes.

## Safety

- A route guard aborts any browser request that does not go to 127.0.0.1, and fails the test
  if there was one.
- Every process binds `127.0.0.1` on port 18380 and uses its own fresh data folder under
  `~/dev/hops-upgrade-runs/run-<time>/`. That folder is never in /tmp, and each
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
