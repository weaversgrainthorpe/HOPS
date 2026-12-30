# HOPS Frontend

The web pages of HOPS (Home Operations Portal System): a SvelteKit app built into plain files, which go inside the
HOPS program.

## Tech stack

- **Framework**: SvelteKit 3 with `@sveltejs/adapter-static`, and Svelte 5 with runes
- **Language**: TypeScript
- **Build**: Vite, with Node.js and npm
- **Tests**: Vitest and Testing Library in jsdom; the browser tests are in `tests/prerelease`
- **Drag and drop**: HOPS's own, with no library
- **Icons**: `@iconify/svelte`, with every icon inside HOPS. Nothing the pages show (icon, picture, font, script or
  style) comes from the internet

## Where things are

| Folder | What it holds |
|--------|---------------|
| `src/routes` | The pages: the dashboards (`[dashboard]`), Settings (`settings`) and the page that adds a tile from a link (`add`) |
| `src/lib/components` | The components: `shared` (buttons, dialogs, lists, fields), `admin` (the dialogs and lists of Settings and editing), `editor` (editing a dashboard), `layout` (tabs, folders and tiles), `background`, `settings` |
| `src/lib/stores` | The state several components share: the dashboards, the sign-in, the edit session, the theme, notices on screen |
| `src/lib/editor`, `src/lib/layout` | What an edit does to a dashboard, and where everything on it goes |
| `src/lib/icons` | Icon names and sets, the icon categories, and the light and dark versions |
| `src/lib/utils` | The API client (`api.ts`) and small helpers |
| `src/lib/generated` | Lists, limits and types written from the server's Go code; never edited by hand |
| `src/test` | The test set-up and shared test data |
| `src/app.css` | The global styles and the colours, sizes and spacing as CSS variables |
| `static` | The HOPS icons and the web app manifest |
| `scripts` | The build's own steps: the icon bundle, the time zone map, compressing the built files |

## Getting started

[CONTRIBUTING.md](../CONTRIBUTING.md#development-setup) says what to install, and how to run HOPS, or only the
frontend, while you work.

### Building

[Building a release binary](../CONTRIBUTING.md#building-a-release-binary) puts the pages inside the HOPS program.

## Checks

[Running Tests](../CONTRIBUTING.md#running-tests) has the commands: the type check, the unit tests and the checks of the
generated files below.

## Generated files

- `npm run twins` writes `src/lib/generated`, and `src/test/generated` for the lists that only tests use, from the
  server's Go code. A list, a limit or an answer's fields are changed there, never here.
- `npm run icons:bundle` writes what HOPS keeps about its built-in icon sets, in 2 places. In `src/lib/icons`: the icons
  HOPS's own pages use, the list of icon names, and the counts. In `backend/internal` (`iconsets/sets` and `iconnames`):
  the whole icon sets the server sends from, their categories, and the server's list of names. The build runs it first.
  After adding an icon, run it and commit what changed in both places.
- `npm run icons:variants` and `npm run zonemap` write the light and dark icon list and the time zone map.
- `scripts/build-icons.sh`, from the top of the repository (it needs `rsvg-convert`), writes every size of the HOPS icon
  from the two that are drawn by hand, `static/hops-icon.svg` (48 px and up) and `static/hops-icon-small.svg` (16 to 32
  px).

## Talking to the server

Every call goes through `src/lib/utils/api.ts`. It adds the token that every change needs, and turns a refusal into the
server's own words. An answer's shape is a type from `src/lib/generated/wire.ts`. The routes, and what each one needs, are
in [backend/README.md](../backend/README.md#api).

## Contributing

The [guidelines for a change](../CONTRIBUTING.md#guidelines-for-a-change) and the [code
style](../CONTRIBUTING.md#code-style) apply. For the frontend, also:

1. A failure is always shown: that HOPS can't be reached, that it refused and that there is nothing to show are three
   different messages.
2. Put a test beside the code (`*.test.ts`).
