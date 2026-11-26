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
// The map is plate carrée (longitude and latitude drawn straight), in tenths of a degree: x = 0 at
// 180°W to 3600 at 180°E, y = 0 at TOP_LAT down to HEIGHT at BOTTOM_LAT. Land south of BOTTOM_LAT is
// drawn along the bottom edge. The source is cut at ±180° (Fiji, Chukotka, Kiribati and New Zealand's
// zones are each two or more pieces, one either side), so every piece is drawn, and picked, where it is.
//
// Writes src/lib/settings/zoneMap/zone-shapes.json, zone-hours.json and zone-borders.json (the lines drawn between
// time zones, Task 185). Commit all three:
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
export { RULES_YEAR };
const OUT_DIR = join(here, '..', 'src', 'lib', 'settings', 'zoneMap');

export const TOP_LAT = 84;
export const BOTTOM_LAT = -80;
export const WIDTH = 3600;
export const HEIGHT = (TOP_LAT - BOTTOM_LAT) * 10;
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
	return [Math.round((lon + 180) * 10), Math.round((TOP_LAT - clamped) * 10)];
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
		if (pts.length < 3 || pts.every((q) => q[1] === HEIGHT)) continue;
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

/**
 * The lines the map draws between areas (Task 185, owner 2026-11-26: "highlight a timezone"): only where the time zone
 * changes, never between two areas that keep the same time all year (the same hours: `groupOf` gives the same key),
 * and the coast. Two areas share a border where their outlines share a step (the source's shapes share their borders,
 * so both sides are projected the same). A step along the map's left or right edge (the cut at 180°) or its bottom edge
 * is no border and is left out. `areas` is [group key, projected rings][], in order. Written as open lines
 * ("M x y l dx dy …", no z), each step once.
 */
export function borderPath(areas) {
	const key = (p, q) => (p[0] < q[0] || (p[0] === q[0] && p[1] < q[1]) ? `${p[0]},${p[1]},${q[0]},${q[1]}` : `${q[0]},${q[1]},${p[0]},${p[1]}`);
	const sides = new Map();
	for (const [group, rings] of areas)
		for (const pts of rings)
			for (let i = 0; i < pts.length; i++) {
				const k = key(pts[i], pts[(i + 1) % pts.length]);
				if (!sides.has(k)) sides.set(k, []);
				sides.get(k).push(group);
			}
	const edge = (p, q) => (p[0] === q[0] && (p[0] === 0 || p[0] === WIDTH)) || (p[1] === HEIGHT && q[1] === HEIGHT);
	const drawn = new Set();
	let d = '';
	for (const [, rings] of areas)
		for (const pts of rings) {
			let run = [];
			const flush = () => {
				if (run.length > 1) d += `M${run[0][0]} ${run[0][1]}l${steps(run)}`;
				run = [];
			};
			for (let i = 0; i < pts.length; i++) {
				const p = pts[i];
				const q = pts[(i + 1) % pts.length];
				const k = key(p, q);
				const s = sides.get(k);
				const border = !edge(p, q) && !drawn.has(k) && (s.length === 1 || s.some((g) => g !== s[0]));
				if (!border) {
					flush();
					continue;
				}
				drawn.add(k);
				if (!run.length) run.push(p);
				run.push(q);
			}
			flush();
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
	tzdataText = readFileSync(TZDATA_SRC, 'utf8')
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
	const { shapes, dotOnly, unzoned, points, unzonedPoints } = zoneShapes(topo, cities);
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
	// The borders (Task 185): drawn only where the time zone changes (the same hours all year: one time zone), and the coast.
	const groupOf = new Map(hours.map((h) => [h[0], JSON.stringify(h.slice(1))]));
	const borders = borderPath([...shapes.map(([zone]) => [groupOf.get(zone), points.get(zone)]), ['no zone', unzonedPoints]]);
	// One zone a line: a change to one zone reads as a change to its line.
	const shapesJson = `{"source":${JSON.stringify(source)},"width":${WIDTH},"height":${HEIGHT},"unzoned":${JSON.stringify(unzoned)},"zones":[\n${shapes
		.map((z) => JSON.stringify(z))
		.join(',\n')}\n]}\n`;
	// A file of its own, so each stays within its size limit (zoneMap.test.ts).
	const bordersJson = `{"source":${JSON.stringify(source)},"width":${WIDTH},"height":${HEIGHT},"borders":${JSON.stringify(borders)}}\n`;
	const summer = hours.filter((h) => h.length > 2).length;
	return {
		'zone-shapes.json': shapesJson,
		'zone-hours.json': zonesJson,
		'zone-borders.json': bordersJson,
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
	for (const src of [SHAPES_SRC, ZONES_SRC, BACKWARD_SRC, TZDATA_SRC]) {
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
	const files = ['zone-shapes.json', 'zone-hours.json', 'zone-borders.json'];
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
