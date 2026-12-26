# HOPS Frontend

The web pages of HOPS (Home Operations Portal System): a SvelteKit app built into plain files, which go inside the
HOPS program. Its version is the one in the `VERSION` file at the top of the repository
(`scripts/check-versions.sh` checks that `package.json` agrees).

## Tech stack

- **Framework**: SvelteKit 2 with `@sveltejs/adapter-static`, and Svelte 5 with runes
- **Language**: TypeScript
- **Build**: Vite; Node.js 24 or newer, with npm
- **Tests**: Vitest and Testing Library in jsdom; the browser tests are in `tests/prerelease`
- **Icons**: `@iconify/svelte`, with every icon inside HOPS. Nothing the pages show (icon, picture, font, script or
  style) comes from the internet

## Where things are

| Folder | What it holds |
|--------|---------------|
| `src/routes` | The pages: the dashboards (`[dashboard]`), Settings (`settings`) and the page that adds a tile from a link (`add`) |
| `src/lib/components` | The components: `shared` (buttons, dialogs, lists, fields), `admin` (the dialogs and lists of Settings and editing), `editor` (editing a dashboard), `layout` (tabs, folders and tiles), `background`, `settings` |
| `src/lib/stores` | The state several components share: the dashboards, the sign-in, the edit session, the theme, notices on screen |
| `src/lib/editor`, `src/lib/layout` | What an edit does to a dashboard, and where everything on it goes |
| `src/lib/utils` | The API client (`api.ts`) and small helpers |
| `src/lib/generated` | Lists, limits and types written from the server's Go code; never edited by hand |
| `src/test` | The test set-up and shared test data |
| `src/app.css` | The global styles and the colours, sizes and spacing as CSS variables |
| `static` | The HOPS icons and the web app manifest |
| `scripts` | The build's own steps: the icon bundle, the time zone map, compressing the built files |

## Getting started

From the top of the repository, `./scripts/dev.sh` starts a developer build of HOPS on port 8080 and the Vite dev server
on http://localhost:5173, which passes the API and the pictures on to it. To run only the frontend, with HOPS already
running on port 8080:

```bash
npm install
npm run dev
```

### Building

```bash
npm run build
```

The pages go to `build/`. `scripts/build.sh` (from the top of the repository) does this too, then puts them inside the
HOPS program. A developer build of HOPS (`go build -tags dev`) can serve the folder instead:
`--frontend ../frontend/build`.

## Checks

```bash
npm run check          # types, in the Svelte files too
npm test               # the unit tests, once
npm run test:watch     # the unit tests, again after each change
npm run twins:check    # the generated files match the server's
npm run icons:check    # the icon bundle is up to date
npm run zonemap:check  # the time zone map is up to date
```

Some of the unit tests are guards: they read the source and fail when a screen strays from HOPS's rules (one kind of
button, dialog, list and message for each job). `CONTRIBUTING.md` says how the guards run before each commit.

## Generated files

- `npm run twins` writes `src/lib/generated` from the server's Go code. A list, a limit or an answer's fields are
  changed there, never here.
- `npm run icons:bundle` writes the icons HOPS's own pages use, and the whole icon sets the server sends from. The build
  runs it.
- `npm run icons:variants` and `npm run zonemap` write the light and dark icon list and the time zone map.
- `scripts/build-icons.sh`, from the top of the repository (it needs `rsvg-convert`), writes every size of the HOPS icon
  from the two that are drawn by hand, `static/hops-icon.svg` (48 px and up) and `static/hops-icon-small.svg` (16 to 32
  px).

## Talking to the server

Every call goes through `src/lib/utils/api.ts`. It adds the `X-CSRF-Token` header, with the value of the `hops_csrf`
cookie, to every change, and turns a refusal into the server's own words. An answer's shape is a type from
`src/lib/generated/wire.ts`. The routes are in `backend/README.md`.

## Contributing

1. Copy the screen that already does the same thing: shared components (`Button`, `ActionButton`, `Modal`, `SettingRow`
   and the rest of `shared`) are used, not made again.
2. Take colours, sizes and spacing from the variables in `src/app.css`, and look at light and dark themes, and at a
   phone's width.
3. A failure is always shown: that HOPS can't be reached, that it refused and that there is nothing to show are three
   different messages. Each says, in plain words, what happened and what to do.
4. Put a test beside the code (`*.test.ts`).
