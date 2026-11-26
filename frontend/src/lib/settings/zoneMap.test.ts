import { describe, it, expect } from 'vitest';
import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { readZoneMap, loadZoneMap, nearestCity, cityStep, cityFor, placeName, type ZoneCity } from './zoneMap';
// @ts-expect-error: a plain node build script, with no types of its own.
import * as gen from '../../../scripts/generate-zone-map.mjs';

// Task 175: the Time zone map's data (built in, from Natural Earth 1:110m and tzdata's zone1970.tab) and
// the pick logic: the nearest city, arrow-key moves, and what the box names.

const city = (zone: string, x: number, y: number): ZoneCity => ({ zone, x, y });
const LONDON = city('Europe/London', 1799, 325);
const PARIS = city('Europe/Paris', 1823, 351);
const TOKYO = city('Asia/Tokyo', 3197, 483);
const NEW_YORK = city('America/New_York', 1060, 433);
const CITIES = [LONDON, PARIS, TOKYO, NEW_YORK];

describe('the built-in map data', () => {
	it('loads: every zone1970.tab zone (312 in tzdata 2026f) and one land outline, the same size', async () => {
		const map = await loadZoneMap();
		expect(map.cities).toHaveLength(312);
		expect(map.width).toBe(3600);
		expect(map.height).toBe(1640);
		expect(map.land.startsWith('M')).toBe(true);
		expect(map.cities.find((c) => c.zone === 'Europe/London')).toEqual(LONDON);
		// Every city is on the map (inside its edges).
		for (const c of map.cities) {
			expect(c.x, c.zone).toBeGreaterThanOrEqual(0);
			expect(c.x, c.zone).toBeLessThanOrEqual(3600);
			expect(c.y, c.zone).toBeGreaterThanOrEqual(0);
			expect(c.y, c.zone).toBeLessThanOrEqual(1640);
		}
	});

	it('is current: node scripts/generate-zone-map.mjs --check passes (regenerate and commit it if not)', () => {
		const out = execFileSync(process.execPath, ['scripts/generate-zone-map.mjs', '--check'], { cwd: resolve(process.cwd()), encoding: 'utf8' });
		expect(out).toContain('up to date');
	}, 60_000);

	it("the generator reads HOPS's own copy of zone1970.tab, not the computer's", () => {
		expect(gen.ZONES_SRC).toBe(resolve(process.cwd(), 'scripts/zone-map/zone1970.tab'));
		expect(gen.TZDATA_VERSION).toBe('2026f');
	});
});

describe('damaged map data is said, never drawn as an empty map', () => {
	const land = { width: 3600, height: 1640, d: 'M0 0l1 0 0 1z' };
	const many = Array.from({ length: 300 }, (_, i) => [`Etc/Z${i}`, i, i]);
	it('a full list is read', () => {
		expect(readZoneMap(land, { width: 3600, height: 1640, cities: many }).cities).toHaveLength(300);
	});
	it('no outline, a damaged list, a short or empty list, or a list for another map are refused', () => {
		expect(() => readZoneMap({ ...land, d: '' }, { width: 3600, height: 1640, cities: many })).toThrow('the map outline is damaged');
		expect(() => readZoneMap(land, { width: 3600, height: 1640, cities: 'x' })).toThrow("the map's list of cities is damaged");
		expect(() => readZoneMap(land, { width: 3600, height: 1640, cities: [['a', 'b', 1], ...many] })).toThrow("the map's list of cities is damaged");
		expect(() => readZoneMap(land, { width: 3600, height: 1640, cities: [] })).toThrow('the map has only 0 cities, not the 300 or so it should have');
		expect(() => readZoneMap(land, { width: 3600, height: 1640, cities: many.slice(0, 10) })).toThrow('only 10 cities');
		expect(() => readZoneMap(land, { width: 1800, height: 1640, cities: many })).toThrow("the map's cities don't fit its outline");
	});
});

describe('the nearest city', () => {
	it('a click picks the nearest city, with how far it is', () => {
		expect(nearestCity(CITIES, 1795, 330)).toEqual({ city: LONDON, distance: Math.hypot(4, 5) });
		expect(nearestCity(CITIES, 1820, 349)?.city).toBe(PARIS);
		expect(nearestCity(CITIES, 3000, 900)?.city).toBe(TOKYO);
	});
	it('no cities: nothing', () => {
		expect(nearestCity([], 1, 1)).toBeNull();
	});
});

describe('arrow keys', () => {
	it('move to the nearest city in that direction, and stay at the edge', () => {
		expect(cityStep(CITIES, LONDON, 'right')).toBe(PARIS);
		expect(cityStep(CITIES, PARIS, 'right')).toBe(TOKYO);
		expect(cityStep(CITIES, TOKYO, 'right')).toBeNull();
		expect(cityStep(CITIES, LONDON, 'left')).toBe(NEW_YORK);
		expect(cityStep(CITIES, LONDON, 'down')).toBe(PARIS);
		expect(cityStep(CITIES, PARIS, 'up')).toBe(LONDON);
	});
});

describe('what is typed in the box marks its city', () => {
	it('a whole zone name, any case: exact', () => {
		expect(cityFor(CITIES, 'Asia/Tokyo')).toEqual({ city: TOKYO, exact: true });
		expect(cityFor(CITIES, ' asia/tokyo ')).toEqual({ city: TOKYO, exact: true });
		expect(cityFor(CITIES, 'America/New York')).toEqual({ city: NEW_YORK, exact: true });
	});
	it('a place name alone marks its city, but is not the zone (the box still needs the whole name)', () => {
		expect(cityFor(CITIES, 'Tokyo')).toEqual({ city: TOKYO, exact: false });
		expect(cityFor(CITIES, 'new york')).toEqual({ city: NEW_YORK, exact: false });
	});
	it('nothing, or a zone with no city of its own on the map: none', () => {
		expect(cityFor(CITIES, '')).toBeNull();
		expect(cityFor(CITIES, 'Europe/Amsterdam')).toBeNull();
		expect(cityFor(CITIES, 'UTC')).toBeNull();
	});
	it('a place name that two zones share marks neither', () => {
		expect(cityFor([...CITIES, city('Etc/Tokyo', 1, 1)], 'Tokyo')).toBeNull();
	});
	it('place names read as people say them', () => {
		expect(placeName('America/Argentina/Buenos_Aires')).toBe('Buenos Aires');
		expect(placeName('Europe/London')).toBe('London');
	});
});

describe('the generator', () => {
	it('reads ISO 6709 places, with or without seconds', () => {
		const [lat, lon] = gen.parseCoords('+513030-0000731');
		expect(lat).toBeCloseTo(51.5083, 3);
		expect(lon).toBeCloseTo(-0.1253, 3);
		expect(gen.parseCoords('-3352+15113')).toEqual([-(33 + 52 / 60), 151 + 13 / 60]);
		expect(() => gen.parseCoords('51N')).toThrow('unreadable coordinates');
	});
	it('places a city in tenths of a degree from 180°W and from the top edge', () => {
		expect(gen.project(-180, 84)).toEqual([0, 0]);
		expect(gen.project(180, -80)).toEqual([3600, 1640]);
		// South of the bottom edge: drawn on it.
		expect(gen.project(0, -90)).toEqual([1800, 1640]);
	});
	it('refuses a zone listed twice, a damaged line, and a short list', () => {
		expect(() => gen.zoneCities('AD\t+4230+00131\tEurope/Andorra\nAD\t+4230+00131\tEurope/Andorra\n')).toThrow('listed twice');
		expect(() => gen.zoneCities('AD\t+4230+00131\n')).toThrow('has 2 columns');
		const land = readFileSync(gen.LAND_SRC, 'utf8');
		expect(() => gen.build(land, 'AD\t+4230+00131\tEurope/Andorra\n')).toThrow('only 1 zones read from zone1970.tab: refusing to write a short list');
	});
	it('draws a ring that crosses the 180° line in one piece, twice (once each side), never as a line across the map', () => {
		const fiji = [[179, -16], [-179, -16], [-179, -18], [179, -18], [179, -16]];
		const copies = gen.unwrapRing(fiji);
		expect(copies).toHaveLength(2);
		expect(copies[0].map((p: number[]) => p[0])).toEqual([179, 181, 181, 179, 179]);
		expect(copies[1].map((p: number[]) => p[0])).toEqual([-181, -179, -179, -181, -181]);
		// A ring that goes all the way round (Antarctica, closed along the pole) is drawn as it is.
		const pole = [[-180, -85], [0, -85], [180, -85], [180, -90], [-180, -90], [-180, -85]];
		expect(gen.unwrapRing(pole)).toEqual([pole]);
		// The built outline has no step as wide as half the map.
		const d = gen.landPath(gen.landRings(JSON.parse(readFileSync(gen.LAND_SRC, 'utf8'))));
		const steps = d.replace(/M[^l]*l/g, ' ').replace(/z/g, ' ').match(/-?\d+/g)!.map(Number);
		for (let i = 0; i < steps.length; i += 2) expect(Math.abs(steps[i])).toBeLessThan(1800);
	});
});
