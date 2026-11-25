# Third-party notices

HOPS is MIT licensed (see [LICENSE](LICENSE)). It ships with the following
third-party icon sets and data, each under its own licence.

## Icon sets built into HOPS

| Set | Where it is used | Licence | Source |
|-----|------------------|---------|--------|
| **Material Design Icons** (Pictogrammers) | HOPS's own symbols, and icons you choose by name (`mdi:…`); the whole set (7,447 icons) is built into HOPS | Apache License 2.0 | <https://github.com/Templarian/MaterialDesign> (via the `@iconify-json/mdi` package, 1.2.3) |
| **Simple Icons** (Simple Icons Collaborators) | Brand icons you choose by name (`simple-icons:…`); the whole set (3,467 icons, Simple Icons 16.36.0) is built into HOPS | CC0 1.0 Universal | <https://github.com/simple-icons/simple-icons> (via `@iconify-json/simple-icons`, 1.2.101) |
| **Dashboard Icons** (homarr-labs) | App and service icons (`/api/icons/dashboard/…`) | Apache License 2.0 | <https://github.com/homarr-labs/dashboard-icons> |
| **Font Awesome Free 6** (Fonticons, Inc.) | Icons you choose by name (`fa6-solid:…`, `fa6-regular:…`, `fa6-brands:…`), and the icons imports from Homer, Dashy and Heimdall bring in | Icons: CC BY 4.0 | <https://fontawesome.com/license/free> (via `@iconify-json/fa6-solid`, `fa6-regular` and `fa6-brands`) |

Font Awesome Free credit, as CC BY 4.0 asks: *Icons from Font Awesome Free
by Fonticons, Inc., CC BY 4.0* (<https://creativecommons.org/licenses/by/4.0/>).
HOPS shows the same line in **About**. The icons are used unchanged.

Simple Icons' brand logos: the icons themselves are CC0, but each logo is a
trademark of its owner. HOPS shows a logo only to name the service a tile
opens; that doesn't mean the owner endorses HOPS or you. Before using a logo
anywhere else, check that brand's own guidelines (Simple Icons' disclaimer:
<https://github.com/simple-icons/simple-icons/blob/develop/DISCLAIMER.md>).

## Data

| Data | Where it is used | Licence | Source |
|------|------------------|---------|--------|
| Font Awesome's renamed-icon list (v4 and v5 names to v6) | Imports: an old Font Awesome name in a Homer or Dashy file is read as its v6 name (`backend/internal/converters/fa_renames.tsv`) | MIT (Font Awesome Free's code licence) | `js/v4-shims.js` (every v4 name) and the `aliases` of `metadata/icons.yml` (v5 names) in the `@fortawesome/fontawesome-free` 6.7.2 package, written by `backend/tools/farenames` |
| Material Design Icons' and Font Awesome Free's own icon categories (category names and the icon names in each, no pictures) | Settings › Icons and the icon picker: the **Material Design category** and **Font Awesome category** lists under Built-in icons' Source (`frontend/src/lib/icons/set-categories-mdi.ts`, `set-categories-fa.ts`) | Material Design Icons: Apache License 2.0; Font Awesome Free: MIT (its code licence, which covers its category list), and the `@iconify-json/fa6-*` data it comes in is CC BY 4.0 (credited above) | The `metadata.json` of the `@iconify-json/mdi`, `fa6-solid`, `fa6-regular` and `fa6-brands` packages, written by `frontend/scripts/generate-icon-bundle.mjs` |
| The Dashboard Icons project's icon categories (category names, tidied, and the names of the shipped icons in each; nothing else from the file) | Settings › Icons and the icon picker: the **Dashboard Icons category** list under Built-in icons' Source (`frontend/src/lib/icons/set-categories-dashboard.ts`); the server's copy, which puts each app icon in a HOPS category (`backend/internal/database/dashboard_icon_categories.json`) | Apache License 2.0 | `metadata.json` of <https://github.com/homarr-labs/dashboard-icons>, commit 8c99982c59c1a2dd75b5353f92f115bc4131f30d (2026-11-23), written by `frontend/scripts/generate-dashboard-icon-categories.mjs` |
| Heimdall's app list, trimmed to each app's id, name and icon file | Imports: a Heimdall app is matched to a built-in Dashboard Icon by the app it is (`backend/internal/converters/heimdall_apps.tsv`) | MIT License | <https://appslist.heimdall.site/list.json>, built from <https://github.com/linuxserver/Heimdall-Apps> |
