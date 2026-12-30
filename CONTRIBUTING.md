# Contributing to HOPS

Thanks for your interest in HOPS! Thoughts, suggestions and bug reports are welcome. This document says how to send them, and how to build HOPS and run its tests yourself.

## Ways to Contribute

- **Bug Reports** — Found something broken? [Open an issue](https://github.com/weaversgrainthorpe/HOPS/issues/new/choose): its bug report form asks for what helps.
- **Thoughts and suggestions** — Have an idea, or something you'd like HOPS to do differently? Open an issue describing what you'd like and why.
- **Code** — HOPS's code is written by its maintainers, so pull requests aren't taken. If you have a fix in mind, open an issue that describes it.

## Development Setup

### Prerequisites

- Go: the version on the `go` line of `backend/go.mod`, or newer
- Node.js, with npm: the version under `engines` in `frontend/package.json`, or newer

There is nothing else to install to build and run HOPS. The Playwright suite, the guards,
`serve-rc.sh`, `scripts/demo-record/run.sh` and the tests of `install.sh` and `install.ps1`
also need Python 3. Then get the code:

```bash
git clone https://github.com/weaversgrainthorpe/HOPS.git
cd HOPS
```

The commands below are given from that folder.

### Running HOPS while you work

The first time, install the frontend's packages:

```bash
cd frontend && npm install && cd ..
```

Then, each time:

```bash
./scripts/dev.sh
```

This builds a `dev` backend, starts it on port 8080 with its data in `./data`
(not checked in), and starts the Vite dev server on port 5173, which proxies
the API to the backend. Open http://localhost:5173 and [sign in as on any new
HOPS](DEPLOY.md#3-open-it). Both ports can be opened from other computers on your
network, so choose a password of your own straight away. Ctrl+C stops both.

To run the two halves yourself:

```bash
# Backend (dev build; serves the UI from frontend/build on disk)
cd backend
go build -tags dev -o hops ./cmd/hops
./hops --data ../data --frontend ../frontend/build

# Frontend with hot reload, in another terminal
cd frontend
npm run dev
```

Open http://localhost:5173 here too. The backend's own address, http://localhost:8080, shows
the pages in `frontend/build`: to use it, [build the web pages](#building-a-release-binary) first.

To work on the frontend only, the second part is enough while a HOPS runs on port 8080:
`npm run dev` passes the API and the pictures on to it.

Use a data folder of its own for development, never the data of a HOPS you
actually use.

### The `dev` build tag

Code that only helps development is behind the `dev` build tag and is left
out of release binaries entirely (CI checks this). Today that is:

- `--frontend <folder>`: serve the web UI from a folder on disk instead of
  the copy embedded in the binary;
- `--no-lan-multicast`: Network Discovery sends no mDNS/SSDP onto the LAN and
  doesn't check the real gateway (used by the test suite);
- `--status-loopback-only`: status checks and link checks look up no name but
  `localhost`, and file checks open nothing but this computer (used by the
  test suite);
- `--helper-bundle <folder>`: serve the HOPS helper downloads from a folder on
  disk instead of the copy embedded in the binary;
- `--test-helper-code-file <file>`: make one HOPS helper pairing code at start
  and write it to this file (used by the test suite).

Build with `go build -tags dev ./cmd/hops` to get them. A release build
(`scripts/build.sh`, or `go build ./cmd/hops`) rejects them as unknown flags.
New dev-only code belongs in a `//go:build dev` file with a release
counterpart, the way `backend/cmd/hops/dev_flags.go` and
`dev_flags_release.go` do it.

### Building a release binary

Most people don't need to: [the install command and the
downloads](DEPLOY.md#2-install-or-upgrade) give you the same program, already
built. Build it yourself if you want to:

- **run unreleased changes**, such as a fix that hasn't shipped in a release yet;
- **use a system that isn't in [Releases](https://github.com/weaversgrainthorpe/HOPS/releases)**:
  run the script below on that computer, as it builds for the computer it runs on;
- **apply your own changes**; or
- **compile it yourself** rather than trust a prebuilt binary.

```bash
./scripts/build.sh
```

This builds the frontend (including the offline icon bundle), copies it into
`backend/internal/web/build` so it can be embedded, builds the HOPS helper
downloads, and compiles `backend/hops` with all of it inside. That one file is
all HOPS needs; run it with:

```bash
./backend/hops --data ./data
```

`go build ./cmd/hops` on its own builds neither the web pages nor the helper
downloads. To build only the web pages, run `npm run build` in `frontend/`: they go
to `frontend/build/`.

If you add an icon to the UI, [Generated files](frontend/README.md#generated-files) says
what to run, and what to commit.

### Trying a release candidate on other machines

To install a candidate on test machines on your own network before a release,
build it and then serve it from the build machine. It uses port 8099; for another, put
its number after `rc1` on the second line:

```bash
./scripts/build-rc.sh rc1      # every release target, into dist/rc1/
./scripts/serve-rc.sh rc1      # serves dist/rc1/
```

`serve-rc.sh` first checks the files against `dist/rc1/SHA256SUMS`, then prints
the address it serves on and the commands to paste on a test machine: `install.sh` for
Linux and a Mac, `install.ps1` for Windows. It runs until you press Ctrl+C, and only reads files. It uses
plain http, which proves nothing about who served the files, so use it only on
a network you trust.

### Project Structure

```
hops/
├── backend/                   # The HOPS program (its folders: backend/README.md)
├── frontend/                  # The web pages (their folders: frontend/README.md)
├── helper/                    # The HOPS helper (runs remote script tiles' scripts on other computers)
├── packaging/                 # install.sh, install.ps1 and the Proxmox script
├── scripts/                   # Build, dev, test and check scripts
├── tests/prerelease/          # Playwright end-to-end and API suite
├── VERSION                    # HOPS's version (scripts/check-versions.sh checks the places that repeat it)
├── Dockerfile
└── docker-compose.yml
```

## Guidelines for a change

These are the maintainers' own guidelines; they are here for anyone who changes their own copy of HOPS.

1. **One concern per change.** Keep changes focused. A bug fix and a new feature are separate changes.
2. **Test your changes.** Run the tests below, and try the change in a running HOPS.
3. **Run the project's own checks.** [Git hooks](#git-hooks) has the command for your own copy, and says what it checks.
4. **Follow existing patterns.** Match the code style and conventions already in the project.
5. **Write plain messages.** Every message a person sees says, in plain words, what happened and what to do.
6. **Update documentation.** If your change affects user-facing behaviour, update CHANGELOG and the relevant docs (README, QUICKSTART, USER_GUIDE, DEPLOY, etc.).
7. **Write clear commit messages.** Describe *what* changed and *why*.

### Running Tests

Start each part from the top folder. The backend (Go):

```bash
cd backend
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go test -tags dev ./...
go vet ./...
```

The frontend (after `npm install` there):

```bash
cd frontend

# Type check (svelte-check)
npm run check

# Unit tests (vitest), once; npm run test:watch runs them again after each change
npm test

# Generated files: up to date with what they are made from
npm run twins:check    # the lists made from the server's Go code
npm run icons:check    # the built-in icons, and the light and dark icon list
npm run zonemap:check  # the time zone map
```

[Generated files](frontend/README.md#generated-files) says which files these are, and the
command that writes each.

The HOPS helper:

```bash
cd helper
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go test -tags dev ./...
(cd tools && go test ./...)
```

The install scripts (both need `shellcheck`, and the first also needs Docker). HOPS isn't
installed on your computer:

```bash
packaging/test/run-tests.sh           # install.sh and install.ps1
packaging/proxmox/test/run-tests.sh   # the Proxmox script
```

The Go tests need both runs: some code, and its tests, are only in builds with
[the `dev` build tag](#the-dev-build-tag), and some only in builds without it.

Some of the frontend's unit tests are guards: they read the source and fail when a
screen strays from HOPS's rules (one kind of button, dialog, list and message for
each job).

CI runs these on every push, with one exception: of the backend's `-tags dev`
tests, it runs only those in `internal/api` with `Race` in their names, so run the
rest yourself. It also runs the project's own checks, all but the ones that [can't run
there](#git-hooks).

#### The Playwright suite

`tests/prerelease` holds the end-to-end and API tests. They start a throwaway HOPS of
their own and drive it in Chromium. The first time, after `npm install` in `frontend/`,
install what they need:

```bash
(cd tests/prerelease && npm install && npx playwright install chromium)
```

To run the main tests in one go, up to the first that fails:

```bash
./scripts/test-prerelease.sh
```

That checks the version numbers, then runs the backend's Go tests (of the `-tags dev` ones,
only those that CI runs), the frontend's type check and unit tests, and the Playwright suite. It
leaves out `go vet`, the generated files, the HOPS helper, the install scripts and the
project's own checks: run those yourself, as above.

Or just the Playwright suite:

```bash
cd tests/prerelease
npx playwright test               # add e.g. e2e/tiles.spec.ts to run one file
```

By default the suite uses a `dev` build. To run it against the real release binary:

```bash
HOPS_TEST_BUILD=release npx playwright test
```

[tests/prerelease/README.md](tests/prerelease/README.md) says what the suite covers,
how it works, what it builds for itself and how to add a test.

#### Screen census

To find visual inconsistencies by machine, run `cd tests/prerelease && npm run census`
(it needs what [the Playwright suite](#the-playwright-suite) needs). It starts its own throwaway HOPS (port 18090, the seeded Sample
dashboard plus a few fixtures it seeds through that server's API, its own signed-in session in `census-out/`;
nothing else contacted: outside addresses are refused or answered in the browser), visits every state listed in `tests/prerelease/census/states.ts` (pages,
edit mode, dialogs, questions, menus, pop-ups, toasts, empty, no-match and couldn't-load states) at two sizes
in a dark and a light theme, and measures every element by role. The sizes are 1280×800 and 375×740, except
that a state needing editing or Settings is shown at 720×740 instead of 375 ([Layouts](USER_GUIDE.md#layouts)
says which windows can edit), a state that exists only on a tab's grid is shown at 1024×740, one that exists only in a
stacked tab in edit mode at 720×740 and 744×1133 (an iPad mini held upright), and the "make this window
wider" messages have states of their own at 600 and 375 px (`census/paths.ts`). Clipped text and icon-only
buttons count as having a hover name when they carry a `title` or sit in an element marked `data-hover-popup`
(the tiles' and folders' hover card, PreviewThumb, the connection dot), which shows the name in a HOPS pop-up. It writes
`tests/prerelease/census-out/report.md` (each role's distinct looks and where they are used, differences from
the UI rulebook as mapped in `census/rulebook-map.ts`, clipped text, contrast below 4.5:1 or 3:1 for large
text, icon-only buttons without a name) and a screenshot gallery, `census-out/index.html`, grouped by kind.
The folder is gitignored and deleted at the start of each run; a state it can't reach is listed as FAILED
at the top of both. A full run takes about 8 minutes. When you add a page, dialog or message, add its state to
`states.ts`.

#### Checks on real computers before a release

The HOPS helper installs a service and runs scripts on other computers,
which the automated tests can only fake. Before a release, try it on a
throwaway Linux computer, a throwaway Windows computer and a throwaway Mac
(test machines, never one you rely on), using the release build:

- Install with the command from **Settings › HOPS helpers › Add a computer**:
  on Linux with curl and again with only wget; on Windows in PowerShell
  opened as administrator (Windows asks one Yes/No question when you open it), and check a standard account is
  refused before anything downloads; on the Mac in Terminal (it asks for
  the password), and check the helper's Go tests pass there too
  (`GOOS=darwin go test -c` each package, copy, run).
- Reboot each computer: it comes back *Online* by itself with nobody
  signed in.
- Run the 4 example scripts (*example-say-hello* says hello and names the
  computer; *example-system-info* prints its 4 facts; *example-slow-count* counts live and can be stopped;
  *example-fails* shows **Failed**, with *the script ended with error code 3*);
  **Stop**; **Stop it if it's still running after** (*Stopped after its time limit*); a `.ps1`;
  an `.exe`; a folder path with spaces; a `.bat` with `%` in its name; on
  the Mac a `.command`. Stop and the time limit leave nothing of these scripts
  running ([Running a script](USER_GUIDE.md#running-a-script) says which scripts can leave something), and
  neither does the update command run while a script is still going. On the
  Mac, `sudo launchctl kill SIGKILL system/lan.hops.helper` while a script
  runs: the script is gone within about 10 seconds, and helper.log says so.
- A tile set to **Only people signed in to HOPS**, opened while signed out, is refused
  with *Sign in to run it*.
- The update command keeps the pairing and folder; the uninstall command removes
  the helper and keeps the HOPS actions folder.

### Git hooks

Maintainers set them up once per clone:

```bash
scripts/install-hooks.sh
```

That points git at `scripts/hooks`:

- **pre-commit** runs every guard (`scripts/run-guards.sh`): the checks that
  keep HOPS to its principles. It rebuilds the web UI
  first when its build is missing or older than the source (about 10
  seconds), so the built-UI check reads the current code. A red guard stops
  the commit; fix what it says. Don't bypass it with `--no-verify`. The
  guards read the working tree, so commit whole files (`git commit --
  <paths>`), not part-staged ones. When the commit changes a developer
  script, it also runs those scripts' own test
  (`scripts/test/dev-scripts.sh`, about 20 seconds); otherwise it says
  **NOT RUN** for that test, which is never shown as a pass.
- **commit-msg** refuses a robot or "Generated with …" attribution line, a
  waiver added or widened without the owner's approval, and a private name
  or home-network address. That last check needs the
  maintainers' own list of private names, which isn't in the repository:
  without it, the hook can't check, and stops the commit as "couldn't check".
- **pre-push** needs a clean checkout of the commit being pushed. It runs
  every guard and the developer scripts' test again, checks the commits
  being pushed (and shows any waiver
  approval in them for confirmation), the version numbers, the Go build and
  the CSS lint (`npm install` in the repo root first: a missing stylelint
  stops the push instead of skipping the lint), and refuses `main` or a tag
  while that commit still has a waiver open.

Every guard first proves it can still fail on planted breaches, prints how
much it read, and exits with 2 when it couldn't check, which is never a pass.
A breach that a later, named piece of work owns is listed in
`scripts/guard-waivers.txt` and printed on every run; a waiver that no longer
matches exactly fails, so none can go stale.

4 checks need files the maintainers keep outside the repository (the family's
shared guard runner, a list of private names, the maintainers' own rulebook,
and 2 folders of other projects' files), so the hooks are for
maintainers' clones. On GitHub, CI runs `./scripts/check-tenets.sh --public`:
the checks that need those files print **NOT RUN** there. In your own copy, after
`npm install` in `frontend/`, run `./scripts/check-tenets.sh --public --build`: `--build`
rebuilds the web pages first when they are older than the source. `--public` is
refused in a clone that has those files. Run `./scripts/check-tenets.sh --list` to
see every guard and what it reads.

4 Go tests read those 2 folders: what real apps answer to a scan
(`TestRealAppCapturesIdentified`, `TestRealAppTwoPortsOneResult` and
`TestCertRulesAreVerifiedOrMarked` in `backend/internal/discovery`) and real
sites' own icons (`TestRealSiteIcons` in `backend/internal/icodecode`). In
your clone and on GitHub the folders aren't there, so `go test` shows these 4
as skipped, each with a line that starts **NOT RUN**. That is expected:
every other test runs.

## Code Style

- **Go** — Standard `gofmt` formatting. Keep dependencies minimal.
- **Svelte/TypeScript** — Copy the screen that already does the same thing: the shared components in `frontend/src/lib/components/shared` (`Button`, `ActionButton`, `Modal`, `SettingRow` and the rest) are used, not made again. Use TypeScript types for all data structures.
- **CSS** — Scoped component styles per Svelte convention. Design tokens (colors, spacing, radii, shadows, transitions, z-index layers) are CSS custom properties defined at `:root` in `frontend/src/app.css` — reference them as `var(--accent)`, `var(--radius-md)`, etc. instead of hardcoded values. Shared button classes (`.btn-primary`, `.btn-secondary`, `.btn-danger`, `.btn-sm`) live in `app.css` too — don't redefine them per-component. Look at light and dark themes, and at a phone's width.

## Reporting Security Issues

[SECURITY.md](SECURITY.md#reporting-a-vulnerability) says how to report one privately.

## Code of Conduct

This project follows the [Contributor Covenant Code of Conduct](CODE_OF_CONDUCT.md). By participating, you are expected to uphold this code.

## License

HOPS is licensed under the [MIT License](LICENSE).
