// @ts-nocheck: a plain build script (node), type-checked by its tests, not by svelte-check.
// Builds the world map of Settings › Global settings › Time zone (Tasks 175, 176 and 185): every time zone's
// area as one compact SVG path, and every time zone's hours (its standard offset from UTC, and its summer time if
// it has one), by which the map is coloured. Both are built here, at build time, from copies already inside HOPS's
// tree; the page only draws them, and nothing is fetched from outside HOPS, ever.
//
// Inputs (both committed, so this never needs the internet):
//   - the zone shapes: HOPS's own copy, scripts/zone-map/zone-shapes-2026f.json (TopoJSON), made once
//     by hand by scripts/zone-map/refresh-zone-shapes.mjs from timezone-boundary-builder 2026f
//     (© OpenStreetMap contributors, ODbL 1.0) with each zone named as zone1970.tab names it;
//   - the list of zones: HOPS's own copy of tzdata's zone1970.tab (public domain), scripts/zone-map/zone1970.tab,
//     tzdata TZDATA_VERSION below, in its order (the keyboard's groups stand for the first zone listed). Its
//     cities' places are no longer used (Task 185: no city dots). Update the copies and the version together;
//   - the hours (Task 185): HOPS's own copy of tzdata's zic input in one file, scripts/zone-map/tzdata.zi (public
//     domain; built from the official tarball's main form by zone-map/refresh-tzdata.mjs, run by hand; its first
//     line says its version, which must be TZDATA_VERSION), read by zone-map/zone-hours.mjs:
//     each zone's offsets in RULES_YEAR;
//   - the linked zones (Task 182): HOPS's own copy of tzdata's `backward` (public domain),
//     scripts/zone-map/backward: each old or merged zone name (Europe/Amsterdam) with the listed zone whose
//     area it is drawn in (Europe/Brussels), by the refresh's own renaming rule (renameZones), so a saved
//     zone of that name marks that area. Names that reach no listed zone (UTC, Zulu, …) are no place, and
//     are said in the summary; their hours are kept (with every Etc/ zone's) so the row can say them.
//
// The map is Mercator's (Task 185), in tenths of a degree across: x = 0 at 180°W to 3600 at 180°E, y = 0 at TOP_LAT
// down to HEIGHT at BOTTOM_LAT, on the same scale at the equator. Land beyond TOP_LAT or BOTTOM_LAT is flattened onto
// that edge (and left out where nothing else is left). The source is cut at ±180° (Fiji, Chukotka, Kiribati and New Zealand's
// zones are each two or more pieces, one either side), so every piece is drawn, and picked, where it is.
//
// Writes src/lib/settings/zoneMap/zone-shapes.json and zone-hours.json. Commit both:
//   npm run zonemap          # (re)write them
//   npm run zonemap:check    # fail if out of date (CI runs it, and so does vitest: zoneMap.test.ts)
// --check exits 1 when a file is out of date, and 2 when it couldn't check (an input is missing).
import { readFileSync, writeFileSync, existsSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { BACKWARD_SRC, backwardLinks, renameZones } from './zone-map/refresh-zone-shapes.mjs';
import { RULES_YEAR, parseTzdata, zoneHours } from './zone-map/zone-hours.mjs';

const here = dirname(fileURLToPath(import.meta.url));
export const TZDATA_VERSION = '2026f';
export const SHAPES_SRC = join(here, 'zone-map', `zone-shapes-${TZDATA_VERSION}.json`);
export const ZONES_SRC = join(here, 'zone-map', 'zone1970.tab');
export const TZDATA_SRC = join(here, 'zone-map', 'tzdata.zi');
/**
 * The land the map draws (Task 185, owner 2026-11-26: "the CLEAN simple lines of the windows date/time picture"):
 * HOPS's copy of Natural Earth's 1:110m land (public domain), exactly world-atlas 2.0.2's land-110m.json (installed by
 * `npm ci` in scripts/zone-map, as the refresh's tools are). Drawn only; every click is still decided by the zone
 * shapes. Update it by copying that file again and recording its SHA-256 here (a test checks it).
 */
export const LAND_SRC = join(here, 'zone-map', 'land-110m.json');
export const LAND_SHA256 = 'ead5f68119c49a9250902e7da303bcb209341bbb8fefe7369a439b48b704658a';
/** Land smaller than this (map units², tenths of a degree squared: about 1° by 1°) is too small to see and isn't drawn. */
export const SMALLEST_LAND = 100;
export { RULES_YEAR };
const OUT_DIR = join(here, '..', 'src', 'lib', 'settings', 'zoneMap');

/** The map runs from 80°N to 58°S (Task 185, owner 2026-11-26: the familiar world, no Antarctica), in Mercator's
 *  projection, so lands keep their shapes (Greenland big, Europe not squashed). */
export const TOP_LAT = 80;
export const BOTTOM_LAT = -58;
/** Map units per radian along the equator: x is in tenths of a degree, and y uses the same scale. */
const PER_RADIAN = 1800 / Math.PI;
/** Mercator's y for a latitude, in map units, up from the equator. */
const mercator = (lat) => PER_RADIAN * Math.log(Math.tan(Math.PI / 4 + (lat * Math.PI) / 360));
export const WIDTH = 3600;
export const HEIGHT = Math.round(mercator(TOP_LAT) - mercator(BOTTOM_LAT));
/** The name HOPS's copy gives land with no time zone (refresh-zone-shapes.mjs's NO_ZONE). */
export const NO_ZONE = 'no zone';
/** Fewer zone shapes than this is a broken input, never written (the full set is 300 or so). */
export const FEWEST_SHAPES = 280;
/** Fewer zone links than this is a broken `backward` (empty, unreadable or cut short), never written: tzdata 2026f
 *  links 237 names to a listed zone. The page refuses under the same number (zoneMap.ts FEWEST_LINKS). */
export const FEWEST_LINKS = 200;

/** A longitude and latitude in degrees, as a point on the map (whole tenths of a degree). */
export function project(lon, lat) {
	const clamped = Math.min(TOP_LAT, Math.max(BOTTOM_LAT, lat));
	return [Math.round((lon + 180) * 10), Math.round(mercator(TOP_LAT) - mercator(clamped))];
}

/** TopoJSON's arcs, decoded: each a list of [lon, lat]. */
export function decodeArcs(topo) {
	const t = topo.transform;
	if (!t || !Array.isArray(topo.arcs)) throw new Error('the zone shapes file is not quantised TopoJSON');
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

/** Every zone's rings (outer edges and holes alike: drawn and picked with the even-odd rule), by name. */
export function zoneRings(topo) {
	const arcs = decodeArcs(topo);
	const layer = Object.values(topo.objects ?? {})[0];
	if (!layer || !Array.isArray(layer.geometries)) throw new Error('the zone shapes file has no shapes in it');
	const out = new Map();
	for (const g of layer.geometries) {
		if (!g.type) continue;
		const zone = g.properties?.tzid;
		if (typeof zone !== 'string') throw new Error('a zone shape has no zone name');
		if (out.has(zone)) throw new Error(`${zone} has two shapes`);
		const polys = g.type === 'Polygon' ? [g.arcs] : g.type === 'MultiPolygon' ? g.arcs : [];
		const rings = [];
		for (const poly of polys) for (const ring of poly) rings.push(ringPoints(arcs, ring));
		out.set(zone, rings);
	}
	return out;
}

/**
 * Rings projected onto the map: each a list of whole points, with repeated points left out and the closing point
 * dropped. A ring too small to see once projected (under 3 points), or lying along the bottom edge alone (a sliver of
 * Antarctica cut by it), is left out.
 */
export function projectRings(rings) {
	const out = [];
	for (const ring of rings) {
		const pts = [];
		for (const [lon, lat] of ring) {
			const p = project(lon, lat);
			const last = pts[pts.length - 1];
			if (!last || last[0] !== p[0] || last[1] !== p[1]) pts.push(p);
		}
		// The ring closes itself (z): its repeated last point goes.
		if (pts.length > 1 && pts[0][0] === pts[pts.length - 1][0] && pts[0][1] === pts[pts.length - 1][1]) pts.pop();
		// Nothing left but a line along the top or bottom edge (land beyond the map, flattened onto it): left out.
		if (pts.length < 3 || pts.every((q) => q[1] === HEIGHT) || pts.every((q) => q[1] === 0)) continue;
		out.push(pts);
	}
	return out;
}

/** Steps from a point list as SVG's relative "l" numbers (no space needed before a "-"). */
function steps(pts) {
	let out = '';
	for (let i = 1; i < pts.length; i++) {
		const dx = pts[i][0] - pts[i - 1][0];
		const dy = pts[i][1] - pts[i - 1][1];
		out += `${i === 1 || dx < 0 ? '' : ' '}${dx}${dy < 0 ? '' : ' '}${dy}`;
	}
	return out;
}

/** Projected rings as one SVG path: each an absolute start, then relative steps, closed; '' when none. */
export function pointsPath(rings) {
	return rings.map((pts) => `M${pts[0][0]} ${pts[0][1]}l${steps(pts)}z`).join('');
}

/**
 * Rings as one SVG path: each an absolute start, then relative steps, with repeated points left out.
 * A ring too small to see once projected (under 3 points), or lying along the bottom edge alone (a sliver of
 * Antarctica cut by it), is left out; '' when none is left.
 */
export function ringsPath(rings) {
	return pointsPath(projectRings(rings));
}

/** A ring's area in map units² (the shoelace rule). */
function ringArea(pts) {
	let a = 0;
	for (let i = 0; i < pts.length; i++) {
		const [x1, y1] = pts[i];
		const [x2, y2] = pts[(i + 1) % pts.length];
		a += x1 * y2 - x2 * y1;
	}
	return Math.abs(a) / 2;
}

/**
 * A ring of land that crosses 180° (Natural Earth's 1:110m isn't cut there: Chukotka, Fiji, Antarctica): its longitudes
 * made continuous, then drawn once where it is and once a whole turn round, so each side shows at its own edge of the
 * map (the map clips the rest) and no line runs across the map. A ring that doesn't cross is returned as it is.
 */
export function acrossTheLine(ring) {
	const out = [];
	let shift = 0;
	let crosses = false;
	for (let i = 0; i < ring.length; i++) {
		if (i > 0) {
			const jump = ring[i][0] + shift - out[i - 1][0];
			if (jump > 180) shift -= 360;
			else if (jump < -180) shift += 360;
			if (shift !== 0) crosses = true;
		}
		out.push([ring[i][0] + shift, ring[i][1]]);
	}
	if (!crosses) return [ring];
	const lons = out.map((p) => p[0]);
	const copies = [out];
	if (Math.max(...lons) > 180) copies.push(out.map(([lon, lat]) => [lon - 360, lat]));
	if (Math.min(...lons) < -180) copies.push(out.map(([lon, lat]) => [lon + 360, lat]));
	return copies;
}

/**
 * The land as one path: Natural Earth's 1:110m land (TopoJSON), projected like the zones, with every piece (or lake)
 * smaller than SMALLEST_LAND left out. Throws on a file that isn't that land.
 */
export function landPath(text) {
	let topo;
	try {
		topo = JSON.parse(text);
	} catch {
		throw new Error('the land file is damaged (not JSON)');
	}
	const arcs = decodeArcs(topo);
	const layer = topo.objects?.land;
	if (!layer || !Array.isArray(layer.geometries)) throw new Error('the land file has no land in it');
	const rings = [];
	for (const g of layer.geometries) {
		const polys = g.type === 'Polygon' ? [g.arcs] : g.type === 'MultiPolygon' ? g.arcs : [];
		for (const poly of polys) for (const ring of poly) rings.push(...acrossTheLine(ringPoints(arcs, ring)));
	}
	const kept = projectRings(rings).filter((pts) => ringArea(pts) >= SMALLEST_LAND);
	if (kept.length < 50) throw new Error(`only ${kept.length} pieces of land read from the land file: refusing to write a short map`);
	return pointsPath(kept);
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

/**
 * Every zone's outline as a path, in zone1970.tab's order. A shape whose zone isn't in zone1970.tab is
 * refused, by name; a zone with no shape (an island too small to see) keeps its dot only.
 */
export function zoneShapes(topo, cities) {
	const rings = zoneRings(topo);
	// Land with no time zone (a sector of Antarctica): drawn as land, picked as nothing.
	const unzonedPoints = rings.has(NO_ZONE) ? projectRings(rings.get(NO_ZONE)) : [];
	const unzoned = pointsPath(unzonedPoints);
	rings.delete(NO_ZONE);
	const listed = new Set(cities.map((c) => c[0]));
	for (const zone of rings.keys()) if (!listed.has(zone)) throw new Error(`unrecognised zone "${zone}" in the zone shapes: zone1970.tab has no such zone`);
	const shapes = [];
	const points = new Map();
	const dotOnly = [];
	for (const [zone] of cities) {
		const pts = rings.has(zone) ? projectRings(rings.get(zone)) : [];
		const d = pointsPath(pts);
		if (d) {
			shapes.push([zone, d]);
			points.set(zone, pts);
		} else dotOnly.push(zone);
	}
	return { shapes, dotOnly, unzoned, points, unzonedPoints };
}

export { BACKWARD_SRC };

/**
 * Every name tzdata's backward links to a listed zone, with that zone (the one whose area it is drawn in), sorted;
 * and the names that reach none (`notPlaces`: UTC and its other names).
 */
export function zoneLinks(backwardText, cities) {
	const tab = new Set(cities.map((c) => c[0]));
	const links = backwardLinks(backwardText);
	const { names, unrecognised } = renameZones([...links.keys()].filter((n) => !tab.has(n)), tab, links, {});
	const out = {};
	for (const name of [...names.keys()].sort()) out[name] = names.get(name).zone;
	return { links: out, notPlaces: unrecognised.sort() };
}

/** Both files' text, from the inputs. */
export function build(
	shapesText = readFileSync(SHAPES_SRC, 'utf8'),
	zonesText = readFileSync(ZONES_SRC, 'utf8'),
	backwardText = readFileSync(BACKWARD_SRC, 'utf8'),
	tzdataText = readFileSync(TZDATA_SRC, 'utf8'),
	landText = readFileSync(LAND_SRC, 'utf8')
) {
	const cities = zoneCities(zonesText);
	// A normally full list that comes out short is refused, never written (tzdata has 300+ zones).
	if (cities.length < 250) throw new Error(`only ${cities.length} zones read from zone1970.tab: refusing to write a short list`);
	let topo;
	try {
		topo = JSON.parse(shapesText);
	} catch {
		throw new Error('the zone shapes file is damaged (not JSON)');
	}
	const { shapes, dotOnly, unzoned } = zoneShapes(topo, cities);
	if (shapes.length < FEWEST_SHAPES)
		throw new Error(`only ${shapes.length} zones have a shape, not the ${FEWEST_SHAPES} or more there should be: refusing to write them`);
	const source = `timezone-boundary-builder ${TZDATA_VERSION}, © OpenStreetMap contributors, ODbL 1.0; Antarctica's land with no time zone: Natural Earth 1:50m (public domain)`;
	const { links, notPlaces } = zoneLinks(backwardText, cities);
	const linkCount = Object.keys(links).length;
	if (linkCount < FEWEST_LINKS) throw new Error(`only ${linkCount} zone links read from backward: refusing to write a short list`);
	const tz = parseTzdata(tzdataText);
	if (tz.version !== TZDATA_VERSION) throw new Error(`tzdata.zi is version ${tz.version || '(none given)'}, not ${TZDATA_VERSION}: update the copies and TZDATA_VERSION together`);
	/** A name's hours, following tzdata.zi's own links (or backward's) to its zone. Throws, naming it, when it has none. */
	const backward = backwardLinks(backwardText);
	const hoursOf = (name) => {
		let zone = name;
		for (let i = 0; i < 10 && !tz.zones.has(zone) && (tz.links.has(zone) || backward.has(zone)); i++) zone = tz.links.get(zone) ?? backward.get(zone);
		if (!tz.zones.has(zone)) throw new Error(`${name} has no hours: tzdata.zi has no rules for it`);
		return zoneHours(tz, zone, RULES_YEAR);
	};
	const hours = cities.map((c) => [c[0], ...hoursOf(c[0])]);
	// The names that are no place (UTC, Zulu, …) and every Etc/ zone: kept so the row can say their hours.
	const otherNames = [...new Set([...notPlaces, ...[...tz.zones.keys(), ...tz.links.keys()].filter((n) => n.startsWith('Etc/'))])].sort();
	const others = otherNames.map((n) => [n, ...hoursOf(n)]);
	const hoursSource = `tzdata ${TZDATA_VERSION} zone1970.tab, backward and tzdata.zi (public domain); each zone's hours as in ${RULES_YEAR}`;
	const line = (h) => JSON.stringify(h);
	const zonesJson = `{"source":${JSON.stringify(hoursSource)},"year":${RULES_YEAR},"width":${WIDTH},"height":${HEIGHT},"zones":[\n${hours
		.map(line)
		.join(',\n')}\n],"others":[\n${others.map(line).join(',\n')}\n],"links":{\n${Object.entries(links)
		.map(([from, to]) => `${JSON.stringify(from)}:${JSON.stringify(to)}`)
		.join(',\n')}\n}}\n`;
	// One zone a line: a change to one zone reads as a change to its line.
	// The land the map draws (Natural Earth 1:110m), on a line of its own at the end.
	const land = landPath(landText);
	const shapesJson = `{"source":${JSON.stringify(`${source}; the land drawn: Natural Earth 1:110m land (public domain)`)},"width":${WIDTH},"height":${HEIGHT},"unzoned":${JSON.stringify(unzoned)},"zones":[\n${shapes
		.map((z) => JSON.stringify(z))
		.join(',\n')}\n],\n"land":${JSON.stringify(land)}}\n`;
	const summer = hours.filter((h) => h.length > 2).length;
	return {
		'zone-shapes.json': shapesJson,
		'zone-hours.json': zonesJson,
		count: cities.length,
		summer,
		bands: new Set(hours.map((h) => h[1])).size,
		shapes: shapes.length,
		dotOnly,
		unzoned: unzoned !== '',
		links: Object.keys(links).length,
		notPlaces
	};
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
	const check = process.argv.includes('--check');
	for (const src of [SHAPES_SRC, ZONES_SRC, BACKWARD_SRC, TZDATA_SRC, LAND_SRC]) {
		if (!existsSync(src)) {
			console.error(`✗ couldn't check the time zone map: ${src} is missing (git checkout restores HOPS's copy)`);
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
	const dotOnly = built.dotOnly.length ? ` (${built.dotOnly.join(', ')})` : '';
	const summary = `${built.count} zones, ${built.summer} with summer time, in ${built.bands} hours (as in ${RULES_YEAR}); ${built.shapes} with a shape, ${built.dotOnly.length} without${dotOnly}${built.unzoned ? '; and land with no time zone' : ''}; ${built.links} zone names linked to one of them; ${built.notPlaces.length} that are no place (${built.notPlaces.join(', ')})`;
	const files = ['zone-shapes.json', 'zone-hours.json'];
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
