/**
 * The world map of Settings › Global settings › Time zone (Tasks 175, 176, 182 and 185): the row's one way to choose
 * a time zone. Every time zone's area and hours are HOPS's own (written by scripts/generate-zone-map.mjs from
 * timezone-boundary-builder's zone shapes, © OpenStreetMap contributors, ODbL, and tzdata's zone1970.tab, backward
 * and zic input), fetched only when Settings › Global settings shows the map, so no dashboard ever carries them
 * (tenet 4): they are built as three files of their own, which the service worker leaves until the map is opened
 * (swCache.precacheList).
 *
 * The map is coloured by hour (Task 185, owner 2026-11-26: "Hour bands, place behind it"): each area by its standard
 * (winter) offset from UTC, so it never changes with the seasons. A click still picks that area's own zone, so HOPS
 * keeps the place's summer-time rules (tenet 13); nothing visible names a city or a zone, only hours.
 *
 * Everything here works in the map's own units (tenths of a degree); the component turns a pointer's
 * place into them.
 */
import { readable, writable, type Readable } from 'svelte/store';
import shapesUrl from './zoneMap/zone-shapes.json?url&no-inline';
import hoursUrl from './zoneMap/zone-hours.json?url&no-inline';
import bordersUrl from './zoneMap/zone-borders.json?url&no-inline';
import { formatDateIn, hopsNow, zoneOffsetsInYear } from '$lib/utils/dateTime';
import { isBackendDownStatus } from '$lib/utils/errors';

/** One time zone's area: its outline as an SVG path, and the same outline read for the inside test. */
export interface ZoneShape {
	zone: string;
	d: string;
	/** Each ring's points, as x0, y0, x1, y1, … */
	rings: number[][];
	/** The smallest box round every ring: [left, top, right, bottom]. */
	box: [number, number, number, number];
}

/** A time zone's hours: its standard (winter) offset from UTC in minutes, and its summer time, if it has one. */
export interface ZoneHours {
	std: number;
	/** The summer offset and the days ("MM-DD", in the data's year) summer time starts and ends ('' when not known: the
	 *  browser's answer, zoneHoursOf); null: no summer time. */
	summer: { offset: number; starts: string; ends: string } | null;
}

/** One group inside an hour band: the zones with the same hours (the same summer time on the same dates). */
export interface HourGroup {
	hours: ZoneHours;
	/** The zones in it, in zone1970.tab's order; the first stands for the group (Enter chooses it). */
	zones: string[];
}

/** One hour band: every zone with that standard offset, in groups. */
export interface HourBand {
	std: number;
	/** No summer time first, then by the day summer time starts. */
	groups: HourGroup[];
}

export interface ZoneMapData {
	width: number;
	height: number;
	/** Every zone with an area big enough to see. */
	shapes: ZoneShape[];
	/** Land no time zone covers (a sector of Antarctica): drawn as land, picked as nothing. */
	unzoned: { d: string; rings: number[][]; box: [number, number, number, number] } | null;
	/** The lines drawn between time zones (only where the time changes, and the coast), as one SVG path: drawn only. */
	borders: string;
	/** Every zone on the map (tzdata's zone1970.tab, in its order) with its hours. */
	zones: string[];
	/** The hours of every zone on the map, and of the names that are no place (UTC, Etc/GMT+5, …). */
	hours: Map<string, ZoneHours>;
	/** The hour bands, west to east (standard offsets in use, smallest first). */
	bands: HourBand[];
	/** Zone names drawn as part of another zone's area (tzdata's links: Europe/Amsterdam → Europe/Brussels), each
	 *  with the zone whose area it is drawn in. */
	links: Record<string, string>;
}

type Raw = { width?: unknown; height?: unknown; zones?: unknown; others?: unknown; unzoned?: unknown; links?: unknown; borders?: unknown };

/** Fewer zones than this means the file is broken: tzdata has 300+ (a normally full list never passes short). */
const FEWEST_ZONES = 250;
/** Fewer names that are no place (UTC, Etc/GMT+5, …) than this means the file is broken: tzdata 2026f has 43. */
const FEWEST_OTHERS = 30;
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

const HOURS_DAMAGED = "the map's time zone hours are damaged";
const LINKS_DAMAGED = "the map's list of linked time zones is damaged";
const MMDD = /^(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])$/;

/** One zone's hours as the generator writes them: [name, standard] or [name, standard, summer, "MM-DD", "MM-DD"]. */
function readHours(row: unknown): [string, ZoneHours] {
	const ok = (n: unknown): n is number => typeof n === 'number' && Number.isInteger(n) && n >= -720 && n <= 840;
	if (!Array.isArray(row) || typeof row[0] !== 'string' || !ok(row[1])) throw new Error(HOURS_DAMAGED);
	if (row.length === 2) return [row[0], { std: row[1], summer: null }];
	if (row.length !== 5 || !ok(row[2]) || row[2] <= row[1] || typeof row[3] !== 'string' || typeof row[4] !== 'string' || !MMDD.test(row[3]) || !MMDD.test(row[4]))
		throw new Error(HOURS_DAMAGED);
	return [row[0], { std: row[1], summer: { offset: row[2], starts: row[3], ends: row[4] } }];
}

const sameHours = (a: ZoneHours, b: ZoneHours) =>
	a.std === b.std && a.summer?.offset === b.summer?.offset && a.summer?.starts === b.summer?.starts && a.summer?.ends === b.summer?.ends;

/** The hour bands of the zones on the map: by standard offset, each in groups of the same hours (tzdata's order). */
export function hourBands(zones: readonly string[], hours: ReadonlyMap<string, ZoneHours>): HourBand[] {
	const bands = new Map<number, HourGroup[]>();
	for (const zone of zones) {
		const h = hours.get(zone);
		if (!h) continue;
		if (!bands.has(h.std)) bands.set(h.std, []);
		const groups = bands.get(h.std)!;
		const g = groups.find((x) => sameHours(x.hours, h));
		if (g) g.zones.push(zone);
		else groups.push({ hours: h, zones: [zone] });
	}
	const order = (g: HourGroup) => (g.hours.summer ? g.hours.summer.starts : '');
	return [...bands.entries()]
		.sort((a, b) => a[0] - b[0])
		.map(([std, groups]) => ({ std, groups: groups.sort((a, b) => order(a).localeCompare(order(b))) }));
}

/**
 * Checks the two files and puts them together. Throws a plain reason when they can't be used: a list that
 * is empty or short is a broken file, never "no zones" or "no hours".
 */
export function readZoneMap(shapes: Raw, hoursFile: Raw, bordersFile: Raw): ZoneMapData {
	if (!Array.isArray(shapes.zones) || typeof shapes.width !== 'number' || typeof shapes.height !== 'number')
		throw new Error(SHAPES_DAMAGED);
	if (hoursFile.width !== shapes.width || hoursFile.height !== shapes.height) throw new Error("the map's time zone hours don't fit its time zone shapes");
	if (!Array.isArray(hoursFile.zones) || !Array.isArray(hoursFile.others)) throw new Error(HOURS_DAMAGED);
	const hours = new Map<string, ZoneHours>();
	const zones: string[] = [];
	for (const row of hoursFile.zones) {
		const [zone, h] = readHours(row);
		if (hours.has(zone)) throw new Error(HOURS_DAMAGED);
		hours.set(zone, h);
		zones.push(zone);
	}
	if (zones.length < FEWEST_ZONES) throw new Error(`the map has the hours of only ${zones.length} time zones, not the 300 or so it should have`);
	for (const row of hoursFile.others) {
		const [zone, h] = readHours(row);
		if (hours.has(zone)) throw new Error(HOURS_DAMAGED);
		hours.set(zone, h);
	}
	if (hoursFile.others.length < FEWEST_OTHERS || !hours.has('UTC')) throw new Error(HOURS_DAMAGED);
	// The linked zones: each to a zone on the map (the generator writes only those).
	const named = new Set(zones);
	if (!hoursFile.links || typeof hoursFile.links !== 'object' || Array.isArray(hoursFile.links)) throw new Error(LINKS_DAMAGED);
	const links: Record<string, string> = {};
	for (const [from, to] of Object.entries(hoursFile.links as Record<string, unknown>)) {
		if (typeof to !== 'string' || !named.has(to)) throw new Error(LINKS_DAMAGED);
		links[from] = to;
	}
	if (Object.keys(links).length < FEWEST_LINKS) throw new Error(LINKS_DAMAGED);
	const out: ZoneShape[] = [];
	for (const z of shapes.zones) {
		if (!Array.isArray(z) || typeof z[0] !== 'string' || typeof z[1] !== 'string') throw new Error(SHAPES_DAMAGED);
		out.push({ zone: z[0], d: z[1], ...readPath(z[1]) });
	}
	// Each zone has one area: a name twice is a damaged file (the generator never writes one).
	if (new Set(out.map((z) => z.zone)).size !== out.length) throw new Error(SHAPES_DAMAGED);
	if (out.length < FEWEST_SHAPES) throw new Error(`the map has only ${out.length} time zone shapes, not the 300 or so it should have`);
	// Every area is a zone with its hours (the generator refuses any other): an area with none is damaged hours.
	if (out.some((z) => !named.has(z.zone))) throw new Error(HOURS_DAMAGED);
	if (shapes.unzoned !== undefined && typeof shapes.unzoned !== 'string') throw new Error(SHAPES_DAMAGED);
	const unzoned = shapes.unzoned ? { d: shapes.unzoned, ...readPath(shapes.unzoned) } : null;
	// The borders are only drawn: a path of open lines, checked for its shape only (never read point by point).
	const borders = bordersFile.borders;
	if (bordersFile.width !== shapes.width || bordersFile.height !== shapes.height || typeof borders !== 'string' || !/^M-?\d+ -?\d+l[-\d ]/.test(borders) || /[^-\d Ml]/.test(borders))
		throw new Error("the map's time zone borders are damaged");
	return { width: shapes.width, height: shapes.height, shapes: out, unzoned, borders, zones, hours, bands: hourBands(zones, hours), links };
}

/** The addresses of the map's three built files: its zone areas, its zones' hours, and the borders it draws. */
export const ZONE_MAP_FILES: readonly [string, string, string] = [shapesUrl, hoursUrl, bordersUrl];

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
	const [shapes, hours, borders] = await Promise.all(ZONE_MAP_FILES.map((u) => read(u)));
	return readZoneMap(shapes as Raw, hours as Raw, borders as Raw);
}

/**
 * The map's data once it has loaded, so the Time zone row's label says a zone's hours from the same data the map is
 * coloured by; null while it loads or when it couldn't load (then the row uses zoneHoursOf's other source). Set by
 * the map (ZoneMap.svelte) after each load, and cleared before each one (an old copy never stands in for a failed one).
 */
export const loadedZoneMap = writable<ZoneMapData | null>(null);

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

/** The zone whose area (x, y) is in, or null (the sea). Each zone's box is checked first, so only the few zones
 *  round the pointer are tested point by point. */
export function zoneAt(shapes: readonly ZoneShape[], x: number, y: number): ZoneShape | null {
	for (const s of shapes) {
		const [l, t, r, b] = s.box;
		if (x < l || x > r || y < t || y > b) continue;
		if (insideRings(s.rings, x, y)) return s;
	}
	return null;
}

/** What a click picks: an area's zone, land no time zone covers, or nothing (the sea). */
export type Hit = { zone: string; by: 'area' } | { zone: null; by: 'unzoned' } | null;

/** What the pointer at (x, y) is on: inside a zone's area, that zone; on land no time zone covers, that (so it is
 *  said); else (the sea) nothing. Task 185: no city dots, so no dot comes first and no near dot is picked on the sea. */
export function hitAt(map: ZoneMapData, x: number, y: number): Hit {
	const shape = zoneAt(map.shapes, x, y);
	if (shape) return { zone: shape.zone, by: 'area' };
	if (map.unzoned && insideBox(map.unzoned.box, x, y) && insideRings(map.unzoned.rings, x, y)) return { zone: null, by: 'unzoned' };
	return null;
}

const insideBox = ([l, t, r, b]: readonly number[], x: number, y: number) => x >= l && x <= r && y >= t && y <= b;

/** The zone on the map a zone is drawn as: itself, the one tzdata links it to (Europe/Amsterdam → Europe/Brussels), or
 *  '' when it is no place on the map (UTC, Etc/GMT+5). */
export function drawnZone(map: ZoneMapData, zone: string): string {
	if (!zone) return '';
	if (map.zones.includes(zone)) return zone;
	return map.links[zone] ?? '';
}

/** A zone's hours from the map's data (itself, or the zone it is drawn as), or null when the data doesn't have them. */
export function hoursIn(map: ZoneMapData, zone: string): ZoneHours | null {
	return map.hours.get(zone) ?? map.hours.get(map.links[zone] ?? '') ?? null;
}

/** The time zone an area is in (Task 185: what is lit up and marked): every zone with the same hours all year, '' none. */
export function groupZones(map: ZoneMapData, zone: string): string[] {
	const g = groupOf(map, map.hours.get(zone) ?? null);
	return g ? map.bands[g.band].groups[g.group].zones : [];
}

/** Where a zone's hours are among the bands: its band and its group, or null when no group has them. */
export function groupOf(map: ZoneMapData, hours: ZoneHours | null): { band: number; group: number } | null {
	if (!hours) return null;
	const band = map.bands.findIndex((b) => b.std === hours.std);
	if (band < 0) return null;
	const group = map.bands[band].groups.findIndex((g) => sameHours(g.hours, hours));
	return group < 0 ? null : { band, group };
}

/** An offset from UTC in words: "UTC", "UTC+1", "UTC-3:30", "UTC+5:45". */
export function offsetText(minutes: number): string {
	return minutes === 0 ? 'UTC' : `UTC${stripText(minutes)}`;
}

/** An hour on the strip under the map: "UTC" for 0, else "+1", "-9:30", "+5:45". */
export function stripText(minutes: number): string {
	if (minutes === 0) return 'UTC';
	const a = Math.abs(minutes);
	const m = a % 60;
	return `${minutes < 0 ? '-' : '+'}${Math.floor(a / 60)}${m ? `:${String(m).padStart(2, '0')}` : ''}`;
}

/** What pointing at an area says of its hours: "UTC+1 (UTC+2 in summer)" / "UTC+5:30, no summer time". */
export function hoursPointed(h: ZoneHours): string {
	return h.summer ? `${offsetText(h.std)} (${offsetText(h.summer.offset)} in summer)` : `${offsetText(h.std)}, no summer time`;
}

/** The row's words for a zone's hours: "UTC+1, with summer time" / "UTC+5:30, no summer time". */
export function hoursLabel(h: ZoneHours): string {
	return `${offsetText(h.std)}, ${h.summer ? 'with' : 'no'} summer time`;
}

const MONTH_NAMES = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];

/** A day ("MM-DD") in words to a third of a month: days 1–10 "early", 11–20 "mid", 21 on "late": "late March". */
export function roughDay(mmdd: string): string {
	const [m, d] = mmdd.split('-').map(Number);
	return `${d <= 10 ? 'early' : d <= 20 ? 'mid' : 'late'} ${MONTH_NAMES[m - 1]}`;
}

/** A keyboard group in words, never a city: "UTC+1, with summer time (late March to late October)" / "UTC+1, no
 *  summer time". Summer time on the other side of the year still reads from its start: "(early October to early April)". */
export function groupText(h: ZoneHours): string {
	return h.summer ? `${hoursLabel(h)} (${roughDay(h.summer.starts)} to ${roughDay(h.summer.ends)})` : hoursLabel(h);
}

/**
 * A zone's hours for the row's label: from the map's data when it is loaded and has them (the one answer the map is
 * coloured by); else as this browser knows the zone (while the map loads, when it couldn't load, or for a name the
 * data doesn't list): its offsets on the 1st and 15th of each month of this year (by HOPS's clock), the smallest the
 * standard one. null when neither knows the zone.
 */
export function zoneHoursOf(zone: string, map: ZoneMapData | null, now: number = hopsNow()): ZoneHours | null {
	const fromMap = map ? hoursIn(map, zone) : null;
	if (fromMap) return fromMap;
	const offsets = zoneOffsetsInYear(zone, now);
	if (!offsets) return null;
	// The dates aren't worked out here (''): the label says only whether there is summer time.
	return { std: offsets[0], summer: offsets.length > 1 ? { offset: offsets[offsets.length - 1], starts: '', ends: '' } : null };
}

/** A zone's hours in the row's words, "UTC+1, with summer time", never its name; for a zone nobody here knows, that. */
export function zoneHoursWords(zone: string, map: ZoneMapData | null = null, now: number = hopsNow()): string {
	const h = zoneHoursOf(zone, map, now);
	return h ? hoursLabel(h) : "a time zone this browser can't show times for";
}

/**
 * The Time zone row's label (Task 185): the zone's hours and the time there now, "UTC+1, with summer time (14:02 there
 * now)", never a city or a zone name. The time is in that zone, not HOPS's: the row compares zones (tenet 13's one
 * exception). A zone this browser can't show times in has its hours alone (or says nobody here knows it), never a
 * wrong time.
 */
export function zoneLabel(zone: string, now: number, map: ZoneMapData | null = null): string {
	const { hours, time } = zoneLabelParts(zone, now, map);
	return time ? `${hours} ${time}` : hours;
}

/** The label in its two parts, so the row can let it break between them and never inside one: the hours ("UTC+1, with
 *  summer time"), and the time there now ("(14:02 there now)", '' when this browser can't show times there). */
export function zoneLabelParts(zone: string, now: number, map: ZoneMapData | null = null): { hours: string; time: string } {
	const words = zoneHoursWords(zone, map, now);
	const t = formatDateIn(now, 'time', zone);
	return t ? { hours: words, time: `(${t} there now)` } : { hours: words.charAt(0).toUpperCase() + words.slice(1), time: '' };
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
