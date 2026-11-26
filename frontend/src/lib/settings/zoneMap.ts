/**
 * The world map of Settings › Global settings › Time zone (Task 175): a shortcut to the text box, never
 * the only way in. The land outline and the cities are HOPS's own (written by
 * scripts/generate-zone-map.mjs from Natural Earth 1:110m and tzdata's zone1970.tab), loaded only when
 * the map is opened, so no dashboard ever carries them (tenet 4).
 *
 * Everything here works in the map's own units (tenths of a degree); the component turns a pointer's
 * place into them.
 */

/** One time zone's main city: its zone name and its place on the map. */
export interface ZoneCity {
	zone: string;
	x: number;
	y: number;
}

export interface ZoneMapData {
	width: number;
	height: number;
	/** The land, as one SVG path. */
	land: string;
	cities: ZoneCity[];
}

type Raw = { width?: unknown; height?: unknown; d?: unknown; cities?: unknown };

/** Fewer cities than this means the file is broken: tzdata has 300+ (a normally full list never passes short). */
const FEWEST_CITIES = 250;

/**
 * Checks the two files and puts them together. Throws a plain reason when they can't be used: a list that
 * is empty or short is a broken file, never "no cities".
 */
export function readZoneMap(land: Raw, zones: Raw): ZoneMapData {
	if (typeof land.d !== 'string' || land.d === '' || typeof land.width !== 'number' || typeof land.height !== 'number')
		throw new Error('the map outline is damaged');
	if (zones.width !== land.width || zones.height !== land.height) throw new Error("the map's cities don't fit its outline");
	if (!Array.isArray(zones.cities)) throw new Error("the map's list of cities is damaged");
	const cities: ZoneCity[] = [];
	for (const c of zones.cities) {
		if (!Array.isArray(c) || typeof c[0] !== 'string' || typeof c[1] !== 'number' || typeof c[2] !== 'number')
			throw new Error("the map's list of cities is damaged");
		cities.push({ zone: c[0], x: c[1], y: c[2] });
	}
	if (cities.length < FEWEST_CITIES) throw new Error(`the map has only ${cities.length} cities, not the 300 or so it should have`);
	return { width: land.width, height: land.height, land: land.d, cities };
}

/** Loads the map's two files (each its own chunk, fetched from HOPS only when the map is opened). */
export async function loadZoneMap(): Promise<ZoneMapData> {
	const [land, zones] = await Promise.all([import('./zoneMap/world-land.json'), import('./zoneMap/zone-cities.json')]);
	return readZoneMap(land.default as Raw, zones.default as Raw);
}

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

/**
 * The map's city for what is typed in the box: the zone itself ("Europe/London", any case, spaces read as
 * _), `exact`; or else the one city whose place name it is ("tokyo" → Asia/Tokyo), not exact (the box
 * still needs the whole zone name to save). null when it names no city on the map.
 */
export function cityFor(cities: readonly ZoneCity[], typed: string): { city: ZoneCity; exact: boolean } | null {
	const want = typed.trim().replace(/ +/g, '_').toLowerCase();
	if (!want) return null;
	const zone = cities.find((c) => c.zone.toLowerCase() === want);
	if (zone) return { city: zone, exact: true };
	const places = cities.filter((c) => placeName(c.zone).replace(/ /g, '_').toLowerCase() === want);
	return places.length === 1 ? { city: places[0], exact: false } : null;
}

/** A zone's place name, as people say it: "America/Argentina/Buenos_Aires" → "Buenos Aires". */
export function placeName(zone: string): string {
	return zone.slice(zone.lastIndexOf('/') + 1).replace(/_/g, ' ');
}
