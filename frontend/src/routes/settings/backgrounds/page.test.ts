import { tick } from 'svelte';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import type { ListCategory, ListSource, PictureList, PictureRow, UsePlace } from '#lib/generated/wire.ts';
import { PICTURE_RIGHTS_HINT } from '#lib/icons/iconManage.ts';
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// /settings/backgrounds, laid out and working as Settings › Icons (Task 48; rework 3.4: THE one list, PictureList,
// owner 2026-11-29: one mixed list of the built-in backgrounds and yours, with one toolbar: Search, Source, Category,
// Sort by). Each background is a group like the Duplicates report (the heading: name, category, used by, Edit…, and
// Delete for one of yours; then every place that uses it, always listed, each with Locate and Edit… for its
// background), paged by the shared pager; the bigger background; Manage categories.
//
// The fake server below holds `rows` (yours and the built-ins, in name order), `cats` and `usage`; it narrows by the
// search (name, category name, where used), Source and Category, orders by Sort by, pages, and answers `at`. The real
// ordering, counting, search and paging are store.ListBackgrounds's (backend/internal/store/picture_list_test.go).
const server = vi.hoisted(() => ({
	rows: [] as import('#lib/generated/wire.ts').PictureRow[],
	cats: [] as import('#lib/generated/wire.ts').ListCategory[],
	usage: null as import('#lib/generated/wire.ts').PictureUsage | null
}));
const api = vi.hoisted(() => ({
	getPictureList: vi.fn(),
	getPictureUsage: vi.fn(),
	uploadPicture: vi.fn(),
	editPicture: vi.fn(),
	deletePicture: vi.fn(),
	getPictureCategories: vi.fn(),
	addPictureCategory: vi.fn(),
	editPictureCategory: vi.fn(),
	deletePictureCategory: vi.fn(),
	saveDashboard: vi.fn(),
	previewBackgroundFromAddress: vi.fn(),
	addPictureFromAddress: vi.fn()
}));
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	...api
}));
const confirmMock = vi.hoisted(() => vi.fn());
vi.mock('#lib/stores/confirmModal.ts', async () => ({
	...(await vi.importActual<object>('#lib/stores/confirmModal.ts')),
	confirm: confirmMock
}));
vi.mock('#lib/utils/showIt.ts', () => ({ showOnDashboard: vi.fn() }));
// A conflict reloads the dashboards (saveReportChanges): here, the doc "as it is now" is set instead.
const loadConfigMock = vi.hoisted(() => vi.fn());
vi.mock('#lib/stores/config.ts', async () => ({
	...(await vi.importActual<object>('#lib/stores/config.ts')),
	loadConfig: loadConfigMock
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: () => {}, afterNavigate: () => {} }));
import { setPage } from '../../../test/mocks/app/page.svelte';
// The page address (the stand-in $app/state).
const setUrl = (u: string) => setPage({ url: new URL(u) });

import Page from './+page.svelte';
import { config } from '#lib/stores/config.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';
import { showOnDashboard } from '#lib/utils/showIt.ts';
import { BACKGROUND_CATEGORIES, BACKGROUND_PRESETS } from '#lib/generated/backgrounds.ts';
import { ConflictError, EditLeaseError } from '#lib/utils/api.ts';
import { get } from 'svelte/store';
import * as editSession from '#lib/stores/editSession.ts';
import * as configStore from '#lib/stores/config.ts';
import { goto } from '$app/navigation';
import { listCategory, narrowRows, pictureList, pictureRow, pictureUsage } from '../../../test/pictureListFixture';
import { hopsRefusesCategoryDelete } from '../../../test/categoryInUse';

// Your two backgrounds' files, and a built-in one (Dark server racks).
const A = '/pictures/aaaa.jpg';
const B = '/pictures/bbbb.png';
const GRID = '/presets/network-grid.jpg';
// Their pointers (what a dashboard holds, phase 3.2b step 13; what the list's rows are keyed by).
const PA = 'yours:a';
const PB = 'yours:b';
const PGRID = 'preset:network-grid.jpg';
const HASH = '0123456789abcdef0123456789abcdef';
const catName = (id: string) => BACKGROUND_CATEGORIES.find((c) => c.id === id)?.name ?? id;
// HOPS's built-in background categories, then Uploads (store.BuiltInCategories), as the server lists them.
const builtInCats: ListCategory[] = [...BACKGROUND_CATEGORIES.map((c) => listCategory(c.id, c.name)), listCategory('uploaded', 'Uploads')];
/** The built-in backgrounds, as the server's catalogue has them (the generated presets). */
const presets: PictureRow[] = BACKGROUND_PRESETS.map((p) => {
	const ref = `preset:${p.url.split('/').pop()}`;
	// The server reads a built-in's sizes from its embedded file (store.presetSize); one is enough here.
	const sizes = ref === 'preset:network-grid.jpg' ? { width: 1920, height: 1080, bytes: 1_048_576 } : {};
	return pictureRow(ref, p.name, { source: 'preset', category: p.category, categoryName: catName(p.category), entry: { ref, address: p.url }, ...sizes });
});
const rackRoom = pictureRow(PA, 'Attic rack room', {
	entry: { ref: PA, name: 'Attic rack room', address: A }, category: 'servers', categoryName: 'Servers', uses: 3, width: 1920, height: 1080, bytes: 2_097_152
});
const hashed = pictureRow(PB, HASH, { entry: { ref: PB, name: HASH, address: B }, category: 'uploaded', categoryName: 'Uploads', missing: true });
const byName = (a: PictureRow, b: PictureRow) => a.name.localeCompare(b.name, undefined, { sensitivity: 'base' });
const allRows = () => [rackRoom, hashed, ...presets].sort(byName);
const base = { dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home' };
const usage = pictureUsage({
	[PA]: [
		{ kind: 'dashboard', id: 'd1', name: 'Home', ...base },
		{ kind: 'tab', id: 't1', name: 'Media', tabId: 't1', tab: 'Media', slideshow: true, ...base },
		{ kind: 'folder', id: 'f1', name: 'Services', tabId: 't1', tab: 'Media', ...base }
	],
	[PGRID]: [{ kind: 'tab', id: 't2', name: 'Lab', tabId: 't2', tab: 'Lab', ...base }]
});
/** usage with the places of `ref` replaced. */
const usageWith = (ref: string, places: UsePlace[]) => ({ ...structuredClone(usage), uses: [...usage.uses.filter((u) => u.ref !== ref), { ref, places }] });

/** The words of every place a row is used, lower case (the server's search reads them too: TestListSearchMatchesWhereUsed). */
const placeWords = (ref: string) =>
	(server.usage?.uses.find((u) => u.ref === ref)?.places ?? []).flatMap((p) => [p.name, p.dashboard, p.tab ?? '', ...(p.folders ?? [])]).join('\n').toLowerCase();

/** The fake server's answer to one read of the list (see the top of the file). */
function answer(ask: { q?: string; source?: string; category?: string; sort?: string; page?: number; size?: number; at?: string }): PictureList {
	const inSource = narrowRows(server.rows, { source: ask.source });
	const q = (ask.q ?? '').trim().toLowerCase();
	let rows = inSource.filter((r) => narrowRows([r], { q: ask.q, category: ask.category }).length > 0 || (!!q && (!ask.category || r.category === ask.category) && placeWords(r.entry.ref).includes(q)));
	if (ask.sort === 'most-used') rows = [...rows].sort((a, b) => b.uses - a.uses);
	if (ask.sort === 'unused-first') rows = [...rows].sort((a, b) => a.uses - b.uses);
	const size = ask.size ?? 50;
	let pageNo = ask.page ?? 1;
	let at: PictureList['at'];
	if (ask.at) {
		const i = rows.findIndex((r) => r.entry.ref === ask.at);
		const held = server.rows.find((r) => r.entry.ref === ask.at);
		if (i >= 0) pageNo = Math.floor(i / size) + 1;
		at = { ref: ask.at, found: !!held, ...(i < 0 && held ? { hidden: true, category: held.category, categoryName: held.categoryName } : {}) };
	}
	const count = (f: (r: PictureRow) => boolean) => server.rows.filter(f).length;
	const sources: ListSource[] = [
		{ key: '', label: 'All', count: server.rows.length },
		{ key: 'yours', label: 'Yours', count: count((r) => !r.builtIn) },
		{ key: 'builtin', label: 'All built-in', count: count((r) => r.builtIn) }
	];
	return pictureList(rows.slice((pageNo - 1) * size, pageNo * size), {
		total: rows.length,
		all: inSource.length,
		page: pageNo,
		size,
		sources,
		categories: server.cats.map((c) => ({ ...c, count: inSource.filter((r) => r.category === c.ref).length })),
		...(at ? { at } : {})
	});
}
/** The category list (Manage categories), counted over every row as the server does. */
const categoryList = () => ({ categories: server.cats.map((c) => ({ ...c, count: server.rows.filter((r) => r.category === c.ref).length })), max: 100 });

// The page's own list (a place's Edit… opens the picker, which draws the same list in choose mode).
const pageList = () => document.querySelector('[data-picture-list]') as HTMLElement;
const theList = () => within(pageList()).getByRole('list', { name: 'Backgrounds' });
const rowsOf = (list: HTMLElement) => [...list.querySelectorAll<HTMLElement>(':scope > li')];
const rowOf = (ref: string) => pageList().querySelector(`ul > li[data-picture-ref="${ref}"]`) as HTMLElement;
const refs = () => rowsOf(theList()).map((li) => li.getAttribute('data-picture-ref'));
const usedOf = (row: HTMLElement) => row.querySelector('[data-used]')!.textContent;
const placesOf = (row: HTMLElement) => row.querySelector('.places') as HTMLElement | null;
const placeRows = (row: HTMLElement) => [...(placesOf(row)?.querySelectorAll<HTMLElement>(':scope > li') ?? [])];
const placeText = (li: HTMLElement) => [li.querySelector('.row-name')?.textContent, li.querySelector('.path')?.textContent];
const search = (v: string) => fireEvent.input(screen.getAllByRole('searchbox', { name: 'Search' })[0], { target: { value: v } });
/** The last read of the list asked for these. */
const lastAsk = () => api.getPictureList.mock.calls.at(-1)?.[1] as Record<string, unknown>;

beforeEach(() => {
	setUrl('http://localhost/settings/backgrounds');
	for (const f of Object.values(api)) f.mockReset();
	confirmMock.mockReset();
	loadConfigMock.mockReset();
	vi.mocked(showOnDashboard).mockReset();
	vi.mocked(goto).mockClear();
	server.rows = structuredClone(allRows());
	server.cats = structuredClone(builtInCats);
	server.usage = structuredClone(usage);
	api.getPictureList.mockImplementation(async (_kind: string, ask = {}) => answer(ask));
	api.getPictureCategories.mockImplementation(async () => categoryList());
	api.getPictureUsage.mockImplementation(async () => structuredClone(server.usage));
	try {
		localStorage.clear();
	} catch {
		/* none */
	}
});

async function shown() {
	render(Page);
	await waitFor(() => expect(rowOf(PA)).toBeTruthy());
	await waitFor(() => expect(usedOf(rowOf(PA))).toContain('used by'));
}

/** A dashboard as the list answer gives it before its content arrives (an index entry: no tabs). */
const indexEntry = ({ id, name, path, position, revision, adminOnly, header, settings, display }: TreeDashboard) =>
	({ id, name, path, position, revision, adminOnly, header, settings, display, partial: true as const });

describe('Settings › Backgrounds', () => {
	it('the largest-upload line links to Global settings in the same tab: no edit is open on this page (Task 123)', async () => {
		await shown();
		const a = screen.getByTestId('upload-limit').querySelector('a')!;
		expect(a.getAttribute('href')).toBe('/settings/global#uploads');
		expect(a.hasAttribute('target')).toBe(false);
	});

	it('lists your backgrounds as groups: thumbnail, name, category · used by, Edit… and Delete, then the places; the preview has the sizes', async () => {
		await shown();
		await fireEvent.change(screen.getByLabelText('Source'), { target: { value: 'yours' } });
		await waitFor(() => expect(rowsOf(theList())).toHaveLength(2));
		expect(lastAsk()).toMatchObject({ source: 'yours' });
		// The shared upload button (the same as Settings › Icons').
		expect(screen.getByRole('button', { name: 'Upload backgrounds' }).className).toContain('upload-button');
		const a = rowOf(PA);
		expect(a.querySelector('img')?.getAttribute('src')).toBe(A);
		expect(within(a).getByRole('button', { name: 'Attic rack room' }).getAttribute('title')).toBe('Attic rack room');
		const details = a.querySelector('.details')!.textContent!.replace(/\s+/g, ' ');
		expect(details).toContain('Servers');
		expect(details).toContain('used by 1 dashboard, 1 tab and 1 folder');
		// Its file and pixel sizes in its details line, as before the one list (R3.4 fifth-builder ruling), and in
		// its preview and Edit…: the bigger background test.
		expect(details).toContain('2.0 MB, 1920×1080');
		expect(within(a).getByRole('button', { name: 'Preview Attic rack room' })).toBeTruthy();
		for (const name of ['Edit Attic rack room', 'Delete Attic rack room']) expect(within(a).getByRole('button', { name })).toBeTruthy();
		// The places are always listed under the heading: no disclosure to open.
		expect(a.querySelector('details')).toBeNull();
		expect(placeRows(a)).toHaveLength(3);
		// A hash name is cut; a missing file says so; not used: no list at all.
		const b = rowOf(PB);
		expect(within(b).getByRole('button', { name: HASH }).textContent).toBe('01234567…');
		expect(b.textContent).toContain('File missing');
		expect(usedOf(b)).toBe('not used');
		expect(placesOf(b)).toBeNull();
		expect(within(b).queryByRole('button', { name: /^Locate/ })).toBeNull();
	});

	it('a built-in background is a row of the one list, marked Built-in, with ?v= backgrounds, where used and Locate; Edit… but never Delete (ruling 3)', async () => {
		await shown();
		await search('dark server racks');
		await waitFor(() => expect(refs()).toEqual([PGRID]));
		const grid = rowOf(PGRID);
		expect(grid.querySelector('img')?.getAttribute('src')).toBe(`${GRID}?v=testpresets`);
		expect(grid.querySelector('.details')!.textContent).toContain('Built-in');
		expect(usedOf(grid)).toBe('used by 1 tab');
		// Built-ins get Edit… (rename, move: owner 2026-11-29, controller ruling 3), never Delete; its places have
		// their own Locate and Edit….
		const head = grid.querySelector('.head') as HTMLElement;
		expect(within(head).getByRole('button', { name: 'Edit Dark server racks' }).title).toBe('Rename, or move to another category');
		expect(within(head).queryByRole('button', { name: /^Delete/ })).toBeNull();
		const [lab] = placeRows(grid);
		expect(placeText(lab)).toEqual(['Home › Lab', 'Tab']);
		await fireEvent.click(within(lab).getByRole('button', { name: 'Locate Home › Lab' }));
		expect(showOnDashboard).toHaveBeenCalledWith({
			kind: 'tab', id: 't2', tabId: 't2', folderIds: [], dashboardId: 'd1', dashboardPath: '/home', dashboardName: 'Home'
		});
	});

	it('no chips: one toolbar (Search, Source, Category, Sort by) filters the one list; "Found n of m" says the count', async () => {
		await shown();
		expect(screen.queryByRole('group', { name: 'Show backgrounds by category' })).toBeNull();
		expect(document.querySelector('.chip, .chips')).toBeNull();
		const bar = screen.getByRole('group', { name: 'Find backgrounds' });
		expect(within(bar).getByRole('searchbox', { name: 'Search' })).toBeTruthy();
		expect(within(bar).getByRole('combobox', { name: 'Source' })).toBeTruthy();
		expect(within(bar).getByRole('combobox', { name: 'Category' })).toBeTruthy();
		expect(within(bar).getByRole('combobox', { name: 'Sort by' })).toBeTruthy();
		// One search box on the page, one list (no "Your backgrounds" and "Built-in backgrounds" sections).
		expect(screen.getAllByRole('searchbox')).toHaveLength(1);
		expect(within(pageList()).getAllByRole('list', { name: /backgrounds$/i })).toHaveLength(1);
		const all = server.rows.length;
		const found = () => document.querySelector('[data-found]')!.textContent!;
		expect(pageList().querySelector('[data-showing]')!.textContent).toBe(`Showing 1–50 of ${all}`);
		// Category: the one list narrows to it, yours and built-in alike.
		await fireEvent.change(within(bar).getByRole('combobox', { name: 'Category' }), { target: { value: 'servers' } });
		const servers = server.rows.filter((r) => r.category === 'servers');
		await waitFor(() => expect(refs()).toEqual(servers.map((r) => r.entry.ref)));
		expect(lastAsk()).toMatchObject({ category: 'servers' });
		expect(refs()).toContain(PA);
		expect(servers.some((r) => r.builtIn)).toBe(true);
		expect(found()).toBe(`Found ${servers.length} of ${all}`);
		// A short list has no count line under it (rulebook 47 as amended): "Found n of m" beside the search says it.
		expect(pageList().querySelector('[data-showing]')).toBeNull();
		// Search: the list narrows too; nothing matching says so plainly.
		await fireEvent.change(within(bar).getByRole('combobox', { name: 'Category' }), { target: { value: '' } });
		const box = within(bar).getByRole('searchbox', { name: 'Search' });
		await fireEvent.input(box, { target: { value: 'attic rack room' } });
		await waitFor(() => expect(refs()).toEqual([PA]));
		expect(lastAsk()).toMatchObject({ q: 'attic rack room' });
		expect(found()).toBe(`Found 1 of ${all}`);
		// "Services" is no background's name or category: it is the folder that uses Attic rack room.
		await fireEvent.input(box, { target: { value: 'services' } });
		await waitFor(() => expect(refs()).toEqual([PA]));
		await fireEvent.input(box, { target: { value: 'zz-nothing' } });
		await waitFor(() => expect(screen.getAllByText('Nothing matches "zz-nothing".')).toHaveLength(1));
		// Clear search empties the page's search: the whole list comes back.
		await fireEvent.click(screen.getByRole('button', { name: 'Clear search' }));
		expect((box as HTMLInputElement).value).toBe('');
		await waitFor(() => expect(rowsOf(theList())).toHaveLength(50));
	});

	it("the Category list: Uploads first, a faint separator, then the rest A–Z ignoring case, with the server's counts over the one list", async () => {
		// aardvarks holds one background; Empty holds none, so it is left out (owner ruling 2026-12-04: "One list, no notes").
		server.cats = [...structuredClone(builtInCats), listCategory('yours:1', 'aardvarks'), listCategory('yours:2', 'Empty')];
		server.rows = [...server.rows, pictureRow('yours:aa', 'Aardvark burrow', { category: 'yours:1', categoryName: 'aardvarks' })].sort(byName);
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
		// One list (owner 2026-11-29): no "Your backgrounds" group heading of its own.
		expect(sel.querySelector('optgroup[data-head]')).toBeNull();
		// Every background has a category, so there is no "No category" option here (Task 148).
		expect([...sel.options].some((o) => /No category/.test(o.textContent!))).toBe(false);
		// A category with nothing in it is left out.
		expect(opts).not.toContain('Empty');
		// Counts: yours plus the built-in ones in each category, as the server counts them.
		const count = (id: string) => [...sel.options].find((o) => o.value === id)!.textContent!;
		expect(count('uploaded')).toBe('Uploads (1)');
		const builtInServers = BACKGROUND_PRESETS.filter((p) => p.category === 'servers').length;
		expect(builtInServers).toBeGreaterThan(0);
		expect(count('servers')).toBe(`Servers (${builtInServers + 1})`);
	});

	it('the one list is paged by the shared pager (50, Rows per page remembered for the list)', async () => {
		await shown();
		expect(rowsOf(theList())).toHaveLength(50);
		const nav = within(pageList()).getByRole('navigation', { name: 'Backgrounds pages' });
		await fireEvent.click(within(nav).getByRole('button', { name: 'Next page' }));
		await waitFor(() => expect(pageList().querySelector('[data-showing]')!.textContent).toMatch(/^Showing 51–/));
		expect(lastAsk()).toMatchObject({ page: 2 });
		await fireEvent.change(within(pageList()).getByRole('combobox', { name: 'Rows per page' }), { target: { value: '25' } });
		expect(localStorage.getItem('hops-rows-per-page:pictures-background-manage')).toBe('25');
		await waitFor(() => expect(lastAsk()).toMatchObject({ size: 25 }));
	});

	it('50 or fewer backgrounds: no pager and no count line; more than 50 of yours alone: the pager (the one rule)', async () => {
		server.rows = [structuredClone(rackRoom), structuredClone(hashed)];
		await shown();
		expect(pageList().querySelector('[data-pager]')).toBeNull();
		expect(pageList().querySelector('[data-showing]')).toBeNull();
		document.body.innerHTML = '';
		server.rows = Array.from({ length: 51 }, (_, i) => pictureRow(`yours:u${i}`, `Up ${String(i).padStart(2, '0')}`, { category: 'uploaded', categoryName: 'Uploads' }));
		server.usage = pictureUsage();
		render(Page);
		await waitFor(() => expect(rowsOf(theList())).toHaveLength(50));
		expect(within(pageList()).getByRole('navigation', { name: 'Backgrounds pages' })).toBeTruthy();
		expect(pageList().querySelectorAll('[data-showing]')).toHaveLength(1);
		expect(pageList().querySelector('.count')).toBeNull();
	});

	it('the bigger background: hover, focus or a tap shows it about 320 px wide at its own proportions, with name, pixel size and file size; Escape closes it', async () => {
		await shown();
		const a = rowOf(PA);
		const btn = within(a).getByRole('button', { name: 'Preview Attic rack room' });
		await fireEvent.mouseEnter(btn);
		// The hover card's delay first (PreviewThumb is drawn and timed as the hover card).
		await waitFor(() => expect(document.querySelector('[data-preview-pop]')).toBeTruthy());
		const pop = document.querySelector('[data-preview-pop]') as HTMLElement;
		const large = pop.querySelector('.large') as HTMLElement;
		expect(large.style.width).toBe('320px');
		expect(large.style.aspectRatio).toMatch(/^1\.777/);
		expect(pop.textContent).toContain('Attic rack room');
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

	it("a built-in background's preview says it is built in, its category and its sizes, from the list's answer: nothing more is fetched for it", async () => {
		const fetchMock = vi.fn(async () => new Response(null, { status: 200, headers: { 'content-length': '1048576' } }));
		vi.stubGlobal('fetch', fetchMock);
		try {
			await shown();
			await search('dark server racks');
			await waitFor(() => expect(refs()).toEqual([PGRID]));
			const btn = within(rowOf(PGRID)).getByRole('button', { name: 'Preview Dark server racks' });
			await fireEvent.mouseEnter(btn);
			await waitFor(() => expect(document.querySelector('[data-preview-pop]')).toBeTruthy());
			expect(document.querySelector('[data-preview-pop]')!.textContent).toContain('Dark server racks');
			// Its pixel and file sizes, from the list's answer (the server reads them from the embedded file).
			expect(document.querySelector('[data-preview-pop]')!.textContent).toContain('Built-in · Network · 1920×1080 · 1.0 MB');
			expect(rowOf(PGRID).querySelector('.details')!.textContent).toContain('1.0 MB, 1920×1080');
			await fireEvent.mouseLeave(btn);
			await fireEvent.mouseEnter(btn);
			expect(fetchMock).not.toHaveBeenCalled();
		} finally {
			vi.unstubAllGlobals();
		}
	});

	it('Edit… shows the background large at the top, with its sizes', async () => {
		await shown();
		expect(within(rowOf(PA)).getByRole('button', { name: 'Edit Attic rack room' }).title).toBe('Rename, move to another category, or replace the background');
		await fireEvent.click(within(rowOf(PA)).getByRole('button', { name: 'Edit Attic rack room' }));
		const dlg = await screen.findByRole('dialog', { name: /^Edit background: / });
		const img = within(dlg).getByRole('img', { name: 'Preview of Attic rack room' });
		const box = within(dlg).getByTestId('edit-preview');
		expect(box.contains(img)).toBe(true);
		// Drawn wide (320 px), at its own proportions (the picture is never stretched).
		expect(img.parentElement!.classList.contains('wide')).toBe(true);
		// The first thing in the dialog (the shared Edit background dialog's preview holds it).
		expect(dlg.querySelector('form')!.firstElementChild).toBe(box);
		// Its box keeps the background's own proportions, whatever the picture is doing (R3.4 fifth-builder ruling).
		expect(img.parentElement!.style.aspectRatio.replace(/\s/g, '')).toBe('1920/1080');
		expect(within(dlg).getByTestId('edit-facts').textContent).toContain('1920×1080 · 2.0 MB');
	});

	it('each place is listed by name with its own Locate (folder opens its chain, dashboard opens) and Edit…', async () => {
		await shown();
		const a = rowOf(PA);
		const places = within(a).getByRole('list', { name: 'Where Attic rack room is used' });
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
		server.usage = usageWith(PA, Array.from({ length: 12 }, (_, i) => ({ kind: 'tab', id: `t${i}`, name: `Tab ${i}`, tabId: `t${i}`, tab: `Tab ${i}`, ...base })));
		await shown();
		const a = rowOf(PA);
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
		api.deletePicture.mockResolvedValue({ message: 'Deleted "Attic rack room".', changed: 3 });
		const reads = api.getPictureUsage.mock.calls.length;
		await fireEvent.click(within(rowOf(PA)).getByRole('button', { name: 'Delete Attic rack room' }));
		const dlg = await screen.findByRole('dialog', { name: 'Delete "Attic rack room"?' });
		expect(api.getPictureUsage).toHaveBeenCalledTimes(reads + 1);
		expect(dlg.textContent).toContain('It is used by these 3 places');
		const places = within(dlg).getByRole('list', { name: 'Where it is used' });
		expect(within(places).getAllByRole('listitem').map((li) => li.querySelector('.where')?.textContent)).toEqual([
			'Home', 'Home › Media', 'Home › Media › Services'
		]);
		// What each kind of place shows once it is gone, each in its own sentence (R3.4 fifth-builder ruling).
		expect(dlg.textContent).toContain(
			"If you delete it: A dashboard shows its theme's plain background instead. A folder shows what is behind it. " +
				'A slideshow goes on with its other backgrounds; one with none left shows what is behind it.'
		);
		expect(confirmMock).not.toHaveBeenCalled();
		expect(api.deletePicture).not.toHaveBeenCalled();
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Delete anyway' }));
		await waitFor(() => expect(api.deletePicture).toHaveBeenCalledWith('background', PA, { clear: true }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Delete "Attic rack room"?' })).toBeNull());
	});

	it('Delete of an unused background asks plainly; Keep (no) deletes nothing', async () => {
		await shown();
		confirmMock.mockResolvedValue(false);
		await fireEvent.change(screen.getByLabelText('Source'), { target: { value: 'yours' } });
		await waitFor(() => expect(rowOf(PB)).toBeTruthy());
		await fireEvent.click(within(rowOf(PB)).getByRole('button', { name: /^Delete 0123/ }));
		await waitFor(() => expect(confirmMock).toHaveBeenCalled());
		expect(confirmMock.mock.calls[0][0].message).toContain('No dashboard, tab or folder uses it.');
		expect(api.deletePicture).not.toHaveBeenCalled();
	});

	it('a failed usage read is shown, groups say "where used: unknown" (never "not used"), and Delete says it could not check', async () => {
		api.getPictureUsage.mockRejectedValue(new Error('Server error'));
		server.rows = [structuredClone(rackRoom), structuredClone(hashed)];
		render(Page);
		await waitFor(() => expect(screen.getByRole('alert').textContent).toContain("Couldn't work out where the backgrounds are used: Server error"));
		await waitFor(() => expect(usedOf(rowOf(PA))).toBe('where used: unknown'));
		expect(usedOf(rowOf(PB))).toBe('where used: unknown');
		expect(theList().textContent).not.toContain('not used');
		expect(placesOf(rowOf(PA))).toBeNull();
		confirmMock.mockResolvedValue(false);
		await fireEvent.click(within(rowOf(PA)).getByRole('button', { name: 'Delete Attic rack room' }));
		await waitFor(() => expect(confirmMock).toHaveBeenCalled());
		expect(confirmMock.mock.calls[0][0].message).toContain("Where it is used couldn't be checked (Server error)");
	});

	it('Edit… saves the name and category, and a refusal is said in the dialog', async () => {
		await shown();
		api.editPicture.mockRejectedValueOnce(new Error("That category doesn't exist."));
		await fireEvent.click(within(rowOf(PA)).getByRole('button', { name: 'Edit Attic rack room' }));
		const dlg = await screen.findByRole('dialog', { name: /^Edit background: / });
		await fireEvent.input(within(dlg).getByRole('textbox', { name: 'Name' }), { target: { value: 'Racks' } });
		await fireEvent.change(within(dlg).getByRole('combobox', { name: 'Category' }), { target: { value: 'network' } });
		await fireEvent.click(within(dlg).getByRole('button', { name: /Save/ }));
		await waitFor(() => expect(within(dlg).getByRole('alert').textContent).toContain('Couldn\'t save "Attic rack room": That category doesn\'t exist.'));
		api.editPicture.mockResolvedValueOnce(undefined);
		await fireEvent.click(within(dlg).getByRole('button', { name: /Save/ }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit background: / })).toBeNull());
		expect(api.editPicture).toHaveBeenLastCalledWith('background', PA, { name: 'Racks', category: 'network', categoryName: 'Network' });
	});

	it('after a save the list is read again for the background saved: never "couldn\'t be read again" (owner NE9, 2026-11-24)', async () => {
		const { toast } = await import('#lib/stores/toast.ts');
		const err = vi.spyOn(toast, 'error');
		await shown();
		const reads = api.getPictureList.mock.calls.length;
		await fireEvent.click(within(rowOf(PA)).getByRole('button', { name: 'Edit Attic rack room' }));
		const dlg = await screen.findByRole('dialog', { name: /^Edit background: / });
		await fireEvent.input(within(dlg).getByRole('textbox', { name: 'Name' }), { target: { value: 'Racks' } });
		api.editPicture.mockResolvedValueOnce(undefined);
		await fireEvent.click(within(dlg).getByRole('button', { name: /Save/ }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit background: / })).toBeNull());
		await waitFor(() => expect(api.getPictureList.mock.calls.length).toBeGreaterThan(reads));
		await tick();
		expect(err.mock.calls.map((c) => String(c[0])).filter((m) => m.includes("couldn't be read again"))).toEqual([]);
		err.mockRestore();
	});

	it('Edit… with nothing changed closes without saving (as Edit icon: one shared Edit background dialog)', async () => {
		await shown();
		await fireEvent.click(within(rowOf(PA)).getByRole('button', { name: 'Edit Attic rack room' }));
		const dlg = await screen.findByRole('dialog', { name: /^Edit background: / });
		await fireEvent.click(within(dlg).getByRole('button', { name: /Save/ }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit background: / })).toBeNull());
		expect(api.editPicture).not.toHaveBeenCalled();
	});

	it('Edit…: an empty name is refused in the nameProblem words (generalised to "background")', async () => {
		await shown();
		await fireEvent.click(within(rowOf(PA)).getByRole('button', { name: 'Edit Attic rack room' }));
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
		api.uploadPicture.mockRejectedValueOnce(new Error('This background is too large: the limit is 10 MB.'));
		const input = screen.getByLabelText('Choose backgrounds to upload') as HTMLInputElement;
		const files = [new File(['x'], 'a.svg', { type: 'image/svg+xml' }), new File(['x'], 'big.jpg', { type: 'image/jpeg' })];
		Object.defineProperty(input, 'files', { value: files, configurable: true });
		await fireEvent.change(input);
		const res = await screen.findByText("Couldn't upload any of the 2 files.");
		const box = res.closest('[role="alert"]') as HTMLElement;
		expect(box.textContent).toContain("a.svg: not uploaded: That file isn't a picture HOPS can use");
		expect(box.textContent).toContain('big.jpg: not uploaded: This background is too large');
		expect(api.uploadPicture).toHaveBeenCalledTimes(1);
		expect(api.uploadPicture).toHaveBeenCalledWith('background', files[1], { tileName: '' });
	});
});

describe('Settings › Backgrounds when the backgrounds could not be read', () => {
	it('shows the error with Retry, no empty state, no list, and no count of 0 in the Category list', async () => {
		api.getPictureList.mockRejectedValue(new Error('Server error'));
		render(Page);
		await waitFor(() => expect(screen.getAllByRole('alert').map((a) => a.textContent).join(' ')).toContain("Couldn't load the backgrounds: Server error"));
		expect(screen.getByRole('button', { name: 'Retry the backgrounds' })).toBeTruthy();
		expect(screen.queryByText(/No backgrounds of your own yet/)).toBeNull();
		expect(screen.queryByText(/Nothing matches/)).toBeNull();
		expect(screen.queryByRole('list', { name: 'Backgrounds' })).toBeNull();
		// Until the list is read, the Category list shows no counts at all (never a 0).
		const sel = screen.getByRole('combobox', { name: 'Category' }) as HTMLSelectElement;
		for (const o of sel.options) expect(o.textContent).not.toMatch(/\(\d+\)/);
		// Nothing to add into until the list is read (the upload buttons wait for it).
		expect((screen.getByRole('button', { name: 'Upload backgrounds' }) as HTMLButtonElement).disabled).toBe(true);
	});

	it('a usage error that already ends a sentence gets no second full stop', async () => {
		api.getPictureUsage.mockRejectedValue(new Error("Couldn't read the dashboards: the stored settings are damaged. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts)."));
		render(Page);
		const banner = await waitFor(() => {
			const a = screen.getAllByRole('alert').find((x) => x.textContent?.includes('where the backgrounds are used'));
			expect(a).toBeTruthy();
			return a!;
		});
		expect(banner.textContent).toContain('(until HOPS next restarts). Deleting still checks first.');
		expect(banner.textContent).not.toContain('..');
	});

	it("Edit… starts on the background's own category, offering every category the server listed (a category in use can't be deleted: TestDeleteCategoryMovesItsUses)", async () => {
		await shown();
		await fireEvent.click(within(rowOf(PA)).getByRole('button', { name: 'Edit Attic rack room' }));
		const dlg = await screen.findByRole('dialog', { name: /^Edit background: / });
		const sel = within(dlg).getByRole('combobox', { name: 'Category' }) as HTMLSelectElement;
		expect(sel.value).toBe('servers');
		expect([...sel.options].map((o) => o.value).sort()).toEqual(builtInCats.map((c) => c.ref).sort());
		await fireEvent.change(sel, { target: { value: 'uploaded' } });
		api.editPicture.mockResolvedValue(undefined);
		await fireEvent.click(within(dlg).getByRole('button', { name: /Save/ }));
		// The name stayed, the category moved to Uploads: the server is told both, with the category's name.
		await waitFor(() => expect(api.editPicture).toHaveBeenCalledWith('background', PA, { name: 'Attic rack room', category: 'uploaded', categoryName: 'Uploads' }));
	});

	it('a long place name or path wraps; it never widens the group (Task 45 I1)', () => {
		// jsdom does no layout: the rules are read from the source; the e2e checks the real page.
		const src = readFileSync(resolve(process.cwd(), 'src/lib/components/shared/ReportRow.svelte'), 'utf8');
		expect(src).toMatch(/\.what \{[^}]*min-width: 0;/);
		expect(src).toMatch(/\.row-name \{[^}]*overflow-wrap: anywhere;/);
		expect(src).toMatch(/\.path \{[^}]*overflow-wrap: anywhere;/);
	});
});

describe('Settings › Backgrounds: Edit… on a dashboard, tab or folder place', () => {
	const doc = (rev: number, over: { tabBg?: unknown; folderBg?: unknown; noFolder?: boolean; dashBg?: unknown } = {}) => ({
		format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
		dashboards: [{
			id: 'd1', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: rev,
			// Phase 3.2b step 13: pictures are pointers, drawn from the dashboard's entries.
			backgrounds: [{ ref: PA, address: A }, { ref: PB, address: B }],
			...(over.dashBg ? { background: over.dashBg } : {}),
			tabs: [{
				id: 't1', name: 'Media', stopsStatusChecks: false, background: over.tabBg ?? { kind: 'picture', picture: PA },
				items: over.noFolder ? [] : [{
					id: 'f1', kind: 'folder', name: 'Services', placement: { x: 0, y: 0, w: 8, h: 6 },
					folder: { background: over.folderBg ?? { kind: 'picture', picture: PA }, items: [], open: false, showTitle: true, stopsStatusChecks: false }
				}]
			}]
		}]
	});
	const savedOk = (rev: number) =>
		api.saveDashboard.mockImplementation(async (_id: string, d: unknown) => ({
			revision: rev, layout: { dashboards: [{ ...(d as object), revision: rev }] }
		}));
	const placeRow = (name: string) =>
		placeRows(rowOf(PA)).find((li) => li.querySelector('.row-name')?.textContent === name)!;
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
	// The folder moved from Attic rack room to Dark server racks.
	const movedUsage = () => {
		const u = structuredClone(usage);
		const a = u.uses.find((x) => x.ref === PA)!;
		const g = u.uses.find((x) => x.ref === PGRID)!;
		g.places = [...g.places, a.places.find((x) => x.kind === 'folder')!];
		a.places = a.places.filter((x) => x.kind !== 'folder');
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
		const reads = api.getPictureUsage.mock.calls.length;
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledTimes(1));
		const [id, sent, rev] = api.saveDashboard.mock.calls[0];
		expect([id, rev]).toEqual(['d1', 4]);
		expect(sent.tabs[0].background).toEqual({ kind: 'picture', picture: PGRID });
		// Only the tab's background changed; the folder's is untouched.
		expect(sent.tabs[0].items[0].folder.background).toEqual({ kind: 'picture', picture: PA });
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Tab background' })).toBeNull());
		// Where backgrounds are used is read again.
		await waitFor(() => expect(api.getPictureUsage.mock.calls.length).toBe(reads + 1));
	});

	it('a folder place: saved straight to the dashboard; the usage is read again and the folder moves to its new background', async () => {
		await shown();
		savedOk(5);
		const dlg = await openPicker('Home › Media › Services', 'Folder background');
		await pick(dlg);
		api.getPictureUsage.mockResolvedValue(movedUsage());
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledTimes(1));
		const [, sent, rev] = api.saveDashboard.mock.calls[0];
		expect(rev).toBe(4);
		expect(sent.tabs[0].items[0].folder.background).toMatchObject({ kind: 'picture', picture: PGRID });
		expect(sent.tabs[0].background).toEqual({ kind: 'picture', picture: PA });
		// The saved dashboard is what this page holds now (no edit session was opened).
		expect((get(config) as { dashboards: { revision: number }[] }).dashboards[0].revision).toBe(5);
		await waitFor(() => expect(placeRows(rowOf(PA)).map((li) => li.getAttribute('data-place-kind'))).toEqual(['dashboard', 'tab']));
		await search('dark server racks');
		await waitFor(() => expect(placeRows(rowOf(PGRID)).map((li) => li.getAttribute('data-place-kind'))).toEqual(['tab', 'folder']));
	});

	it('a dashboard place: the same picker and the same save (no edit mode, no other dialog)', async () => {
		config.set(doc(4, { dashBg: { kind: 'picture', picture: PA } }) as never);
		await shown();
		savedOk(5);
		const dlg = await openPicker('Home', 'Dashboard background');
		await pick(dlg);
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledTimes(1));
		expect(api.saveDashboard.mock.calls[0][1].background).toMatchObject({ kind: 'picture', picture: PGRID });
		expect(api.saveDashboard.mock.calls[0][2]).toBe(4);
		expect(screen.queryByRole('dialog', { name: 'Edit dashboard: Home' })).toBeNull();
	});

	it('conflict: a page notice (kept until dismissed), the dashboards and usage reloaded, and the picker reopens with the choice kept at the new revision', async () => {
		await shown();
		api.saveDashboard.mockRejectedValueOnce(new ConflictError('d1', 6));
		loadConfigMock.mockImplementation(async () => config.set(doc(6) as never));
		const dlg = await openPicker('Home › Media', 'Tab background');
		await pick(dlg);
		const reads = api.getPictureUsage.mock.calls.length;
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(notices().map((n) => n.textContent).join(' ')).toContain('its dashboard was changed somewhere else meanwhile'));
		expect(notices()[0].getAttribute('role')).toBe('alert');
		expect(loadConfigMock).toHaveBeenCalled();
		// The page reads where backgrounds are used again (the reopened picker's own list reads it too).
		await waitFor(() => expect(api.getPictureUsage.mock.calls.length).toBeGreaterThanOrEqual(reads + 1));
		const again = await waitFor(() => {
			const d = screen.getByRole('dialog', { name: 'Tab background' });
			expect(within(d).getByRole('alert').textContent).toContain('Not saved: someone else changed this dashboard meanwhile (not this background)');
			return d;
		});
		// The choice is kept: Dark server racks is still the picked background.
		expect(again.querySelector('[data-chosen-picture] .chosen-name')?.textContent).toBe('Dark server racks');
		savedOk(7);
		await fireEvent.click(saveBtn(again));
		await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledTimes(2));
		expect(api.saveDashboard.mock.calls[1][2]).toBe(6);
		expect(api.saveDashboard.mock.calls[1][1].tabs[0].background).toEqual({ kind: 'picture', picture: PGRID });
		// The notice stays until dismissed.
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Tab background' })).toBeNull());
		expect(notices()).toHaveLength(1);
		await fireEvent.click(within(notices()[0]).getByRole('button', { name: 'Dismiss' }));
		expect(notices()).toHaveLength(0);
	});

	it('conflict where the other change moved the place off this background: its row goes, but the picker stays open with the choice', async () => {
		await shown();
		api.saveDashboard.mockRejectedValueOnce(new ConflictError('d1', 6));
		loadConfigMock.mockImplementation(async () => config.set(doc(6, { folderBg: { kind: 'picture', picture: PB } }) as never));
		const dlg = await openPicker('Home › Media › Services', 'Folder background');
		await pick(dlg);
		const u = movedUsage();
		api.getPictureUsage.mockResolvedValue(u);
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(placeRows(rowOf(PA)).map((li) => li.getAttribute('data-place-kind'))).toEqual(['dashboard', 'tab']));
		const again = await waitFor(() => {
			const d = screen.getByRole('dialog', { name: 'Folder background' });
			expect(within(d).getByRole('alert').textContent).toContain('someone else changed this background meanwhile');
			return d;
		});
		expect(again.querySelector('[data-chosen-picture] .chosen-name')?.textContent).toBe('Dark server racks');
	});

	it('conflict whose usage re-read fails: the picker still reopens with the choice, and both say the list is out of date', async () => {
		await shown();
		api.saveDashboard.mockRejectedValueOnce(new ConflictError('d1', 6));
		loadConfigMock.mockImplementation(async () => config.set(doc(6) as never));
		const dlg = await openPicker('Home › Media', 'Tab background');
		await pick(dlg);
		api.getPictureUsage.mockRejectedValue(new Error('timed out'));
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
		api.saveDashboard.mockRejectedValueOnce(new ConflictError('d1', 6));
		loadConfigMock.mockImplementation(async () => config.set(doc(6, { tabBg: { kind: 'colour', color: '#112233' } }) as never));
		const dlg = await openPicker('Home › Media', 'Tab background');
		await pick(dlg);
		await fireEvent.click(saveBtn(dlg));
		const again = await waitFor(() => {
			const d = screen.getByRole('dialog', { name: 'Tab background' });
			expect(within(d).getByRole('alert').textContent).toContain('someone else changed this background meanwhile (it is now: Colour)');
			return d;
		});
		expect(again.querySelector('[data-chosen-picture] .chosen-name')?.textContent).toBe('Dark server racks');
	});

	const goneUsage = () => usageWith(PA, usage.uses.find((x) => x.ref === PA)!.places.filter((x) => x.kind !== 'folder'));

	it('gone: a folder deleted since the list was made; its row leaves with the re-read, and a page notice says so until dismissed', async () => {
		await shown();
		config.set(doc(5, { noFolder: true }) as never);
		api.getPictureUsage.mockResolvedValue(goneUsage());
		const reads = api.getPictureUsage.mock.calls.length;
		await fireEvent.click(within(placeRow('Home › Media › Services')).getByRole('button', { name: 'Edit Home › Media › Services' }));
		await waitFor(() => expect(api.getPictureUsage.mock.calls.length).toBe(reads + 1));
		await waitFor(() => expect(placeRow('Home › Media › Services')).toBeUndefined());
		await waitFor(() =>
			expect(notices().map((n) => n.textContent!.replace(/\s*Dismiss\s*$/, '').trim())).toEqual([
				'The folder "Home › Media › Services" was deleted, or moved off "Home" since this list was made, so nothing was changed. The list below has been brought up to date.'
			])
		);
		expect(screen.queryByRole('dialog', { name: 'Folder background' })).toBeNull();
		expect(api.saveDashboard).not.toHaveBeenCalled();
	});

	it('gone at Save: the folder was deleted while the picker was open; nothing is saved, and the notice outlives the row', async () => {
		await shown();
		const dlg = await openPicker('Home › Media › Services', 'Folder background');
		await pick(dlg);
		config.set(doc(5, { noFolder: true }) as never);
		api.getPictureUsage.mockResolvedValue(goneUsage());
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Folder background' })).toBeNull());
		expect(api.saveDashboard).not.toHaveBeenCalled();
		await waitFor(() => expect(placeRow('Home › Media › Services')).toBeUndefined());
		// The notice follows once both lists are read again (where used, and not copied: Task 158).
		await waitFor(() => expect(notices().map((n) => n.textContent).join(' ')).toContain('was deleted'));
	});

	it("lease refusal: the server's words in the picker (fetchAPI adds Take over editing), nothing reloaded, the choice kept", async () => {
		await shown();
		api.saveDashboard.mockRejectedValueOnce(new EditLeaseError('"Home" is being edited in another browser (Laptop) since 10:02.', 'd1', 'Home'));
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
		api.saveDashboard.mockRejectedValueOnce(new Error('A slideshow can have at most 200 backgrounds.'));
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
			await waitFor(() => expect(within(dlg).getByRole('alert').textContent).toContain('Not saved: "Home" is being edited in another tab or window of this browser.'));
			expect(api.saveDashboard).not.toHaveBeenCalled();
			expect(dlg.querySelector('[data-chosen-picture] .chosen-name')?.textContent).toBe('Dark server racks');
		} finally {
			ed.mockRestore();
		}
	});

	it('a folder slideshow whose moving backgrounds are off: the note links to its dashboard settings, opened here above the picker', async () => {
		config.set(doc(4, { folderBg: { kind: 'slideshow', images: [PA, PGRID] } }) as never);
		await shown();
		const dlg = await openPicker('Home › Media › Services', 'Folder background');
		await fireEvent.click(within(dlg).getByRole('button', { name: /Open dashboard settings/ }));
		const settings = await screen.findByRole('dialog', { name: 'Edit dashboard: Home' });
		expect(within(settings).getByRole('tab', { name: 'Settings' }).getAttribute('aria-selected')).toBe('true');
		// The picker is still there underneath.
		expect(screen.getByRole('dialog', { name: 'Folder background' })).toBeTruthy();
	});

	it("a replaced editor's late close never closes the newer picker (Edit… on A, then on B while A is still opening)", async () => {
		config.set({ ...(doc(4) as object), dashboards: (doc(4) as unknown as { dashboards: TreeDashboard[] }).dashboards.map(indexEntry) } as never);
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
		api.getPictureUsage.mockRejectedValue(new Error('timed out'));
		await fireEvent.click(saveBtn(dlg));
		await waitFor(() => expect(notices().map((n) => n.textContent).join(' ')).toContain("but the list couldn't be brought up to date: timed out"));
	});

	// Task 158: each place under a not-copied address has the buttons the places under each background
	// have (THE places list, UsagePlaces): Locate and Edit… (its background picker) for a dashboard, tab
	// and folder alike. After a save the list is read again: an address nothing uses goes.
});

// Task 60 and Task 96: Manage categories, the same dialog, Edit category dialog and delete flow as Settings › Icons.
describe('Settings › Backgrounds has no category choice for uploads: every upload goes into Uploads (Task 95)', () => {
	it('no category choice; the line says where uploads go and how to move one; an upload goes into Uploads whatever the Category filter shows', async () => {
		api.uploadPicture.mockResolvedValue({ entry: { ref: 'yours:n1', name: 'one', address: '/pictures/n1.png' }, reused: false });
		await shown();
		// The Background actions row is Upload backgrounds, From address and Manage categories: no drop-down.
		expect(within(screen.getByRole('group', { name: 'Background actions' })).queryByRole('combobox')).toBeNull();
		expect(document.getElementById('backgrounds-upload-into')).toBeNull();
		expect(screen.getByTestId('upload-hint').textContent).toBe('Uploads go into Uploads. To move one, use its Edit…');
		expect(screen.getAllByText(PICTURE_RIGHTS_HINT)).toHaveLength(1);
		expect(screen.getByTestId('picture-rights-hint').textContent).toBe(PICTURE_RIGHTS_HINT);
		await fireEvent.change(screen.getByRole('combobox', { name: 'Category' }), { target: { value: 'servers' } });
		const input = screen.getByLabelText('Choose backgrounds to upload') as HTMLInputElement;
		const f = new File(['a'], 'one.png', { type: 'image/png' });
		Object.defineProperty(input, 'files', { value: [f], configurable: true });
		await fireEvent.change(input);
		// No category is sent: the server puts every upload into Uploads (TestDoorDefaultCategoryByOrigin).
		await waitFor(() => expect(api.uploadPicture).toHaveBeenCalledWith('background', f, { tileName: '' }));
	});

	it('From address adds into Uploads too (no category is sent)', async () => {
		api.previewBackgroundFromAddress.mockResolvedValue({ dataUrl: 'data:image/png;base64,AAAA', contentType: 'image/png', bytes: 3 });
		api.addPictureFromAddress.mockResolvedValue({ entry: { ref: 'yours:addr-1', name: 'sky', address: '/pictures/addr-1.png' }, reused: false });
		await shown();
		await fireEvent.click(screen.getByRole('button', { name: 'From address' }));
		await fireEvent.input(screen.getByLabelText("Background's web address"), { target: { value: 'https://example.invalid/sky.png' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Add' }));
		await waitFor(() => expect(api.addPictureFromAddress).toHaveBeenCalledWith('background', 'data:image/png;base64,AAAA', 'sky'));
	});
});

describe('Settings › Backgrounds: Manage categories', () => {
	// Two of your own categories, each with its icon; Attic rack room is in the first.
	const withMine = () => {
		const own = (ref: string, name: string) => ({ ...listCategory(ref, name), icon: { ref: 'mdi:folder-image' } });
		server.cats = [...structuredClone(builtInCats), own('yours:rack', 'Rack photos'), own('yours:spare', 'Spare')];
		server.rows = server.rows.map((r) => (r.entry.ref === PA ? { ...r, category: 'yours:rack', categoryName: 'Rack photos' } : r));
	};
	// THE Manage categories dialog (Task 96): opened by the button beside the upload buttons.
	const openManager = async () => {
		const btn = await within(await screen.findByRole('group', { name: 'Background actions' })).findByRole('button', { name: 'Manage categories' });
		if (!screen.queryByRole('dialog', { name: 'Background categories' })) await fireEvent.click(btn);
		return screen.findByRole('dialog', { name: 'Background categories' });
	};
	const cats = async () => within(await openManager()).findByRole('list', { name: 'Your categories' });
	/** The page's Category filter's choices. */
	const filterChoices = () => [...(screen.getAllByRole('combobox', { name: 'Category' })[0] as HTMLSelectElement).options].map((o) => o.value);

	it('lists only your own categories, each with how many backgrounds it holds, and the built-in sentence', async () => {
		withMine();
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

	it('creates a category; it is in the Category list straight away', async () => {
		render(Page);
		await openManager();
		await screen.findByText('No categories of your own yet. Add one below.');
		api.addPictureCategory.mockImplementation(async () => {
			server.cats = [...server.cats, listCategory('yours:new1', 'Fresh')];
			return 'yours:new1';
		});
		await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: '  Fresh ' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
		// A new category starts with no icon: none is sent.
		await waitFor(() => expect(api.addPictureCategory).toHaveBeenCalledWith('background', { name: 'Fresh' }));
		const ul = await cats();
		await waitFor(() => expect(ul.textContent).toContain('Fresh'));
		// Then THE Edit category dialog opens on it, to choose an icon (Task 85); it has none yet, and
		// Cancel leaves it with none (Task 87).
		const dlg = await screen.findByRole('dialog', { name: /^Edit category: / });
		expect((within(dlg).getByLabelText('Name') as HTMLInputElement).value).toBe('Fresh');
		expect(within(dlg).getByTestId('icon-summary-text').textContent?.trim()).toBe('No icon');
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Cancel' }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit category: / })).toBeNull());
		expect(api.editPictureCategory).not.toHaveBeenCalled();
		// Closing the dialog reads the list again: Edit… offers it at once. The page's Category filter leaves it out while
		// it holds nothing (owner ruling 2026-12-04: "One list, no notes"), and lists it once a background is in it.
		const before = api.getPictureList.mock.calls.length;
		await fireEvent.click(within(await openManager()).getByRole('button', { name: /close/i }));
		await waitFor(() => expect(api.getPictureList.mock.calls.length).toBeGreaterThan(before));
		await fireEvent.click(within(rowOf(PA)).getByRole('button', { name: 'Edit Attic rack room' }));
		const edit = await screen.findByRole('dialog', { name: /^Edit background: / });
		const editChoices = [...(within(edit).getByRole('combobox', { name: 'Category' }) as HTMLSelectElement).options].map((o) => o.value);
		expect(editChoices).toContain('yours:new1');
		expect(filterChoices()).not.toContain('yours:new1');
		await fireEvent.click(within(edit).getByRole('button', { name: 'Cancel' }));
		server.rows = server.rows.map((r) => (r.entry.ref === PA ? { ...r, category: 'yours:new1', categoryName: 'Fresh' } : r));
		await fireEvent.click(within(await openManager()).getByRole('button', { name: /close/i }));
		await waitFor(() => expect(filterChoices()).toContain('yours:new1'));
	});

	it('a duplicate name (any case) or "Uploads" is refused with a plain sentence, before asking the server', async () => {
		withMine();
		render(Page);
		await cats();
		await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: 'rack PHOTOS' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
		expect((await screen.findByText('There is already a category called "rack PHOTOS".')).getAttribute('role')).toBe('alert');
		await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: 'uploads' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
		await screen.findByText('There is already a category called "uploads".');
		expect(api.addPictureCategory).not.toHaveBeenCalled();
		// The server's refusal (e.g. a name taken since the list was read) is shown the same way.
		api.addPictureCategory.mockRejectedValue(new Error('There is already a category called "Racks".'));
		await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: 'Racks' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
		expect((await screen.findByText(/Couldn't add the category: There is already a category called "Racks"\./)).getAttribute('role')).toBe('alert');
	});

	it('Edit… renames one of your categories in the one Edit category dialog', async () => {
		withMine();
		api.editPictureCategory.mockResolvedValue(undefined);
		render(Page);
		await cats();
		const reads = api.getPictureCategories.mock.calls.length;
		// Edit… opens the one Edit category dialog: Name and Icon (every category has one, Task 82), Cancel and Save.
		await fireEvent.click(screen.getByRole('button', { name: 'Edit category Spare' }));
		const editDlg = await screen.findByRole('dialog', { name: /^Edit category: / });
		expect(within(editDlg).getByText('Icon')).toBeTruthy();
		await fireEvent.input(within(editDlg).getByLabelText('Name'), { target: { value: 'Extra' } });
		await fireEvent.click(within(editDlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.editPictureCategory).toHaveBeenCalledWith('background', 'yours:spare', { name: 'Extra' }));
		// The categories are read again.
		await waitFor(() => expect(api.getPictureCategories.mock.calls.length).toBeGreaterThan(reads));
	});

	it('added, but the category list couldn’t be reloaded: said as such, never "Couldn’t add" (Task 85 fix round 1)', async () => {
		withMine();
		api.addPictureCategory.mockResolvedValue('yours:new1');
		render(Page);
		await cats();
		api.getPictureCategories.mockRejectedValue(new Error('the server is busy'));
		const form = document.querySelector('[data-category-add-form]') as HTMLElement;
		await fireEvent.input(within(form).getByLabelText('New category name'), { target: { value: 'Trips' } });
		await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
		const err = await within(form).findByTestId('category-reload-error');
		expect(err.textContent).toBe(`Added "Trips", but the list couldn't be reloaded: the server is busy. Reload the page to see it.`);
		expect(form.textContent).not.toContain("Couldn't add");
		expect(screen.queryByRole('dialog', { name: /^Edit category: / })).toBeNull();
	});

	it('a changed icon is sent: Add a category (addPictureCategory, no icon) and Edit… (editPictureCategory) (Task 82 fix round 1, Task 85)', async () => {
		withMine();
		api.addPictureCategory.mockResolvedValue('yours:new1');
		api.editPictureCategory.mockResolvedValue(undefined);
		render(Page);
		await cats();
		const form = document.querySelector('[data-category-add-form]') as HTMLElement;
		await fireEvent.input(within(form).getByLabelText('New category name'), { target: { value: 'Trips' } });
		await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
		await waitFor(() => expect(api.addPictureCategory).toHaveBeenCalledWith('background', { name: 'Trips' }));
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
		await waitFor(() => expect(api.editPictureCategory).toHaveBeenCalledWith('background', 'yours:spare', { icon: 'mdi:server' }));
	});

	it('an empty category is deleted after the shared delete question', async () => {
		withMine();
		api.deletePictureCategory.mockResolvedValue({ moved: 0 });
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
		await waitFor(() => expect(api.deletePictureCategory).toHaveBeenCalledWith('background', 'yours:spare', ''));
	});

	it('a category with backgrounds asks where they go (Uploads first), never silently', async () => {
		withMine();
		api.deletePictureCategory.mockResolvedValue({ moved: 1 });
		render(Page);
		await cats();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete category Rack photos' }));
		const dlg = await screen.findByRole('dialog', { name: 'Delete "Rack photos"?' });
		expect(dlg.textContent).toContain('"Rack photos" has 1 background. Backgrounds are never deleted with their category: choose where they go.');
		expect((within(dlg).getByLabelText('Move its backgrounds to') as HTMLSelectElement).value).toBe('uploaded');
		expect(confirmMock).not.toHaveBeenCalled();
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Move backgrounds and delete' }));
		await waitFor(() => expect(api.deletePictureCategory).toHaveBeenCalledWith('background', 'yours:rack', 'uploaded'));
	});

	it('a category that gained backgrounds since the list was read: the server refuses and the dialog asks', async () => {
		withMine();
		const { deletePictureCategory } = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
		api.deletePictureCategory.mockImplementationOnce(deletePictureCategory);
		confirmMock.mockResolvedValue(true);
		render(Page);
		await cats();
		hopsRefusesCategoryDelete(2, '2 backgrounds');
		try {
			await fireEvent.click(screen.getByRole('button', { name: 'Delete category Spare' }));
			const dlg = await screen.findByRole('dialog', { name: 'Delete "Spare"?' });
			expect(dlg.textContent).toContain('"Spare" has 2 backgrounds.');
		} finally {
			vi.unstubAllGlobals();
		}
	});

	it('the button sits after Upload and From address; there is no categories section on the page; built-ins are read-only in the dialog', async () => {
		withMine();
		render(Page);
		const row = await screen.findByRole('group', { name: 'Background actions' });
		await waitFor(() => expect(within(row).getAllByRole('button').map((b) => b.textContent?.trim()).slice(-2)).toEqual(['From address', 'Manage categories']));
		expect(screen.queryByRole('list', { name: 'Your categories' })).toBeNull();
		expect(document.querySelector('[data-category-add-form]')).toBeNull();
		expect(document.getElementById('your-categories')).toBeNull();
		const dlg = await openManager();
		const built = within(dlg).getByRole('list', { name: 'Built-in categories' });
		const names = within(built).getAllByRole('listitem').map((r) => r.textContent?.trim());
		// Uploads first, then HOPS's own A–Z (as every category list orders them).
		expect(names[0]).toBe('Uploads');
		expect(names.slice(1)).toEqual(BACKGROUND_CATEGORIES.map((c) => c.name).sort((a, b) => a.localeCompare(b, undefined, { sensitivity: 'base' })));
		expect(within(built).queryAllByRole('button')).toHaveLength(0);
	});

	it('closing it reads the backgrounds again (the Category filter shows a change at once); a failed read is said', async () => {
		withMine();
		render(Page);
		await cats();
		const before = api.getPictureList.mock.calls.length;
		// A new category with a background in it (an empty one is left out of the filter: owner ruling 2026-12-04).
		server.cats = [...server.cats, listCategory('yours:newer', 'Newer')];
		server.rows = server.rows.map((r) => (r.entry.ref === PA ? { ...r, category: 'yours:newer', categoryName: 'Newer' } : r));
		await fireEvent.click(within(await openManager()).getByRole('button', { name: /close/i }));
		await waitFor(() => expect(api.getPictureList.mock.calls.length).toBe(before + 1));
		await waitFor(() => expect(filterChoices()).toContain('yours:newer'));
		// Again, and the read fails: the page says so (LoadError, Retry).
		api.getPictureList.mockRejectedValueOnce(new Error('the server is busy'));
		await fireEvent.click(within(await openManager()).getByRole('button', { name: /close/i }));
		expect(await screen.findByText(/Couldn't load the backgrounds/)).toBeTruthy();
	});

	it('?manage=categories opens it on load, marking &category=; closing takes it off the address', async () => {
		withMine();
		setUrl('http://localhost/settings/backgrounds?manage=categories&category=yours:spare');
		render(Page);
		const dlg = await screen.findByRole('dialog', { name: 'Background categories' });
		await waitFor(() => expect(dlg.querySelector('[data-category-row="yours:spare"]')?.hasAttribute('data-revealed')).toBe(true));
		await fireEvent.click(within(dlg).getByRole('button', { name: /close/i }));
		expect(goto).toHaveBeenCalledWith('/settings/backgrounds', { replace: true, reset: false });
	});
});
