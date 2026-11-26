import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor, cleanup } from '@testing-library/svelte';
import { get } from 'svelte/store';
import ZoneMap from './ZoneMap.svelte';
import { hourBands, loadedZoneMap, loadZoneMap, readPath, readZoneMap, type ZoneHours, type ZoneMapData } from '$lib/settings/zoneMap';
import { readMapFileFromDisk } from '../../../test/zoneMapFiles';

// Tasks 175, 176, 182 and 185: the world map under Settings › Global settings › Time zone, the row's one way in. Each
// area is coloured by its hour, with the hours along the bottom as a key; a click inside an area picks that area's own
// zone; the sea, and land no zone covers, pick nothing and say so. The line under the map says the hours a click would
// pick, never a city or a zone's name; the row's zone is marked; and every way it can fail is said.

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
	// A zone drawn as part of another's area (tzdata links it there).
	links: { 'Europe/Jersey': 'Europe/London' }
};
const ZONES = [...LISTED, 'Europe/Jersey'];
const HOW = 'Each colour is an hour from UTC, as the strip under the map shows. Click an area to choose its time zone.';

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
	it("draws every zone's area coloured by its hour, no dots, the hours along the bottom, and the borders' credit", async () => {
		show();
		await frame();
		const areas = [...document.querySelectorAll('path.zone[data-zone-area]')].map((p) => [p.getAttribute('data-zone-area'), p.getAttribute('data-hour')]);
		// The bands west to east: UTC-5 (0), UTC (1), UTC+1 (2), UTC+2 (3), UTC+5:30 (4).
		expect(areas).toEqual([
			['Europe/London', '1'],
			['Africa/Lagos', '2'],
			['Europe/Paris', '2'],
			['Europe/Berlin', '2'],
			['Asia/Kolkata', '4'],
			['America/New_York', '0'],
			['Mars/Olympus_Mons', '3']
		]);
		expect(document.querySelectorAll('circle')).toHaveLength(0);
		// The lines between time zones are drawn once, from the data, on top of the areas.
		expect(screen.getByTestId('zone-map-borders').getAttribute('d')).toBe('M1700 250l110 0');
		// One cell an hour, in its colour, each whole hour with its words ("UTC" for 0); the half hour says its own when
		// pointed at.
		const cells = [...document.querySelectorAll('[data-testid="zone-map-strip"] .cell')];
		expect(cells.map((c) => [c.getAttribute('data-std'), c.getAttribute('data-hour'), c.classList.contains('fraction')])).toEqual([
			['-300', '0', false],
			['0', '1', false],
			['60', '2', false],
			['120', '3', false],
			['330', '4', true]
		]);
		expect([...document.querySelectorAll('[data-testid="zone-map-strip"] .word')].map((l) => l.textContent)).toEqual(['-5', 'UTC', '+1', '+2', '']);
		// The strip is a key for the eye; the line under the map says the same in words.
		expect(screen.getByTestId('zone-map-strip').getAttribute('aria-hidden')).toBe('true');
		expect(screen.getByTestId('zone-map-credit').textContent).toBe(
			'Time zone borders: © OpenStreetMap contributors, from timezone-boundary-builder (ODbL).'
		);
		// The credit is plain text: no link (HOPS never opens a new tab).
		expect(screen.getByTestId('zone-map-credit').querySelector('a')).toBeNull();
		expect(status()).toBe(HOW);
	});

	it('a click anywhere inside an area picks that area\'s own zone', async () => {
		const { onpick } = show();
		await fireEvent.click(await frame(), { clientX: 1710, clientY: 260 });
		expect(onpick).toHaveBeenCalledWith('Europe/London');
		await fireEvent.click(await frame(), { clientX: 1090, clientY: 470 });
		expect(onpick).toHaveBeenLastCalledWith('America/New_York');
		// Two areas in the same hour each keep their own zone (and so their own summer time).
		await fireEvent.click(await frame(), { clientX: 1850, clientY: 380 });
		expect(onpick).toHaveBeenLastCalledWith('Europe/Paris');
		await fireEvent.click(await frame(), { clientX: 1850, clientY: 850 });
		expect(onpick).toHaveBeenLastCalledWith('Africa/Lagos');
	});

	it("pointing at an area lights it up and says its hours: France \"UTC+1 (UTC+2 in summer)\", Nigeria \"UTC+1, no summer time\", India \"UTC+5:30\"", async () => {
		show();
		const f = await frame();
		await fireEvent.pointerMove(f, { clientX: 1850, clientY: 380 });
		// The whole time zone lights up (owner, 2026-11-26: "highlight a timezone"), never France alone; edged as one.
		expect(lit()).toEqual(['Europe/Paris', 'Europe/Berlin']);
		expect(document.querySelectorAll('[data-testid="zone-map-lit"] path.edge')).toHaveLength(2);
		expect(status()).toBe('UTC+1 (UTC+2 in summer). Click to choose it.');
		// Its hour is marked on the strip too.
		expect(cell(60).classList.contains('on')).toBe(true);
		await fireEvent.pointerMove(f, { clientX: 1850, clientY: 850 });
		// Nigeria: UTC+1 too, but another time zone (no summer time): it alone.
		expect(lit()).toEqual(['Africa/Lagos']);
		expect(status()).toBe('UTC+1, no summer time. Click to choose it.');
		await fireEvent.pointerMove(f, { clientX: 2750, clientY: 650 });
		expect(status()).toBe('UTC+5:30, no summer time. Click to choose it.');
		expect(cell(330).classList.contains('on')).toBe(true);
		expect(cell(60).classList.contains('on')).toBe(false);
		await fireEvent.pointerLeave(f);
		expect(lit()).toEqual([]);
		expect(status()).toBe(HOW);
	});

	it('pointing at an hour on the strip lights up every area in that hour, and says so; a click there picks nothing', async () => {
		const { onpick } = show();
		await frame();
		await fireEvent.pointerMove(cell(60), { clientX: 10, clientY: 10 });
		expect(lit()).toEqual(['Africa/Lagos', 'Europe/Paris', 'Europe/Berlin']);
		expect(status()).toBe('Areas on UTC+1 are lit up. Click one to choose it.');
		expect(cell(60).classList.contains('on')).toBe(true);
		await fireEvent.pointerMove(cell(330), { clientX: 10, clientY: 10 });
		expect(lit()).toEqual(['Asia/Kolkata']);
		expect(status()).toBe('Areas on UTC+5:30 are lit up. Click one to choose it.');
		await fireEvent.click(cell(330));
		expect(onpick).not.toHaveBeenCalled();
		expect(status()).toBe('The hours under the map are a key, so nothing was chosen. Click an area on the map.');
	});

	it('the chosen zone is filled; pointing at it says it is the time zone chosen', async () => {
		const { rerender } = show('Europe/Paris');
		const f = await frame();
		// The chosen time zone is filled, all of it, edged as one.
		const chosen = () => [...document.querySelectorAll('[data-chosen-area]')].map((p) => p.getAttribute('data-chosen-area'));
		expect(chosen()).toEqual(['Europe/Paris', 'Europe/Berlin']);
		expect(document.querySelectorAll('[data-testid="zone-map-chosen"] path.edge')).toHaveLength(2);
		await fireEvent.pointerMove(f, { clientX: 1850, clientY: 380 });
		expect(status()).toBe('UTC+1 (UTC+2 in summer): the time zone chosen.');
		// Berlin is in it too.
		await fireEvent.pointerMove(f, { clientX: 1930, clientY: 380 });
		expect(status()).toBe('UTC+1 (UTC+2 in summer): the time zone chosen.');
		// The chosen area is drawn on its own, never twice.
		expect(lit()).toEqual([]);
		await fireEvent.pointerMove(cell(60), { clientX: 10, clientY: 10 });
		expect(lit()).toEqual(['Africa/Lagos']);
		await rerender({ value: 'Asia/Kolkata' });
		expect(document.querySelector('[data-chosen-area]')?.getAttribute('data-chosen-area')).toBe('Asia/Kolkata');
	});

	it("a zone drawn in another's area marks that area; a zone that is no place is said in hours", async () => {
		const { rerender } = show('Europe/Jersey');
		await frame();
		expect(document.querySelector('[data-chosen-area]')?.getAttribute('data-chosen-area')).toBe('Europe/London');
		expect(status()).toBe(HOW);
		await rerender({ value: 'UTC' });
		expect(document.querySelector('[data-chosen-area]')).toBeNull();
		expect(status()).toBe("UTC isn't an area on the map, so nothing is marked. Click an area to choose a time zone.");
		await rerender({ value: 'Etc/GMT+5' });
		expect(status()).toBe("UTC-5 isn't an area on the map, so nothing is marked. Click an area to choose a time zone.");
		// A zone whose hours aren't known at all: still no name.
		await rerender({ value: 'Hops/Unknown' });
		expect(status()).toBe("The time zone chosen isn't an area on the map, so nothing is marked. Click an area to choose a time zone.");
		await rerender({ value: '' });
		expect(status()).toBe(HOW);
	});

	it('a click on the sea picks nothing and says so, however near an area (no nearest place is picked)', async () => {
		const { onpick } = show('Europe/London');
		const f = await frame();
		await fireEvent.click(f, { clientX: 2600, clientY: 1200 });
		expect(onpick).not.toHaveBeenCalled();
		expect(status()).toBe("That's sea, so nothing was chosen. Click on land.");
		// One map unit outside London's area.
		await fireEvent.click(f, { clientX: 1699, clientY: 300 });
		expect(onpick).not.toHaveBeenCalled();
		// Pointing at land again: the hint goes.
		await fireEvent.pointerMove(f, { clientX: 1720, clientY: 270 });
		expect(status()).not.toContain('sea');
	});

	it('a click on land no time zone covers (part of Antarctica) picks nothing and says so', async () => {
		const { onpick } = show('Europe/London');
		await frame();
		expect(document.querySelector('path[data-unzoned]')?.getAttribute('d')).toBe(ICE);
		await fireEvent.click(await frame(), { clientX: 2450, clientY: 1550 });
		expect(onpick).not.toHaveBeenCalled();
		expect(status()).toBe('No time zone covers that part of Antarctica, so nothing was chosen. Click on another area.');
	});

	it("an area whose zone this browser can't show can't be picked, and says so without naming it", async () => {
		const { onpick } = show();
		const f = await frame();
		await fireEvent.pointerMove(f, { clientX: 2050, clientY: 1350 });
		expect(status()).toBe('UTC+2, no summer time. Click to choose it.');
		await fireEvent.click(f, { clientX: 2050, clientY: 1350 });
		expect(onpick).not.toHaveBeenCalled();
		expect(screen.getByTestId('zone-map-problem').textContent).toBe(
			"Couldn't choose that time zone: this browser can't show times there. Choose another area."
		);
		// The next click that works clears it.
		await fireEvent.click(f, { clientX: 1720, clientY: 270 });
		expect(screen.queryByTestId('zone-map-problem')).toBeNull();
	});

	it("an area whose zone this HOPS doesn't offer can't be picked, and says so without naming it", async () => {
		const { onpick } = show('', { zones: ['Europe/London'] });
		await fireEvent.click(await frame(), { clientX: 1850, clientY: 380 });
		expect(onpick).not.toHaveBeenCalled();
		expect(screen.getByTestId('zone-map-problem').textContent).toBe("Couldn't choose that time zone: this HOPS doesn't know it. Choose another area.");
	});

	it('the keyboard: Left and Right move between hours, Up and Down between their summer-time rules, Enter chooses', async () => {
		const { onpick } = show('Europe/Paris');
		const f = await frame();
		expect(f.getAttribute('tabindex')).toBe('0');
		expect(f.getAttribute('role')).toBe('application');
		expect(f.getAttribute('aria-label')).toBe(
			'World map of time zones, coloured by hour. Left and Right arrow keys move between hours, Up and Down between their summer-time rules; Enter chooses.'
		);
		// It starts on the row's zone's group, lit up and said in words, never a city.
		await fireEvent.focus(f);
		expect(lit()).toEqual([]);
		expect(status()).toBe('UTC+1, with summer time (late March to late October): the time zone chosen. Arrow keys move to another.');
		await fireEvent.keyDown(f, { key: 'ArrowUp' });
		expect(lit()).toEqual(['Africa/Lagos']);
		expect(status()).toBe('UTC+1, no summer time. Press Enter to choose it.');
		// At the end of the band, it stays.
		await fireEvent.keyDown(f, { key: 'ArrowUp' });
		expect(status()).toBe('UTC+1, no summer time. Press Enter to choose it.');
		await fireEvent.keyDown(f, { key: 'Enter' });
		expect(onpick).toHaveBeenLastCalledWith('Africa/Lagos');
		await fireEvent.keyDown(f, { key: 'ArrowLeft' });
		expect(status()).toBe('UTC, with summer time (late March to late October). Press Enter to choose it.');
		expect(cell(0).classList.contains('on')).toBe(true);
		await fireEvent.keyDown(f, { key: 'ArrowLeft' });
		expect(status()).toBe('UTC-5, with summer time (mid March to early November). Press Enter to choose it.');
		await fireEvent.keyDown(f, { key: 'ArrowLeft' });
		expect(status()).toBe('UTC-5, with summer time (mid March to early November). Press Enter to choose it.');
		await fireEvent.keyDown(f, { key: ' ' });
		expect(onpick).toHaveBeenLastCalledWith('America/New_York');
		await fireEvent.blur(f);
		expect(lit()).toEqual([]);
	});

	it('a click gives the map focus without starting the keyboard: the line says what was clicked', async () => {
		show('America/New_York');
		const f = await frame();
		await fireEvent.pointerMove(f, { clientX: 1850, clientY: 380 });
		await fireEvent.pointerDown(f, { clientX: 1850, clientY: 380 });
		await fireEvent.focus(f);
		await fireEvent.click(f, { clientX: 1850, clientY: 380 });
		expect(status()).toBe('UTC+1 (UTC+2 in summer). Click to choose it.');
		// Tabbed to afterwards: the keyboard starts.
		await fireEvent.blur(f);
		await fireEvent.focus(f);
		expect(status()).toBe('UTC-5, with summer time (mid March to early November): the time zone chosen. Arrow keys move to another.');
	});

	it("Enter on the row's own group keeps the row's zone (a linked one too); with no zone, the keyboard starts at UTC", async () => {
		const { onpick } = show('Europe/Jersey');
		const f = await frame();
		await fireEvent.focus(f);
		expect(status()).toBe('UTC, with summer time (late March to late October): the time zone chosen. Arrow keys move to another.');
		await fireEvent.keyDown(f, { key: 'Enter' });
		expect(onpick).toHaveBeenLastCalledWith('Europe/Jersey');
	});

	it('with no zone chosen, the first arrow starts at UTC', async () => {
		show('');
		const f = await frame();
		await fireEvent.focus(f);
		expect(status()).toBe(HOW);
		await fireEvent.keyDown(f, { key: 'ArrowRight' });
		expect(status()).toBe('UTC, with summer time (late March to late October). Press Enter to choose it.');
	});

	it('no city or zone name in any word on show or given to a screen reader, whatever is pointed at or chosen', async () => {
		const { rerender } = show('Europe/Paris', { zones: ['Europe/London'] });
		const f = await frame();
		const NAMES = /[A-Z][a-z]+\/[A-Z]|London|Paris|Lagos|Kolkata|New York|Jersey|Mars/;
		expect(allWords()).not.toMatch(NAMES);
		await fireEvent.pointerMove(f, { clientX: 1850, clientY: 380 });
		expect(allWords()).not.toMatch(NAMES);
		await fireEvent.click(f, { clientX: 1850, clientY: 850 }); // not offered: the problem line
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
