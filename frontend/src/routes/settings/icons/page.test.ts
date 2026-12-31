import { PICTURE_RIGHTS_HINT, uploadsHint } from '#lib/icons/iconManage.ts';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import type { ListCategory, ListSource, PictureList, PictureRow } from '#lib/generated/wire.ts';
import { describe, it, expect, vi, beforeEach, onTestFinished } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// /settings/icons: THE one list of icons (rework 3.4: the server's list, paged, filtered and sorted there; owner
// rulings: one mixed list of built-ins and yours with a Source drop-down, built-ins get Edit… and never Delete), each
// icon a group like the Duplicates report (Task 46: the heading, then every place that uses the icon, always
// listed, a tile with Locate and Edit…), upload, rename/recategorise, delete (warning first when in use) and the
// categories (Manage categories). Every failure is visible.
//
// The fake server below holds `rows` (yours and built-ins, in name order), `cats` and `usage`; it narrows by the
// search (name, category name, a built-in's key), Source, Category and set category, orders by Sort by, and pages;
// asked `at` a row, it answers the page holding it, or says the filters hide it and which category it is in.
// The real ordering, counting, search and paging are store.ListIcons's (backend/internal/store/picture_list_test.go).
const server = vi.hoisted(() => ({
	rows: [] as import('#lib/generated/wire.ts').PictureRow[],
	cats: [] as import('#lib/generated/wire.ts').ListCategory[],
	/** The Source list's counts, when a test gives the server's own (else counted from `rows`). */
	sources: null as import('#lib/generated/wire.ts').ListSource[] | null,
	/** Said by the server with a set's list (its own categories couldn't be read). */
	problem: ''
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
	previewIconFromAddress: vi.fn(),
	addPictureFromAddress: vi.fn(),
	saveDashboard: vi.fn()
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

const bundled = vi.hoisted(() => ({ names: ['mdi:one', 'mdi:two'] }));
vi.mock('@iconify/svelte', async () => ({
	...(await vi.importActual<object>('@iconify/svelte')),
	listIcons: () => bundled.names
}));

const names = vi.hoisted(() => ({ load: vi.fn() }));
vi.mock('#lib/icons/iconNames.ts', () => ({ loadIconNames: names.load }));
vi.mock('#lib/utils/showIt.ts', () => ({ showOnDashboard: vi.fn() }));
// afterNavigate's callbacks are kept, so a test can play a later visit to this page (?manage=categories).
const navigated = vi.hoisted(() => ({ cbs: [] as Array<(n: { to: { url: URL } }) => void> }));
vi.mock('$app/navigation', () => ({
	goto: vi.fn(async () => {}),
	beforeNavigate: () => {},
	afterNavigate: (cb: (n: { to: { url: URL } }) => void) => navigated.cbs.push(cb)
}));

import Page from './+page.svelte';
import { PictureInUseError } from '#lib/utils/api.ts';
import { HopsUnreachableError } from '#lib/utils/errors.ts';
import { toast } from '#lib/stores/toast.ts';
import { showOnDashboard } from '#lib/utils/showIt.ts';
import { goto } from '$app/navigation';
import { setPage } from '../../../test/mocks/app/page.svelte';
// The page address (the stand-in $app/state).
const setUrl = (u: string) => setPage({ url: new URL(u) });
import { config } from '#lib/stores/config.ts';
import { listCategory, narrowRows, pictureList, pictureRow, pictureUsage } from '../../../test/pictureListFixture';
import { hopsRefusesCategoryDelete } from '../../../test/categoryInUse';

const cats: ListCategory[] = [
	listCategory('uploads', 'Uploads'),
	listCategory('containers', 'Containers'),
	listCategory('yours:10', 'Mine'),
	listCategory('yours:11', 'Spare')
];
const alpha = pictureRow('yours:1', 'Alpha <b>bold</b>', { category: 'yours:10', categoryName: 'Mine', uses: 3 });
const bravo = pictureRow('yours:2', 'Bravo', { category: 'containers', categoryName: 'Containers' });
/** A built-in: its set (Source), its category, and its picture's address for an app icon. */
const builtIn = (ref: string, name: string, source: string, category = '', categoryName = '', extra: Partial<PictureRow> = {}) =>
	pictureRow(ref, name, {
		source,
		category,
		categoryName,
		entry: { ref, ...(source === 'app' ? { address: `/api/icons/dashboard/${ref.slice(4)}.svg` } : {}) },
		...extra
	});
// Your icons, then HOPS's own, in the server's name order.
const icons: PictureRow[] = [
	alpha,
	bravo,
	builtIn('mdi:one', 'Container', 'mdi', 'containers', 'Containers', { setCategories: ['Animal', 'Weather'] }),
	builtIn('app:docker', 'Docker', 'app', 'containers', 'Containers'),
	builtIn('app:plex', 'Plex', 'app'),
	builtIn('mdi:plex', 'Plex', 'mdi', '', '', { setCategories: ['Animal', 'Nature'] }),
	builtIn('simple-icons:plex', 'Plex', 'simple-icons', '', '', { setCategories: ['Other'] })
];
const usage = pictureUsage({
	'yours:1': [
		{ kind: 'tile', id: 't1', name: 'Plex', dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home', tabId: 'tab1', tab: 'Main' },
		{ kind: 'tile', id: 't3', name: 'Emby', dashboard: 'Media', dashboardId: 'd2', dashboardPath: '/media', tabId: 'tab2', tab: 'Tab' },
		{ kind: 'tile', id: 't2', name: 'Jelly', dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home', tabId: 'tab1', tab: 'Main', folderIds: ['f1'], folders: ['Box'] }
	]
});
/** The sets with categories of their own (store.ListIcons sends a set's, and only a set's, when it is the Source). */
const SET_SOURCES = ['mdi', 'font-awesome'];
const SOURCE_LABELS: Record<string, string> = { app: 'Dashboard Icons', mdi: 'Material Design', 'simple-icons': 'Simple Icons', 'font-awesome': 'Font Awesome' };

/** The fake server's answer to one read of the list (see the top of the file). */
function answer(ask: { q?: string; source?: string; category?: string; setCategory?: string; sort?: string; page?: number; size?: number; at?: string }): PictureList {
	const inSource = narrowRows(server.rows, { source: ask.source });
	let rows = narrowRows(inSource, { q: ask.q, category: ask.category }).filter((r) => !ask.setCategory || (r.setCategories ?? []).includes(ask.setCategory));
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
	const sources: ListSource[] = server.sources ?? [
		{ key: '', label: 'All', count: server.rows.length },
		{ key: 'yours', label: 'Yours', count: count((r) => !r.builtIn) },
		{ key: 'builtin', label: 'All built-in', count: count((r) => r.builtIn) },
		...Object.entries(SOURCE_LABELS).map(([key, label]) => ({ key, label, count: count((r) => r.source === key) }))
	];
	// A set whose own categories couldn't be read: the problem is said, and no set categories are sent.
	const setNames = SET_SOURCES.includes(ask.source ?? '') && !server.problem ? [...new Set(inSource.flatMap((r) => r.setCategories ?? []).filter((n) => n !== 'Other'))].sort() : [];
	return pictureList(rows.slice((pageNo - 1) * size, pageNo * size), {
		total: rows.length,
		all: inSource.length,
		page: pageNo,
		size,
		sources,
		categories: server.cats.map((c) => ({ ...c, count: inSource.filter((r) => r.category === c.ref).length })),
		...(setNames.length ? { setCategories: [...setNames, 'Other'].map((name) => ({ name, count: inSource.filter((r) => (r.setCategories ?? []).includes(name)).length })) } : {}),
		...(server.problem && SET_SOURCES.includes(ask.source ?? '') ? { problem: server.problem } : {}),
		...(at ? { at } : {})
	});
}
/** The category list (Manage categories), counted over every row as the server does. */
const categoryList = () => ({ categories: server.cats.map((c) => ({ ...c, count: server.rows.filter((r) => r.category === c.ref).length })), max: 100 });

// The rows of the list (not the places listed inside a row's Where used).
const rowsOf = (list: HTMLElement) => list.querySelectorAll(':scope > li');
const theList = () => screen.getByRole('list', { name: 'Icons' });
const card = (name: string) => screen.getByText(name, { selector: '.name' }).closest('li') as HTMLElement;
const usedOf = (row: HTMLElement) => row.querySelector('[data-used]')!.textContent;
const placeRows = (row: HTMLElement) => [...(row.querySelector('.places')?.querySelectorAll<HTMLElement>(':scope > li') ?? [])];
const placeText = (li: HTMLElement) => [li.querySelector('.row-name')?.textContent, li.querySelector('.path')?.textContent];
/** A row of the list, by its pointer. */
const pcard = (ref: string) => document.querySelector(`[data-picture-list] [data-picture-ref="${ref}"]`) as HTMLElement;
/** The pointers the list shows, in order. */
const keys = () => [...document.querySelectorAll('[data-picture-list] [data-picture-ref]')].map((e) => e.getAttribute('data-picture-ref'));
const opts = (sel: HTMLSelectElement) => [...sel.options].map((o) => o.textContent);
const search = (v: string) => fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: v } });
/** The last read of the list asked for these. */
const lastAsk = () => api.getPictureList.mock.calls.at(-1)?.[1] as Record<string, unknown>;

beforeEach(() => {
	navigated.cbs.length = 0;
	setUrl('http://localhost/settings/icons');
	vi.mocked(goto).mockClear();
	for (const f of Object.values(api)) f.mockReset();
	confirmMock.mockReset();
	server.rows = structuredClone(icons);
	server.cats = structuredClone(cats);
	server.sources = null;
	server.problem = '';
	api.getPictureList.mockImplementation(async (_kind: string, ask = {}) => answer(ask));
	api.getPictureCategories.mockImplementation(async () => categoryList());
	api.getPictureUsage.mockResolvedValue(structuredClone(usage));
	names.load.mockReset();
	names.load.mockResolvedValue({ suggest: ['mdi:one', 'mdi:two', 'mdi:plex', 'simple-icons:plex'], known: new Set() });
	confirmMock.mockResolvedValue(true);
	bundled.names = ['mdi:one', 'mdi:two'];
	try {
		localStorage.clear();
	} catch {
		/* none */
	}
});

/** THE Manage categories dialog (Task 96): opened by the button beside Upload icons; its list of your categories. */
async function openManager(): Promise<HTMLElement> {
	await screen.findByRole('list', { name: 'Icons' });
	// Found, not got: under a full run's load the row can render a moment after the list.
	await fireEvent.click(await within(await screen.findByRole('group', { name: 'Icon actions' })).findByRole('button', { name: 'Manage categories' }));
	const dlg = await screen.findByRole('dialog', { name: 'Icon categories' });
	return within(dlg).findByRole('list', { name: 'Your categories' });
}

/** The count in the list's pager place (shared/Pager). */
const pagerText = () => document.querySelector('[data-pager="pictures-icon-manage"]')?.textContent?.trim() ?? '';

describe('/settings/icons', () => {
	// Task 8.35: a dashboard has no icon of its own, so the intro names only what can use one.
	it('the intro names the tiles, folders and tabs that use an icon, never dashboards', async () => {
		const { container } = render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const lede = container.querySelector('p.lede')!.textContent!.replace(/\s+/g, ' ');
		expect(lede).toContain('Under each icon are the tiles, folders and tabs that use it, each with Locate');
		expect(lede).not.toContain('dashboards');
	});

	it('the largest-upload line links to Global settings in the same tab: no edit is open on this page (Task 123)', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const a = screen.getByTestId('upload-limit').querySelector('a')!;
		expect(a.getAttribute('href')).toBe('/settings/global#uploads');
		expect(a.hasAttribute('target')).toBe(false);
	});

	it('Source Yours lists only yours, names as text, with where each is used', async () => {
		render(Page);
		expect(screen.getByRole('heading', { name: 'Icons', level: 2 })).toBeTruthy();
		await screen.findByRole('list', { name: 'Icons' });
		await fireEvent.change(screen.getByLabelText('Source'), { target: { value: 'yours' } });
		await waitFor(() => expect(rowsOf(theList())).toHaveLength(2));
		expect(lastAsk()).toMatchObject({ source: 'yours' });
		const grid = theList();
		expect(grid.querySelector('b')).toBeNull();
		const a = card('Alpha <b>bold</b>');
		expect(usedOf(a)).toBe('used by 3 tiles');
		expect(a.textContent).toContain('Mine');
		expect(usedOf(card('Bravo'))).toBe('not used');
		expect(within(grid).queryByText('Docker')).toBeNull();
	});

	it('each icon is one row: name on one line with the full name in its tooltip, details, Edit… and Delete', async () => {
		const hash = '1ffe1c4db4cd19f95e650765d9b361fd';
		server.rows = [...structuredClone(icons), pictureRow('yours:9', hash)];
		render(Page);
		const list = await screen.findByRole('list', { name: 'Icons' });
		const row = list.querySelector('[data-picture-ref="yours:9"]') as HTMLElement;
		const name = row.querySelector('.name') as HTMLElement;
		// A hash name is shortened on screen; the full one is in the tooltip and the buttons' names.
		expect(name.textContent).toBe('1ffe1c4d…');
		expect(name.title).toBe(hash);
		// One line, cut with an ellipsis, never wrapped word by word. jsdom has no layout, so this reads the
		// page's own rule for the name; the real proof is the e2e (icons.spec.ts), which measures the height
		// of every name at 1024 and 1600 px and at Extra large.
		const src = readFileSync(resolve(process.cwd(), 'src/lib/components/shared/UsageGroup.svelte'), 'utf8');
		const rule = src.match(/\n\s*\.name \{([^}]*)\}/)?.[1] ?? '';
		expect(rule).toContain('white-space: nowrap');
		expect(rule).toContain('overflow: hidden');
		expect(rule).toContain('text-overflow: ellipsis');
		// The row's text column can shrink, so the ellipsis applies instead of the row overflowing.
		expect(src.match(/\n\s*\.meta \{([^}]*)\}/)?.[1]).toContain('min-width: 0');
		expect(within(row).getByRole('button', { name: `Edit ${hash}` }).textContent).toContain('Edit…');
		// One of yours: its Edit… is also where the picture is replaced (Task 6.1, R5-12).
		expect(within(row).getByRole('button', { name: `Edit ${hash}` }).title).toBe('Rename, move to another category, or replace the picture');
		// The whole name is reachable without a mouse: the name is a button that shows it wrapped.
		const nameBtn = within(row).getByRole('button', { name: hash });
		expect(nameBtn).toBe(name);
		expect(nameBtn.getAttribute('aria-expanded')).toBe('false');
		await fireEvent.click(nameBtn);
		expect(nameBtn.getAttribute('aria-expanded')).toBe('true');
		expect(nameBtn.textContent).toBe(hash);
		await fireEvent.click(nameBtn);
		expect(nameBtn.textContent).toBe('1ffe1c4d…');
		expect(within(row).getByRole('button', { name: `Delete ${hash}` }).textContent).toContain('Delete');
		// Each part starts with its dot (the first part's is hidden on screen: Task 32 C7).
		// An upload in Uploads: the category alone (no "Uploaded" tag repeating it, Task 46).
		expect([...row.querySelectorAll('.details > .part')].map((p) => p.textContent?.replace(/\s+/g, ' ').trim())).toEqual(['·Uploads', '·not used']);
		// A name that is not a hash is shown as it is.
		expect(card('Bravo').querySelector('.name')?.getAttribute('title')).toBe('Bravo');
	});

	it('Sort by: Most used and Not used first reorder the rows (the server orders; the page asks and shows its order)', async () => {
		server.rows = [structuredClone(alpha), structuredClone(bravo)];
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const order = () => Array.from(theList().querySelectorAll('.name')).map((n) => n.textContent);
		expect(order()).toEqual(['Alpha <b>bold</b>', 'Bravo']);
		await fireEvent.change(screen.getByLabelText('Sort by'), { target: { value: 'unused-first' } });
		await waitFor(() => expect(order()).toEqual(['Bravo', 'Alpha <b>bold</b>']));
		expect(lastAsk()).toMatchObject({ sort: 'unused-first' });
		await fireEvent.change(screen.getByLabelText('Sort by'), { target: { value: 'most-used' } });
		await waitFor(() => expect(order()).toEqual(['Alpha <b>bold</b>', 'Bravo']));
		expect(lastAsk()).toMatchObject({ sort: 'most-used' });
	});

	it('Sort by gains Best match while a search is typed and starts on it; without a search it goes (R3.4 fifth-builder ruling a)', async () => {
		server.rows = [structuredClone(alpha), structuredClone(bravo)];
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const sortBy = () => screen.getByLabelText('Sort by') as HTMLSelectElement;
		const choices = () => [...sortBy().options].map((o) => o.textContent);
		expect(choices()).toEqual(['Name', 'Most used', 'Not used first']);
		expect(sortBy().value).toBe('name');
		await fireEvent.change(sortBy(), { target: { value: 'most-used' } });
		await search('brav');
		await waitFor(() => expect(lastAsk()).toMatchObject({ q: 'brav', sort: 'best' }));
		expect(choices()).toEqual(['Best match', 'Name', 'Most used', 'Not used first']);
		expect(sortBy().value).toBe('best');
		// Another order may be chosen while searching, and typing on keeps it.
		await fireEvent.change(sortBy(), { target: { value: 'name' } });
		await search('bra');
		await waitFor(() => expect(lastAsk()).toMatchObject({ q: 'bra', sort: 'name' }));
		await fireEvent.change(sortBy(), { target: { value: 'best' } });
		// The search emptied: Best match goes, and the list is in Name order again.
		await search('');
		await waitFor(() => expect(lastAsk()).toMatchObject({ q: '', sort: 'name' }));
		expect(choices()).toEqual(['Name', 'Most used', 'Not used first']);
		expect(sortBy().value).toBe('name');
	});

	it('every tile that uses an icon is listed under it, always: its icon, name in bold, path, then Locate and Edit…', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const a = card('Alpha <b>bold</b>');
		expect(a.querySelector('details')).toBeNull();
		const places = within(a).getByRole('list', { name: 'Where Alpha <b>bold</b> is used' });
		const rows = [...places.querySelectorAll<HTMLElement>(':scope > li')];
		expect(rows.map(placeText)).toEqual([
			['Plex', 'Home › Main'],
			['Emby', 'Media › Tab'],
			['Jelly', 'Home › Main › Box']
		]);
		// The tile's own picture (the icon itself), like a Duplicates row.
		expect(rows[0].querySelector('.row-pic img')?.getAttribute('src')).toBe('/pictures/1.png');
		// The reports' Locate and Edit…, but not Open address or Delete (those are the reports').
		for (const r of rows) {
			expect(within(r).getAllByRole('button').map((b) => b.textContent?.trim())).toEqual(['Locate', 'Edit…']);
		}
		await fireEvent.click(within(rows[2]).getByRole('button', { name: 'Locate Jelly' }));
		expect(showOnDashboard).toHaveBeenLastCalledWith({
			kind: 'tile', id: 't2', name: 'Jelly', dashboardId: 'd1', dashboardPath: '/home', dashboardName: 'Home', tabId: 'tab1', folderIds: ['f1']
		});
	});

	it("a tile's Edit… opens the tile dialog with no Delete; a tile gone since reads where icons are used again", async () => {
		config.set({
			format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
			dashboards: [{
				id: 'd1', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 4, icons: [{ ref: 'yours:1', address: '/pictures/1.png' }],
				tabs: [{ id: 'tab1', name: 'Main', stopsStatusChecks: false, items: [
					{ id: 't1', kind: 'link', name: 'Plex', link: { url: 'http://plex.example.lan', statusCheck: false }, icon: 'yours:1', placement: { x: 0, y: 0 } }
				] }]
			}]
		} as never);
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const [plex, emby] = placeRows(card('Alpha <b>bold</b>'));
		await fireEvent.click(within(plex).getByRole('button', { name: 'Edit Plex' }));
		const dlg = await screen.findByRole('dialog');
		expect(within(dlg).queryByRole('button', { name: /^Delete/ })).toBeNull();
		await fireEvent.click(within(dlg).getByRole('button', { name: /Cancel/ }));
		// Emby's dashboard isn't in the stored dashboards: the row says so and the usage is read again.
		const before = api.getPictureUsage.mock.calls.length;
		await fireEvent.click(within(emby).getByRole('button', { name: 'Edit Emby' }));
		await waitFor(() => expect(api.getPictureUsage.mock.calls.length).toBe(before + 1));
		config.set(null);
	});

	/** Home › Main holds Plex, using Alpha's picture; the Edit… dialog changes it to mdi:one and saves. */
	async function changePlexIcon() {
		config.set({
			format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
			dashboards: [{
				id: 'd1', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 4, icons: [{ ref: 'yours:1', address: '/pictures/1.png' }],
				tabs: [{ id: 'tab1', name: 'Main', stopsStatusChecks: false, items: [
					{ id: 't1', kind: 'link', name: 'Plex', link: { url: 'http://plex.example.lan', statusCheck: false }, icon: 'yours:1', size: 'small', placement: { x: 0, y: 0 } }
				] }]
			}]
		} as never);
		api.saveDashboard.mockImplementation(async (_id: string, d: object, rev: number) => ({
			revision: rev + 1,
			layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...d, revision: rev + 1 }] }
		}));
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const [plex] = placeRows(card('Alpha <b>bold</b>'));
		await fireEvent.click(within(plex).getByRole('button', { name: 'Edit Plex' }));
		const dlg = await screen.findByRole('dialog');
		await fireEvent.click(within(dlg).getByRole('button', { name: /Edit icon/ }));
		const iconDlg = await screen.findByRole('dialog', { name: /icon/i });
		const field = within(iconDlg).getByRole('combobox', { name: /Icon name/ });
		await fireEvent.input(field, { target: { value: 'mdi:one' } });
		await fireEvent.blur(field);
		// The icon dialog's Save keeps its change (its × would throw it away: tenet 5).
		await fireEvent.click(within(iconDlg).getByRole('button', { name: 'Save' }));
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.saveDashboard).toHaveBeenCalledTimes(1));
		const sent = api.saveDashboard.mock.calls[0][1] as { tabs: { items: { icon?: string }[] }[] };
		expect(sent.tabs[0].items[0]).toMatchObject({ icon: 'mdi:one' });
		expect(sent.tabs[0].items[0]).not.toHaveProperty('iconUrl');
		return plex;
	}

	it("a tile's Edit… that changes its icon reads where icons are used again, and the tile moves to its new icon", async () => {
		const placesOfAlpha = usage.uses[0].places;
		const after = pictureUsage({ 'yours:1': placesOfAlpha.slice(1), 'mdi:one': [placesOfAlpha[0]] });
		api.getPictureUsage.mockResolvedValueOnce(structuredClone(usage)).mockResolvedValue(after);
		await changePlexIcon();
		await waitFor(() => expect(placeRows(card('Alpha <b>bold</b>')).map(placeText)).toEqual([['Emby', 'Media › Tab'], ['Jelly', 'Home › Main › Box']]));
		expect(usedOf(card('Alpha <b>bold</b>'))).toBe('used by 2 tiles');
		const one = pcard('mdi:one');
		await waitFor(() => expect(placeRows(one).map(placeText)).toEqual([['Plex', 'Home › Main']]));
		config.set(null);
	});

	it('a failed re-read after a saved Edit… is said on the row and in a toast, and every heading is marked out of date', async () => {
		const { toast } = await import('#lib/stores/toast.ts');
		const spy = vi.spyOn(toast, 'error');
		api.getPictureUsage.mockResolvedValueOnce(structuredClone(usage)).mockRejectedValue(new Error('timed out'));
		const plex = await changePlexIcon();
		await waitFor(() => expect(plex.querySelector('[data-row-note]')?.textContent).toContain("The list couldn't be brought up to date: timed out"));
		expect(spy).toHaveBeenCalledWith(expect.stringContaining("The list couldn't be brought up to date"));
		expect(usedOf(card('Alpha <b>bold</b>'))).toBe('used by 3 tiles (may be out of date)');
		expect(screen.getAllByRole('alert').map((a) => a.textContent).join(' ')).toContain("Couldn't work out where the icons are used: timed out");
		spy.mockRestore();
		config.set(null);
	});

	it('a folder, tab or dashboard that uses an icon says what it is, with Locate only', async () => {
		api.getPictureUsage.mockResolvedValue(
			pictureUsage({
				...Object.fromEntries(usage.uses.map((u) => [u.ref, u.places])),
				'yours:2': [
					{ kind: 'folder', id: 'f9', name: 'Media', dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home', tabId: 'tab1', tab: 'Main' },
					{ kind: 'tab', id: 'tab1', name: 'Main', dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home', tabId: 'tab1', tab: 'Main' },
					{ kind: 'dashboard', id: 'd1', name: 'Home', dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home' }
				]
			})
		);
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const b = card('Bravo');
		expect(usedOf(b)).toBe('used by 1 folder, 1 tab and 1 dashboard');
		const rows = placeRows(b);
		expect(rows.map(placeText)).toEqual([
			['Media', 'Folder on Home › Main'],
			['Main', 'Tab on Home'],
			['Home', 'Dashboard']
		]);
		for (const r of rows) expect(within(r).getAllByRole('button').map((x) => x.textContent?.trim())).toEqual(['Locate']);
		// Their kind's symbol, not the icon itself (only a tile shows its own picture).
		for (const r of rows) expect(r.querySelector('.row-pic img')).toBeNull();
		await fireEvent.click(within(rows[0]).getByRole('button', { name: 'Locate Media' }));
		expect(showOnDashboard).toHaveBeenLastCalledWith(expect.objectContaining({ kind: 'folder', id: 'f9', folderIds: ['f9'], tabId: 'tab1'  }));
		await fireEvent.click(within(rows[2]).getByRole('button', { name: 'Locate Home' }));
		expect(goto).toHaveBeenLastCalledWith('/home');
	});

	it('more than 5 places: the first 5, then "Show all n"; "Show fewer" folds back', async () => {
		api.getPictureUsage.mockResolvedValue(
			pictureUsage({
				'yours:1': Array.from({ length: 12 }, (_, i) => ({
					kind: 'tile', id: `t${i}`, name: `Tile ${i}`, dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home', tabId: 'tab1', tab: 'Main'
				}))
			})
		);
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const a = card('Alpha <b>bold</b>');
		expect(placeRows(a)).toHaveLength(5);
		const more = within(a).getByRole('button', { name: 'Show all 12' });
		await fireEvent.click(more);
		expect(placeRows(a)).toHaveLength(12);
		expect(more.getAttribute('aria-expanded')).toBe('true');
		await fireEvent.click(within(a).getByRole('button', { name: 'Show fewer' }));
		expect(placeRows(a)).toHaveLength(5);
	});

	it('search is sent to the server, which narrows the list; it says when nothing matches', async () => {
		server.rows = [structuredClone(alpha), structuredClone(bravo)];
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		await search('brav');
		await waitFor(() => expect(rowsOf(theList())).toHaveLength(1));
		expect(lastAsk()).toMatchObject({ q: 'brav' });
		expect(screen.queryByText(/^Showing/)).toBeNull(); // no count line under a short list; "Found n of m" says it
		await search('zzz');
		// No match (Task 67): "Nothing matches …" in the one list, with Clear search, which empties the search.
		await waitFor(() => expect(screen.getAllByText('Nothing matches "zzz".')).toHaveLength(1));
		await fireEvent.click(screen.getAllByRole('button', { name: 'Clear search' })[0]);
		expect((screen.getByRole('searchbox', { name: 'Search' }) as HTMLInputElement).value).toBe('');
		await waitFor(() => expect(rowsOf(theList())).toHaveLength(2));
	});

	it('a failed load is a visible error, never "no icons"', async () => {
		api.getPictureList.mockRejectedValue(new Error('HOPS hit an error'));
		render(Page);
		const alert = await screen.findByRole('alert');
		expect(alert.textContent).toContain("Couldn't load the icons: HOPS hit an error");
		expect(screen.queryByText(/No icons of your own yet/)).toBeNull();
	});

	it('a failed usage check is visible and icons say "where used: unknown", never "not used", with no list', async () => {
		api.getPictureUsage.mockRejectedValue(new Error('layout unreadable'));
		render(Page);
		const alert = await screen.findByRole('alert');
		expect(alert.textContent).toContain("Couldn't work out where the icons are used: layout unreadable");
		await screen.findByRole('list', { name: 'Icons' });
		expect(usedOf(card('Bravo'))).toBe('where used: unknown');
		expect(usedOf(card('Alpha <b>bold</b>'))).toBe('where used: unknown');
		expect(card('Alpha <b>bold</b>').querySelector('.places')).toBeNull();
		expect(screen.getByRole('list', { name: 'Icons' }).textContent).not.toMatch(/not used/i);
	});

	it('deleting an unused icon asks once, then deletes without clearing any place', async () => {
		api.deletePicture.mockResolvedValue({ message: 'Deleted "Bravo".', changed: 0 });
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Bravo' }));
		await waitFor(() => expect(api.deletePicture).toHaveBeenCalledWith('icon', 'yours:2', { clear: false }));
		expect(confirmMock.mock.calls[0][0].message).toBe("No dashboard, tab, folder or tile uses it. This can't be undone.");
	});

	it("a delete whose file couldn't be removed is said as a warning, not a plain success (R3.4 review S2)", async () => {
		const { toast } = await import('#lib/stores/toast.ts');
		const warn = vi.spyOn(toast, 'warning');
		const ok = vi.spyOn(toast, 'success');
		const message = 'The icon was deleted. But its file couldn\'t be removed: HOPS isn\'t allowed to change its pictures folder.';
		api.deletePicture.mockResolvedValue({ message, changed: 0, fileKept: true });
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Bravo' }));
		await waitFor(() => expect(warn).toHaveBeenCalledWith(message));
		expect(ok).not.toHaveBeenCalled();
	});

	it('deleting an icon in use lists the places first; Delete anyway clears it from them', async () => {
		api.deletePicture.mockResolvedValue({ message: 'Deleted "Alpha <b>bold</b>".', changed: 3 });
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Alpha <b>bold</b>' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		const places = within(dlg).getByRole('list', { name: 'Where it is used' });
		expect(within(places).getAllByRole('listitem').map((l) => l.querySelector('.where')!.textContent)).toEqual([
			'Tile "Plex" on "Home › Main"',
			'Tile "Emby" on "Media › Tab"',
			'Tile "Jelly" on "Home › Main", in folder "Box"'
		]);
		// Each place has Locate, as a background picture's places do (C1: one in-use question).
		expect(within(places).getAllByRole('button', { name: 'Locate' })).toHaveLength(3);
		expect(dlg.textContent).toContain("If you delete it: tiles that use it show HOPS's plain icon, and anything else has no icon, until you choose another one.");
		expect(within(dlg).getByRole('button', { name: 'Cancel' }).closest('.modal-footer')).toBeTruthy();
		expect(api.deletePicture).not.toHaveBeenCalled();
		expect(confirmMock).not.toHaveBeenCalled();
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Delete anyway' }));
		await waitFor(() => expect(api.deletePicture).toHaveBeenCalledWith('icon', 'yours:1', { clear: true }));
	});

	it('an icon a detector category or detector shows is in use too; Locate opens Settings › Discovery › Detectors (Task 80 C6)', async () => {
		api.deletePicture.mockRejectedValue(
			new PictureInUseError('in use', [
				{ kind: 'detector-category', id: 'lab', name: 'Lab', dashboard: '', dashboardId: '' },
				{ kind: 'detector', id: 'user/lab-app', name: 'Lab app', dashboard: '', dashboardId: '' }
			])
		);
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Bravo' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		const places = within(dlg).getByRole('list', { name: 'Where it is used' });
		expect(within(places).getAllByRole('listitem').map((l) => l.querySelector('.where')!.textContent)).toEqual([
			'Detector category "Lab" in Settings › Discovery › Detectors',
			'Detector "Lab app" in Settings › Discovery › Detectors'
		]);
		await fireEvent.click(within(places).getAllByRole('button', { name: 'Locate' })[0]);
		expect(goto).toHaveBeenLastCalledWith('/settings/discovery/detectors?manage=categories&category=lab');
		// Locate closes the question (Task 87 fix round 1); asked again for the next place.
		await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Delete ".*"\?$/ })).toBeNull());
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Bravo' }));
		const dlg2 = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		await fireEvent.click(within(within(dlg2).getByRole('list', { name: 'Where it is used' })).getAllByRole('button', { name: 'Locate' })[1]);
		expect(goto).toHaveBeenLastCalledWith('/settings/discovery/detectors');
	});

	it('added, but the icon list couldn’t be reloaded: said as such, never "Couldn’t add" (Task 85 fix round 1)', async () => {
		api.addPictureCategory.mockResolvedValue('yours:12');
		render(Page);
		await openManager();
		api.getPictureCategories.mockRejectedValue(new Error('the server is busy'));
		const form = document.querySelector('[data-category-add-form]') as HTMLElement;
		await fireEvent.input(within(form).getByLabelText('New category name'), { target: { value: 'Pets' } });
		await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
		const err = await within(form).findByTestId('category-reload-error');
		expect(err.textContent).toBe(`Added "Pets", but the list couldn't be reloaded: the server is busy. Reload the page to see it.`);
		expect(form.textContent).not.toContain("Couldn't add");
		expect(screen.queryByRole('dialog', { name: /^Edit category: / })).toBeNull();
	});

	// A delete or a save HOPS did is never called one it didn't when only the list's re-read failed (as Add, above).
	/** Every toast shown from here on, in order. */
	function toastsSaid(): string[] {
		const said: string[] = [];
		toast.clear();
		onTestFinished(toast.subscribe((l) => l.forEach((t) => { if (!said.includes(t.message)) said.push(t.message); })));
		return said;
	}
	const NOT_RELOADED = "but the list couldn't be reloaded: HOPS couldn't be reached. Reload the page to see the list as it is now.";

	it('deleted, but the category list couldn’t be reloaded: one message, never "Couldn’t delete"', async () => {
		api.deletePictureCategory.mockResolvedValue({ moved: 0 });
		render(Page);
		await openManager();
		const said = toastsSaid();
		api.getPictureCategories.mockRejectedValue(new HopsUnreachableError());
		await fireEvent.click(screen.getByRole('button', { name: 'Delete category Spare' }));
		await waitFor(() => expect(said).toEqual([`Deleted "Spare", ${NOT_RELOADED}`]));
	});

	it('saved, but the category list couldn’t be reloaded: the dialog closes and says so, never "Couldn’t save"', async () => {
		api.editPictureCategory.mockResolvedValue(undefined);
		render(Page);
		await openManager();
		const said = toastsSaid();
		api.getPictureCategories.mockRejectedValue(new HopsUnreachableError());
		await fireEvent.click(screen.getByRole('button', { name: 'Edit category Spare' }));
		const dlg = await screen.findByRole('dialog', { name: /^Edit category: / });
		await fireEvent.input(within(dlg).getByLabelText('Name'), { target: { value: 'Extra' } });
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(said.join(' ') + document.body.textContent).toMatch(/list couldn't be reloaded|Couldn't save/));
		expect(document.body.textContent).not.toContain("Couldn't save");
		expect(said).toEqual([`Saved "Extra", ${NOT_RELOADED}`]);
		expect(screen.queryByRole('dialog', { name: /^Edit category: / })).toBeNull();
	});

	it('a changed icon is sent: Add a category (addPictureCategory, no icon) and Edit… (editPictureCategory) (Task 82 fix round 1, Task 85)', async () => {
		api.addPictureCategory.mockResolvedValue('yours:12');
		api.editPictureCategory.mockResolvedValue(undefined);
		render(Page);
		await openManager();
		const form = document.querySelector('[data-category-add-form]') as HTMLElement;
		await fireEvent.input(within(form).getByLabelText('New category name'), { target: { value: 'Pets' } });
		await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
		// A new category starts with no icon: none is sent.
		await waitFor(() => expect(api.addPictureCategory).toHaveBeenCalledWith('icon', { name: 'Pets' }));
		// The added category isn't in this test's reloaded list: a visible error, never silence (Task 85).
		expect((await screen.findByTestId('category-added-missing')).textContent).toContain('"Pets" was added');

		await fireEvent.click(screen.getByRole('button', { name: 'Edit category Spare' }));
		const editDlg = await screen.findByRole('dialog', { name: /^Edit category: / });
		await fireEvent.click(within(editDlg).getByRole('button', { name: /Choose an icon/ }));
		const editor = await screen.findByRole('dialog', { name: 'Icon for icon category "Spare"' });
		await fireEvent.input(within(editor).getByRole('combobox'), { target: { value: 'mdi:one' } });
		await fireEvent.click(within(editor).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Icon for icon category "Spare"' })).toBeNull());
		await fireEvent.click(within(editDlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.editPictureCategory).toHaveBeenCalledWith('icon', 'yours:11', { icon: 'mdi:one' }));
	});

	it('an icon an icon category or background category shows is in use too, with Locate to its Settings page (Task 82)', async () => {
		api.deletePicture.mockRejectedValue(
			new PictureInUseError('in use', [
				{ kind: 'icon-category', id: 'yours:5', name: 'Pets', dashboard: '', dashboardId: '' },
				{ kind: 'background-category', id: 'yours:6', name: 'Holidays', dashboard: '', dashboardId: '' }
			])
		);
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Bravo' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		const places = within(dlg).getByRole('list', { name: 'Where it is used' });
		expect(within(places).getAllByRole('listitem').map((l) => l.querySelector('.where')!.textContent)).toEqual([
			'Icon category "Pets" in Settings › Icons',
			'Background category "Holidays" in Settings › Backgrounds'
		]);
		await fireEvent.click(within(places).getAllByRole('button', { name: 'Locate' })[0]);
		expect(goto).toHaveBeenLastCalledWith('/settings/icons?manage=categories&category=yours%3A5');
		// Locate closes the question, even for a place on this same page (Task 87 fix round 1, I1).
		await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Delete ".*"\?$/ })).toBeNull());
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Bravo' }));
		const dlg2 = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		await fireEvent.click(within(within(dlg2).getByRole('list', { name: 'Where it is used' })).getAllByRole('button', { name: 'Locate' })[1]);
		expect(goto).toHaveBeenLastCalledWith('/settings/backgrounds?manage=categories&category=yours%3A6');
	});

	it('an icon put in use since the page loaded shows the server’s list instead of deleting', async () => {
		api.deletePicture.mockRejectedValueOnce(
			new PictureInUseError('in use', [{ kind: 'folder', name: 'New', dashboard: 'Home', dashboardId: 'd1', tab: 'Main' }])
		);
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Bravo' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		expect(dlg.textContent).toContain('Folder "New" on "Home › Main"');
		expect(dlg.textContent).toContain('since this list was read');
	});

	it('a failed delete is a visible error', async () => {
		api.deletePicture.mockRejectedValue(new Error('disk full'));
		const { toast } = await import('#lib/stores/toast.ts');
		const spy = vi.spyOn(toast, 'error');
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Bravo' }));
		await waitFor(() => expect(spy).toHaveBeenCalledWith(`Couldn't delete "Bravo": disk full`));
	});

	it('has no category choice for uploads (Task 95: every upload goes into Uploads), and says where uploads go and how to move one', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		// The Icon actions row is Upload icons, From address and Manage categories: no drop-down.
		expect(within(screen.getByRole('group', { name: 'Icon actions' })).queryByRole('combobox')).toBeNull();
		expect(document.getElementById('icons-upload-into')).toBeNull();
		// The one list's name (no "Your icons" section any more: one mixed list).
		// On this page itself, it never says to open this page (Task 5.A8c, U12).
		expect(screen.getByTestId('upload-hint').textContent).toBe('Uploads go into Uploads. To move one, use its Edit…');
		expect(screen.getByTestId('upload-hint').textContent).toBe(uploadsHint('Icons', true));
		expect(screen.getAllByText(PICTURE_RIGHTS_HINT)).toHaveLength(1);
		expect(screen.getByTestId('picture-rights-hint').textContent).toBe(PICTURE_RIGHTS_HINT);
	});

	it('uploads several files into Uploads and reports each one', async () => {
		api.uploadPicture.mockImplementation(async (_kind: string, f: File) => {
			if (f.name === 'broken.png') throw new Error("This picture can't be used: HOPS couldn't read it as a picture.");
			return { entry: { ref: 'yours:20', name: f.name.replace(/\.png$/, ''), address: '/pictures/20.png' }, reused: false };
		});
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		// The Category filter on another category doesn't change where an upload goes.
		await fireEvent.change(screen.getByLabelText('Category'), { target: { value: 'yours:10' } });
		await waitFor(() => expect(lastAsk()).toMatchObject({ category: 'yours:10' }));
		const reads = api.getPictureList.mock.calls.length;
		const files = [
			new File(['a'], 'one.png', { type: 'image/png' }),
			new File(['b'], 'broken.png', { type: 'image/png' }),
			new File(['c'], 'notes.txt', { type: 'text/plain' })
		];
		const input = screen.getByLabelText('Choose icon images to upload') as HTMLInputElement;
		Object.defineProperty(input, 'files', { value: files, configurable: true });
		await fireEvent.change(input);
		await waitFor(() => expect(screen.getByText("Uploaded 1 icon; couldn't upload 2.")).toBeTruthy());
		expect(api.uploadPicture).toHaveBeenCalledTimes(2);
		// No category is sent: the server keeps every upload in Uploads, named after its file.
		expect(api.uploadPicture.mock.calls[0]).toEqual(['icon', files[0], { tileName: '' }]);
		const box = screen.getByText("Uploaded 1 icon; couldn't upload 2.").closest('div') as HTMLElement;
		expect(box.getAttribute('role')).toBe('alert');
		expect(box.textContent).toContain("broken.png: not uploaded: This picture can't be used: HOPS couldn't read it as a picture.");
		expect(box.textContent).toContain('notes.txt: not uploaded: Not an image');
		// The list is read again after a successful upload.
		await waitFor(() => expect(api.getPictureList.mock.calls.length).toBeGreaterThan(reads));
	});

	it('an upload that lands on another page, or behind a search, is shown: the search clears, its page opens, it is marked', async () => {
		const many = Array.from({ length: 60 }, (_, i) => pictureRow(`yours:${100 + i}`, `Icon ${String(i).padStart(2, '0')}`, { category: 'yours:10', categoryName: 'Mine' }));
		server.rows = structuredClone(many);
		api.uploadPicture.mockImplementation(async () => {
			const zulu = pictureRow('yours:200', 'Zulu', { category: 'yours:10', categoryName: 'Mine' });
			server.rows = [...structuredClone(many), zulu];
			return { entry: zulu.entry, reused: false };
		});
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const searchBox = screen.getByRole('searchbox', { name: 'Search' }) as HTMLInputElement;
		await search('Icon 0');
		await waitFor(() => expect(rowsOf(theList())).toHaveLength(10));
		const input = screen.getByLabelText('Choose icon images to upload') as HTMLInputElement;
		Object.defineProperty(input, 'files', { value: [new File(['a'], 'zulu.png', { type: 'image/png' })], configurable: true });
		await fireEvent.change(input);
		const row = await waitFor(() => {
			const el = pcard('yours:200');
			expect(el).toBeTruthy();
			return el;
		});
		expect(searchBox.value).toBe('');
		expect(screen.getByRole('navigation', { name: 'Icons pages' }).textContent).toContain('Page 2 of 2');
		await waitFor(() => expect(row.getAttribute('data-copy-hit')).toMatch(/^(pulse|still)$/));
	});

	it('an upload the Source or Category hides is never lost: the note says where it is, and Show clears them and marks it', async () => {
		const zulu = pictureRow('yours:200', 'Zulu');
		api.uploadPicture.mockImplementation(async () => {
			server.rows = [...server.rows, structuredClone(zulu)];
			return { entry: zulu.entry, reused: false };
		});
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		await fireEvent.change(screen.getByLabelText('Category'), { target: { value: 'containers' } });
		await waitFor(() => expect(lastAsk()).toMatchObject({ category: 'containers' }));
		const input = screen.getByLabelText('Choose icon images to upload') as HTMLInputElement;
		Object.defineProperty(input, 'files', { value: [new File(['z'], 'zulu.png', { type: 'image/png' })], configurable: true });
		await fireEvent.change(input);
		const note = await screen.findByTestId('picture-elsewhere');
		expect(note.textContent).toContain('The filters chosen here hide "Zulu". It is in Uploads.');
		expect(lastAsk()).toMatchObject({ category: 'containers', at: 'yours:200' });
		expect(pcard('yours:200')).toBeNull();
		await fireEvent.click(within(note).getByRole('button', { name: 'Show Zulu' }));
		const row = await waitFor(() => {
			const el = pcard('yours:200');
			expect(el).toBeTruthy();
			return el;
		});
		expect((screen.getByLabelText('Category') as HTMLSelectElement).value).toBe('');
		await waitFor(() => expect(row.getAttribute('data-copy-hit')).toMatch(/^(pulse|still)$/));
		expect(screen.queryByTestId('picture-elsewhere')).toBeNull();
	});

	it('an upload the list can no longer find is said, never dropped silently', async () => {
		api.uploadPicture.mockResolvedValue({ entry: { ref: 'yours:300', name: 'Gone', address: '/pictures/300.png' }, reused: false });
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const input = screen.getByLabelText('Choose icon images to upload') as HTMLInputElement;
		Object.defineProperty(input, 'files', { value: [new File(['g'], 'gone.png', { type: 'image/png' })], configurable: true });
		await fireEvent.change(input);
		const note = await screen.findByTestId('picture-elsewhere');
		expect(note.textContent?.trim()).toBe('Couldn\'t show "Gone" in the list: HOPS didn\'t find it there. Reload the page to read the list again.');
		expect(within(note).queryByRole('button')).toBeNull();
	});

	it('Clear search puts focus back in the Search box', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const searchBox = screen.getByRole('searchbox', { name: 'Search' }) as HTMLInputElement;
		await search('zzz');
		await fireEvent.click(await screen.findByRole('button', { name: 'Clear search' }));
		await waitFor(() => expect(document.activeElement).toBe(searchBox));
	});

	it('rename and recategorise save the name and the category', async () => {
		api.editPicture.mockResolvedValue(undefined);
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit Bravo' }));
		const dlg = await screen.findByRole('dialog', { name: /Edit icon/ });
		await fireEvent.input(within(dlg).getByLabelText('Name'), { target: { value: '  Bravo 2 ' } });
		await fireEvent.change(within(dlg).getByLabelText('Category'), { target: { value: 'yours:11' } });
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.editPicture).toHaveBeenCalledWith('icon', 'yours:2', { name: 'Bravo 2', category: 'yours:11', categoryName: 'Spare' }));
	});

	it('an empty name is refused before saving', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit Bravo' }));
		const dlg = await screen.findByRole('dialog', { name: /Edit icon/ });
		await fireEvent.input(within(dlg).getByLabelText('Name'), { target: { value: '   ' } });
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		expect(within(dlg).getByRole('alert').textContent).toMatch(/can't be empty/);
		expect(api.editPicture).not.toHaveBeenCalled();
	});

	it('categories: counts, add, rename, and delete with reassignment', async () => {
		api.addPictureCategory.mockResolvedValue('yours:12');
		api.editPictureCategory.mockResolvedValue(undefined);
		api.deletePictureCategory.mockResolvedValue({ moved: 1 });
		render(Page);
		const list = await openManager();
		const rows = within(list).getAllByRole('listitem');
		expect(rows.map((r) => r.querySelector('.cat-name')?.textContent)).toEqual(['Mine', 'Spare']);
		expect(rows[0].textContent).toContain('1 icon');
		expect(rows[1].textContent).toContain('0 icons');

		await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: 'Fresh' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
		await waitFor(() => expect(api.addPictureCategory).toHaveBeenCalled());
		// A category's icon is optional (Task 87): a new one starts with no icon (none is sent).
		expect(api.addPictureCategory.mock.calls[0]).toEqual(['icon', { name: 'Fresh' }]);

		// Edit… opens the one Edit category dialog: Name and Icon, Cancel and Save.
		await fireEvent.click(screen.getByRole('button', { name: 'Edit category Spare' }));
		const editDlg = await screen.findByRole('dialog', { name: /^Edit category: / });
		expect(within(editDlg).getByText('Icon')).toBeTruthy();
		await fireEvent.input(within(editDlg).getByLabelText('Name'), { target: { value: 'Extra' } });
		await fireEvent.click(within(editDlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.editPictureCategory).toHaveBeenCalledWith('icon', 'yours:11', { name: 'Extra' }));

		await fireEvent.click(screen.getByRole('button', { name: 'Delete category Mine' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		expect(dlg.textContent).toContain('"Mine" has 1 icon');
		await fireEvent.change(within(dlg).getByLabelText('Move its icons to'), { target: { value: 'yours:11' } });
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Move icons and delete' }));
		await waitFor(() => expect(api.deletePictureCategory).toHaveBeenCalledWith('icon', 'yours:10', 'yours:11'));
	});

	it('an empty category is deleted after a plain confirmation; a duplicate name is refused', async () => {
		api.deletePictureCategory.mockResolvedValue({ moved: 0 });
		render(Page);
		await openManager();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete category Spare' }));
		await waitFor(() => expect(api.deletePictureCategory).toHaveBeenCalledWith('icon', 'yours:11', ''));
		await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: 'containers' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
		expect((await screen.findByText(/There is already a category called "containers"/)).getAttribute('role')).toBe('alert');
		expect(api.addPictureCategory).not.toHaveBeenCalled();
	});

	it('a category that gained icons since loading asks where they go', async () => {
		const { deletePictureCategory } = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
		api.deletePictureCategory.mockImplementationOnce(deletePictureCategory);
		render(Page);
		await openManager();
		hopsRefusesCategoryDelete(4, '4 icons');
		try {
			await fireEvent.click(screen.getByRole('button', { name: 'Delete category Spare' }));
			const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
			expect(dlg.textContent).toContain('"Spare" has 4 icons');
		} finally {
			vi.unstubAllGlobals();
		}
	});

	it('uploads go to the built-in Uploads category (no category is sent: the server puts every upload there)', async () => {
		api.uploadPicture.mockResolvedValue({ entry: { ref: 'yours:20', name: 'one', address: '/pictures/20.png' }, reused: false });
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const input = screen.getByLabelText('Choose icon images to upload') as HTMLInputElement;
		const f = new File(['a'], 'one.png', { type: 'image/png' });
		Object.defineProperty(input, 'files', { value: [f], configurable: true });
		await fireEvent.change(input);
		await waitFor(() => expect(api.uploadPicture).toHaveBeenCalled());
		expect(api.uploadPicture.mock.calls[0]).toEqual(['icon', f, { tileName: '' }]);
	});

	it('deleting a category offers Uploads for its icons first', async () => {
		render(Page);
		await openManager();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete category Mine' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		expect((within(dlg).getByLabelText('Move its icons to') as HTMLSelectElement).value).toBe('uploads');
	});

	// A33-12: a whole message in brackets, with a second full stop after it.
	it("HOPS can't be reached: the counts give only that as the reason, once, in brackets", async () => {
		api.getPictureList.mockRejectedValue(new HopsUnreachableError());
		render(Page);
		await waitFor(() => expect(document.querySelector('.offline-note')?.textContent?.trim()).toBe(
			"The built-in icons and your own icons are all kept inside HOPS, so they always show, with or without the internet, but the built-in icons couldn't be counted (HOPS couldn't be reached)."
		));
	});

	it('a failed usage refresh marks every "where used" as possibly out of date', async () => {
		api.getPictureUsage.mockResolvedValueOnce(structuredClone(usage)).mockRejectedValueOnce(new Error('timed out'));
		const charlie = pictureRow('yours:3', 'Charlie');
		api.uploadPicture.mockImplementation(async () => {
			server.rows = [...server.rows, structuredClone(charlie)];
			return { entry: charlie.entry, reused: false };
		});
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		expect(usedOf(card('Bravo'))).toBe('not used');
		// An upload reloads the icons and the usage; the usage refresh fails.
		const input = screen.getByLabelText('Choose icon images to upload') as HTMLInputElement;
		Object.defineProperty(input, 'files', { value: [new File(['c'], 'Charlie.png', { type: 'image/png' })], configurable: true });
		await fireEvent.change(input);
		const alert = await screen.findByText(/Couldn't work out where the icons are used: timed out/);
		expect(alert.textContent).toContain('may be out of date');
		await waitFor(() => expect(usedOf(card('Bravo'))).toBe('not used (may be out of date)'));
		expect(usedOf(card('Alpha <b>bold</b>'))).toBe('used by 3 tiles (may be out of date)');
		// The new icon was never checked: unknown, not "not used".
		expect(usedOf(card('Charlie'))).toBe('where used: unknown');
	});

	// Owner finding (2026-12-09): "Working with no internet" sounded as if something were wrong with the internet; the
	// section says the icons are all inside HOPS.
	it('the "All icons are inside HOPS" note counts every built-in set; the page never says "Working with no internet"', async () => {
		server.sources = [
			{ key: '', label: 'All', count: 2069 },
			{ key: 'yours', label: 'Yours', count: 2 },
			{ key: 'builtin', label: 'All built-in', count: 2067 },
			{ key: 'app', label: 'Dashboard Icons', count: 3 },
			{ key: 'mdi', label: 'Material Design', count: 3 },
			{ key: 'simple-icons', label: 'Simple Icons', count: 1 },
			{ key: 'font-awesome', label: 'Font Awesome', count: 2060 },
			{ key: 'iconoir', label: 'Iconoir', count: 1671 }
		];
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const link = screen.getByRole('link', { name: 'Settings › Global settings › Uploads' });
		expect(link.getAttribute('href')).toBe('/settings/global#uploads');
		const note = () => document.querySelector('.offline-note')?.textContent?.replace(/\s+/g, ' ');
		await waitFor(() =>
			expect(note()).toContain(
				"The built-in icons (3 app icons, 3 Material Design icons, 1 Simple Icons, 2,060 Font Awesome icons and 1,671 Iconoir icons) and your own icons are all kept inside HOPS, so they always show, with or without the internet."
			)
		);
		// Owner, 2026-12-09: "Icons from other sets can't be used." went, as "negative and irrelevant".
		expect(note()).not.toContain('other sets');
		expect(screen.getByRole('heading', { name: 'All icons are inside HOPS' })).toBeTruthy();
		expect(document.body.textContent).not.toContain('Working with no internet');
		expect(screen.queryByRole('alert')).toBeNull();
		// Task 171: no icon needs the internet, so the page never says one does.
		expect(document.body.textContent).not.toMatch(/Online only|needs the internet|need the internet/);
	});

	// R3.4 review B15: a set the list's answer doesn't count (one that couldn't be read is left out) is said by name,
	// never dropped into a note that sounds complete.
	it('a set missing from the Source counts is said by name', async () => {
		server.sources = [
			{ key: '', label: 'All', count: 2068 },
			{ key: 'yours', label: 'Yours', count: 2 },
			{ key: 'builtin', label: 'All built-in', count: 2066 },
			{ key: 'app', label: 'Dashboard Icons', count: 3 },
			{ key: 'mdi', label: 'Material Design', count: 3 },
			{ key: 'font-awesome', label: 'Font Awesome', count: 2060 },
			{ key: 'iconoir', label: 'Iconoir', count: 1671 }
		];
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const note = () => document.querySelector('.offline-note')?.textContent?.replace(/\s+/g, ' ').trim();
		await waitFor(() =>
			expect(note()).toBe(
				"The built-in icons and your own icons are all kept inside HOPS, so they always show, with or without the internet, but the number of Simple Icons couldn't be counted."
			)
		);
	});

	it('counts that could not be loaded say so, never 0', async () => {
		api.getPictureList.mockRejectedValue(new Error('server down'));
		render(Page);
		expect((await screen.findByRole('alert')).textContent).toContain("Couldn't load the icons: server down");
		await waitFor(() => expect(document.querySelector('.offline-note')?.textContent).toContain("couldn't be counted (server down)."));
		expect(document.querySelector('.offline-note')?.textContent).not.toMatch(/\(\d/);
		// The Category list shows no counts (they would be too low), never wrong ones.
		const cat = screen.getByLabelText('Category') as HTMLSelectElement;
		expect([...cat.options].some((o) => /\(\d/.test(o.textContent ?? ''))).toBe(false);
		expect(cat.options[0].textContent).toBe('All categories');
	});

	it('the page\'s own symbols that did not load are said, not shown as "0 icons bundled"', async () => {
		bundled.names = [];
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		expect(screen.getByRole('alert').textContent).toContain("HOPS's own symbols didn't load with this page, so each is fetched from HOPS as it shows and may appear slowly. Reload the page.");
	});

	describe('built-in icons, in the one list', () => {
		const list = () => screen.findByRole('list', { name: 'Icons' });
		/** The Source drop-down, chosen by its label. */
		const chooseSource = (key: string) => fireEvent.change(screen.getByLabelText('Source'), { target: { value: key } });

		it('lists every source, each built-in marked Built-in; no Delete; no icon is marked as needing the internet (Task 171)', async () => {
			render(Page);
			const l = await list();
			expect(pcard('simple-icons:plex')).toBeTruthy();
			// The mark names the set (R3.4 fifth-builder ruling c).
			expect(pcard('app:plex').textContent).toContain('Built-in · Dashboard Icons');
			expect(pcard('app:docker').textContent).toContain('Docker');
			expect(pcard('app:docker').textContent).toContain('Containers');
			expect(pcard('mdi:one').textContent).toContain('Built-in · Material Design');
			expect(pcard('mdi:plex').textContent).toContain('Built-in · Material Design');
			expect(l.textContent).not.toMatch(/Online only|Offline/);
			expect(document.querySelector('[data-online-tip]')).toBeNull();
			expect(pcard('simple-icons:plex').textContent).toContain('Built-in · Simple Icons');
			// A built-in is never deleted; it has Edit… (rename, move: owner ruling).
			for (const ref of ['app:plex', 'app:docker', 'mdi:one', 'mdi:plex', 'simple-icons:plex']) {
				expect(within(pcard(ref)).queryAllByRole('button', { name: /Delete/ })).toHaveLength(0);
				expect(within(pcard(ref)).getAllByRole('button', { name: /^Edit / })).toHaveLength(1);
			}
			expect(within(l).getByRole('button', { name: 'Copy name mdi:plex' })).toBeTruthy();
		});

		it('one search across the sources; the Source drop-down narrows it', async () => {
			render(Page);
			await list();
			await search('plex');
			await waitFor(() => expect(keys()).toEqual(['app:plex', 'mdi:plex', 'simple-icons:plex']));
			// Source is one drop-down (owner ruling), each choice with how many that source holds in all.
			const source = screen.getByLabelText('Source') as HTMLSelectElement;
			expect(source.value).toBe('');
			expect(opts(source)[0]).toBe('All icons (7)');
			expect(opts(source).slice(1).sort()).toEqual(['All built-in (5)', 'Dashboard Icons (2)', 'Font Awesome (0)', 'Material Design (2)', 'Simple Icons (1)', 'Yours (2)']);
			await chooseSource('simple-icons');
			expect(source.value).toBe('simple-icons');
			await waitFor(() => expect(keys()).toEqual(['simple-icons:plex']));
			expect(lastAsk()).toMatchObject({ q: 'plex', source: 'simple-icons' });
			await chooseSource('font-awesome');
			expect(await screen.findByText('Nothing matches "plex" in Font Awesome.')).toBeTruthy();
			// Clear filters resets the search and the Source.
			await fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
			expect(source.value).toBe('');
			expect((screen.getByRole('searchbox', { name: 'Search' }) as HTMLInputElement).value).toBe('');
		});

		it("the Source drop-down keeps the ruling's order: All icons, Yours, All built-in, then each set as the server sends them", async () => {
			render(Page);
			await list();
			expect(opts(screen.getByLabelText('Source') as HTMLSelectElement)).toEqual([
				'All icons (7)', 'Yours (2)', 'All built-in (5)', 'Dashboard Icons (2)', 'Material Design (2)', 'Simple Icons (1)', 'Font Awesome (0)'
			]);
		});

		it('shows one page at a time with the shared pager: 50 rows by default, Rows per page beside it', async () => {
			server.rows = Array.from({ length: 120 }, (_, i) => builtIn(`mdi:n${i}`, `N ${String(i).padStart(3, '0')}`, 'mdi'));
			render(Page);
			await list();
			await waitFor(() => expect(screen.getAllByText(/^Showing 1–50 of 1/).length).toBeGreaterThan(0));
			expect(rowsOf(theList())).toHaveLength(50);
			const nav = screen.getByRole('navigation', { name: 'Icons pages' });
			await fireEvent.click(within(nav).getByRole('button', { name: 'Next page' }));
			await waitFor(() => expect(screen.getAllByText(/^Showing 51–100 of/).length).toBeGreaterThan(0));
			expect(lastAsk()).toMatchObject({ page: 2, size: 50 });
			expect(within(nav).getByRole('button', { name: 'Page 2' }).getAttribute('aria-current')).toBe('page');
			await fireEvent.change(screen.getByLabelText('Rows per page'), { target: { value: '25' } });
			await waitFor(() => expect(rowsOf(theList())).toHaveLength(25));
			expect(screen.getAllByText(/^Showing 51–75 of/).length).toBeGreaterThan(0); // the first row stays on screen
			expect(localStorage.getItem('hops-rows-per-page:pictures-icon-manage')).toBe('25');
			// One "Showing" for the list: the pager's.
			expect(within(document.querySelector('[data-picture-list]') as HTMLElement).getAllByText(/Showing/)).toHaveLength(1);
			localStorage.removeItem('hops-rows-per-page:pictures-icon-manage');
		});

		it('says where a built-in icon is used', async () => {
			api.getPictureUsage.mockResolvedValue(
				pictureUsage({
					...Object.fromEntries(usage.uses.map((u) => [u.ref, u.places])),
					'app:plex': [
						{ kind: 'tile', id: 't1', name: 'Plex', dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home', tabId: 'tab1', tab: 'Main' },
						{ kind: 'tile', id: 't2', name: 'P2', dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home', tabId: 'tab1', tab: 'Main' }
					]
				})
			);
			render(Page);
			await list();
			await waitFor(() => expect(usedOf(pcard('app:plex'))).toBe('used by 2 tiles'));
			// Listed under it like yours, each tile with Locate and Edit….
			const rows = placeRows(pcard('app:plex'));
			expect(rows.map(placeText)).toEqual([['Plex', 'Home › Main'], ['P2', 'Home › Main']]);
			expect(within(rows[0]).getAllByRole('button').map((b) => b.textContent?.trim())).toEqual(['Locate', 'Edit…']);
			expect(usedOf(pcard('app:docker'))).toBe('not used');
			expect(placeRows(pcard('app:docker'))).toHaveLength(0);
		});

		it('no "Built-in categories" list: their counts are in the Category list, which filters the one list', async () => {
			render(Page);
			await list();
			expect(screen.queryByRole('list', { name: 'Built-in categories' })).toBeNull();
			expect(screen.queryByText('Built-in categories', { selector: 'h4' })).toBeNull();
			expect(screen.queryByLabelText('Built-in category')).toBeNull();
			expect(screen.queryByLabelText('Search built-in icons')).toBeNull();
			const cat = screen.getByLabelText('Category') as HTMLSelectElement;
			// Containers, as the server counts it.
			await waitFor(() => expect(opts(cat)).toContain('Containers (3)'));
			await fireEvent.change(cat, { target: { value: 'containers' } });
			await waitFor(() => expect(lastAsk()).toMatchObject({ category: 'containers' }));
			await waitFor(() => expect(keys()).toEqual(['yours:2', 'mdi:one', 'app:docker']));
			// No count line under a short list (rulebook 47 as amended).
			expect(document.querySelectorAll('[data-showing]')).toHaveLength(0);
			// Spare holds nothing, so it is left out (owner ruling 2026-12-04: "One list, no notes").
			expect(opts(cat)).not.toContain('Spare (0)');
			// Mine, chosen, then emptied since: it stays listed (the one chosen), and the list says nothing matches.
			await fireEvent.change(cat, { target: { value: 'yours:10' } });
			await waitFor(() => expect(keys()).toEqual(['yours:1']));
			server.rows = server.rows.map((r) => (r.entry.ref === 'yours:1' ? { ...r, category: 'containers', categoryName: 'Containers' } : r));
			await fireEvent.change(screen.getByLabelText('Sort by'), { target: { value: 'most-used' } });
			await waitFor(() => expect(screen.getAllByText('Nothing matches this filter.')).toHaveLength(1));
			expect(cat.value).toBe('yours:10');
			expect(opts(cat)).toContain('Mine (0)');
			expect(screen.getAllByRole('button', { name: 'Clear filters' })).toHaveLength(1);
		});

		// Owner ruling 2026-12-04 ("One list, no notes"), replacing Task 149's second drop-down: a set chosen as Source that
		// has categories of its own lists those in the one Category list, Other last, sent as setCategory; any other
		// Source lists HOPS's, sent as category. No note about the counts.
		describe('the one Category list follows the Source', () => {
			it("a set with its own lists them (Other last, each with its count, an empty one left out); any other Source lists HOPS's; never a second drop-down or a note", async () => {
				server.rows = [
					...server.rows,
					builtIn('mdi:zebra', 'Zebra', 'mdi', '', '', { setCategories: ['Other'] }),
					builtIn('mdi:zoo', 'Zoo', 'mdi', '', '', { setCategories: ['Zoo'] })
				];
				render(Page);
				await list();
				const cat = screen.getByLabelText('Category') as HTMLSelectElement;
				for (const s of ['', 'app', 'simple-icons']) {
					await chooseSource(s);
					await waitFor(() => expect(lastAsk()).toMatchObject({ source: s }));
					await waitFor(() => expect(opts(cat)).not.toContain('Animal (2)'));
					expect(document.querySelector('[id$="-set-category"]')).toBeNull();
				}
				await chooseSource('mdi');
				// mdi:plex is in both Animal and Nature. The set's "Other" is listed last, after Zoo (as "Not in a category"
				// was: R3.4 fifth-builder ruling b). HOPS's categories are not offered while the set's are.
				await waitFor(() => expect(opts(cat)).toEqual(['All categories (4)', 'Animal (2)', 'Nature (1)', 'Weather (1)', 'Zoo (1)', 'Other (1)']));
				expect(screen.getAllByLabelText(/Category$/)).toHaveLength(1);
				expect(document.querySelector('[id$="-set-category"]')).toBeNull();
				expect(screen.queryByTestId('set-only-count')).toBeNull();
				expect(screen.queryByTestId('category-overlap-note')).toBeNull();
				expect(document.body.textContent).not.toMatch(/add up to more than All|In a set's own categories/);
			});

			it('a set category is sent as setCategory (never category), and narrows the list with Search (AND)', async () => {
				render(Page);
				await list();
				const cat = screen.getByLabelText('Category') as HTMLSelectElement;
				await chooseSource('mdi');
				await waitFor(() => expect(opts(cat)).toContain('Animal (2)'));
				await fireEvent.change(cat, { target: { value: 'Animal' } });
				await waitFor(() => expect(lastAsk()).toMatchObject({ source: 'mdi', setCategory: 'Animal', category: '' }));
				await waitFor(() => expect(keys()).toEqual(['mdi:one', 'mdi:plex']));
				await search('plex');
				await waitFor(() => expect(lastAsk()).toMatchObject({ q: 'plex', source: 'mdi', setCategory: 'Animal', category: '' }));
				await waitFor(() => expect(keys()).toEqual(['mdi:plex']));
			});

			it('switching Source starts the Category list on All (both choices cleared); Clear filters resets it too', async () => {
				render(Page);
				await list();
				const cat = screen.getByLabelText('Category') as HTMLSelectElement;
				await waitFor(() => expect(opts(cat)).toContain('Containers (3)'));
				await fireEvent.change(cat, { target: { value: 'containers' } });
				await waitFor(() => expect(lastAsk()).toMatchObject({ category: 'containers' }));
				await chooseSource('mdi');
				await waitFor(() => expect(lastAsk()).toMatchObject({ source: 'mdi', category: '', setCategory: '' }));
				await waitFor(() => expect(opts(cat)).toContain('Nature (1)'));
				expect(cat.value).toBe('');
				await fireEvent.change(cat, { target: { value: 'Nature' } });
				await waitFor(() => expect(keys()).toEqual(['mdi:plex']));
				await chooseSource('');
				await waitFor(() => expect(lastAsk()).toMatchObject({ source: '', category: '', setCategory: '' }));
				await waitFor(() => expect(opts(cat)).toContain('Containers (3)'));
				expect(cat.value).toBe('');
				await waitFor(() => expect(keys()).toContain('mdi:one'));
				await chooseSource('mdi');
				await waitFor(() => expect(opts(cat)).toContain('Nature (1)'));
				expect(cat.value).toBe('');
				await fireEvent.change(cat, { target: { value: 'Nature' } });
				await search('one');
				expect(await screen.findByText('Nothing matches "one" in Material Design in Nature.')).toBeTruthy();
				await fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
				expect((screen.getByLabelText('Source') as HTMLSelectElement).value).toBe('');
				expect(cat.value).toBe('');
				await waitFor(() => expect(lastAsk()).toMatchObject({ q: '', source: '', category: '', setCategory: '' }));
			});

			// Controller ruling 2026-12-03: the sets' categories are inside HOPS since R3.4 step 1, so there is no Retry; a
			// read failure is the list's `problem` (said here in the server's words) and the admin notice (Go:
			// TestIconSetCategoriesUnreadableIsAStickyNotice).
			it("a set's categories that could not be read are said (the server's words, pointing to Settings › Logs), with no Retry; never an empty list or 0 counts", async () => {
				server.problem =
					"HOPS couldn't read the categories of the Material Design and Font Awesome icons that come with it, so they can't be listed by those categories. Every icon still works. Settings › Logs has the technical reason, until HOPS next restarts";
				render(Page);
				await list();
				await chooseSource('mdi');
				const said = await screen.findByTestId('picture-list-problem');
				expect(said.textContent).toBe(`${server.problem}.`);
				// No set categories came, so the one Category list lists HOPS's (counted in the set), never an empty list.
				expect(document.querySelector('[id$="-set-category"]')).toBeNull();
				await waitFor(() => expect(opts(screen.getByLabelText('Category') as HTMLSelectElement)).toEqual(['All categories (2)', 'Containers (1)']));
				expect(screen.queryByRole('button', { name: /Retry/ })).toBeNull();
				// The rest of the list is whole: the set's icons are listed.
				await waitFor(() => expect(keys()).toEqual(['mdi:one', 'mdi:plex']));
			});

			it('"Nothing matches" names each choice in words, never a stored value', async () => {
				render(Page);
				await list();
				const cat = screen.getByLabelText('Category') as HTMLSelectElement;
				await search('zz');
				await waitFor(() => expect(opts(cat)).toContain('Mine (1)'));
				await fireEvent.change(cat, { target: { value: 'yours:10' } });
				expect(await screen.findByText('Nothing matches "zz" in Mine.')).toBeTruthy();
				// Another Source starts the Category list on All.
				await chooseSource('builtin');
				expect(await screen.findByText('Nothing matches "zz" in All built-in.')).toBeTruthy();
				await waitFor(() => expect(opts(cat)).toContain('Containers (2)'));
				await fireEvent.change(cat, { target: { value: 'containers' } });
				expect(await screen.findByText('Nothing matches "zz" in All built-in in Containers.')).toBeTruthy();
				await chooseSource('mdi');
				await waitFor(() => expect(opts(cat)).toContain('Animal (2)'));
				await fireEvent.change(cat, { target: { value: 'Animal' } });
				expect(await screen.findByText('Nothing matches "zz" in Material Design in Animal.')).toBeTruthy();
				expect(document.body.textContent).not.toMatch(/yours:\d|builtin|in mdi\b/);
			});
		});
	});

	describe('one list (the same name, counts and From address as the icon picker)', () => {
		it('the Category list: Uploads, Discovered, the rest A–Z under "Categories", with the server\'s counts; a source tag only where it adds', async () => {
			server.rows = [
				...structuredClone(icons),
				pictureRow('yours:4', 'Router', { addedBy: 'discovery', category: 'found', categoryName: 'Discovered' })
			];
			server.cats = [...structuredClone(cats), listCategory('found', 'Discovered'), listCategory('yours:13', 'apps')];
			render(Page);
			await screen.findByRole('list', { name: 'Icons' });
			expect(screen.queryByRole('group', { name: 'Show your icons by category' })).toBeNull();
			const cat = screen.getByLabelText('Category') as HTMLSelectElement;
			await waitFor(() =>
				// Uploads is kept though empty (where a new icon goes); apps and Spare, empty, are left out (owner ruling
				// 2026-12-04: "One list, no notes").
				expect(opts(cat)).toEqual(['All categories (8)', 'Uploads (0)', 'Discovered (1)', 'Containers (3)', 'Mine (1)'])
			);
			// The rest are grouped as "Categories", after Uploads and Discovered.
			const rest = cat.querySelector('optgroup[data-separator]') as HTMLOptGroupElement;
			expect(rest.label).toBe('Categories');
			expect([...rest.querySelectorAll('option')].map((o) => o.textContent)).toEqual(['Containers (3)', 'Mine (1)']);
			// Discovered, in Discovered: said once (Task 46), never "· Discovered · Discovered".
			expect(card('Router').querySelector('.source-tag')).toBeNull();
			expect(card('Router').querySelector('.details')!.textContent!.match(/Discovered/g)).toHaveLength(1);
			// An upload filed in Containers: the tag says what the category doesn't.
			expect(card('Bravo').querySelector('.source-tag')?.textContent).toBe('Uploaded');
			await fireEvent.change(cat, { target: { value: 'found' } });
			await waitFor(() => expect(rowsOf(theList())).toHaveLength(1));
			expect(pagerText()).toBe(''); // no count line under a short list
		});

		it('one search at the top; "Found n of m" counts the one list and n is what it lists', async () => {
			render(Page);
			await screen.findByRole('list', { name: 'Icons' });
			expect(screen.getAllByRole('searchbox')).toHaveLength(1);
			await search('bravo');
			const said = () => document.querySelector('[data-found]')!.textContent!;
			await waitFor(() => expect(said()).toMatch(/^Found 1 of [\d,]+$/));
			expect(pagerText()).toBe('');
			const listed = () => rowsOf(theList()).length;
			expect(Number(said().match(/^Found ([\d,]+)/)![1].replace(/,/g, ''))).toBe(listed());
			await search('plex');
			await waitFor(() => expect(said()).toMatch(/^Found 3 of [\d,]+$/));
			expect(pagerText()).toBe('');
			expect(listed()).toBe(3);
		});

		it('hovering, focusing or Enter on a thumbnail shows a larger preview with the name and source; Escape closes it', async () => {
			render(Page);
			await screen.findByRole('list', { name: 'Icons' });
			const thumb = screen.getByRole('button', { name: 'Preview Bravo' });
			const pop = () => document.querySelector('[data-preview-pop]') as HTMLElement | null;
			await fireEvent.mouseEnter(thumb);
			await waitFor(() => expect(pop()).toBeTruthy()); // after the hover card's delay
			expect(pop()!.textContent).toContain('Bravo');
			expect(pop()!.textContent).toContain('Uploaded · Containers');
			expect((pop()!.querySelector('img') as HTMLImageElement).style.width).toBe('160px');
			await fireEvent.mouseLeave(thumb);
			expect(pop()).toBeNull();
			await fireEvent.focus(thumb);
			expect(pop()).not.toBeNull();
			await fireEvent.keyDown(thumb, { key: 'Escape' });
			expect(pop()).toBeNull();
			await fireEvent.click(thumb, { detail: 0 });
			expect(pop()).not.toBeNull();
			// Built-in icons have it too.
			await waitFor(() => expect(screen.getByRole('button', { name: 'Preview Docker' })).toBeTruthy());
		});

		it('the Edit… dialog shows the icon large at its top', async () => {
			render(Page);
			await screen.findByRole('list', { name: 'Icons' });
			await fireEvent.click(screen.getByRole('button', { name: 'Edit Bravo' }));
			const img = (await screen.findByTestId('edit-preview')).querySelector('img') as HTMLImageElement;
			expect(img.style.width).toBe('128px');
			expect(img.getAttribute('alt')).toBe('Preview of Bravo');
		});

		it('more than 50 icons: the shared pager, Rows per page beside it', async () => {
			server.rows = Array.from({ length: 60 }, (_, i) => pictureRow(`yours:${100 + i}`, `Up ${String(i).padStart(2, '0')}`));
			api.getPictureUsage.mockResolvedValue(pictureUsage());
			render(Page);
			await screen.findByRole('list', { name: 'Icons' });
			expect(rowsOf(theList())).toHaveLength(50);
			const nav = screen.getByRole('navigation', { name: 'Icons pages' });
			await fireEvent.click(within(nav).getByRole('button', { name: 'Page 2' }));
			await waitFor(() => expect(rowsOf(theList())).toHaveLength(10));
			// One count for the list: the pager's.
			const listBox = document.querySelector('[data-picture-list]') as HTMLElement;
			expect(within(listBox).getAllByText(/Showing/)).toHaveLength(1);
			expect(within(listBox).getByText('Showing 51–60 of 60')).toBeTruthy();
		});

		it('50 or fewer icons: no pager', async () => {
			render(Page);
			await screen.findByRole('list', { name: 'Icons' });
			expect(screen.queryByRole('navigation', { name: 'Icons pages' })).toBeNull();
		});

		it('From address: preview, then Add keeps it as one of yours; a refusal is shown in words', async () => {
			api.previewIconFromAddress.mockRejectedValueOnce(new Error("That address didn't return a picture (it returned a web page)."));
			api.previewIconFromAddress.mockResolvedValueOnce({ dataUrl: 'data:image/png;base64,AAAA', contentType: 'image/png', bytes: 3 });
			api.addPictureFromAddress.mockResolvedValue({ entry: { ref: 'yours:21', name: 'logo', address: '/pictures/21.png' }, reused: false });
			render(Page);
			await screen.findByRole('list', { name: 'Icons' });
			await fireEvent.click(screen.getByRole('button', { name: 'From address' }));
			await fireEvent.input(screen.getByLabelText("Icon's web address"), { target: { value: 'https://example.invalid/logo.png' } });
			await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
			expect((await screen.findByText("That address didn't return a picture (it returned a web page).")).getAttribute('role')).toBe('alert');
			await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
			await fireEvent.click(await screen.findByRole('button', { name: 'Add' }));
			await waitFor(() => expect(api.addPictureFromAddress).toHaveBeenCalledWith('icon', 'data:image/png;base64,AAAA', 'logo'));
		});
	});
});

// Task 96: one Manage categories button at the top, one dialog; no "Your icon categories" section at the bottom.
describe('Settings › Icons: Manage categories', () => {
	const managerOpen = () => screen.queryByRole('dialog', { name: 'Icon categories' });

	it('the button sits in the top row, after Upload icons and From address; there is no categories section on the page', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const row = await screen.findByRole('group', { name: 'Icon actions' });
		// Found, not got: under a full run's load the button and its icon can render a moment later.
		const manage = await within(row).findByRole('button', { name: 'Manage categories' });
		const buttons = within(row).getAllByRole('button').map((b) => b.textContent?.trim());
		expect(buttons.slice(-2)).toEqual(['From address', 'Manage categories']);
		await waitFor(() => expect(manage.querySelector('svg, [data-icon]')).toBeTruthy());
		expect(screen.queryByRole('heading', { name: /categories/i, level: 3 })).toBeNull();
		expect(screen.queryByRole('list', { name: 'Your categories' })).toBeNull();
		expect(document.querySelector('[data-category-add-form]')).toBeNull();
		expect(document.getElementById('your-categories')).toBeNull();
		expect(managerOpen()).toBeNull();
	});

	it('the dialog lists your categories, the add form and the built-in ones, read-only', async () => {
		render(Page);
		const list = await openManager();
		expect(within(list).getAllByRole('listitem').map((r) => r.querySelector('.cat-name')?.textContent)).toEqual(['Mine', 'Spare']);
		const built = screen.getByRole('list', { name: 'Built-in categories' });
		expect(within(built).getAllByRole('listitem').map((r) => r.textContent?.trim())).toEqual(['Uploads', 'Containers']);
		expect(within(built).queryAllByRole('button')).toHaveLength(0);
		expect(document.querySelectorAll('[data-category-add-form]')).toHaveLength(1);
	});

	it('closing it reads the icons again, so the Category filter shows a change at once', async () => {
		render(Page);
		await openManager();
		const before = api.getPictureList.mock.calls.length;
		// A new category with an icon in it (an empty one is left out of the filter: owner ruling 2026-12-04).
		server.cats = [...structuredClone(cats), listCategory('yours:12', 'Newer')];
		server.rows = server.rows.map((r) => (r.entry.ref === 'yours:1' ? { ...r, category: 'yours:12', categoryName: 'Newer' } : r));
		await fireEvent.click(within(managerOpen()!).getByRole('button', { name: /close/i }));
		await waitFor(() => expect(managerOpen()).toBeNull());
		await waitFor(() => expect(api.getPictureList.mock.calls.length).toBeGreaterThan(before));
		const cat = screen.getByLabelText('Category') as HTMLSelectElement;
		await waitFor(() => expect([...cat.options].map((o) => o.textContent)).toEqual(expect.arrayContaining([expect.stringContaining('Newer')])));
	});

	it('a failed read after closing is said on the page (LoadError, with Retry)', async () => {
		render(Page);
		await openManager();
		api.getPictureList.mockRejectedValue(new Error('the server is busy'));
		await fireEvent.click(within(managerOpen()!).getByRole('button', { name: /close/i }));
		expect(await screen.findByText(/Couldn't load the icons/)).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Retry the icons' })).toBeTruthy();
	});

	it('?manage=categories opens it on load (&category= marks that row); closing takes the request off the address', async () => {
		setUrl('http://localhost/settings/icons?manage=categories&category=yours%3A11');
		render(Page);
		const dlg = await screen.findByRole('dialog', { name: 'Icon categories' });
		const row = await waitFor(() => {
			const r = dlg.querySelector('[data-category-row="yours:11"]');
			expect(r?.hasAttribute('data-revealed')).toBe(true);
			return r!;
		});
		expect(row.textContent).toContain('Spare');
		await fireEvent.click(within(dlg).getByRole('button', { name: /close/i }));
		expect(goto).toHaveBeenCalledWith('/settings/icons', { replace: true, reset: false });
	});

	it('Escape closes it and focus goes back to the Manage categories button; Escape in Edit… closes only Edit category', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		const btn = within(screen.getByRole('group', { name: 'Icon actions' })).getByRole('button', { name: 'Manage categories' });
		btn.focus();
		await fireEvent.click(btn);
		const dlg = await screen.findByRole('dialog', { name: 'Icon categories' });
		await within(dlg).findByRole('list', { name: 'Your categories' });
		// Edit… opens over it; Escape closes only Edit category.
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Edit category Spare' }));
		const edit = await screen.findByRole('dialog', { name: /^Edit category: / });
		await fireEvent.keyDown(edit, { key: 'Escape' });
		await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit category: / })).toBeNull());
		expect(managerOpen()).toBeTruthy();
		// Escape on the manager closes it, and focus is back on the button that opened it.
		await fireEvent.keyDown(managerOpen()!, { key: 'Escape' });
		await waitFor(() => expect(managerOpen()).toBeNull());
		await waitFor(() => expect(document.activeElement).toBe(btn));
	});

	it('a failed list with no reason given says the shared "HOPS didn\'t say why", never a made-up reason', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		api.getPictureCategories.mockRejectedValue(new Error(''));
		await fireEvent.click(within(screen.getByRole('group', { name: 'Icon actions' })).getByRole('button', { name: 'Manage categories' }));
		const dlg = await screen.findByRole('dialog', { name: 'Icon categories' });
		await waitFor(() => expect(dlg.textContent).toContain("HOPS didn't say why"));
		expect(dlg.textContent).not.toContain('unknown problem');
	});

	it('opens once on the first load, and a later address naming another category marks that row too, with the dialog open', async () => {
		setUrl('http://localhost/settings/icons?manage=categories&category=yours%3A11');
		render(Page);
		const dlg = await screen.findByRole('dialog', { name: 'Icon categories' });
		await waitFor(() => expect(dlg.querySelector('[data-category-row="yours:11"]')?.hasAttribute('data-revealed')).toBe(true));
		// The router's own first-load call ('enter') is the same load: no second opening.
		for (const cb of navigated.cbs) cb({ type: 'enter', to: { url: new URL('http://localhost/settings/icons?manage=categories&category=yours%3A10') } } as never);
		await new Promise((r) => setTimeout(r, 20));
		expect(dlg.querySelector('[data-category-row="yours:10"]')?.hasAttribute('data-revealed')).toBe(false);
		expect(screen.getAllByRole('dialog', { name: 'Icon categories' })).toHaveLength(1);
		// A later visit naming another category (Locate again) marks it, in the same open dialog.
		for (const cb of navigated.cbs) cb({ type: 'goto', to: { url: new URL('http://localhost/settings/icons?manage=categories&category=yours%3A10') } } as never);
		await waitFor(() => expect(dlg.querySelector('[data-category-row="yours:10"]')?.hasAttribute('data-revealed')).toBe(true));
		expect(screen.getByRole('dialog', { name: 'Icon categories' })).toBe(dlg);
	});

	it('Locate in an in-use question closes it and opens the dialog on the category (also when already on this page)', async () => {
		api.deletePicture.mockRejectedValue(new PictureInUseError('in use', [{ kind: 'icon-category', id: 'yours:10', name: 'Mine', dashboard: '', dashboardId: '' }]));
		render(Page);
		await screen.findByRole('list', { name: 'Icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Bravo' }));
		const question = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		await fireEvent.click(within(within(question).getByRole('list', { name: 'Where it is used' })).getByRole('button', { name: 'Locate' }));
		expect(goto).toHaveBeenLastCalledWith('/settings/icons?manage=categories&category=yours%3A10');
		await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Delete ".*"\?$/ })).toBeNull());
		// The router's visit to that address (same page): the dialog opens, marking the category.
		for (const cb of navigated.cbs) cb({ to: { url: new URL('http://localhost/settings/icons?manage=categories&category=yours%3A10') } });
		const dlg = await screen.findByRole('dialog', { name: 'Icon categories' });
		await waitFor(() => expect(dlg.querySelector('[data-category-row="yours:10"]')?.hasAttribute('data-revealed')).toBe(true));
		// Only the dialog is open: the question stays closed.
		expect(screen.getAllByRole('dialog')).toHaveLength(1);
	});
});
