import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import ZoneMap from './ZoneMap.svelte';
import { formatDateIn, hopsNow } from '$lib/utils/dateTime';
import type { ZoneMapData } from '$lib/settings/zoneMap';

// Task 175: the world map under Settings › Global settings › Time zone. A click picks the NEAREST city's
// zone; the line under the map says what is marked or pointed at, with its time now; what is typed in
// the box marks its city; and every way it can fail is said.

const MAP: ZoneMapData = {
	width: 3600,
	height: 1640,
	land: 'M0 0l10 0 0 10z',
	cities: [
		{ zone: 'Europe/London', x: 1799, y: 325 },
		{ zone: 'Europe/Paris', x: 1823, y: 351 },
		{ zone: 'Asia/Tokyo', x: 3197, y: 483 },
		{ zone: 'America/New_York', x: 1060, y: 433 },
		// A zone this browser doesn't know (as on a very old browser, for a newer zone).
		{ zone: 'Mars/Olympus_Mons', x: 2000, y: 1500 }
	]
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
	const onclose = vi.fn();
	const r = render(ZoneMap, { props: { id: 'tz-map', value, zones: more.zones ?? ZONES, onpick, onclose, load: more.load ?? (async () => MAP) } });
	return { ...r, onpick, onclose };
}
const frame = () => screen.findByTestId('zone-map-frame');
const status = () => screen.getByTestId('zone-map-status').textContent;
const timeIn = (zone: string) => formatDateIn(hopsNow(), 'time', zone)!;

describe('the Time zone map', () => {
	it('a click picks the NEAREST city: near London is Europe/London', async () => {
		const { onpick } = show();
		await fireEvent.click(await frame(), { clientX: 1790, clientY: 330 });
		expect(onpick).toHaveBeenCalledWith('Europe/London');
		// Nearer Paris than London: Paris.
		await fireEvent.click(await frame(), { clientX: 1818, clientY: 346 });
		expect(onpick).toHaveBeenLastCalledWith('Europe/Paris');
	});

	it('pointing near a city rings it and says its zone and its time now; the chosen one is marked', async () => {
		const { rerender } = show();
		await fireEvent.pointerMove(await frame(), { clientX: 3190, clientY: 480 });
		expect(document.querySelector('[data-near]')?.getAttribute('data-near')).toBe('Asia/Tokyo');
		expect(status()).toBe(`Asia/Tokyo, ${timeIn('Asia/Tokyo')} there now. Click to choose it.`);
		await fireEvent.pointerLeave(await frame());
		await rerender({ value: 'Asia/Tokyo' });
		expect(document.querySelector('[data-marked]')?.getAttribute('data-marked')).toBe('Asia/Tokyo');
		expect(status()).toBe(`Marked: Asia/Tokyo, ${timeIn('Asia/Tokyo')} there now.`);
	});

	it('typing in the box moves the mark: a whole zone, or a place name (which still needs choosing)', async () => {
		const { rerender } = show('Europe/London');
		await frame();
		expect(document.querySelector('[data-marked]')?.getAttribute('data-marked')).toBe('Europe/London');
		await rerender({ value: 'Tokyo' });
		expect(document.querySelector('[data-marked]')?.getAttribute('data-marked')).toBe('Asia/Tokyo');
		expect(status()).toBe(`Marked: Asia/Tokyo, ${timeIn('Asia/Tokyo')} there now. Click its dot, or choose it from the list in the box, to use it.`);
		await rerender({ value: 'Europe/Amsterdam' });
		expect(document.querySelector('[data-marked]')).toBeNull();
		expect(status()).toBe('"Europe/Amsterdam" has no city of its own on the map, so none is marked.');
		await rerender({ value: '' });
		expect(status()).toBe("Click the city nearest you, or type a place's name in the box.");
	});

	it('a click on open sea, far from any city, picks nothing and says to click nearer a city', async () => {
		const { onpick } = show('Europe/London');
		await fireEvent.click(await frame(), { clientX: 2600, clientY: 1200 });
		expect(onpick).not.toHaveBeenCalled();
		expect(status()).toBe("No city near there, so nothing was chosen. Click nearer a city's dot.");
		// Pointing near a city again: the hint goes.
		await fireEvent.pointerMove(await frame(), { clientX: 1799, clientY: 325 });
		expect(status()).not.toContain('No city near there');
	});

	it("a city whose zone this browser doesn't know can't be picked, and says so", async () => {
		const { onpick } = show();
		await fireEvent.click(await frame(), { clientX: 2000, clientY: 1500 });
		expect(onpick).not.toHaveBeenCalled();
		expect(screen.getByTestId('zone-map-problem').textContent).toBe(
			`Couldn't choose "Mars/Olympus_Mons": this browser can't show times there. Choose a city nearby, or type your time zone in the box.`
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
			`Couldn't choose "Asia/Tokyo": this HOPS doesn't know that time zone. Choose a city nearby, or type your time zone in the box.`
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

	it("the map's data can't load: said with Retry, and the box still works", async () => {
		const load = vi.fn().mockRejectedValueOnce(new Error('HOPS stopped answering')).mockResolvedValueOnce(MAP);
		show('', { load });
		const alert = await screen.findByRole('alert');
		expect(alert.textContent).toContain("Couldn't load the map: HOPS stopped answering. Type your time zone in the box instead.");
		expect(screen.queryByTestId('zone-map-frame')).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		await waitFor(() => expect(screen.getByTestId('zone-map-frame')).toBeTruthy());
		expect(load).toHaveBeenCalledTimes(2);
	});

	it('its × closes it', async () => {
		const { onclose } = show();
		await frame();
		await fireEvent.click(screen.getByRole('button', { name: 'Close the map' }));
		expect(onclose).toHaveBeenCalled();
	});
});
