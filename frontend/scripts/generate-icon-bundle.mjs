// Generate HOPS's built-in Iconify icon data. Every icon HOPS draws comes from HOPS itself: none is
// ever fetched from the internet (TENETS.md tenets 3 and 10, Ruling R1; Task 171).
//
// What it writes:
//   - the page's offline bundle (src/lib/icons/offline-bundle.ts): every mdi: / simple-icons: name the
//     source actually references, plus icons referenced only by DATA (see "Data sources" below),
//     registered with addCollection() so HOPS's own screens draw at once. Only the used icons go in,
//     so the page stays small (~100 KB);
//   - every built-in set WHOLE for the server (backend/internal/iconsets/sets/<prefix>.pack, HOPS's
//     icon pack, scripts/iconPack.mjs: looked up in place, a small block unpacked per icon; embedded): Material Design Icons, Simple Icons, Font Awesome Free's three styles and Iconoir. The page
//     asks HOPS for any other icon of them it shows (GET /api/icons/iconify/<prefix>.json?icons=…,
//     $lib/icons/hopsIcons.ts), so the page's first load carries none of them;
//   - the name lists (the icon editor's type-ahead, and the server's name check) and each set's own
//     categories.
// The @iconify-json data packages are devDependencies, pinned to exact versions.
//
// Data sources (icons that appear in no frontend source file but that stored
// content uses, so they draw at once like HOPS's own):
//   - backend/internal/**/testdata/*.json — fixtures, incl. the v3 Showcase
//     export (TestImport_V3Showcase asserts every icon in it is bundled);
//   - backend/internal/builtinicons/*.go — HOPS's icon categories and picks (icon_seeds.go);
//   - backend/internal/database/*.go     — the old database package's seeds (until it goes);
//   - backend/internal/discovery/*.go    — icon names discovery suggests for tiles;
//   - backend/internal/sampleplace/*.json — the fresh-install Sample (sample.json);
//   - scripts/icon-keep.txt              — an explicit keep-list, one
//     `prefix:name` per line (`#` starts a comment). Add an icon there when
//     it must stay bundled but nothing above references it (e.g. a very common
//     user-chosen icon such as mdi:home). Never rely on a code comment to keep
//     an icon in the bundle.
//
// Usage:
//   node scripts/generate-icon-bundle.mjs           # (re)write the bundle
//   node scripts/generate-icon-bundle.mjs --check    # fail if stale/unresolved (CI)

import { readFileSync, writeFileSync, readdirSync, statSync, existsSync, mkdirSync, unlinkSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';
import { gzipSync, gunzipSync } from 'node:zlib';
import { getIconData } from '@iconify/utils';
import { buildPack, packMatches } from './iconPack.mjs';

const require = createRequire(import.meta.url);
const here = dirname(fileURLToPath(import.meta.url));
const SRC = join(here, '..', 'src');
const BACKEND_INTERNAL = join(here, '..', '..', 'backend', 'internal');
const SEEDS_DIRS = [join(BACKEND_INTERNAL, 'builtinicons'), join(BACKEND_INTERNAL, 'sampleplace'), join(BACKEND_INTERNAL, 'database')];
const DISCOVERY_DIR = join(BACKEND_INTERNAL, 'discovery');
const KEEP_LIST = join(here, 'icon-keep.txt');
const OUT_DIR = join(SRC, 'lib', 'icons');
const OUT = join(OUT_DIR, 'offline-bundle.ts');
// Names only (no SVG bodies) of every icon in the full collections, for the icon editor's
// type-ahead. Loaded lazily by $lib/icons/iconNames.ts, so it never weighs on the dashboard.
const NAMES_OUT = join(OUT_DIR, 'icon-names.ts');
// The same names for HOPS itself (backend/internal/iconnames, embedded): an icon name a detector or a
// Discovery category is saved with must be a real one (Task 80 fix round 1, C5). One "prefix:name" per
// line, sorted, gzipped (compared unzipped, so the zip's own bytes never make it look out of date).
const SERVER_NAMES_OUT = join(BACKEND_INTERNAL, 'iconnames', 'names.txt.gz');
// Every built-in set, whole, for the server (Task 144 for Font Awesome, Task 171 for the rest): the
// server keeps each set (backend/internal/iconsets/sets/<prefix>.pack, embedded) and serves the
// icons a page asks for (GET /api/icons/iconify/<prefix>.json?icons=…); the page reaches them through
// $lib/icons/hopsIcons.ts. Written only when the set's content changed (compared entry by entry, not
// by packed bytes), and checked by --check.
const SERVER_SETS_DIR = join(BACKEND_INTERNAL, 'iconsets', 'sets');
// Each set's own categories for the server (data rework phase 3.4, owner 2026-11-29: Material Design and Font
// Awesome icons are listed by their sets' own categories, from the packages' metadata; nothing guessed): one line
// per categorised icon, "prefix:name<TAB>Category<TAB>Category…", sorted, gzipped (compared unzipped). Read in place
// by backend/internal/iconsets (SetCategories); the one list of icons filters by them.
const SERVER_CATEGORIES_OUT = join(SERVER_SETS_DIR, 'categories.txt.gz');

// The sets whose used icons go into the page's bundle. A new Iconify prefix must be added here and to
// SERVER_PREFIXES (with its @iconify-json/<prefix> data package as a pinned devDependency), and to the
// server's iconsets.Prefixes: HOPS never fetches an icon from anywhere else.
const PREFIXES = ['mdi', 'simple-icons'];
// Font Awesome's styles: served whole by the HOPS server, never bundled into the page.
const FA_PREFIXES = ['fa6-solid', 'fa6-regular', 'fa6-brands'];
// Iconoir (owner, 2026-12-09, Task R3.6c-IC: "i suggest we include it"): served whole by the HOPS server, like Font
// Awesome, never bundled into the page.
const ICONOIR_PREFIX = 'iconoir';
const NAME_PREFIXES = [...PREFIXES, ...FA_PREFIXES, ICONOIR_PREFIX];
// Every set the server keeps whole (all of them).
const SERVER_PREFIXES = NAME_PREFIXES;
// Each set's own categories (Task 149), from the packages' metadata.json, per Source (Material Design; Font
// Awesome's three styles together; Iconoir): checked here, and written for the server only (3e), which lists the
// icons by them (rework phase 3.4: one source; the browser reads them from the server's list). Simple Icons has none.
const SET_CATEGORY_OUT = [{ prefixes: ['mdi'] }, { prefixes: FA_PREFIXES }, { prefixes: [ICONOIR_PREFIX] }];
// The browser's old copies of them (before phase 3.4): never left beside the bundle.
const OLD_SET_CATEGORY_FILES = ['set-categories-mdi.ts', 'set-categories-fa.ts'].map((f) => join(OUT_DIR, f));
const ICON_RE = new RegExp(`\\b(${PREFIXES.join('|')}):[a-z0-9]+(?:-[a-z0-9]+)*\\b`, 'g');

function walk(dir, acc = []) {
  for (const entry of readdirSync(dir)) {
    const p = join(dir, entry);
    const s = statSync(p);
    if (s.isDirectory()) walk(p, acc);
    // Source only — skip test files (their mock icon names aren't real) and the
    // generated bundle itself.
    else if (
      /\.(svelte|ts|js)$/.test(entry) &&
      !/\.(test|spec)\.(ts|js)$/.test(entry) &&
      entry !== 'offline-bundle.ts' &&
      entry !== 'icon-names.ts' &&
      !entry.startsWith('set-categories-')
    ) {
      acc.push(p);
    }
  }
  return acc;
}

// 1. Collect every referenced "prefix:name" across the source.
const used = new Set();
for (const file of walk(SRC)) {
  const text = readFileSync(file, 'utf8');
  for (const m of text.matchAll(ICON_RE)) used.add(m[0]);
}

// 1b. Data-only references: backend testdata fixtures, DB icon seeds and the
//     keep-list. A missing source is a hard failure, not a silently smaller
//     bundle.
function walkTestdata(dir, acc = []) {
  for (const entry of readdirSync(dir)) {
    const p = join(dir, entry);
    if (!statSync(p).isDirectory()) continue;
    if (entry === 'testdata') {
      for (const f of readdirSync(p)) if (f.endsWith('.json')) acc.push(join(p, f));
    } else {
      walkTestdata(p, acc);
    }
  }
  return acc;
}
for (const required of [BACKEND_INTERNAL, ...SEEDS_DIRS, DISCOVERY_DIR, KEEP_LIST]) {
  if (!existsSync(required)) {
    console.error(`✗ icon data source missing: ${required}`);
    process.exit(1);
  }
}
const dataFiles = [
  ...walkTestdata(BACKEND_INTERNAL),
  ...SEEDS_DIRS.flatMap((dir) =>
    readdirSync(dir)
      .filter((f) => (f.endsWith('.go') && !f.endsWith('_test.go')) || f.endsWith('.json'))
      .map((f) => join(dir, f)),
  ),
  // Discovery hands icon names (detectors, SNMP/SSDP/mDNS suggestions) to the tiles it proposes.
  ...readdirSync(DISCOVERY_DIR)
    .filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'))
    .map((f) => join(DISCOVERY_DIR, f)),
];
for (const file of dataFiles) {
  const text = readFileSync(file, 'utf8');
  for (const m of text.matchAll(ICON_RE)) used.add(m[0]);
}
for (const raw of readFileSync(KEEP_LIST, 'utf8').split('\n')) {
  const line = raw.replace(/#.*/, '').trim();
  if (!line) continue;
  const m = line.match(ICON_RE);
  if (!m || m[0] !== line) {
    console.error(`✗ icon-keep.txt: not a "prefix:name" icon (${PREFIXES.join('/')}): ${line}`);
    process.exit(1);
  }
  used.add(line);
}

// 2. Resolve each against the full collection data, extracting just what's used.
const collections = {};
for (const prefix of NAME_PREFIXES) {
  collections[prefix] = require(`@iconify-json/${prefix}/icons.json`);
}

const bundles = {}; // prefix -> IconifyJSON { prefix, icons }
const missing = [];
for (const ref of [...used].sort()) {
  const [prefix, name] = ref.split(':');
  const data = getIconData(collections[prefix], name);
  if (!data) {
    missing.push(ref);
    continue;
  }
  (bundles[prefix] ??= { prefix, icons: {} }).icons[name] = data;
}

const ordered = PREFIXES.filter((p) => bundles[p]).map((p) => bundles[p]);
const total = ordered.reduce((n, b) => n + Object.keys(b.icons).length, 0);

// 3. Emit the registration module. @ts-nocheck keeps the big generated literal
//    out of svelte-check.
const out = `// @ts-nocheck
// AUTO-GENERATED by scripts/generate-icon-bundle.mjs — DO NOT EDIT.
// Iconify data for every icon HOPS's own screens reference, registered so they draw at once. Every
// other built-in icon is sent by HOPS itself ($lib/icons/hopsIcons.ts). Regenerate: npm run icons:bundle
import { addCollection } from '@iconify/svelte';

const collections = ${JSON.stringify(ordered)};

for (const collection of collections) {
\taddCollection(collection);
}
`;

// 3b. The names-only list, per prefix, as newline-joined strings (far smaller than a JSON
//     array of "prefix:name"):
//       suggest — every visible icon: what the type-ahead offers;
//       other   — aliases and hidden (deprecated) icons: not offered, but still real names the
//                 Iconify API serves, so a typed or stored one is "known" and may be previewed.
const nameLists = {};
let nameTotal = 0;
for (const prefix of NAME_PREFIXES) {
  const c = collections[prefix];
  const suggest = [];
  const other = [];
  for (const [name, data] of Object.entries(c.icons || {})) (data.hidden ? other : suggest).push(name);
  for (const name of Object.keys(c.aliases || {})) other.push(name);
  if (suggest.length === 0) {
    console.error(`✗ @iconify-json/${prefix} has no icon names — refusing to write an empty names list`);
    process.exit(1);
  }
  nameLists[prefix] = { suggest: suggest.sort().join('\n'), other: other.sort().join('\n') };
  nameTotal += suggest.length + other.length;
}
const namesOut = `// @ts-nocheck
// AUTO-GENERATED by scripts/generate-icon-bundle.mjs — DO NOT EDIT.
// The name of every icon in the full ${NAME_PREFIXES.join(', ')} collections (names only, no
// SVG data), newline-joined per prefix: \`suggest\` (visible icons) and \`other\` (aliases,
// hidden icons). Imported only by $lib/icons/iconNames.ts with a
// dynamic import(), so it is its own chunk, loaded when the icon editor opens.
export const ICON_NAME_LISTS = ${JSON.stringify(nameLists)};
`;

const serverNames = NAME_PREFIXES.flatMap((prefix) =>
  [nameLists[prefix].suggest, nameLists[prefix].other].flatMap((l) => l.split('\n')).filter(Boolean).map((n) => `${prefix}:${n}`)
).sort().join('\n') + '\n';

// 3c. Every set as the server keeps it: HOPS's icon pack of the package's icons.json (aliases
//     resolved to their icon; a chain that ends nowhere is dropped and said).
const serverSets = SERVER_PREFIXES.map((prefix) => ({
  prefix,
  path: join(SERVER_SETS_DIR, `${prefix}.pack`),
  set: collections[prefix],
}));
const setSame = (s) => existsSync(s.path) && packMatches(readFileSync(s.path), s.set);
// Files of the old whole-set format (Task 144's <prefix>.json.gz): none may be left beside the packs. The sets'
// own categories (categories.txt.gz, written beside them) are not one.
const oldSetFiles = existsSync(SERVER_SETS_DIR)
  ? readdirSync(SERVER_SETS_DIR).map((f) => join(SERVER_SETS_DIR, f)).filter((f) => !f.endsWith('.pack') && f !== SERVER_CATEGORIES_OUT)
  : [];

// 3c2. How many icons are built in, for the words that count them (Help, About, and the docs, whose
//      "About n" a test compares with these): one source, so the counts can't drift apart.
const DASHBOARD_ICONS_DIR = join(BACKEND_INTERNAL, 'assets', 'dashboard-icons');
const dashboardCount = readdirSync(DASHBOARD_ICONS_DIR).filter((f) => f.endsWith('.svg') || f.endsWith('.svg.gz')).length;
if (dashboardCount === 0) {
  console.error(`✗ no Dashboard Icons in ${DASHBOARD_ICONS_DIR} — refusing to count 0`);
  process.exit(1);
}
const visibleOf = (prefix) => Object.values(collections[prefix].icons).filter((d) => !d.hidden).length;
const counts = {
  dashboard: dashboardCount,
  mdi: visibleOf('mdi'),
  simpleIcons: visibleOf('simple-icons'),
  fontAwesome: FA_PREFIXES.reduce((n, p) => n + visibleOf(p), 0),
  iconoir: visibleOf(ICONOIR_PREFIX),
};
counts.total = counts.dashboard + counts.mdi + counts.simpleIcons + counts.fontAwesome + counts.iconoir;
const COUNTS_OUT = join(OUT_DIR, 'builtInCounts.ts');
const countsOut = `// AUTO-GENERATED by scripts/generate-icon-bundle.mjs — DO NOT EDIT.
// How many icons are built into HOPS, counted from the sets themselves (visible icons; Dashboard
// Icons' files). The words that count them read these ($lib/icons/iconCountWords.ts).
export const BUILT_IN_COUNTS = ${JSON.stringify(counts)} as const;
`;

// 3d. Each set's categories are checked: every name a visible icon of the set (an unknown one fails the build,
//     never a category quietly holding nothing), and no set without any.
for (const { prefixes } of SET_CATEGORY_OUT) {
  for (const prefix of prefixes) {
    const meta = require(`@iconify-json/${prefix}/metadata.json`);
    const cats = meta.categories ?? {};
    const out = {};
    for (const name of Object.keys(cats).sort()) {
      const icons = [...new Set(cats[name])].sort();
      const bad = icons.filter((n) => !collections[prefix].icons?.[n] || collections[prefix].icons[n].hidden);
      if (bad.length) {
        console.error(`✗ @iconify-json/${prefix} metadata: category "${name}" names icons the set doesn't show: ${bad.join(', ')}`);
        process.exit(1);
      }
      if (icons.length) out[name] = icons.join('\n');
    }
    if (Object.keys(out).length === 0) {
      console.error(`✗ @iconify-json/${prefix} has no categories — refusing to write an empty category list`);
      process.exit(1);
    }
  }
}

// 3e. The same categories for the server: one line per categorised icon (every set that has categories).
const serverCategories = (() => {
  const byIcon = new Map();
  for (const { prefixes } of SET_CATEGORY_OUT) {
    for (const prefix of prefixes) {
      const cats = require(`@iconify-json/${prefix}/metadata.json`).categories ?? {};
      for (const name of Object.keys(cats).sort()) {
        for (const icon of new Set(cats[name])) {
          const key = `${prefix}:${icon}`;
          if (!byIcon.has(key)) byIcon.set(key, []);
          byIcon.get(key).push(name);
        }
      }
    }
  }
  if (byIcon.size === 0) {
    console.error('✗ no set categories at all — refusing to write an empty category list for the server');
    process.exit(1);
  }
  return [...byIcon.keys()].sort().map((k) => [k, ...byIcon.get(k)].join('\t')).join('\n') + '\n';
})();

const isCheck = process.argv.includes('--check');

if (isCheck) {
  // Fail only on staleness — a developer added/removed an icon without
  // regenerating. `missing` (icons upstream removed from the data packages, so
  // unbundleable) is a warning, not a failure: it can't be fixed by
  // regenerating and would otherwise wedge CI on pre-existing dead refs.
  const stale = !existsSync(OUT) || readFileSync(OUT, 'utf8') !== out;
  const namesStale = !existsSync(NAMES_OUT) || readFileSync(NAMES_OUT, 'utf8') !== namesOut;
  if (namesStale) {
    console.error('✗ icon-names.ts is out of date — run: npm run icons:bundle');
    process.exit(1);
  }
  const oldCats = OLD_SET_CATEGORY_FILES.filter((f) => existsSync(f));
  if (oldCats.length) {
    console.error(`✗ the browser's old set-category copies are left: ${oldCats.join(', ')} — run: npm run icons:bundle`);
    process.exit(1);
  }
  if (!existsSync(SERVER_CATEGORIES_OUT) || gunzipSync(readFileSync(SERVER_CATEGORIES_OUT)).toString('utf8') !== serverCategories) {
    console.error('✗ backend/internal/iconsets/sets/categories.txt.gz is out of date — run: npm run icons:bundle');
    process.exit(1);
  }
  const serverStale = !existsSync(SERVER_NAMES_OUT) || gunzipSync(readFileSync(SERVER_NAMES_OUT)).toString('utf8') !== serverNames;
  if (serverStale) {
    console.error('✗ backend/internal/iconnames/names.txt.gz is out of date — run: npm run icons:bundle');
    process.exit(1);
  }
  if (!existsSync(COUNTS_OUT) || readFileSync(COUNTS_OUT, 'utf8') !== countsOut) {
    console.error('✗ src/lib/icons/builtInCounts.ts is out of date — run: npm run icons:bundle');
    process.exit(1);
  }
  if (oldSetFiles.length) {
    console.error(`✗ old icon set files left beside the packs: ${oldSetFiles.join(', ')} — run: npm run icons:bundle`);
    process.exit(1);
  }
  const setsStale = serverSets.filter((s) => !setSame(s));
  if (setsStale.length) {
    console.error(`✗ ${setsStale.map((s) => s.path).join(', ')} out of date — run: npm run icons:bundle`);
    process.exit(1);
  }
  if (missing.length) {
    console.warn(`⚠ ${missing.length} referenced icon(s) absent from the data packages (they draw HOPS's plain icon): ${missing.join(', ')}`);
  }
  if (stale) {
    console.error('✗ offline-bundle.ts is out of date — run: npm run icons:bundle');
    process.exit(1);
  }
  console.log(`✓ offline icon bundle up to date (${total} icons)`);
} else {
  if (!existsSync(OUT_DIR)) mkdirSync(OUT_DIR, { recursive: true });
  writeFileSync(OUT, out);
  writeFileSync(NAMES_OUT, namesOut);
  for (const f of OLD_SET_CATEGORY_FILES) if (existsSync(f)) unlinkSync(f);
  // Rewritten only when the names changed, so a build never touches it needlessly.
  const serverSame = existsSync(SERVER_NAMES_OUT) && gunzipSync(readFileSync(SERVER_NAMES_OUT)).toString('utf8') === serverNames;
  if (!serverSame) {
    mkdirSync(dirname(SERVER_NAMES_OUT), { recursive: true });
    writeFileSync(SERVER_NAMES_OUT, gzipSync(Buffer.from(serverNames, 'utf8'), { level: 9 }));
    console.log(`✓ wrote ${SERVER_NAMES_OUT}`);
  }
  writeFileSync(COUNTS_OUT, countsOut);
  if (!existsSync(SERVER_CATEGORIES_OUT) || gunzipSync(readFileSync(SERVER_CATEGORIES_OUT)).toString('utf8') !== serverCategories) {
    mkdirSync(dirname(SERVER_CATEGORIES_OUT), { recursive: true });
    writeFileSync(SERVER_CATEGORIES_OUT, gzipSync(Buffer.from(serverCategories, 'utf8'), { level: 9 }));
    console.log(`✓ wrote ${SERVER_CATEGORIES_OUT}`);
  }
  for (const f of oldSetFiles) {
    unlinkSync(f);
    console.log(`✓ removed ${f} (the old whole-set format)`);
  }
  for (const set of serverSets) {
    if (setSame(set)) continue;
    const { pack, dropped } = buildPack(set.set);
    if (dropped.length) console.warn(`⚠ ${set.prefix}: ${dropped.length} alias(es) whose chain ends nowhere were left out: ${dropped.join(', ')}`);
    mkdirSync(dirname(set.path), { recursive: true });
    writeFileSync(set.path, pack);
    console.log(`✓ wrote ${set.path} (${pack.length} bytes)`);
  }
  console.log(`✓ wrote ${NAMES_OUT} (${nameTotal} names)`);
  console.log(`✓ wrote ${OUT} (${total} icons across ${ordered.length} collections)`);
  if (missing.length) console.warn(`⚠ ${missing.length} unresolved (they draw HOPS's plain icon): ${missing.join(', ')}`);
}
