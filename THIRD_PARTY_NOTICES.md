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
| **Iconoir** (Luca Burgio) | Icons you choose by name (`iconoir:…`); the whole set (1,671 icons, Iconoir 7.12.1) is built into HOPS | MIT License (its text below) | <https://github.com/iconoir-icons/iconoir> (via `@iconify-json/iconoir`, 1.2.12) |

Font Awesome Free credit, as CC BY 4.0 asks: *Icons from Font Awesome Free
by Fonticons, Inc., CC BY 4.0* (<https://creativecommons.org/licenses/by/4.0/>).
HOPS shows the same line in **About**. The icons are used unchanged.

Simple Icons' brand logos: the icons themselves are CC0, but each logo is a
trademark of its owner. HOPS shows a logo only to name the service a tile
opens; that doesn't mean the owner endorses HOPS or you. Before using a logo
anywhere else, check that brand's own guidelines (Simple Icons' disclaimer:
<https://github.com/simple-icons/simple-icons/blob/develop/DISCLAIMER.md>).

Iconoir's licence (MIT), for the Iconoir icons built into HOPS:

> MIT License
>
> Copyright (c) 2021 Luca Burgio
>
> Permission is hereby granted, free of charge, to any person obtaining a copy
> of this software and associated documentation files (the "Software"), to deal
> in the Software without restriction, including without limitation the rights
> to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
> copies of the Software, and to permit persons to whom the Software is
> furnished to do so, subject to the following conditions:
>
> The above copyright notice and this permission notice shall be included in all
> copies or substantial portions of the Software.
>
> THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
> IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
> FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
> AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
> LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
> OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
> SOFTWARE.

## Data

| Data | Where it is used | Licence | Source |
|------|------------------|---------|--------|
| Font Awesome's renamed-icon list (v4 and v5 names to v6) | Imports: an old Font Awesome name in a Homer or Dashy file is read as its v6 name (`backend/internal/converters/fa_renames.tsv`) | MIT (Font Awesome Free's code licence) | `js/v4-shims.js` (every v4 name) and the `aliases` of `metadata/icons.yml` (v5 names) in the `@fortawesome/fontawesome-free` 6.7.2 package, written by `backend/tools/farenames` |
| Material Design Icons', Font Awesome Free's and Iconoir's own icon categories (category names and the icon names in each, no pictures) | Settings › Icons and the icon picker: the **Category** list when one of these sets is chosen in **Source** (`backend/internal/iconsets/sets/categories.txt.gz`) | Material Design Icons: Apache License 2.0; Font Awesome Free: MIT (its code licence, which covers its category list), and the `@iconify-json/fa6-*` data it comes in is CC BY 4.0 (credited above); Iconoir: MIT (its text above) | The `metadata.json` of the `@iconify-json/mdi`, `fa6-solid`, `fa6-regular`, `fa6-brands` and `iconoir` packages, written by `frontend/scripts/generate-icon-bundle.mjs` |
| The Dashboard Icons project's icon categories (category names, tidied, and the names of the shipped icons in each; nothing else from the file) | Settings › Icons and the icon picker: the **Dashboard Icons category** list under Built-in icons' Source (`frontend/src/lib/icons/set-categories-dashboard.ts`); the server's copy, which puts each app icon in a HOPS category (`backend/internal/builtinicons/dashboard_icon_categories.json`) | Apache License 2.0 | `metadata.json` of <https://github.com/homarr-labs/dashboard-icons>, commit 8c99982c59c1a2dd75b5353f92f115bc4131f30d (2026-11-23), written by `frontend/scripts/generate-dashboard-icon-categories.mjs` |
| Heimdall's app list, trimmed to each app's id, name and icon file | Imports: a Heimdall app is matched to a built-in Dashboard Icon by the app it is (`backend/internal/converters/heimdall_apps.tsv`) | MIT License | <https://appslist.heimdall.site/list.json>, built from <https://github.com/linuxserver/Heimdall-Apps> |
| Time zone borders: every time zone's area, thinned to the map's size and each named as tzdata's `zone1970.tab` names it | Settings › Global settings › Time zone, the map under the row: each time zone's area, used to tell which time zone a click is in and to shade the land of the hour chosen or pointed at (no border is drawn). Two files in HOPS hold this data and are under the ODbL: HOPS's copy `frontend/scripts/zone-map/zone-shapes-2026f.json` and the map's own `frontend/src/lib/settings/zoneMap/zone-shapes.json` built from it | Open Database License (ODbL) 1.0, <https://opendatacommons.org/licenses/odbl/1-0/>: © OpenStreetMap contributors. Both files stay under the ODbL. HOPS shows the credit under the map: *Map: © OpenStreetMap contributors (ODbL)*. In a window too narrow for the map, a drop-down of the hours takes its place: no map data is drawn and only the hours file is loaded, so no credit is shown | timezone-boundary-builder release 2026f, `timezones.geojson.zip`, <https://github.com/evansiroky/timezone-boundary-builder>, written by `frontend/scripts/zone-map/refresh-zone-shapes.mjs` (run by hand once) and `frontend/scripts/generate-zone-map.mjs` |
| Natural Earth 1:110m land (`land-110m.json` from world-atlas 2.0.2) | Settings › Global settings › Time zone, the map under the row: the land the map draws (one simple outline of the world's land); HOPS's copy is `frontend/scripts/zone-map/land-110m.json`, built into `frontend/src/lib/settings/zoneMap/zone-shapes.json` | Public domain (Natural Earth); the world-atlas package under ISC (its licence below) | Natural Earth, <https://www.naturalearthdata.com/>, from world-atlas 2.0.2, <https://github.com/topojson/world-atlas> |
| Natural Earth 1:50m land, south of 60°S, with every time zone's area cut away | Not shown: Antarctica's land that no time zone covers (Marie Byrd Land and nearby islands) is kept, as land with no time zone, in HOPS's copy of the time zone borders (`frontend/scripts/zone-map/zone-shapes-2026f.json`), which the refresh writes; the map stops at 58°S (Task 185), so the map's own file (`frontend/src/lib/settings/zoneMap/zone-shapes.json`) no longer carries it | Public domain (Natural Earth); the world-atlas package it comes in: ISC License, Copyright 2013-2019 Michael Bostock (below) | <https://www.naturalearthdata.com/>, as `land-50m.json` of the `world-atlas` package, 2.0.2, used only by `frontend/scripts/zone-map/refresh-zone-shapes.mjs` (run by hand once; installed in that folder only, never in a normal build) |
| tzdata's list of time zones (`zone1970.tab`) | Settings › Global settings › Time zone, the map under the row: the time zones on the map, in the list's order (an hour chosen from the sea, the hours along the bottom or the keyboard stands for the first one listed of its most common rules) (`frontend/src/lib/settings/zoneMap/zone-hours.json`, from HOPS's copy in `frontend/scripts/zone-map/zone1970.tab`) | Public domain | The tz database (tzdata 2026f), <https://www.iana.org/time-zones> |
| tzdata's time zone rules, in zic's one-file form (`tzdata.zi`, main form) | Settings › Global settings › Time zone: each time zone's hours (its standard offset from UTC, and its summer time and the dates it starts and ends), by which the map's hours are grouped, the summer-time tick box is set and the row is worded (`frontend/src/lib/settings/zoneMap/zone-hours.json`, worked out by `frontend/scripts/zone-map/zone-hours.mjs` from HOPS's copy in `frontend/scripts/zone-map/tzdata.zi`) | Public domain | The tz database (tzdata 2026f), <https://www.iana.org/time-zones>: built from the official `tzdata2026f.tar.gz` (SHA-256 01b4a91cec5167ed48c11e8ab78f2048cead78ce94b0cafcad0ae8c5a3044d3d) by the two steps of its own Makefile's `tzdata.zi` rule, run by `frontend/scripts/zone-map/refresh-tzdata.mjs` |
| tzdata's list of which old or merged time zone name stands for which zone now (`backward`) | Settings › Global settings › Time zone, the map under the row: a saved time zone of an old or merged name (Europe/Amsterdam, for example) counts as the zone `zone1970.tab` lists for it (Europe/Brussels), so the map shades its hour and the row says it (the links are kept in `frontend/src/lib/settings/zoneMap/zone-hours.json`); HOPS's copy is `frontend/scripts/zone-map/backward` | Public domain | The tz database (tzdata 2026f), <https://www.iana.org/time-zones> |

The world-atlas package's licence (ISC), for Natural Earth's land on the world map (1:110m) and in HOPS's copy of the time zone borders (1:50m):

> Copyright 2013-2019 Michael Bostock
>
> Permission to use, copy, modify, and/or distribute this software for any purpose
> with or without fee is hereby granted, provided that the above copyright notice
> and this permission notice appear in all copies.
>
> THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES WITH
> REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF MERCHANTABILITY AND
> FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR ANY SPECIAL, DIRECT,
> INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES WHATSOEVER RESULTING FROM LOSS
> OF USE, DATA OR PROFITS, WHETHER IN AN ACTION OF CONTRACT, NEGLIGENCE OR OTHER
> TORTIOUS ACTION, ARISING OUT OF OR IN CONNECTION WITH THE USE OR PERFORMANCE OF
> THIS SOFTWARE.
