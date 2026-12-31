// @ts-nocheck: a plain build script (node), type-checked by its tests, not by svelte-check.
// The one-off refresh of the Time zone map's zone shapes (Task 176). Run BY HAND, never by CI or a
// normal build: it is the only step that downloads anything.
//
//   cd frontend/scripts/zone-map && npm ci      # once: installs the pinned tools, here only
//   node refresh-zone-shapes.mjs
//
// Its two tools have their own package.json and lock in this folder, so normal HOPS builds (npm ci in
// frontend/) never install them or their packages; only someone refreshing the map does:
//   - mapshaper 0.7.101 (exact), which merges, thins and cuts the shapes;
//   - world-atlas 2.0.2 (exact), for Natural Earth 1:50m land (public domain): Antarctica's land that no
//     zone covers (Marie Byrd Land) is taken from it, as the zone source has no shape there.
//
// What it does, in order (each failure is said, exits non-zero and writes nothing):
//   1. Removes HOPS's old copy (zone-shapes-<release>.json) first, so a refresh that fails leaves no
//      old copy passing as new (the generator then says it is missing; `git checkout` brings it back).
//   2. Downloads timezone-boundary-builder's fullest edition (every zone of the tz database kept
//      separate; NOT "with-oceans": a click on the sea stays open sea) into frontend/.zone-shapes-download
//      (git-ignored), and checks its SHA-256 against SOURCE_SHA256. A copy already there with the right
//      checksum is the same file, so it is used as it is.
//   3. Names each shape by the zone HOPS lists (tzdata's zone1970.tab): a zone in the list keeps its name;
//      any other follows tzdata's own links in `backward` (Europe/Amsterdam → Europe/Brussels) until it
//      reaches one. A shape whose name reaches no listed zone is refused, by name ("unrecognised"),
//      except the ones in NO_ZONE_LAND, each with its reason: their land is kept and drawn as land with
//      no time zone (named NO_ZONE).
//   4. Takes Natural Earth's land south of 60°S, cuts away every zone's area, and keeps what is left
//      (bigger than UNZONED_MIN_KM2) as land with no time zone, with NO_ZONE_LAND's shapes (owner,
//      2026-11-26: "All of Antarctica's land is drawn, and every unclaimed part gives the true message").
//   5. Runs the pinned mapshaper: merges shapes that now share a name (-dissolve),
//      thins the borders with neighbouring zones still touching (mapshaper works on shared borders, so
//      no gaps and no overlaps), drops slivers too small to see at the map's size, and quantises.
//   6. Refuses a result with fewer than FEWEST_ZONES zones, then writes the committed copy
//      scripts/zone-map/zone-shapes-<release>.json (TopoJSON). Then run: npm run zonemap
//
// The shapes are © OpenStreetMap contributors, under the ODbL 1.0 (THIRD_PARTY_NOTICES.md).
import { createHash } from 'node:crypto';
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync, renameSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, join } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { inflateRawSync } from 'node:zlib';

const here = dirname(fileURLToPath(import.meta.url));
export const RELEASE = '2026f';
export const SOURCE_URL = `https://github.com/evansiroky/timezone-boundary-builder/releases/download/${RELEASE}/timezones.geojson.zip`;
/** The SHA-256 of that zip, recorded from its first download (2026-11-26, 52,008,272 bytes). */
export const SOURCE_SHA256 = '2d160501c844d382233f30b0cd0db2533fe17f93a118a3d38959fe73e3ac20c3';
export const DOWNLOAD_DIR = join(here, '..', '..', '.zone-shapes-download');
export const ZONES_SRC = join(here, 'zone1970.tab');
// HOPS's own copies of two tzdata 2026f files (public domain), exactly as in the official tarball
// https://data.iana.org/time-zones/releases/tzdata2026f.tar.gz (its `version` file says 2026f; SHA-256
// 01b4a91cec5167ed48c11e8ab78f2048cead78ce94b0cafcad0ae8c5a3044d3d). Update them and RELEASE together.
export const BACKWARD_SRC = join(here, 'backward');
export const OUT = join(here, `zone-shapes-${RELEASE}.json`);
/** A result with fewer zones than this is a broken run, never written (zone1970.tab has 312). */
export const FEWEST_ZONES = 280;

/**
 * Shapes the source has that are no zone in zone1970.tab and no link to one. Their land is kept, merged
 * into one shape named NO_ZONE, and drawn as land with no time zone: a click there says no time zone
 * covers it (owner, 2026-11-26).
 */
export const NO_ZONE_LAND = {
	'Etc/UTC': 'a sector of Antarctica, from 17°W to 5.5°W, that the source gives UTC; UTC is no place in zone1970.tab'
};
/** The name the land with no time zone carries through mapshaper and into HOPS's copy (no zone has it). */
export const NO_ZONE = 'no zone';

/**
 * mapshaper's steps, after the shapes are renamed. The map is 3600 × 2112 (tenths of a degree), so
 * detail finer than about a tenth of a degree can't be seen, and borders are thinned to that.
 */
export const SIMPLIFY_INTERVAL = 0.03;
export const SLIVER_AREA = 0.02;
export const MAPSHAPER_STEPS = [
	// The source draws a few zones over a larger one (Asia/Urumqi over part of Asia/Shanghai): the
	// smaller zone keeps the overlap, so neither is lost and every place has one zone. This comes before
	// the merge, which would otherwise give every overlap to the larger.
	'-clean overlap-rule=min-area',
	'-dissolve tzid',
	`-simplify planar interval=${SIMPLIFY_INTERVAL}`,
	`-filter-slivers min-area=${SLIVER_AREA} remove-empty`,
	'-clean'
];

/** zone1970.tab's zone names. */
export function tabZones(text) {
	const out = new Set();
	for (const line of text.split('\n')) {
		if (line === '' || line.startsWith('#')) continue;
		const zone = line.split('\t')[2];
		if (zone) out.add(zone);
	}
	return out;
}

/** tzdata's `backward` links: each old or merged name → the zone it is now. */
export function backwardLinks(text) {
	const links = new Map();
	for (const raw of text.split('\n')) {
		const cols = raw.replace(/#.*/, '').trim().split(/\s+/);
		if (cols[0] === 'Link' && cols.length >= 3) links.set(cols[2], cols[1]);
	}
	return links;
}

/**
 * The name HOPS gives each source shape: its own when zone1970.tab lists it, else the zone its tzdata
 * links lead to. `how` says which rule gave it ("listed", "linked: a → b → c", or "left out: why").
 * Names that reach no listed zone and aren't in NO_ZONE_LAND are `unrecognised`; those in it are `left`.
 */
export function renameZones(sourceNames, tab, links, leftOut = NO_ZONE_LAND) {
	const names = new Map();
	const unrecognised = [];
	const left = [];
	for (const name of sourceNames) {
		if (tab.has(name)) {
			names.set(name, { zone: name, how: 'listed' });
			continue;
		}
		if (Object.hasOwn(leftOut, name)) {
			left.push(name);
			continue;
		}
		const path = [name];
		let z = name;
		while (!tab.has(z) && links.has(z) && path.length < 10) {
			z = links.get(z);
			path.push(z);
		}
		if (tab.has(z)) names.set(name, { zone: z, how: `linked: ${path.join(' → ')}` });
		else unrecognised.push(name);
	}
	return { names, unrecognised, left };
}

/** The one file inside a .zip (the source zip holds just one), unpacked. */
export function unzipOne(buf) {
	// The end of central directory record: its signature, searched for from the end.
	let eocd = -1;
	for (let i = buf.length - 22; i >= Math.max(0, buf.length - 65_557); i--) {
		if (buf.readUInt32LE(i) === 0x06054b50) {
			eocd = i;
			break;
		}
	}
	if (eocd < 0) throw new Error('the download is not a zip file');
	if (buf.readUInt16LE(eocd + 10) !== 1) throw new Error(`the zip holds ${buf.readUInt16LE(eocd + 10)} files, not 1`);
	const cd = buf.readUInt32LE(eocd + 16);
	if (buf.readUInt32LE(cd) !== 0x02014b50) throw new Error('the zip is damaged (its directory)');
	const method = buf.readUInt16LE(cd + 10);
	const packedSize = buf.readUInt32LE(cd + 20);
	const size = buf.readUInt32LE(cd + 24);
	const nameLen = buf.readUInt16LE(cd + 28);
	const name = buf.toString('utf8', cd + 46, cd + 46 + nameLen);
	const local = buf.readUInt32LE(cd + 42);
	if (buf.readUInt32LE(local) !== 0x04034b50) throw new Error('the zip is damaged (its entry)');
	const start = local + 30 + buf.readUInt16LE(local + 26) + buf.readUInt16LE(local + 28);
	const packed = buf.subarray(start, start + packedSize);
	const data = method === 0 ? packed : method === 8 ? inflateRawSync(packed) : null;
	if (!data) throw new Error(`the zip uses a packing this script can't read (method ${method})`);
	if (data.length !== size) throw new Error(`the zip's ${name} unpacked to ${data.length} bytes, not ${size}`);
	return { name, data };
}

export const sha256 = (buf) => createHash('sha256').update(buf).digest('hex');

/** Checks a download against the recorded checksum; throws, saying both, when it differs. */
export function checkDownload(buf, want = SOURCE_SHA256) {
	const got = sha256(buf);
	if (got !== want) throw new Error(`the download's SHA-256 is ${got}, not the recorded ${want}: refusing to use it`);
	return got;
}

/** Refuses a result with too few zones (a run that went wrong partway), saying the count. */
export function checkZoneCount(topo, fewest = FEWEST_ZONES) {
	const geoms = Object.values(topo?.objects ?? {})[0]?.geometries ?? [];
	const named = geoms.filter((g) => g.type && g.properties?.tzid && g.properties.tzid !== NO_ZONE);
	if (named.length < fewest) throw new Error(`only ${named.length} zones came out, not the ${fewest} or more there should be: refusing to write them`);
	return named.length;
}

export const MAPSHAPER_MISSING = "couldn't run: mapshaper isn't installed; run npm ci in frontend/scripts/zone-map";
export const LAND_MISSING = "couldn't run: world-atlas (Natural Earth's land) isn't installed; run npm ci in frontend/scripts/zone-map";
/** Natural Earth's land, at 1:50m: its coast is drawn to about a tenth of a degree, as the map and the thinned
 *  zone borders are (1:110m is drawn to about half a degree, coarser than the map, so it would leave or cover
 *  more of the zones' own coast). */
export const LAND_SRC = join(here, 'node_modules', 'world-atlas', 'land-50m.json');
export const WORLD_ATLAS_VERSION = '2.0.2';
/** Land left over smaller than this (km²) is a sliver along a zone's coast, not an island: about one tenth of a
 *  degree square at 75°S, too small to see on the map. */
export const UNZONED_MIN_KM2 = 30;

/** Natural Earth's land (TopoJSON text), from this folder's own install; a plain "how to install it" when missing. */
export function readLand(read = () => readFileSync(LAND_SRC, 'utf8')) {
	let text;
	try {
		text = read();
	} catch {
		throw new Error(LAND_MISSING);
	}
	if (!text) throw new Error(LAND_MISSING);
	return text;
}

/** The smallest box round a GeoJSON geometry: [west, south, east, north]. */
export function geoBox(geometry) {
	let w = Infinity, s = Infinity, e = -Infinity, n = -Infinity;
	const walk = (c) => {
		if (typeof c[0] === 'number') {
			if (c[0] < w) w = c[0];
			if (c[0] > e) e = c[0];
			if (c[1] < s) s = c[1];
			if (c[1] > n) n = c[1];
		} else for (const x of c) walk(x);
	};
	walk(geometry?.coordinates ?? []);
	return [w, s, e, n];
}

/**
 * Antarctica's land that no zone covers: Natural Earth's land south of 60°S with every zone's area that
 * reaches there cut away, pieces smaller than UNZONED_MIN_KM2 dropped, each named NO_ZONE. Refuses when
 * nothing is left (Marie Byrd Land is always there: none means a step went wrong).
 */
export async function unzonedAntarctica(mapshaper, zoneFeatures, landText) {
	const south = zoneFeatures.filter((f) => geoBox(f.geometry)[1] < -60);
	let out;
	try {
		out = await mapshaper.applyCommands(
			`-i land.json -clip bbox=-180,-90,180,-60 -erase zones.json -explode -filter 'this.area > ${UNZONED_MIN_KM2 * 1e6}' -o rest.json format=geojson`,
			{ 'land.json': landText, 'zones.json': { type: 'FeatureCollection', features: south } }
		);
	} catch (e) {
		throw new Error(`mapshaper failed cutting the zones out of Antarctica's land: ${e instanceof Error ? e.message : e}`);
	}
	// Land has no properties, so mapshaper writes the pieces as a GeometryCollection (else as features).
	const parsed = JSON.parse(String(out['rest.json']));
	const rest = parsed.features ? parsed.features.map((f) => f.geometry) : (parsed.geometries ?? []);
	if (!rest.length) throw new Error("no land of Antarctica came out outside every zone (Marie Byrd Land should): refusing to write");
	return rest.map((geometry) => ({ type: 'Feature', properties: { tzid: NO_ZONE }, geometry }));
}

/**
 * A package from this folder's own install, found by name only when the refresh runs. The name is never
 * written as a quoted import: vitest resolves those when it loads the map's tests, and normal builds and CI
 * never install this folder (owner, 2026-11-26), so the tests must load without it.
 */
export async function importInstalled(name, from = here) {
	const path = createRequire(join(from, 'package.json')).resolve(name);
	return import(pathToFileURL(path).href);
}

/** The pinned mapshaper, from this folder's own install; a plain "how to install it" when it isn't there. */
export async function loadMapshaper(load = () => importInstalled('mapshaper')) {
	try {
		const m = await load();
		const ms = m?.default ?? m;
		if (typeof ms?.applyCommands !== 'function') throw new Error('not mapshaper');
		return ms;
	} catch {
		throw new Error(MAPSHAPER_MISSING);
	}
}

async function download() {
	mkdirSync(DOWNLOAD_DIR, { recursive: true });
	const zip = join(DOWNLOAD_DIR, 'timezones.geojson.zip');
	if (existsSync(zip)) {
		const buf = readFileSync(zip);
		if (sha256(buf) === SOURCE_SHA256) {
			console.log(`  using the copy already downloaded (${zip}), SHA-256 ${SOURCE_SHA256}`);
			return buf;
		}
		// A copy that differs is moved out of the way before the new download, never used.
		rmSync(zip);
	}
	console.log(`  downloading ${SOURCE_URL}`);
	let res;
	try {
		res = await fetch(SOURCE_URL);
	} catch (e) {
		throw new Error(`couldn't reach github.com to download the zone shapes: ${e instanceof Error ? e.message : e}`);
	}
	if (!res.ok) throw new Error(`the download of the zone shapes failed: github.com answered ${res.status} ${res.statusText}`);
	const buf = Buffer.from(await res.arrayBuffer());
	const sum = checkDownload(buf);
	writeFileSync(zip, buf);
	console.log(`  downloaded ${buf.length} bytes, SHA-256 ${sum} (as recorded)`);
	return buf;
}

async function main() {
	// Checked first, before anything is removed or downloaded.
	const mapshaper = await loadMapshaper();
	const landText = readLand();
	// A half-written copy left by a refresh that crashed goes too.
	if (existsSync(`${OUT}.part`)) rmSync(`${OUT}.part`);
	if (existsSync(OUT)) {
		rmSync(OUT);
		console.log(`  removed the old copy first: ${OUT} (git checkout brings it back if this refresh fails)`);
	}
	const zonesText = readFileSync(ZONES_SRC, 'utf8');
	const backwardText = readFileSync(BACKWARD_SRC, 'utf8');
	const tab = tabZones(zonesText);
	const links = backwardLinks(backwardText);

	const { name, data } = unzipOne(await download());
	console.log(`  read ${name} (${data.length} bytes)`);
	const geo = JSON.parse(data.toString('utf8'));
	if (!Array.isArray(geo.features) || geo.features.length === 0) throw new Error(`${name} holds no zone shapes`);
	const { names, unrecognised, left } = renameZones(
		geo.features.map((f) => f.properties?.tzid),
		tab,
		links
	);
	if (unrecognised.length) throw new Error(`unrecognised zones in the source (in neither zone1970.tab nor linked to it by backward): ${unrecognised.join(', ')}`);
	for (const z of left) console.log(`  land with no time zone, from ${z}: ${NO_ZONE_LAND[z]}`);
	const unzoned = new Set(left);
	geo.features = geo.features.filter((f) => names.has(f.properties.tzid) || unzoned.has(f.properties.tzid));
	let renamed = 0;
	for (const f of geo.features) {
		const n = names.get(f.properties.tzid);
		if (!n) {
			f.properties = { tzid: NO_ZONE };
			continue;
		}
		if (n.zone !== f.properties.tzid) renamed++;
		f.properties = { tzid: n.zone };
	}
	console.log(`  ${geo.features.length} source shapes; ${renamed} renamed by tzdata's links`);
	const ice = await unzonedAntarctica(mapshaper, geo.features.filter((f) => f.properties.tzid !== NO_ZONE), landText);
	console.log(`  ${ice.length} pieces of Antarctica's land outside every zone, from Natural Earth 1:50m (world-atlas ${WORLD_ATLAS_VERSION})`);
	geo.features.push(...ice);

	let out;
	try {
		out = await mapshaper.applyCommands(`-i zones.json ${MAPSHAPER_STEPS.join(' ')} -o zones.topojson format=topojson quantization=100000`, {
			'zones.json': geo
		});
	} catch (e) {
		throw new Error(`mapshaper failed: ${e instanceof Error ? e.message : e}`);
	}
	const text = out['zones.topojson'];
	const topo = JSON.parse(typeof text === 'string' ? text : Buffer.from(text).toString('utf8'));
	const count = checkZoneCount(topo);
	topo.source = `timezone-boundary-builder ${RELEASE} timezones.geojson.zip (SHA-256 ${SOURCE_SHA256}), © OpenStreetMap contributors, ODbL 1.0; renamed to tzdata ${RELEASE} zone1970.tab by its backward links; Antarctica's land with no time zone: Natural Earth 1:50m land (public domain), from world-atlas ${WORLD_ATLAS_VERSION}`;
	const tmp = `${OUT}.part`;
	writeFileSync(tmp, `${JSON.stringify(topo)}\n`);
	renameSync(tmp, OUT);
	const land = topo.objects?.zones?.geometries?.some((g) => g.properties?.tzid === NO_ZONE) ? ', and the land with no time zone' : '';
	console.log(`✓ wrote ${OUT}: ${count} zones${land}. Now run: npm run zonemap`);
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
	main().catch((e) => {
		console.error(`✗ couldn't refresh the time zone shapes: ${e instanceof Error ? e.message : e}`);
		process.exit(1);
	});
}
