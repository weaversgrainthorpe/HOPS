// @ts-nocheck: a plain build script (node), type-checked by its tests, not by svelte-check.
// The one-off refresh of the Time zone map's zone shapes (Task 176). Run BY HAND, never by CI or a
// normal build: it is the only step that downloads anything.
//
//   node scripts/zone-map/refresh-zone-shapes.mjs     (from frontend/)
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
//      except the ones in LEFT_OUT, each with its reason.
//   4. Runs the pinned mapshaper (a devDependency): merges shapes that now share a name (-dissolve),
//      thins the borders with neighbouring zones still touching (mapshaper works on shared borders, so
//      no gaps and no overlaps), drops slivers too small to see at the map's size, and quantises.
//   5. Refuses a result with fewer than FEWEST_ZONES zones, then writes the committed copy
//      scripts/zone-map/zone-shapes-<release>.json (TopoJSON). Then run: npm run zonemap
//
// The shapes are © OpenStreetMap contributors, under the ODbL 1.0 (THIRD_PARTY_NOTICES.md).
import { createHash } from 'node:crypto';
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync, renameSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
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
 * Shapes the source has that are no zone in zone1970.tab and no link to one, left out on purpose. Their
 * land has no zone shape on the map: a click there picks the nearest dot, as on the sea.
 */
export const LEFT_OUT = {
	'Etc/UTC': 'the part of Antarctica no country claims (Marie Byrd Land); it keeps UTC, which is no place in zone1970.tab'
};

/**
 * mapshaper's steps, after the shapes are renamed. The map is 3600 × 1640 (tenths of a degree), so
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
 * Names that reach no listed zone and aren't in LEFT_OUT are `unrecognised`.
 */
export function renameZones(sourceNames, tab, links, leftOut = LEFT_OUT) {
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
	const named = geoms.filter((g) => g.type && g.type !== null && g.properties?.tzid);
	if (named.length < fewest) throw new Error(`only ${named.length} zones came out, not the ${fewest} or more there should be: refusing to write them`);
	return named.length;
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
	for (const z of left) console.log(`  left out ${z}: ${LEFT_OUT[z]}`);
	geo.features = geo.features.filter((f) => names.has(f.properties.tzid));
	let renamed = 0;
	for (const f of geo.features) {
		const n = names.get(f.properties.tzid);
		if (n.zone !== f.properties.tzid) renamed++;
		f.properties = { tzid: n.zone };
	}
	console.log(`  ${geo.features.length} source shapes; ${renamed} renamed by tzdata's links`);

	let mapshaper;
	try {
		mapshaper = (await import('mapshaper')).default;
	} catch (e) {
		throw new Error(`couldn't load mapshaper (run npm ci in frontend/): ${e instanceof Error ? e.message : e}`);
	}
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
	topo.source = `timezone-boundary-builder ${RELEASE} timezones.geojson.zip (SHA-256 ${SOURCE_SHA256}), © OpenStreetMap contributors, ODbL 1.0; renamed to tzdata ${RELEASE} zone1970.tab by its backward links`;
	const tmp = `${OUT}.part`;
	writeFileSync(tmp, `${JSON.stringify(topo)}\n`);
	renameSync(tmp, OUT);
	console.log(`✓ wrote ${OUT}: ${count} zones. Now run: npm run zonemap`);
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
	main().catch((e) => {
		console.error(`✗ couldn't refresh the time zone shapes: ${e instanceof Error ? e.message : e}`);
		process.exit(1);
	});
}
