import { PICTURE_RIGHTS_HINT } from '$lib/icons/iconManage';
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// /settings/icons: the uploaded icons as groups like the Duplicates report (Task 46: the heading, then
// every place that uses the icon, always listed, a tile with Locate and Edit…), upload,
// rename/recategorise, delete (warning first when in use) and the user's categories. Every failure is
// visible.
const api = vi.hoisted(() => ({
	getIcons: vi.fn(),
	getIconCategories: vi.fn(),
	getIconUsage: vi.fn(),
	getPackagedIcons: vi.fn(),
	uploadIcon: vi.fn(),
	updateIcon: vi.fn(),
	deleteIcon: vi.fn(),
	createIconCategory: vi.fn(),
	updateIconCategory: vi.fn(),
	deleteIconCategory: vi.fn(),
	previewIconFromAddress: vi.fn(),
	addIconFromAddress: vi.fn(),
	saveDashboardV3: vi.fn(),
	getIconWebAddresses: vi.fn(),
	copyIconIntoHops: vi.fn()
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

const bundled = vi.hoisted(() => ({ names: ['mdi:one', 'mdi:two'] }));
vi.mock('@iconify/svelte', async () => ({
	...(await vi.importActual<object>('@iconify/svelte')),
	listIcons: () => bundled.names
}));

const names = vi.hoisted(() => ({ load: vi.fn() }));
vi.mock('$lib/icons/iconNames', () => ({ loadIconNames: names.load }));
vi.mock('$lib/utils/showIt', () => ({ showOnDashboard: vi.fn() }));
// Material Design's and Font Awesome's own categories (Task 149): a small stand-in for the shipped data.
const setData = vi.hoisted(() => ({ load: vi.fn() }));
/** Makes one Source's categories fail to load ("chunk missing") until the returned function is called. */
const failSetCategories = (src: string) => {
	const real = setData.load.getMockImplementation()!;
	let fail = true;
	setData.load.mockImplementation((s: string) => (s === src && fail ? Promise.reject(new Error('chunk missing')) : real(s)));
	return () => (fail = false);
};
vi.mock('$lib/icons/setCategoryData', () => ({ importSetCategories: setData.load }));
// afterNavigate's callbacks are kept, so a test can play a later visit to this page (?manage=categories).
const navigated = vi.hoisted(() => ({ cbs: [] as Array<(n: { to: { url: URL } }) => void> }));
vi.mock('$app/navigation', () => ({
	goto: vi.fn(async () => {}),
	beforeNavigate: () => {},
	afterNavigate: (cb: (n: { to: { url: URL } }) => void) => navigated.cbs.push(cb)
}));

import { withHttpStatus } from '$lib/utils/api';
import Page from './+page.svelte';
import { resetIconLibrary } from '$lib/icons/iconLibrary';
import { resetBuiltInIcons } from '$lib/icons/builtInIcons';
import { resetSetCategories } from '$lib/icons/setCategories';
import { IconInUseError, CategoryNotEmptyError } from '$lib/utils/api';
import { showOnDashboard } from '$lib/utils/showIt';
import { goto } from '$app/navigation';
import { page } from '$app/state';
// The page address (the stand-in $app/state; svelte-check types it as the real one's).
const setUrl = (u: string) => ((page as unknown as { url: URL }).url = new URL(u));
import { config } from '$lib/stores/config';
import { LAYOUT_VERSION } from '$lib/layout/geometry';

const cats = [
	{ id: 'uploads', name: 'Uploads', icon: 'mdi:cloud-upload-outline', order: -1, isPreset: true, createdAt: '' },
	{ id: 'containers', name: 'Containers', icon: 'mdi:docker', order: 0, isPreset: true, createdAt: '' },
	{ id: 'mine', name: 'Mine', icon: 'mdi:folder', order: 20, isPreset: false, createdAt: '' },
	{ id: 'spare', name: 'Spare', icon: 'mdi:folder', order: 21, isPreset: false, createdAt: '' }
];
const icons = [
	{ id: 'ia', name: 'Alpha <b>bold</b>', icon: '', categoryId: 'mine', imageUrl: '/icons/a.png', isPreset: false, createdAt: '' },
	{ id: 'ib', name: 'Bravo', icon: '', categoryId: 'containers', imageUrl: '/icons/b.png', isPreset: false, createdAt: '' },
	{ id: 'dock', name: 'Docker', icon: '', categoryId: 'containers', imageUrl: '/api/icons/dashboard/docker.svg', isPreset: true, createdAt: '' },
	{ id: 'containers-generic', name: 'Container', icon: 'mdi:one', categoryId: 'containers', isPreset: true, createdAt: '' }
];
const packagedInfo = { fetchedAt: 'now', dashboardNames: ['docker', 'docker-dark', 'plex'], dashboardCount: 3, dashboardRows: 1, presetRows: 1, fontAwesome: { 'fa6-solid': 1402, 'fa6-regular': 163, 'fa6-brands': 495 }, fontAwesomeCount: 2060 };
const usage = {
	fetchedAt: 'now',
	icons: {
		ia: [
			{ kind: 'tile', id: 't1', name: 'Plex', dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home', tabId: 'tab1', tab: 'Main' },
			{ kind: 'tile', id: 't3', name: 'Emby', dashboard: 'Media', dashboardId: 'd2', dashboardPath: '/media', tabId: 'tab2', tab: 'Tab' },
			{
				kind: 'tile', id: 't2', name: 'Jelly', dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home', tabId: 'tab1', tab: 'Main',
				folder: 'Box', folderIds: ['f1'], folders: ['Box']
			}
		],
		ib: []
	}
};

// The rows of Your icons (not the places listed inside a row's Where used).
const rowsOf = (list: HTMLElement) => list.querySelectorAll(':scope > li');
const card = (name: string) => screen.getByText(name, { selector: '.name' }).closest('li') as HTMLElement;
const usedOf = (row: HTMLElement) => row.querySelector('[data-used]')!.textContent;
const placeRows = (row: HTMLElement) => [...(row.querySelector('.places')?.querySelectorAll<HTMLElement>(':scope > li') ?? [])];
const placeText = (li: HTMLElement) => [li.querySelector('.row-name')?.textContent, li.querySelector('.path')?.textContent];

beforeEach(() => {
	navigated.cbs.length = 0;
	setUrl('http://localhost/settings/icons');
	vi.mocked(goto).mockClear();
	resetIconLibrary();
	resetBuiltInIcons();
	resetSetCategories();
	setData.load.mockReset();
	setData.load.mockImplementation(async (s: string) =>
		s === 'mdi'
			? { mdi: { Animal: 'one\nplex', Nature: 'plex' } }
			: s === 'dashboard'
				? { dashboard: { Media: 'plex', 'Smart home': 'docker\nplex' } }
				: { 'fa6-solid': { Animals: 'cat\ndog' }, 'fa6-regular': { Animals: 'cat' }, 'fa6-brands': { Games: 'steam' } }
	);
	for (const f of Object.values(api)) f.mockReset();
	api.getIconWebAddresses.mockResolvedValue({ addresses: [], running: false, fetchedAt: 'now' });
	confirmMock.mockReset();
	api.getIcons.mockResolvedValue(structuredClone(icons));
	api.getIconCategories.mockResolvedValue(structuredClone(cats));
	api.getIconUsage.mockResolvedValue(structuredClone(usage));
	api.getPackagedIcons.mockResolvedValue(structuredClone(packagedInfo));
	names.load.mockReset();
	names.load.mockResolvedValue({ suggest: ['mdi:one', 'mdi:two', 'mdi:plex', 'simple-icons:plex'], known: new Set() });
	confirmMock.mockResolvedValue(true);
	bundled.names = ['mdi:one', 'mdi:two'];
});

/** THE Manage categories dialog (Task 96): opened by the button beside Upload icons; its list of your categories. */
async function openManager(): Promise<HTMLElement> {
	await screen.findByRole('list', { name: 'Your icons' });
	// Found, not got: under a full run's load the row can render a moment after the list.
	await fireEvent.click(await within(await screen.findByRole('group', { name: 'Icon actions' })).findByRole('button', { name: 'Manage categories' }));
	const dlg = await screen.findByRole('dialog', { name: 'Icon categories' });
	return within(dlg).findByRole('list', { name: 'Your categories' });
}

/** The count in a list's pager place (shared/Pager): settings-icons-yours or settings-icons-packaged. */
const pagerText = (list: 'yours' | 'packaged') => document.querySelector(`[data-pager="settings-icons-${list}"]`)?.textContent?.trim() ?? '';

describe('/settings/icons', () => {
	it('the largest-upload line links to Global settings in the same tab: no edit is open on this page (Task 123)', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		const a = screen.getByTestId('upload-limit').querySelector('a')!;
		expect(a.getAttribute('href')).toBe('/settings/global#uploads');
		expect(a.hasAttribute('target')).toBe(false);
	});

	it('lists only uploads, names as text, with where each is used', async () => {
		render(Page);
		expect(screen.getByRole('heading', { name: 'Icons', level: 2 })).toBeTruthy();
		const grid = await screen.findByRole('list', { name: 'Your icons' });
		expect(rowsOf(grid)).toHaveLength(2);
		expect(grid.querySelector('b')).toBeNull();
		const a = card('Alpha <b>bold</b>');
		expect(usedOf(a)).toBe('used by 3 tiles');
		expect(a.textContent).toContain('Mine');
		expect(usedOf(card('Bravo'))).toBe('not used');
		expect(within(grid).queryByText('Docker')).toBeNull();
	});

	it('each icon is one row: name on one line with the full name in its tooltip, details, Edit… and Delete', async () => {
		const hash = '1ffe1c4db4cd19f95e650765d9b361fd';
		api.getIcons.mockResolvedValue([
			...structuredClone(icons),
			{ id: 'ih', name: hash, icon: '', categoryId: 'uploads', imageUrl: '/icons/h.png', isPreset: false, createdAt: '' }
		]);
		const u = structuredClone(usage);
		(u.icons as Record<string, unknown[]>).ih = [];
		api.getIconUsage.mockResolvedValue(u);
		render(Page);
		const list = await screen.findByRole('list', { name: 'Your icons' });
		const row = list.querySelector('[data-icon-id="ih"]') as HTMLElement;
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

	it('Sort by: Most used and Not used first reorder the rows', async () => {
		render(Page);
		const list = await screen.findByRole('list', { name: 'Your icons' });
		const order = () => Array.from(list.querySelectorAll('.name')).map((n) => n.textContent);
		expect(order()).toEqual(['Alpha <b>bold</b>', 'Bravo']);
		await fireEvent.change(screen.getByLabelText('Sort by'), { target: { value: 'unused-first' } });
		expect(order()).toEqual(['Bravo', 'Alpha <b>bold</b>']);
		await fireEvent.change(screen.getByLabelText('Sort by'), { target: { value: 'most-used' } });
		expect(order()).toEqual(['Alpha <b>bold</b>', 'Bravo']);
	});

	it('every tile that uses an icon is listed under it, always: its icon, name in bold, path, then Locate and Edit…', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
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
		expect(rows[0].querySelector('.row-pic img')?.getAttribute('src')).toBe('/icons/a.png');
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
			schemaVersion: 3, layoutVersion: LAYOUT_VERSION,
			dashboards: [{
				id: 'd1', name: 'Home', path: '/home', revision: 4,
				tabs: [{ id: 'tab1', name: 'Main', root: { columns: 24, children: [
					{ id: 't1', kind: 'tile', name: 'Plex', url: 'http://plex.example.lan', iconUrl: '/icons/a.png', placement: { x: 0, y: 0, w: 4, h: 4 } }
				] } }]
			}]
		} as never);
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		const [plex, emby] = placeRows(card('Alpha <b>bold</b>'));
		await fireEvent.click(within(plex).getByRole('button', { name: 'Edit Plex' }));
		const dlg = await screen.findByRole('dialog');
		expect(within(dlg).queryByRole('button', { name: /^Delete/ })).toBeNull();
		await fireEvent.click(within(dlg).getByRole('button', { name: /Cancel/ }));
		// Emby's dashboard isn't in the stored dashboards: the row says so and the usage is read again.
		const before = api.getIconUsage.mock.calls.length;
		await fireEvent.click(within(emby).getByRole('button', { name: 'Edit Emby' }));
		await waitFor(() => expect(api.getIconUsage.mock.calls.length).toBe(before + 1));
		config.set(null);
	});

	/** Home › Main holds Plex, using Alpha's picture; the Edit… dialog changes it to mdi:one and saves. */
	async function changePlexIcon() {
		config.set({
			schemaVersion: 3, layoutVersion: LAYOUT_VERSION,
			dashboards: [{
				id: 'd1', name: 'Home', path: '/home', revision: 4,
				tabs: [{ id: 'tab1', name: 'Main', root: { columns: 24, children: [
					{ id: 't1', kind: 'tile', type: 'link', name: 'Plex', url: 'http://plex.example.lan', iconUrl: '/icons/a.png', openMode: 'newtab', size: 'small', order: 0, placement: { x: 0, y: 0, w: 4, h: 4 } }
				] } }]
			}]
		} as never);
		api.saveDashboardV3.mockImplementation(async (_id: string, d: object, rev: number) => ({
			revision: rev + 1,
			layout: { schemaVersion: 3, layoutVersion: LAYOUT_VERSION, dashboards: [{ ...d, revision: rev + 1 }] }
		}));
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		const [plex] = placeRows(card('Alpha <b>bold</b>'));
		await fireEvent.click(within(plex).getByRole('button', { name: 'Edit Plex' }));
		const dlg = await screen.findByRole('dialog');
		await fireEvent.click(within(dlg).getByRole('button', { name: /Edit icon/ }));
		const iconDlg = await screen.findByRole('dialog', { name: /icon/i });
		const field = within(iconDlg).getByRole('combobox', { name: /Iconify icon name/ });
		await fireEvent.input(field, { target: { value: 'mdi:one' } });
		await fireEvent.blur(field);
		// The icon dialog's Save keeps its change (its × would throw it away: tenet 5).
		await fireEvent.click(within(iconDlg).getByRole('button', { name: 'Save' }));
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.saveDashboardV3).toHaveBeenCalledTimes(1));
		const sent = api.saveDashboardV3.mock.calls[0][1] as { tabs: { root: { children: { icon?: string; iconUrl?: string }[] } }[] };
		expect(sent.tabs[0].root.children[0]).toMatchObject({ icon: 'mdi:one' });
		expect(sent.tabs[0].root.children[0].iconUrl).toBeFalsy();
		return plex;
	}

	it("a tile's Edit… that changes its icon reads where icons are used again, and the tile moves to its new icon", async () => {
		const plexUse = usage.icons.ia[0];
		const after = structuredClone(usage) as typeof usage & { packaged: unknown };
		after.icons.ia = after.icons.ia.slice(1);
		after.packaged = { images: {}, names: { 'mdi:one': [plexUse] } };
		api.getIconUsage.mockResolvedValueOnce(structuredClone(usage)).mockResolvedValue(after);
		await changePlexIcon();
		await waitFor(() => expect(placeRows(card('Alpha <b>bold</b>')).map(placeText)).toEqual([['Emby', 'Media › Tab'], ['Jelly', 'Home › Main › Box']]));
		expect(usedOf(card('Alpha <b>bold</b>'))).toBe('used by 2 tiles');
		const one = document.querySelector('[data-key="mdi:one"]') as HTMLElement;
		await waitFor(() => expect(placeRows(one).map(placeText)).toEqual([['Plex', 'Home › Main']]));
		config.set(null);
	});

	it('a failed re-read after a saved Edit… is said on the row and in a toast, and every heading is marked out of date', async () => {
		const { toast } = await import('$lib/stores/toast');
		const spy = vi.spyOn(toast, 'error');
		api.getIconUsage.mockResolvedValueOnce(structuredClone(usage)).mockRejectedValue(new Error('timed out'));
		const plex = await changePlexIcon();
		await waitFor(() => expect(plex.querySelector('[data-row-note]')?.textContent).toContain("The list couldn't be brought up to date: timed out"));
		expect(spy).toHaveBeenCalledWith(expect.stringContaining("The list couldn't be brought up to date"));
		expect(usedOf(card('Alpha <b>bold</b>'))).toBe('used by 3 tiles (may be out of date)');
		expect(screen.getAllByRole('alert').map((a) => a.textContent).join(' ')).toContain("Couldn't work out where the icons are used: timed out");
		spy.mockRestore();
		config.set(null);
	});

	it('a folder, tab or dashboard that uses an icon says what it is, with Locate only', async () => {
		const u = structuredClone(usage);
		(u.icons as Record<string, unknown[]>).ib = [
			{ kind: 'folder', id: 'f9', name: 'Media', dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home', tabId: 'tab1', tab: 'Main' },
			{ kind: 'tab', id: 'tab1', name: 'Main', dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home', tabId: 'tab1', tab: 'Main' },
			{ kind: 'dashboard', id: 'd1', name: 'Home', dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home' }
		];
		api.getIconUsage.mockResolvedValue(u);
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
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
		expect(showOnDashboard).toHaveBeenLastCalledWith(expect.objectContaining({ kind: 'folder', id: 'f9', folderIds: ['f9'], tabId: 'tab1' }));
		await fireEvent.click(within(rows[2]).getByRole('button', { name: 'Locate Home' }));
		expect(goto).toHaveBeenLastCalledWith('/home');
	});

	it('more than 5 places: the first 5, then "Show all n"; "Show fewer" folds back', async () => {
		const u = structuredClone(usage);
		u.icons.ia = Array.from({ length: 12 }, (_, i) => ({
			kind: 'tile', id: `t${i}`, name: `Tile ${i}`, dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home', tabId: 'tab1', tab: 'Main'
		}));
		api.getIconUsage.mockResolvedValue(u);
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		const a = card('Alpha <b>bold</b>');
		expect(placeRows(a)).toHaveLength(5);
		const more = within(a).getByRole('button', { name: 'Show all 12' });
		await fireEvent.click(more);
		expect(placeRows(a)).toHaveLength(12);
		expect(more.getAttribute('aria-expanded')).toBe('true');
		await fireEvent.click(within(a).getByRole('button', { name: 'Show fewer' }));
		expect(placeRows(a)).toHaveLength(5);
	});

	it('search filters by name, or by a place that uses the icon, and says when nothing matches', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		// "Box" is the folder Jelly is in, and "Media" a dashboard: both find Alpha, which they use.
		for (const q of ['box', 'media']) {
			await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: q } });
			expect([...rowsOf(screen.getByRole('list', { name: 'Your icons' }))].map((r) => r.getAttribute('data-icon-id'))).toEqual(['ia']);
		}
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'brav' } });
		expect(rowsOf(screen.getByRole('list', { name: 'Your icons' }))).toHaveLength(1);
		expect(screen.queryByText(/^Showing/)).toBeNull(); // no count line under a short list; "Found n of m" says it
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'zzz' } });
		// No match (Task 67): "Nothing matches …" in both sections, each with Clear search, which empties the search.
		expect(screen.getAllByText('Nothing matches "zzz".')).toHaveLength(2);
		await fireEvent.click(screen.getAllByRole('button', { name: 'Clear search' })[0]);
		expect((screen.getByRole('searchbox', { name: 'Search' }) as HTMLInputElement).value).toBe('');
		expect(rowsOf(screen.getByRole('list', { name: 'Your icons' }))).toHaveLength(2);
	});

	it('a failed load is a visible error, never "no icons"', async () => {
		api.getIcons.mockRejectedValue(new Error('HOPS hit an error'));
		render(Page);
		const alert = await screen.findByRole('alert');
		expect(alert.textContent).toContain("Couldn't load the icons: HOPS hit an error");
		expect(screen.queryByText(/No icons of your own yet/)).toBeNull();
	});

	it('a failed usage check is visible and icons say "where used: unknown", never "not used", with no list', async () => {
		api.getIconUsage.mockRejectedValue(new Error('layout unreadable'));
		render(Page);
		const alert = await screen.findByRole('alert');
		expect(alert.textContent).toContain("Couldn't work out where the icons are used: layout unreadable");
		await screen.findByRole('list', { name: 'Your icons' });
		expect(usedOf(card('Bravo'))).toBe('where used: unknown');
		expect(usedOf(card('Alpha <b>bold</b>'))).toBe('where used: unknown');
		expect(card('Alpha <b>bold</b>').querySelector('.places')).toBeNull();
		expect(screen.getByRole('list', { name: 'Your icons' }).textContent).not.toMatch(/not used/i);
	});

	it('deleting an unused icon asks once, then deletes without force', async () => {
		api.deleteIcon.mockResolvedValue(undefined);
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Bravo' }));
		await waitFor(() => expect(api.deleteIcon).toHaveBeenCalledWith('ib', { force: false }));
		expect(confirmMock.mock.calls[0][0].message).toBe("No dashboard, tab, folder or tile uses it. This can't be undone.");
	});

	it('deleting an icon in use lists the places first; Delete anyway forces', async () => {
		api.deleteIcon.mockResolvedValue(undefined);
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Alpha <b>bold</b>' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		const places = within(dlg).getByRole('list', { name: 'Where it is used' });
		expect(within(places).getAllByRole('listitem').map((l) => l.querySelector('.where')!.textContent)).toEqual([
			'Tile "Plex" on Home › Main',
			'Tile "Emby" on Media › Tab',
			'Tile "Jelly" on Home › Main, in folder "Box"'
		]);
		// Each place has Locate, as a background picture's places do (C1: one in-use question).
		expect(within(places).getAllByRole('button', { name: 'Locate' })).toHaveLength(3);
		expect(dlg.textContent).toContain('If you delete it: each of these shows no icon until you choose another one.');
		expect(within(dlg).getByRole('button', { name: 'Cancel' }).closest('.modal-footer')).toBeTruthy();
		expect(api.deleteIcon).not.toHaveBeenCalled();
		expect(confirmMock).not.toHaveBeenCalled();
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Delete anyway' }));
		await waitFor(() => expect(api.deleteIcon).toHaveBeenCalledWith('ia', { force: true }));
	});

	it('an icon a detector category or detector shows is in use too; Locate opens Settings › Discovery › Detectors (Task 80 C6)', async () => {
		api.deleteIcon.mockRejectedValue(
			new IconInUseError('in use', [
				{ kind: 'detector-category', id: 'lab', name: 'Lab', dashboard: '', dashboardId: '' },
				{ kind: 'detector', id: 'user/lab-app', name: 'Lab app', dashboard: '', dashboardId: '' }
			])
		);
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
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
		api.createIconCategory.mockResolvedValue(undefined);
		render(Page);
		await openManager();
		api.getIconCategories.mockRejectedValue(new Error('the server is busy'));
		const form = document.querySelector('[data-category-add-form]') as HTMLElement;
		await fireEvent.input(within(form).getByLabelText('New category name'), { target: { value: 'Pets' } });
		await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
		const err = await within(form).findByTestId('category-reload-error');
		expect(err.textContent).toBe(`Added "Pets", but the list couldn't be reloaded: the server is busy. Reload the page to see it.`);
		expect(form.textContent).not.toContain("Couldn't add");
		expect(screen.queryByRole('dialog', { name: /^Edit category: / })).toBeNull();
	});

	it('a changed icon is sent: Add a category (createIconCategory, no icon) and Edit… (updateIconCategory) (Task 82 fix round 1, Task 85)', async () => {
		api.createIconCategory.mockResolvedValue(undefined);
		api.updateIconCategory.mockResolvedValue(undefined);
		render(Page);
		await openManager();
		const form = document.querySelector('[data-category-add-form]') as HTMLElement;
		await fireEvent.input(within(form).getByLabelText('New category name'), { target: { value: 'Pets' } });
		await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
		await waitFor(() => expect(api.createIconCategory).toHaveBeenCalledWith(expect.objectContaining({ name: 'Pets', icon: '' })));
		// The added category isn't in this test's reloaded list: a visible error, never silence (Task 85).
		expect((await screen.findByTestId('category-added-missing')).textContent).toContain('"Pets" was added');

		await fireEvent.click(screen.getByRole('button', { name: 'Edit category Spare' }));
		const editDlg = await screen.findByRole('dialog', { name: /^Edit category: / });
		await fireEvent.click(within(editDlg).getByRole('button', { name: /Edit icon/ }));
		const editor = await screen.findByRole('dialog', { name: 'Icon for icon category "Spare"' });
		await fireEvent.input(within(editor).getByRole('combobox'), { target: { value: 'mdi:one' } });
		await fireEvent.click(within(editor).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Icon for icon category "Spare"' })).toBeNull());
		await fireEvent.click(within(editDlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.updateIconCategory).toHaveBeenCalledWith('spare', { icon: 'mdi:one' }));
	});

	it('an icon an icon category or background category shows is in use too, with Locate to its Settings page (Task 82)', async () => {
		api.deleteIcon.mockRejectedValue(
			new IconInUseError('in use', [
				{ kind: 'icon-category', id: 'pets', name: 'Pets', dashboard: '', dashboardId: '' },
				{ kind: 'background-category', id: 'b1', name: 'Holidays', dashboard: '', dashboardId: '' }
			])
		);
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Bravo' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		const places = within(dlg).getByRole('list', { name: 'Where it is used' });
		expect(within(places).getAllByRole('listitem').map((l) => l.querySelector('.where')!.textContent)).toEqual([
			'Icon category "Pets" in Settings › Icons',
			'Background category "Holidays" in Settings › Backgrounds'
		]);
		await fireEvent.click(within(places).getAllByRole('button', { name: 'Locate' })[0]);
		expect(goto).toHaveBeenLastCalledWith('/settings/icons?manage=categories&category=pets');
		// Locate closes the question, even for a place on this same page (Task 87 fix round 1, I1).
		await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Delete ".*"\?$/ })).toBeNull());
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Bravo' }));
		const dlg2 = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		await fireEvent.click(within(within(dlg2).getByRole('list', { name: 'Where it is used' })).getAllByRole('button', { name: 'Locate' })[1]);
		expect(goto).toHaveBeenLastCalledWith('/settings/backgrounds?manage=categories&category=b1');
	});

	it('an icon put in use since the page loaded shows the server’s list instead of deleting', async () => {
		api.deleteIcon.mockRejectedValueOnce(
			new IconInUseError('in use', [{ kind: 'folder', name: 'New', dashboard: 'Home', dashboardId: 'd1', tab: 'Main' }])
		);
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Bravo' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		expect(dlg.textContent).toContain('Folder "New" on Home › Main');
		expect(dlg.textContent).toContain('since this list was read');
	});

	it('a failed delete is a visible error', async () => {
		api.deleteIcon.mockRejectedValue(new Error('disk full'));
		const { toast } = await import('$lib/stores/toast');
		const spy = vi.spyOn(toast, 'error');
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Bravo' }));
		await waitFor(() => expect(spy).toHaveBeenCalledWith(`Couldn't delete "Bravo": disk full`));
	});

	it('has no category choice for uploads (Task 95: every upload goes into Uploads), and says where uploads go and how to move one', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		// The Icon actions row is Upload icons, From address and Manage categories: no drop-down.
		expect(within(screen.getByRole('group', { name: 'Icon actions' })).queryByRole('combobox')).toBeNull();
		expect(document.getElementById('icons-upload-into')).toBeNull();
		expect(screen.getByTestId('upload-hint').textContent).toBe('Uploads go into Your icons › Uploads. To move one to another category, use its Edit…');
		expect(screen.getAllByText(PICTURE_RIGHTS_HINT)).toHaveLength(1);
		expect(screen.getByTestId('picture-rights-hint').textContent).toBe(PICTURE_RIGHTS_HINT);
	});

	it('uploads several files into Uploads and reports each one', async () => {
		api.uploadIcon.mockImplementation(async (f: File) => {
			if (f.name === 'broken.png') throw new Error("This picture can't be used: HOPS couldn't read it as a picture.");
			return { id: 'x', url: '/icons/x.png', name: f.name.replace(/\.png$/, ''), categoryId: 'uploads' };
		});
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		// The Category filter on another category doesn't change where an upload goes.
		await fireEvent.change(screen.getByLabelText('Category'), { target: { value: 'mine' } });
		const files = [
			new File(['a'], 'one.png', { type: 'image/png' }),
			new File(['b'], 'broken.png', { type: 'image/png' }),
			new File(['c'], 'notes.txt', { type: 'text/plain' })
		];
		const input = screen.getByLabelText('Choose icon images to upload') as HTMLInputElement;
		Object.defineProperty(input, 'files', { value: files, configurable: true });
		await fireEvent.change(input);
		await waitFor(() => expect(screen.getByText('Uploaded 1 icon; 2 failed.')).toBeTruthy());
		expect(api.uploadIcon).toHaveBeenCalledTimes(2);
		expect(api.uploadIcon.mock.calls[0][1]).toEqual({ categoryId: 'uploads', name: 'one' });
		const box = screen.getByText('Uploaded 1 icon; 2 failed.').closest('div') as HTMLElement;
		expect(box.getAttribute('role')).toBe('alert');
		expect(box.textContent).toContain("broken.png: not uploaded: This picture can't be used: HOPS couldn't read it as a picture.");
		expect(box.textContent).toContain('notes.txt: not uploaded: Not an image');
		// The library is reloaded after a successful upload.
		await waitFor(() => expect(api.getIcons).toHaveBeenCalledTimes(2));
	});

	it('an upload that lands on another page, or behind a search, is shown: the search clears, its page opens, it is marked', async () => {
		localStorage.removeItem('hops-rows-per-page:settings-icons-yours');
		const many = Array.from({ length: 60 }, (_, i) => ({
			id: `u${i}`, name: `Icon ${String(i).padStart(2, '0')}`, icon: '', categoryId: 'mine', imageUrl: `/icons/u${i}.png`, isPreset: false, createdAt: ''
		}));
		api.getIcons.mockResolvedValue(many);
		api.uploadIcon.mockImplementation(async () => {
			api.getIcons.mockResolvedValue([...many, { id: 'new', name: 'Zulu', icon: '', categoryId: 'mine', imageUrl: '/icons/new.png', isPreset: false, createdAt: '' }]);
			return { id: 'new', url: '/icons/new.png', name: 'Zulu', categoryId: 'mine' };
		});
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		const search = screen.getByRole('searchbox', { name: 'Search' }) as HTMLInputElement;
		await fireEvent.input(search, { target: { value: 'Icon 0' } });
		const input = screen.getByLabelText('Choose icon images to upload') as HTMLInputElement;
		Object.defineProperty(input, 'files', { value: [new File(['a'], 'zulu.png', { type: 'image/png' })], configurable: true });
		await fireEvent.change(input);
		const row = await waitFor(() => {
			const el = document.querySelector('[data-icon-id="new"]');
			expect(el).toBeTruthy();
			return el as HTMLElement;
		});
		expect(search.value).toBe('');
		expect(screen.getByRole('navigation', { name: 'Your icons pages' }).textContent).toContain('Page 2 of 2');
		await waitFor(() => expect(row.getAttribute('data-copy-hit')).toMatch(/^(pulse|still)$/));
	});

	it('Clear search puts focus back in the Search box', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		const search = screen.getByRole('searchbox', { name: 'Search' }) as HTMLInputElement;
		await fireEvent.input(search, { target: { value: 'zzz' } });
		await fireEvent.click(screen.getAllByRole('button', { name: 'Clear search' })[0]);
		await waitFor(() => expect(document.activeElement).toBe(search));
	});

	it('rename and recategorise save only what changed', async () => {
		api.updateIcon.mockResolvedValue(undefined);
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit Bravo' }));
		const dlg = await screen.findByRole('dialog', { name: /Edit icon/ });
		await fireEvent.input(within(dlg).getByLabelText('Name'), { target: { value: '  Bravo 2 ' } });
		await fireEvent.change(within(dlg).getByLabelText('Category'), { target: { value: 'spare' } });
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.updateIcon).toHaveBeenCalledWith('ib', { name: 'Bravo 2', categoryId: 'spare' }));
	});

	it('an empty name is refused before saving', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit Bravo' }));
		const dlg = await screen.findByRole('dialog', { name: /Edit icon/ });
		await fireEvent.input(within(dlg).getByLabelText('Name'), { target: { value: '   ' } });
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		expect(within(dlg).getByRole('alert').textContent).toMatch(/can't be empty/);
		expect(api.updateIcon).not.toHaveBeenCalled();
	});

	it('categories: counts, add, rename, and delete with reassignment', async () => {
		api.createIconCategory.mockResolvedValue(undefined);
		api.updateIconCategory.mockResolvedValue(undefined);
		api.deleteIconCategory.mockResolvedValue(undefined);
		render(Page);
		const list = await openManager();
		const rows = within(list).getAllByRole('listitem');
		expect(rows.map((r) => r.querySelector('.cat-name')?.textContent)).toEqual(['Mine', 'Spare']);
		expect(rows[0].textContent).toContain('1 icon');
		expect(rows[1].textContent).toContain('0 icons');

		await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: 'Fresh' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
		await waitFor(() => expect(api.createIconCategory).toHaveBeenCalled());
		// A category's icon is optional (Task 87): a new one starts with no icon.
		expect(api.createIconCategory.mock.calls[0][0]).toMatchObject({ name: 'Fresh', icon: '', order: 22 });

		// Edit… opens the one Edit category dialog: Name and Icon, Cancel and Save.
		await fireEvent.click(screen.getByRole('button', { name: 'Edit category Spare' }));
		const editDlg = await screen.findByRole('dialog', { name: /^Edit category: / });
		expect(within(editDlg).getByText('Icon')).toBeTruthy();
		await fireEvent.input(within(editDlg).getByLabelText('Name'), { target: { value: 'Extra' } });
		await fireEvent.click(within(editDlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.updateIconCategory).toHaveBeenCalledWith('spare', { name: 'Extra' }));

		await fireEvent.click(screen.getByRole('button', { name: 'Delete category Mine' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		expect(dlg.textContent).toContain('"Mine" has 1 icon');
		await fireEvent.change(within(dlg).getByLabelText('Move its icons to'), { target: { value: 'spare' } });
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Move icons and delete' }));
		await waitFor(() => expect(api.deleteIconCategory).toHaveBeenCalledWith('mine', { moveTo: 'spare' }));
	});

	it('an empty category is deleted after a plain confirmation; a duplicate name is refused', async () => {
		api.deleteIconCategory.mockResolvedValue(undefined);
		render(Page);
		await openManager();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete category Spare' }));
		await waitFor(() => expect(api.deleteIconCategory).toHaveBeenCalledWith('spare', {}));
		await fireEvent.input(screen.getByLabelText('New category name'), { target: { value: 'containers' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add category' }));
		expect((await screen.findByText(/There is already a category called "containers"/)).getAttribute('role')).toBe('alert');
		expect(api.createIconCategory).not.toHaveBeenCalled();
	});

	it('a category that gained icons since loading asks where they go', async () => {
		api.deleteIconCategory.mockRejectedValueOnce(new CategoryNotEmptyError('has icons', 4));
		render(Page);
		await openManager();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete category Spare' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		expect(dlg.textContent).toContain('"Spare" has 4 icons');
	});

	it('uploads go to the built-in Uploads category', async () => {
		api.uploadIcon.mockResolvedValue({ id: 'x', url: '/icons/x.png', name: 'one', categoryId: 'uploads' });
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		const input = screen.getByLabelText('Choose icon images to upload') as HTMLInputElement;
		Object.defineProperty(input, 'files', { value: [new File(['a'], 'one.png', { type: 'image/png' })], configurable: true });
		await fireEvent.change(input);
		await waitFor(() => expect(api.uploadIcon).toHaveBeenCalled());
		expect(api.uploadIcon.mock.calls[0][1]).toEqual({ categoryId: 'uploads', name: 'one' });
	});

	it('deleting a category offers Uploads for its icons first', async () => {
		render(Page);
		await openManager();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete category Mine' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		expect((within(dlg).getByLabelText('Move its icons to') as HTMLSelectElement).value).toBe('uploads');
	});

	it('a failed usage refresh marks every "where used" as possibly out of date', async () => {
		api.getIconUsage.mockResolvedValueOnce(structuredClone(usage)).mockRejectedValueOnce(new Error('timed out'));
		api.getIcons
			.mockResolvedValueOnce(structuredClone(icons))
			.mockResolvedValue([...structuredClone(icons), { id: 'ic', name: 'Charlie', icon: '', categoryId: 'uploads', imageUrl: '/icons/c.png', isPreset: false, createdAt: '' }]);
		api.uploadIcon.mockResolvedValue({ id: 'ic', url: '/icons/c.png', name: 'Charlie', categoryId: 'uploads' });
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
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

	it('the offline note links to Global settings › Uploads', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		const link = screen.getByRole('link', { name: 'Settings › Global settings › Uploads' });
		expect(link.getAttribute('href')).toBe('/settings/global#uploads');
		const note = () => document.querySelector('.offline-note')?.textContent?.replace(/\s+/g, ' ');
		await waitFor(() =>
			expect(note()).toContain(
				'The built-in icons (3 app icons, 3 Material Design icons, 1 Simple Icons and 2,060 Font Awesome icons) all work with no internet. Your own icons are kept in HOPS too.'
			)
		);
		expect(screen.queryByRole('alert')).toBeNull();
		// Task 171: no icon needs the internet, so the page never says one does.
		expect(document.body.textContent).not.toMatch(/Online only|needs the internet|need the internet/);
	});

	it('counts that could not be loaded say so, never 0', async () => {
		api.getPackagedIcons.mockRejectedValue(new Error('server down'));
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		await waitFor(() =>
			expect(document.querySelector('.offline-note')?.textContent).toContain("the app icons couldn't be counted (server down)")
		);
		expect(screen.getByText(/Couldn't load the Dashboard Icons list: server down\./)).toBeTruthy();
		// The library's Dashboard Icons are still listed.
		expect(within(screen.getByRole('list', { name: 'Built-in icons' })).getByText('Docker')).toBeTruthy();
		// The Category list shows no counts (they would be too low), never wrong ones.
		const cat = screen.getByLabelText('Category') as HTMLSelectElement;
		expect([...cat.options].some((o) => /\(\d/.test(o.textContent ?? ''))).toBe(false);
		expect(cat.options[0].textContent).toBe('All categories');
	});

	it('the page\'s own symbols that did not load are said, not shown as "0 icons bundled"', async () => {
		bundled.names = [];
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		expect(screen.getByRole('alert').textContent).toContain("HOPS's own symbols didn't load with this page, so each is fetched from HOPS as it shows and may appear slowly. Reload the page.");
	});

	it('Material Design and Simple Icons that could not be counted say so, never 0 (Task 171)', async () => {
		names.load.mockRejectedValue(new Error('chunk missing'));
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		await waitFor(() =>
			expect(document.querySelector('.offline-note')?.textContent).toContain("the Material Design and Simple Icons couldn't be counted (chunk missing)")
		);
		expect(document.querySelector('.offline-note')?.textContent).toContain('Every built-in icon works with no internet');
	});

	describe('packaged icons', () => {
		const list = () => screen.findByRole('list', { name: 'Built-in icons' });
		const pcard = (key: string) => document.querySelector(`[data-key="${key}"]`) as HTMLElement;

		it('lists every source with its set; read-only; no icon is marked as needing the internet (Task 171)', async () => {
			render(Page);
			const l = await list();
			await waitFor(() => expect(pcard('simple-icons:plex')).toBeTruthy());
			expect(pcard('dashboard:plex').textContent).toContain('Dashboard Icons');
			expect(pcard('dashboard:docker').textContent).toContain('Docker');
			expect(pcard('dashboard:docker').textContent).toContain('Containers');
			expect(pcard('preset:containers-generic').textContent).toContain('Icon library');
			expect(pcard('mdi:one').textContent).toContain('Material Design');
			expect(pcard('mdi:plex').textContent).toContain('Material Design');
			expect(l.textContent).not.toMatch(/Online only|Offline/);
			expect(document.querySelector('[data-online-tip]')).toBeNull();
			expect(pcard('simple-icons:plex').textContent).toContain('Simple Icons');
			expect(within(l).queryAllByRole('button', { name: /Edit|Delete|Rename/ })).toHaveLength(0);
			expect(within(l).getByRole('button', { name: 'Copy name mdi:plex' })).toBeTruthy();
		});

		it('one search across the sources, Dashboard Icons first; the Source chips narrow it', async () => {
			render(Page);
			await list();
			await waitFor(() => expect(pcard('simple-icons:plex')).toBeTruthy());
			await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'plex' } });
			const keys = () => [...document.querySelectorAll('[aria-label="Built-in icons"] [data-key]')].map((e) => e.getAttribute('data-key'));
			expect(keys()).toEqual(['dashboard:plex', 'mdi:plex', 'simple-icons:plex']);
			// Source is the one chip look (Task 67), each chip with how many that set holds in all.
			const chips = screen.getByRole('group', { name: 'Source' });
			const chip = (name: string) => within(chips).getByRole('button', { name: new RegExp(`^${name} \\d+ in all$`) });
			expect(chip('All').getAttribute('aria-pressed')).toBe('true');
			await fireEvent.click(chip('Simple Icons'));
			expect(chip('Simple Icons').getAttribute('aria-pressed')).toBe('true');
			expect(keys()).toEqual(['simple-icons:plex']);
			await fireEvent.click(chip('Icon library'));
			expect(screen.getByText('Nothing matches "plex" in Icon library.')).toBeTruthy();
			// Clear filters resets the search and the chips.
			await fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
			expect(chip('All').getAttribute('aria-pressed')).toBe('true');
			expect((screen.getByRole('searchbox', { name: 'Search' }) as HTMLInputElement).value).toBe('');
		});

		it('shows one page at a time with the shared pager: 50 rows by default, Rows per page beside it', async () => {
			localStorage.removeItem('hops-rows-per-page:settings-icons-packaged');
			names.load.mockResolvedValue({ suggest: Array.from({ length: 120 }, (_, i) => `mdi:n${i}`), known: new Set() });
			render(Page);
			await list();
			await waitFor(() => expect(screen.getAllByText(/^Showing 1–50 of 1/).length).toBeGreaterThan(0));
			expect(document.querySelectorAll('[aria-label="Built-in icons"] > li')).toHaveLength(50);
			const nav = screen.getByRole('navigation', { name: 'Built-in icons pages' });
			await fireEvent.click(within(nav).getByRole('button', { name: 'Next page' }));
			expect(screen.getAllByText(/^Showing 51–100 of/).length).toBeGreaterThan(0);
			expect(within(nav).getByRole('button', { name: 'Page 2' }).getAttribute('aria-current')).toBe('page');
			await fireEvent.change(screen.getByLabelText('Rows per page'), { target: { value: '25' } });
			expect(document.querySelectorAll('[aria-label="Built-in icons"] > li')).toHaveLength(25);
			expect(screen.getAllByText(/^Showing 51–75 of/).length).toBeGreaterThan(0); // the first row stays on screen
			expect(localStorage.getItem('hops-rows-per-page:settings-icons-packaged')).toBe('25');
			// One "Showing" for the section: the pager's.
			const sec = screen.getByRole('region', { name: /^Built-in icons/ });
			expect(within(sec).getAllByText(/Showing/)).toHaveLength(1);
			localStorage.removeItem('hops-rows-per-page:settings-icons-packaged');
		});

		it('says where a packaged icon is used, and "unknown" without the usage', async () => {
			api.getIconUsage.mockResolvedValue({
				...structuredClone(usage),
				packaged: {
					images: {
						'/api/icons/dashboard/plex.svg': [
							{ kind: 'tile', id: 't1', name: 'Plex', dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home', tabId: 'tab1', tab: 'Main' },
							{ kind: 'tile', id: 't2', name: 'P2', dashboard: 'Home', dashboardId: 'd1', dashboardPath: '/home', tabId: 'tab1', tab: 'Main' }
						]
					},
					names: {}
				}
			});
			render(Page);
			await list();
			await waitFor(() => expect(usedOf(pcard('dashboard:plex'))).toBe('used by 2 tiles'));
			// Listed under it like Your icons, each tile with Locate and Edit….
			const rows = placeRows(pcard('dashboard:plex'));
			expect(rows.map(placeText)).toEqual([['Plex', 'Home › Main'], ['P2', 'Home › Main']]);
			expect(within(rows[0]).getAllByRole('button').map((b) => b.textContent?.trim())).toEqual(['Locate', 'Edit…']);
			expect(usedOf(pcard('dashboard:docker'))).toBe('not used');
			expect(placeRows(pcard('dashboard:docker'))).toHaveLength(0);
		});

		it('without the packaged usage, packaged icons say "unknown"', async () => {
			render(Page);
			await list();
			await waitFor(() => expect(usedOf(pcard('dashboard:plex'))).toBe('where used: unknown'));
		});

		it('no "Built-in categories" list: their counts are in the Category list, which filters packaged icons too', async () => {
			render(Page);
			await list();
			expect(screen.queryByRole('list', { name: 'Built-in categories' })).toBeNull();
			expect(screen.queryByText('Built-in categories', { selector: 'h4' })).toBeNull();
			expect(screen.queryByLabelText('Built-in category')).toBeNull();
			expect(screen.queryByLabelText('Search built-in icons')).toBeNull();
			const cat = screen.getByLabelText('Category') as HTMLSelectElement;
			// Containers: Bravo (yours) + Docker, its copy docker-dark (Task 154: listed with its logo) and Container (packaged).
			await waitFor(() => expect([...cat.options].map((o) => o.textContent)).toContain('Containers (4)'));
			await fireEvent.change(cat, { target: { value: 'containers' } });
			const keys = [...document.querySelectorAll('[aria-label="Built-in icons"] [data-key]')].map((e) => e.getAttribute('data-key'));
			expect(keys).toEqual(['dashboard:docker', 'dashboard:docker-dark', 'preset:containers-generic']);
			// The heading keeps the total; no count line under a short list (rulebook 47 as amended).
			expect(document.querySelectorAll('[data-showing]')).toHaveLength(0);
			await fireEvent.change(cat, { target: { value: 'spare' } });
			expect(screen.getAllByText('Nothing matches this filter.')).toHaveLength(2);
			expect(screen.getAllByRole('button', { name: 'Clear filters' })).toHaveLength(2);
		});

		describe('Material Design and Font Awesome categories, under Source (Task 149)', () => {
			const keys = () => [...document.querySelectorAll('[aria-label="Built-in icons"] [data-key]')].map((e) => e.getAttribute('data-key'));
			const chip = (name: string) => within(screen.getByRole('group', { name: 'Source' })).getByRole('button', { name: new RegExp(`^${name} \\d+ in all$`) });
			const opts = (sel: HTMLSelectElement) => [...sel.options].map((o) => o.textContent);
			const faNames = ['fa6-solid:cat', 'fa6-solid:dog', 'fa6-solid:star', 'fa6-regular:cat', 'fa6-brands:steam', 'fa6-brands:github'];
			beforeEach(() => {
				names.load.mockResolvedValue({ suggest: ['mdi:one', 'mdi:two', 'mdi:plex', 'simple-icons:plex', ...faNames], known: new Set() });
			});

			it('shown only for Material Design and Font Awesome: the set\'s categories A–Z with counts, All first, Not in a category last', async () => {
				render(Page);
				await list();
				await waitFor(() => expect(pcard('fa6-brands:steam')).toBeTruthy());
				// Dashboard Icons has its own list too since Task 150.
				for (const s of ['All', 'Icon library', 'Simple Icons']) {
					await fireEvent.click(chip(s));
					expect(document.querySelector('[data-set-category]')).toBeNull();
				}
				await fireEvent.click(chip('Font Awesome'));
				const sel = (await screen.findByLabelText('Font Awesome category')) as HTMLSelectElement;
				// Animals merges the solid and regular styles: 3 icons, each style's its own; All is the Source button's count.
				expect(opts(sel)).toEqual(['All Font Awesome icons (6)', 'Animals (3)', 'Games (1)', 'Not in a category (2)']);
				expect(chip('Font Awesome').textContent).toContain('6');
				expect(screen.getByText('An icon can be in more than one category, so these counts can add up to more than All.')).toBeTruthy();
				await fireEvent.click(chip('Material Design'));
				const mdi = (await screen.findByLabelText('Material Design category')) as HTMLSelectElement;
				// plex is in both Animal and Nature.
				expect(opts(mdi)).toEqual(['All Material Design icons (3)', 'Animal (2)', 'Nature (1)', 'Not in a category (1)']);
				expect(screen.queryByLabelText('Font Awesome category')).toBeNull();
				// Loaded only when its Source was chosen.
				// Loaded only when its Source was chosen (Task 154: the server puts app icons in categories, so the
				// page no longer reads the Dashboard Icons list for that).
				expect(setData.load.mock.calls.map((c) => c[0])).toEqual(['font-awesome', 'mdi']);
			});

			it('narrows the list, with Search and the main Category list (AND); the main Category list is unchanged', async () => {
				render(Page);
				await list();
				await waitFor(() => expect(pcard('fa6-brands:steam')).toBeTruthy());
				const cat = screen.getByLabelText('Category') as HTMLSelectElement;
				const before = opts(cat);
				await fireEvent.click(chip('Font Awesome'));
				const sel = (await screen.findByLabelText('Font Awesome category')) as HTMLSelectElement;
				await fireEvent.change(sel, { target: { value: 'Animals' } });
				expect(keys()).toEqual(['fa6-regular:cat', 'fa6-solid:cat', 'fa6-solid:dog']);
				await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'dog' } });
				expect(keys()).toEqual(['fa6-solid:dog']);
				// Font Awesome Solid is in Symbols (Task 153), so No category holds none of it.
				await fireEvent.change(cat, { target: { value: '__symbols__' } });
				expect(keys()).toEqual(['fa6-solid:dog']);
				await fireEvent.change(cat, { target: { value: '__none__' } });
				expect(keys()).toEqual([]);
				await fireEvent.change(cat, { target: { value: 'containers' } });
				expect(keys()).toEqual([]);
				expect(opts(cat)).toEqual(before);
				await fireEvent.change(cat, { target: { value: '' } });
				await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: '' } });
				await fireEvent.change(sel, { target: { value: '__none__' } });
				expect(keys()).toEqual(['fa6-brands:github', 'fa6-solid:star']);
			});

			it('switching Source hides it and clears its choice; Clear filters resets it too', async () => {
				render(Page);
				await list();
				await waitFor(() => expect(pcard('fa6-brands:steam')).toBeTruthy());
				await fireEvent.click(chip('Font Awesome'));
				let sel = (await screen.findByLabelText('Font Awesome category')) as HTMLSelectElement;
				await fireEvent.change(sel, { target: { value: 'Games' } });
				expect(keys()).toEqual(['fa6-brands:steam']);
				await fireEvent.click(chip('All'));
				expect(screen.queryByLabelText('Font Awesome category')).toBeNull();
				expect(keys()).toContain('mdi:one');
				await fireEvent.click(chip('Font Awesome'));
				sel = (await screen.findByLabelText('Font Awesome category')) as HTMLSelectElement;
				expect(sel.value).toBe('');
				await fireEvent.change(sel, { target: { value: 'Games' } });
				await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'cat' } });
				expect(screen.getByText('Nothing matches "cat" in Font Awesome › Games.')).toBeTruthy();
				await fireEvent.click(within(screen.getByRole('region', { name: /^Built-in icons/ })).getByRole('button', { name: 'Clear filters' }));
				expect(chip('All').getAttribute('aria-pressed')).toBe('true');
				expect(screen.queryByLabelText('Font Awesome category')).toBeNull();
				await fireEvent.click(chip('Font Awesome'));
				expect(((await screen.findByLabelText('Font Awesome category')) as HTMLSelectElement).value).toBe('');
			});

			it('categories that could not be loaded are said, with Retry; never an empty list or 0 counts', async () => {
				const ok = failSetCategories('mdi');
				render(Page);
				await list();
				await fireEvent.click(chip('Material Design'));
				await waitFor(() => expect(screen.getByText(/Material Design categories couldn't be loaded \(chunk missing\)\./)).toBeTruthy());
				expect(screen.queryByLabelText('Material Design category')).toBeNull();
				ok();
				await fireEvent.click(screen.getByRole('button', { name: 'Retry the Material Design categories' }));
				expect(await screen.findByLabelText('Material Design category')).toBeTruthy();
				expect(screen.queryByText(/categories couldn't be loaded/)).toBeNull();
			});
		});

		describe('Task 150: Dashboard Icons category, Brands, and the no-match wording', () => {
			const keys = () => [...document.querySelectorAll('[aria-label="Built-in icons"] [data-key]')].map((e) => e.getAttribute('data-key'));
			const chip = (name: string) => within(screen.getByRole('group', { name: 'Source' })).getByRole('button', { name: new RegExp(`^${name} \\d+ in all$`) });
			const opts = (sel: HTMLSelectElement) => [...sel.options].map((o) => o.textContent);
			const search = (v: string) => fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: v } });
			beforeEach(() => {
				names.load.mockResolvedValue({
					suggest: ['mdi:one', 'mdi:two', 'mdi:plex', 'simple-icons:plex', 'simple-icons:steam', 'fa6-solid:cat', 'fa6-brands:github'],
					known: new Set()
				});
			});

			it('Dashboard Icons has its own category list, counted like the others; choosing one narrows the list', async () => {
				render(Page);
				await list();
				await waitFor(() => expect(pcard('simple-icons:steam')).toBeTruthy());
				await fireEvent.click(chip('Dashboard Icons'));
				const sel = (await screen.findByLabelText('Dashboard Icons category')) as HTMLSelectElement;
				// docker, docker-dark and plex; plex is in two categories; docker-dark in none.
				expect(opts(sel)).toEqual(['All Dashboard Icons icons (3)', 'Media (1)', 'Smart home (2)', 'Not in a category (1)']);
				expect(chip('Dashboard Icons').textContent).toContain('3');
				await fireEvent.change(sel, { target: { value: 'Smart home' } });
				expect(keys()).toEqual(['dashboard:docker', 'dashboard:plex']);
				await fireEvent.change(sel, { target: { value: '__none__' } });
				expect(keys()).toEqual(['dashboard:docker-dark']);
			});

			it('Dashboard Icons categories that could not be loaded are said, with Retry', async () => {
				const ok = failSetCategories('dashboard');
				render(Page);
				await list();
				await fireEvent.click(chip('Dashboard Icons'));
				await waitFor(() => expect(screen.getByText(/Dashboard Icons categories couldn't be loaded \(chunk missing\)\./)).toBeTruthy());
				expect(screen.queryByLabelText('Dashboard Icons category')).toBeNull();
				// Said once (Built-in icons' own message, with Source Dashboard Icons), with one Retry.
				expect(screen.getAllByRole('button', { name: 'Retry the Dashboard Icons categories' })).toHaveLength(1);
				ok();
				await fireEvent.click(screen.getByRole('button', { name: 'Retry the Dashboard Icons categories' }));
				expect(await screen.findByLabelText('Dashboard Icons category')).toBeTruthy();
			});

			it('no counts (and no note about them) until the full name lists are read', async () => {
				let finish: (v: unknown) => void = () => {};
				names.load.mockReturnValue(new Promise((r) => (finish = r)));
				render(Page);
				await list();
				await fireEvent.click(chip('Material Design'));
				const sel = (await screen.findByLabelText('Material Design category')) as HTMLSelectElement;
				expect(opts(sel)).toEqual(['All Material Design icons', 'Animal', 'Nature', 'Not in a category']);
				expect(screen.queryByText(/these counts can add up/)).toBeNull();
				const cat = screen.getByLabelText('Category') as HTMLSelectElement;
				expect(opts(cat).some((o) => /\(\d/.test(o ?? ''))).toBe(false);
				expect(screen.queryByText(/Counts aren't shown/)).toBeNull(); // still loading: nothing failed
				finish({ suggest: ['mdi:one', 'mdi:two', 'mdi:plex'], known: new Set() });
				await waitFor(() => expect(opts(sel)[0]).toBe('All Material Design icons (3)'));
				expect(screen.getByText(/these counts can add up/)).toBeTruthy();
				await waitFor(() => expect(opts(cat)[0]).toMatch(/^All categories \(\d+\)$/));
			});

			it('name lists that failed: no counts in the Category list, and a line under it says why (with Retry below)', async () => {
				names.load.mockRejectedValue(new Error('chunk missing'));
				render(Page);
				await list();
				await waitFor(() => expect(screen.getByText("Counts aren't shown: the built-in icon lists couldn't be loaded. See Built-in icons below for Retry.")).toBeTruthy());
				const cat = screen.getByLabelText('Category') as HTMLSelectElement;
				expect(opts(cat).some((o) => /\(\d/.test(o ?? ''))).toBe(false);
				expect(screen.getByRole('button', { name: 'Retry the icon name lists' })).toBeTruthy();
				// Retry that works: the counts come back and the line goes.
				names.load.mockResolvedValue({ suggest: ['mdi:one', 'simple-icons:plex'], known: new Set() });
				await fireEvent.click(screen.getByRole('button', { name: 'Retry the icon name lists' }));
				await waitFor(() => expect(opts(cat)[0]).toMatch(/^All categories \(\d+\)$/));
				expect(screen.queryByText(/Counts aren't shown/)).toBeNull();
			});

			it('Brands in the main Category list: Simple Icons and Font Awesome brands only, none of yours; the list still adds up', async () => {
				render(Page);
				await list();
				const cat = screen.getByLabelText('Category') as HTMLSelectElement;
				await waitFor(() => expect(opts(cat)).toContain('Brands (3)'));
				// A–Z among the categories, in the Categories group, before No category.
				const rest = [...(cat.querySelector('optgroup[data-separator]') as HTMLOptGroupElement).querySelectorAll('option')].map((o) => o.textContent);
				expect(rest).toEqual(['Brands (3)', 'Containers (4)', 'Mine (1)', 'Spare (0)', expect.stringMatching(/^Symbols \(\d+\)$/), expect.stringMatching(/^No category \(\d+\)$/)]);
				const n = (o: HTMLOptionElement) => Number(o.textContent!.match(/\(([\d,]+)\)$/)![1].replace(/,/g, ''));
				expect([...cat.options].slice(1).reduce((t, o) => t + n(o), 0)).toBe(n(cat.options[0]));
				await fireEvent.change(cat, { target: { value: '__brands__' } });
				expect(keys()).toEqual(['simple-icons:plex', 'simple-icons:steam', 'fa6-brands:github']);
				expect(screen.queryByRole('list', { name: 'Your icons' })).toBeNull();
				// No category no longer holds them (nor, since Task 153, the symbols).
				await fireEvent.change(cat, { target: { value: '__none__' } });
				expect(keys()).not.toContain('simple-icons:plex');
				expect(keys()).not.toContain('fa6-brands:github');
				expect(keys()).not.toContain('fa6-solid:cat');
				expect(keys()).toEqual(['dashboard:plex']); // docker-dark is with its logo (Task 154)
			});

			it('Brands is never offered where an icon\'s category is chosen (Edit…)', async () => {
				render(Page);
				await screen.findByRole('list', { name: 'Your icons' });
				await fireEvent.click(screen.getByRole('button', { name: 'Edit Bravo' }));
				const dlg = await screen.findByRole('dialog', { name: /Edit icon/ });
				const sel = within(dlg).getByLabelText('Category') as HTMLSelectElement;
				expect([...sel.options].map((o) => o.value)).not.toContain('__brands__');
				expect(opts(sel).some((o) => /^Brands/.test(o ?? ''))).toBe(false);
			});

			it('one of yours called Brands too: both show, the built-in one as "Brands (built-in)"', async () => {
				api.getIconCategories.mockResolvedValue([...structuredClone(cats), { id: 'mybrands', name: 'brands', icon: '', order: 30, isPreset: false, createdAt: '' }]);
				render(Page);
				await list();
				const cat = screen.getByLabelText('Category') as HTMLSelectElement;
				await waitFor(() => expect(opts(cat)).toContain('Brands (built-in) (3)'));
				expect(opts(cat)).toContain('brands (0)');
				await search('zz');
				await fireEvent.change(cat, { target: { value: '__brands__' } });
				expect(screen.getAllByText('Nothing matches "zz" in Brands (built-in).').length).toBeGreaterThan(0);
			});

			it('"Nothing matches" names each choice in words, never a reserved value', async () => {
				render(Page);
				await list();
				await waitFor(() => expect(pcard('simple-icons:steam')).toBeTruthy());
				const cat = screen.getByLabelText('Category') as HTMLSelectElement;
				await search('zz');
				await fireEvent.change(cat, { target: { value: '__none__' } });
				// Both sections.
				expect(screen.getAllByText('Nothing matches "zz" in icons with no category.')).toHaveLength(2);
				await fireEvent.click(chip('Material Design'));
				expect(screen.getByText('Nothing matches "zz" in Material Design icons with no category.')).toBeTruthy();
				await fireEvent.change(cat, { target: { value: '__brands__' } });
				expect(screen.getAllByText('Nothing matches "zz" in Brands.').length).toBeGreaterThan(0);
				await fireEvent.change(cat, { target: { value: '' } });
				await fireEvent.click(chip('Font Awesome'));
				const sel = (await screen.findByLabelText('Font Awesome category')) as HTMLSelectElement;
				await fireEvent.change(sel, { target: { value: '__none__' } });
				expect(screen.getByText('Nothing matches "zz" in Font Awesome icons not in a category.')).toBeTruthy();
				expect(document.body.textContent).not.toMatch(/__none__|__brands__|in Not in a category/);
			});
		});

		describe('Task 153: Symbols, and Dashboard Icons in HOPS categories', () => {
			const keys = () => [...document.querySelectorAll('[aria-label="Built-in icons"] [data-key]')].map((e) => e.getAttribute('data-key'));
			const opts = (sel: HTMLSelectElement) => [...sel.options].map((o) => o.textContent);
			const n = (o: HTMLOptionElement) => Number(o.textContent!.match(/\(([\d,]+)\)$/)![1].replace(/,/g, ''));
			const mediaCat = { id: 'media', name: 'Media & Streaming', icon: 'mdi:play-circle', order: 1, isPreset: true, createdAt: '' };
			beforeEach(() => {
				names.load.mockResolvedValue({
					suggest: ['mdi:one', 'mdi:two', 'simple-icons:plex', 'fa6-solid:cat', 'fa6-regular:cat', 'fa6-brands:github'],
					known: new Set()
				});
			});

			it('Symbols: Material Design and Font Awesome Solid and Regular only, A–Z among the categories; the list adds up', async () => {
				render(Page);
				await list();
				const cat = screen.getByLabelText('Category') as HTMLSelectElement;
				await waitFor(() => expect(opts(cat).some((o) => /^Symbols \(\d+\)$/.test(o ?? ''))).toBe(true));
				const rest = [...(cat.querySelector('optgroup[data-separator]') as HTMLOptGroupElement).querySelectorAll('option')].map((o) => o.textContent);
				expect(rest.at(-2)).toMatch(/^Symbols \(\d+\)$/);
				expect(rest.at(-1)).toMatch(/^No category \(\d+\)$/);
				expect([...cat.options].slice(1).reduce((t, o) => t + n(o), 0)).toBe(n(cat.options[0]));
				await fireEvent.change(cat, { target: { value: '__symbols__' } });
				const shown = keys();
				expect(shown).toEqual(expect.arrayContaining(['mdi:one', 'mdi:two', 'fa6-regular:cat', 'fa6-solid:cat']));
				expect(shown.every((k) => /^(mdi|fa6-solid|fa6-regular):/.test(k ?? ''))).toBe(true);
				expect(n([...cat.options].find((o) => o.value === '__symbols__')!)).toBe(shown.length);
				expect(screen.queryByRole('list', { name: 'Your icons' })).toBeNull();
				await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'zz' } });
				expect(screen.getAllByText('Nothing matches "zz" in Symbols.').length).toBeGreaterThan(0);
				expect(document.body.textContent).not.toMatch(/__symbols__/);
			});

			it('Symbols is never offered where an icon\'s category is chosen (Edit…)', async () => {
				render(Page);
				await screen.findByRole('list', { name: 'Your icons' });
				await fireEvent.click(screen.getByRole('button', { name: 'Edit Bravo' }));
				const dlg = await screen.findByRole('dialog', { name: /Edit icon/ });
				const sel = within(dlg).getByLabelText('Category') as HTMLSelectElement;
				expect([...sel.options].map((o) => o.value)).not.toContain('__symbols__');
				expect(opts(sel).some((o) => /^Symbols/.test(o ?? ''))).toBe(false);
			});

			it('one of yours called Symbols too: the built-in one reads "Symbols (built-in)"', async () => {
				api.getIconCategories.mockResolvedValue([...structuredClone(cats), { id: 'mysyms', name: 'Symbols', icon: '', order: 30, isPreset: false, createdAt: '' }]);
				render(Page);
				await list();
				const cat = screen.getByLabelText('Category') as HTMLSelectElement;
				await waitFor(() => expect(opts(cat).some((o) => /^Symbols \(built-in\) \(\d+\)$/.test(o ?? ''))).toBe(true));
				expect(opts(cat)).toContain('Symbols (0)');
			});

			it('a light or dark copy (no row of its own) is listed with its logo, in both the filter and the counts (Task 154)', async () => {
				// docker has a row (Containers); docker-dark is its copy; plex has no row and no copy.
				render(Page);
				await list();
				const cat = screen.getByLabelText('Category') as HTMLSelectElement;
				await waitFor(() => expect(opts(cat)).toContain('Containers (4)'));
				expect([...cat.options].slice(1).reduce((t, o) => t + n(o), 0)).toBe(n(cat.options[0]));
				await fireEvent.change(cat, { target: { value: 'containers' } });
				expect(keys()).toEqual(expect.arrayContaining(['dashboard:docker', 'dashboard:docker-dark']));
				await fireEvent.change(cat, { target: { value: '__none__' } });
				expect(keys()).toEqual(['dashboard:plex']);
			});

			it("the main list's counts don't wait for the Dashboard Icons categories (Task 154): a failure there is said once, beside Source", async () => {
				const ok = failSetCategories('dashboard');
				render(Page);
				await list();
				const cat = screen.getByLabelText('Category') as HTMLSelectElement;
				await waitFor(() => expect(opts(cat)[0]).toMatch(/^All categories \(\d+\)$/));
				expect(setData.load).not.toHaveBeenCalled();
				await fireEvent.click(within(screen.getByRole('group', { name: 'Source' })).getByRole('button', { name: /^Dashboard Icons \d+ in all$/ }));
				await waitFor(() => expect(screen.getByText(/Dashboard Icons categories couldn't be loaded \(chunk missing\)\./)).toBeTruthy());
				expect(screen.getAllByRole('button', { name: 'Retry the Dashboard Icons categories' })).toHaveLength(1);
				expect(opts(cat)[0]).toMatch(/^All categories \(\d+\)$/);
				ok();
			});

			it('Brands and Symbols are never offered where icons are moved: Delete category\'s "Move its icons to"', async () => {
				render(Page);
				await openManager();
				await fireEvent.click(screen.getByRole('button', { name: 'Delete category Mine' }));
				const del = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
				const sel = within(del).getByLabelText('Move its icons to') as HTMLSelectElement;
				expect(sel.options.length).toBeGreaterThan(1);
				const values = [...sel.options].map((o) => o.value);
				expect(values).not.toContain('__brands__');
				expect(values).not.toContain('__symbols__');
				expect(opts(sel).some((o) => /^(Brands|Symbols)/.test(o ?? ''))).toBe(false);
			});
		});

		it('a names list that failed to load is said, with the page\'s own icons still listed', async () => {
			names.load.mockRejectedValue(new Error('chunk missing'));
			render(Page);
			await list();
			await waitFor(() => expect(screen.getByText(/Couldn't load the full Material Design, Simple Icons and Font Awesome name lists: chunk missing/)).toBeTruthy());
			expect(pcard('mdi:one')).toBeTruthy();
		});
	});

	describe('Your icons (the same name, counts and From address as the icon picker)', () => {
		it('the Category list: Uploads, Discovered, the rest A–Z under "Categories", then No category, with counts across both sections; a source tag only where it adds', async () => {
			api.getIcons.mockResolvedValue([
				...structuredClone(icons),
				{ id: 'found-1', name: 'Router', icon: '', categoryId: 'found', imageUrl: '/icons/found-1.png', isPreset: false, createdAt: '' },
				// An older Iconify-name entry: not one of Your icons, so nothing counts it.
				{ id: 'old-name', name: 'Old', icon: 'mdi:one', categoryId: 'mine', isPreset: false, createdAt: '' }
			]);
			api.getIconCategories.mockResolvedValue([
				...structuredClone(cats),
				{ id: 'found', name: 'Discovered', icon: 'mdi:lan', order: -1, isPreset: true, createdAt: '' },
				{ id: 'apps', name: 'apps', icon: 'mdi:apps', order: 30, isPreset: false, createdAt: '' }
			]);
			render(Page);
			const grid = await screen.findByRole('list', { name: 'Your icons' });
			expect(screen.getByRole('heading', { name: 'Your icons (3)' })).toBeTruthy();
			expect(screen.queryByRole('group', { name: 'Show your icons by category' })).toBeNull();
			const cat = screen.getByLabelText('Category') as HTMLSelectElement;
			await waitFor(() =>
				expect([...cat.options].map((o) => o.textContent)).toEqual([
					expect.stringMatching(/^All categories \(\d+\)$/), 'Uploads (0)', 'Discovered (1)', 'apps (0)', expect.stringMatching(/^Brands \(\d+\)$/), 'Containers (4)', 'Mine (1)', 'Spare (0)', expect.stringMatching(/^Symbols \(\d+\)$/), expect.stringMatching(/^No category \(\d+\)$/)
				])
			);
			// The groups are named like the page's sections: "Your icons" (Uploads, Discovered), then "Categories"; not options.
			expect((cat.querySelector('optgroup[data-head]') as HTMLOptGroupElement).label).toBe('Your icons');
			const rest = cat.querySelector('optgroup[data-separator]') as HTMLOptGroupElement;
			expect(rest.label).toBe('Categories');
			expect(rest.previousElementSibling).toBe(cat.querySelector('optgroup[data-head]'));
			// No category is the last option, and the counts add up to All categories (Task 148).
			expect(cat.options[cat.options.length - 1].value).toBe('__none__');
			const n = (o: HTMLOptionElement) => Number(o.textContent!.match(/\(([\d,]+)\)$/)![1].replace(/,/g, ''));
			const all = n(cat.options[0]);
			expect([...cat.options].slice(1).reduce((t, o) => t + n(o), 0)).toBe(all);
			// Choosing it lists exactly the icons with no category, in both sections.
			await fireEvent.change(cat, { target: { value: '__none__' } });
			await waitFor(() => expect(screen.queryByRole('list', { name: 'Your icons' })).toBeNull());
			expect(document.querySelectorAll('[aria-label="Built-in icons"] [data-key]').length).toBeGreaterThan(0);
			await fireEvent.change(cat, { target: { value: '' } });
			// Discovered, in Discovered: said once (Task 46), never "· Discovered · Discovered".
			expect(card('Router').querySelector('.source-tag')).toBeNull();
			expect(card('Router').querySelector('.details')!.textContent!.match(/Discovered/g)).toHaveLength(1);
			// An upload filed in Containers: the tag says what the category doesn't.
			expect(card('Bravo').querySelector('.source-tag')?.textContent).toBe('Uploaded');
			await fireEvent.change(cat, { target: { value: 'found' } });
			expect(rowsOf(await screen.findByRole('list', { name: 'Your icons' }))).toHaveLength(1);
			expect(screen.getByRole('heading', { name: 'Your icons (3)' })).toBeTruthy();
			expect(pagerText('yours')).toBe(''); // no count line under a short list
		});

		it('one search at the top narrows both sections; "Found n of m" counts across both and n is what both list (the heading keeps the total)', async () => {
			render(Page);
			await screen.findByRole('list', { name: 'Your icons' });
			await waitFor(() => expect(document.querySelector('[data-key="simple-icons:plex"]')).toBeTruthy());
			expect(screen.getAllByRole('searchbox')).toHaveLength(1);
			await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'bravo' } });
			expect(screen.getByRole('heading', { name: 'Your icons (2)' })).toBeTruthy();
			expect(pagerText('yours')).toBe('');
			expect(screen.getByText('Nothing matches "bravo".')).toBeTruthy();
			const listed = () => rowsOf(screen.getByRole('list', { name: 'Your icons' })).length + document.querySelectorAll('[aria-label="Built-in icons"] [data-key]').length;
			const said = () => document.querySelector('[data-found]')!.textContent!;
			expect(said()).toMatch(/^Found 1 of [\d,]+ in Your icons and Built-in icons$/);
			expect(Number(said().match(/^Found ([\d,]+)/)![1].replace(/,/g, ''))).toBe(listed());
			await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'plex' } });
			// Your icons also match by a place that uses them (Alpha is used by the tile Plex).
			expect(pagerText('yours')).toBe('');
			expect(pagerText('packaged')).toBe('');
			// n is what the two lists show together (1 of yours + 3 built-in), m all icons in both.
			expect(said()).toMatch(/^Found 4 of [\d,]+ in Your icons and Built-in icons$/);
			expect(listed()).toBe(4);
		});

		it('hovering, focusing or Enter on a thumbnail shows a larger preview with the name and source; Escape closes it', async () => {
			render(Page);
			await screen.findByRole('list', { name: 'Your icons' });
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
			await screen.findByRole('list', { name: 'Your icons' });
			await fireEvent.click(screen.getByRole('button', { name: 'Edit Bravo' }));
			const img = (await screen.findByTestId('edit-preview')).querySelector('img') as HTMLImageElement;
			expect(img.getAttribute('width')).toBe('128');
			expect(img.getAttribute('alt')).toBe('Preview of Bravo');
		});

		it('more than 50 of your icons: the shared pager, Rows per page beside it', async () => {
			localStorage.removeItem('hops-rows-per-page:settings-icons-yours');
			api.getIcons.mockResolvedValue(
				Array.from({ length: 60 }, (_, i) => ({ id: `u${i}`, name: `Up ${String(i).padStart(2, '0')}`, icon: '', categoryId: 'uploads', imageUrl: `/icons/u${i}.png`, isPreset: false, createdAt: '' }))
			);
			api.getIconUsage.mockResolvedValue({ fetchedAt: 'now', icons: {} });
			render(Page);
			const grid = await screen.findByRole('list', { name: 'Your icons' });
			expect(rowsOf(grid)).toHaveLength(50);
			const nav = screen.getByRole('navigation', { name: 'Your icons pages' });
			await fireEvent.click(within(nav).getByRole('button', { name: 'Page 2' }));
			expect(rowsOf(grid)).toHaveLength(10);
			expect(screen.getByRole('heading', { name: 'Your icons (60)' })).toBeTruthy();
			// One count for the section: the pager's.
			const yours = screen.getByRole('region', { name: /^Your icons/ });
			expect(within(yours).getAllByText(/Showing/)).toHaveLength(1);
			expect(within(yours).getByText('Showing 51–60 of 60')).toBeTruthy();
		});

		it('50 or fewer of your icons: no pager', async () => {
			render(Page);
			await screen.findByRole('list', { name: 'Your icons' });
			expect(screen.queryByRole('navigation', { name: 'Your icons pages' })).toBeNull();
		});

		it('From address: preview, then Add puts it in Your icons; a refusal is shown in words', async () => {
			api.previewIconFromAddress.mockRejectedValueOnce(new Error("That address didn't return a picture (it returned a web page)."));
			api.previewIconFromAddress.mockResolvedValueOnce({ dataUrl: 'data:image/png;base64,AAAA', contentType: 'image/png', bytes: 3 });
			api.addIconFromAddress.mockResolvedValue({ id: 'found-2', url: '/icons/found-2.png', name: 'logo', created: true });
			render(Page);
			await screen.findByRole('list', { name: 'Your icons' });
			await fireEvent.click(screen.getByRole('button', { name: 'From address' }));
			await fireEvent.input(screen.getByLabelText("Icon's web address"), { target: { value: 'https://example.invalid/logo.png' } });
			await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
			expect((await screen.findByText("That address didn't return a picture (it returned a web page).")).getAttribute('role')).toBe('alert');
			await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
			await fireEvent.click(await screen.findByRole('button', { name: 'Add' }));
			await waitFor(() => expect(api.addIconFromAddress).toHaveBeenCalledWith('data:image/png;base64,AAAA', 'logo', 'uploads'));
		});
	});
});

// Task 96: one Manage categories button at the top, one dialog; no "Your icon categories" section at the bottom.
describe('Settings › Icons: Manage categories', () => {
	const managerOpen = () => screen.queryByRole('dialog', { name: 'Icon categories' });

	it('the button sits in the top row, after Upload icons and From address; there is no categories section on the page', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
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
		const before = api.getIconCategories.mock.calls.length;
		api.getIconCategories.mockResolvedValue([...structuredClone(cats), { id: 'new', name: 'Newer', icon: '', order: 22, isPreset: false, createdAt: '' }]);
		await fireEvent.click(within(managerOpen()!).getByRole('button', { name: /close/i }));
		await waitFor(() => expect(managerOpen()).toBeNull());
		await waitFor(() => expect(api.getIconCategories.mock.calls.length).toBeGreaterThan(before));
		const cat = screen.getByLabelText('Category') as HTMLSelectElement;
		await waitFor(() => expect([...cat.options].map((o) => o.textContent)).toEqual(expect.arrayContaining([expect.stringContaining('Newer')])));
	});

	it('a failed read after closing is said on the page (LoadError, with Retry)', async () => {
		render(Page);
		await openManager();
		api.getIconCategories.mockRejectedValue(new Error('the server is busy'));
		await fireEvent.click(within(managerOpen()!).getByRole('button', { name: /close/i }));
		expect(await screen.findByText(/Couldn't load the icons/)).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Retry the icons' })).toBeTruthy();
	});

	it('?manage=categories opens it on load (&category= marks that row); closing takes the request off the address', async () => {
		setUrl('http://localhost/settings/icons?manage=categories&category=spare');
		render(Page);
		const dlg = await screen.findByRole('dialog', { name: 'Icon categories' });
		const row = await waitFor(() => {
			const r = dlg.querySelector('[data-category-row="spare"]');
			expect(r?.hasAttribute('data-revealed')).toBe(true);
			return r!;
		});
		expect(row.textContent).toContain('Spare');
		await fireEvent.click(within(dlg).getByRole('button', { name: /close/i }));
		expect(goto).toHaveBeenCalledWith('/settings/icons', { replaceState: true, noScroll: true, keepFocus: true });
	});

	it('Escape closes it and focus goes back to the Manage categories button; Escape in Edit… closes only Edit category', async () => {
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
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
		await screen.findByRole('list', { name: 'Your icons' });
		const { iconLibrary } = await import('$lib/icons/iconLibrary');
		iconLibrary.update((l) => ({ ...l, state: 'failed', error: null }));
		await fireEvent.click(within(screen.getByRole('group', { name: 'Icon actions' })).getByRole('button', { name: 'Manage categories' }));
		const dlg = await screen.findByRole('dialog', { name: 'Icon categories' });
		expect(dlg.textContent).toContain("HOPS didn't say why");
		expect(dlg.textContent).not.toContain('unknown problem');
	});

	it('opens once on the first load, and a later address naming another category marks that row too, with the dialog open', async () => {
		setUrl('http://localhost/settings/icons?manage=categories&category=spare');
		render(Page);
		const dlg = await screen.findByRole('dialog', { name: 'Icon categories' });
		await waitFor(() => expect(dlg.querySelector('[data-category-row="spare"]')?.hasAttribute('data-revealed')).toBe(true));
		// The router's own first-load call ('enter') is the same load: no second opening.
		for (const cb of navigated.cbs) cb({ type: 'enter', to: { url: new URL('http://localhost/settings/icons?manage=categories&category=mine') } } as never);
		await new Promise((r) => setTimeout(r, 20));
		expect(dlg.querySelector('[data-category-row="mine"]')?.hasAttribute('data-revealed')).toBe(false);
		expect(screen.getAllByRole('dialog', { name: 'Icon categories' })).toHaveLength(1);
		// A later visit naming another category (Locate again) marks it, in the same open dialog.
		for (const cb of navigated.cbs) cb({ type: 'goto', to: { url: new URL('http://localhost/settings/icons?manage=categories&category=mine') } } as never);
		await waitFor(() => expect(dlg.querySelector('[data-category-row="mine"]')?.hasAttribute('data-revealed')).toBe(true));
		expect(screen.getByRole('dialog', { name: 'Icon categories' })).toBe(dlg);
	});

	it('Locate in an in-use question closes it and opens the dialog on the category (also when already on this page)', async () => {
		api.deleteIcon.mockRejectedValue(new IconInUseError('in use', [{ kind: 'icon-category', id: 'mine', name: 'Mine', dashboard: '', dashboardId: '' }]));
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Bravo' }));
		const question = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		await fireEvent.click(within(within(question).getByRole('list', { name: 'Where it is used' })).getByRole('button', { name: 'Locate' }));
		expect(goto).toHaveBeenLastCalledWith('/settings/icons?manage=categories&category=mine');
		await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Delete ".*"\?$/ })).toBeNull());
		// The router's visit to that address (same page): the dialog opens, marking the category.
		for (const cb of navigated.cbs) cb({ to: { url: new URL('http://localhost/settings/icons?manage=categories&category=mine') } });
		const dlg = await screen.findByRole('dialog', { name: 'Icon categories' });
		await waitFor(() => expect(dlg.querySelector('[data-category-row="mine"]')?.hasAttribute('data-revealed')).toBe(true));
		// Only the dialog is open: the question stays closed.
		expect(screen.getAllByRole('dialog')).toHaveLength(1);
	});
});

// Task 156: icons HOPS couldn't copy into HOPS are listed, each with why and where it is used; Try
// again copies one per request and reads the list again. Built-in sets chosen by name never are.
describe('Settings › Icons: not copied into HOPS yet', () => {
	const GONE = 'https://img.example.invalid/logo.png';
	const row = { url: GONE, reason: 'no answer within 5 seconds', uses: [{ kind: 'tile', id: 't1', name: 'Plex', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home', tabId: 'tb', tab: 'Media' }] };

	it('lists each with why and where; Retry copies it and the row goes', async () => {
		api.getIconWebAddresses.mockResolvedValueOnce({ addresses: [row], running: false, fetchedAt: 'now' });
		api.copyIconIntoHops.mockResolvedValue({ copied: { [GONE]: '/icons/addr-1.png' }, failed: {} });
		render(Page);
		const r = await waitFor(() => {
			const el = document.querySelector('[data-not-copied-row]');
			expect(el).not.toBeNull();
			return el as HTMLElement;
		});
		expect(r.textContent).toContain('Not copied into HOPS yet: no answer within 5 seconds.');
		// Task 166 (owner, NE17): the list says HOPS's generic icon shows, and never loads the address.
		const list = document.querySelector('[data-not-copied-list]') as HTMLElement;
		expect(list.textContent).toContain("HOPS couldn't copy this one, so it shows HOPS's generic icon until a copy works.");
		expect(list.textContent).not.toMatch(/shown from there/);
		expect(document.body.innerHTML).not.toContain(`src="${GONE}"`);
		expect([...document.querySelectorAll('img')].map((i) => i.getAttribute('src') ?? '').filter((u) => /^(https?:)?\/\//i.test(u))).toEqual([]);
		expect(r.querySelector('[data-not-copied-used]')?.textContent).toBe('Used by 1 tile:');
		expect(placeRows(r).map(placeText)).toEqual([['Plex', 'Home › Media']]);
		await fireEvent.click(within(r).getByRole('button', { name: 'Retry' }));
		await waitFor(() => expect(api.copyIconIntoHops).toHaveBeenCalledWith(GONE));
		await waitFor(() => expect(document.querySelector('[data-not-copied-list]')).toBeNull());
	});

	// Task 166: an address that holds a password or key (from an older import) is shown masked.
	it('shows an address with a key masked, and Retry still copies the stored one', async () => {
		const keyed = 'https://img.example.invalid/k.png?token=SECRET-1';
		api.getIconWebAddresses.mockResolvedValueOnce({ addresses: [{ ...row, url: keyed, shown: 'https://img.example.invalid/k.png' }], running: false, fetchedAt: 'now' });
		api.copyIconIntoHops.mockResolvedValue({ copied: {}, failed: { [keyed]: 'no answer within 5 seconds' } });
		render(Page);
		const r = await waitFor(() => {
			const el = document.querySelector('[data-not-copied-row]');
			expect(el).not.toBeNull();
			return el as HTMLElement;
		});
		expect(r.textContent).toContain('https://img.example.invalid/k.png');
		await fireEvent.click(within(r).getByRole('button', { name: 'Retry' }));
		await waitFor(() => expect(api.copyIconIntoHops).toHaveBeenCalledWith(keyed));
		await waitFor(() => expect(document.body.textContent).toContain("Couldn't copy \"https://img.example.invalid/k.png\" into HOPS"));
		expect(document.body.textContent).not.toContain('SECRET');
	});

	it('a failed Retry is said on the page; a never-tried one says so plainly', async () => {
		api.getIconWebAddresses.mockResolvedValue({ addresses: [row, { url: 'https://b.example.invalid/x.png', uses: [] }], running: false, fetchedAt: 'now' });
		api.copyIconIntoHops.mockResolvedValue({ copied: {}, failed: { [GONE]: 'no answer within 5 seconds' } });
		render(Page);
		await waitFor(() => expect(document.querySelectorAll('[data-not-copied-row]')).toHaveLength(2));
		expect(document.querySelectorAll('[data-not-copied-row]')[1].textContent).toContain("Not copied into HOPS yet: HOPS hasn't tried to copy it yet.");
		await fireEvent.click(within(document.querySelectorAll('[data-not-copied-row]')[0] as HTMLElement).getByRole('button', { name: 'Retry' }));
		await waitFor(() =>
			expect(document.querySelector('[data-page-notice]')?.textContent).toContain(`Couldn't copy "${GONE}" into HOPS: no answer within 5 seconds.`)
		);
	});
});

// Task 158: each place under a not-copied address has the buttons the places under each icon have
// (THE places list, UsagePlaces): a tile Locate and Edit… (its tile editor), a folder, tab or
// dashboard Locate. After an Edit… the list is read again: an address nothing uses goes.
describe('Settings › Icons: not copied into HOPS yet, Locate and Edit… (Task 158)', () => {
	const GONE = 'https://img.example.invalid/logo.png';
	const tileUse = { kind: 'tile', id: 't1', name: 'Plex', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home', tabId: 'tab1', tab: 'Main' };
	const folderUse = { kind: 'folder', id: 'f9', name: 'Box', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home', tabId: 'tab1', tab: 'Main' };
	const tabUse = { kind: 'tab', id: 'tab1', name: 'Main', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home', tabId: 'tab1', tab: 'Main' };
	const dashUse = { kind: 'dashboard', id: 'd1', name: 'Home', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home' };
	const rowEl = async () =>
		waitFor(() => {
			const el = document.querySelector<HTMLElement>('[data-not-copied-row]');
			expect(el).not.toBeNull();
			return el!;
		});
	const homeDoc = () => ({
		schemaVersion: 3, layoutVersion: LAYOUT_VERSION,
		dashboards: [{
			id: 'd1', name: 'Home', path: '/home', revision: 4,
			tabs: [{ id: 'tab1', name: 'Main', root: { columns: 24, children: [
				{ id: 't1', kind: 'tile', type: 'link', name: 'Plex', url: 'http://plex.example.lan', iconUrl: GONE, openMode: 'newtab', size: 'small', order: 0, placement: { x: 0, y: 0, w: 4, h: 4 } }
			] } }]
		}]
	});
	/** Plex's Edit… from the not-copied row: change its icon to mdi:one and save. */
	async function changeIcon(r: HTMLElement) {
		api.saveDashboardV3.mockImplementation(async (_id: string, d: object, rev: number) => ({
			revision: rev + 1,
			layout: { schemaVersion: 3, layoutVersion: LAYOUT_VERSION, dashboards: [{ ...d, revision: rev + 1 }] }
		}));
		const plex = placeRows(r).find((li) => li.querySelector('.row-name')?.textContent === 'Plex')!;
		await fireEvent.click(within(plex).getByRole('button', { name: 'Edit Plex' }));
		const dlg = await screen.findByRole('dialog');
		await fireEvent.click(within(dlg).getByRole('button', { name: /Edit icon/ }));
		const iconDlg = await screen.findByRole('dialog', { name: /icon/i });
		const field = within(iconDlg).getByRole('combobox', { name: /Iconify icon name/ });
		await fireEvent.input(field, { target: { value: 'mdi:one' } });
		await fireEvent.blur(field);
		await fireEvent.click(within(iconDlg).getByRole('button', { name: 'Save' }));
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.saveDashboardV3).toHaveBeenCalledTimes(1));
		return plex;
	}

	it('the hint says what to do with an address that never copies', async () => {
		api.getIconWebAddresses.mockResolvedValue({ addresses: [{ url: GONE, uses: [tileUse] }], running: false, fetchedAt: 'now' });
		render(Page);
		await rowEl();
		expect(document.querySelector('[data-not-copied-hint]')?.textContent).toBe(
			"Click Retry if the site was only down for a while, or if the row says HOPS has its own copy. If the site will never work, pick another icon: click Edit… on a tile, or Locate a folder, tab or dashboard and change its icon there. The address goes from this list once nothing uses it."
		);
	});

	it('a tile has Locate and Edit… (the reports\' ones); a folder, tab or dashboard Locate only, as under each icon', async () => {
		api.getIconWebAddresses.mockResolvedValue({ addresses: [{ url: GONE, uses: [tileUse, folderUse, tabUse, dashUse] }], running: false, fetchedAt: 'now' });
		render(Page);
		const r = await rowEl();
		expect(r.querySelector('[data-not-copied-used]')?.textContent).toBe('Used by 1 tile, 1 folder, 1 tab and 1 dashboard:');
		const rows = placeRows(r);
		expect(rows.map((li) => li.getAttribute('data-place-kind'))).toEqual(['tile', 'folder', 'tab', 'dashboard']);
		expect(rows.map((li) => within(li).getAllByRole('button').map((b) => b.textContent?.trim()))).toEqual([
			['Locate', 'Edit…'], ['Locate'], ['Locate'], ['Locate']
		]);
		// The buttons sit after the place, then Retry for the whole address.
		expect(within(r).getAllByRole('button').map((b) => b.textContent?.trim())[0]).toBe('Retry');
		// A tile shows HOPS's generic tile glyph, never the address that couldn't be copied (nothing loads it).
		expect(rows[0].querySelector('.row-pic img')).toBeNull();
		expect(rows[0].querySelector('.row-pic')).not.toBeNull();
		expect(r.innerHTML).not.toContain(`src="${GONE}"`);
		await fireEvent.click(within(rows[0]).getByRole('button', { name: 'Locate Plex' }));
		expect(showOnDashboard).toHaveBeenLastCalledWith({
			kind: 'tile', id: 't1', name: 'Plex', dashboardId: 'd1', dashboardPath: '/home', dashboardName: 'Home', tabId: 'tab1', folderIds: []
		});
		await fireEvent.click(within(rows[2]).getByRole('button', { name: 'Locate Main' }));
		expect(showOnDashboard).toHaveBeenLastCalledWith(expect.objectContaining({ kind: 'tab', id: 'tab1', dashboardId: 'd1' }));
		await fireEvent.click(within(rows[3]).getByRole('button', { name: 'Locate Home' }));
		expect(goto).toHaveBeenLastCalledWith('/home');
	});

	it("a tile's Edit… opens its tile editor; changing the icon reads the list again and the address goes", async () => {
		config.set(homeDoc() as never);
		api.getIconWebAddresses
			.mockResolvedValueOnce({ addresses: [{ url: GONE, uses: [tileUse] }], running: false, fetchedAt: 'now' })
			.mockResolvedValue({ addresses: [], running: false, fetchedAt: 'now' });
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		const usageReads = () => api.getIconUsage.mock.calls.length;
		const before = usageReads();
		await changeIcon(await rowEl());
		const sent = api.saveDashboardV3.mock.calls[0][1] as { tabs: { root: { children: { icon?: string; iconUrl?: string }[] } }[] };
		expect(sent.tabs[0].root.children[0]).toMatchObject({ icon: 'mdi:one' });
		await waitFor(() => expect(document.querySelector('[data-not-copied-list]')).toBeNull());
		// Your icons' "used by" lines are read again with it.
		expect(usageReads()).toBeGreaterThan(before);
		config.set(null);
	});

	it('a row still used elsewhere shows only the places left', async () => {
		config.set(homeDoc() as never);
		api.getIconWebAddresses
			.mockResolvedValueOnce({ addresses: [{ url: GONE, uses: [tileUse, dashUse] }], running: false, fetchedAt: 'now' })
			.mockResolvedValue({ addresses: [{ url: GONE, uses: [dashUse] }], running: false, fetchedAt: 'now' });
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		await changeIcon(await rowEl());
		await waitFor(() => expect(placeRows(document.querySelector<HTMLElement>('[data-not-copied-row]')!).map(placeText)).toEqual([['Home', 'Dashboard']]));
		expect(document.querySelector('[data-not-copied-used]')?.textContent).toBe('Used by 1 dashboard:');
		config.set(null);
	});

	it('a failed re-read after an Edit… is said on the page and in a toast, never a quietly old list', async () => {
		config.set(homeDoc() as never);
		api.getIconWebAddresses
			.mockResolvedValueOnce({ addresses: [{ url: GONE, uses: [tileUse] }], running: false, fetchedAt: 'now' })
			.mockRejectedValue(new Error('timed out'));
		const { toast } = await import('$lib/stores/toast');
		const spy = vi.spyOn(toast, 'error');
		render(Page);
		await screen.findByRole('list', { name: 'Your icons' });
		await changeIcon(await rowEl());
		await waitFor(() =>
			expect(screen.getAllByRole('alert').map((a) => a.textContent).join(' ')).toContain("Couldn't read which icons are not copied into HOPS yet: timed out.")
		);
		// The old list is not left standing as if it were up to date.
		expect(document.querySelector('[data-not-copied-list]')).toBeNull();
		expect(spy).toHaveBeenCalledWith(expect.stringContaining("The list couldn't be brought up to date: timed out"));
		spy.mockRestore();
		config.set(null);
	});
});

// Fix round 2: a detector's or a category's icon is placed by the one place formatter (usePlace),
// never "(no name)"; Retry all stops at HOPS's limit of pictures a minute and says what to do.
describe('Settings › Icons: detector and category icons, and the limit', () => {
	it('names a detector and an icon category where they are managed', async () => {
		api.getIconWebAddresses.mockResolvedValueOnce({
			addresses: [
				{ url: 'https://a.example.invalid/d.png', reason: 'no answer within 5 seconds', uses: [{ kind: 'detector', id: 'my-app', name: 'My app', dashboardId: '', dashboardPath: '', dashboard: '' }] },
				{ url: 'https://a.example.invalid/c.png', uses: [{ kind: 'icon-category', id: 'pets', name: 'Pets', dashboardId: '', dashboardPath: '', dashboard: '' }] }
			],
			running: false,
			fetchedAt: 'now'
		});
		render(Page);
		await waitFor(() => expect(document.querySelectorAll('[data-not-copied-row]')).toHaveLength(2));
		const els = [...document.querySelectorAll<HTMLElement>('[data-not-copied-row]')];
		expect(placeRows(els[0]).map(placeText)).toEqual([['My app', 'Detector in Settings › Discovery › Detectors']]);
		expect(placeRows(els[1]).map(placeText)).toEqual([['Pets', 'Icon category in Settings › Icons']]);
		expect(els.map((r) => r.textContent).join(' ')).not.toContain('(no name)');
		// Locate only, to where each is managed (as under each icon in the list below; never a dead Edit…).
		expect(within(placeRows(els[0])[0]).getAllByRole('button').map((b) => b.textContent?.trim())).toEqual(['Locate']);
		await fireEvent.click(within(placeRows(els[0])[0]).getByRole('button', { name: 'Locate My app' }));
		expect(goto).toHaveBeenLastCalledWith('/settings/discovery/detectors');
	});

	it('Retry all stops at the limit: the rest are said, with what to do', async () => {
		const urls = ['https://a.example.invalid/1.png', 'https://a.example.invalid/2.png', 'https://a.example.invalid/3.png'];
		api.getIconWebAddresses.mockResolvedValue({ addresses: urls.map((url) => ({ url, uses: [] })), running: false, fetchedAt: 'now' });
		api.copyIconIntoHops
			.mockResolvedValueOnce({ copied: { [urls[0]]: '/icons/addr-1.png' }, failed: {} })
			.mockRejectedValueOnce(withHttpStatus(new Error("This browser has reached HOPS's limit of 30 fetches from other sites a minute (Retry, From address and address lookups count together). Wait a minute, then click Retry."), 429));
		render(Page);
		await fireEvent.click(await screen.findByRole('button', { name: 'Retry all' }));
		await waitFor(() =>
			expect(document.querySelector('[data-page-notice]')?.textContent).toContain(
				"This browser has reached HOPS's limit of fetches from other sites a minute (Retry, From address and address lookups count together), so 2 icons were not tried yet. Wait a minute, then click Retry all."
			)
		);
		// The instruction is said once.
		expect((document.querySelector('[data-page-notice]')?.textContent?.match(/Wait a minute/g) ?? []).length).toBe(1);
		expect(api.copyIconIntoHops).toHaveBeenCalledTimes(2);
	});
});
