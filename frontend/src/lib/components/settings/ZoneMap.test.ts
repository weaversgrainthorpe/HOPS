import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import ZoneMap from './ZoneMap.svelte';
import { formatDateIn, hopsNow } from '$lib/utils/dateTime';
import { loadZoneMap, readPath, readZoneMap, type ZoneMapData } from '$lib/settings/zoneMap';

// Tasks 175, 176 and 182: the world map under Settings › Global settings › Time zone, the row's one way in. A
// click inside a zone's area picks that zone; off every area, the nearest city's dot within reach; else it is
// open sea, and said. The line under the map says what a click would pick, with its time now; the row's zone
// is marked; and every way it can fail is said.

/** Europe/London's made-up area: a box round Great Britain, from 1700 to 1810 across and 250 to 340 down. */
const LONDON_AREA = 'M1700 250l110 0 0 90-110 0z';
/** America/New_York's: a box round New York, 1000–1100 across, 400–480 down. */
const NEW_YORK_AREA = 'M1000 400l100 0 0 80-100 0z';
const ICE = 'M2400 1500l100 0 0 100-100 0z';
const MAP: ZoneMapData = {
	width: 3600,
	height: 1640,
	// Land no time zone covers: a box far from every dot, 2400–2500 across, 1500–1600 down.
	unzoned: { d: ICE, ...readPath(ICE) },
	// Paris, Tokyo and Mars have a dot only here (as a small island has).
	shapes: [
		{ zone: 'Europe/London', d: LONDON_AREA, ...readPath(LONDON_AREA) },
		{ zone: 'America/New_York', d: NEW_YORK_AREA, ...readPath(NEW_YORK_AREA) }
	],
	cities: [
		{ zone: 'Europe/London', x: 1799, y: 325 },
		{ zone: 'Europe/Paris', x: 1823, y: 351 },
		{ zone: 'Asia/Tokyo', x: 3197, y: 483 },
		{ zone: 'America/New_York', x: 1060, y: 433 },
		// A zone this browser doesn't know (as on a very old browser, for a newer zone).
		{ zone: 'Mars/Olympus_Mons', x: 2000, y: 1500 }
	],
	// A zone drawn as part of another's area (tzdata links it there).
	links: { 'Europe/Jersey': 'Europe/London', Japan: 'Asia/Tokyo' }
};
const ZONES = ['Europe/London', 'Europe/Paris', 'Asia/Tokyo', 'America/New_York', 'Mars/Olympus_Mons'];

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
const timeIn = (zone: string) => formatDateIn(hopsNow(), 'time', zone)!;

describe('the Time zone map', () => {
	it("draws every zone's area, with the dots on top, and the borders' credit under it", async () => {
		show();
		await frame();
		const areas = [...document.querySelectorAll('path.zone[data-zone-area]')].map((p) => p.getAttribute('data-zone-area'));
		expect(areas).toEqual(['Europe/London', 'America/New_York']);
		expect(document.querySelectorAll('circle.dot')).toHaveLength(5);
		// The dots come after (on top of) the areas.
		const svg = document.querySelector('svg')!;
		const kids = [...svg.children];
		expect(kids.findIndex((k) => k.matches('circle.dot'))).toBeGreaterThan(kids.findIndex((k) => k.matches('path.zone')));
		expect(screen.getByTestId('zone-map-credit').textContent).toBe(
			'Time zone borders: © OpenStreetMap contributors, from timezone-boundary-builder (ODbL).'
		);
		// The credit is plain text: no link (HOPS never opens a new tab).
		expect(screen.getByTestId('zone-map-credit').querySelector('a')).toBeNull();
		// Task 182: nothing about a box; the line under the map says how to choose.
		expect(document.body.textContent).not.toMatch(/\bbox\b/);
		expect(status()).toBe("Click an area or a city's dot to choose that time zone.");
	});

	it("a click anywhere inside a zone's area picks that zone, however far from its city", async () => {
		const { onpick } = show();
		// The far corner of Great Britain's box, 90 px from London's dot (a dot alone needs 30 px).
		await fireEvent.click(await frame(), { clientX: 1710, clientY: 260 });
		expect(onpick).toHaveBeenCalledWith('Europe/London');
		// Inside New York's area.
		await fireEvent.click(await frame(), { clientX: 1090, clientY: 470 });
		expect(onpick).toHaveBeenLastCalledWith('America/New_York');
	});

	it('off every area (a small island, the sea near it), the nearest dot within reach picks: near Paris is Europe/Paris', async () => {
		const { onpick } = show();
		await fireEvent.click(await frame(), { clientX: 1818, clientY: 346 });
		expect(onpick).toHaveBeenCalledWith('Europe/Paris');
		// Inside London's area, though Paris's dot is as near: the area wins.
		await fireEvent.click(await frame(), { clientX: 1808, clientY: 338 });
		expect(onpick).toHaveBeenLastCalledWith('Europe/London');
	});

	it("a click on a dot picks that dot's zone, even when the dot sits in a neighbour's area (as Detroit's does)", async () => {
		// London's area here reaches over Paris's dot.
		const wide = 'M1700 250l150 0 0 150-150 0z';
		const { onpick } = show('', { load: async () => ({ ...MAP, shapes: [{ zone: 'Europe/London', d: wide, ...readPath(wide) }] }) });
		// 1 px off Paris's dot: Paris.
		await fireEvent.click(await frame(), { clientX: 1824, clientY: 352 });
		expect(onpick).toHaveBeenLastCalledWith('Europe/Paris');
		// 7 px off it, still in London's area: London.
		await fireEvent.click(await frame(), { clientX: 1823, clientY: 358 });
		expect(onpick).toHaveBeenLastCalledWith('Europe/London');
	});

	it("the chosen zone's dots are drawn again in the colour for things on the accent, and its marked dot edged in it", async () => {
		const { rerender } = show('Europe/London');
		await frame();
		const copy = screen.getByTestId('zone-map-chosen-dots');
		// Clipped to London's area, so only dots on its fill show in that colour.
		expect(copy.getAttribute('clip-path')).toBe('url(#tz-map-chosen-clip)');
		expect(document.querySelector('#tz-map-chosen-clip path')?.getAttribute('d')).toBe(LONDON_AREA);
		expect([...copy.querySelectorAll('circle.dot-on-accent')].map((c) => [c.getAttribute('cx'), c.getAttribute('cy')])).toEqual([['1799', '325']]);
		expect(document.querySelector('[data-marked]')?.classList.contains('on-fill')).toBe(true);
		// A zone with a dot only: no fill, no copy, the marked dot as before.
		await rerender({ value: 'Asia/Tokyo' });
		expect(screen.queryByTestId('zone-map-chosen-dots')).toBeNull();
		expect(document.querySelector('[data-marked]')?.classList.contains('on-fill')).toBe(false);
	});

	it('pointing inside an area lights it up (over its neighbours) and rings its city; the chosen zone is filled', async () => {
		const { rerender } = show();
		await fireEvent.pointerMove(await frame(), { clientX: 1720, clientY: 270 });
		expect(document.querySelector('[data-pointed-area]')?.getAttribute('data-pointed-area')).toBe('Europe/London');
		expect(document.querySelector('[data-near]')?.getAttribute('data-near')).toBe('Europe/London');
		expect(status()).toBe(`Europe/London, ${timeIn('Europe/London')} there now. Click to choose it.`);
		await fireEvent.pointerLeave(await frame());
		expect(document.querySelector('[data-pointed-area]')).toBeNull();
		await rerender({ value: 'Europe/London' });
		expect(document.querySelector('[data-chosen-area]')?.getAttribute('data-chosen-area')).toBe('Europe/London');
		// A zone with a dot only is marked by its dot, with no area to fill.
		await rerender({ value: 'Asia/Tokyo' });
		expect(document.querySelector('[data-chosen-area]')).toBeNull();
		expect(document.querySelector('[data-marked]')?.getAttribute('data-marked')).toBe('Asia/Tokyo');
	});

	it('pointing near a city rings it and says its zone and its time now; the chosen one is marked', async () => {
		const { rerender } = show();
		await fireEvent.pointerMove(await frame(), { clientX: 3190, clientY: 480 });
		expect(document.querySelector('[data-near]')?.getAttribute('data-near')).toBe('Asia/Tokyo');
		expect(status()).toBe(`Asia/Tokyo, ${timeIn('Asia/Tokyo')} there now. Click to choose it.`);
		await fireEvent.pointerLeave(await frame());
		await rerender({ value: 'Asia/Tokyo' });
		expect(document.querySelector('[data-marked]')?.getAttribute('data-marked')).toBe('Asia/Tokyo');
		// Not pointing: the row's label says what is chosen; the line under the map says how to choose.
		expect(status()).toBe("Click an area or a city's dot to choose that time zone.");
	});

	it('the pointer on the city already chosen: the line says it is the time zone chosen', async () => {
		show('Asia/Tokyo');
		await fireEvent.pointerMove(await frame(), { clientX: 3190, clientY: 480 });
		expect(document.querySelector('[data-near]')?.getAttribute('data-near')).toBe('Asia/Tokyo');
		expect(status()).toBe(`Asia/Tokyo, ${timeIn('Asia/Tokyo')} there now: the time zone chosen.`);
	});

	it('the keyboard on the city already chosen (where it starts): says so, and how to move on; after Enter too', async () => {
		show('Europe/London');
		const f = await frame();
		await fireEvent.focus(f);
		expect(document.querySelector('[data-near]')?.getAttribute('data-near')).toBe('Europe/London');
		expect(status()).toBe(`Europe/London, ${timeIn('Europe/London')} there now: the time zone chosen. Arrow keys move to another city.`);
		await fireEvent.keyDown(f, { key: 'Enter' });
		expect(status()).toBe(`Europe/London, ${timeIn('Europe/London')} there now: the time zone chosen. Arrow keys move to another city.`);
	});

	it("the row's zone is marked; a zone drawn in another's area marks that area; a zone that is no place is said", async () => {
		const { rerender } = show('Europe/London');
		await frame();
		expect(document.querySelector('[data-marked]')?.getAttribute('data-marked')).toBe('Europe/London');
		await rerender({ value: 'Asia/Tokyo' });
		expect(document.querySelector('[data-marked]')?.getAttribute('data-marked')).toBe('Asia/Tokyo');
		// A zone drawn as part of another's area: that area is marked, and the line says why.
		await rerender({ value: 'Europe/Jersey' });
		expect(document.querySelector('[data-marked]')?.getAttribute('data-marked')).toBe('Europe/London');
		expect(document.querySelector('[data-chosen-area]')?.getAttribute('data-chosen-area')).toBe('Europe/London');
		expect(status()).toBe("Europe/Jersey keeps the same time as Europe/London, so Europe/London's area is marked.");
		// Linked to a zone with a dot only: its dot.
		await rerender({ value: 'Japan' });
		expect(document.querySelector('[data-marked]')?.getAttribute('data-marked')).toBe('Asia/Tokyo');
		expect(document.querySelector('[data-chosen-area]')).toBeNull();
		expect(status()).toBe("Japan keeps the same time as Asia/Tokyo, so Asia/Tokyo's dot is marked.");
		// A zone that is no place (UTC): nothing marked, and said.
		await rerender({ value: 'UTC' });
		expect(document.querySelector('[data-marked]')).toBeNull();
		expect(document.querySelector('[data-chosen-area]')).toBeNull();
		expect(status()).toBe('"UTC" isn\'t a place on the map, so nothing is marked. Click an area or a city\'s dot to choose a time zone.');
		await rerender({ value: '' });
		expect(status()).toBe("Click an area or a city's dot to choose that time zone.");
	});

	it('a click on land no time zone covers (part of Antarctica) picks nothing and says so', async () => {
		const { onpick } = show('Europe/London');
		await frame();
		expect(document.querySelector('path[data-unzoned]')?.getAttribute('d')).toBe(ICE);
		await fireEvent.click(await frame(), { clientX: 2450, clientY: 1550 });
		expect(onpick).not.toHaveBeenCalled();
		expect(status()).toBe("No time zone covers that part of Antarctica, so nothing was chosen. Click on another area or a city's dot.");
		// The open sea is still said as sea.
		await fireEvent.click(await frame(), { clientX: 2600, clientY: 1200 });
		expect(status()).toBe("That's open sea, so nothing was chosen. Click on land or on a city's dot.");
	});

	it("pointing inside the chosen zone, the ring is drawn in the colour for things on the accent fill", async () => {
		show('Europe/London');
		await fireEvent.pointerMove(await frame(), { clientX: 1720, clientY: 270 });
		const ring = document.querySelector('[data-near]')!;
		expect(ring.getAttribute('data-near')).toBe('Europe/London');
		expect(ring.classList.contains('on-fill')).toBe(true);
		// Outside it (New York's area), the ring as before.
		await fireEvent.pointerMove(await frame(), { clientX: 1090, clientY: 470 });
		expect(document.querySelector('[data-near]')?.classList.contains('on-fill')).toBe(false);
	});

	it("the time there now moves on at each minute's turn, never showing a minute that has passed", async () => {
		vi.useFakeTimers({ toFake: ['setTimeout', 'setInterval', 'clearTimeout', 'clearInterval', 'Date'] });
		try {
			vi.setSystemTime(new Date('2026-11-26T12:00:50Z'));
			show('Europe/London');
			await vi.waitFor(() => expect(screen.getByTestId('zone-map-status')).toBeTruthy());
			await fireEvent.pointerMove(screen.getByTestId('zone-map-frame'), { clientX: 3190, clientY: 480 });
			expect(status()).toBe(`Asia/Tokyo, ${timeIn('Asia/Tokyo')} there now. Click to choose it.`);
			expect(status()).toContain('21:00');
			// 11 s on, the minute has turned: the line says 12:01 at once (not up to 15 s later).
			await vi.advanceTimersByTimeAsync(11_000);
			expect(status()).toContain('21:01');
		} finally {
			vi.useRealTimers();
		}
	});

	it('a click on open sea, off every area and far from any dot, picks nothing and says so', async () => {
		const { onpick } = show('Europe/London');
		await fireEvent.click(await frame(), { clientX: 2600, clientY: 1200 });
		expect(onpick).not.toHaveBeenCalled();
		expect(status()).toBe("That's open sea, so nothing was chosen. Click on land or on a city's dot.");
		// Just outside London's area, but more than 30 px from any dot: open sea too.
		await fireEvent.click(await frame(), { clientX: 1700, clientY: 380 });
		expect(onpick).not.toHaveBeenCalled();
		// Pointing at land again: the hint goes.
		await fireEvent.pointerMove(await frame(), { clientX: 1720, clientY: 270 });
		expect(status()).not.toContain('open sea');
	});

	it("a city whose zone this browser doesn't know can't be picked, and says so", async () => {
		const { onpick } = show();
		await fireEvent.click(await frame(), { clientX: 2000, clientY: 1500 });
		expect(onpick).not.toHaveBeenCalled();
		expect(screen.getByTestId('zone-map-problem').textContent).toBe(
			`Couldn't choose "Mars/Olympus_Mons": this browser can't show times there. Choose another area or city.`
		);
		// Pointing at it says no time rather than a wrong one.
		await fireEvent.pointerMove(await frame(), { clientX: 2000, clientY: 1500 });
		expect(status()).toBe('Mars/Olympus_Mons. Click to choose it.');
		// The next click that works clears it.
		await fireEvent.click(await frame(), { clientX: 1799, clientY: 325 });
		expect(screen.queryByTestId('zone-map-problem')).toBeNull();
	});

	it("a city whose zone this HOPS doesn't offer can't be picked, and says so", async () => {
		const { onpick } = show('', { zones: ['Europe/London'] });
		await fireEvent.click(await frame(), { clientX: 3197, clientY: 483 });
		expect(onpick).not.toHaveBeenCalled();
		expect(screen.getByTestId('zone-map-problem').textContent).toBe(
			`Couldn't choose "Asia/Tokyo": this HOPS doesn't know that time zone. Choose another area or city.`
		);
	});

	it('the keyboard: the map takes focus, arrows move from the marked city, Enter chooses', async () => {
		const { onpick } = show('Europe/London');
		const f = await frame();
		expect(f.getAttribute('tabindex')).toBe('0');
		expect(f.getAttribute('aria-label')).toBe('World map of time zones. Arrow keys move between cities; Enter chooses one.');
		await fireEvent.focus(f);
		await fireEvent.keyDown(f, { key: 'ArrowRight' });
		expect(document.querySelector('[data-near]')?.getAttribute('data-near')).toBe('Europe/Paris');
		expect(status()).toBe(`Europe/Paris, ${timeIn('Europe/Paris')} there now. Press Enter to choose it.`);
		await fireEvent.keyDown(f, { key: 'Enter' });
		expect(onpick).toHaveBeenCalledWith('Europe/Paris');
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

	it("the map's data reached but damaged, or far short: said as Couldn't load the map, with Retry", async () => {
		const cities = { width: 3600, height: 1640, cities: Array.from({ length: 300 }, (_, i) => [`Etc/Z${i}`, i, i]), links: Object.fromEntries(Array.from({ length: 200 }, (_, i) => [`Etc/Old${i}`, `Etc/Z${i}`])) };
		show('', { load: async () => readZoneMap({ width: 3600, height: 1640, zones: [['Etc/Z0', 'not a path']] }, cities) });
		expect((await screen.findByRole('alert')).textContent).toContain(
			"Couldn't load the map: the map's time zone shapes are damaged. Until it loads, the time zone stays as saved."
		);
		expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy();
		expect(screen.queryByTestId('zone-map-frame')).toBeNull();
	});

	it('is always shown: no × and no Hide', async () => {
		show();
		await frame();
		expect(screen.queryByRole('button', { name: 'Close the map' })).toBeNull();
		expect(screen.queryAllByRole('button')).toHaveLength(0);
	});
});
