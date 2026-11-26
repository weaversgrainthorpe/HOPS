// @ts-nocheck: a plain build script (node), type-checked by its tests, not by svelte-check.
// Builds the world map of Settings › Global settings › Time zone (Task 175): the land as ONE compact SVG
// path, and every time zone's main city with its place on that map. Both are built here, at build
// time, from copies already inside HOPS's tree; the page only draws them, and nothing is fetched from
// outside HOPS, ever.
//
// Inputs:
//   - the land: Natural Earth 1:110m (public domain), as the `land-110m.json` of the world-atlas
//     package (ISC), pinned in package.json (a devDependency: the built page never touches it);
//   - the cities: HOPS's own copy of tzdata's zone1970.tab (public domain), scripts/zone-map/zone1970.tab,
//     tzdata TZDATA_VERSION below. Update the copy and the version together.
//
// The map is plate carrée (longitude and latitude drawn straight), in tenths of a degree: x = 0 at
// 180°W to 3600 at 180°E, y = 0 at TOP_LAT down to HEIGHT at BOTTOM_LAT. Land south of BOTTOM_LAT is
// drawn along the bottom edge.
//
// Writes src/lib/settings/zoneMap/world-land.json and zone-cities.json. Commit both:
//   npm run zonemap          # (re)write them
//   npm run zonemap:check    # fail if out of date (CI runs it, and so does vitest: zoneMap.test.ts)
// --check exits 1 when a file is out of date, and 2 when it couldn't check (an input is missing).
import { readFileSync, writeFileSync, existsSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
export const LAND_SRC = join(here, '..', 'node_modules', 'world-atlas', 'land-110m.json');
export const ZONES_SRC = join(here, 'zone-map', 'zone1970.tab');
const OUT_DIR = join(here, '..', 'src', 'lib', 'settings', 'zoneMap');
export const TZDATA_VERSION = '2026f';
export const WORLD_ATLAS_VERSION = '2.0.2';

export const TOP_LAT = 84;
export const BOTTOM_LAT = -80;
export const WIDTH = 3600;
export const HEIGHT = (TOP_LAT - BOTTOM_LAT) * 10;

/** A longitude and latitude in degrees, as a point on the map (whole tenths of a degree). */
export function project(lon, lat) {
	const clamped = Math.min(TOP_LAT, Math.max(BOTTOM_LAT, lat));
	return [Math.round((lon + 180) * 10), Math.round((TOP_LAT - clamped) * 10)];
}

/** TopoJSON's arcs, decoded: each a list of [lon, lat]. */
export function decodeArcs(topo) {
	const t = topo.transform;
	if (!t || !Array.isArray(topo.arcs)) throw new Error('the land file is not quantised TopoJSON');
	const [sx, sy] = t.scale;
	const [tx, ty] = t.translate;
	return topo.arcs.map((arc) => {
		let x = 0;
		let y = 0;
		return arc.map(([dx, dy]) => {
			x += dx;
			y += dy;
			return [x * sx + tx, y * sy + ty];
		});
	});
}

/** One ring's points from its arc indexes (a negative index is that arc reversed, ~i). */
function ringPoints(arcs, indexes) {
	const pts = [];
	for (const i of indexes) {
		const arc = i >= 0 ? arcs[i] : arcs[~i].slice().reverse();
		// Each arc after the first starts where the last ended.
		pts.push(...(pts.length ? arc.slice(1) : arc));
	}
	return pts;
}

/** Every ring of the land (outer edges and lakes alike: drawn with the even-odd rule). */
export function landRings(topo) {
	const arcs = decodeArcs(topo);
	const land = topo.objects?.land;
	if (!land) throw new Error('the land file has no "land" object');
	const geoms = land.type === 'GeometryCollection' ? land.geometries : [land];
	const rings = [];
	for (const g of geoms) {
		const polys = g.type === 'Polygon' ? [g.arcs] : g.type === 'MultiPolygon' ? g.arcs : [];
		for (const poly of polys) for (const ring of poly) rings.push(ringPoints(arcs, ring));
	}
	return rings;
}

/**
 * A ring that crosses the 180° line (eastern Russia, Fiji) jumps from +180 to -180 in the data. Its
 * longitudes are unwrapped so it is drawn in one piece, past the map's edge, and drawn a second time a
 * whole turn over, so the part past one edge shows at the other (the map clips both). A ring that goes
 * all the way round (Antarctica, closed along the pole) is drawn as it is.
 */
export function unwrapRing(ring) {
	const out = [];
	let shift = 0;
	for (let i = 0; i < ring.length; i++) {
		const [lon, lat] = ring[i];
		if (i > 0) {
			const prev = ring[i - 1][0];
			if (lon - prev > 180) shift -= 360;
			else if (prev - lon > 180) shift += 360;
		}
		out.push([lon + shift, lat]);
	}
	if (shift !== 0) return [ring];
	const lons = out.map((p) => p[0]);
	const copies = [out];
	if (Math.max(...lons) > 180) copies.push(out.map(([lon, lat]) => [lon - 360, lat]));
	if (Math.min(...lons) < -180) copies.push(out.map(([lon, lat]) => [lon + 360, lat]));
	return copies;
}

/** The rings as one SVG path: an absolute start, then relative steps, with repeated points left out. */
export function landPath(rings) {
	let d = '';
	for (const ring of rings.flatMap(unwrapRing)) {
		const pts = [];
		for (const [lon, lat] of ring) {
			const p = project(lon, lat);
			const last = pts[pts.length - 1];
			if (!last || last[0] !== p[0] || last[1] !== p[1]) pts.push(p);
		}
		// The ring closes itself (z): its repeated last point goes.
		if (pts.length > 1 && pts[0][0] === pts[pts.length - 1][0] && pts[0][1] === pts[pts.length - 1][1]) pts.pop();
		// A ring with no area once projected (a sliver of Antarctica cut by the bottom edge) is left out.
		if (pts.length < 3 || pts.every((q) => q[1] === HEIGHT)) continue;
		d += `M${pts[0][0]} ${pts[0][1]}l`;
		let steps = '';
		for (let i = 1; i < pts.length; i++) {
			const dx = pts[i][0] - pts[i - 1][0];
			const dy = pts[i][1] - pts[i - 1][1];
			// SVG reads "-" as the start of a new number, so no space is needed before one.
			steps += `${i === 1 || dx < 0 ? '' : ' '}${dx}${dy < 0 ? '' : ' '}${dy}`;
		}
		d += `${steps}z`;
	}
	return d;
}

/** ISO 6709 ±DDMM[SS]±DDDMM[SS] as [lat, lon] in degrees. */
export function parseCoords(text) {
	const m = /^([+-])(\d{2})(\d{2})(\d{2})?([+-])(\d{3})(\d{2})(\d{2})?$/.exec(text);
	if (!m) throw new Error(`unreadable coordinates "${text}"`);
	const deg = (sign, d, mm, ss) => (sign === '-' ? -1 : 1) * (Number(d) + Number(mm) / 60 + Number(ss || 0) / 3600);
	return [deg(m[1], m[2], m[3], m[4]), deg(m[5], m[6], m[7], m[8])];
}

/** zone1970.tab's rows: each zone with its main city's place on the map, in the file's order. */
export function zoneCities(text) {
	const out = [];
	const seen = new Set();
	for (const [n, line] of text.split('\n').entries()) {
		if (line === '' || line.startsWith('#')) continue;
		const cols = line.split('\t');
		if (cols.length < 3) throw new Error(`line ${n + 1} has ${cols.length} columns, not 3 or 4`);
		const zone = cols[2];
		if (!/^[A-Za-z_]+(\/[A-Za-z0-9_+-]+)+$/.test(zone)) throw new Error(`line ${n + 1}: "${zone}" isn't a zone name`);
		if (seen.has(zone)) throw new Error(`line ${n + 1}: ${zone} is listed twice`);
		seen.add(zone);
		const [lat, lon] = parseCoords(cols[1]);
		const [x, y] = project(lon, lat);
		out.push([zone, x, y]);
	}
	return out;
}

/** Both files' text, from the inputs. */
export function build(landText = readFileSync(LAND_SRC, 'utf8'), zonesText = readFileSync(ZONES_SRC, 'utf8')) {
	const d = landPath(landRings(JSON.parse(landText)));
	const cities = zoneCities(zonesText);
	// A normally full list that comes out short is refused, never written (tzdata has 300+ zones).
	if (cities.length < 250) throw new Error(`only ${cities.length} zones read from zone1970.tab: refusing to write a short list`);
	if (d.length < 10000) throw new Error(`the land outline came out at only ${d.length} characters: refusing to write it`);
	const land = {
		source: `Natural Earth 1:110m land (public domain), from world-atlas ${WORLD_ATLAS_VERSION} land-110m.json (ISC)`,
		width: WIDTH,
		height: HEIGHT,
		d
	};
	const zones = { source: `tzdata ${TZDATA_VERSION} zone1970.tab (public domain)`, width: WIDTH, height: HEIGHT, cities };
	// One city a line: a change to the zone list reads as a change to those lines.
	const zonesJson = `{"source":${JSON.stringify(zones.source)},"width":${WIDTH},"height":${HEIGHT},"cities":[\n${cities
		.map((c) => JSON.stringify(c))
		.join(',\n')}\n]}\n`;
	return { 'world-land.json': `${JSON.stringify(land)}\n`, 'zone-cities.json': zonesJson, count: cities.length, pathChars: d.length };
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
	const check = process.argv.includes('--check');
	for (const src of [LAND_SRC, ZONES_SRC]) {
		if (!existsSync(src)) {
			console.error(`✗ couldn't check the time zone map: ${src} is missing (run npm ci in frontend/)`);
			process.exit(2);
		}
	}
	let built;
	try {
		built = build();
	} catch (e) {
		console.error(`✗ couldn't build the time zone map: ${e instanceof Error ? e.message : e}`);
		process.exit(check ? 2 : 1);
	}
	const summary = `${built.count} cities, a ${built.pathChars}-character land outline`;
	const files = ['world-land.json', 'zone-cities.json'];
	if (check) {
		const stale = files.filter((f) => !existsSync(join(OUT_DIR, f)) || readFileSync(join(OUT_DIR, f), 'utf8') !== built[f]);
		if (stale.length) {
			console.error(`✗ src/lib/settings/zoneMap/${stale.join(' and ')} out of date — run: npm run zonemap`);
			process.exit(1);
		}
		console.log(`✓ the time zone map is up to date (${summary})`);
	} else {
		for (const f of files) writeFileSync(join(OUT_DIR, f), built[f]);
		console.log(`✓ wrote the time zone map: ${summary}`);
	}
}
