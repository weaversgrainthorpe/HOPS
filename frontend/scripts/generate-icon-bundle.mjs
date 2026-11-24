// Generate an OFFLINE Iconify bundle for HOPS.
//
// Why: @iconify/svelte fetches icon data from api.iconify.design at runtime for
// any icon it doesn't already have. HOPS uses Iconify for its own UI chrome
// (mdi:* — cog, search, arrows…) and for the brand logos it suggests for known
// services (simple-icons:*). Left as-is, the UI wouldn't render offline and
// would call an external host — breaking the "fully offline-capable, no
// external CDN" tenet (TENETS.md #10).
//
// This script scans the source for every `mdi:` / `simple-icons:` name actually
// referenced — plus icons referenced only by DATA (see "Data sources" below) —
// extracts just those icons from the full @iconify-json data
// packages (devDependencies — never shipped), and writes a small module that
// registers them via addCollection(). Only the used icons are embedded, so the
// bundle stays tiny (~100 KB) instead of pulling the full 7.6 MB collections.
//
// Arbitrary Iconify names a user types by hand that aren't in this set still
// fall back to the API — the one documented online-only nicety.
//
// Data sources (icons that appear in no frontend source file but that stored
// content uses, so an offline host must still render them):
//   - backend/internal/**/testdata/*.json — fixtures, incl. the v3 Showcase
//     export (TestImport_V3Showcase asserts every icon in it is bundled);
//   - backend/internal/database/*.go     — the DB icon seeds (icon_seeds.go);
//   - backend/internal/discovery/*.go    — icon names discovery suggests for tiles;
//   - backend/internal/database/*.json   — the fresh-install Sample (sample.json);
//   - scripts/icon-keep.txt              — an explicit keep-list, one
//     `prefix:name` per line (`#` starts a comment). Add an icon there when
//     it must stay bundled but nothing above references it (e.g. a very common
//     user-chosen icon such as mdi:home). Never rely on a code comment to keep
//     an icon in the bundle.
//
// Usage:
//   node scripts/generate-icon-bundle.mjs           # (re)write the bundle
//   node scripts/generate-icon-bundle.mjs --check    # fail if stale/unresolved (CI)

import { readFileSync, writeFileSync, readdirSync, statSync, existsSync, mkdirSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';
import { gzipSync, gunzipSync } from 'node:zlib';
import { getIconData } from '@iconify/utils';

const require = createRequire(import.meta.url);
const here = dirname(fileURLToPath(import.meta.url));
const SRC = join(here, '..', 'src');
const BACKEND_INTERNAL = join(here, '..', '..', 'backend', 'internal');
const SEEDS_DIR = join(BACKEND_INTERNAL, 'database');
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
// Font Awesome Free (Task 144): every icon of its three sets is built into HOPS, but not into the page.
// The server keeps each set whole (backend/internal/fontawesome/sets/<prefix>.json.gz, embedded) and
// serves the icons a page asks for (GET /api/icons/iconify/<prefix>.json?icons=…); the page reaches
// them through $lib/icons/fontAwesome.ts, so the first page load carries none of them. Written only
// when the set changed (compared unzipped), and checked by --check.
const FA_SETS_DIR = join(BACKEND_INTERNAL, 'fontawesome', 'sets');

// Collections we embed. A new Iconify prefix used in the app must be added here
// (and its @iconify-json/<prefix> data package installed as a devDependency),
// otherwise its icons fall back to the runtime API.
const PREFIXES = ['mdi', 'simple-icons'];
// Served whole by the HOPS server (never bundled): their names go in the name lists too.
const FA_PREFIXES = ['fa6-solid', 'fa6-regular', 'fa6-brands'];
const NAME_PREFIXES = [...PREFIXES, ...FA_PREFIXES];
// Each set's own categories (Task 149), from the packages' metadata.json: names only (no SVGs), one
// module per Source (Material Design; Font Awesome's three styles together), each reached only by a
// dynamic import() in $lib/icons/setCategories.ts, so a module loads only when its Source is chosen
// in Built-in icons. Simple Icons has no categories, so it has none.
const SET_CATEGORY_OUT = [
  { file: join(OUT_DIR, 'set-categories-mdi.ts'), prefixes: ['mdi'] },
  { file: join(OUT_DIR, 'set-categories-fa.ts'), prefixes: FA_PREFIXES },
];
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
for (const required of [BACKEND_INTERNAL, SEEDS_DIR, DISCOVERY_DIR, KEEP_LIST]) {
  if (!existsSync(required)) {
    console.error(`✗ icon data source missing: ${required}`);
    process.exit(1);
  }
}
const dataFiles = [
  ...walkTestdata(BACKEND_INTERNAL),
  ...readdirSync(SEEDS_DIR)
    .filter((f) => (f.endsWith('.go') && !f.endsWith('_test.go')) || f.endsWith('.json'))
    .map((f) => join(SEEDS_DIR, f)),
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
// Offline Iconify data for every icon the app references, registered so the UI
// renders with no calls to api.iconify.design. Regenerate: npm run icons:bundle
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

// 3c. The Font Awesome sets as the server keeps them: the package's icons.json, unchanged.
const faSets = FA_PREFIXES.map((prefix) => ({
  prefix,
  path: join(FA_SETS_DIR, `${prefix}.json.gz`),
  text: readFileSync(require.resolve(`@iconify-json/${prefix}/icons.json`), 'utf8'),
}));
const faSame = (s) => existsSync(s.path) && gunzipSync(readFileSync(s.path)).toString('utf8') === s.text;

// 3d. Each set's categories: { prefix: { category: "name\nname…" } }, every name a visible icon of
//     the set (an unknown one fails the build, never a category quietly holding nothing).
const setCategoryOuts = SET_CATEGORY_OUT.map(({ file, prefixes }) => {
  const data = {};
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
    data[prefix] = out;
  }
  const text = `// @ts-nocheck
// AUTO-GENERATED by scripts/generate-icon-bundle.mjs — DO NOT EDIT.
// The ${prefixes.join(', ')} set's own categories (from its package's metadata.json): per set, each
// category's icon names (no SVG data), newline-joined. Imported only by $lib/icons/setCategories.ts
// with a dynamic import(), so it is its own chunk, loaded when its Source is chosen.
export const SET_CATEGORIES = ${JSON.stringify(data)};
`;
  return { file, text };
});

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
  const catsStale = setCategoryOuts.filter((o) => !existsSync(o.file) || readFileSync(o.file, 'utf8') !== o.text);
  if (catsStale.length) {
    console.error(`✗ ${catsStale.map((o) => o.file).join(', ')} out of date — run: npm run icons:bundle`);
    process.exit(1);
  }
  const serverStale = !existsSync(SERVER_NAMES_OUT) || gunzipSync(readFileSync(SERVER_NAMES_OUT)).toString('utf8') !== serverNames;
  if (serverStale) {
    console.error('✗ backend/internal/iconnames/names.txt.gz is out of date — run: npm run icons:bundle');
    process.exit(1);
  }
  const faStale = faSets.filter((s) => !faSame(s));
  if (faStale.length) {
    console.error(`✗ ${faStale.map((s) => s.path).join(', ')} out of date — run: npm run icons:bundle`);
    process.exit(1);
  }
  if (missing.length) {
    console.warn(`⚠ ${missing.length} referenced icon(s) absent from the data packages (fall back to runtime API): ${missing.join(', ')}`);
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
  for (const o of setCategoryOuts) writeFileSync(o.file, o.text);
  // Rewritten only when the names changed, so a build never touches it needlessly.
  const serverSame = existsSync(SERVER_NAMES_OUT) && gunzipSync(readFileSync(SERVER_NAMES_OUT)).toString('utf8') === serverNames;
  if (!serverSame) {
    mkdirSync(dirname(SERVER_NAMES_OUT), { recursive: true });
    writeFileSync(SERVER_NAMES_OUT, gzipSync(Buffer.from(serverNames, 'utf8'), { level: 9 }));
    console.log(`✓ wrote ${SERVER_NAMES_OUT}`);
  }
  for (const fa of faSets) {
    if (faSame(fa)) continue;
    mkdirSync(dirname(fa.path), { recursive: true });
    writeFileSync(fa.path, gzipSync(Buffer.from(fa.text, 'utf8'), { level: 9 }));
    console.log(`✓ wrote ${fa.path}`);
  }
  console.log(`✓ wrote ${NAMES_OUT} (${nameTotal} names)`);
  console.log(`✓ wrote ${OUT} (${total} icons across ${ordered.length} collections)`);
  if (missing.length) console.warn(`⚠ ${missing.length} unresolved, left to runtime API: ${missing.join(', ')}`);
}
