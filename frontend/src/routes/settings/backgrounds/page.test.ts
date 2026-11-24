import { tick } from 'svelte';
import { PICTURE_RIGHTS_HINT } from '$lib/icons/iconManage';
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// /settings/backgrounds, laid out and working as Settings › Icons (Task 48): one toolbar (Search,
// Category, Sort by) filtering both sections; your uploaded backgrounds as groups like the Duplicates
// report (the heading: name, category · size · used by, Edit… and Delete; then every place that uses
// it, always listed, each with Locate and Edit… for its background); the built-in backgrounds
// (read-only, with the same places), paged by the shared pager; the bigger background.
const api = vi.hoisted(() => ({
	getBackgrounds: vi.fn(),
	getBackgroundUsage: vi.fn(),
	uploadBackground: vi.fn(),
	updateBackground: vi.fn(),
	deleteBackground: vi.fn(),
	createBackgroundCategory: vi.fn(),
	updateBackgroundCategory: vi.fn(),
	deleteBackgroundCategory: vi.fn(),
	saveDashboardV3: vi.fn(),
	previewBackgroundFromAddress: vi.fn(),
	addBackgroundFromAddress: vi.fn(),
	getBackgroundWebAddresses: vi.fn(),
	copyBackgroundsIntoHops: vi.fn()
}));
vi.mock('$lib/utils/api', async () => ({
	...(await vi.importActual<object>('$lib/utils/api')),
	...api
}));
const confirmMock = vi.hoisted(() => vi.fn());
vi.mock('$lib/stores/confirmModal', async () => ({
	...(await vi.importActual<object>('$lib/stores/confirmModal')),
	confirm: confirmMock
}));
vi.mock('$lib/utils/showIt', () => ({ showOnDashboard: vi.fn() }));
// A conflict reloads the dashboards (saveReportChanges): here, the doc "as it is now" is set instead.
const loadConfigMock = vi.hoisted(() => vi.fn());
vi.mock('$lib/stores/config', async () => ({
	...(await vi.importActual<object>('$lib/stores/config')),
	loadConfig: loadConfigMock
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: () => {}, afterNavigate: () => {} }));
import { page } from '$app/state';
// The page address (the stand-in $app/state; svelte-check types it as the real one's).
const setUrl = (u: string) => ((page as unknown as { url: URL }).url = new URL(u));

import Page from './+page.svelte';
import { config } from '$lib/stores/config';
import { LAYOUT_VERSION } from '$lib/layout/geometry';
import { showOnDashboard } from '$lib/utils/showIt';
import { BACKGROUND_PRESETS } from '$lib/constants/backgrounds';
import { ConflictError, EditLeaseError, CategoryNotEmptyError } from '$lib/utils/api';
import { get } from 'svelte/store';
import * as editSession from '$lib/stores/editSession';
import * as configStore from '$lib/stores/config';
import { goto } from '$app/navigation';

const A = '/backgrounds/aaaa.jpg';
const B = '/backgrounds/bbbb.png';
const GRID = '/presets/network-grid.jpg';
const list = {
	categories: [
		{ id: 'network', name: 'Network', icon: 'mdi:network' },
		{ id: 'servers', name: 'Servers', icon: 'mdi:server' },
		{ id: 'uploaded', name: 'Uploads', icon: 'mdi:folder-image' }
	],
	images: [
		{ id: 'aaaa', name: 'Rack room', url: A, category: 'servers', source: 'uploaded' },
		{ id: 'bbbb', name: '0123456789abcdef0123456789abcdef', url: B, category: 'uploaded', source: 'uploaded' }
	]
};
const base = { dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home' };
const usage = {
	fetchedAt: 'now',
	uses: {
		[A]: [
			{ kind: 'dashboard', id: 'd1', name: 'Home', ...base },
			{ kind: 'tab', id: 't1', name: 'Media', tabId: 't1', tab: 'Media', slideshow: true, ...base },
			{ kind: 'folder', id: 'f1', name: 'Services', tabId: 't1', tab: 'Media', folderIds: ['f1'], folders: ['Services'], ...base }
		],
		[GRID]: [{ kind: 'tab', id: 't2', name: 'Lab', tabId: 't2', tab: 'Lab', ...base }]
	},
	files: { [A]: { bytes: 2_097_152, width: 1920, height: 1080 }, [B]: { bytes: 0, missing: true } }
};

// The page's own list (a place's Edit… opens the picker, which draws the same list in choose mode).
const pageList = () => document.querySelector('[data-bg-list="manage"]') as HTMLElement;
const yours = () => within(pageList()).getByRole('list', { name: 'Your backgrounds' });
const builtIn = () => within(pageList()).getByRole('list', { name: 'Built-in backgrounds' });
const rowOf = (list: HTMLElement, url: string) => list.querySelector(`:scope > li[data-bg-url="${url}"]`) as HTMLElement;
const usedOf = (row: HTMLElement) => row.querySelector('[data-used]')!.textContent;
const placesOf = (row: HTMLElement) => row.querySelector('.places') as HTMLElement | null;
const placeRows = (row: HTMLElement) => [...(placesOf(row)?.querySelectorAll<HTMLElement>(':scope > li') ?? [])];
const placeText = (li: HTMLElement) => [li.querySelector('.row-name')?.textContent, li.querySelector('.path')?.textContent];

beforeEach(() => {
	setUrl('http://localhost/settings/backgrounds');
	for (const f of Object.values(api)) f.mockReset();
	confirmMock.mockReset();
	loadConfigMock.mockReset();
	vi.mocked(showOnDashboard).mockReset();
	vi.mocked(goto).mockClear();
	api.getBackgrounds.mockResolvedValue(structuredClone(list));
	api.getBackgroundUsage.mockResolvedValue(structuredClone(usage));
	api.getBackgroundWebAddresses.mockResolvedValue({ addresses: [], running: false, fetchedAt: 'now' });
});

// Task 155: backgrounds HOPS couldn't copy into HOPS are listed (the notice after an update links
// here), each with why and where it is used; Retry copies it and reads the lists again.
describe('Settings › Backgrounds: not copied into HOPS yet', () => {
	const GONE = 'https://img.example.invalid/gone.jpg';
	const row = { url: GONE, reason: 'no answer within 5 seconds', uses: [{ ...base, kind: 'dashboard', id: 'd1', name: 'Home' }] };

	it('nothing is shown when every background is in HOPS (the list loaded, the page drawn)', async () => {
		await shown();
		await waitFor(() => expect(api.getBackgroundWebAddresses).toHaveBeenCalledTimes(1));
		await tick();
		expect(screen.getByRole('heading', { name: 'Backgrounds' })).toBeTruthy();
		expect(document.querySelector('[data-not-copied-list]')).toBeNull();
		expect(document.querySelector('[data-web-problem]')).toBeNull();
		expect(document.body.textContent).not.toContain('Not copied into HOPS yet');
	});

	it("says why the last pass couldn't run, and that a copy is running", async () => {
		api.getBackgroundWebAddresses.mockResolvedValueOnce({
			addresses: [{ url: 'https://img.example.invalid/x.jpg', uses: [] }],
			running: true,
			problem: "When HOPS was updated it couldn't copy backgrounds from other sites into HOPS: the dashboards couldn't be read",
			fetchedAt: 'now'
		});
		render(Page);
		await waitFor(() => expect(document.querySelector('[data-web-problem]')?.textContent).toContain("couldn't copy backgrounds from other sites"));
		expect(document.querySelector('[data-web-running]')?.textContent).toBe('HOPS is copying backgrounds into HOPS now. Retry when it has finished.');
		// Never tried: said plainly, never "it couldn't copy".
		expect(document.querySelector('[data-not-copied-row]')?.textContent).toContain("Not copied into HOPS yet: HOPS hasn't tried to copy it yet.");
	});

	it('lists each with why and where, and Retry copies it then reads the lists again', async () => {
		api.getBackgroundWebAddresses.mockResolvedValueOnce({ addresses: [row], running: false, fetchedAt: 'now' });
		api.copyBackgroundsIntoHops.mockResolvedValue({ copied: { [GONE]: '/backgrounds/addr-1.jpg' }, failed: {}, notTried: [], limitWords: '' });
		render(Page);
		const listEl = await waitFor(() => {
			const el = document.querySelector('[data-not-copied-list]');
			expect(el).not.toBeNull();
			return el as HTMLElement;
		});
		const r = listEl.querySelector('[data-not-copied-row]')!;
		expect(r.textContent).toContain(GONE);
		expect(r.textContent).toContain('Not copied into HOPS yet: no answer within 5 seconds.');
		expect(r.querySelector('[data-not-copied-used]')?.textContent).toBe('Used by 1 dashboard:');
		expect(placeRows(r as HTMLElement).map(placeText)).toEqual([['Home', 'Dashboard']]);
		await fireEvent.click(within(listEl).getByRole('button', { name: 'Retry' }));
		await waitFor(() => expect(api.copyBackgroundsIntoHops).toHaveBeenCalledWith([GONE]));
		await waitFor(() => expect(document.querySelector('[data-not-copied-list]')).toBeNull());
		expect(api.getBackgrounds.mock.calls.length).toBeGreaterThan(1);
	});

	it('a Retry that fails is said on the page', async () => {
		api.getBackgroundWebAddresses.mockResolvedValue({ addresses: [row], running: false, fetchedAt: 'now' });
		api.copyBackgroundsIntoHops.mockResolvedValue({ copied: {}, failed: { [GONE]: 'no answer within 5 seconds' }, notTried: [], limitWords: '' });
		render(Page);
		const btn = await screen.findByRole('button', { name: 'Retry' });
		await fireEvent.click(btn);
		await waitFor(() =>
			expect(document.querySelector('[data-page-notice]')?.textContent).toContain(
				`Couldn't copy "${GONE}" into HOPS: no answer within 5 seconds. Check that the address opens in your browser, then click Retry.`
			)
		);
	});
});

async function shown() {
	render(Page);
	await waitFor(() => expect(yours()).toBeTruthy());
	await waitFor(() => expect(usedOf(rowOf(yours(), A))).toContain('used by'));
}

describe('Settings › Backgrounds', () => {
	it('the largest-upload line links to Global settings in the same tab: no edit is open on this page (Task 123)', async () => {
		await shown();
		const a = screen.getByTestId('upload-limit').querySelector('a')!;
		expect(a.getAttribute('href')).toBe('/settings/global#uploads');
		expect(a.hasAttribute('target')).toBe(false);
	});

	it('lists your backgrounds as groups: thumbnail, name, category · size · used by, Edit… and Delete, then the places', async () => {
		await shown();
		expect(yours().querySelectorAll(':scope > li')).toHaveLength(2);
		// The shared upload button (the same as Settings › Icons').
		expect(screen.getByRole('button', { name: 'Upload backgrounds' }).className).toContain('upload-button');
		const a = rowOf(yours(), A);
		expect(a.querySelector('img')?.getAttribute('src')).toBe(A);
		expect(within(a).getByRole('button', { name: 'Rack room' }).getAttribute('title')).toBe('Rack room');
		const details = a.querySelector('.details')!.textContent!.replace(/\s+/g, ' ');
		expect(details).toContain('Servers');
		expect(details).toContain('2.0 MB, 1920×1080');
		expect(details).toContain('used by 1 dashboard, 1 tab and 1 folder');
		for (const name of ['Edit Rack room', 'Delete Rack room']) expect(within(a).getByRole('button', { name })).toBeTruthy();
		// The places are always listed under the heading: no disclosure to open.
		expect(a.querySelector('details')).toBeNull();
		expect(placeRows(a)).toHaveLength(3);
		// A hash name is cut; a missing file says so; not used: no list at all.
		const b = rowOf(yours(), B);
		expect(within(b).getByRole('button', { name: list.images[1].name }).textContent).toBe('01234567…');
		expect(b.textContent).toContain('File missing');
		expect(usedOf(b)).toBe('not used');
		expect(placesOf(b)).toBeNull();
		expect(within(b).queryByRole('button', { name: /^Locate/ })).toBeNull();
	});

	it('the built-in backgrounds are read-only rows with ?v= backgrounds, where used and Locate', async () => {
		await shown();
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'dark server racks' } });
		const grid = rowOf(builtIn(), GRID);
		expect(grid.querySelector('img')?.getAttribute('src')).toBe(`${GRID}?v=testpresets`);
		expect(usedOf(grid)).toBe('used by 1 tab');
		// No Edit… or Delete of the background itself (its places have their own Locate and Edit…).
		const head = grid.querySelector('.head') as HTMLElement;
		expect(within(head).queryByRole('button', { name: /^Edit/ })).toBeNull();
		expect(within(head).queryByRole('button', { name: /^Delete/ })).toBeNull();
		const [lab] = placeRows(grid);
		expect(placeText(lab)).toEqual(['Home › Lab', 'Tab']);
		await fireEvent.click(within(lab).getByRole('button', { name: 'Locate Home › Lab' }));
		expect(showOnDashboard).toHaveBeenCalledWith({
			kind: 'tab', id: 't2', tabId: 't2', folderIds: [], dashboardId: 'd1', dashboardPath: '/home', dashboardName: 'Home'
		});
	});

	it('no chips: one toolbar (Search, Category, Sort by) filters both sections; the heading keeps the total, the pager place the shown count', async () => {
		await shown();
		expect(screen.queryByRole('group', { name: 'Show backgrounds by category' })).toBeNull();
		expect(document.querySelector('.chip, .chips')).toBeNull();
		const bar = screen.getByRole('group', { name: 'Find backgrounds' });
		expect(within(bar).getByRole('searchbox', { name: 'Search' })).toBeTruthy();
		expect(within(bar).getByRole('combobox', { name: 'Category' })).toBeTruthy();
		expect(within(bar).getByRole('combobox', { name: 'Sort by' })).toBeTruthy();
		// One search box on the page.
		expect(screen.getAllByRole('searchbox')).toHaveLength(1);
		const heading = (id: string) => document.getElementById(id)!.textContent!.replace(/\s+/g, ' ').trim();
		const presetsN = builtIn().parentElement!.querySelector('[data-showing]')!.textContent!;
		expect(heading('mine-heading')).toBe('Your backgrounds (2)');
		expect(presetsN).toMatch(/^Showing 1–50 of \d+$/);
		// Category: both sections narrow.
		await fireEvent.change(within(bar).getByRole('combobox', { name: 'Category' }), { target: { value: 'servers' } });
		expect(yours().querySelectorAll(':scope > li')).toHaveLength(1);
		expect(heading('mine-heading')).toBe('Your backgrounds (2)');
		// A short list has no count line under it (rulebook 47 as amended): "Found n of m" beside the search says it.
		expect(yours().closest('section')!.querySelector('[data-showing]')).toBeNull();
		const serversPresets = builtIn().querySelectorAll(':scope > li').length;
		expect(serversPresets).toBeGreaterThan(0);
		expect(builtIn().querySelectorAll(':scope > li').length).toBe(Math.min(50, serversPresets));
		// Search: both sections narrow too; a section with no match says so plainly.
		await fireEvent.change(within(bar).getByRole('combobox', { name: 'Category' }), { target: { value: '' } });
		const search = within(bar).getByRole('searchbox', { name: 'Search' });
		await fireEvent.input(search, { target: { value: 'rack room' } });
		expect(yours().querySelectorAll(':scope > li')).toHaveLength(1);
		expect(heading('builtin-heading')).toMatch(/^Built-in backgrounds \(\d+\)$/);
		expect(screen.getByText('Nothing matches "rack room".')).toBeTruthy();
		// "Services" is no background's name or category: it is the folder that uses Rack room.
		await fireEvent.input(search, { target: { value: 'services' } });
		expect([...yours().querySelectorAll(':scope > li')].map((li) => li.getAttribute('data-bg-url'))).toEqual([A]);
		await fireEvent.input(search, { target: { value: 'zz-nothing' } });
		expect(screen.getAllByText('Nothing matches "zz-nothing".')).toHaveLength(2);
		// Clear search empties the page's search: both lists come back.
		await fireEvent.click(screen.getAllByRole('button', { name: 'Clear search' })[0]);
		expect((search as HTMLInputElement).value).toBe('');
		expect(yours().querySelectorAll(':scope > li')).toHaveLength(2);
	});

	it('the Category list: Uploads first, a faint separator, then the rest A–Z ignoring case, with counts across both sections', async () => {
		const l = structuredClone(list);
		l.categories.push({ id: 'mine-1', name: 'aardvarks', icon: 'mdi:folder' });
		api.getBackgrounds.mockResolvedValue(l);
		await shown();
		const sel = screen.getByRole('combobox', { name: 'Category' }) as HTMLSelectElement;
		const opts = [...sel.options].map((o) => o.textContent!.replace(/ \(\d+\)$/, ''));
		expect(opts.slice(0, 3)).toEqual(['All categories', 'Uploads', 'aardvarks']);
		const rest = opts.slice(2);
		expect(rest).toEqual([...rest].sort((a, b) => a.localeCompare(b, undefined, { sensitivity: 'base' })));
		// The divider sits between Uploads and the rest; it is not an option.
		const group = sel.querySelector('optgroup[data-separator]') as HTMLOptGroupElement;
		expect(group.previousElementSibling?.textContent).toMatch(/^Uploads/);
		expect(group.label).toBe('Categories');
		expect((sel.querySelector('optgroup[data-head]') as HTMLOptGroupElement).label).toBe('Your backgrounds');
		// Every background has a category, so there is no "No category" option here (Task 148).
		expect([...sel.options].some((o) => /No category/.test(o.textContent!))).toBe(false);
		// Counts: yours plus the built-in ones in each category.
		const count = (id: string) => [...sel.options].find((o) => o.value === id)!.textContent!;
		expect(count('uploaded')).toBe('Uploads (1)');
		const builtInServers = BACKGROUND_PRESETS.filter((p) => p.category === 'servers').length;
		expect(builtInServers).toBeGreaterThan(0);
		expect(Number(count('servers').match(/\((\d+)\)/)![1])).toBeGreaterThanOrEqual(builtInServers);
	});

	it('the built-in list is paged by the shared pager (50, Rows per page remembered per list); Your backgrounds pages over 25', async () => {
		await shown();
		const region = builtIn().closest('section')!;
		expect(builtIn().querySelectorAll(':scope > li')).toHaveLength(50);
		const nav = within(region).getByRole('navigation', { name: 'Built-in backgrounds pages' });
		await fireEvent.click(within(nav).getByRole('button', { name: 'Next page' }));
		expect(region.querySelector('[data-showing]')!.textContent).toMatch(/^Showing 51–/);
		await fireEvent.change(within(region).getByRole('combobox', { name: 'Rows per page' }), { target: { value: '25' } });
		expect(localStorage.getItem('hops-rows-per-page:settings-backgrounds-builtin')).toBe('25');
		// Your backgrounds: only 2 and no filter on, so no pager and no count line (the heading's (2) is the count).
		const mineRegion = yours().closest('section')!;
		expect(mineRegion.querySelector('[data-pager]')).toBeNull();
		expect(mineRegion.querySelector('[data-showing]')).toBeNull();
		expect(document.getElementById('mine-heading')!.textContent).toContain('(2)');
		localStorage.removeItem('hops-rows-per-page:settings-backgrounds-builtin');
	});

	it('Your backgrounds gets the pager when it shows more than 25 (the one rule)', async () => {
		const l = structuredClone(list);
		l.images = Array.from({ length: 51 }, (_, i) => ({ id: `u${i}`, name: `Up ${String(i).padStart(2, '0')}`, url: `/backgrounds/u${i}.jpg`, category: 'uploaded', source: 'uploaded' }));
		api.getBackgrounds.mockResolvedValue(l);
		render(Page);
		await waitFor(() => expect(yours().querySelectorAll(':scope > li')).toHaveLength(50));
		const region = yours().closest('section')!;
		expect(within(region).getByRole('navigation', { name: 'Your backgrounds pages' })).toBeTruthy();
		expect(region.querySelectorAll('[data-showing]')).toHaveLength(1);
		expect(region.querySelector('.count')).toBeNull();
	});

	it('the bigger background: hover, focus or a tap shows it about 320 px wide at its own proportions, with name, pixel size and file size; Escape closes it', async () => {
		await shown();
		const a = rowOf(yours(), A);
		const btn = within(a).getByRole('button', { name: 'Preview Rack room' });
		await fireEvent.mouseEnter(btn);
		// The hover card's delay first (PreviewThumb is drawn and timed as the hover card).
		await waitFor(() => expect(document.querySelector('[data-preview-pop]')).toBeTruthy());
		const pop = document.querySelector('[data-preview-pop]') as HTMLElement;
		expect(pop).toBeTruthy();
		const large = pop.querySelector('.large') as HTMLElement;
		expect(large.style.width).toBe('320px');
		expect(large.style.aspectRatio).toMatch(/^1\.777/);
		expect(pop.textContent).toContain('Rack room');
		expect(pop.textContent).toContain('1920×1080 · 2.0 MB');
		await fireEvent.keyDown(document, { key: 'Escape' });
		expect(document.querySelector('[data-preview-pop]')).toBeNull();
		await fireEvent.mouseLeave(btn);
		// Focus opens it too; Escape on the button closes it.
		await fireEvent.focus(btn);
		expect(document.querySelector('[data-preview-pop]')).toBeTruthy();
		await fireEvent.keyDown(btn, { key: 'Escape' });
		expect(document.querySelector('[data-preview-pop]')).toBeNull();
	});

	it("a built-in background's preview asks the server for its file size once; no connection, an HTTP error and no size are each said", async () => {
		const fetchMock = vi.fn(async () => new Response(null, { status: 200, headers: { 'content-length': '1048576' } }));
		vi.stubGlobal('fetch', fetchMock);
		try {
			await shown();
			await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'dark server racks' } });
			const btn = within(rowOf(builtIn(), GRID)).getByRole('button', { name: 'Preview Dark server racks' });
			await fireEvent.mouseEnter(btn);
			await waitFor(() => expect(document.querySelector('[data-preview-pop]')!.textContent).toContain('1.0 MB'));
			expect(document.querySelector('[data-preview-pop]')!.textContent).toContain('background size unknown');
			expect(fetchMock).toHaveBeenCalledTimes(1);
			expect(fetchMock.mock.calls[0]).toEqual([`${GRID}?v=testpresets`, expect.objectContaining({ method: 'HEAD' })]);
			await fireEvent.mouseLeave(btn);
			await fireEvent.mouseEnter(btn);
			expect(fetchMock).toHaveBeenCalledTimes(1);
			await fireEvent.mouseLeave(btn);
			const openFirst = async (q: string) => {
				await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: q } });
				const t = builtIn().querySelector(':scope > li [data-preview-thumb]') as HTMLElement;
				await fireEvent.mouseEnter(t);
				return t;
			};
			const popText = () => document.querySelector('[data-preview-pop]')!.textContent;
			// No connection, the server's error, and an answer without a size: each said differently.
			fetchMock.mockRejectedValueOnce(new Error('offline'));
			let t = await openFirst('patch panel');
			await waitFor(() => expect(popText()).toContain("file size: couldn't check (no connection)"));
			await fireEvent.mouseLeave(t);
			fetchMock.mockResolvedValueOnce(new Response(null, { status: 404 }));
			t = await openFirst('aurora');
			await waitFor(() => expect(popText()).toContain("file size: couldn't check (HTTP 404)"));
			await fireEvent.mouseLeave(t);
			fetchMock.mockResolvedValueOnce(new Response(null, { status: 200 }));
			await openFirst('desk in the dark');
			await waitFor(() => expect(popText()).toContain('· file size unknown'));
		} finally {
			vi.unstubAllGlobals();
		}
	});

	it("Edit… shows the background large at the top, with its sizes", async () => {
		await shown();
		await fireEvent.click(within(rowOf(yours(), A)).getByRole('button', { name: 'Edit Rack room' }));
		const dlg = await screen.findByRole('dialog', { name: /^Edit background: / });
		const img = within(dlg).getByRole('img', { name: 'Preview of Rack room' });
		const box = img.parentElement as HTMLElement;
		expect(box.classList.contains('dialog-preview')).toBe(true);
		expect(box.style.aspectRatio.replace(/\s/g, '')).toBe('1920/1080');
		expect(dlg.textContent).toContain('1920×1080 · 2.0 MB');
		// The first thing in the dialog (the shared Edit background dialog's preview holds it).
		expect(dlg.querySelector('form')!.firstElementChild!.firstElementChild).toBe(box);
		expect(within(dlg).getByTestId('edit-facts').textContent).toBe('1920×1080 · 2.0 MB');
	});

	it('each place is listed by name with its own Locate (folder opens its chain, dashboard opens) and Edit…', async () => {
		await shown();
		const a = rowOf(yours(), A);
		const places = within(a).getByRole('list', { name: 'Where Rack room is used' });
		const items = [...places.querySelectorAll<HTMLElement>(':scope > li')];
		expect(items.map(placeText)).toEqual([
			['Home', 'Dashboard'],
			['Home › Media', 'Tab, one of its slideshow backgrounds'],
			['Home › Media › Services', 'Folder']
		]);
		await fireEvent.click(within(items[2]).getByRole('button', { name: 'Locate Home › Media › Services' }));
		expect(showOnDashboard).toHaveBeenLastCalledWith(expect.objectContaining({ kind: 'folder', id: 'f1', folderIds: ['f1'], tabId: 't1' }));
		await fireEvent.click(within(items[0]).getByRole('button', { name: 'Locate Home' }));
		expect(goto).toHaveBeenCalledWith('/home');
		// Edit… on every place (Task 48): dashboard, tab and folder alike.
		expect(items.map((li) => within(li).getAllByRole('button').map((b) => b.textContent?.trim()))).toEqual([
			['Locate', 'Edit…'], ['Locate', 'Edit…'], ['Locate', 'Edit…']
		]);
	});

	it('more than 5 places: the first 5, then "Show all n"; "Show fewer" folds back', async () => {
		const u = structuredClone(usage);
		u.uses[A] = Array.from({ length: 12 }, (_, i) => ({ kind: 'tab', id: `t${i}`, name: `Tab ${i}`, tabId: `t${i}`, tab: `Tab ${i}`, ...base }));
		api.getBackgroundUsage.mockResolvedValue(u);
		await shown();
		const a = rowOf(yours(), A);
		expect(placeRows(a)).toHaveLength(5);
		const more = within(a).getByRole('button', { name: 'Show all 12' });
		expect(more.getAttribute('aria-expanded')).toBe('false');
		await fireEvent.click(more);
		expect(placeRows(a)).toHaveLength(12);
		await fireEvent.click(within(a).getByRole('button', { name: 'Show fewer' }));
		expect(placeRows(a)).toHaveLength(5);
	});

	it('Delete of a background in use reads where it is used again, names every place and says what happens', async () => {
		await shown();
		api.deleteBackground.mockResolvedValue(undefined);
		await fireEvent.click(within(rowOf(yours(), A)).getByRole('button', { name: 'Delete Rack room' }));
		const dlg = await screen.findByRole('dialog', { name: 'Delete "Rack room"?' });
		expect(api.getBackgroundUsage).toHaveBeenCalledTimes(2);
		expect(dlg.textContent).toContain('It is used by these 3 places');
		const places = within(dlg).getByRole('list', { name: 'Where it is used' });
		expect(within(places).getAllByRole('listitem').map((li) => li.querySelector('.where')?.textContent)).toEqual([
			'Home', 'Home › Media', 'Home › Media › Services'
		]);
		expect(dlg.textContent).toContain('A dashboard shows a plain dark background instead.');
		expect(dlg.textContent).toContain('A folder shows what is behind it.');
		expect(dlg.textContent).toContain('A slideshow skips it');
		expect(dlg.textContent).toContain(`"Background image couldn't be loaded"`);
		expect(confirmMock).not.toHaveBeenCalled();
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Delete anyway' }));
		await waitFor(() => expect(api.deleteBackground).toHaveBeenCalledWith('aaaa', { force: true }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Delete "Rack room"?' })).toBeNull());
	});

	it('Delete of an unused background asks plainly; Keep (no) deletes nothing', async () => {
		await shown();
		confirmMock.mockResolvedValue(false);
		await fireEvent.click(within(rowOf(yours(), B)).getByRole('button', { name: /^Delete 0123/ }));
		await waitFor(() => expect(confirmMock).toHaveBeenCalled());
		expect(confirmMock.mock.calls[0][0].message).toContain('No dashboard, tab or folder uses it.');
		expect(api.deleteBackground).not.toHaveBeenCalled();
	});

	it('a failed usage read is shown, groups say "where used: unknown" (never "not used"), and Delete says it could not check', async () => {
		api.getBackgroundUsage.mockRejectedValue(new Error('Server error'));
		render(Page);
		await waitFor(() => expect(screen.getByRole('alert').textContent).toContain("Couldn't work out where the backgrounds are used: Server error"));
		await waitFor(() => expect(usedOf(rowOf(yours(), A))).toBe('where used: unknown'));
		expect(usedOf(rowOf(yours(), B))).toBe('where used: unknown');
		expect(yours().textContent).not.toContain('not used');
		expect(placesOf(rowOf(yours(), A))).toBeNull();
		confirmMock.mockResolvedValue(false);
		await fireEvent.click(within(rowOf(yours(), A)).getByRole('button', { name: 'Delete Rack room' }));
		await waitFor(() => expect(confirmMock).toHaveBeenCalled());
		expect(confirmMock.mock.calls[0][0].message).toContain("Where it is used couldn't be checked (Server error)");
	});

	it('Edit… saves the name and category, and a refusal is said in the dialog', async () => {
		await shown();
		api.updateBackground.mockRejectedValueOnce(new Error("That category doesn't exist."));
		await fireEvent.click(within(rowOf(yours(), A)).getByRole('button', { name: 'Edit Rack room' }));
		const dlg = await screen.findByRole('dialog', { name: /^Edit background: / });
		await fireEvent.input(within(dlg).getByRole('textbox', { name: 'Name' }), { target: { value: 'Racks' } });
		await fireEvent.change(within(dlg).getByRole('combobox', { name: 'Category' }), { target: { value: 'network' } });
		await fireEvent.click(within(dlg).getByRole('button', { name: /Save/ }));
		await waitFor(() => expect(within(dlg).getByRole('alert').textContent).toContain('Couldn\'t save "Rack room": That category doesn\'t exist.'));
		api.updateBackground.mockResolvedValueOnce(undefined);
		await fireEvent.click(within(dlg).getByRole('button', { name: /Save/ }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit background: / })).toBeNull());
		expect(api.updateBackground).toHaveBeenLastCalledWith('aaaa', { name: 'Racks', category: 'network' });
	});

	it('after a save the list is read again for the background saved: never "couldn\'t be read again" (owner NE9, 2026-11-24)', async () => {
		const { toast } = await import('$lib/stores/toast');
		const err = vi.spyOn(toast, 'error');
		await shown();
		const reads = api.getBackgrounds.mock.calls.length;
		await fireEvent.click(within(rowOf(yours(), A)).getByRole('button', { name: 'Edit Rack room' }));
		const dlg = await screen.findByRole('dialog', { name: /^Edit background: / });
		await fireEvent.input(within(dlg).getByRole('textbox', { name: 'Name' }), { target: { value: 'Racks' } });
		api.updateBackground.mockResolvedValueOnce(undefined);
		await fireEvent.click(within(dlg).getByRole('button', { name: /Save/ }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit background: / })).toBeNull());
		await waitFor(() => expect(api.getBackgrounds.mock.calls.length).toBeGreaterThan(reads));
		await tick();
		expect(err.mock.calls.map((c) => String(c[0])).filter((m) => m.includes("couldn't be read again"))).toEqual([]);
		err.mockRestore();
	});

	it('Edit… with nothing changed closes without saving (as Edit icon: one shared Edit background dialog)', async () => {
		await shown();
		api.updateBackground.mockClear();
		await fireEvent.click(within(rowOf(yours(), A)).getByRole('button', { name: 'Edit Rack room' }));
		const dlg = await screen.findByRole('dialog', { name: /^Edit background: / });
		await fireEvent.click(within(dlg).getByRole('button', { name: /Save/ }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit background: / })).toBeNull());
		expect(api.updateBackground).not.toHaveBeenCalled();
	});

	it('Edit…: an empty name is refused in the nameProblem words (generalised to "background")', async () => {
		await shown();
		await fireEvent.click(within(rowOf(yours(), A)).getByRole('button', { name: 'Edit Rack room' }));
		const dlg = await screen.findByRole('dialog', { name: /^Edit background: / });
		await fireEvent.input(within(dlg).getByRole('textbox', { name: 'Name' }), { target: { value: '  ' } });
		await fireEvent.click(within(dlg).getByRole('button', { name: /Save/ }));
		expect(within(dlg).getByRole('alert').textContent).toBe("The background name can't be empty.");
		// The buttons are in the Modal footer (M1), Save wired to the form.
		const save = within(dlg).getByRole('button', { name: /Save/ });
		expect(save.closest('.modal-footer')).toBeTruthy();
		expect(save.getAttribute('form')).toBe(dlg.querySelector('form')!.id);
	});

	it('upload: a wrong type is refused in words; a refusal from the server is shown per file', async () => {
		await shown();
		api.uploadBackground.mockRejectedValueOnce(new Error('This background is too large: the limit is 10 MB.'));
		const input = screen.getByLabelText('Choose backgrounds to upload') as HTMLInputElement;
		const files = [new File(['x'], 'a.svg', { type: 'image/svg+xml' }), new File(['x'], 'big.jpg', { type: 'image/jpeg' })];
		Object.defineProperty(input, 'files', { value: files, configurable: true });
		await fireEvent.change(input);
		const res = await screen.findByText('All 2 uploads failed.');
		const box = res.closest('[role="alert"]') as HTMLElement;
		expect(box.textContent).toContain("a.svg: not uploaded: That file isn't a picture HOPS can use");
		expect(box.textContent).toContain('big.jpg: not uploaded: This background is too large');
		expect(api.uploadBackground).toHaveBeenCalledWith(files[1], 'uploaded');
	});
});

describe('Settings › Backgrounds when your backgrounds could not be read', () => {
	it('shows the error, no empty state, and no count of 0 in the Category list', async () => {
		api.getBackgrounds.mockRejectedValue(new Error('Server error'));
		render(Page);
		await waitFor(() => expect(screen.getAllByRole('alert').map((a) => a.textContent).join(' ')).toContain("Couldn't load your backgrounds: Server error"));
		expect(screen.queryByText(/No backgrounds of your own yet/)).toBeNull();
		expect(screen.queryByRole('list', { name: 'Your backgrounds' })).toBeNull();
		// Until your backgrounds are read, the Category list shows no counts at all (never a 0).
		const sel = screen.getByRole('combobox', { name: 'Category' }) as HTMLSelectElement;
		for (const o of sel.options) expect(o.textContent).not.toMatch(/\(\d+\)/);
		expect(document.getElementById('mine-heading')!.textContent).toBe('Your backgrounds');
		// The built-in ones are still listed (they ship with the page).
		expect(screen.getByRole('list', { name: 'Built-in backgrounds' })).toBeTruthy();
	});

	it('a usage error that already ends a sentence gets no second full stop', async () => {
		api.getBackgroundUsage.mockRejectedValue(new Error("Couldn't read the dashboards: the stored settings are damaged. See Settings › Logs."));
		render(Page);
		const banner = await waitFor(() => {
			const a = screen.getAllByRole('alert').find((x) => x.textContent?.includes('where the backgrounds are used'));
			expect(a).toBeTruthy();
			return a!;
		});
		expect(banner.textContent).toContain('See Settings › Logs. Deleting still checks first.');
		expect(banner.textContent).not.toContain('..');
	});

	it('Edit… on a background whose category was deleted starts on Uploads and says so', async () => {
		const l = structuredClone(list);
		l.images[0].category = 'gone-category';
		api.getBackgrounds.mockResolvedValue(l);
		render(Page);
		await waitFor(() => expect(rowOf(yours(), A)).toBeTruthy());
		await fireEvent.click(within(rowOf(yours(), A)).getByRole('button', { name: 'Edit Rack room' }));
		const dlg = await screen.findByRole('dialog', { name: /^Edit background: / });
		expect((within(dlg).getByRole('combobox', { name: 'Category' }) as HTMLSelectElement).value).toBe('uploaded');
		expect(dlg.textContent).toContain('Its category no longer exists, so it is in Uploads.');
		api.updateBackground.mockResolvedValue(undefined);
		await fireEvent.click(within(dlg).getByRole('button', { name: /Save/ }));
		// Only what changed is sent: the name stayed, the category moved to Uploads.
		await waitFor(() => expect(api.updateBackground).toHaveBeenCalledWith('aaaa', { category: 'uploaded' }));
	});

	it('a long place name or path wraps; it never widens the group (Task 45 I1)', () => {
		// jsdom does no layout: the rules are read from the source; the e2e checks the real page.
		const src = readFileSync(resolve(process.cwd(), 'src/lib/components/shared/ReportRow.svelte'), 'utf8');
		expect(src).toMatch(/\.what \{[^}]*min-width: 0;/);
		expect(src).toMatch(/\.row-name \{[^}]*overflow-wrap: anywhere;/);
		expect(src).toMatch(/\.path \{[^}]*overflow-wrap: anywhere;/);
	});
});

// Task 48 addition: Edit… on every place (dashboard, tab and folder), saved straight to the dashboard
// through the reports' revision-checked save (saveReportChanges → saveDashboardV3 at the revision the
// dialog opened at), never through edit mode.
describe('Settings › Backgrounds: Edit… on a dashboard, tab or folder place', () => {
	const doc = (rev: number, over: { tabBg?: unknown; folderBg?: unknown; noFolder?: boolean; dashBg?: unknown } = {}) => ({
		schemaVersion: 3, layoutVersion: LAYOUT_VERSION,
		dashboards: [{
			id: 'd1', name: 'Home', path: '/home', revision: rev,
			...(over.dashBg ? { background: over.dashBg } : {}),
			tabs: [{
				id: 't1', name: 'Media', background: over.tabBg ?? { type: 'image', value: A },
				root: { columns: 24, children: over.noFolder ? [] : [{
					id: 'f1', kind: 'folder', name: 'Services', placement: { x: 0, y: 0, w: 8, h: 6 },
					background: over.folderBg ?? { type: 'image', value: A }, content: { children: [] }
				}] }
			}]
		}]
	});
	const savedOk = (rev: number) =>
		api.saveDashboardV3.mockImplementation(async (_id: string, d: unknown) => ({
			revision: rev, layout: { layoutVersion: LAYOUT_VERSION, dashboards: [{ ...(d as object), revision: rev }] }
		}));
	const placeRow = (name: string) =>
		placeRows(rowOf(yours(), A)).find((li) => li.querySelector('.row-name')?.textContent === name)!;
	const notices = () => [...document.querySelectorAll<HTMLElement>('[data-page-notice]')];
	async function openPicker(name: string, title: string) {
		await fireEvent.click(within(placeRow(name)).getByRole('button', { name: `Edit ${name}` }));
		const dlg = await screen.findByRole('dialog', { name: title });
		// The background list (Settings › Backgrounds' own, in choose mode): find Dark server racks.
		await fireEvent.input(await within(dlg).findByRole('searchbox', { name: 'Search' }), { target: { value: 'Dark server racks' } });
		await within(dlg).findByRole('button', { name: /^(Choose|Add|Remove) Dark server racks/ });
		return dlg;
	}
	const pick = (dlg: HTMLElement) => fireEvent.click(within(dlg).getByRole('button', { name: 'Choose Dark server racks' }));
	const saveBtn = (dlg: HTMLElement) => within(dlg).getByRole('button', { name: /^Save/ });
	const movedUsage = () => {
		const u = structuredClone(usage) as unknown as { uses: Record<string, Array<{ kind: string }>> };
		const folder = u.uses[A].find((x) => x.kind === 'folder')!;
		u.uses[A] = u.uses[A].filter((x) => x.kind !== 'folder');
		u.uses[GRID] = [...u.uses[GRID], folder];
		return u;
	};

	beforeEach(() => config.set(doc(4) as never));

	it('a tab place: Edit… opens the tab background picker (named), and Save goes to the server at the revision it opened at', async () => {
		await shown();
		savedOk(5);
		const dlg = await openPicker('Home › Media', 'Tab background');
		expect(dlg.querySelector('[data-place-name]')!.textContent).toBe('Home › Media');
		// No "Manage your backgrounds" link on the page that manages them.
		expect(within(dlg).queryByRole('link', { name: /Manage your backgrounds/ })).toBeNull();
		await pick(dlg);
		const reads = api.getBackgroundUsage.mock.calls.length;
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(api.saveDashboardV3).toHaveBeenCalledTimes(1));
		const [id, sent, rev] = api.saveDashboardV3.mock.calls[0];
		expect([id, rev]).toEqual(['d1', 4]);
		expect(sent.tabs[0].background).toEqual({ type: 'image', value: GRID });
		// Only the tab's background changed; the folder's is untouched.
		expect(sent.tabs[0].root.children[0].background).toEqual({ type: 'image', value: A });
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Tab background' })).toBeNull());
		// Where backgrounds are used is read again.
		await waitFor(() => expect(api.getBackgroundUsage.mock.calls.length).toBe(reads + 1));
	});

	it('a folder place: saved straight to the dashboard; the usage is read again and the folder moves to its new background', async () => {
		await shown();
		savedOk(5);
		const dlg = await openPicker('Home › Media › Services', 'Folder background');
		await pick(dlg);
		api.getBackgroundUsage.mockResolvedValue(movedUsage());
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(api.saveDashboardV3).toHaveBeenCalledTimes(1));
		const [, sent, rev] = api.saveDashboardV3.mock.calls[0];
		expect(rev).toBe(4);
		expect(sent.tabs[0].root.children[0].background).toMatchObject({ type: 'image', value: GRID });
		expect(sent.tabs[0].background).toEqual({ type: 'image', value: A });
		// The saved dashboard is what this page holds now (no edit session was opened).
		expect((get(config) as { dashboards: { revision: number }[] }).dashboards[0].revision).toBe(5);
		await waitFor(() => expect(placeRows(rowOf(yours(), A)).map((li) => li.getAttribute('data-place-kind'))).toEqual(['dashboard', 'tab']));
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'dark server racks' } });
		expect(placeRows(rowOf(builtIn(), GRID)).map((li) => li.getAttribute('data-place-kind'))).toEqual(['tab', 'folder']);
	});

	it('a dashboard place: the same picker and the same save (no edit mode, no other dialog)', async () => {
		config.set(doc(4, { dashBg: { type: 'image', value: A } }) as never);
		await shown();
		savedOk(5);
		const dlg = await openPicker('Home', 'Dashboard background');
		await pick(dlg);
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(api.saveDashboardV3).toHaveBeenCalledTimes(1));
		expect(api.saveDashboardV3.mock.calls[0][1].background).toMatchObject({ type: 'image', value: GRID });
		expect(api.saveDashboardV3.mock.calls[0][2]).toBe(4);
		expect(screen.queryByRole('dialog', { name: 'Edit dashboard: Home' })).toBeNull();
	});

	it('conflict: a page notice (kept until dismissed), the dashboards and usage reloaded, and the picker reopens with the choice kept at the new revision', async () => {
		await shown();
		api.saveDashboardV3.mockRejectedValueOnce(new ConflictError('d1', 6));
		loadConfigMock.mockImplementation(async () => config.set(doc(6) as never));
		const dlg = await openPicker('Home › Media', 'Tab background');
		await pick(dlg);
		const reads = api.getBackgroundUsage.mock.calls.length;
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(notices().map((n) => n.textContent).join(' ')).toContain('its dashboard was changed somewhere else meanwhile'));
		expect(notices()[0].getAttribute('role')).toBe('alert');
		expect(loadConfigMock).toHaveBeenCalled();
		// The page reads where backgrounds are used again (the reopened picker's own list reads it too).
		await waitFor(() => expect(api.getBackgroundUsage.mock.calls.length).toBeGreaterThanOrEqual(reads + 1));
		const again = await waitFor(() => {
			const d = screen.getByRole('dialog', { name: 'Tab background' });
			expect(within(d).getByRole('alert').textContent).toContain('Not saved: someone else changed this dashboard meanwhile (not this background)');
			return d;
		});
		// The choice is kept: Dark server racks is still the picked background.
		expect(again.querySelector('[data-chosen-picture] .chosen-name')?.textContent).toBe('Dark server racks');
		savedOk(7);
		await fireEvent.click(saveBtn(again));
		await waitFor(() => expect(api.saveDashboardV3).toHaveBeenCalledTimes(2));
		expect(api.saveDashboardV3.mock.calls[1][2]).toBe(6);
		expect(api.saveDashboardV3.mock.calls[1][1].tabs[0].background).toEqual({ type: 'image', value: GRID });
		// The notice stays until dismissed.
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Tab background' })).toBeNull());
		expect(notices()).toHaveLength(1);
		await fireEvent.click(within(notices()[0]).getByRole('button', { name: 'Dismiss' }));
		expect(notices()).toHaveLength(0);
	});

	it('conflict where the other change moved the place off this background: its row goes, but the picker stays open with the choice', async () => {
		await shown();
		api.saveDashboardV3.mockRejectedValueOnce(new ConflictError('d1', 6));
		loadConfigMock.mockImplementation(async () => config.set(doc(6, { folderBg: { type: 'image', value: B } }) as never));
		const dlg = await openPicker('Home › Media › Services', 'Folder background');
		await pick(dlg);
		const u = movedUsage();
		api.getBackgroundUsage.mockResolvedValue(u);
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(placeRows(rowOf(yours(), A)).map((li) => li.getAttribute('data-place-kind'))).toEqual(['dashboard', 'tab']));
		const again = await waitFor(() => {
			const d = screen.getByRole('dialog', { name: 'Folder background' });
			expect(within(d).getByRole('alert').textContent).toContain('someone else changed this background meanwhile');
			return d;
		});
		expect(again.querySelector('[data-chosen-picture] .chosen-name')?.textContent).toBe('Dark server racks');
	});

	it('conflict whose usage re-read fails: the picker still reopens with the choice, and both say the list is out of date', async () => {
		await shown();
		api.saveDashboardV3.mockRejectedValueOnce(new ConflictError('d1', 6));
		loadConfigMock.mockImplementation(async () => config.set(doc(6) as never));
		const dlg = await openPicker('Home › Media', 'Tab background');
		await pick(dlg);
		api.getBackgroundUsage.mockRejectedValue(new Error('timed out'));
		await fireEvent.click(saveBtn(dlg));
		const again = await waitFor(() => {
			const d = screen.getByRole('dialog', { name: 'Tab background' });
			expect(within(d).getAllByRole('alert').some((a) => (a.textContent ?? '').includes("The list couldn't be brought up to date: timed out"))).toBe(true);
			return d;
		});
		expect(again.querySelector('[data-chosen-picture] .chosen-name')?.textContent).toBe('Dark server racks');
		expect(notices().map((n) => n.textContent).join(' ')).toContain("The list couldn't be brought up to date: timed out");
	});

	it('conflict on the same background: says what it is now, and Save puts your choice in its place', async () => {
		await shown();
		api.saveDashboardV3.mockRejectedValueOnce(new ConflictError('d1', 6));
		loadConfigMock.mockImplementation(async () => config.set(doc(6, { tabBg: { type: 'color', value: '#112233' } }) as never));
		const dlg = await openPicker('Home › Media', 'Tab background');
		await pick(dlg);
		await fireEvent.click(saveBtn(dlg));
		const again = await waitFor(() => {
			const d = screen.getByRole('dialog', { name: 'Tab background' });
			expect(within(d).getByRole('alert').textContent).toContain('someone else changed this background meanwhile (it is now: Colour #112233');
			return d;
		});
		expect(again.querySelector('[data-chosen-picture] .chosen-name')?.textContent).toBe('Dark server racks');
	});

	const goneUsage = () => {
		const u = structuredClone(usage) as unknown as { uses: Record<string, Array<{ kind: string }>> };
		u.uses[A] = u.uses[A].filter((x) => x.kind !== 'folder');
		return u;
	};

	it('gone: a folder deleted since the list was made; its row leaves with the re-read, and a page notice says so until dismissed', async () => {
		await shown();
		config.set(doc(5, { noFolder: true }) as never);
		api.getBackgroundUsage.mockResolvedValue(goneUsage());
		const reads = api.getBackgroundUsage.mock.calls.length;
		await fireEvent.click(within(placeRow('Home › Media › Services')).getByRole('button', { name: 'Edit Home › Media › Services' }));
		await waitFor(() => expect(api.getBackgroundUsage.mock.calls.length).toBe(reads + 1));
		await waitFor(() => expect(placeRow('Home › Media › Services')).toBeUndefined());
		await waitFor(() =>
			expect(notices().map((n) => n.textContent!.replace(/\s*Dismiss\s*$/, '').trim())).toEqual([
				'The folder "Home › Media › Services" was deleted, or moved off "Home" since this list was made, so nothing was changed. The list below has been brought up to date.'
			])
		);
		expect(screen.queryByRole('dialog', { name: 'Folder background' })).toBeNull();
		expect(api.saveDashboardV3).not.toHaveBeenCalled();
	});

	it('gone at Save: the folder was deleted while the picker was open; nothing is saved, and the notice outlives the row', async () => {
		await shown();
		const dlg = await openPicker('Home › Media › Services', 'Folder background');
		await pick(dlg);
		config.set(doc(5, { noFolder: true }) as never);
		api.getBackgroundUsage.mockResolvedValue(goneUsage());
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Folder background' })).toBeNull());
		expect(api.saveDashboardV3).not.toHaveBeenCalled();
		await waitFor(() => expect(placeRow('Home › Media › Services')).toBeUndefined());
		// The notice follows once both lists are read again (where used, and not copied: Task 158).
		await waitFor(() => expect(notices().map((n) => n.textContent).join(' ')).toContain('was deleted'));
	});

	it("lease refusal: the server's words in the picker (fetchAPI adds Take over editing), nothing reloaded, the choice kept", async () => {
		await shown();
		api.saveDashboardV3.mockRejectedValueOnce(new EditLeaseError('"Home" is being edited in another browser (Laptop) since 10:02.', 'd1', 'Home'));
		const dlg = await openPicker('Home › Media', 'Tab background');
		await pick(dlg);
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(within(dlg).getByRole('alert').textContent).toBe('Not saved: "Home" is being edited in another browser (Laptop) since 10:02.'));
		expect(loadConfigMock).not.toHaveBeenCalled();
		expect(screen.getByRole('dialog', { name: 'Tab background' })).toBeTruthy();
		expect(dlg.querySelector('[data-chosen-picture] .chosen-name')?.textContent).toBe('Dark server racks');
	});

	it("the server's own refusal (not a conflict or lease): said in the picker, which stays open with the choice", async () => {
		await shown();
		api.saveDashboardV3.mockRejectedValueOnce(new Error('A slideshow can have at most 200 backgrounds.'));
		const dlg = await openPicker('Home › Media', 'Tab background');
		await pick(dlg);
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(within(dlg).getByRole('alert').textContent).toBe('Not saved: A slideshow can have at most 200 backgrounds.'));
		expect(screen.getByRole('dialog', { name: 'Tab background' })).toBeTruthy();
		expect(dlg.querySelector('[data-chosen-picture] .chosen-name')?.textContent).toBe('Dark server racks');
		expect(loadConfigMock).not.toHaveBeenCalled();
	});

	it('being edited in this browser: refused before anything is sent, said in the picker, the choice kept', async () => {
		await shown();
		const ed = vi.spyOn(editSession, 'dashboardsBeingEdited').mockReturnValue(new Set(['d1']));
		try {
			const dlg = await openPicker('Home › Media', 'Tab background');
			await pick(dlg);
			await fireEvent.click(saveBtn(dlg));
			await waitFor(() => expect(within(dlg).getByRole('alert').textContent).toContain('Not saved: "Home" has unsaved changes in this browser.'));
			expect(api.saveDashboardV3).not.toHaveBeenCalled();
			expect(dlg.querySelector('[data-chosen-picture] .chosen-name')?.textContent).toBe('Dark server racks');
		} finally {
			ed.mockRestore();
		}
	});

	it('a folder slideshow whose moving backgrounds are off: the note links to its dashboard settings, opened here above the picker', async () => {
		config.set(doc(4, { folderBg: { type: 'slideshow', images: [A, GRID] } }) as never);
		await shown();
		const dlg = await openPicker('Home › Media › Services', 'Folder background');
		await fireEvent.click(within(dlg).getByRole('button', { name: /Open dashboard settings/ }));
		const settings = await screen.findByRole('dialog', { name: 'Edit dashboard: Home' });
		expect(within(settings).getByRole('tab', { name: 'Settings' }).getAttribute('aria-selected')).toBe('true');
		// The picker is still there underneath.
		expect(screen.getByRole('dialog', { name: 'Folder background' })).toBeTruthy();
	});

	it("a replaced editor's late close never closes the newer picker (Edit… on A, then on B while A is still opening)", async () => {
		config.set({ ...(doc(4) as object), dashboards: (doc(4) as { dashboards: unknown[] }).dashboards.map((d) => ({ ...(d as object), partial: true })) } as never);
		await shown();
		// A's open waits for the full dashboards; B's finds them already there.
		let failA!: () => void;
		const ensure = vi.spyOn(configStore, 'ensureFullConfig').mockImplementationOnce(
			() => new Promise<void>((_res, rej) => { failA = () => rej(new Error('timed out')); })
		);
		try {
			await fireEvent.click(within(placeRow('Home › Media › Services')).getByRole('button', { name: 'Edit Home › Media › Services' }));
			await waitFor(() => expect(ensure).toHaveBeenCalledTimes(1));
			expect(screen.queryByRole('dialog', { name: 'Folder background' })).toBeNull();
			// B's open: the dashboards are full by the time it looks (set directly here).
			config.set(doc(4) as never);
			await fireEvent.click(within(placeRow('Home › Media')).getByRole('button', { name: 'Edit Home › Media' }));
			await screen.findByRole('dialog', { name: 'Tab background' });
			// A finishes late: its open fails, so it says so and closes itself.
			failA();
			await waitFor(() => expect(notices().map((n) => n.textContent).join(' ')).toContain('the dashboards couldn\'t be read (timed out)'));
			await new Promise((r) => setTimeout(r, 50));
			expect(screen.getByRole('dialog', { name: 'Tab background' })).toBeTruthy();
		} finally {
			ensure.mockRestore();
		}
	});

	it('a failed usage re-read after the save is a page notice, never claimed up to date', async () => {
		await shown();
		savedOk(5);
		const dlg = await openPicker('Home › Media', 'Tab background');
		await pick(dlg);
		api.getBackgroundUsage.mockRejectedValue(new Error('timed out'));
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(notices().map((n) => n.textContent).join(' ')).toContain("but the list couldn't be brought up to date: timed out"));
	});

	// Task 158: each place under a not-copied address has the buttons the places under each background
	// have (THE places list, UsagePlaces): Locate and Edit… (its background picker) for a dashboard, tab
	// and folder alike. After a save the list is read again: an address nothing uses goes.
	describe('not copied into HOPS yet: Locate and Edit… (Task 158)', () => {
		const GONE = 'https://img.example.invalid/gone.jpg';
		const uses = [
			{ kind: 'dashboard', id: 'd1', name: 'Home', ...base },
			{ kind: 'tab', id: 't1', name: 'Media', tabId: 't1', tab: 'Media', ...base },
			{ kind: 'folder', id: 'f1', name: 'Services', tabId: 't1', tab: 'Media', folderIds: ['f1'], folders: ['Services'], ...base }
		];
		const webRow = () => document.querySelector<HTMLElement>('[data-not-copied-row]')!;
		const webPlace = (name: string) => placeRows(webRow()).find((li) => li.querySelector('.row-name')?.textContent === name)!;
		async function shownWeb() {
			await shown();
			await waitFor(() => expect(webRow()).not.toBeNull());
		}
		/** Edit… on a place in the not-copied row: the picker, Dark server racks chosen, saved. */
		async function editWeb(name: string, title: string) {
			await fireEvent.click(within(webPlace(name)).getByRole('button', { name: `Edit ${name}` }));
			const dlg = await screen.findByRole('dialog', { name: title });
			await fireEvent.input(await within(dlg).findByRole('searchbox', { name: 'Search' }), { target: { value: 'Dark server racks' } });
			await within(dlg).findByRole('button', { name: /^Choose Dark server racks/ });
			await pick(dlg);
			await fireEvent.click(saveBtn(dlg));
		}

		it('the hint says what to do with an address that never copies', async () => {
			api.getBackgroundWebAddresses.mockResolvedValue({ addresses: [{ url: GONE, uses }], running: false, fetchedAt: 'now' });
			await shownWeb();
			expect(document.querySelector('[data-not-copied-hint]')?.textContent).toBe(
				'Retry if the site was only down for a while. If it will never work, use Edit… to pick another background; the address goes from this list once nothing uses it.'
			);
		});

		it('each dashboard, tab and folder has Locate then Edit…, as under each background; Locate goes where the list below goes', async () => {
			api.getBackgroundWebAddresses.mockResolvedValue({ addresses: [{ url: GONE, uses }], running: false, fetchedAt: 'now' });
			await shownWeb();
			expect(webRow().querySelector('[data-not-copied-used]')?.textContent).toBe('Used by 1 dashboard, 1 tab and 1 folder:');
			const rows = placeRows(webRow());
			expect(rows.map(placeText)).toEqual([['Home', 'Dashboard'], ['Home › Media', 'Tab'], ['Home › Media › Services', 'Folder']]);
			expect(rows.map((li) => within(li).getAllByRole('button').map((b) => b.textContent?.trim()))).toEqual([
				['Locate', 'Edit…'], ['Locate', 'Edit…'], ['Locate', 'Edit…']
			]);
			await fireEvent.click(within(webPlace('Home › Media')).getByRole('button', { name: 'Locate Home › Media' }));
			expect(showOnDashboard).toHaveBeenLastCalledWith(expect.objectContaining({ kind: 'tab', id: 't1', dashboardId: 'd1' }));
			await fireEvent.click(within(webPlace('Home')).getByRole('button', { name: 'Locate Home' }));
			expect(goto).toHaveBeenLastCalledWith('/home');
		});

		it('Edit… opens the same background picker; a save reads the list again and the address goes', async () => {
			api.getBackgroundWebAddresses
				.mockResolvedValueOnce({ addresses: [{ url: GONE, uses: [uses[1]] }], running: false, fetchedAt: 'now' })
				.mockResolvedValue({ addresses: [], running: false, fetchedAt: 'now' });
			config.set(doc(4, { tabBg: { type: 'image', value: GONE } }) as never);
			await shownWeb();
			savedOk(5);
			const reads = api.getBackgroundUsage.mock.calls.length;
			await editWeb('Home › Media', 'Tab background');
			await waitFor(() => expect(api.saveDashboardV3).toHaveBeenCalledTimes(1));
			expect(api.saveDashboardV3.mock.calls[0][1].tabs[0].background).toEqual({ type: 'image', value: GRID });
			await waitFor(() => expect(document.querySelector('[data-not-copied-list]')).toBeNull());
			// The "used by" lines below are read again with it.
			expect(api.getBackgroundUsage.mock.calls.length).toBeGreaterThan(reads);
		});

		it('a row still used elsewhere shows only the places left; a failed re-read is said on the page', async () => {
			// What the server says now (whoever reads it: the page, or a picker's own list).
			let now: unknown = { addresses: [{ url: GONE, uses: [uses[0], uses[1]] }], running: false, fetchedAt: 'now' };
			api.getBackgroundWebAddresses.mockImplementation(async () => {
				if (now instanceof Error) throw now;
				return structuredClone(now);
			});
			config.set(doc(4, { tabBg: { type: 'image', value: GONE }, dashBg: { type: 'image', value: GONE } }) as never);
			await shownWeb();
			savedOk(5);
			api.saveDashboardV3.mockImplementationOnce(async (_id: string, d: unknown) => {
				now = { addresses: [{ url: GONE, uses: [uses[0]] }], running: false, fetchedAt: 'now' };
				return { revision: 5, layout: { layoutVersion: LAYOUT_VERSION, dashboards: [{ ...(d as object), revision: 5 }] } };
			});
			await editWeb('Home › Media', 'Tab background');
			await waitFor(() => expect(placeRows(webRow()).map(placeText)).toEqual([['Home', 'Dashboard']]));
			now = new Error('timed out');
			expect(webRow().querySelector('[data-not-copied-used]')?.textContent).toBe('Used by 1 dashboard:');
			// The next read fails: said on the page, and the old list is not left standing.
			await editWeb('Home', 'Dashboard background');
			await waitFor(() =>
				expect(screen.getAllByRole('alert').map((a) => a.textContent).join(' ')).toContain("Couldn't read which backgrounds are not copied into HOPS yet: timed out.")
			);
			expect(document.querySelector('[data-not-copied-list]')).toBeNull();
		});
	});
});

// Task 60 and Task 96: Manage categories, the same dialog, Edit category dialog and delete flow as Settings › Icons.
describe('Settings › Backgrounds has no category choice for uploads: every upload goes into Uploads (Task 95)', () => {
	it('no category choice; the line says where uploads go and how to move one; an upload goes into "uploaded" whatever the Category filter shows', async () => {
		api.uploadBackground.mockResolvedValue({ id: 'n1', url: '/backgrounds/n1.png', name: 'one', category: 'uploaded' });
		await shown();
		// The Background actions row is Upload backgrounds, From address and Manage categories: no drop-down.
		expect(within(screen.getByRole('group', { name: 'Background actions' })).queryByRole('combobox')).toBeNull();
		expect(document.getElementById('backgrounds-upload-into')).toBeNull();
		expect(screen.getByTestId('upload-hint').textContent).toBe('Uploads go into Backgrounds › Uploads. To move one to another category, use its Edit…');
		expect(screen.getAllByText(PICTURE_RIGHTS_HINT)).toHaveLength(1);
		expect(screen.getByTestId('picture-rights-hint').textContent).toBe(PICTURE_RIGHTS_HINT);
		await fireEvent.change(screen.getByRole('combobox', { name: 'Category' }), { target: { value: 'servers' } });
		const input = screen.getByLabelText('Choose backgrounds to upload') as HTMLInputElement;
		const f = new File(['a'], 'one.png', { type: 'image/png' });
		Object.defineProperty(input, 'files', { value: [f], configurable: true });
		await fireEvent.change(input);
		await waitFor(() => expect(api.uploadBackground).toHaveBeenCalledWith(f, 'uploaded'));
	});

	it('From address adds into "uploaded" too', async () => {
		api.previewBackgroundFromAddress.mockResolvedValue({ dataUrl: 'data:image/png;base64,AAAA', contentType: 'image/png', bytes: 3 });
		api.addBackgroundFromAddress.mockResolvedValue({ id: 'addr-1', url: '/backgrounds/addr-1.png', name: 'sky', created: true });
		await shown();
		await fireEvent.click(screen.getByRole('button', { name: 'From address' }));
		await fireEvent.input(screen.getByLabelText("Background's web address"), { target: { value: 'https://example.invalid/sky.png' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Add' }));
		await waitFor(() => expect(api.addBackgroundFromAddress).toHaveBeenCalledWith('data:image/png;base64,AAAA', 'sky', 'uploaded'));
	});
});

describe('Settings › Backgrounds: Manage categories', () => {
	const withMine = () => {
		const l = structuredClone(list);
		l.categories.push({ id: 'c-rack', name: 'Rack photos', icon: 'mdi:folder-image' }, { id: 'c-spare', name: 'Spare', icon: 'mdi:folder-image' });
		l.images[0].category = 'c-rack';
		return l;
	};
	// THE Manage categories dialog (Task 96): opened by the button beside the upload buttons.
	const openManager = async () => {
		const btn = await within(await screen.findByRole('group', { name: 'Background actions' })).findByRole('button', { name: 'Manage categories' });
		if (!screen.queryByRole('dialog', { name: 'Background categories' })) await fireEvent.click(btn);
		return screen.findByRole('dialog', { name: 'Background categories' });
	};
	const cats = async () => within(await openManager()).findByRole('list', { name: 'Your categories' });

	it('lists only your own categories, each with how many backgrounds it holds, and the built-in sentence', async () => {
		api.getBackgrounds.mockResolvedValue(withMine());
		render(Page);
		const ul = await cats();
		const rows = [...ul.querySelectorAll(':scope > li')].map((li) => {
			const c = li.cloneNode(true) as Element;
			c.querySelectorAll('button').forEach((b) => b.remove());
			return c.textContent!.replace(/\s+/g, ' ').trim();
		});
		expect(rows).toEqual(['Rack photos 1 background', 'Spare 0 backgrounds']);
		expect(screen.getByText("Built-in categories can't be changed or deleted, but you can use them.")).toBeTruthy();
		expect(within(ul).queryByRole('button', { name: 'Delete category Uploads' })).toBeNull();
	});

	it('creates a category; it is in the Category lists straight away', async () => {
		render(Page);
		await openManager();
		await screen.findByText('No categories of your own yet. Add one below.');
		api.createBackgroundCategory.mockResolvedValue({ id: 'new1', name: 'Fresh', icon: '' });
		const after = structuredClone(list);
		after.categories.push({ id: 'new1', name: 'Fresh', icon: '' });
		api.getBackgrounds.mockResolvedValue(after);
		await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: '  Fresh ' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
		await waitFor(() => expect(api.createBackgroundCategory).toHaveBeenCalledWith({ name: 'Fresh', icon: '' }));
		const ul = await cats();
		expect(ul.textContent).toContain('Fresh');
		for (const id of ['backgrounds-category']) {
			const opts = [...(document.getElementById(id) as HTMLSelectElement).options].map((o) => o.value);
			expect(opts).toContain('new1');
		}
		// Then THE Edit category dialog opens on it, to choose an icon (Task 85); it has none yet, and
		// Cancel leaves it with none (Task 87).
		const dlg = await screen.findByRole('dialog', { name: /^Edit category: / });
		expect((within(dlg).getByLabelText('Name') as HTMLInputElement).value).toBe('Fresh');
		expect(within(dlg).getByTestId('icon-summary-text').textContent?.trim()).toBe('No icon');
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Cancel' }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit category: / })).toBeNull());
		expect(api.updateBackgroundCategory).not.toHaveBeenCalled();
	});

	it('a duplicate name (any case) or "Uploads" is refused with a plain sentence, before asking the server', async () => {
		api.getBackgrounds.mockResolvedValue(withMine());
		render(Page);
		await cats();
		await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: 'rack PHOTOS' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
		expect((await screen.findByText('There is already a category called "rack PHOTOS".')).getAttribute('role')).toBe('alert');
		await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: 'uploads' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
		await screen.findByText('There is already a category called "uploads".');
		expect(api.createBackgroundCategory).not.toHaveBeenCalled();
		// The server's refusal (e.g. a name taken since the list was read) is shown the same way.
		api.createBackgroundCategory.mockRejectedValue(new Error('There is already a category called "Racks".'));
		await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: 'Racks' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
		expect((await screen.findByText(/Couldn't add the category: There is already a category called "Racks"\./)).getAttribute('role')).toBe('alert');
	});

	it('Edit… renames one of your categories in the one Edit category dialog', async () => {
		api.getBackgrounds.mockResolvedValue(withMine());
		api.updateBackgroundCategory.mockResolvedValue(undefined);
		render(Page);
		await cats();
		// Edit… opens the one Edit category dialog: Name and Icon (every category has one, Task 82), Cancel and Save.
		await fireEvent.click(screen.getByRole('button', { name: 'Edit category Spare' }));
		const editDlg = await screen.findByRole('dialog', { name: /^Edit category: / });
		expect(within(editDlg).getByText('Icon')).toBeTruthy();
		await fireEvent.input(within(editDlg).getByLabelText('Name'), { target: { value: 'Extra' } });
		await fireEvent.click(within(editDlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.updateBackgroundCategory).toHaveBeenCalledWith('c-spare', { name: 'Extra' }));
		await waitFor(() => expect(api.getBackgrounds).toHaveBeenCalledTimes(2));
	});

	it('added, but the background list couldn’t be reloaded: said as such, never "Couldn’t add" (Task 85 fix round 1)', async () => {
		api.getBackgrounds.mockResolvedValue(withMine());
		api.createBackgroundCategory.mockResolvedValue({ id: 'new1', name: 'Trips', icon: '' });
		render(Page);
		await cats();
		api.getBackgrounds.mockRejectedValue(new Error('the server is busy'));
		const form = document.querySelector('[data-category-add-form]') as HTMLElement;
		await fireEvent.input(within(form).getByLabelText('New category name'), { target: { value: 'Trips' } });
		await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
		const err = await within(form).findByTestId('category-reload-error');
		expect(err.textContent).toBe(`Added "Trips", but the list couldn't be reloaded: the server is busy. Reload the page to see it.`);
		expect(form.textContent).not.toContain("Couldn't add");
		expect(screen.queryByRole('dialog', { name: /^Edit category: / })).toBeNull();
	});

	it('a changed icon is sent: Add a category (createBackgroundCategory, no icon) and Edit… (updateBackgroundCategory) (Task 82 fix round 1, Task 85)', async () => {
		api.getBackgrounds.mockResolvedValue(withMine());
		api.createBackgroundCategory.mockResolvedValue({ id: 'new1', name: 'Trips', icon: '' });
		api.updateBackgroundCategory.mockResolvedValue(undefined);
		render(Page);
		await cats();
		const form = document.querySelector('[data-category-add-form]') as HTMLElement;
		await fireEvent.input(within(form).getByLabelText('New category name'), { target: { value: 'Trips' } });
		await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
		await waitFor(() => expect(api.createBackgroundCategory).toHaveBeenCalledWith({ name: 'Trips', icon: '' }));
		// The added category isn't in this test's reloaded list: a visible error, never silence (Task 85).
		expect((await screen.findByTestId('category-added-missing')).textContent).toContain('"Trips" was added');

		await fireEvent.click(screen.getByRole('button', { name: 'Edit category Spare' }));
		const editDlg = await screen.findByRole('dialog', { name: /^Edit category: / });
		await fireEvent.click(within(editDlg).getByRole('button', { name: /Edit icon/ }));
		const editor = await screen.findByRole('dialog', { name: 'Icon for background category "Spare"' });
		await fireEvent.input(within(editor).getByRole('combobox'), { target: { value: 'mdi:server' } });
		await fireEvent.click(within(editor).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Icon for background category "Spare"' })).toBeNull());
		await fireEvent.click(within(editDlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.updateBackgroundCategory).toHaveBeenCalledWith('c-spare', { icon: 'mdi:server' }));
	});

	it('an empty category is deleted after the shared delete question', async () => {
		api.getBackgrounds.mockResolvedValue(withMine());
		api.deleteBackgroundCategory.mockResolvedValue(undefined);
		confirmMock.mockResolvedValue(true);
		render(Page);
		await cats();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete category Spare' }));
		await waitFor(() => expect(confirmMock).toHaveBeenCalledWith(expect.objectContaining({
			title: 'Delete "Spare"?',
			message: "This background category has no backgrounds. This can't be undone.",
			confirmText: 'Delete',
			confirmStyle: 'danger'
		})));
		await waitFor(() => expect(api.deleteBackgroundCategory).toHaveBeenCalledWith('c-spare', {}));
	});

	it('a category with backgrounds asks where they go (Uploads first), never silently', async () => {
		api.getBackgrounds.mockResolvedValue(withMine());
		api.deleteBackgroundCategory.mockResolvedValue(undefined);
		render(Page);
		await cats();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete category Rack photos' }));
		const dlg = await screen.findByRole('dialog', { name: 'Delete "Rack photos"?' });
		expect(dlg.textContent).toContain('"Rack photos" has 1 background. Backgrounds are never deleted with their category: choose where they go.');
		expect((within(dlg).getByLabelText('Move its backgrounds to') as HTMLSelectElement).value).toBe('uploaded');
		expect(confirmMock).not.toHaveBeenCalled();
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Move backgrounds and delete' }));
		await waitFor(() => expect(api.deleteBackgroundCategory).toHaveBeenCalledWith('c-rack', { moveTo: 'uploaded' }));
	});

	it('a category that gained backgrounds since the list was read: the server refuses and the dialog asks', async () => {
		api.getBackgrounds.mockResolvedValue(withMine());
		api.deleteBackgroundCategory.mockRejectedValueOnce(new CategoryNotEmptyError('This category has 2 backgrounds; choose where they go before deleting it.', 2));
		confirmMock.mockResolvedValue(true);
		render(Page);
		await cats();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete category Spare' }));
		const dlg = await screen.findByRole('dialog', { name: 'Delete "Spare"?' });
		expect(dlg.textContent).toContain('"Spare" has 2 backgrounds.');
	});

	it('the button sits after Upload and From address; there is no categories section on the page; built-ins are read-only in the dialog', async () => {
		api.getBackgrounds.mockResolvedValue(withMine());
		render(Page);
		const row = await screen.findByRole('group', { name: 'Background actions' });
		await waitFor(() => expect(within(row).getAllByRole('button').map((b) => b.textContent?.trim()).slice(-2)).toEqual(['From address', 'Manage categories']));
		expect(screen.queryByRole('list', { name: 'Your categories' })).toBeNull();
		expect(document.querySelector('[data-category-add-form]')).toBeNull();
		expect(document.getElementById('your-categories')).toBeNull();
		const dlg = await openManager();
		const built = within(dlg).getByRole('list', { name: 'Built-in categories' });
		expect(within(built).getAllByRole('listitem').map((r) => r.textContent?.trim())).toEqual(['Uploads', 'Network', 'Servers']);
		expect(within(built).queryAllByRole('button')).toHaveLength(0);
	});

	it('closing it reads the backgrounds again (the Category filter shows a change at once); a failed read is said', async () => {
		api.getBackgrounds.mockResolvedValue(withMine());
		render(Page);
		await cats();
		const before = api.getBackgrounds.mock.calls.length;
		const after = withMine();
		after.categories.push({ id: 'c-new', name: 'Newer', icon: '' });
		api.getBackgrounds.mockResolvedValueOnce(after);
		await fireEvent.click(within(await openManager()).getByRole('button', { name: /close/i }));
		await waitFor(() => expect(api.getBackgrounds.mock.calls.length).toBe(before + 1));
		await waitFor(() => expect([...(document.getElementById('backgrounds-category') as HTMLSelectElement).options].map((o) => o.value)).toContain('c-new'));
		// Again, and the read fails: the page says so (LoadError, Retry).
		api.getBackgrounds.mockRejectedValueOnce(new Error('the server is busy'));
		await fireEvent.click(within(await openManager()).getByRole('button', { name: /close/i }));
		expect(await screen.findByText(/Couldn't load your backgrounds/)).toBeTruthy();
	});

	it('?manage=categories opens it on load, marking &category=; closing takes it off the address', async () => {
		api.getBackgrounds.mockResolvedValue(withMine());
		setUrl('http://localhost/settings/backgrounds?manage=categories&category=c-spare');
		render(Page);
		const dlg = await screen.findByRole('dialog', { name: 'Background categories' });
		await waitFor(() => expect(dlg.querySelector('[data-category-row="c-spare"]')?.hasAttribute('data-revealed')).toBe(true));
		await fireEvent.click(within(dlg).getByRole('button', { name: /close/i }));
		expect(goto).toHaveBeenCalledWith('/settings/backgrounds', { replaceState: true, noScroll: true, keepFocus: true });
	});
});
