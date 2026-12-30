import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { tick } from 'svelte';
import ZoneMap from './ZoneMap.svelte';
import { hourBands, loadedZoneMap, loadZoneMap, readPath, readZoneMap, type ZoneHours, type ZoneMapData } from '#lib/settings/zoneMap.ts';
import { hoverCardState, resetHoverCard, HOVER_DELAY_MS } from '#lib/utils/hoverCard.ts';
import { forgetServerClock, noteServerClock } from '#lib/utils/dateTime.ts';

// jsdom has no canvas: ZoneMap measures its hour words without one (its own fallback), so getContext answers null
// here rather than printing jsdom's "Not implemented" line for every map drawn (branch review W4).
let noCanvas: ReturnType<typeof vi.spyOn>;
beforeEach(() => {
	noCanvas = vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation(() => null);
});
afterEach(() => noCanvas.mockRestore());

// Tasks 175, 176, 182 and 185: the world map under Settings › Global settings › Time zone, the row's one way in. A plain
// map (owner, 2026-11-26: "shading of timezone, not countries"): the chosen hour is shaded as a band (its strip of the
// sea and every area on it), and the hour under the pointer more lightly. A click on land picks that place's own zone;
// on the sea, or on an hour under the map, that hour's most common rules. Land no zone covers picks nothing and says
// so. The line under the map says the hour, never a city or a zone's name; and every way it can fail is said.

const box = (x: number, y: number, w: number, h: number) => `M${x} ${y}l${w} 0 0 ${h}-${w} 0z`;
const AREAS: Record<string, string> = {
	'Europe/London': box(1700, 250, 110, 90),
	'Europe/Paris': box(1820, 350, 80, 70),
	// Berlin keeps Paris's time all year (the same hour and the same summer time).
	'Europe/Berlin': box(1900, 350, 60, 70),
	'Africa/Lagos': box(1820, 800, 80, 80),
	'Asia/Kolkata': box(2700, 600, 100, 100),
	'America/New_York': box(1000, 400, 100, 80),
	// A zone this browser doesn't know (as on a very old browser, for a newer zone).
	'Mars/Olympus_Mons': box(2000, 1300, 100, 100)
};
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
	shapes: LISTED.map((zone) => ({ zone, d: AREAS[zone], ...readPath(AREAS[zone]) })),
	zones: LISTED,
	hours: HOURS,
	bands: hourBands(LISTED, HOURS),
	drawn: true,
	noArea: new Set<string>(),
	land: box(1000, 200, 2000, 1000),
	// A zone drawn as part of another's area (tzdata links it there).
	links: { 'Europe/Jersey': 'Europe/London' }
};
const ZONES = [...LISTED, 'Europe/Jersey'];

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
	const onsay = vi.fn();
	const r = render(ZoneMap, { props: { id: 'tz-map', value, zones: more.zones ?? ZONES, onpick, onsay, load: more.load ?? (async () => MAP) } });
	return { ...r, onpick, onsay };
}
const frame = () => screen.findByTestId('zone-map-frame');
/** Lets an answered load's own steps run, and the screen catch up. */
const settle = async () => {
	await Promise.resolve();
	await Promise.resolve();
	await tick();
};
const chosen = () => [...document.querySelectorAll('[data-chosen-area]')].map((p) => p.getAttribute('data-chosen-area'));
const problem = () => screen.queryByTestId('zone-map-problem')?.textContent ?? null;
/** Every word on show, and every word a screen reader is given. */
const allWords = () =>
	[document.body.textContent ?? '', ...[...document.querySelectorAll('[aria-label]')].map((e) => e.getAttribute('aria-label') ?? '')].join(' ');

describe('the Time zone map', () => {
	it('draws a clean map: the land one shape with a halo, a line at each hour\'s edge, the hours along the bottom, and the credit', async () => {
		show('');
		await frame();
		expect(document.querySelector('svg')?.getAttribute('viewBox')).toBe('0 0 3600 1640');
		// The land is one path (Natural Earth's), drawn twice (its halo, then itself), not one per country.
		expect(screen.getByTestId('zone-map-land').getAttribute('d')).toBe(MAP.land);
		expect(document.querySelector('path.halo')?.getAttribute('d')).toBe(MAP.land);
		// A line down the sea at each hour's edge: every 15°, from 172.5°W.
		const lines = screen.getByTestId('zone-map-hour-lines').getAttribute('d')!;
		expect(lines.split('M')).toHaveLength(25);
		expect(lines.startsWith('M75 0V1640M225 0V1640')).toBe(true);
		// The hours along the bottom: -11 … +12, with +13 and +14 above -11 and -10.
		const cells = [...screen.getByTestId('zone-map-hours').querySelectorAll(':scope > .hour')];
		expect(cells.map((c) => c.getAttribute('data-std'))).toEqual(Array.from({ length: 24 }, (_, i) => String((i - 11) * 60)));
		expect(cells[0].textContent).toBe('+13-11');
		expect(cells[11].textContent).toBe('UTC');
		// +12's half cell has no word: its word sits above it, a whole cell wide (review 3, finding 3).
		expect(cells[23].textContent).toBe('');
		expect(document.querySelector('.above[data-std="720"]')?.textContent).toBe('+12');
		// No line of words under the map, no dots, no lines between countries.
		expect(screen.queryByTestId('zone-map-status')).toBeNull();
		expect(document.querySelectorAll('circle')).toHaveLength(0);
		expect(screen.getByTestId('zone-map-credit').textContent).toBe('Map: © OpenStreetMap contributors (ODbL)');
		expect(screen.getByTestId('zone-map-credit').querySelector('a')).toBeNull();
	});

	it('pointing at an hour (land, sea, or its cell along the bottom) shades its column grey and its land, and marks its cell', async () => {
		show('Africa/Lagos');
		const f = await frame();
		const lit = () => [...document.querySelectorAll('[data-pointed-area]')].map((p) => p.getAttribute('data-pointed-area'));
		await fireEvent.pointerMove(f, { clientX: 1720, clientY: 270 });
		expect(lit()).toEqual(['Europe/London']);
		expect(screen.getByTestId('zone-map-lit-strip').getAttribute('x')).toBe('1725');
		expect(document.querySelector('.hour[data-std="0"]')?.classList.contains('on')).toBe(true);
		// The sea in UTC-5's strip.
		await fireEvent.pointerMove(f, { clientX: 1060, clientY: 200 });
		expect(lit()).toEqual(['America/New_York']);
		// The chosen hour is never shaded grey too.
		await fireEvent.pointerMove(f, { clientX: 1850, clientY: 380 });
		expect(lit()).toEqual([]);
		expect(screen.queryAllByTestId('zone-map-lit-strip')).toHaveLength(0);
		await fireEvent.pointerLeave(f);
		// An hour's cell along the bottom.
		await fireEvent.pointerEnter(document.querySelector('.hour[data-std="0"]')!);
		expect(lit()).toEqual(['Europe/London']);
		await fireEvent.pointerLeave(document.querySelector('.hour[data-std="0"]')!);
		expect(lit()).toEqual([]);
		// Still no words under the map.
		expect(screen.queryByTestId('zone-map-status')).toBeNull();
	});

	it('a click on an hour along the bottom (or +13 / +14 above) chooses it; an hour no place keeps does nothing', async () => {
		const { onpick } = show('');
		await frame();
		await fireEvent.click(document.querySelector('.hour[data-std="60"]')!);
		expect(onpick).toHaveBeenLastCalledWith('Europe/Paris');
		onpick.mockClear();
		await fireEvent.click(document.querySelector('.hour[data-std="-600"]')!); // no zone on -10 on this map
		expect(onpick).not.toHaveBeenCalled();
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

	it('a click on the sea chooses the hour of its strip, starting on its most common rules; a strip no hour uses is said', async () => {
		const { onpick } = show();
		const f = await frame();
		// UTC+1's strip (15°E): summer time (Paris and Berlin, two, against Lagos's one).
		await fireEvent.click(f, { clientX: 1950, clientY: 200 });
		expect(onpick).toHaveBeenLastCalledWith('Europe/Paris');
		onpick.mockClear();
		// UTC+6's strip: no zone uses that hour on this map.
		await fireEvent.click(f, { clientX: 2750, clientY: 200 });
		expect(onpick).not.toHaveBeenCalled();
		expect(problem()).toBe('No time zone covers that part of the sea, so nothing was chosen. Click somewhere else.');
	});

	it('the chosen hour is one band: its strip of the sea, and all its land (every area on that hour) in a lighter shade', async () => {
		const { onpick, rerender } = show('Europe/Paris');
		const f = await frame();
		expect(chosen()).toEqual(['Africa/Lagos', 'Europe/Paris', 'Europe/Berlin']);
		expect(document.querySelector('.hour[data-std="60"]')?.classList.contains('chosen')).toBe(true);
		const strip = screen.getByTestId('zone-map-chosen-strip');
		expect([strip.getAttribute('x'), strip.getAttribute('width')]).toEqual(['1875', '150']);
		// Kept to the land drawn.
		// One tint, kept to the land drawn (its outline included), with no edge: no halo, outline or stroke over it.
		expect(screen.getByTestId('zone-map-chosen').getAttribute('mask')).toBe('url(#tz-map-land-mask)');
		const kids = [...document.querySelector('svg')!.children];
		const at = (test: (e: Element) => boolean) => {
			const i = kids.findIndex(test);
			expect(i).toBeGreaterThanOrEqual(0);
			return i;
		};
		// The halo under the column, the land under the tint.
		expect(at((e) => e.classList.contains('halo'))).toBeLessThan(at((e) => e.classList.contains('band-sea')));
		expect(at((e) => e.classList.contains('land'))).toBeLessThan(at((e) => e.getAttribute('data-testid') === 'zone-map-chosen'));
		// No stroke on the tint but its own colour (its areas meet with no seam).
		expect(document.querySelector('path.band-land')?.getAttribute('stroke')).toBeNull();
		// A click on the chosen hour's sea keeps the row's zone.
		await fireEvent.click(f, { clientX: 1950, clientY: 200 });
		expect(onpick).not.toHaveBeenCalled();
		await rerender({ value: 'Asia/Kolkata' });
		expect(chosen()).toEqual(['Asia/Kolkata']);
		// A half hour: its own narrower strip.
		expect(screen.getByTestId('zone-map-chosen-strip').getAttribute('width')).toBe('75');
	});

	it("a zone drawn in another's area, or no area at all (UTC, Etc/GMT+5), shades its hour; one nobody knows, nothing", async () => {
		const { rerender } = show('Europe/Jersey');
		await frame();
		expect(chosen()).toEqual(['Europe/London']);
		await rerender({ value: 'UTC' });
		expect(chosen()).toEqual(['Europe/London']);
		await rerender({ value: 'Etc/GMT+5' });
		expect(chosen()).toEqual(['America/New_York']);
		await rerender({ value: 'Hops/Unknown' });
		expect(chosen()).toEqual([]);
		expect(screen.queryAllByTestId('zone-map-chosen-strip')).toHaveLength(0);
	});

	it("a place whose zone this browser can't show can't be picked, and says so without naming it", async () => {
		const { onpick } = show();
		const f = await frame();
		await fireEvent.click(f, { clientX: 2050, clientY: 1350 });
		expect(onpick).not.toHaveBeenCalled();
		expect(problem()).toBe("Couldn't choose that time zone: this browser can't show times there. Choose another place.");
		await fireEvent.click(f, { clientX: 1720, clientY: 270 });
		expect(problem()).toBeNull();
	});

	it("a place whose zone this HOPS doesn't offer can't be picked, and says so without naming it", async () => {
		const { onpick } = show('', { zones: ['Europe/London'] });
		await fireEvent.click(await frame(), { clientX: 1850, clientY: 380 });
		expect(onpick).not.toHaveBeenCalled();
		expect(problem()).toBe("Couldn't choose that time zone: this HOPS doesn't know it. Choose another place.");
	});

	it('the keyboard: Left and Right choose the next hour west or east (its most common rules), and stop at the ends', async () => {
		const { onpick, rerender } = show('Europe/Paris');
		const f = await frame();
		expect(f.getAttribute('tabindex')).toBe('0');
		expect(f.getAttribute('role')).toBe('application');
		expect(f.getAttribute('aria-label')).toBe(
			'World map of time zones. Click your time zone, or press the Left and Right arrow keys to choose the next hour west or east.'
		);
		await fireEvent.keyDown(f, { key: 'ArrowLeft' });
		expect(onpick).toHaveBeenLastCalledWith('Europe/London');
		await rerender({ value: 'America/New_York' });
		onpick.mockClear();
		await fireEvent.keyDown(f, { key: 'ArrowLeft' });
		expect(onpick).not.toHaveBeenCalled();
		await fireEvent.keyDown(f, { key: 'ArrowRight' });
		expect(onpick).toHaveBeenLastCalledWith('Europe/London');
		// With nothing chosen, the first arrow chooses UTC.
		await rerender({ value: '' });
		await fireEvent.keyDown(f, { key: 'ArrowRight' });
		expect(onpick).toHaveBeenLastCalledWith('Europe/London');
	});

	// Task 9.39 (A39-12): Alt+Left is the browser's Back (Command+Left on a Mac), never the next hour west.
	it.each([{ altKey: true }, { metaKey: true }, { ctrlKey: true }])('an arrow with %o held is left to the browser', async (held) => {
		const { onpick } = show('Europe/Paris');
		const f = await frame();
		// fireEvent answers false when the page stopped the browser's own action.
		expect(await fireEvent.keyDown(f, { key: 'ArrowLeft', ...held })).toBe(true);
		expect(onpick).not.toHaveBeenCalled();
	});

	it('what goes under the map (the tick box) is drawn there, above the credit', async () => {
		const { createRawSnippet } = await import('svelte');
		const below = createRawSnippet(() => ({ render: () => '<p data-testid="under-map">Tick box here</p>' }));
		render(ZoneMap, { props: { id: 'tz-map', value: '', zones: ZONES, onpick: vi.fn(), load: async () => MAP, below } });
		const under = await screen.findByTestId('under-map');
		const credit = screen.getByTestId('zone-map-credit');
		expect(under.compareDocumentPosition(credit) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
		expect(screen.getByTestId('zone-map-frame').compareDocumentPosition(under) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
	});

	it('review 1, finding 9: a saved zone whose hour has no place on the map says so under the map; one nobody knows too', async () => {
		const { rerender } = show('Hops/Unknown');
		await frame();
		expect(screen.getByTestId('zone-map-unshaded').textContent).toBe("The time zone in use isn't one on the map, so nothing is shaded.");
		await rerender({ value: 'Etc/GMT+12' });
		expect(screen.getByTestId('zone-map-unshaded').textContent).toBe("UTC-12 isn't an hour on the map, so nothing is shaded.");
		await rerender({ value: 'Europe/Paris' });
		expect(screen.queryByTestId('zone-map-unshaded')).toBeNull();
	});

	it('review 1, finding 2: an hour with no place to stand for it is said, and nothing is chosen', async () => {
		const casey: ZoneMapData = { ...MAP, zones: [...MAP.zones, 'Antarctica/Casey'], hours: new Map([...HOURS, ['Antarctica/Casey', { std: 480, summer: null }]]) };
		casey.bands = hourBands(casey.zones, casey.hours);
		const { onpick } = show('', { load: async () => casey });
		await frame();
		await fireEvent.click(document.querySelector('.hour[data-std="480"]')!);
		expect(onpick).not.toHaveBeenCalled();
		expect(problem()).toBe("Couldn't choose UTC+8: no place on the map keeps that hour. Choose another hour.");
	});

	it('owner, 2026-11-27 (finding 13): a half hour chosen tints its own narrow column and its land; no cell is filled', async () => {
		show('Asia/Kolkata');
		await frame();
		expect(chosen()).toEqual(['Asia/Kolkata']);
		expect(screen.getByTestId('zone-map-chosen-strip').getAttribute('width')).toBe('75');
		expect(document.querySelectorAll('.hour.chosen, .above.chosen')).toHaveLength(0);
	});

	// Owner, 2026-11-27 (review 2): "on narrow screens display a drop down picker of timezones rather than the image";
	// review 3: the drop-down is the row's own value (the page draws it), so here only the lines under it remain.
	describe('too narrow for a readable hour row: no map; the row shows a drop-down instead', () => {
		let width: ReturnType<typeof vi.spyOn>;
		beforeEach(() => {
			width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(455); // the map at 720 px
		});
		afterEach(() => width.mockRestore());
		const hoursOnly = async () => ({ ...MAP, shapes: [], land: '', drawn: false });

		it('no map, no hour row, no credit and no drop-down of its own; it says the row is narrow; only the hours load', async () => {
			const load = vi.fn(async () => MAP);
			const loadHours = vi.fn(hoursOnly);
			const onmode = vi.fn();
			render(ZoneMap, { props: { id: 'tz-map', value: 'Europe/Paris', zones: ZONES, onpick: vi.fn(), load, loadHours, onmode } });
			await waitFor(() => expect(onmode).toHaveBeenLastCalledWith(true));
			await waitFor(() => expect(loadHours).toHaveBeenCalledTimes(1));
			expect(screen.queryByTestId('zone-map-frame')).toBeNull();
			expect(screen.queryByTestId('zone-map-hours')).toBeNull();
			expect(screen.queryByTestId('zone-map-credit')).toBeNull();
			expect(document.querySelector('select')).toBeNull();
			expect(load).not.toHaveBeenCalled();
		});

		// Task 9.39 (A39-13): the drop-down says its own refusals under the row (the page's words); this one was the map's.
		it("a refused click on the map isn't said under the drop-down once the window is narrower", async () => {
			width.mockReturnValue(1200);
			show();
			await fireEvent.click(await frame(), { clientX: 2050, clientY: 1350 });
			expect(problem()).toContain('Choose another place.');
			width.mockReturnValue(455);
			window.dispatchEvent(new Event('resize'));
			await waitFor(() => expect(screen.queryByTestId('zone-map-frame')).toBeNull());
			expect(problem()).toBeNull();
		});

		it('review 3, finding 2: a saved zone with no hour is said without naming a map', async () => {
			const { rerender } = render(ZoneMap, { props: { id: 'tz-map', value: 'Etc/GMT+12', zones: ZONES, onpick: vi.fn(), loadHours: hoursOnly } });
			expect((await screen.findByTestId('zone-map-unshaded')).textContent).toBe("UTC-12 isn't an hour in the list, so none is chosen.");
			await rerender({ value: 'Hops/Unknown' });
			expect(screen.getByTestId('zone-map-unshaded').textContent).toBe("The time zone in use isn't one in the list, so none is chosen.");
		});

		// Review 4, finding 2 (R3): an older answer never stands in for a newer one.
		it('two loads crossing (the window widened while the hours load): only the latest load counts, so the map is drawn', async () => {
			let answerHours!: (d: ZoneMapData) => void;
			let answerMap!: (d: ZoneMapData) => void;
			const loadHours = vi.fn(() => new Promise<ZoneMapData>((r) => (answerHours = r)));
			const load = vi.fn(() => new Promise<ZoneMapData>((r) => (answerMap = r)));
			const onmode = vi.fn();
			render(ZoneMap, { props: { id: 'tz-map', value: 'Europe/Paris', zones: ZONES, onpick: vi.fn(), load, loadHours, onmode } });
			await waitFor(() => expect(loadHours).toHaveBeenCalledTimes(1));
			width.mockReturnValue(1200);
			window.dispatchEvent(new Event('resize'));
			await waitFor(() => expect(load).toHaveBeenCalledTimes(1));
			// The map answers first, the hours alone last.
			answerMap(MAP);
			await frame();
			answerHours(await hoursOnly());
			await settle();
			expect(screen.getByTestId('zone-map-frame')).toBeTruthy();
			expect(get(loadedZoneMap)?.drawn).toBe(true);
			expect(onmode).toHaveBeenLastCalledWith(false);
			expect(screen.queryByText('Loading…')).toBeNull();
		});

		it('two loads crossing, the earlier one still out when the latest answers: no "Loading…" stands in for the latest', async () => {
			let answerHours!: (d: ZoneMapData) => void;
			let answerMap!: (d: ZoneMapData) => void;
			const loadHours = vi.fn(() => new Promise<ZoneMapData>((r) => (answerHours = r)));
			const load = vi.fn(() => new Promise<ZoneMapData>((r) => (answerMap = r)));
			render(ZoneMap, { props: { id: 'tz-map', value: 'Europe/Paris', zones: ZONES, onpick: vi.fn(), load, loadHours } });
			await waitFor(() => expect(loadHours).toHaveBeenCalledTimes(1));
			width.mockReturnValue(1200);
			window.dispatchEvent(new Event('resize'));
			await waitFor(() => expect(load).toHaveBeenCalledTimes(1));
			// The hours alone answer first: not the latest, so they are not drawn and the map is still loading.
			answerHours(await hoursOnly());
			await settle();
			expect(screen.getByText('Loading…')).toBeTruthy();
			expect(get(loadedZoneMap)).toBeNull();
			answerMap(MAP);
			await frame();
			expect(get(loadedZoneMap)?.drawn).toBe(true);
		});

		it('wide, but the map came with no shapes to draw: the page is told to show its drop-down', async () => {
			width.mockReturnValue(1200);
			const onmode = vi.fn();
			render(ZoneMap, { props: { id: 'tz-map', value: 'Europe/Paris', zones: ZONES, onpick: vi.fn(), load: hoursOnly, onmode } });
			await waitFor(() => expect(get(loadedZoneMap)).not.toBeNull());
			await waitFor(() => expect(onmode).toHaveBeenLastCalledWith(true));
			expect(screen.queryByTestId('zone-map-frame')).toBeNull();
		});

		it('wide enough: the map, its hour row and its credit; it says the row is wide', async () => {
			width.mockReturnValue(1200);
			const onmode = vi.fn();
			render(ZoneMap, { props: { id: 'tz-map', value: 'Europe/Paris', zones: ZONES, onpick: vi.fn(), load: async () => MAP, onmode } });
			await frame();
			expect(onmode).toHaveBeenLastCalledWith(false);
			expect(screen.getByTestId('zone-map-hours')).toBeTruthy();
			expect(screen.getByTestId('zone-map-credit')).toBeTruthy();
		});
	});

	it('review 3, finding 3: +12 is chosen from its word above the row (a full-size target), not from the half cell under it', async () => {
		const plusTwelve: ZoneMapData = { ...MAP, zones: [...MAP.zones, 'Pacific/Fiji'], hours: new Map([...HOURS, ['Pacific/Fiji', { std: 720, summer: null }]]), shapes: [...MAP.shapes, { zone: 'Pacific/Fiji', d: box(3500, 900, 50, 50), ...readPath(box(3500, 900, 50, 50)) }] };
		plusTwelve.bands = hourBands(plusTwelve.zones, plusTwelve.hours);
		const { onpick } = show('', { load: async () => plusTwelve, zones: [...ZONES, 'Pacific/Fiji'] });
		await frame();
		const word = document.querySelector('.above[data-std="720"]')!;
		expect(word.textContent).toBe('+12');
		await fireEvent.click(word);
		expect(onpick).toHaveBeenLastCalledWith('Pacific/Fiji');
		// The half cell under it has no word of its own.
		expect(document.querySelector('.hour[data-std="720"]')?.textContent).toBe('');
	});

	it('no city or zone name in any word on show or given to a screen reader, whatever is chosen', async () => {
		const { rerender } = show('Europe/Paris', { zones: ['Europe/London'] });
		const f = await frame();
		const NAMES = /[A-Z][a-z]+\/[A-Z]|London|Paris|Lagos|Kolkata|New York|Jersey|Mars/;
		expect(allWords()).not.toMatch(NAMES);
		await fireEvent.click(f, { clientX: 1850, clientY: 850 });
		expect(allWords()).not.toMatch(NAMES);
		await rerender({ value: 'Europe/Jersey' });
		expect(allWords()).not.toMatch(NAMES);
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

	it("the map's data reached but damaged, or its hours missing: said as Couldn't load the map, with Retry", async () => {
		const names = Array.from({ length: 300 }, (_, i) => `Etc/Z${i}`);
		const shapes = { width: 3600, height: 1640, zones: names.map((z) => [z, 'M0 0l10 0 0 10-10 0z']) };
		const hours = {
			width: 3600,
			height: 1640,
			year: 2027,
			noArea: names.slice(295),
			zones: names.map((z) => [z, 0]),
			others: [['UTC', 0], ...Array.from({ length: 39 }, (_, i) => [`Etc/O${i}`, 0])],
			links: Object.fromEntries(Array.from({ length: 200 }, (_, i) => [`Etc/Old${i}`, `Etc/Z${i}`]))
		};
		const first = show('', { load: async () => readZoneMap({ ...shapes, zones: [['Etc/Z0', 'not a path']] }, hours) });
		expect((await screen.findByRole('alert')).textContent).toContain(
			"Couldn't load the map: the map's time zone shapes are damaged. Until it loads, the time zone stays as saved."
		);
		expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy();
		expect(screen.queryByTestId('zone-map-frame')).toBeNull();
		first.unmount();
		show('', { load: async () => readZoneMap(shapes, { ...hours, zones: names.map((z) => [z]) }) });
		expect((await screen.findByRole('alert')).textContent).toContain(
			"Couldn't load the map: the map's time zone hours are damaged. Until it loads, the time zone stays as saved."
		);

	});

	it('is always shown: no × and no Hide', async () => {
		show();
		await frame();
		expect(screen.queryByRole('button', { name: 'Close the map' })).toBeNull();
		expect(screen.queryAllByRole('button')).toHaveLength(0);
	});

	// Task 191 (owner, 2026-11-27): "when hovering over zone in map what time it is in that zone". HOPS's usual hover
	// label, by the pointer: the hour's time now on HOPS's clock, both times when some of its places are on summer time.
	describe("pointing at an hour says the time there", () => {
		// 15 July 2026, 14:02 UTC on HOPS's clock: Paris and Berlin on summer time, Lagos not; New York on summer time.
		const NOW = Date.parse('2026-07-15T14:02:00Z');
		beforeEach(() => {
			resetHoverCard();
			vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'] });
			vi.setSystemTime(NOW);
			noteServerClock(NOW);
		});
		afterEach(() => {
			vi.useRealTimers();
			forgetServerClock();
			resetHoverCard();
		});
		const label = () => get(hoverCardState)?.content.name ?? null;

		it('on land, on the sea, or on its cell: after the hover delay, by the pointer; gone when the pointer leaves', async () => {
			show('Africa/Lagos');
			const f = await frame();
			await fireEvent.pointerMove(f, { clientX: 1850, clientY: 380 });
			await tick();
			expect(label()).toBeNull();
			vi.advanceTimersByTime(HOVER_DELAY_MS);
			expect(label()).toBe('UTC+1 · 15:02 (16:02 where summer time is on)');
			expect(get(hoverCardState)?.at).toEqual({ x: 1850, y: 380 });
			// The sea in UTC-5's strip: every place there (New York) on summer time.
			await fireEvent.pointerMove(f, { clientX: 1060, clientY: 200 });
			await tick();
			expect(label()).toBe('UTC-5 · 10:02 (summer time is on)');
			// Asia/Kolkata: no summer time.
			await fireEvent.pointerMove(f, { clientX: 2750, clientY: 650 });
			await tick();
			expect(label()).toBe('UTC+5:30 · 19:32');
			await fireEvent.pointerLeave(f);
			await fireEvent.pointerLeave(f.parentElement!);
			await tick();
			expect(label()).toBeNull();
			// An hour's cell along the bottom.
			const cell = document.querySelector('.hour[data-std="0"]')!;
			await fireEvent.pointerEnter(cell);
			await fireEvent.pointerMove(cell, { clientX: 1800, clientY: 1700 });
			await tick();
			vi.advanceTimersByTime(HOVER_DELAY_MS);
			expect(label()).toBe('UTC · 15:02 (summer time is on)');
			// An hour no place keeps: nothing to say, no label.
			await fireEvent.pointerLeave(cell);
			await tick();
			expect(label()).toBeNull();
		});

		// Review 1, finding 2: put away by Escape or a click, the label stays away on that hour (pointer twitches, a new
		// minute) until the pointer moves to another hour or leaves the map, as HOPS's hover label does on a tile.
		it('Escape or a click puts it away until another hour or the pointer leaves', async () => {
			show('Africa/Lagos');
			const f = await frame();
			const point = async (x: number, y: number) => {
				await fireEvent.pointerMove(f, { clientX: x, clientY: y });
				await tick();
			};
			await point(2750, 650);
			vi.advanceTimersByTime(HOVER_DELAY_MS);
			expect(label()).toBe('UTC+5:30 · 19:32');
			await fireEvent.keyDown(document, { key: 'Escape' });
			expect(label()).toBeNull();
			await point(2751, 651);
			vi.advanceTimersByTime(60_000);
			await tick();
			await point(2752, 652);
			vi.advanceTimersByTime(HOVER_DELAY_MS * 3);
			expect(label(), 'still away on the same hour, a minute on').toBeNull();
			// Another hour: back.
			await point(1850, 380);
			vi.advanceTimersByTime(HOVER_DELAY_MS);
			expect(label()).toBe('UTC+1 · 15:03 (16:03 where summer time is on)');
			// A click (a press) puts it away too; leaving the map and coming back brings it back.
			await fireEvent.pointerDown(f, { clientX: 1850, clientY: 380 });
			expect(label()).toBeNull();
			await point(1851, 381);
			vi.advanceTimersByTime(HOVER_DELAY_MS * 3);
			expect(label()).toBeNull();
			await fireEvent.pointerLeave(f.closest('.pointing')!);
			await point(1851, 381);
			vi.advanceTimersByTime(HOVER_DELAY_MS);
			expect(label()).toBe('UTC+1 · 15:03 (16:03 where summer time is on)');
		});

		it('it moves on at the turn of the minute, by HOPS\'s clock', async () => {
			show('Africa/Lagos');
			const f = await frame();
			await fireEvent.pointerMove(f, { clientX: 2750, clientY: 650 });
			vi.advanceTimersByTime(HOVER_DELAY_MS);
			await tick();
			expect(label()).toBe('UTC+5:30 · 19:32');
			vi.advanceTimersByTime(60_000 - HOVER_DELAY_MS);
			await tick();
			expect(label()).toBe('UTC+5:30 · 19:33');
		});

		it("HOPS's clock unknown: the hour alone, never this browser's time", async () => {
			forgetServerClock();
			show('Africa/Lagos');
			const f = await frame();
			await fireEvent.pointerMove(f, { clientX: 2750, clientY: 650 });
			vi.advanceTimersByTime(HOVER_DELAY_MS);
			await tick();
			expect(label()).toBe('UTC+5:30');
		});

		it('the keyboard: the label\'s time words are given to the read-out (no hour, no dot) when the arrow keys choose an hour; a click gives none', async () => {
			const { onpick, onsay } = show('Europe/Paris');
			const f = await frame();
			await fireEvent.keyDown(f, { key: 'ArrowLeft' });
			expect(onpick).toHaveBeenLastCalledWith('Europe/London');
			expect(onsay).toHaveBeenLastCalledWith('15:02 there now (summer time is on)');
			onsay.mockClear();
			await fireEvent.click(f, { clientX: 1850, clientY: 850 });
			expect(onsay).not.toHaveBeenCalled();
		});

		it('no city or zone name in the label', async () => {
			show('Africa/Lagos');
			const f = await frame();
			for (const [x, y] of [[1850, 380], [1720, 270], [1060, 200], [2750, 650]]) {
				await fireEvent.pointerMove(f, { clientX: x, clientY: y });
				vi.advanceTimersByTime(HOVER_DELAY_MS);
				await tick();
				expect(label()).not.toMatch(/[A-Z][a-z]+\/[A-Z]|London|Paris|Lagos|Kolkata|New York/);
			}
		});
	});
});
