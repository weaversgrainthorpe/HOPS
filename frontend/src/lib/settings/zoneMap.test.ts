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
	FEWEST_LINKS,
	zoneHoursOf,
	zoneHoursWords,
	zoneHourLabel,
	readPath,
	insideRings,
	zoneAt,
	hitAt,
	hourBands,
	hoursIn,
	offsetText,
	hoursLabel,
	bandAtX,
	bandStrips,
	bandDefaultZone,
	bandIndexOf,
	summerTick,
	summerZone,
	mixedDates,
	readZoneHours,
	loadZoneHours,
	hourTimeText,
	hourTimeSaid,
	zoneTimeNow,
	zoneRowValue,
	type ZoneHours,
	type ZoneMapData
} from './zoneMap';
// Plain node build scripts (their types are inferred from the JavaScript).
import * as gen from '../../../scripts/generate-zone-map.mjs';
import { readMapFileFromDisk } from '../../test/zoneMapFiles';
import * as refresh from '../../../scripts/zone-map/refresh-zone-shapes.mjs';
import * as hoursGen from '../../../scripts/zone-map/zone-hours.mjs';
import * as tzRefresh from '../../../scripts/zone-map/refresh-tzdata.mjs';

// Tasks 175, 176 and 185: the Time zone map's data (built in: every zone's area from timezone-boundary-builder,
// © OpenStreetMap contributors, ODbL; every zone's hours from tzdata's zone1970.tab and zic input) and the pick
// logic: inside an area, its zone; else land no zone covers, or the sea; the hour bands and their words.

const PARIS_HOURS: ZoneHours = { std: 60, summer: { offset: 120, starts: '03-28', ends: '10-31' } };
const FRONTEND = resolve(process.cwd());
/** A place on the map (Mercator's, from 80°N to 58°S), as the generator projects it. */
const P = (lon: number, lat: number): [number, number] => gen.project(lon, lat) as [number, number];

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
			expect(map.zones).toHaveLength(312);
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
	it('loads: every zone1970.tab zone (312 in tzdata 2026f) with its hours, and every one with its own area', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(map.zones).toHaveLength(312);
		// Every zone has its area but the seven on Antarctica, which the map doesn't reach (owner, 2026-11-26).
		expect(map.shapes).toHaveLength(305);
		expect(map.width).toBe(3600);
		expect(map.height).toBe(gen.HEIGHT);
		for (const z of map.zones) expect(map.hours.get(z), z).toBeTruthy();
		for (const s of map.shapes) {
			expect(s.box[0], s.zone).toBeGreaterThanOrEqual(0);
			expect(s.box[2], s.zone).toBeLessThanOrEqual(3600);
		}
	});

	it("knows each zone's hours as tzdata 2026f gives them for 2027: standard offset, and summer time with its dates", async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(map.hours.get('Europe/Paris')).toEqual(PARIS_HOURS);
		expect(map.hours.get('Europe/London')).toEqual({ std: 0, summer: { offset: 60, starts: '03-28', ends: '10-31' } });
		// Ireland's summer time is its standard time in tzdata's main form (winter is a negative save): the smaller
		// offset is taken as the standard one, so winter is, as for everyone else.
		expect(map.hours.get('Europe/Dublin')).toEqual(map.hours.get('Europe/London'));
		expect(map.hours.get('Africa/Lagos')).toEqual({ std: 60, summer: null });
		expect(map.hours.get('Asia/Kolkata')).toEqual({ std: 330, summer: null });
		expect(map.hours.get('Asia/Kathmandu')).toEqual({ std: 345, summer: null });
		expect(map.hours.get('America/New_York')).toEqual({ std: -300, summer: { offset: -240, starts: '03-14', ends: '11-07' } });
		// Summer in the other half of the year: starts in October, ends in April.
		expect(map.hours.get('Australia/Sydney')).toEqual({ std: 600, summer: { offset: 660, starts: '10-03', ends: '04-04' } });
		// Half an hour of summer time.
		expect(map.hours.get('Australia/Lord_Howe')).toEqual({ std: 630, summer: { offset: 660, starts: '10-03', ends: '04-04' } });
		// The names that are no place keep their hours, for the row's label.
		expect(map.hours.get('UTC')).toEqual({ std: 0, summer: null });
		expect(map.hours.get('Etc/GMT+5')).toEqual({ std: -300, summer: null });
		expect(map.hours.get('Etc/GMT-14')).toEqual({ std: 840, summer: null });
	});

	it('the hour bands: 37 standard offsets in use, west to east, the half and quarter hours each their own', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(map.bands.map((b) => b.std)).toEqual([
			-660, -600, -570, -540, -480, -420, -360, -300, -240, -210, -180, -120, -60, 0, 60, 120, 180, 210, 240, 270, 300, 330, 345, 360,
			390, 420, 480, 525, 540, 570, 600, 630, 660, 720, 765, 780, 840
		]);
		// Every zone is in exactly one group of one band.
		const all = map.bands.flatMap((b) => b.groups.flatMap((g) => g.zones));
		expect(all.sort()).toEqual([...map.zones].sort());
		// UTC+1: no summer time first (stood for by the first listed, Africa/Algiers), then late March to late October.
		const plusOne = map.bands.find((b) => b.std === 60)!;
		expect(plusOne.groups.map((g) => [g.zones[0], g.hours.summer?.starts ?? ''])).toEqual([
			['Africa/Algiers', ''],
			['Europe/Andorra', '03-28']
		]);
		expect(plusOne.groups[0].zones).toContain('Africa/Lagos');
		expect(plusOne.groups[1].zones).toContain('Europe/Paris');
	});

	it('ships the zones tzdata links to one it lists, each to the zone whose area it is drawn in (Europe/Amsterdam → Europe/Brussels)', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(map.links['Europe/Amsterdam']).toBe('Europe/Brussels');
		expect(map.links['Europe/Kiev']).toBe('Europe/Kyiv');
		const listed = new Set(map.zones);
		for (const [from, to] of Object.entries(map.links)) {
			expect(listed.has(to), `${from} → ${to}`).toBe(true);
			expect(listed.has(from), from).toBe(false);
		}
		// A linked zone has the hours of the area it is drawn in.
		expect(hoursIn(map, 'Europe/Amsterdam')).toEqual(map.hours.get('Europe/Brussels'));
		// UTC and its other names are no place: not linked to one.
		expect(map.links.UTC).toBeUndefined();
		expect(map.links['Etc/UTC']).toBeUndefined();
	});

	it("every time zone HOPS's server offers has its own area on the map, or a link to one (only UTC has neither); every one has its hours", async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		const go = readFileSync(resolve(FRONTEND, '../backend/internal/hopstime/zones_gen.go'), 'utf8');
		const offered = [...go.matchAll(/^\t"([^"]+)",$/gm)].map((m) => m[1]);
		expect(offered.length).toBeGreaterThan(400);
		const listed = new Set(map.zones);
		const neither = offered.filter((z) => !listed.has(z) && !(z in map.links));
		expect(neither).toEqual(['UTC']);
		expect(offered.filter((z) => !hoursIn(map, z))).toEqual([]);
	});

	it('is current: node scripts/generate-zone-map.mjs --check passes (regenerate and commit it if not)', () => {
		const out = execFileSync(process.execPath, ['scripts/generate-zone-map.mjs', '--check'], { cwd: FRONTEND, encoding: 'utf8' });
		expect(out).toContain('up to date');
		expect(out).toContain('312 zones, 101 with summer time, in 37 hours (as in 2027); 305 with a shape, 7 without (Antarctica/Casey, Antarctica/Davis, Antarctica/Mawson, Antarctica/Palmer, Antarctica/Rothera, Antarctica/Troll, Antarctica/Vostok)');
	}, 60_000);

	it("the generator reads HOPS's own copies (the zone shapes, zone1970.tab and tzdata.zi), not the computer's", () => {
		expect(gen.ZONES_SRC).toBe(resolve(FRONTEND, 'scripts/zone-map/zone1970.tab'));
		expect(gen.TZDATA_SRC).toBe(resolve(FRONTEND, 'scripts/zone-map/tzdata.zi'));
		expect(readFileSync(gen.TZDATA_SRC, 'utf8').split('\n')[0]).toBe('# version 2026f');
		expect(gen.RULES_YEAR).toBe(2027);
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
		// The zones' hours, with the zones linked to them: small beside the shapes.
		const hours = readFileSync(resolve(FRONTEND, 'src/lib/settings/zoneMap/zone-hours.json'));
		expect(hours.length).toBeLessThanOrEqual(30 * 1024);
		expect(gzipSync(hours, { level: 9 }).length).toBeLessThanOrEqual(10 * 1024);
	});

	it("no city dots (Task 185): where Detroit's dot sat, over the river, a click picks the area it is in; the sea near a coast is sea", async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		// 83.04°W 42.33°N, Detroit's old dot: in Toronto's area as drawn.
		expect(hitAt(map, ...P(-83.04, 42.33))).toEqual({ zone: 'America/Toronto', by: 'area' });
		// 84.5°W 45.5°N, the top of Michigan's lower peninsula: Detroit's own area.
		expect(hitAt(map, ...P(-84.5, 45.5))).toEqual({ zone: 'America/Detroit', by: 'area' });
		// 3°W 47°N, the Bay of Biscay just off France: sea, never the nearest zone.
		expect(hitAt(map, ...P(-3, 47))).toBeNull();
	});

	it('no Antarctica (owner, 2026-11-26): the map stops at 58°S, so its land and its seven zones have no area on it', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(map.shapes.some((z) => z.zone.startsWith('Antarctica/') && z.zone !== 'Antarctica/Macquarie')).toBe(false);
		// Macquarie Island, at 54.5°S, is on it.
		expect(map.shapes.some((z) => z.zone === 'Antarctica/Macquarie')).toBe(true);
		expect(gen.project(0, -90)[1]).toBe(gen.HEIGHT);
	});

	it('a click inside Ireland picks Europe/Dublin; inside Great Britain, Europe/London', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		// 8.5°W 52.7°N, County Limerick.
		expect(hitAt(map, ...P(-8.5, 52.7))?.zone).toBe('Europe/Dublin');
		// 1.5°W 53°N, the English Midlands.
		expect(hitAt(map, ...P(-1.5, 53))?.zone).toBe('Europe/London');
		// Kenya, Bolivia and Thailand have their own zones too.
		expect(hitAt(map, ...P(38, 0))?.zone).toBe('Africa/Nairobi');
		expect(hitAt(map, ...P(-65, -17))?.zone).toBe('America/La_Paz');
		expect(hitAt(map, ...P(101, 16))?.zone).toBe('Asia/Bangkok');
	});

	it('the 180° line: Fiji is drawn and picked on both sides of it, and no edge runs across the map', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		const west = pointInside(map, 'Pacific/Fiji', (b) => b[2] > 3500); // just west of 180°
		const east = pointInside(map, 'Pacific/Fiji', (b) => b[0] < 100); // just east of it
		expect(hitAt(map, west[0], west[1])?.zone).toBe('Pacific/Fiji');
		expect(hitAt(map, east[0], east[1])?.zone).toBe('Pacific/Fiji');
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
					if (Math.abs(r[i] - r[i - 2]) >= 1800) expect([r[i + 1], r[i - 1]], s.zone).toEqual([gen.HEIGHT, gen.HEIGHT]);
	});
});

describe('damaged map data is said, never drawn as an empty map', () => {
	const SQUARE = 'M0 0l10 0 0 10-10 0z';
	const names = Array.from({ length: 300 }, (_, i) => `Etc/Z${i}`);
	// Five zones have no area on the map (the hours file says so, as it does for the zones south of 58°S).
	const NO_AREA = ['Etc/Z295', 'Etc/Z296', 'Etc/Z297', 'Etc/Z298', 'Etc/Z299'];
	const shapes = (n = 300) => ({ width: 3600, height: 1640, zones: names.slice(0, n).filter((z) => !NO_AREA.includes(z)).map((z) => [z, SQUARE]), land: SQUARE });
	// A full set of links (the built-in map has 237): Etc/Old<i> → Etc/Z<i>.
	const fullLinks = Object.fromEntries(Array.from({ length: 200 }, (_, i) => [`Etc/Old${i}`, `Etc/Z${i}`]));
	// The names that are no place: UTC and 39 more (the built-in map has 43).
	const others = [['UTC', 0], ...Array.from({ length: 39 }, (_, i) => [`Etc/Other${i}`, 60])];
	const hours = { width: 3600, height: 1640, year: 2027, noArea: NO_AREA, zones: names.map((z, i) => (i % 2 ? [z, 60, 120, '03-28', '10-31'] : [z, 0])), others, links: fullLinks };
	const HOURS_DAMAGED = "the map's time zone hours are damaged";
	it("the linked zones: read; missing, damaged, or linked to no zone on the map: \"the map's list of linked time zones is damaged\"", () => {
		expect(readZoneMap(shapes(), hours).links).toEqual(fullLinks);
		const damaged = "the map's list of linked time zones is damaged";
		// None, or far fewer than normal: a damaged file, never "no zone is linked".
		expect(() => readZoneMap(shapes(), { ...hours, links: {} })).toThrow(damaged);
		const short = Object.fromEntries(Object.entries(fullLinks).slice(0, 199));
		expect(() => readZoneMap(shapes(), { ...hours, links: short })).toThrow(damaged);
		expect(() => readZoneMap(shapes(), { ...hours, links: undefined })).toThrow(damaged);
		expect(() => readZoneMap(shapes(), { ...hours, links: ['x'] })).toThrow(damaged);
		expect(() => readZoneMap(shapes(), { ...hours, links: { ...fullLinks, 'Etc/Old0': 7 } })).toThrow(damaged);
		expect(() => readZoneMap(shapes(), { ...hours, links: { ...fullLinks, 'Etc/Old0': 'Mars/Olympus_Mons' } })).toThrow(damaged);
	});
	it('a full set is read, with its hours and its bands', () => {
		const map = readZoneMap(shapes(), hours);
		expect(map.zones).toHaveLength(300);
		expect(map.shapes).toHaveLength(295);
		expect(map.shapes[0].box).toEqual([0, 0, 10, 10]);
		expect(map.hours.get('Etc/Z1')).toEqual(PARIS_HOURS);
		expect(map.hours.get('Etc/Z0')).toEqual({ std: 0, summer: null });
		expect(map.hours.get('UTC')).toEqual({ std: 0, summer: null });
		expect(map.bands.map((b) => [b.std, b.groups.length])).toEqual([
			[0, 1],
			[60, 1]
		]);
	});
	it('no shapes, damaged shapes: "the map\'s time zone shapes are damaged"; a shape with no hours: the hours are damaged', () => {
		const damaged = "the map's time zone shapes are damaged";
		expect(() => readZoneMap({ width: 3600, height: 1640 }, hours)).toThrow(damaged);
		expect(() => readZoneMap({ ...shapes(), zones: 'x' }, hours)).toThrow(damaged);
		expect(() => readZoneMap({ ...shapes(), zones: [['Etc/Z0', 'M0 0 L5 5'], ...shapes().zones] }, hours)).toThrow(damaged);
		expect(() => readZoneMap({ ...shapes(), zones: [['Etc/Z0', 7], ...shapes().zones] }, hours)).toThrow(damaged);
		expect(() => readZoneMap({ ...shapes(), zones: [['Mars/Olympus_Mons', SQUARE], ...shapes().zones] }, hours)).toThrow(HOURS_DAMAGED);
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
		expect(() => readZoneMap({ ...shapes(), zones: [['Etc/Z0', bad], ...shapes().zones.slice(1)] }, hours)).toThrow("the map's time zone shapes are damaged");
	});
	it('the land drawn, missing or not a readable outline: "the map\'s time zone shapes are damaged", never a map with no land', () => {
		const damaged = "the map's time zone shapes are damaged";
		expect(readZoneMap(shapes(), hours).land).toBe(SQUARE);
		for (const land of [undefined, '', 7, 'M0 0 x']) expect(() => readZoneMap({ ...shapes(), land }, hours), String(land)).toThrow(damaged);
	});
	it('the same zone twice is a damaged file, never drawn', () => {
		expect(() => readZoneMap({ ...shapes(), zones: [...shapes().zones, ['Etc/Z0', SQUARE]] }, hours)).toThrow("the map's time zone shapes are damaged");
		expect(() => readZoneMap(shapes(), { ...hours, zones: [...hours.zones, ['Etc/Z0', 0]] })).toThrow(HOURS_DAMAGED);
	});
	it('far fewer shapes than normal, or none: refused, with the count', () => {
		expect(() => readZoneMap(shapes(0), hours)).toThrow("the map has only 0 time zone shapes, not the 300 or so it should have");
		expect(() => readZoneMap(shapes(249), hours)).toThrow("the map has only 249 time zone shapes, not the 300 or so it should have");
		expect(readZoneMap(shapes(250), hours).shapes).toHaveLength(250);
	});
	it("hours missing, short, damaged, or for another map: \"the map's time zone hours are damaged\" (or the count), never a map with no colours", () => {
		expect(() => readZoneMap(shapes(), { ...hours, zones: 'x' })).toThrow(HOURS_DAMAGED);
		expect(() => readZoneMap(shapes(), { ...hours, zones: undefined })).toThrow(HOURS_DAMAGED);
		expect(() => readZoneMap(shapes(), { ...hours, zones: [] })).toThrow('the map has the hours of only 0 time zones, not the 300 or so it should have');
		expect(() => readZoneMap(shapes(), { ...hours, zones: hours.zones.slice(0, 10) })).toThrow('the hours of only 10 time zones');
		// A zone with no offset, an offset that isn't whole minutes or is off the clock, a summer that isn't later,
		// or summer dates that can't be read.
		for (const bad of [['Etc/Z0'], ['Etc/Z0', '60'], ['Etc/Z0', 1.5], ['Etc/Z0', 900], ['Etc/Z0', 60, 60, '03-28', '10-31'], ['Etc/Z0', 60, 120, '3-28', '10-31'], ['Etc/Z0', 60, 120, '03-28'], [7, 60]])
			expect(() => readZoneMap(shapes(), { ...hours, zones: [bad, ...hours.zones.slice(1)] }), JSON.stringify(bad)).toThrow(HOURS_DAMAGED);
		// The names that are no place: missing, far short, or without UTC.
		expect(() => readZoneMap(shapes(), { ...hours, others: undefined })).toThrow(HOURS_DAMAGED);
		expect(() => readZoneMap(shapes(), { ...hours, others: others.slice(0, 5) })).toThrow(HOURS_DAMAGED);
		expect(() => readZoneMap(shapes(), { ...hours, others: others.slice(1) })).toThrow(HOURS_DAMAGED);
		expect(() => readZoneMap(shapes(), { ...hours, width: 1800 })).toThrow("the map's time zone hours don't fit its time zone shapes");
		// Which zones have no area on the map: missing, not a list, or naming a zone not listed (review 2).
		expect(() => readZoneMap(shapes(), { ...hours, noArea: undefined })).toThrow(HOURS_DAMAGED);
		expect(() => readZoneMap(shapes(), { ...hours, noArea: 'Etc/Z0' as unknown as string[] })).toThrow(HOURS_DAMAGED);
		expect(() => readZoneMap(shapes(), { ...hours, noArea: ['Mars/Olympus_Mons'] })).toThrow(HOURS_DAMAGED);
		// A zone with an area can't also be one with none.
		expect(() => readZoneMap(shapes(), { ...hours, noArea: ['Etc/Z0'] })).toThrow(HOURS_DAMAGED);
		// Review 3, finding 8: an empty or short list is damaged too (the generator lists the 7 zones south of 58°S).
		expect(() => readZoneHours({ ...hours, noArea: [] })).toThrow(HOURS_DAMAGED);
		expect(() => readZoneHours({ ...hours, noArea: ['Etc/Z1', 'Etc/Z3'] })).toThrow(HOURS_DAMAGED);
		// The year the summer dates are for: missing or unreadable.
		expect(() => readZoneMap(shapes(), { ...hours, year: undefined })).toThrow(HOURS_DAMAGED);
		expect(() => readZoneMap(shapes(), { ...hours, year: '2027' })).toThrow(HOURS_DAMAGED);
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
	it('what a click picks: inside an area, that zone; else nothing (the sea)', () => {
		const sq = 'M1700 300l100 0 0 100-100 0z';
		const map: ZoneMapData = {
			width: 3600,
			height: 1640,
			shapes: [{ zone: 'Europe/Paris', d: sq, ...readPath(sq) }],
			zones: ['Europe/Paris'],
			hours: new Map([['Europe/Paris', PARIS_HOURS]]),
			bands: [],
			land: sq,
			drawn: true,
			noArea: new Set<string>(),
			links: {}
		};
		expect(hitAt(map, 1790, 320)).toEqual({ zone: 'Europe/Paris', by: 'area' });
		// The sea, however near an area.
		expect(hitAt(map, 1695, 320)).toBeNull();
		expect(hitAt(map, 2600, 1200)).toBeNull();
	});
});

describe('the hour bands and their words', () => {
	const h = (std: number, summer?: [number, string, string]): ZoneHours => ({ std, summer: summer ? { offset: summer[0], starts: summer[1], ends: summer[2] } : null });
	it('groups the zones by standard offset, then by the same summer time on the same dates; no summer time first, the first listed standing for each', () => {
		const hours = new Map<string, ZoneHours>([
			['A/Paris', h(60, [120, '03-28', '10-31'])],
			['A/Lagos', h(60)],
			['A/Berlin', h(60, [120, '03-28', '10-31'])],
			['A/Odd', h(60, [120, '03-01', '10-31'])],
			['A/Kolkata', h(330)],
			['A/Honolulu', h(-600)]
		]);
		const bands = hourBands(['A/Paris', 'A/Lagos', 'A/Berlin', 'A/Odd', 'A/Kolkata', 'A/Honolulu', 'A/NoHours'], hours);
		expect(bands.map((b) => b.std)).toEqual([-600, 60, 330]);
		expect(bands[1].groups.map((g) => g.zones)).toEqual([['A/Lagos'], ['A/Odd'], ['A/Paris', 'A/Berlin']]);
	});
	it("the hours in words: never a city, never a zone's name", () => {
		expect(offsetText(0)).toBe('UTC');
		expect(offsetText(60)).toBe('UTC+1');
		expect(offsetText(-210)).toBe('UTC-3:30');
		expect(offsetText(345)).toBe('UTC+5:45');
		expect(hoursLabel(PARIS_HOURS)).toBe('UTC+1, with summer time');
		expect(hoursLabel(h(0))).toBe('UTC, no summer time');
	});
});

// Task 185 (owner, 2026-11-26: "shading of timezone, not countries"): the time zone is the hour. A click on the sea
// chooses the hour of its strip; the row's tick box says summer time, and changes the zone to that hour's of that kind.
describe('choosing an hour, and its summer time', () => {
	const lonX = (lon: number) => (lon + 180) * 10;
	it("the sea's strips: offset × 15° ± 7.5° (a half or quarter hour ± 3.75°), wrapping at 180°", async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		const std = (x: number) => map.bands[bandAtX(map, x)]?.std;
		expect(std(lonX(5))).toBe(0);
		expect(std(lonX(15))).toBe(60);
		expect(std(lonX(-80))).toBe(-300);
		// Astride 180°: +12 both sides.
		expect(std(lonX(178))).toBe(720);
		expect(std(lonX(-178))).toBe(720);
		expect(bandStrips(map, 60)).toEqual([[1875, 2025]]);
		expect(bandStrips(map, 330)).toEqual([[2587.5, 2662.5]]);
		expect(bandStrips(map, 720)).toEqual([[3525, 3600], [0, 75]]);
		expect(bandStrips(map, 840)).toEqual([[225, 375]]);
	});
	it('an hour chosen from the sea, the strip or the keyboard starts on its most common rules (the most zones)', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		const at = (std: number) => bandDefaultZone(map, map.bands.findIndex((b) => b.std === std));
		expect(at(60)).toBe('Europe/Andorra'); // 16 with summer time, against 4 without
		expect(at(120)).toBe('Europe/Sofia');
		expect(at(-360)).toBe('America/Belize'); // 16 without, against 11 with
		expect(at(330)).toBe('Asia/Kolkata');
	});
	it("the tick box: ticked for summer time; dimmed where every place on the hour is of one kind", async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(summerTick(map, 'Europe/Paris')).toEqual({ std: 60, on: true, canChange: true });
		expect(summerTick(map, 'Africa/Lagos')).toEqual({ std: 60, on: false, canChange: true });
		expect(summerTick(map, 'Asia/Kolkata')).toEqual({ std: 330, on: false, canChange: false });
		expect(summerTick(map, 'America/St_Johns')).toEqual({ std: -210, on: true, canChange: false });
		expect(summerTick(map, 'UTC')).toEqual({ std: 0, on: false, canChange: true });
		expect(summerTick(map, 'Hops/Unknown')).toBeNull();
		expect(bandIndexOf(map, 'Europe/Amsterdam')).toBe(bandIndexOf(map, 'Europe/Brussels'));
	});
	it("changing it: the place clicked when it is of that kind and on that hour, else the hour's most common of that kind", async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(summerZone(map, 'Europe/Paris', false)).toBe('Africa/Algiers');
		expect(summerZone(map, 'Africa/Lagos', true)).toBe('Europe/Andorra');
		expect(summerZone(map, 'Europe/Paris', false, 'Africa/Lagos')).toBe('Africa/Lagos');
		expect(summerZone(map, 'Africa/Algiers', true, 'Europe/Paris')).toBe('Europe/Paris');
		// A place clicked on another hour isn't used.
		expect(summerZone(map, 'Europe/Paris', true, 'Asia/Jerusalem')).toBe('Europe/Andorra');
		// UTC+2: a click in Israel keeps Israel's own summer dates; without it, the most common (Europe's).
		expect(summerZone(map, 'Africa/Tripoli', true, 'Asia/Jerusalem')).toBe('Asia/Jerusalem');
		expect(summerZone(map, 'Africa/Tripoli', true)).toBe('Europe/Sofia');
		expect(summerZone(map, 'Asia/Kolkata', true)).toBe('');
	});
});

// Review 1 of Task 185.
describe('review 2: the hours alone (the narrow drop-down)', () => {
	it('the hours file alone gives every hour, its rules, its links, and which zones have no area on the map', async () => {
		const hours = await readMapFileFromDisk(ZONE_MAP_FILES[1]);
		const data = readZoneHours(hours as Parameters<typeof readZoneHours>[0]);
		expect(data.drawn).toBe(false);
		expect(data.shapes).toEqual([]);
		expect(data.bands).toHaveLength(37);
		expect((hours as { noArea: string[] }).noArea).toEqual([
			'Antarctica/Casey', 'Antarctica/Davis', 'Antarctica/Mawson', 'Antarctica/Palmer', 'Antarctica/Rothera', 'Antarctica/Troll', 'Antarctica/Vostok'
		]);
		// The same stand-ins as with the map: never Antarctica, never a zone with no area.
		const full = await loadZoneMap(readMapFileFromDisk);
		for (let band = 0; band < full.bands.length; band++) expect(bandDefaultZone(data, band)).toBe(bandDefaultZone(full, band));
		expect(summerTick(data, 'Europe/Paris')).toEqual(summerTick(full, 'Europe/Paris'));
		expect(mixedDates(data, 'Africa/Cairo')).toBe(true);
	});
	it('the hours file loads alone when only the hours are needed (the map is not)', async () => {
		const asked: string[] = [];
		await loadZoneHours(async (url) => {
			asked.push(url);
			return readMapFileFromDisk(url);
		});
		expect(asked).toEqual([ZONE_MAP_FILES[1]]);
	});
});

describe('review 1: the tick box and the stand-ins', () => {
	it('finding 1: a saved zone that is a link (Europe/Amsterdam) unticks to that hour with no summer time, and ticks back', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(summerTick(map, 'Europe/Amsterdam')).toEqual({ std: 60, on: true, canChange: true });
		expect(summerZone(map, 'Europe/Amsterdam', false, 'Europe/Amsterdam')).toBe('Africa/Algiers');
		expect(summerZone(map, 'Africa/Algiers', true, 'Europe/Amsterdam')).toBe('Europe/Amsterdam');
	});
	it('finding 2: no zone without an area on the map, and no Antarctica/* zone, ever stands for an hour', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		const drawn = new Set(map.shapes.map((z) => z.zone));
		for (let band = 0; band < map.bands.length; band++) {
			const zone = bandDefaultZone(map, band);
			expect(zone.startsWith('Antarctica/'), `${map.bands[band].std}: ${zone}`).toBe(false);
			expect(drawn.has(zone), `${map.bands[band].std}: ${zone}`).toBe(true);
			for (const on of [true, false]) {
				const z = summerZone(map, zone, on);
				if (z) expect(drawn.has(z) && !z.startsWith('Antarctica/'), `${map.bands[band].std} ${on}: ${z}`).toBe(true);
			}
		}
		const at = (std: number) => bandDefaultZone(map, map.bands.findIndex((b) => b.std === std));
		expect(at(480)).not.toBe('Antarctica/Casey');
		expect(at(-180)).not.toBe('Antarctica/Palmer');
	});
	it('finding 2: an hour whose only places have no area on the map has no stand-in', () => {
		const sq = 'M0 0l10 0 0 10-10 0z';
		const hours = new Map<string, ZoneHours>([
			['Europe/Paris', PARIS_HOURS],
			['Antarctica/Casey', { std: 480, summer: null }]
		]);
		const zones = ['Europe/Paris', 'Antarctica/Casey'];
		const map: ZoneMapData = { width: 3600, height: 2112, drawn: true, noArea: new Set(['Antarctica/Casey']), shapes: [{ zone: 'Europe/Paris', d: sq, ...readPath(sq) }], land: sq, zones, hours, bands: hourBands(zones, hours), links: {} };
		expect(bandDefaultZone(map, map.bands.findIndex((b) => b.std === 480))).toBe('');
		expect(summerTick(map, 'Antarctica/Casey')).toEqual({ std: 480, on: false, canChange: false });
	});
	it('finding 4: an hour whose places change their clocks on different dates is said to be one', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(mixedDates(map, 'Africa/Cairo')).toBe(true); // UTC+2: Europe's, Egypt's, Israel's, Gaza's
		expect(mixedDates(map, 'America/Santiago')).toBe(true); // UTC-4: Bermuda's and Chile's
		expect(mixedDates(map, 'Europe/Paris')).toBe(false); // UTC+1: one kind of summer time
		expect(mixedDates(map, 'Asia/Kolkata')).toBe(false);
	});
});

// Task 185: the Time zone row's label is just the hour ("UTC+1"); what a screen reader is told says its summer time too.
// Never a zone's name.
describe("the Time zone row's label", () => {
	const AT = Date.parse('2026-11-26T14:02:00Z');
	it("the hour from the map's data; read out with its summer time", async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(zoneHourLabel('Europe/Paris', map)).toBe('UTC+1');
		expect(zoneHourLabel('Asia/Kolkata', map)).toBe('UTC+5:30');
		expect(zoneHourLabel('UTC', map)).toBe('UTC');
		expect(zoneHourLabel('Etc/GMT+5', map)).toBe('UTC-5');
		// A zone drawn as part of another's area: that area's hour.
		expect(zoneHourLabel('Europe/Amsterdam', map)).toBe('UTC+1');
		expect(zoneHoursWords('Europe/Paris', map)).toBe('UTC+1, with summer time');
		expect(zoneHoursWords('Africa/Lagos', map)).toBe('UTC+1, no summer time');
	});
	it("before the map's data has loaded (or when it couldn't): the hours as this browser knows the zone", () => {
		expect(zoneHourLabel('Asia/Tokyo', null, AT)).toBe('UTC+9');
		expect(zoneHoursWords('Europe/London', null, AT)).toBe('UTC, with summer time');
		expect(zoneHoursOf('Australia/Sydney', null, AT)).toEqual({ std: 600, summer: { offset: 660, starts: '', ends: '' } });
	});
	it('a zone nobody here knows: said, never a name', () => {
		expect(zoneHourLabel('Mars/Olympus_Mons', null, AT)).toBe("A time zone this browser can't show times for");
		expect(zoneHoursWords('Mars/Olympus_Mons', null, AT)).toBe("a time zone this browser can't show times for");
	});
});

// Task 191 (owner, 2026-11-27): "a display off what hops server thinks is the current ime in the cucrrent timezone - and
// when hovering over zone in map what time it is in that zone". HOPS's clock (null: HOPS hasn't said its time), in the
// Date and time style; the row's zone's own time, and each place's time on a pointed hour.
describe("the time now in the row and on the map's hours", () => {
	const WINTER = Date.parse('2026-11-26T14:02:00Z');
	const SUMMER = Date.parse('2026-07-15T14:02:00Z');
	const band = (map: ZoneMapData, std: number) => map.bands.findIndex((b) => b.std === std);
	it("the row's value: the hour, then the zone's own time now; the hour alone when HOPS's clock is unknown", async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(zoneRowValue('Europe/Paris', map, WINTER)).toBe('UTC+1 · 15:02 now');
		// Paris on summer time: its own clock, 16:02, under its hour, UTC+1.
		expect(zoneRowValue('Europe/Paris', map, SUMMER)).toBe('UTC+1 · 16:02 now');
		expect(zoneRowValue('Asia/Kolkata', map, WINTER, 'us')).toBe('UTC+5:30 · 7:32 PM now');
		expect(zoneRowValue('Europe/Paris', map, null)).toBe('UTC+1');
		expect(zoneTimeNow('Europe/Paris', WINTER)).toBe('15:02 now');
		expect(zoneTimeNow('Europe/Paris', null)).toBe('');
	});
	it("a zone this browser can't show times for: the row's usual words, no time", () => {
		expect(zoneRowValue('Mars/Olympus_Mons', null, WINTER)).toBe("A time zone this browser can't show times for");
		expect(zoneTimeNow('Mars/Olympus_Mons', WINTER)).toBe('');
	});
	it('a pointed hour: its time now; both times when some of its places are on summer time; the hour alone with no clock', async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(hourTimeText(map, band(map, 60), WINTER)).toBe('UTC+1 · 15:02');
		expect(hourTimeText(map, band(map, 60), SUMMER)).toBe('UTC+1 · 15:02 (16:02 where summer time is on)');
		expect(hourTimeText(map, band(map, 120), SUMMER)).toBe('UTC+2 · 16:02 (17:02 where summer time is on)');
		expect(hourTimeText(map, band(map, 330), SUMMER)).toBe('UTC+5:30 · 19:32');
		// The south's summer is in November.
		expect(hourTimeText(map, band(map, 600), WINTER)).toBe('UTC+10 · 00:02 (01:02 where summer time is on)');
		expect(hourTimeText(map, band(map, 60), SUMMER, 'us')).toBe('UTC+1 · 3:02 PM (4:02 PM where summer time is on)');
		expect(hourTimeText(map, band(map, 60), null)).toBe('UTC+1');
		expect(hourTimeText(map, -1, SUMMER)).toBe('');
	});
	// Review 1, finding 6: the keyboard's read-out says the hour once (in "Time zone: UTC+1, …"), then only the time words
	// of the hover label, with no middle dot: "15:02 there now"; the other time after it, as the label has it.
	it("the read-out's words: the hover label's time words, said as a sentence, with no hour and no dot; nothing with no clock", async () => {
		const map = await loadZoneMap(readMapFileFromDisk);
		expect(hourTimeSaid(map, band(map, 60), WINTER)).toBe('15:02 there now');
		expect(hourTimeSaid(map, band(map, 60), SUMMER)).toBe('15:02 there now (16:02 where summer time is on)');
		expect(hourTimeSaid(map, band(map, 60), SUMMER, 'us')).toBe('3:02 PM there now (4:02 PM where summer time is on)');
		expect(hourTimeSaid(map, band(map, 60), null)).toBe('');
		expect(hourTimeSaid(map, -1, SUMMER)).toBe('');
	});
	it("every place on the hour on summer time: that time, said; a place this browser doesn't know goes by the data's dates", () => {
		const hours = new Map<string, ZoneHours>([
			['Mars/North', { std: -210, summer: { offset: -150, starts: '03-08', ends: '11-01' } }],
			['Mars/South', { std: 600, summer: { offset: 660, starts: '10-04', ends: '04-05' } }]
		]);
		const zones = [...hours.keys()];
		const map: ZoneMapData = { width: 3600, height: 1640, drawn: true, shapes: [], land: '', noArea: new Set(), zones, hours, bands: hourBands(zones, hours), links: {} };
		expect(hourTimeText(map, band(map, -210), SUMMER)).toBe('UTC-3:30 · 11:32 (summer time is on)');
		expect(hourTimeText(map, band(map, -210), WINTER)).toBe('UTC-3:30 · 10:32');
		// The south: summer time from October to April.
		expect(hourTimeText(map, band(map, 600), WINTER)).toBe('UTC+10 · 01:02 (summer time is on)');
		expect(hourTimeText(map, band(map, 600), SUMMER)).toBe('UTC+10 · 00:02');
		expect(hourTimeSaid(map, band(map, -210), SUMMER)).toBe('11:32 there now (summer time is on)');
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
	const tabZones: string[] = gen.listedZones(TAB);
	it("projects as Mercator's map from 80°N to 58°S: tenths of a degree across, the same scale at the equator down", () => {
		expect(gen.project(-180, 80)).toEqual([0, 0]);
		expect(gen.project(180, -58)).toEqual([3600, gen.HEIGHT]);
		expect(gen.HEIGHT).toBe(2112);
		// The equator: Mercator's y for 80°N (in tenths of a degree at the equator) below the top.
		expect(gen.project(0, 0)).toEqual([1800, Math.round((1800 / Math.PI) * Math.log(Math.tan(Math.PI / 4 + (80 * Math.PI) / 360)))]);
		// Beyond the edges: drawn on them.
		expect(gen.project(0, -90)).toEqual([1800, gen.HEIGHT]);
		expect(gen.project(0, 89)).toEqual([1800, 0]);
	});
	it('refuses a zone listed twice, a damaged line, and a short list', () => {
		expect(() => gen.listedZones('AD\t+4230+00131\tEurope/Andorra\nAD\t+4230+00131\tEurope/Andorra\n')).toThrow('listed twice');
		expect(() => gen.listedZones('AD\t+4230+00131\n')).toThrow('has 2 columns');
		expect(() => gen.build(topo(tabZones), 'AD\t+4230+00131\tEurope/Andorra\n')).toThrow('only 1 zones read from zone1970.tab: refusing to write a short list');
	});
	it('writes every zone as a path, and says which have none on the map', () => {
		const built = gen.build(topo(tabZones.slice(0, 300)), TAB);
		expect(built.shapes).toBe(300);
		expect(built.noShape).toEqual(tabZones.slice(300));
		const out = JSON.parse(built['zone-shapes.json']);
		// A 5° square from 180°W, 10°N to 15°N.
		const [, y10] = P(-180, 10);
		const [, y15] = P(-180, 15);
		expect(out.zones[0]).toEqual([tabZones[0], `M0 ${y10}l50 0 0${y15 - y10}-50 0z`]);
		expect(out.source).toContain('OpenStreetMap');
		// No city places, no land with no time zone (Antarctica is off the map): areas and the land drawn only.
		expect(Object.keys(out).sort()).toEqual(['height', 'land', 'source', 'width', 'zones']);
	});
	it('land with no time zone (a sector of Antarctica) is off the map, and never written as a zone', () => {
		const built = gen.build(topo([...tabZones, gen.NO_ZONE]), TAB);
		const out = JSON.parse(built['zone-shapes.json']);
		expect(out.zones.map((z: string[]) => z[0])).not.toContain(gen.NO_ZONE);
		expect(out.unzoned).toBeUndefined();
		expect(gen.NO_ZONE).toBe(refresh.NO_ZONE);
	});
	it("writes the zones tzdata's backward links to a listed zone, by the refresh's own renaming (links to links followed)", () => {
		const built = gen.build(topo(tabZones), TAB, BACKWARD);
		const out = JSON.parse(built['zone-hours.json']);
		expect(out.links['Europe/Amsterdam']).toBe('Europe/Brussels');
		// Australia/ACT links to Australia/Sydney.
		expect(out.links['Australia/ACT']).toBe('Australia/Sydney');
		// A made-up chain: Etc/Two → Etc/One → Europe/London.
		const chain = gen.build(topo(tabZones), TAB, `${BACKWARD}\nLink\tEurope/London\tEtc/One\nLink\tEtc/One\tEtc/Two\nLink\tEtc/UTC\tHops/Nowhere\n`);
		const linked = JSON.parse(chain['zone-hours.json']).links;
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
	it("writes every zone's hours in zone1970.tab's order, and the hours of the names that are no place", () => {
		const out = JSON.parse(gen.build(topo(tabZones), TAB, BACKWARD)['zone-hours.json']);
		expect(out.year).toBe(2027);
		expect(out.zones.map((z: unknown[]) => z[0])).toEqual(tabZones);
		expect(out.zones).toContainEqual(['Europe/Paris', 60, 120, '03-28', '10-31']);
		expect(out.zones).toContainEqual(['Asia/Kolkata', 330]);
		expect(out.others).toContainEqual(['UTC', 0]);
		expect(out.others).toContainEqual(['Etc/GMT+5', -300]);
		// No city places (Task 185): the zones are names and hours only.
		expect(out.cities).toBeUndefined();
		expect(out.source).toContain('tzdata 2026f');
	});
	it("the land drawn is HOPS's copy of Natural Earth 1:110m (its checksum recorded), one path, small pieces left out", async () => {
		expect(refresh.sha256(readFileSync(gen.LAND_SRC))).toBe(gen.LAND_SHA256);
		const map = await loadZoneMap(readMapFileFromDisk);
		const rings = map.land.split('M').length - 1;
		expect(rings).toBeGreaterThan(50);
		expect(rings).toBeLessThan(150);
		expect(map.land.length).toBeLessThan(30 * 1024);
		expect(() => gen.landPath('{"not":')).toThrow('the land file is damaged (not JSON)');
		expect(() => gen.landPath('{"type":"Topology","transform":{"scale":[1,1],"translate":[0,0]},"arcs":[],"objects":{}}')).toThrow('the land file has no land in it');
	});
	it('land crossing 180° is drawn at both edges, never as a line across the map', async () => {
		// A ring from 179°E across to 179°W: made continuous, and drawn once a turn round too.
		const ring = [[179, 10], [-179, 10], [-179, 12], [179, 12], [179, 10]];
		const copies = gen.acrossTheLine(ring);
		expect(copies).toHaveLength(2);
		expect(copies[0].map((p: number[]) => p[0])).toEqual([179, 181, 181, 179, 179]);
		expect(copies[1].map((p: number[]) => p[0])).toEqual([-181, -179, -179, -181, -181]);
		expect(gen.acrossTheLine([[0, 0], [1, 0], [1, 1]])).toHaveLength(1);
		// In the built land, no step is more than a quarter of the map wide.
		const map = await loadZoneMap(readMapFileFromDisk);
		for (const r of readPath(map.land).rings)
			for (let i = 2; i < r.length; i += 2) expect(Math.abs(r[i] - r[i - 2])).toBeLessThan(900);
	});
	it("HOPS's tzdata.zi is the one the refresh built from the official tarball (its checksum recorded), main form", () => {
		const zi = readFileSync(gen.TZDATA_SRC);
		expect(refresh.sha256(zi)).toBe(tzRefresh.TZDATA_ZI_SHA256);
		expect(tzRefresh.TZDATA_OUT).toBe(gen.TZDATA_SRC);
		// Main form: no "# dataform" line (zishrink.awk writes one only for the other forms).
		expect(zi.toString('utf8')).not.toContain('# dataform');
		expect(tzRefresh.TARBALL_URL).toBe('https://data.iana.org/time-zones/releases/tzdata2026f.tar.gz');
	});
	it("the refresh runs the Makefile's two awk steps for tzdata.zi, with its values; and refuses a result of another version or far short", () => {
		const [guard, shrink] = tzRefresh.zicSteps('2026f');
		expect(guard).toEqual({
			args: ['-v', 'DATAFORM=main', '-v', 'PACKRATDATA=', '-v', 'PACKRATLIST=', '-f', 'ziguard.awk', 'africa', 'antarctica', 'asia', 'australasia', 'europe', 'northamerica', 'southamerica', 'etcetera', 'factory', 'backward'],
			out: 'main.zi'
		});
		expect(shrink.args).toEqual([
			'-v', 'dataform=main',
			'-v', 'deps=ziguard.awk africa antarctica asia australasia europe northamerica southamerica etcetera factory backward zishrink.awk',
			'-v', 'redo=posix_only', '-v', 'version=2026f', '-f', 'zishrink.awk', 'main.zi'
		]);
		expect(shrink.out).toBe('tzdata.zi');
		expect(() => tzRefresh.checkZi(`# version 2026e\n${'x'.repeat(60_000)}`)).toThrow("doesn't start \"# version 2026f\"");
		expect(() => tzRefresh.checkZi('# version 2026f\nR x\n')).toThrow('is only 20 bytes');
		expect(() => tzRefresh.checkZi(readFileSync(gen.TZDATA_SRC, 'utf8'))).not.toThrow();
	});
	it('a zone with no hours fails the build, naming it; so does tzdata.zi of another version', () => {
		const TZ = readFileSync(gen.TZDATA_SRC, 'utf8');
		// Europe/Andorra's rules taken out.
		const lines = TZ.split('\n');
		const at = lines.findIndex((l) => l.startsWith('Z Europe/Andorra '));
		let end = at + 1;
		while (end < lines.length && /^-?\d/.test(lines[end])) end++;
		const without = [...lines.slice(0, at), ...lines.slice(end)].join('\n');
		expect(() => gen.build(topo(tabZones), TAB, BACKWARD, without)).toThrow('Europe/Andorra has no hours: tzdata.zi has no rules for it');
		expect(() => gen.build(topo(tabZones), TAB, BACKWARD, TZ.replace('# version 2026f', '# version 2026e'))).toThrow(
			'tzdata.zi is version 2026e, not 2026f: update the copies and TZDATA_VERSION together'
		);
		expect(() => gen.build(topo(tabZones), TAB, BACKWARD, `${TZ}\nX something odd\n`)).toThrow('unrecognised line "X something odd"');
	});
	it("reads zic's days and times: lastSu, Su>=8, Sa<=7, a plain day; 2s, 1u, 24", () => {
		expect(hoursGen.dayOn('lastSu', 2027, 2)).toBe(28); // the last Sunday of March 2027
		expect(hoursGen.dayOn('Su>=8', 2027, 2)).toBe(14); // the second Sunday of March 2027
		expect(hoursGen.dayOn('Sa<=7', 2027, 2)).toBe(6);
		expect(hoursGen.dayOn('21', 2027, 2)).toBe(21);
		expect(() => hoursGen.dayOn('Xx>=1', 2027, 2)).toThrow('unreadable weekday "Xx"');
		expect(hoursGen.month('Mar')).toBe(2);
		expect(() => hoursGen.month('Ju')).toThrow('unreadable month "Ju"');
		expect(hoursGen.duration('-0:25:21')).toBe(-(25 * 60 + 21));
		expect(hoursGen.duration('5:45')).toBe(5 * 3600 + 45 * 60);
	});
	it("a zone the map's words can't describe (three offsets in the year, or summer time twice) is refused, naming it", () => {
		const three = hoursGen.parseTzdata('# version x\nR T 2027 o - Mar 1 0 1 -\nR T 2027 o - Jun 1 0 2 -\nR T 2027 o - S 1 0 0 -\nZ Hops/Three 1 T X\n');
		expect(() => hoursGen.zoneHours(three, 'Hops/Three', 2027)).toThrow('Hops/Three has 3 different offsets from UTC in 2027');
		const twice = hoursGen.parseTzdata(
			'# version x\nR T 2027 o - Mar 1 0 1 -\nR T 2027 o - May 1 0 0 -\nR T 2027 o - Jul 1 0 1 -\nR T 2027 o - S 1 0 0 -\nZ Hops/Twice 1 T X\n'
		);
		expect(() => hoursGen.zoneHours(twice, 'Hops/Twice', 2027)).toThrow('Hops/Twice starts summer time 2 times in 2027');
		const plain = hoursGen.parseTzdata('# version x\nZ Hops/Plain 5:30 - X\n');
		expect(hoursGen.zoneHours(plain, 'Hops/Plain', 2027)).toEqual([330]);
		expect(() => hoursGen.zoneHours(plain, 'Hops/Missing', 2027)).toThrow('Hops/Missing has no rules in tzdata.zi');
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
			copyFileSync(gen.TZDATA_SRC, join(dir, 'scripts', 'zone-map', 'tzdata.zi'));
			copyFileSync(gen.LAND_SRC, join(dir, 'scripts', 'zone-map', 'land-110m.json'));
			copyFileSync(resolve(FRONTEND, 'scripts/zone-map/refresh-zone-shapes.mjs'), join(dir, 'scripts', 'zone-map', 'refresh-zone-shapes.mjs'));
			copyFileSync(resolve(FRONTEND, 'scripts/zone-map/zone-hours.mjs'), join(dir, 'scripts', 'zone-map', 'zone-hours.mjs'));
			const outDir = join(dir, 'src', 'lib', 'settings', 'zoneMap');
			copyFileSync(resolve(FRONTEND, 'src/lib/settings/zoneMap/zone-hours.json'), join(outDir, 'zone-hours.json'));
			// The built shapes, changed by one character.
			const shapesOut = readFileSync(resolve(FRONTEND, 'src/lib/settings/zoneMap/zone-shapes.json'), 'utf8');
			writeFileSync(join(outDir, 'zone-shapes.json'), shapesOut.replace('"Europe/Andorra","M', '"Europe/Andorra","M1'));
			const r = spawnSync(process.execPath, [join(dir, 'scripts', 'generate-zone-map.mjs'), '--check'], { encoding: 'utf8' });
			expect(r.status).toBe(1);
			expect(r.stderr).toContain('src/lib/settings/zoneMap/zone-shapes.json out of date — run: npm run zonemap');
			// Put right, it passes; then the links, or one zone's hours, changed by one character fail it too.
			writeFileSync(join(outDir, 'zone-shapes.json'), shapesOut);
			const hoursOut = readFileSync(resolve(FRONTEND, 'src/lib/settings/zoneMap/zone-hours.json'), 'utf8');
			expect(hoursOut).toContain('"Europe/Amsterdam":"Europe/Brussels"');
			expect(hoursOut).toContain('["Asia/Kolkata",330]');
			for (const [from, to] of [
				['"Europe/Amsterdam":"Europe/Brussels"', '"Europe/Amsterdam":"Europe/Paris"'],
				['["Asia/Kolkata",330]', '["Asia/Kolkata",331]']
			]) {
				writeFileSync(join(outDir, 'zone-hours.json'), hoursOut.replace(from, to));
				const c = spawnSync(process.execPath, [join(dir, 'scripts', 'generate-zone-map.mjs'), '--check'], { encoding: 'utf8' });
				expect(c.status, to).toBe(1);
				expect(c.stderr).toContain('src/lib/settings/zoneMap/zone-hours.json out of date — run: npm run zonemap');
			}
			writeFileSync(join(outDir, 'zone-hours.json'), hoursOut);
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
			// The generator reads backward with the refresh's own reader (renameZones), and the hours with zone-hours.mjs,
			// so those scripts are there too.
			copyFileSync(resolve(FRONTEND, 'scripts/zone-map/refresh-zone-shapes.mjs'), join(dir, 'scripts', 'zone-map', 'refresh-zone-shapes.mjs'));
			copyFileSync(resolve(FRONTEND, 'scripts/zone-map/zone-hours.mjs'), join(dir, 'scripts', 'zone-map', 'zone-hours.mjs'));
			const r = spawnSync(process.execPath, [join(dir, 'scripts', 'generate-zone-map.mjs'), '--check'], { encoding: 'utf8' });
			expect(r.status).toBe(2);
			expect(r.stderr).toContain("couldn't check the time zone map:");
			expect(r.stderr).toContain('zone-shapes-2026f.json is missing');
			// The shapes there, but not tzdata's backward links: couldn't check either.
			copyFileSync(gen.SHAPES_SRC, join(dir, 'scripts', 'zone-map', 'zone-shapes-2026f.json'));
			const b = spawnSync(process.execPath, [join(dir, 'scripts', 'generate-zone-map.mjs'), '--check'], { encoding: 'utf8' });
			expect(b.status).toBe(2);
			expect(b.stderr).toContain('backward is missing');
			// The links there, but not tzdata's zic input (the hours): couldn't check either.
			copyFileSync(refresh.BACKWARD_SRC, join(dir, 'scripts', 'zone-map', 'backward'));
			const t = spawnSync(process.execPath, [join(dir, 'scripts', 'generate-zone-map.mjs'), '--check'], { encoding: 'utf8' });
			expect(t.status).toBe(2);
			expect(t.stderr).toContain('tzdata.zi is missing');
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
