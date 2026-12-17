# Upgrade proof (3.2 layout change)

Proves that data made by HOPS 2.2.1, 3.0.1 and 3.1.0, upgraded by this tree (the store's own tables,
48-column tabs) in place, by import and by a restore, draws **pixel-identically** to what HOPS 3.1.0
draws for the same data, except for the listed, accepted differences (see "Accepted differences"
below). 3.1.0 is the baseline because it is what production runs.

## How each build is read

Each build is read in the form it serves, never one rebuilt as the other (`readServed` and its small
helpers in the spec):

- **3.1.0** serves its layout document: tabs drawn by `order`, a tab's `root.children` in 24-column
  cells, an item's `kind` (tile or folder) with its `type`, a folder's `display` and `content.children`.
- **The candidate** serves the store's wire form (`GET /api/config` with its `format` number; a whole
  dashboard from `GET /api/config/dashboard/{id}` as `{format, dashboard}`): tabs in their order, a
  tab's `items` in 48-column cells, an item's `kind` (link, note, script or folder), a folder's
  `folder.open` and `folder.items`, a note's `note.shape`, one `icon`. A tile's placement is only its
  corner: its box is its Size's square (the app's own `tabSpan`).

What the screenshots need is read from each in its own terms: the tabs and how many items each
draws, the tab-level boxes in 48-column cells (3.1.0's doubled), the kinds in the candidate's words
(3.1.0's read by the upgrade's own rule), and which items an accepted rule names (the candidate's
only). The candidate's export is its own `"hops"` file, version 1 (`?scope=dashboards`).

**Chromium only.** Firefox and WebKit are untested.

## Run

```sh
export PATH="$HOME/.local/hops-node/bin:$PATH"
tests/prerelease/upgrade/prepare-old.sh          # once: builds/downloads the old binaries
cd tests/prerelease && npm run test:upgrade      # builds the candidate, then runs upgrade.spec.ts
```

It takes a few minutes. `npm run test:upgrade` runs `build-new.sh` (`scripts/build.sh --offline` and
then the same embedded tree with `-tags dev`) and then
`playwright test -c upgrade/playwright.upgrade.config.ts`. The normal suite (`npm test`) skips
this folder except `track-spike.spec.ts`.

The candidate build uses no network: `--offline` skips `npm install`, so `frontend/node_modules` must
already match `frontend/package-lock.json` (the build stops and says what differs, or that it was never
installed: run `npm ci` in `frontend/` first), and Go builds with `GOPROXY=off` (a module missing from the
local cache stops the build). The 2.2.1 container runs with `--pull never`: the `node:24-alpine` image must
already be on this computer.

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
  - The candidate must show exactly one pinned upgrade backup, `pre-upgrade-to-<release>`
    ("Before the upgrade to …"), whatever the source.
  - A second start of the candidate must leave the stored document unchanged and take no
    second upgrade backup.
  - **Restoring a released backup** (3.1.0 only): 3.1.0 makes a backup of its data (a plain
    `.db`), the candidate upgrades the data and a dashboard is deleted, then that backup is
    restored through the Restore dialog with a new admin password. The new password signs in
    and the old one doesn't, the dashboards come back exactly as the upgrade made them, and
    the notice says the backup held no backgrounds list.
  - **By import:** X's export (full export for 3.x, the v2 export for 2.2.1) is imported into a
    fresh 3.1.0 and into a fresh candidate. 3.1.0's own fresh dashboards (its old Sample, never compared)
    are deleted first, so an imported Sample lands at the same address in both builds (the candidate's
    own Sample is at /sample-3-2). The candidate's import gives every dashboard and item an id of its
    own; the two builds' imported trees are paired by place, kind and name.
  - Also: the v2 fixture is imported directly. No 2.2.1 process is involved, so this test runs
    even where 2.2.1 cannot.
  - Also: `fixtures/below-one-item.json`, whose boxes are served smaller than one item (an old
    save; an import would enlarge them), to both builds alike, each in its own form and cells (to the
    candidate under the ids its import gave those boxes). They must draw identically: a box with nothing
    open inside and nothing to say keeps its stored size.
  - 3.1.0 must refuse a candidate export with a 400 in its own words, "Could not detect the file
    format. Supported: HOPS, Homer, Dashy, Heimdall.", and change nothing (3.1.0 is released and can't
    change, and the export carries no marker imitating an older format).
  - In place, the candidate's one upgrade report says, in one line, that HOPS added the 3.2 Sample and
    Admin tools; a second start keeps that one report and line.
  - 3.1.0 icon files with no library entry (used by a tile or not) are added to the candidate's Uploads at the
    upgrade, named after the tile that uses them or else their file's name, listed under "where used", with no
    line in the upgrade's report; a second start adds nothing.
  - A 3.1.0 limit above today's ceiling (a largest import file of 1 GB, as a 2.2.1 save left it in 3.1.0's own
    settings table) is lowered to 200 MB by the upgrade, which lists it in its report.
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
    that differ) to `<run>/diffs/`. Nothing is masked but what an accepted rule below names (B3, B5,
    B6, B8, B12), and each mask is exactly the named items, in both captures alike.
  - **Accepted differences** (`ACCEPTED_RULES` in the spec, each with its reason and decision):
    a shot that differs passes only if it is fully explained by one of these rules.
    - The spec walks the candidate's stored config (its wire form, as served) and lists every item a rule changes, using the
      app's own rule (`frontend/src/lib/utils/colorContrast.ts`) against 3.1.0's, which is frozen
      in `rule-3.1.ts`.
    - It then captures the candidate again with a stylesheet that puts 3.1.0's look back on
      exactly those items (selected by node or tab id): the text colour and fill (B1, B2), the
      note text size (B10), the folder bar's spacer and left tab padding (B11), the note corner
      (B13), a small note's More… (B14) and a folder's text colour 3.1 never showed (B15). That capture, with the masks below, must be
      pixel-identical to 3.1.0. So a difference can only be one a rule names on a listed item;
      anything else fails the test as "NOT EXPLAINED".
    - A differing shot must also be on a tab where an item is listed. The summary lists every
      differing shot and every accepted item.
    - Current rules (`ACCEPTED_RULES` in the spec has each one's full wording, ruling and proof).
      Each accepts one named change and nothing more:
      - **B1** (3.2 checkpoint A, batch B, 2026-11-05): Auto text on a folder with no colour of its
        own is the theme text, not inherited from a coloured folder around it. Proved by forcing 3.1's
        inherited colour back on exactly those folders.
      - **B2** (batch B, 2026-11-05): Auto picks white or black text by APCA, and the drawn colour
        moves only as far as that text needs to reach 4.5:1. Proved by forcing 3.1's text colour and
        fill back on exactly the listed tiles, tabs and folders (a folder's tab and minimised tab
        too: since f09878c3 a tab sets its own text colour).
      - **B3** (ruling E, fix round 1): a tab-level folder holding a folder, below the 3.2 minimum,
        is made bigger once at upgrade, and what it then covers is pushed down. Proved by serving the
        candidate 3.1's placements of exactly those items; in that pass only, what is below a grown
        folder is masked and must still show the same content in both builds.
      - **B4** (owner, 2026-11-15, Task 38): a folder is drawn at its saved size, where 3.1 drew it
        taller on a narrower screen, and what is below it moves up by as much. Judged by `b4.ts`
        (below) on the captures after every restore and mask above, so the title-bar strip it
        compares has B11's, B12's and B13's changes put back too.
      - **B5** (2026-11-07): a paging folder's page bar is the « ‹ … › » navigator. Only those page
        bars are masked, with a 2-level anti-aliasing allowance on such a tab.
      - **B6** (R5, batch D2): a box stored below one item shows no red "Too small" note. Only those
        boxes are masked; the tiles under them may differ by anti-aliasing only.
      - **B7** (Task 38, 2026-11-15): the page always keeps its scrollbar's room. 3.1 is drawn with
        that one declaration added.
      - **B8** (Task 107): a closed folder's preview draws its items as mini tiles. Only the previews
        are masked.
      - **B9** (Task 107): preset pictures are WebP, not JPEG. On a tab showing one, a pixel may
        differ by 4 levels, and at most 1% of them by up to 16.
      - **B10** (Task 107): a note's text is 0.875rem, where 3.1 drew 0.9rem. Proved by forcing 0.9rem
        back on exactly the listed notes.
      - **B11** (Task 134 part C, 162215bb; R9; owner 2026-11-26 "all 5"): an open folder's name and
        icon start 13 px further right, clear of the tick box, in view mode too (a long name is cut
        sooner), and a tab at the folder's left starts its name clear of it. Proved by hiding that
        spacer on exactly the listed tab-level open folders and putting 3.1's 0.6rem left padding
        back on exactly the listed left tabs. Each listed bar must be seen drawing its spacer at
        some width. A bar too narrow for it (the app's own rule hides it there, read from the
        page's stylesheet against the bar's measured width) gave way by design: it has nothing to
        restore, is named in the output as not checked, and is not counted as checked. A spacer
        hidden where no such rule hides it fails.
      - **B12** (Task 145, b4eb0bd0; owner 2026-11-26 "all 5"): a folder's tab, and a minimised
        folder's small tab, is as wide as its name, so it can be a few px wider or narrower. The
        tab's width and slanted sides come from the shape's geometry, not CSS, so they can't be put
        back: only each such tab (its label box and its outline, the union of both builds' plus 1 px)
        is masked, both builds must draw the same tabs with the same names, and every other pixel is
        compared.
      - **B13** (Task 134 part A, c789a7bc; owner 2026-11-22 and 2026-11-26 "all 5"): a Rounded note
        has the same 8 px corner as a Rounded folder, where 3.1 drew 0.75rem. Proved by forcing
        0.75rem back on exactly the listed notes.
      - **B14** (Task 108 fix round 1, 0a001232; owner 2026-11-26 "Accept (Recommended)": the
        no-silent-failures rule applied to notes, hidden text is said, never dropped quietly): a
        square note whose body a small tile drops now says so with "More…", where 3.1 left the text
        out without a word. Each listed note (square, no icon, with body text) must first be seen
        showing More… in the candidate; then the restored pass hides More… on exactly those notes,
        and they must draw as 3.1.
      - **B15** (owner 2026-12-09, 3ee347c7: "it keeps it so the colour is shown - yes there should be a
        note to check"): a folder with no colour of its own, not an outline, keeps the Light or Dark text
        colour 3.1 saved but never showed, and draws it, where 3.1 drew Auto (the text around it). The
        listed folders are exactly those the upgrade's report (an import's result) names as having "a
        text colour saved that … never showed", matched to the served folders both ways (each named one
        found, each such served folder named), and each must be seen drawing its chosen colour. Proved
        like B1: the restored pass puts 3.1's inherited text back on exactly those folders' own text (the
        folder, its minimised tile, its in-place box, its tab and its minimised tab), and they must then
        draw as 3.1.
      - Kinds under B12's mask: B11's left-tab padding and B2's tab text colour both lie inside a
        folder tab, which B12 masks, so their restores can't change a compared pixel. They stay (they
        put 3.1's look back where it was), and B12's own proof covers that area: with B12 off, the
        proof fails on those tabs. B11 is proved through the open folders' bars (with it off, the
        proof fails there).
    - Not a picture: a v2 group with a hex text colour is refused by 3.1.0 and the candidate alike,
      each with a 400 and nothing changed. 3.1.0 says, in its own words ("Import refused — dashboard
      "V2 home" did not convert cleanly: …"), which group and colour. The candidate refuses it as the
      file's fault, naming the folder, its tab and dashboard and saying why without the colour's code:
      "Couldn't import the file, nothing was changed: the folder "Third B light" on the "Widths" tab of
      the dashboard "V2 home": its text colour isn't one HOPS 2 offered (Auto, Light or Dark), so HOPS
      can't tell how to show it. To import it: in the HOPS the file came from, choose Auto, Light or
      Dark as that folder's text colour, export the dashboards again, and import that file. Settings ›
      Logs has the technical reason, until HOPS next restarts." Settings › Logs then holds that refusal
      once, naming the same group and its colour
      (`"v2-g-third-b": textColor is "#fde68a"`), as 3.1.0's refusal does.
    - B4 is judged by `b4.ts`: pure code, fed the drawn rectangles, the two captures' pixels and the
      folders as the page was **served** them (`applyServed`, the same function the route that
      serves the page uses, each build in its own form). Its unit test is `frontend/src/lib/layout/upgradeB4.test.ts`
      (`npx vitest run src/lib/layout/upgradeB4.test.ts` in `frontend/`), which runs without any
      old binary.
- **Identity:** before a process starts, nothing may already answer on the port. Once it is up,
  it must still be alive and must own the listening socket.
  - Old builds must report their exact version.
  - The candidate must serve the store's own wire form (`GET /api/config` carries its format number and no
    layout version) and export its own `"hops"` file.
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
