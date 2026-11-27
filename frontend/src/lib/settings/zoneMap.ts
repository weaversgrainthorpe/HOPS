/**
 * The world map of Settings › Global settings › Time zone (Tasks 175, 176, 182 and 185): the row's one way to choose
 * a time zone. Every time zone's area and hours are HOPS's own (written by scripts/generate-zone-map.mjs from
 * timezone-boundary-builder's zone shapes, © OpenStreetMap contributors, ODbL, and tzdata's zone1970.tab, backward
 * and zic input), fetched only when Settings › Global settings shows the map, so no dashboard ever carries them
 * (tenet 4): they are built as two files of their own, which the service worker leaves until the map is opened
 * (swCache.precacheList).
 *
 * The time zone is the hour (Task 185, owner 2026-11-26: "shading of timezone, not countries"): a plain map, the chosen
 * hour shaded as a band (its strip of the sea, offset × 15°, and all the land on that standard hour). A click on land
 * still picks that place's own zone, so HOPS keeps the place's summer-time rules (tenet 13); the row's tick box changes
 * summer time within the hour. Nothing visible names a city or a zone, only hours.
 *
 * Everything here works in the map's own units (tenths of a degree); the component turns a pointer's
 * place into them.
 */
import { get, writable } from 'svelte/store';
import shapesUrl from './zoneMap/zone-shapes.json?url&no-inline';
import hoursUrl from './zoneMap/zone-hours.json?url&no-inline';
import { browserKnowsZone, dateStyle, formatTimeAtOffset, formatTimeInZone, hopsNow, monthDayAtOffset, zoneOffsetAt, zoneOffsetsInYear, type DateStyle } from '$lib/utils/dateTime';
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
	/** Whether the map itself (its areas and land) is here, or only the hours (the narrow drop-down: review 2). */
	drawn: boolean;
	/** Every zone with an area big enough to see; none when only the hours are here. */
	shapes: ZoneShape[];
	/** The land the map draws (Natural Earth 1:110m, one path): drawn only, never used to decide a click; '' when only
	 *  the hours are here. */
	land: string;
	/** The zones with no area on the map (the generator says which: those south of 58°S). */
	noArea: Set<string>;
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

type Raw = { width?: unknown; height?: unknown; zones?: unknown; others?: unknown; links?: unknown; year?: unknown; land?: unknown; noArea?: unknown };

/** Fewer zones than this means the file is broken: tzdata has 300+ (a normally full list never passes short). */
const FEWEST_ZONES = 250;
/** Fewer names that are no place (UTC, Etc/GMT+5, …) than this means the file is broken: tzdata 2026f has 43. */
const FEWEST_OTHERS = 30;
/** Fewer zones with no area on the map than this means the hours file is broken: tzdata 2026f has 7, all south of
 *  58°S (review 3, finding 8: an empty list would let them stand for an hour). */
const FEWEST_NO_AREA = 5;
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
 * Checks the hours file and reads it: every zone's hours, the hour bands, the links and which zones have no area on the
 * map. Enough for the narrow drop-down (review 2), with no map drawn. Throws a plain reason when it can't be used: a
 * list that is empty or short is a broken file, never "no zones" or "no hours".
 */
export function readZoneHours(hoursFile: Raw): ZoneMapData {
	if (typeof hoursFile.width !== 'number' || typeof hoursFile.height !== 'number') throw new Error(HOURS_DAMAGED);
	if (!Array.isArray(hoursFile.zones) || !Array.isArray(hoursFile.others)) throw new Error(HOURS_DAMAGED);
	// The year the summer-time dates are for: a file without one is damaged.
	const year = hoursFile.year;
	if (typeof year !== 'number' || !Number.isInteger(year) || year < 2000 || year > 2200) throw new Error(HOURS_DAMAGED);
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
	const named = new Set(zones);
	// The zones with no area on the map: listed zones, a short list (it is damaged if it names another).
	if (!Array.isArray(hoursFile.noArea) || hoursFile.noArea.length < FEWEST_NO_AREA || hoursFile.noArea.some((z) => typeof z !== 'string' || !named.has(z)))
		throw new Error(HOURS_DAMAGED);
	const noArea = new Set(hoursFile.noArea as string[]);
	// The linked zones: each to a zone on the map (the generator writes only those).
	if (!hoursFile.links || typeof hoursFile.links !== 'object' || Array.isArray(hoursFile.links)) throw new Error(LINKS_DAMAGED);
	const links: Record<string, string> = {};
	for (const [from, to] of Object.entries(hoursFile.links as Record<string, unknown>)) {
		if (typeof to !== 'string' || !named.has(to)) throw new Error(LINKS_DAMAGED);
		links[from] = to;
	}
	if (Object.keys(links).length < FEWEST_LINKS) throw new Error(LINKS_DAMAGED);
	return { width: hoursFile.width, height: hoursFile.height, drawn: false, shapes: [], land: '', noArea, zones, hours, bands: hourBands(zones, hours), links };
}

/**
 * Checks the two files and puts them together: the hours (readZoneHours) and the map drawn. Throws a plain reason when
 * they can't be used.
 */
export function readZoneMap(shapes: Raw, hoursFile: Raw): ZoneMapData {
	if (!Array.isArray(shapes.zones) || typeof shapes.width !== 'number' || typeof shapes.height !== 'number')
		throw new Error(SHAPES_DAMAGED);
	if (hoursFile.width !== shapes.width || hoursFile.height !== shapes.height) throw new Error("the map's time zone hours don't fit its time zone shapes");
	const data = readZoneHours(hoursFile);
	const named = new Set(data.zones);
	const out: ZoneShape[] = [];
	for (const z of shapes.zones) {
		if (!Array.isArray(z) || typeof z[0] !== 'string' || typeof z[1] !== 'string') throw new Error(SHAPES_DAMAGED);
		out.push({ zone: z[0], d: z[1], ...readPath(z[1]) });
	}
	// Each zone has one area: a name twice is a damaged file (the generator never writes one).
	if (new Set(out.map((z) => z.zone)).size !== out.length) throw new Error(SHAPES_DAMAGED);
	if (out.length < FEWEST_SHAPES) throw new Error(`the map has only ${out.length} time zone shapes, not the 300 or so it should have`);
	// Every area is a zone with its hours (the generator refuses any other), and never one said to have no area.
	if (out.some((z) => !named.has(z.zone) || data.noArea.has(z.zone))) throw new Error(HOURS_DAMAGED);
	// The land drawn: a readable outline, or the file is damaged (never a map with no land).
	if (typeof shapes.land !== 'string' || !shapes.land) throw new Error(SHAPES_DAMAGED);
	readPath(shapes.land);
	return { ...data, drawn: true, shapes: out, land: shapes.land };
}

/** The addresses of the map's two built files: its zone areas, then its zones' hours. */
export const ZONE_MAP_FILES: readonly [string, string] = [shapesUrl, hoursUrl];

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

/** Loads the map's two files (fetched from HOPS only when Settings › Global settings shows the map, never on a
 *  dashboard). `read` fetches one file (tests read them from disk). */
export async function loadZoneMap(read: (url: string) => Promise<unknown> = fetchMapFile): Promise<ZoneMapData> {
	const [shapes, hours] = await Promise.all(ZONE_MAP_FILES.map((u) => read(u)));
	return readZoneMap(shapes as Raw, hours as Raw);
}

/** Loads the hours file alone, for the narrow drop-down (review 2): the map's shapes and land aren't fetched. */
export async function loadZoneHours(read: (url: string) => Promise<unknown> = fetchMapFile): Promise<ZoneMapData> {
	return readZoneHours((await read(ZONE_MAP_FILES[1])) as Raw);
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

/** What a click on the map is on: a zone's area, or nothing (the sea). */
export type Hit = { zone: string; by: 'area' } | null;

/** What the pointer at (x, y) is on: inside a zone's area, that zone; else (the sea) nothing. */
export function hitAt(map: ZoneMapData, x: number, y: number): Hit {
	const shape = zoneAt(map.shapes, x, y);
	return shape ? { zone: shape.zone, by: 'area' } : null;
}

/** A zone's hours from the map's data (itself, or the zone it is drawn as), or null when the data doesn't have them. */
export function hoursIn(map: ZoneMapData, zone: string): ZoneHours | null {
	return map.hours.get(zone) ?? map.hours.get(map.links[zone] ?? '') ?? null;
}

/** The hour band a zone (or the zone it is drawn as) is in, as its place among the bands, or -1. */
export function bandIndexOf(map: ZoneMapData, zone: string): number {
	const h = hoursIn(map, zone);
	return h ? map.bands.findIndex((b) => b.std === h.std) : -1;
}

/** Every zone in an hour band (owner, 2026-11-26: the time zone is the hour: it is what is lit up and chosen). */
export function bandZones(map: ZoneMapData, band: number): string[] {
	return map.bands[band]?.groups.flatMap((g) => g.zones) ?? [];
}

/** Whether a zone may stand for an hour or a kind of summer time (review 1 of Task 185, finding 2): it has an area on
 *  the map (the hours file says which don't), and it isn't in Antarctica (research stations, whose rules tzdata changes
 *  again and again). Known from the hours alone, so the narrow drop-down chooses exactly as the map does. */
function mayStandFor(map: ZoneMapData, zone: string): boolean {
	return !map.noArea.has(zone) && !zone.startsWith('Antarctica/');
}

/** The group of an hour (of one kind of summer time, or either) with the most zones that may stand for it (the first
 *  such group on a tie), and its first listed such zone; null when none may. */
function commonest(map: ZoneMapData, band: number, summer?: boolean): { group: HourGroup; zone: string } | null {
	let best: { group: HourGroup; zone: string; count: number } | null = null;
	for (const g of map.bands[band]?.groups ?? []) {
		if (summer !== undefined && !!g.hours.summer !== summer) continue;
		const ok = g.zones.filter((z) => mayStandFor(map, z));
		if (ok.length && (!best || ok.length > best.count)) best = { group: g, zone: ok[0], count: ok.length };
	}
	return best;
}

/** The zone choosing an hour from the strip, the sea or the keyboard stands for: the first listed (with an area on the
 *  map, never in Antarctica) of the group with the most such zones in that hour, so the summer-time choice starts on the
 *  most common rules. '' when no place on the map keeps that hour. */
export function bandDefaultZone(map: ZoneMapData, band: number): string {
	return commonest(map, band)?.zone ?? '';
}

/**
 * Why a zone can't be chosen here, or '' when it can (asked on a choice only: a Pi Zero's browser never checks all 300
 * zones up front). Never names the zone; worded for what is on screen: the map (choose another place) or the drop-down
 * of the hours (choose another hour), review 3, finding 2.
 */
export function whyNotZone(zone: string, known: ReadonlySet<string>, narrow: boolean): string {
	const another = narrow ? 'Choose another hour.' : 'Choose another place.';
	if (!known.has(zone)) return `Couldn't choose that time zone: this HOPS doesn't know it. ${another}`;
	if (!browserKnowsZone(zone)) return `Couldn't choose that time zone: this browser can't show times there. ${another}`;
	return '';
}

/**
 * What choosing an hour (from the sea, the hours along the bottom, the keyboard or the drop-down) gives: its most common
 * rules, through a place that may stand for it; or why nothing is chosen, worded for what is on screen.
 */
export function chooseHour(map: ZoneMapData, band: number, known: ReadonlySet<string>, narrow: boolean): { zone: string } | { problem: string } {
	const zone = bandDefaultZone(map, band);
	if (!zone) {
		const where = narrow ? 'no place keeps that hour' : 'no place on the map keeps that hour';
		return { problem: `Couldn't choose ${offsetText(map.bands[band].std)}: ${where}. Choose another hour.` };
	}
	const why = whyNotZone(zone, known, narrow);
	return why ? { problem: why } : { zone };
}

/** The hour band whose plain 15° strip (offset × 15°, ± 7.5°) a point of the sea is in (owner, 2026-11-26: a click
 *  anywhere in the strip, sea too, chooses that hour): by longitude alone, -11 … +12 (the strip astride 180° is +12's);
 *  -1 when no zone uses that hour. */
export function bandAtX(map: ZoneMapData, x: number): number {
	const lon = (x * 360) / map.width - 180;
	let hour = Math.round(lon / 15);
	if (hour === -12) hour = 12;
	return map.bands.findIndex((b) => b.std === hour * 60);
}

/** An hour's strip on the map, as [left, right] ranges in map units: offset × 15°, ± 7.5° (a half or quarter hour ±
 *  3.75°, at its own longitude); a strip that runs off one side carries on at the other (+12 astride 180°, +13 and +14
 *  over the Pacific's east). */
export function bandStrips(map: ZoneMapData, std: number): [number, number][] {
	const half = std % 60 === 0 ? 7.5 : 3.75;
	let centre = std / 4;
	if (centre > 180) centre -= 360;
	const toX = (lon: number) => ((lon + 180) * map.width) / 360;
	const [l, r] = [centre - half, centre + half];
	if (l < -180) return [[0, toX(r)], [toX(l + 360), map.width]];
	if (r > 180) return [[toX(l), map.width], [0, toX(r - 360)]];
	return [[toX(l), toX(r)]];
}

/** The summer-time tick box under the row's label (Task 185, owner 2026-11-26), for the row's zone's hour. */
export interface SummerTick {
	/** The hour. */
	std: number;
	/** Whether the row's zone changes the clock for summer time (the box is ticked). */
	on: boolean;
	/** Whether the hour has both kinds of places, so the box can be changed; else it shows the one kind, dimmed. */
	canChange: boolean;
}

/** Whether a zone has summer time: its own hours, or (a link, Europe/Amsterdam) its area's (review 1, finding 1). */
const hasSummer = (map: ZoneMapData, zone: string) => !!hoursIn(map, zone)?.summer;

/** The tick box for a zone's hour, or null when the zone has no hour on the map. It can be changed only when the hour
 *  has a place of each kind that may stand for it. */
export function summerTick(map: ZoneMapData, zone: string): SummerTick | null {
	const band = bandIndexOf(map, zone);
	const h = hoursIn(map, zone);
	if (band < 0 || !h) return null;
	return { std: h.std, on: !!h.summer, canChange: !!commonest(map, band, true) && !!commonest(map, band, false) };
}

/** Whether the places on a zone's hour change their clocks on different dates (more than one set of summer dates that
 *  places on the map keep), so the tick box's choice may not be theirs (owner, 2026-11-27: one line says so). */
export function mixedDates(map: ZoneMapData, zone: string): boolean {
	const band = bandIndexOf(map, zone);
	if (band < 0) return false;
	return map.bands[band].groups.filter((g) => g.hours.summer && g.zones.some((z) => mayStandFor(map, z))).length > 1;
}

/**
 * The zone the tick box changes the row to: the place clicked (or the zone in the row before the first change), when
 * it is in that hour and of that kind (so a place keeps its own summer dates); else the first listed (with an area on
 * the map, never in Antarctica) of that hour's most common rules of that kind. '' when the hour has no such place.
 */
export function summerZone(map: ZoneMapData, zone: string, on: boolean, clicked = ''): string {
	const band = bandIndexOf(map, zone);
	if (band < 0) return '';
	if (clicked && bandIndexOf(map, clicked) === band && hasSummer(map, clicked) === on) return clicked;
	return commonest(map, band, on)?.zone ?? '';
}

/** An offset from UTC in words: "UTC", "UTC+1", "UTC-3:30", "UTC+5:45". */
export function offsetText(minutes: number): string {
	if (minutes === 0) return 'UTC';
	const a = Math.abs(minutes);
	const m = a % 60;
	return `UTC${minutes < 0 ? '-' : '+'}${Math.floor(a / 60)}${m ? `:${String(m).padStart(2, '0')}` : ''}`;
}

/** The row's words for a zone's hours: "UTC+1, with summer time" / "UTC+5:30, no summer time". */
export function hoursLabel(h: ZoneHours): string {
	return `${offsetText(h.std)}, ${h.summer ? 'with' : 'no'} summer time`;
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

/** The Time zone row's label (owner, 2026-11-26: one short line, "UTC+1"; the tick box under the map says the summer
 *  time): the zone's hour, never its name; for a zone nobody here knows, that. */
export function zoneHourLabel(zone: string, map: ZoneMapData | null = null, now: number = hopsNow()): string {
	const h = zoneHoursOf(zone, map, now);
	return h ? offsetText(h.std) : "A time zone this browser can't show times for";
}



/**
 * The time now in a zone, "14:02 now" (Task 191, owner 2026-11-27): HOPS's clock (`now`, from hopsMinute: null while HOPS
 * hasn't said its time) in the zone's own clock, summer time included, in the Date and time style. '' when there is no
 * clock or this browser can't show times in that zone: then no time is shown, never the browser's own.
 */
export function zoneTimeNow(zone: string, now: number | null, style: DateStyle = get(dateStyle)): string {
	if (now === null) return '';
	const t = formatTimeInZone(now, zone, style);
	return t ? `${t} now` : '';
}

/** The Time zone row's value: its hour, then its time now, "UTC+1 · 14:02 now"; the hour alone without a time. */
export function zoneRowValue(zone: string, map: ZoneMapData | null, now: number | null, style: DateStyle = get(dateStyle)): string {
	const hour = zoneHourLabel(zone, map, now ?? hopsNow());
	const t = zoneHoursOf(zone, map, now ?? hopsNow()) ? zoneTimeNow(zone, now, style) : '';
	return t ? `${hour} · ${t}` : hour;
}

/** Whether a day ("MM-DD") is inside summer time from `starts` to `ends` (in the south it runs over the new year). */
function inSummer(day: string, starts: string, ends: string): boolean {
	return starts <= ends ? day >= starts && day < ends : day >= starts || day < ends;
}

/** A group's offset from UTC now: as this browser knows its first place (exact to the minute), else by the data's dates
 *  (to the day). */
function groupOffsetNow(g: HourGroup, now: number): number {
	const s = g.hours.summer;
	if (!s) return g.hours.std;
	for (const zone of g.zones) {
		const o = zoneOffsetAt(now, zone);
		if (o === g.hours.std || o === s.offset) return o;
	}
	const day = monthDayAtOffset(now, g.hours.std);
	return s.starts && s.ends && inSummer(day, s.starts, s.ends) ? s.offset : g.hours.std;
}

/** A pointed hour's time words now: the hour, its first time, and the rest (the other time, said as the label says it).
 *  `first` is '' when HOPS's clock is unknown (`now` null); null for no hour. */
function hourTimeParts(map: ZoneMapData, band: number, now: number | null, style: DateStyle): { hour: string; first: string; rest: string } | null {
	const b = map.bands[band];
	if (!b) return null;
	const hour = offsetText(b.std);
	if (now === null) return { hour, first: '', rest: '' };
	const groups = b.groups.filter((g) => g.zones.some((z) => mayStandFor(map, z)));
	const offsets = new Set((groups.length ? groups : b.groups).map((g) => groupOffsetNow(g, now)));
	const summerTimes = [...offsets].filter((o) => o !== b.std).sort((x, y) => x - y).map((o) => formatTimeAtOffset(now, o, style));
	if (!summerTimes.length) return { hour, first: formatTimeAtOffset(now, b.std, style), rest: '' };
	if (!offsets.has(b.std)) return { hour, first: summerTimes.join(' or '), rest: ' (summer time is on)' };
	return { hour, first: formatTimeAtOffset(now, b.std, style), rest: ` (${summerTimes.join(' or ')} where summer time is on)` };
}

/**
 * What pointing at an hour on the map says (Task 191, owner 2026-11-27, HOPS's usual hover label): the hour and its time
 * now, "UTC+1 · 14:02"; when some of its places are on summer time now and some aren't, both, "UTC+1 · 14:02 (15:02
 * where summer time is on)"; when all are, "UTC-3:30 · 11:32 (summer time is on)". The hour alone when HOPS's clock is
 * unknown (`now` null). Only places that may stand for the hour count (none in Antarctica), unless none may. '' for no hour.
 */
export function hourTimeText(map: ZoneMapData, band: number, now: number | null, style: DateStyle = get(dateStyle)): string {
	const p = hourTimeParts(map, band, now, style);
	if (!p) return '';
	return p.first ? `${p.hour} · ${p.first}${p.rest}` : p.hour;
}

/**
 * The same time words for the keyboard's read-out, after "Time zone: UTC+1, with summer time." (review 1, finding 6): no
 * hour again and no middle dot, "15:02 there now", or "15:02 there now (16:02 where summer time is on)". '' when HOPS's
 * clock is unknown or for no hour: then the read-out says no time.
 */
export function hourTimeSaid(map: ZoneMapData, band: number, now: number | null, style: DateStyle = get(dateStyle)): string {
	const p = hourTimeParts(map, band, now, style);
	return p?.first ? `${p.first} there now${p.rest}` : '';
}
