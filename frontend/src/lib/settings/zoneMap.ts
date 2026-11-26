/**
 * The world map of Settings › Global settings › Time zone (Tasks 175, 176 and 182): the row's one way to choose
 * a time zone. Every time zone's area and main city are HOPS's own (written by
 * scripts/generate-zone-map.mjs from timezone-boundary-builder's zone shapes, © OpenStreetMap
 * contributors, ODbL, and tzdata's zone1970.tab), fetched only when Settings › Global settings shows the map,
 * so no dashboard ever carries them (tenet 4): they are built as two files of their own, which the service
 * worker leaves until the map is opened (swCache.precacheList).
 *
 * Everything here works in the map's own units (tenths of a degree); the component turns a pointer's
 * place into them.
 */
import { readable, type Readable } from 'svelte/store';
import shapesUrl from './zoneMap/zone-shapes.json?url&no-inline';
import citiesUrl from './zoneMap/zone-cities.json?url&no-inline';
import { formatDateIn, hopsNow } from '$lib/utils/dateTime';
import { isBackendDownStatus } from '$lib/utils/errors';

/** One time zone's main city: its zone name and its place on the map. */
export interface ZoneCity {
	zone: string;
	x: number;
	y: number;
}

/** One time zone's area: its outline as an SVG path, and the same outline read for the inside test. */
export interface ZoneShape {
	zone: string;
	d: string;
	/** Each ring's points, as x0, y0, x1, y1, … */
	rings: number[][];
	/** The smallest box round every ring: [left, top, right, bottom]. */
	box: [number, number, number, number];
}

export interface ZoneMapData {
	width: number;
	height: number;
	/** Every zone with an area big enough to see; a zone without one (a small island) has its dot only. */
	shapes: ZoneShape[];
	/** Land no time zone covers (a sector of Antarctica): drawn as land, picked as nothing. */
	unzoned: { d: string; rings: number[][]; box: [number, number, number, number] } | null;
	cities: ZoneCity[];
	/** Zone names drawn as part of another zone's area (tzdata's links: Europe/Amsterdam → Europe/Brussels), each
	 *  with the zone whose city and area it is drawn in. */
	links: Record<string, string>;
}

type Raw = { width?: unknown; height?: unknown; zones?: unknown; cities?: unknown; unzoned?: unknown; links?: unknown };

/** Fewer cities than this means the file is broken: tzdata has 300+ (a normally full list never passes short). */
const FEWEST_CITIES = 250;
/** Fewer zone shapes than this means the file is broken: the built-in map has 300 or so. */
const FEWEST_SHAPES = 250;
/** Fewer linked zone names than this means the file is broken: tzdata 2026f links 237 to a zone on the map. The
 *  generator refuses to write under the same number (scripts/generate-zone-map.mjs FEWEST_LINKS; a test checks
 *  they agree). */
export const FEWEST_LINKS = 200;

const SHAPES_DAMAGED = "the map's time zone shapes are damaged";

/**
 * An outline as the generator writes it ("M x y l dx dy dx dy …z", one M…z for each ring) read into its
 * rings' points and the box round them. Throws on anything else: a path that can't be read is damaged.
 */
export function readPath(d: string): { rings: number[][]; box: [number, number, number, number] } {
	const rings: number[][] = [];
	let left = Infinity;
	let top = Infinity;
	let right = -Infinity;
	let bottom = -Infinity;
	const parts = d.split('z');
	if (parts.pop() !== '') throw new Error(SHAPES_DAMAGED);
	for (const part of parts) {
		// Read token by token (each step is an optional space, then a whole number), never by one big pattern: a
		// damaged ring is refused at its first bad character, in one pass, however long it is.
		const head = /^M(-?\d+) (-?\d+)l/.exec(part);
		if (!head) throw new Error(SHAPES_DAMAGED);
		let x = Number(head[1]);
		let y = Number(head[2]);
		const ring = [x, y];
		const step = / ?(-?\d+)/y;
		step.lastIndex = head[0].length;
		const nums: number[] = [];
		while (step.lastIndex < part.length) {
			const m = step.exec(part);
			if (!m) throw new Error(SHAPES_DAMAGED);
			nums.push(Number(m[1]));
		}
		if (nums.length < 4 || nums.length % 2) throw new Error(SHAPES_DAMAGED);
		for (let i = 0; i < nums.length; i += 2) {
			x += nums[i];
			y += nums[i + 1];
			ring.push(x, y);
		}
		for (let i = 0; i < ring.length; i += 2) {
			if (ring[i] < left) left = ring[i];
			if (ring[i] > right) right = ring[i];
			if (ring[i + 1] < top) top = ring[i + 1];
			if (ring[i + 1] > bottom) bottom = ring[i + 1];
		}
		rings.push(ring);
	}
	if (!rings.length) throw new Error(SHAPES_DAMAGED);
	return { rings, box: [left, top, right, bottom] };
}

/**
 * Checks the two files and puts them together. Throws a plain reason when they can't be used: a list that
 * is empty or short is a broken file, never "no zones" or "no cities".
 */
export function readZoneMap(shapes: Raw, zones: Raw): ZoneMapData {
	if (!Array.isArray(shapes.zones) || typeof shapes.width !== 'number' || typeof shapes.height !== 'number')
		throw new Error(SHAPES_DAMAGED);
	if (zones.width !== shapes.width || zones.height !== shapes.height) throw new Error("the map's cities don't fit its time zone shapes");
	if (!Array.isArray(zones.cities)) throw new Error("the map's list of cities is damaged");
	const cities: ZoneCity[] = [];
	for (const c of zones.cities) {
		if (!Array.isArray(c) || typeof c[0] !== 'string' || typeof c[1] !== 'number' || typeof c[2] !== 'number')
			throw new Error("the map's list of cities is damaged");
		cities.push({ zone: c[0], x: c[1], y: c[2] });
	}
	if (cities.length < FEWEST_CITIES) throw new Error(`the map has only ${cities.length} cities, not the 300 or so it should have`);
	// The linked zones: each to a city on the map (the generator writes only those).
	const named = new Set(cities.map((c) => c.zone));
	if (!zones.links || typeof zones.links !== 'object' || Array.isArray(zones.links)) throw new Error("the map's list of cities is damaged");
	const links: Record<string, string> = {};
	for (const [from, to] of Object.entries(zones.links as Record<string, unknown>)) {
		if (typeof to !== 'string' || !named.has(to)) throw new Error("the map's list of cities is damaged");
		links[from] = to;
	}
	if (Object.keys(links).length < FEWEST_LINKS) throw new Error("the map's list of cities is damaged");
	const out: ZoneShape[] = [];
	for (const z of shapes.zones) {
		if (!Array.isArray(z) || typeof z[0] !== 'string' || typeof z[1] !== 'string') throw new Error(SHAPES_DAMAGED);
		out.push({ zone: z[0], d: z[1], ...readPath(z[1]) });
	}
	// Each zone has one area: a name twice is a damaged file (the generator never writes one).
	if (new Set(out.map((z) => z.zone)).size !== out.length) throw new Error(SHAPES_DAMAGED);
	if (out.length < FEWEST_SHAPES) throw new Error(`the map has only ${out.length} time zone shapes, not the 300 or so it should have`);
	// Every area is a zone with a city on the map (the generator refuses any other).
	if (out.some((z) => !named.has(z.zone))) throw new Error(SHAPES_DAMAGED);
	if (shapes.unzoned !== undefined && typeof shapes.unzoned !== 'string') throw new Error(SHAPES_DAMAGED);
	const unzoned = shapes.unzoned ? { d: shapes.unzoned, ...readPath(shapes.unzoned) } : null;
	return { width: shapes.width, height: shapes.height, shapes: out, unzoned, cities, links };
}

/** The addresses of the map's two built files: its zone areas, then its cities. */
export const ZONE_MAP_FILES: readonly [string, string] = [shapesUrl, citiesUrl];

/** HOPS out of reach: no answer at all, or the service worker's (or a proxy's) 502/503/504 standing in for it. */
const UNREACHABLE = "HOPS couldn't be reached";

/** One of the map's files, from HOPS. HOPS out of reach, an answer that isn't the file, and one that isn't
 *  readable are each a failure, said in its own words. */
export async function fetchMapFile(url: string): Promise<unknown> {
	let res: Response;
	try {
		res = await fetch(url);
	} catch {
		throw new Error(UNREACHABLE);
	}
	if (isBackendDownStatus(res.status)) throw new Error(UNREACHABLE);
	if (!res.ok) throw new Error("HOPS didn't send the map's data");
	try {
		return await res.json();
	} catch {
		throw new Error("the map's data is damaged");
	}
}

/** Loads the map's two files (fetched from HOPS only when Settings › Global settings shows the Time zone row,
 *  never on a dashboard). `read` fetches one file (tests read them from disk). */
export async function loadZoneMap(read: (url: string) => Promise<unknown> = fetchMapFile): Promise<ZoneMapData> {
	const [shapes, zones] = await Promise.all(ZONE_MAP_FILES.map((u) => read(u)));
	return readZoneMap(shapes as Raw, zones as Raw);
}

/** Whether (x, y) is inside the rings, by the even-odd rule (a ring inside another is a hole). */
export function insideRings(rings: readonly number[][], x: number, y: number): boolean {
	let inside = false;
	for (const r of rings) {
		for (let i = 0, j = r.length - 2; i < r.length; j = i, i += 2) {
			const yi = r[i + 1];
			const yj = r[j + 1];
			if (yi > y !== yj > y && x < ((r[j] - r[i]) * (y - yi)) / (yj - yi) + r[i]) inside = !inside;
		}
	}
	return inside;
}

/** The zone whose area (x, y) is in, or null (the sea, or a small island with a dot only). Each zone's box
 *  is checked first, so only the few zones round the pointer are tested point by point. */
export function zoneAt(shapes: readonly ZoneShape[], x: number, y: number): ZoneShape | null {
	for (const s of shapes) {
		const [l, t, r, b] = s.box;
		if (x < l || x > r || y < t || y > b) continue;
		if (insideRings(s.rings, x, y)) return s;
	}
	return null;
}

/** What a click picks: a city (and by which rule), land no time zone covers, or nothing (open sea). */
export type Hit = { city: ZoneCity; by: 'dot' | 'area' | 'near' } | { city: null; by: 'unzoned' } | null;

/**
 * What the pointer at (x, y) is on, in this order: (1) on a city's dot (within `onDot` map units of it):
 * that city, whatever area its dot sits in (a city on a border, such as Detroit, can sit just over it);
 * (2) inside a zone's area: that zone's city; (3) on land no time zone covers: that, so it is said;
 * (4) else (the sea) the nearest city within `near` map units; (5) else nothing (open sea).
 */
export function hitAt(map: ZoneMapData, x: number, y: number, near: number, onDot = 0): Hit {
	const n = nearestCity(map.cities, x, y);
	if (n && onDot > 0 && n.distance <= onDot) return { city: n.city, by: 'dot' };
	const shape = zoneAt(map.shapes, x, y);
	if (shape) {
		const city = map.cities.find((c) => c.zone === shape.zone);
		if (city) return { city, by: 'area' };
	}
	if (map.unzoned && insideBox(map.unzoned.box, x, y) && insideRings(map.unzoned.rings, x, y)) return { city: null, by: 'unzoned' };
	return n && n.distance <= near ? { city: n.city, by: 'near' } : null;
}

const insideBox = ([l, t, r, b]: readonly number[], x: number, y: number) => x >= l && x <= r && y >= t && y <= b;

/** The city nearest to (x, y), and how far away it is, in map units; null when there are no cities. */
export function nearestCity(cities: readonly ZoneCity[], x: number, y: number): { city: ZoneCity; distance: number } | null {
	let best: ZoneCity | null = null;
	let bestD = Infinity;
	for (const c of cities) {
		const d = (c.x - x) ** 2 + (c.y - y) ** 2;
		if (d < bestD) {
			bestD = d;
			best = c;
		}
	}
	return best ? { city: best, distance: Math.sqrt(bestD) } : null;
}

export type Direction = 'left' | 'right' | 'up' | 'down';

/**
 * The city to move to with an arrow key: the nearest one in that direction (up to about 60° either side
 * of it, the sideways distance counting double), or null at the map's edge.
 */
export function cityStep(cities: readonly ZoneCity[], from: ZoneCity, dir: Direction): ZoneCity | null {
	let best: ZoneCity | null = null;
	let bestScore = Infinity;
	for (const c of cities) {
		if (c === from) continue;
		const dx = c.x - from.x;
		const dy = c.y - from.y;
		const along = dir === 'right' ? dx : dir === 'left' ? -dx : dir === 'down' ? dy : -dy;
		const across = Math.abs(dir === 'left' || dir === 'right' ? dy : dx);
		if (along <= 0 || across > 2 * along) continue;
		const score = along + 2 * across;
		if (score < bestScore) {
			bestScore = score;
			best = c;
		}
	}
	return best;
}

/** The map's city for a zone (the row's), or null when that zone has no city of its own on the map. */
export function cityFor(cities: readonly ZoneCity[], zone: string): ZoneCity | null {
	return zone ? (cities.find((c) => c.zone === zone) ?? null) : null;
}

/**
 * The Time zone row's label (Task 182): the zone and the time there now, "Europe/London (14:02 there now)", whatever
 * the zone came from (owner, 2026-11-26: "Short label": the row's note says where it came from). The time is in that
 * zone, not HOPS's: the row compares zones (tenet 13's one exception). A zone this browser can't show times in has
 * its name alone, never a wrong time.
 */
export function zoneLabel(zone: string, now: number): string {
	const t = formatDateIn(now, 'time', zone);
	return t ? `${zone} (${t} there now)` : zone;
}

/**
 * The time now (by HOPS's clock), moved on at each minute's turn while something shows it, so a time "there now"
 * never shows a minute that has passed: one wake-up a minute on a Pi Zero, and none once nothing shows it.
 */
export const minuteNow: Readable<number> = readable(hopsNow(), (set) => {
	let tick: ReturnType<typeof setTimeout> | undefined;
	/** How long until the next minute's turn, by HOPS's clock (a few ms past it, so the new minute shows). */
	const toNextMinute = () => 60_000 - (hopsNow() % 60_000) + 5;
	const next = () => {
		set(hopsNow());
		tick = setTimeout(next, toNextMinute());
	};
	set(hopsNow());
	tick = setTimeout(next, toNextMinute());
	return () => clearTimeout(tick);
});
