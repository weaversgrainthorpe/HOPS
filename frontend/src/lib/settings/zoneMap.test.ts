import { describe, it, expect, vi } from 'vitest';
import { execFileSync, spawnSync } from 'node:child_process';
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { gzipSync, deflateRawSync } from 'node:zlib';
import {
	readZoneMap,
	loadZoneMap,
	fetchMapFile,
	ZONE_MAP_FILES,
	nearestCity,
	cityStep,
	cityFor,
	FEWEST_LINKS,
	minuteNow,
	zoneLabel,
	readPath,
	insideRings,
	zoneAt,
	hitAt,
	type ZoneCity,
	type ZoneMapData
} from './zoneMap';
// Plain node build scripts (their types are inferred from the JavaScript).
import * as gen from '../../../scripts/generate-zone-map.mjs';
import { readMapFileFromDisk } from '../../test/zoneMapFiles';
import * as refresh from '../../../scripts/zone-map/refresh-zone-shapes.mjs';

// Tasks 175 and 176: the Time zone map's data (built in: every zone's area from timezone-boundary-builder,
// © OpenStreetMap contributors, ODbL; the cities from tzdata's zone1970.tab) and the pick logic: inside
// an area, else the nearest dot, else open sea; arrow-key moves; and what the box names.

const city = (zone: string, x: number, y: number): ZoneCity => ({ zone, x, y });
const LONDON = city('Europe/London', 1799, 325);
const PARIS = city('Europe/Paris', 1823, 351);
const TOKYO = city('Asia/Tokyo', 3197, 483);
const NEW_YORK = city('America/New_York', 1060, 433);
const CITIES = [LONDON, PARIS, TOKYO, NEW_YORK];
const FRONTEND = resolve(process.cwd());

/** A point inside `zone`'s area near (x, y)'s box, found by walking the box (for a test only). */
function pointInside(map: ZoneMapData, zone: string, pick: (box: number[]) => boolean): [number, number] {
	const shape = map.shapes.find((s) => s.zone === zone)!;
	for (const ring of shape.rings) {
		const xs = ring.filter((_, i) => i % 2 === 0);
		const ys = ring.filter((_, i) => i % 2 === 1);
		const box = [Math.min(...xs), Math.min(...ys), Math.max(...xs), Math.max(...ys)];
		if (!pick(box)) continue;
		for (let x = box[0]; x <= box[2]; x++) for (let y = box[1]; y <= box[3]; y++) if (insideRings(shape.rings, x + 0.5, y + 0.5)) return [x + 0.5, y + 0.5];
	}
	throw new Error(`no point inside ${zone}`);
}

describe("fetching the map's two files", () => {
	it('fetches both from HOPS when the map is loaded, and reads them', async () => {
		const asked: string[] = [];
		const fetchSpy = vi.fn(async (url: string) => {
			asked.push(url);
			return new Response(JSON.stringify(await readMapFileFromDisk(url)), { status: 200 });
		});
		vi.stubGlobal('fetch', fetchSpy);
		try {
			const map = await loadZoneMap();
			expect(asked).toEqual([...ZONE_MAP_FILES]);
			expect(map.cities).toHaveLength(312);
		} finally {
			vi.unstubAllGlobals();
		}
	});
	it("an answer that isn't the file, or isn't readable, is said, never read as an empty map", async () => {
		vi.stubGlobal('fetch', vi.fn(async () => new Response('Offline', { status: 503 })));
		try {
			// The service worker's 503 "Offline" (or a proxy's 502/503/504): HOPS is out of reach.
			await expect(fetchMapFile(ZONE_MAP_FILES[0])).rejects.toThrow("HOPS couldn't be reached");
			await expect(loadZoneMap()).rejects.toThrow("HOPS couldn't be reached");
			vi.stubGlobal('fetch', vi.fn(async () => Promise.reject(new TypeError('Failed to fetch'))));
			await expect(fetchMapFile(ZONE_MAP_FILES[0])).rejects.toThrow("HOPS couldn't be reached");
			// HOPS answered, but not with the file.
			vi.stubGlobal('fetch', vi.fn(async () => new Response('not here', { status: 404 })));
			await expect(fetchMapFile(ZONE_MAP_FILES[0])).rejects.toThrow("HOPS didn't send the map's data");
			vi.stubGlobal('fetch', vi.fn(async () => new Response('<html>sign in</html>', { status: 200 })));
			await expect(fetchMapFile(ZONE_MAP_FILES[1])).rejects.toThrow("the map's data is damaged");
		} finally {
			vi.unstubAllGlobals();
		}
	});
});

describe('the built-in map data', () => {
	it('loads: every zone1970.tab zone (312 in tzdata 2026f) as a city, and every one with its own area', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(map.cities).toHaveLength(312);
		expect(map.shapes).toHaveLength(312);
		expect(map.width).toBe(3600);
		expect(map.height).toBe(1640);
		expect(map.cities.find((c) => c.zone === 'Europe/London')).toEqual(LONDON);
		// Every city and every area is on the map (inside its edges).
		for (const c of map.cities) {
			expect(c.x, c.zone).toBeGreaterThanOrEqual(0);
			expect(c.x, c.zone).toBeLessThanOrEqual(3600);
			expect(c.y, c.zone).toBeGreaterThanOrEqual(0);
			expect(c.y, c.zone).toBeLessThanOrEqual(1640);
		}
		for (const s of map.shapes) {
			expect(s.box[0], s.zone).toBeGreaterThanOrEqual(0);
			expect(s.box[2], s.zone).toBeLessThanOrEqual(3600);
		}
	});

	it('ships the zones tzdata links to one it lists, each to the zone whose area it is drawn in (Europe/Amsterdam → Europe/Brussels)', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(map.links['Europe/Amsterdam']).toBe('Europe/Brussels');
		expect(map.links['Europe/Kiev']).toBe('Europe/Kyiv');
		const cities = new Set(map.cities.map((c) => c.zone));
		for (const [from, to] of Object.entries(map.links)) {
			expect(cities.has(to), `${from} → ${to}`).toBe(true);
			expect(cities.has(from), from).toBe(false);
		}
		// UTC and its other names are no place: not linked to one.
		expect(map.links.UTC).toBeUndefined();
		expect(map.links['Etc/UTC']).toBeUndefined();
	});

	it("every time zone HOPS's server offers has its own area or city on the map, or a link to one; only UTC has neither", async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		const go = readFileSync(resolve(FRONTEND, '../backend/internal/hopstime/zones_gen.go'), 'utf8');
		const offered = [...go.matchAll(/^\t"([^"]+)",$/gm)].map((m) => m[1]);
		expect(offered.length).toBeGreaterThan(400);
		const cities = new Set(map.cities.map((c) => c.zone));
		const neither = offered.filter((z) => !cities.has(z) && !(z in map.links));
		expect(neither).toEqual(['UTC']);
	});

	it('is current: node scripts/generate-zone-map.mjs --check passes (regenerate and commit it if not)', () => {
		const out = execFileSync(process.execPath, ['scripts/generate-zone-map.mjs', '--check'], { cwd: FRONTEND, encoding: 'utf8' });
		expect(out).toContain('up to date');
		expect(out).toContain('312 zones with a shape, 0 with a dot only');
	}, 60_000);

	it("the generator reads HOPS's own copies (the zone shapes and zone1970.tab), not the computer's", () => {
		expect(gen.ZONES_SRC).toBe(resolve(FRONTEND, 'scripts/zone-map/zone1970.tab'));
		expect(gen.SHAPES_SRC).toBe(resolve(FRONTEND, 'scripts/zone-map/zone-shapes-2026f.json'));
		expect(gen.TZDATA_VERSION).toBe('2026f');
		expect(refresh.RELEASE).toBe(gen.TZDATA_VERSION);
	});

	it('is small enough for a Pi Zero: the zone shapes at most 350 KB, and 130 KB gzipped', () => {
		const text = readFileSync(resolve(FRONTEND, 'src/lib/settings/zoneMap/zone-shapes.json'));
		expect(text.length).toBeLessThanOrEqual(350 * 1024);
		expect(gzipSync(text, { level: 9 }).length).toBeLessThanOrEqual(130 * 1024);
		// Not so coarse that the borders can't be picked by (below about 120 KB they are).
		expect(text.length).toBeGreaterThan(120 * 1024);
		// The cities, with the zones linked to them (Task 182): small beside the shapes.
		const cities = readFileSync(resolve(FRONTEND, 'src/lib/settings/zoneMap/zone-cities.json'));
		expect(cities.length).toBeLessThanOrEqual(30 * 1024);
		expect(gzipSync(cities, { level: 9 }).length).toBeLessThanOrEqual(10 * 1024);
	});

	// A city on a border, once thinned and rounded to a tenth of a degree, can land just over it, in its
	// neighbour (or, for Gibraltar, just off its own small area). Each zone here still has its own area
	// to click in, and a click on the dot itself picks the dot's own zone (the dot comes first).
	const CITY_OVER_ITS_BORDER: Record<string, string | null> = {
		'Asia/Nicosia': 'Asia/Famagusta', // both on the line through Nicosia
		'Asia/Famagusta': 'Asia/Nicosia',
		'Europe/Gibraltar': null, // off its tiny area, in the sea: the dot picks it
		'America/Ojinaga': 'America/Chicago', // on the Rio Grande, the border with Texas
		'America/Bahia_Banderas': 'America/Mexico_City',
		'America/Detroit': 'America/Toronto', // on the Detroit river, the border with Canada
		'America/Indiana/Marengo': 'America/Kentucky/Louisville',
		'America/Indiana/Vevay': 'America/New_York', // on the Ohio river
		'America/Menominee': 'America/Chicago' // on the river that is the border with Wisconsin
	};

	// On a 720 px wide map, one screen pixel is 5 map units: 30 px to reach a dot from the sea, 6 px to be on it.
	const NEAR = 30 * 5;
	const ON_DOT = 6 * 5;

	it("each city is inside its own zone's area, but for the few on a border (listed)", async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		for (const c of map.cities) {
			if (c.zone in CITY_OVER_ITS_BORDER) {
				expect(zoneAt(map.shapes, c.x, c.y)?.zone ?? null, c.zone).toBe(CITY_OVER_ITS_BORDER[c.zone]);
			} else {
				expect(hitAt(map, c.x, c.y, NEAR), c.zone).toEqual({ city: c, by: 'area' });
			}
			// A click on any city's dot picks that city, wherever the dot sits.
			expect(hitAt(map, c.x, c.y, NEAR, ON_DOT), c.zone).toEqual({ city: c, by: 'dot' });
		}
	});

	it('a click on Detroit\'s dot picks America/Detroit, though the dot sits over the river in Toronto\'s area; off the dot, the area', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		const detroit = map.cities.find((c) => c.zone === 'America/Detroit')!;
		expect(zoneAt(map.shapes, detroit.x, detroit.y)?.zone).toBe('America/Toronto');
		expect(hitAt(map, detroit.x + 3, detroit.y - 3, NEAR, ON_DOT)?.city?.zone).toBe('America/Detroit');
		// 84°W 47°N, northern Ontario, far from any dot: the area.
		expect(hitAt(map, 960, 370, NEAR, ON_DOT)).toMatchObject({ city: { zone: 'America/Toronto' }, by: 'area' });
		// 84.5°W 45.5°N, the top of Michigan's lower peninsula, away from every dot: Detroit by its area.
		expect(hitAt(map, 955, 385, NEAR, ON_DOT)).toMatchObject({ city: { zone: 'America/Detroit' }, by: 'area' });
	});

	it('Nicosia and Famagusta, whose dots each sit in the other\'s area: a click on each dot picks its own zone', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		for (const zone of ['Asia/Nicosia', 'Asia/Famagusta']) {
			const c = map.cities.find((x) => x.zone === zone)!;
			expect(zoneAt(map.shapes, c.x, c.y)?.zone).not.toBe(zone);
			expect(hitAt(map, c.x, c.y, NEAR, ON_DOT)).toEqual({ city: c, by: 'dot' });
		}
	});

	it('the sector of Antarctica no time zone covers is drawn as land, and a click there is said as that', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(map.unzoned).not.toBeNull();
		// 11°W 79°S, inside the sector (17°W to 5.5°W).
		expect(hitAt(map, 1690, 1620, 30 * 5, 6 * 5)).toEqual({ city: null, by: 'unzoned' });
		expect(zoneAt(map.shapes, 1690, 1620)).toBeNull();
	});

	it("Marie Byrd Land (no zone; its land from Natural Earth) gives the Antarctica message; the Ross Sea is still open sea", async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		// 120°W 78°S and 110°W 79°S: land no zone covers.
		expect(hitAt(map, 600, 1620, 30 * 5, 6 * 5)).toEqual({ city: null, by: 'unzoned' });
		expect(hitAt(map, 700, 1630, 30 * 5, 6 * 5)).toEqual({ city: null, by: 'unzoned' });
		// 175°W 72°S, the Ross Sea, far from every dot: sea in Natural Earth and in every zone.
		expect(zoneAt(map.shapes, 50, 1560)).toBeNull();
		expect(hitAt(map, 50, 1560, 30 * 5, 6 * 5)).toBeNull();
	});

	it('a click inside Ireland, away from Dublin, picks Europe/Dublin; inside Great Britain, Europe/London', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		// 8.5°W 52.7°N, County Limerick.
		expect(hitAt(map, 1715, 313, 1)?.city?.zone).toBe('Europe/Dublin');
		// 1.5°W 53°N, the English Midlands.
		expect(hitAt(map, 1785, 310, 1)?.city?.zone).toBe('Europe/London');
		// Kenya, Bolivia and Thailand have their own zones too.
		expect(hitAt(map, 2180, 840, 1)?.city?.zone).toBe('Africa/Nairobi'); // 38°E 0°
		expect(hitAt(map, 1150, 1010, 1)?.city?.zone).toBe('America/La_Paz'); // 65°W 17°S
		expect(hitAt(map, 2810, 680, 1)?.city?.zone).toBe('Asia/Bangkok'); // 101°E 16°N
	});

	it('the 180° line: Fiji is drawn and picked on both sides of it, and no edge runs across the map', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		const west = pointInside(map, 'Pacific/Fiji', (b) => b[2] > 3500); // just west of 180°
		const east = pointInside(map, 'Pacific/Fiji', (b) => b[0] < 100); // just east of it
		expect(hitAt(map, west[0], west[1], 1)?.city?.zone).toBe('Pacific/Fiji');
		expect(hitAt(map, east[0], east[1], 1)?.city?.zone).toBe('Pacific/Fiji');
		// So are Chukotka, Kiribati and New Zealand.
		for (const zone of ['Asia/Anadyr', 'Pacific/Tarawa', 'Pacific/Auckland']) {
			const s = map.shapes.find((z) => z.zone === zone)!;
			expect(s.box[0], zone).toBeLessThan(100);
			expect(s.box[2], zone).toBeGreaterThan(3500);
		}
		// The source is cut at ±180°: no step is half the map wide, but along the bottom edge (Antarctica).
		for (const s of map.shapes)
			for (const r of s.rings)
				for (let i = 2; i < r.length; i += 2)
					if (Math.abs(r[i] - r[i - 2]) >= 1800) expect([r[i + 1], r[i - 1]], s.zone).toEqual([1640, 1640]);
	});
});

describe('damaged map data is said, never drawn as an empty map', () => {
	const SQUARE = 'M0 0l10 0 0 10-10 0z';
	const many = Array.from({ length: 300 }, (_, i) => [`Etc/Z${i}`, i, i]);
	const shapes = (n = 300) => ({ width: 3600, height: 1640, zones: many.slice(0, n).map(([z]) => [z, SQUARE]) });
	// A full set of links (the built-in map has 237): Etc/Old<i> → Etc/Z<i>.
	const fullLinks = Object.fromEntries(Array.from({ length: 200 }, (_, i) => [`Etc/Old${i}`, `Etc/Z${i}`]));
	const cities = { width: 3600, height: 1640, cities: many, links: fullLinks };
	it("the linked zones: read; missing, damaged, or linked to no city on the map: \"the map's list of cities is damaged\"", () => {
		expect(readZoneMap(shapes(), cities).links).toEqual(fullLinks);
		const damaged = "the map's list of cities is damaged";
		// None, or far fewer than normal: a damaged file, never "no zone is linked".
		expect(() => readZoneMap(shapes(), { ...cities, links: {} })).toThrow(damaged);
		const short = Object.fromEntries(Object.entries(fullLinks).slice(0, 199));
		expect(() => readZoneMap(shapes(), { ...cities, links: short })).toThrow(damaged);
		expect(() => readZoneMap(shapes(), { ...cities, links: undefined })).toThrow(damaged);
		expect(() => readZoneMap(shapes(), { ...cities, links: ['x'] })).toThrow(damaged);
		expect(() => readZoneMap(shapes(), { ...cities, links: { ...fullLinks, 'Etc/Old0': 7 } })).toThrow(damaged);
		expect(() => readZoneMap(shapes(), { ...cities, links: { ...fullLinks, 'Etc/Old0': 'Mars/Olympus_Mons' } })).toThrow(damaged);
	});
	it('a full set is read', () => {
		const map = readZoneMap(shapes(), cities);
		expect(map.cities).toHaveLength(300);
		expect(map.shapes).toHaveLength(300);
		expect(map.shapes[0].box).toEqual([0, 0, 10, 10]);
	});
	it('no shapes, damaged shapes, or a shape for a zone with no city: "the map\'s time zone shapes are damaged"', () => {
		const damaged = "the map's time zone shapes are damaged";
		expect(() => readZoneMap({ width: 3600, height: 1640 }, cities)).toThrow(damaged);
		expect(() => readZoneMap({ ...shapes(), zones: 'x' }, cities)).toThrow(damaged);
		expect(() => readZoneMap({ ...shapes(), zones: [['Etc/Z0', 'M0 0 L5 5'], ...shapes().zones] }, cities)).toThrow(damaged);
		expect(() => readZoneMap({ ...shapes(), zones: [['Etc/Z0', 7], ...shapes().zones] }, cities)).toThrow(damaged);
		expect(() => readZoneMap({ ...shapes(), zones: [['Mars/Olympus_Mons', SQUARE], ...shapes().zones] }, cities)).toThrow(damaged);
	});
	it('a long ring with one stray character near its end is refused as damaged, at once (never a hang)', () => {
		const steps = Array.from({ length: 400 }, (_, i) => (i % 2 ? '-12 34' : ' 56 -78')).join('');
		const good = `M100 200l${steps}z`;
		expect(readPath(good).rings[0]).toHaveLength(2 + 800);
		const bad = `M100 200l${steps.slice(0, -6)}x${steps.slice(-6)}z`;
		const started = performance.now();
		expect(() => readPath(bad)).toThrow("the map's time zone shapes are damaged");
		expect(() => readPath(`M100 200l${steps}1.5z`)).toThrow("the map's time zone shapes are damaged");
		expect(performance.now() - started, 'refused quickly').toBeLessThan(200);
		// Its file is said as damaged, not drawn.
		expect(() => readZoneMap({ ...shapes(), zones: [['Etc/Z0', bad], ...shapes().zones.slice(1)] }, cities)).toThrow("the map's time zone shapes are damaged");
	});
	it('land with no time zone, when the file has it, must be a readable outline', () => {
		expect(readZoneMap({ ...shapes(), unzoned: SQUARE }, cities).unzoned?.box).toEqual([0, 0, 10, 10]);
		expect(readZoneMap({ ...shapes(), unzoned: '' }, cities).unzoned).toBeNull();
		expect(() => readZoneMap({ ...shapes(), unzoned: 'M0 0 x' }, cities)).toThrow("the map's time zone shapes are damaged");
		expect(() => readZoneMap({ ...shapes(), unzoned: 7 }, cities)).toThrow("the map's time zone shapes are damaged");
	});
	it('the same zone twice is a damaged file, never drawn', () => {
		expect(() => readZoneMap({ ...shapes(), zones: [...shapes().zones, ['Etc/Z0', SQUARE]] }, cities)).toThrow("the map's time zone shapes are damaged");
	});
	it('far fewer shapes than normal, or none: refused, with the count', () => {
		expect(() => readZoneMap(shapes(0), cities)).toThrow("the map has only 0 time zone shapes, not the 300 or so it should have");
		expect(() => readZoneMap(shapes(249), cities)).toThrow("the map has only 249 time zone shapes, not the 300 or so it should have");
		expect(readZoneMap(shapes(250), cities).shapes).toHaveLength(250);
	});
	it('a damaged city list, a short or empty one, or one for another map are refused', () => {
		expect(() => readZoneMap(shapes(), { ...cities, cities: 'x' })).toThrow("the map's list of cities is damaged");
		expect(() => readZoneMap(shapes(), { ...cities, cities: [['a', 'b', 1], ...many] })).toThrow("the map's list of cities is damaged");
		expect(() => readZoneMap(shapes(), { ...cities, cities: [] })).toThrow('the map has only 0 cities, not the 300 or so it should have');
		expect(() => readZoneMap(shapes(), { ...cities, cities: many.slice(0, 10) })).toThrow('only 10 cities');
		expect(() => readZoneMap(shapes(), { ...cities, width: 1800 })).toThrow("the map's cities don't fit its time zone shapes");
	});
});

describe('inside an area', () => {
	// A square 0–10 with a square hole 4–6 (a lake, or a zone inside another), and a second square 20–30.
	const d = 'M0 0l10 0 0 10-10 0zM4 4l2 0 0 2-2 0zM20 20l10 0 0 10-10 0z';
	it('reads an outline the generator writes', () => {
		const { rings, box } = readPath(d);
		expect(rings).toHaveLength(3);
		expect(rings[0]).toEqual([0, 0, 10, 0, 10, 10, 0, 10]);
		expect(box).toEqual([0, 0, 30, 30]);
		expect(readPath('M5 5l-3-4 6 0z').rings[0]).toEqual([5, 5, 2, 1, 8, 1]);
	});
	it('the even-odd rule: inside, in the hole (out), in the second piece (in), outside (out)', () => {
		const { rings } = readPath(d);
		expect(insideRings(rings, 2, 2)).toBe(true);
		expect(insideRings(rings, 5, 5)).toBe(false);
		expect(insideRings(rings, 25, 25)).toBe(true);
		expect(insideRings(rings, 15, 15)).toBe(false);
		expect(insideRings(rings, -1, 5)).toBe(false);
	});
	it('the zone whose area it is; a zone inside the hole wins there', () => {
		const outer = { zone: 'A/Outer', d, ...readPath(d) };
		const inner = { zone: 'A/Inner', d: 'M4 4l2 0 0 2-2 0z', ...readPath('M4 4l2 0 0 2-2 0z') };
		expect(zoneAt([outer, inner], 2, 2)?.zone).toBe('A/Outer');
		expect(zoneAt([outer, inner], 5, 5)?.zone).toBe('A/Inner');
		expect(zoneAt([outer, inner], 50, 50)).toBeNull();
	});
	it('what a click picks: on a dot, its city; else inside an area, that zone; else the nearest dot within reach; else nothing', () => {
		const sq = 'M1700 300l100 0 0 100-100 0z';
		const ice = 'M2000 1500l100 0 0 100-100 0z';
		const map: ZoneMapData = {
			width: 3600,
			height: 1640,
			shapes: [{ zone: 'Europe/Paris', d: sq, ...readPath(sq) }],
			unzoned: { d: ice, ...readPath(ice) },
			cities: CITIES,
			links: {} // a click is decided by the dots and areas; the links only name where a zone is drawn
		};
		// On London's dot, inside Paris's area: London.
		expect(hitAt(map, 1798, 326, 30, 5)).toEqual({ city: LONDON, by: 'dot' });
		// Inside Paris's area, off London's dot though nearer it than Paris's.
		expect(hitAt(map, 1790, 320, 30, 5)).toEqual({ city: PARIS, by: 'area' });
		// Off every area (Tokyo has a dot only here): the nearest dot within reach.
		expect(hitAt(map, 3180, 470, 30, 5)).toEqual({ city: TOKYO, by: 'near' });
		// Land no time zone covers: said as that, never as sea.
		expect(hitAt(map, 2050, 1550, 30, 5)).toEqual({ city: null, by: 'unzoned' });
		// Open sea.
		expect(hitAt(map, 2600, 1200, 30, 5)).toBeNull();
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

describe("the row's zone marks its city", () => {
	it('the zone itself marks its city', () => {
		expect(cityFor(CITIES, 'Asia/Tokyo')).toBe(TOKYO);
		expect(cityFor(CITIES, 'America/New_York')).toBe(NEW_YORK);
	});
	it('nothing, a place name alone (nothing is typed any more), or a zone with no city of its own on the map: none', () => {
		expect(cityFor(CITIES, '')).toBeNull();
		expect(cityFor(CITIES, 'Tokyo')).toBeNull();
		expect(cityFor(CITIES, 'Europe/Amsterdam')).toBeNull();
		expect(cityFor(CITIES, 'UTC')).toBeNull();
	});
});

// Task 182: the Time zone row shows its zone as a label (no box): the zone and its time now, and whether it is
// the computer HOPS runs on's own.
describe("the Time zone row's label", () => {
	const AT = Date.parse('2026-11-26T14:02:00Z');
	it('always the zone and the time there now, wherever the zone came from (the row\'s note says that)', () => {
		expect(zoneLabel('Europe/London', AT)).toBe('Europe/London (14:02 there now)');
		expect(zoneLabel('Asia/Tokyo', AT)).toBe('Asia/Tokyo (23:02 there now)');
		expect(zoneLabel('UTC', AT)).toBe('UTC (14:02 there now)');
	});
	it("a zone this browser can't show times in: the name alone, never a wrong time", () => {
		expect(zoneLabel('Mars/Olympus_Mons', AT)).toBe('Mars/Olympus_Mons');
	});
});

describe('the time now, a minute at a time', () => {
	it("moves on at each minute's turn while something shows it, and stops when nothing does", async () => {
		vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'] });
		try {
			vi.setSystemTime(new Date('2026-11-26T12:00:50Z'));
			const seen: number[] = [];
			const stop = minuteNow.subscribe((t) => seen.push(t));
			expect(seen).toEqual([Date.parse('2026-11-26T12:00:50Z')]);
			await vi.advanceTimersByTimeAsync(11_000);
			expect(seen).toHaveLength(2);
			expect(new Date(seen[1]).toISOString().slice(11, 16)).toBe('12:01');
			stop();
			expect(vi.getTimerCount()).toBe(0);
		} finally {
			vi.useRealTimers();
		}
	});
});

/** A small TopoJSON of square zones (one arc each), for the generator. */
function topo(zones: string[]) {
	return JSON.stringify({
		type: 'Topology',
		transform: { scale: [1, 1], translate: [-180, -90] },
		objects: { zones: { type: 'GeometryCollection', geometries: zones.map((z, i) => ({ type: 'Polygon', arcs: [[i]], properties: { tzid: z } })) } },
		arcs: zones.map((_, i) => [[i, 100], [5, 0], [0, 5], [-5, 0], [0, -5]])
	});
}

describe('the generator', () => {
	const TAB = readFileSync(gen.ZONES_SRC, 'utf8');
	const BACKWARD = readFileSync(refresh.BACKWARD_SRC, 'utf8');
	const tabZones = gen.zoneCities(TAB).map((c: unknown[]) => String(c[0]));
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
		expect(() => gen.build(topo(tabZones), 'AD\t+4230+00131\tEurope/Andorra\n')).toThrow('only 1 zones read from zone1970.tab: refusing to write a short list');
	});
	it('writes every zone as a path, and says which have a dot only', () => {
		const built = gen.build(topo(tabZones.slice(0, 300)), TAB);
		expect(built.shapes).toBe(300);
		expect(built.dotOnly).toEqual(tabZones.slice(300));
		const out = JSON.parse(built['zone-shapes.json']);
		expect(out.zones[0]).toEqual([tabZones[0], 'M0 740l50 0 0-50-50 0z']);
		expect(out.source).toContain('OpenStreetMap');
		expect(out.unzoned).toBe('');
		expect(built.unzoned).toBe(false);
	});
	it('land with no time zone is written as its own outline, never as a zone', () => {
		const built = gen.build(topo([...tabZones, gen.NO_ZONE]), TAB);
		expect(built.shapes).toBe(312);
		expect(built.unzoned).toBe(true);
		const out = JSON.parse(built['zone-shapes.json']);
		expect(out.unzoned).toMatch(/^M\d+ \d+l/);
		expect(out.zones.map((z: string[]) => z[0])).not.toContain(gen.NO_ZONE);
		expect(gen.NO_ZONE).toBe(refresh.NO_ZONE);
	});
	it("writes the zones tzdata's backward links to a listed zone, by the refresh's own renaming (links to links followed)", () => {
		const built = gen.build(topo(tabZones), TAB, BACKWARD);
		const out = JSON.parse(built['zone-cities.json']);
		expect(out.links['Europe/Amsterdam']).toBe('Europe/Brussels');
		// Australia/ACT links to Australia/Sydney.
		expect(out.links['Australia/ACT']).toBe('Australia/Sydney');
		// A made-up chain: Etc/Two → Etc/One → Europe/London.
		const chain = gen.build(topo(tabZones), TAB, `${BACKWARD}\nLink\tEurope/London\tEtc/One\nLink\tEtc/One\tEtc/Two\nLink\tEtc/UTC\tHops/Nowhere\n`);
		const linked = JSON.parse(chain['zone-cities.json']).links;
		expect([linked['Etc/One'], linked['Etc/Two']]).toEqual(['Europe/London', 'Europe/London']);
		expect(chain.notPlaces).toContain('Hops/Nowhere');
		expect(linked['Hops/Nowhere']).toBeUndefined();
	});
	it('an empty, unreadable or far short backward is refused with the count, never written as "no zone is linked"', () => {
		expect(() => gen.build(topo(tabZones), TAB, '')).toThrow('only 0 zone links read from backward: refusing to write a short list');
		expect(() => gen.build(topo(tabZones), TAB, '\u0000garbage\nnot a link file\n')).toThrow('only 0 zone links read from backward');
		const short = BACKWARD.split('\n').filter((l) => l.startsWith('Link')).slice(0, 150).join('\n');
		expect(() => gen.build(topo(tabZones), TAB, short)).toThrow(/only \d+ zone links read from backward: refusing to write a short list/);
		// The floor is the same on both sides: what the generator writes, the page reads.
		expect(gen.FEWEST_LINKS).toBe(FEWEST_LINKS);
	});
	it('a shape whose zone isn\'t in zone1970.tab fails the build, naming it', () => {
		expect(() => gen.build(topo([...tabZones, 'Europe/Amsterdam']), TAB)).toThrow('unrecognised zone "Europe/Amsterdam" in the zone shapes: zone1970.tab has no such zone');
	});
	it('far fewer shapes than normal, or none, are refused with the count, never written', () => {
		expect(() => gen.build(topo(tabZones.slice(0, 279)), TAB)).toThrow('only 279 zones have a shape, not the 280 or more there should be: refusing to write them');
		expect(() => gen.build(topo([]), TAB)).toThrow('only 0 zones have a shape');
		expect(() => gen.build('{"not":', TAB)).toThrow('the zone shapes file is damaged');
	});
	it('--check with an output out of date: exit 1, "out of date — run: npm run zonemap"', () => {
		const dir = mkdtempSync(join(tmpdir(), 'hops-zonemap-'));
		try {
			mkdirSync(join(dir, 'scripts', 'zone-map'), { recursive: true });
			mkdirSync(join(dir, 'src', 'lib', 'settings', 'zoneMap'), { recursive: true });
			copyFileSync(resolve(FRONTEND, 'scripts/generate-zone-map.mjs'), join(dir, 'scripts', 'generate-zone-map.mjs'));
			copyFileSync(gen.ZONES_SRC, join(dir, 'scripts', 'zone-map', 'zone1970.tab'));
			copyFileSync(gen.SHAPES_SRC, join(dir, 'scripts', 'zone-map', 'zone-shapes-2026f.json'));
			copyFileSync(refresh.BACKWARD_SRC, join(dir, 'scripts', 'zone-map', 'backward'));
			copyFileSync(resolve(FRONTEND, 'scripts/zone-map/refresh-zone-shapes.mjs'), join(dir, 'scripts', 'zone-map', 'refresh-zone-shapes.mjs'));
			const outDir = join(dir, 'src', 'lib', 'settings', 'zoneMap');
			copyFileSync(resolve(FRONTEND, 'src/lib/settings/zoneMap/zone-cities.json'), join(outDir, 'zone-cities.json'));
			// The built shapes, changed by one character.
			const shapesOut = readFileSync(resolve(FRONTEND, 'src/lib/settings/zoneMap/zone-shapes.json'), 'utf8');
			writeFileSync(join(outDir, 'zone-shapes.json'), shapesOut.replace('"Europe/Andorra","M', '"Europe/Andorra","M1'));
			const r = spawnSync(process.execPath, [join(dir, 'scripts', 'generate-zone-map.mjs'), '--check'], { encoding: 'utf8' });
			expect(r.status).toBe(1);
			expect(r.stderr).toContain('src/lib/settings/zoneMap/zone-shapes.json out of date — run: npm run zonemap');
			// Put right, it passes; then the cities' links changed by one character fail it too.
			writeFileSync(join(outDir, 'zone-shapes.json'), shapesOut);
			const citiesOut = readFileSync(resolve(FRONTEND, 'src/lib/settings/zoneMap/zone-cities.json'), 'utf8');
			expect(citiesOut).toContain('"Europe/Amsterdam":"Europe/Brussels"');
			writeFileSync(join(outDir, 'zone-cities.json'), citiesOut.replace('"Europe/Amsterdam":"Europe/Brussels"', '"Europe/Amsterdam":"Europe/Paris"'));
			const c = spawnSync(process.execPath, [join(dir, 'scripts', 'generate-zone-map.mjs'), '--check'], { encoding: 'utf8' });
			expect(c.status).toBe(1);
			expect(c.stderr).toContain('src/lib/settings/zoneMap/zone-cities.json out of date — run: npm run zonemap');
			writeFileSync(join(outDir, 'zone-cities.json'), citiesOut);
			expect(spawnSync(process.execPath, [join(dir, 'scripts', 'generate-zone-map.mjs'), '--check'], { encoding: 'utf8' }).status).toBe(0);
		} finally {
			rmSync(dir, { recursive: true });
		}
	});
	it("--check with an input missing: exit 2, \"couldn't check the time zone map: … is missing\"", () => {
		const dir = mkdtempSync(join(tmpdir(), 'hops-zonemap-'));
		try {
			mkdirSync(join(dir, 'scripts', 'zone-map'), { recursive: true });
			copyFileSync(resolve(FRONTEND, 'scripts/generate-zone-map.mjs'), join(dir, 'scripts', 'generate-zone-map.mjs'));
			copyFileSync(gen.ZONES_SRC, join(dir, 'scripts', 'zone-map', 'zone1970.tab'));
			// The generator reads backward with the refresh's own reader (renameZones), so that script is there too.
			copyFileSync(resolve(FRONTEND, 'scripts/zone-map/refresh-zone-shapes.mjs'), join(dir, 'scripts', 'zone-map', 'refresh-zone-shapes.mjs'));
			const r = spawnSync(process.execPath, [join(dir, 'scripts', 'generate-zone-map.mjs'), '--check'], { encoding: 'utf8' });
			expect(r.status).toBe(2);
			expect(r.stderr).toContain("couldn't check the time zone map:");
			expect(r.stderr).toContain('zone-shapes-2026f.json is missing');
			// The shapes there, but not tzdata's backward links: couldn't check either.
			copyFileSync(gen.SHAPES_SRC, join(dir, 'scripts', 'zone-map', 'zone-shapes-2026f.json'));
			const b = spawnSync(process.execPath, [join(dir, 'scripts', 'generate-zone-map.mjs'), '--check'], { encoding: 'utf8' });
			expect(b.status).toBe(2);
			expect(b.stderr).toContain('backward is missing');
		} finally {
			rmSync(dir, { recursive: true });
		}
	});
});

/** A one-file .zip (deflated), as the source is. */
function zipOf(name: string, data: Buffer) {
	const packed = deflateRawSync(data);
	const n = Buffer.from(name);
	const local = Buffer.alloc(30);
	local.writeUInt32LE(0x04034b50, 0);
	local.writeUInt16LE(8, 8);
	local.writeUInt32LE(packed.length, 18);
	local.writeUInt32LE(data.length, 22);
	local.writeUInt16LE(n.length, 26);
	const cd = Buffer.alloc(46);
	cd.writeUInt32LE(0x02014b50, 0);
	cd.writeUInt16LE(8, 10);
	cd.writeUInt32LE(packed.length, 20);
	cd.writeUInt32LE(data.length, 24);
	cd.writeUInt16LE(n.length, 28);
	cd.writeUInt32LE(0, 42);
	const cdAt = 30 + n.length + packed.length;
	const end = Buffer.alloc(22);
	end.writeUInt32LE(0x06054b50, 0);
	end.writeUInt16LE(1, 8);
	end.writeUInt16LE(1, 10);
	end.writeUInt32LE(46 + n.length, 12);
	end.writeUInt32LE(cdAt, 16);
	return Buffer.concat([local, n, packed, cd, n, end]);
}

describe('the refresh (run by hand; tested here with small made-up files, no network)', () => {
	const tab = refresh.tabZones(readFileSync(refresh.ZONES_SRC, 'utf8'));
	const links = refresh.backwardLinks(readFileSync(refresh.BACKWARD_SRC, 'utf8'));
	it("reads HOPS's own copies of zone1970.tab and tzdata's backward", () => {
		expect(tab.size).toBe(312);
		expect(links.get('Europe/Amsterdam')).toBe('Europe/Brussels');
		expect(refresh.SOURCE_URL).toBe('https://github.com/evansiroky/timezone-boundary-builder/releases/download/2026f/timezones.geojson.zip');
		expect(refresh.SOURCE_SHA256).toMatch(/^[0-9a-f]{64}$/);
	});
	it("names each shape as zone1970.tab does: its own name, or where tzdata's links lead", () => {
		const { names, unrecognised, left } = refresh.renameZones(
			['Europe/Dublin', 'Europe/Amsterdam', 'Africa/Kampala', 'Asia/Brunei', 'Etc/UTC'],
			tab,
			links
		);
		expect(names.get('Europe/Dublin')).toEqual({ zone: 'Europe/Dublin', how: 'listed' });
		expect(names.get('Europe/Amsterdam')).toEqual({ zone: 'Europe/Brussels', how: 'linked: Europe/Amsterdam → Europe/Brussels' });
		expect(names.get('Africa/Kampala')?.zone).toBe('Africa/Nairobi');
		expect(names.get('Asia/Brunei')?.zone).toBe('Asia/Kuching');
		expect(unrecognised).toEqual([]);
		expect(left).toEqual(['Etc/UTC']);
		expect(refresh.NO_ZONE_LAND['Etc/UTC']).toContain('17°W to 5.5°W');
	});
	it("mapshaper not installed: \"couldn't run: mapshaper isn't installed; run npm ci in frontend/scripts/zone-map\"", async () => {
		await expect(refresh.loadMapshaper(() => Promise.reject(new Error("Cannot find package 'mapshaper'")))).rejects.toThrow(
			"couldn't run: mapshaper isn't installed; run npm ci in frontend/scripts/zone-map"
		);
		await expect(refresh.loadMapshaper(async () => ({ default: {} }))).rejects.toThrow("mapshaper isn't installed");
		// Its own install, in its own folder: the frontend's package list doesn't have it.
		const pkg = JSON.parse(readFileSync(resolve(FRONTEND, 'scripts/zone-map/package.json'), 'utf8'));
		expect(pkg.devDependencies).toEqual({ mapshaper: '0.7.101', 'world-atlas': '2.0.2' });
		const front = JSON.parse(readFileSync(resolve(FRONTEND, 'package.json'), 'utf8'));
		for (const tool of ['mapshaper', 'world-atlas']) {
			expect({ ...front.dependencies, ...front.devDependencies }).not.toHaveProperty(tool);
			expect(readFileSync(resolve(FRONTEND, 'package-lock.json'), 'utf8')).not.toContain(`node_modules/${tool}`);
		}
	});
	it("the map's tests load without the refresh's own install: mapshaper and world-atlas are found only when the refresh runs", async () => {
		// Normal HOPS builds and CI never install them (owner, 2026-11-26), and vitest resolves every import
		// written as a quoted name (even inside import()) when it loads this file, so the script names neither.
		const src = readFileSync(resolve(FRONTEND, 'scripts/zone-map/refresh-zone-shapes.mjs'), 'utf8');
		expect(src).not.toMatch(/(?:\bfrom|\bimport|\brequire)\s*\(?\s*['"`](?:mapshaper|world-atlas)\b/);
		// The real loader, looking in a folder with no install, says how to install it.
		const empty = mkdtempSync(join(tmpdir(), 'hops-zonemap-'));
		try {
			await expect(refresh.importInstalled('mapshaper', empty)).rejects.toThrow();
			await expect(refresh.loadMapshaper(() => refresh.importInstalled('mapshaper', empty))).rejects.toThrow(refresh.MAPSHAPER_MISSING);
		} finally {
			rmSync(empty, { recursive: true });
		}
	});
	it("Natural Earth's land not installed: \"couldn't run: world-atlas (Natural Earth's land) isn't installed; run npm ci in frontend/scripts/zone-map\"", () => {
		const missing = () => {
			throw new Error('ENOENT');
		};
		expect(() => refresh.readLand(missing)).toThrow("couldn't run: world-atlas (Natural Earth's land) isn't installed; run npm ci in frontend/scripts/zone-map");
		expect(refresh.LAND_SRC).toBe(resolve(FRONTEND, 'scripts/zone-map/node_modules/world-atlas/land-50m.json'));
	});
	it("Antarctica's land outside every zone: only zones reaching south of 60°S are cut away; each piece is land with no zone; none is refused", async () => {
		const zone = (tzid: string, lat: number) => ({ type: 'Feature', properties: { tzid }, geometry: { type: 'Polygon', coordinates: [[[0, lat], [1, lat], [1, lat + 1], [0, lat]]] } });
		let given: { features: { properties: { tzid: string } }[] } | null = null;
		let command = '';
		const fake = (rest: object) => ({
			applyCommands: async (cmd: string, files: Record<string, unknown>) => {
				command = cmd;
				given = files['zones.json'] as typeof given;
				return { 'rest.json': JSON.stringify(rest) };
			}
		});
		const piece = { type: 'Polygon', coordinates: [[[-120, -78], [-119, -78], [-119, -77], [-120, -78]]] };
		const got = await refresh.unzonedAntarctica(fake({ type: 'GeometryCollection', geometries: [piece] }), [zone('Antarctica/Casey', -70), zone('Europe/London', 51)], '{}');
		expect(got).toEqual([{ type: 'Feature', properties: { tzid: refresh.NO_ZONE }, geometry: piece }]);
		expect(given!.features.map((f) => f.properties.tzid)).toEqual(['Antarctica/Casey']);
		expect(command).toContain('-clip bbox=-180,-90,180,-60 -erase zones.json');
		expect(command).toContain(`this.area > ${refresh.UNZONED_MIN_KM2 * 1e6}`);
		await expect(refresh.unzonedAntarctica(fake({ type: 'GeometryCollection', geometries: [] }), [], '{}')).rejects.toThrow(
			'no land of Antarctica came out outside every zone (Marie Byrd Land should): refusing to write'
		);
	});
	it('follows a chain of links, and refuses a name that leads nowhere, by name', () => {
		const chain = new Map([['Old/Name', 'Mid/Name'], ['Mid/Name', 'Europe/London']]);
		expect(refresh.renameZones(['Old/Name'], tab, chain).names.get('Old/Name').zone).toBe('Europe/London');
		expect(refresh.renameZones(['Mars/Olympus_Mons', 'Europe/London'], tab, links).unrecognised).toEqual(['Mars/Olympus_Mons']);
		// A loop of links is refused, not followed for ever.
		const loop = new Map([['A/B', 'C/D'], ['C/D', 'A/B']]);
		expect(refresh.renameZones(['A/B'], tab, loop).unrecognised).toEqual(['A/B']);
	});
	it('a download whose checksum differs is refused, saying both', () => {
		const buf = Buffer.from('not the zone shapes');
		expect(() => refresh.checkDownload(buf)).toThrow(`the download's SHA-256 is ${refresh.sha256(buf)}, not the recorded ${refresh.SOURCE_SHA256}: refusing to use it`);
		expect(refresh.checkDownload(buf, refresh.sha256(buf))).toBe(refresh.sha256(buf));
	});
	it('unpacks the one file in the zip, and refuses one that is not a zip', () => {
		const data = Buffer.from(JSON.stringify({ type: 'FeatureCollection', features: [] }));
		expect(refresh.unzipOne(zipOf('combined.json', data))).toEqual({ name: 'combined.json', data });
		expect(() => refresh.unzipOne(Buffer.alloc(100))).toThrow('the download is not a zip file');
	});
	it('a result with far fewer zones than normal, or none, is refused with the count', () => {
		const geoms = (n: number) => ({ objects: { zones: { geometries: Array.from({ length: n }, (_, i) => ({ type: 'Polygon', properties: { tzid: `Z/${i}` } })) } } });
		expect(refresh.checkZoneCount(geoms(312))).toBe(312);
		expect(() => refresh.checkZoneCount(geoms(279))).toThrow('only 279 zones came out, not the 280 or more there should be: refusing to write them');
		expect(() => refresh.checkZoneCount({})).toThrow('only 0 zones came out');
	});
});
