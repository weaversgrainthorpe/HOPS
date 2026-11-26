import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor, cleanup } from '@testing-library/svelte';
import { get } from 'svelte/store';
import ZoneMap from './ZoneMap.svelte';
import { hourBands, loadedZoneMap, loadZoneMap, readPath, readZoneMap, type ZoneHours, type ZoneMapData } from '$lib/settings/zoneMap';
import { readMapFileFromDisk } from '../../../test/zoneMapFiles';

// Tasks 175, 176, 182 and 185: the world map under Settings › Global settings › Time zone, the row's one way in. A plain
// map (owner, 2026-11-26: "shading of timezone, not countries"): the chosen hour is shaded as a band (its strip of the
// sea and every area on it), and the hour under the pointer more lightly. A click on land picks that place's own zone;
// on the sea, or on an hour under the map, that hour's most common rules. Land no zone covers picks nothing and says
// so. The line under the map says the hour, never a city or a zone's name; and every way it can fail is said.

const box = (x: number, y: number, w: number, h: number) => `M${x} ${y}l${w} 0 0 ${h}-${w} 0z`;
const AREAS: Record<string, string> = {
	'Europe/London': box(1700, 250, 110, 90),
	'Europe/Paris': box(1820, 350, 80, 70),
	// Berlin keeps Paris's time all year: one time zone with it, its border with Paris not drawn.
	'Europe/Berlin': box(1900, 350, 60, 70),
	'Africa/Lagos': box(1820, 800, 80, 80),
	'Asia/Kolkata': box(2700, 600, 100, 100),
	'America/New_York': box(1000, 400, 100, 80),
	// A zone this browser doesn't know (as on a very old browser, for a newer zone).
	'Mars/Olympus_Mons': box(2000, 1300, 100, 100)
};
const ICE = box(2400, 1500, 100, 100);
const summer = (std: number, offset: number, starts: string, ends: string): ZoneHours => ({ std, summer: { offset, starts, ends } });
const HOURS = new Map<string, ZoneHours>([
	['Europe/London', summer(0, 60, '03-28', '10-31')],
	['Africa/Lagos', { std: 60, summer: null }],
	['Europe/Paris', summer(60, 120, '03-28', '10-31')],
	['Europe/Berlin', summer(60, 120, '03-28', '10-31')],
	['Asia/Kolkata', { std: 330, summer: null }],
	['America/New_York', summer(-300, -240, '03-14', '11-07')],
	['Mars/Olympus_Mons', { std: 120, summer: null }],
	['UTC', { std: 0, summer: null }],
	['Etc/GMT+5', { std: -300, summer: null }]
]);
// tzdata's order: Lagos is listed before Paris, so it stands for UTC+1 with no summer time.
const LISTED = ['Europe/London', 'Africa/Lagos', 'Europe/Paris', 'Europe/Berlin', 'Asia/Kolkata', 'America/New_York', 'Mars/Olympus_Mons'];
const MAP: ZoneMapData = {
	width: 3600,
	height: 1640,
	// Land no time zone covers: a box far from every area, 2400–2500 across, 1500–1600 down.
	unzoned: { d: ICE, ...readPath(ICE) },
	borders: 'M1700 250l110 0',
	shapes: LISTED.map((zone) => ({ zone, d: AREAS[zone], ...readPath(AREAS[zone]) })),
	zones: LISTED,
	hours: HOURS,
	bands: hourBands(LISTED, HOURS),
	year: 2027,
	// A zone drawn as part of another's area (tzdata links it there).
	links: { 'Europe/Jersey': 'Europe/London' }
};
const ZONES = [...LISTED, 'Europe/Jersey'];
const HOW = 'Click anywhere on the map, or an hour under it, to choose that time zone.';

// The map is drawn at its own size (1 screen pixel = 1 map unit), so a click's place is the map's.
let rect: ReturnType<typeof vi.spyOn>;
beforeEach(() => {
	rect = vi.spyOn(SVGElement.prototype, 'getBoundingClientRect').mockReturnValue({
		left: 0, top: 0, width: MAP.width, height: MAP.height, right: MAP.width, bottom: MAP.height, x: 0, y: 0, toJSON: () => ({})
	} as DOMRect);
});
afterEach(() => rect.mockRestore());

function show(value = '', more: Partial<{ zones: string[]; load: () => Promise<ZoneMapData> }> = {}) {
	const onpick = vi.fn();
	const r = render(ZoneMap, { props: { id: 'tz-map', value, zones: more.zones ?? ZONES, onpick, load: more.load ?? (async () => MAP) } });
	return { ...r, onpick };
}
const frame = () => screen.findByTestId('zone-map-frame');
const status = () => screen.getByTestId('zone-map-status').textContent;
const lit = () => [...document.querySelectorAll('[data-pointed-area]')].map((p) => p.getAttribute('data-pointed-area'));
const cell = (std: number) => document.querySelector(`.cell[data-std="${std}"]`)!;
/** Every word on show, and every word a screen reader is given. */
const allWords = () =>
	[document.body.textContent ?? '', ...[...document.querySelectorAll('[aria-label]')].map((e) => e.getAttribute('aria-label') ?? '')].join(' ');

describe('the Time zone map', () => {
	it('draws a plain map: every area in one land colour, the coast, the hours along the bottom, and the credit', async () => {
		show();
		await frame();
		expect([...document.querySelectorAll('path.zone[data-zone-area]')].map((p) => p.getAttribute('data-zone-area'))).toEqual(LISTED);
		// No colour by hour, no lines between countries: the land is one, edged by the coast.
		expect(document.querySelectorAll('[data-hour]')).toHaveLength(0);
		expect(screen.getByTestId('zone-map-borders').getAttribute('d')).toBe('M1700 250l110 0');
		expect(document.querySelectorAll('circle')).toHaveLength(0);
		// Nothing chosen: nothing shaded.
		expect(screen.queryAllByTestId('zone-map-chosen-strip')).toHaveLength(0);
		const cells = [...document.querySelectorAll('[data-testid="zone-map-strip"] .cell')];
		expect(cells.map((c) => [c.getAttribute('data-std'), c.classList.contains('fraction')])).toEqual([
			['-300', false],
			['0', false],
			['60', false],
			['120', false],
			['330', true]
		]);
		expect([...document.querySelectorAll('[data-testid="zone-map-strip"] .word')].map((l) => l.textContent)).toEqual(['-5', 'UTC', '+1', '+2', '']);
		expect(screen.getByTestId('zone-map-strip').getAttribute('aria-hidden')).toBe('true');
		expect(screen.getByTestId('zone-map-credit').textContent).toBe(
			'Time zone borders: © OpenStreetMap contributors, from timezone-boundary-builder (ODbL).'
		);
		expect(screen.getByTestId('zone-map-credit').querySelector('a')).toBeNull();
		expect(status()).toBe(HOW);
	});

	it("a click on land picks that place's own zone (so its own summer time)", async () => {
		const { onpick } = show();
		await fireEvent.click(await frame(), { clientX: 1710, clientY: 260 });
		expect(onpick).toHaveBeenCalledWith('Europe/London');
		await fireEvent.click(await frame(), { clientX: 1850, clientY: 380 });
		expect(onpick).toHaveBeenLastCalledWith('Europe/Paris');
		await fireEvent.click(await frame(), { clientX: 1850, clientY: 850 });
		expect(onpick).toHaveBeenLastCalledWith('Africa/Lagos');
	});

	it('pointing anywhere on an hour shades that whole hour (all its land, and its strip of the sea): "UTC+1. Click to choose it."', async () => {
		show();
		const f = await frame();
		// France: every UTC+1 area lights up, Nigeria's too (owner, 2026-11-26: the time zone, never a country).
		await fireEvent.pointerMove(f, { clientX: 1850, clientY: 380 });
		expect(lit()).toEqual(['Africa/Lagos', 'Europe/Paris', 'Europe/Berlin']);
		expect(document.querySelectorAll('[data-testid="zone-map-lit"] path.edge')).toHaveLength(3);
		const strip = screen.getByTestId('zone-map-lit-strip');
		// 7.5°E to 22.5°E.
		expect([strip.getAttribute('x'), strip.getAttribute('width')]).toEqual(['1875', '150']);
		expect(status()).toBe('UTC+1. Click to choose it.');
		expect(cell(60).classList.contains('on')).toBe(true);
		// The sea in UTC+1's strip (15°E): the same hour.
		await fireEvent.pointerMove(f, { clientX: 1950, clientY: 200 });
		expect(status()).toBe('UTC+1. Click to choose it.');
		// India: the half hour, its own narrower strip (78.75°E to 86.25°E).
		await fireEvent.pointerMove(f, { clientX: 2750, clientY: 650 });
		expect(status()).toBe('UTC+5:30. Click to choose it.');
		const half = screen.getByTestId('zone-map-lit-strip');
		expect([half.getAttribute('x'), half.getAttribute('width')]).toEqual(['2587.5', '75']);
		await fireEvent.pointerLeave(f);
		expect(lit()).toEqual([]);
		expect(screen.queryAllByTestId('zone-map-lit-strip')).toHaveLength(0);
		expect(status()).toBe(HOW);
	});

	it("a click on the sea, or on an hour under the map, chooses that hour, starting on its most common rules", async () => {
		const { onpick } = show();
		const f = await frame();
		// UTC+1's strip of the sea: its most common rules are summer time (Paris and Berlin, two, against Lagos's one).
		await fireEvent.click(f, { clientX: 1950, clientY: 200 });
		expect(onpick).toHaveBeenLastCalledWith('Europe/Paris');
		await fireEvent.click(cell(-300));
		expect(onpick).toHaveBeenLastCalledWith('America/New_York');
		await fireEvent.pointerMove(cell(60), { clientX: 10, clientY: 10 });
		expect(lit()).toEqual(['Africa/Lagos', 'Europe/Paris', 'Europe/Berlin']);
		expect(status()).toBe('UTC+1. Click to choose it.');
		// The sea in a strip no hour on this map uses (UTC+6 here): nothing, and said.
		onpick.mockClear();
		await fireEvent.pointerMove(f, { clientX: 2750, clientY: 200 });
		expect(status()).toBe(HOW);
		await fireEvent.click(f, { clientX: 2750, clientY: 200 });
		expect(onpick).not.toHaveBeenCalled();
		expect(status()).toBe('No time zone covers that part of the sea, so nothing was chosen. Click somewhere else.');
	});

	it('the chosen hour is shaded whole (its land brighter, its strip of the sea); pointing at it says it is chosen', async () => {
		const { onpick, rerender } = show('Europe/Paris');
		const f = await frame();
		const chosen = () => [...document.querySelectorAll('[data-chosen-area]')].map((p) => p.getAttribute('data-chosen-area'));
		expect(chosen()).toEqual(['Africa/Lagos', 'Europe/Paris', 'Europe/Berlin']);
		expect(document.querySelectorAll('[data-testid="zone-map-chosen"] path.edge')).toHaveLength(3);
		expect(screen.getByTestId('zone-map-chosen-strip').getAttribute('x')).toBe('1875');
		expect(cell(60).classList.contains('chosen')).toBe(true);
		await fireEvent.pointerMove(f, { clientX: 1850, clientY: 850 });
		expect(status()).toBe('UTC+1: the time zone chosen.');
		expect(lit()).toEqual([]);
		// A click on the chosen hour's strip of the sea or its hour under the map keeps the row's zone.
		await fireEvent.click(f, { clientX: 1950, clientY: 200 });
		await fireEvent.click(cell(60));
		expect(onpick).not.toHaveBeenCalled();
		await rerender({ value: 'Asia/Kolkata' });
		expect(chosen()).toEqual(['Asia/Kolkata']);
	});

	it("a zone drawn in another's area, or no area at all (UTC, Etc/GMT+5), marks its hour; one nobody knows is said", async () => {
		const { rerender } = show('Europe/Jersey');
		await frame();
		expect(document.querySelector('[data-chosen-area]')?.getAttribute('data-chosen-area')).toBe('Europe/London');
		expect(status()).toBe(HOW);
		await rerender({ value: 'UTC' });
		expect(document.querySelector('[data-chosen-area]')?.getAttribute('data-chosen-area')).toBe('Europe/London');
		await rerender({ value: 'Etc/GMT+5' });
		expect(document.querySelector('[data-chosen-area]')?.getAttribute('data-chosen-area')).toBe('America/New_York');
		await rerender({ value: 'Hops/Unknown' });
		expect(document.querySelector('[data-chosen-area]')).toBeNull();
		expect(status()).toBe("The time zone chosen isn't one on the map, so nothing is marked. Click the map to choose a time zone.");
		await rerender({ value: '' });
		expect(status()).toBe(HOW);
	});

	it('a click on land no time zone covers (part of Antarctica) picks nothing and says so', async () => {
		const { onpick } = show('Europe/London');
		await frame();
		expect(document.querySelector('path[data-unzoned]')?.getAttribute('d')).toBe(ICE);
		await fireEvent.click(await frame(), { clientX: 2450, clientY: 1550 });
		expect(onpick).not.toHaveBeenCalled();
		expect(status()).toBe('No time zone covers that part of Antarctica, so nothing was chosen. Click on another area.');
	});

	it("a place whose zone this browser can't show can't be picked, and says so without naming it", async () => {
		const { onpick } = show();
		const f = await frame();
		await fireEvent.pointerMove(f, { clientX: 2050, clientY: 1350 });
		expect(status()).toBe('UTC+2. Click to choose it.');
		await fireEvent.click(f, { clientX: 2050, clientY: 1350 });
		expect(onpick).not.toHaveBeenCalled();
		expect(screen.getByTestId('zone-map-problem').textContent).toBe(
			"Couldn't choose that time zone: this browser can't show times there. Choose another area."
		);
		await fireEvent.click(f, { clientX: 1720, clientY: 270 });
		expect(screen.queryByTestId('zone-map-problem')).toBeNull();
	});

	it("a place whose zone this HOPS doesn't offer can't be picked, and says so without naming it", async () => {
		const { onpick } = show('', { zones: ['Europe/London'] });
		await fireEvent.click(await frame(), { clientX: 1850, clientY: 380 });
		expect(onpick).not.toHaveBeenCalled();
		expect(screen.getByTestId('zone-map-problem').textContent).toBe("Couldn't choose that time zone: this HOPS doesn't know it. Choose another area.");
	});

	it('the keyboard: Left and Right move between hours, Enter chooses one', async () => {
		const { onpick } = show('Europe/Paris');
		const f = await frame();
		expect(f.getAttribute('tabindex')).toBe('0');
		expect(f.getAttribute('role')).toBe('application');
		expect(f.getAttribute('aria-label')).toBe('World map of time zones, coloured by hour. Left and Right arrow keys move between hours; Enter chooses one.');
		await fireEvent.focus(f);
		expect(status()).toBe('UTC+1: the time zone chosen. Arrow keys move to another.');
		await fireEvent.keyDown(f, { key: 'ArrowLeft' });
		expect(lit()).toEqual(['Europe/London']);
		expect(status()).toBe('UTC. Press Enter to choose it.');
		expect(cell(0).classList.contains('on')).toBe(true);
		await fireEvent.keyDown(f, { key: 'Enter' });
		expect(onpick).toHaveBeenLastCalledWith('Europe/London');
		await fireEvent.keyDown(f, { key: 'ArrowLeft' });
		await fireEvent.keyDown(f, { key: 'ArrowLeft' });
		expect(status()).toBe('UTC-5. Press Enter to choose it.');
		// Up and Down do nothing now: the summer time is the row's tick box.
		await fireEvent.keyDown(f, { key: 'ArrowUp' });
		expect(status()).toBe('UTC-5. Press Enter to choose it.');
		await fireEvent.keyDown(f, { key: ' ' });
		expect(onpick).toHaveBeenLastCalledWith('America/New_York');
		await fireEvent.blur(f);
		expect(lit()).toEqual([]);
	});

	it('a click gives the map focus without starting the keyboard: the line says what is pointed at', async () => {
		show('America/New_York');
		const f = await frame();
		await fireEvent.pointerMove(f, { clientX: 1850, clientY: 380 });
		await fireEvent.pointerDown(f, { clientX: 1850, clientY: 380 });
		await fireEvent.focus(f);
		await fireEvent.click(f, { clientX: 1850, clientY: 380 });
		expect(status()).toBe('UTC+1. Click to choose it.');
		await fireEvent.blur(f);
		await fireEvent.focus(f);
		expect(status()).toBe('UTC-5: the time zone chosen. Arrow keys move to another.');
	});

	it("Enter on the chosen hour keeps the row's zone (a linked one too); with no zone, the keyboard starts at UTC", async () => {
		const { onpick } = show('Europe/Jersey');
		const f = await frame();
		await fireEvent.focus(f);
		expect(status()).toBe('UTC: the time zone chosen. Arrow keys move to another.');
		await fireEvent.keyDown(f, { key: 'Enter' });
		expect(onpick).toHaveBeenLastCalledWith('Europe/Jersey');
	});

	it('with no zone chosen, the first arrow starts at UTC', async () => {
		show('');
		const f = await frame();
		await fireEvent.focus(f);
		expect(status()).toBe(HOW);
		await fireEvent.keyDown(f, { key: 'ArrowRight' });
		expect(status()).toBe('UTC. Press Enter to choose it.');
	});

	it('no city or zone name in any word on show or given to a screen reader, whatever is pointed at or chosen', async () => {
		const { rerender } = show('Europe/Paris', { zones: ['Europe/London'] });
		const f = await frame();
		const NAMES = /[A-Z][a-z]+\/[A-Z]|London|Paris|Lagos|Kolkata|New York|Jersey|Mars/;
		expect(allWords()).not.toMatch(NAMES);
		await fireEvent.pointerMove(f, { clientX: 1850, clientY: 380 });
		expect(allWords()).not.toMatch(NAMES);
		await fireEvent.click(f, { clientX: 1850, clientY: 850 });
		expect(allWords()).not.toMatch(NAMES);
		await fireEvent.focus(f);
		await fireEvent.keyDown(f, { key: 'ArrowLeft' });
		expect(allWords()).not.toMatch(NAMES);
		await rerender({ value: 'Europe/Jersey' });
		expect(allWords()).not.toMatch(NAMES);
	});

	it('the strip says every whole hour where there is room, else every second or third (UTC always)', async () => {
		const real = await loadZoneMap(readMapFileFromDisk);
		const labels = () => [...document.querySelectorAll('[data-testid="zone-map-strip"] .word')].map((l) => l.textContent).filter(Boolean);
		const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get');
		try {
			width.mockReturnValue(1200);
			const one = show('', { load: async () => real });
			await frame();
			expect(document.querySelectorAll('[data-testid="zone-map-strip"] .cell')).toHaveLength(37);
			expect(labels()).toEqual(['-11', '-10', '-9', '-8', '-7', '-6', '-5', '-4', '-3', '-2', '-1', 'UTC', '+1', '+2', '+3', '+4', '+5', '+6', '+7', '+8', '+9', '+10', '+11', '+12', '+13', '+14']);
			one.unmount();
			width.mockReturnValue(1000);
			const two = show('', { load: async () => real });
			await frame();
			expect(labels()).toEqual(['-10', '-8', '-6', '-4', '-2', 'UTC', '+2', '+4', '+6', '+8', '+10', '+12', '+14']);
			two.unmount();
			// The map at 720 px wide: about 455 px.
			width.mockReturnValue(455);
			show('', { load: async () => real });
			await frame();
			expect(labels()).toEqual(['-9', '-6', '-3', 'UTC', '+3', '+6', '+9', '+12']);
		} finally {
			width.mockRestore();
		}
	});

	it("the row's label reads the loaded map's data: shared once it loads, cleared before each load and when it fails", async () => {
		const load = vi.fn().mockResolvedValueOnce(MAP).mockRejectedValueOnce(new Error('HOPS stopped answering'));
		const { unmount } = show('', { load });
		await frame();
		expect(get(loadedZoneMap)).toBe(MAP);
		unmount();
		expect(get(loadedZoneMap)).toBeNull();
		show('', { load });
		await screen.findByRole('alert');
		expect(get(loadedZoneMap)).toBeNull();
	});

	it("the map's data can't load: said with Retry, and the time zone stays as saved", async () => {
		const load = vi.fn().mockRejectedValueOnce(new Error('HOPS stopped answering')).mockResolvedValueOnce(MAP);
		show('', { load });
		const alert = await screen.findByRole('alert');
		expect(alert.textContent).toContain("Couldn't load the map: HOPS stopped answering. Until it loads, the time zone stays as saved.");
		expect(screen.queryByTestId('zone-map-frame')).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		await waitFor(() => expect(screen.getByTestId('zone-map-frame')).toBeTruthy());
		expect(load).toHaveBeenCalledTimes(2);
	});

	// Review 1 of Task 179, finding 4: HOPS out of reach (no answer at all, or the service worker's 503 "Offline" for
	// a file it hasn't kept) is said as that, never as a raw browser error or as "HOPS didn't send" it.
	for (const [what, fails] of [
		['no answer (the browser\'s own fetch error)', () => Promise.reject(new TypeError('Failed to fetch'))],
		["the service worker's 503 while HOPS is out of reach", () => Promise.resolve(new Response('Offline', { status: 503, headers: { 'Content-Type': 'text/plain' } }))]
	] as const) {
		it(`HOPS can't be reached (${what}): "Couldn't load the map: HOPS couldn't be reached.", with Retry`, async () => {
			const real = globalThis.fetch;
			globalThis.fetch = vi.fn(fails) as unknown as typeof fetch;
			try {
				show('', { load: () => loadZoneMap() });
				const alert = await screen.findByRole('alert');
				expect(alert.textContent).toContain("Couldn't load the map: HOPS couldn't be reached.");
				expect(alert.textContent).not.toMatch(/Failed to fetch|didn't send/);
				expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy();
			} finally {
				globalThis.fetch = real;
			}
		});
	}

	it("the map's data reached but damaged, its hours missing, or its borders damaged: said as Couldn't load the map, with Retry", async () => {
		const names = Array.from({ length: 300 }, (_, i) => `Etc/Z${i}`);
		const shapes = { width: 3600, height: 1640, zones: names.map((z) => [z, 'M0 0l10 0 0 10-10 0z']) };
		const hours = {
			width: 3600,
			height: 1640,
			year: 2027,
			zones: names.map((z) => [z, 0]),
			others: [['UTC', 0], ...Array.from({ length: 39 }, (_, i) => [`Etc/O${i}`, 0])],
			links: Object.fromEntries(Array.from({ length: 200 }, (_, i) => [`Etc/Old${i}`, `Etc/Z${i}`]))
		};
		const borders = { width: 3600, height: 1640, borders: 'M0 0l1 1' };
		const first = show('', { load: async () => readZoneMap({ ...shapes, zones: [['Etc/Z0', 'not a path']] }, hours, borders) });
		expect((await screen.findByRole('alert')).textContent).toContain(
			"Couldn't load the map: the map's time zone shapes are damaged. Until it loads, the time zone stays as saved."
		);
		expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy();
		expect(screen.queryByTestId('zone-map-frame')).toBeNull();
		first.unmount();
		show('', { load: async () => readZoneMap(shapes, { ...hours, zones: names.map((z) => [z]) }, borders) });
		expect((await screen.findByRole('alert')).textContent).toContain(
			"Couldn't load the map: the map's time zone hours are damaged. Until it loads, the time zone stays as saved."
		);
		cleanup();
		show('', { load: async () => readZoneMap(shapes, hours, { ...borders, borders: '' }) });
		expect((await screen.findByRole('alert')).textContent).toContain("Couldn't load the map: the map's time zone borders are damaged.");
	});

	it('is always shown: no × and no Hide', async () => {
		show();
		await frame();
		expect(screen.queryByRole('button', { name: 'Close the map' })).toBeNull();
		expect(screen.queryAllByRole('button')).toHaveLength(0);
	});
});
