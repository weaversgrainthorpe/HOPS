import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// /settings/backgrounds: your uploaded backgrounds as groups like the Duplicates report (Task 46): the
// heading (name, category · size · used by, Edit… and Delete), then every place that uses it, always
// listed, each with Locate (a dashboard also Edit…); the chips and search; the built-in backgrounds
// (read-only, with the same places).
const api = vi.hoisted(() => ({
	getBackgrounds: vi.fn(),
	getBackgroundUsage: vi.fn(),
	uploadBackground: vi.fn(),
	updateBackground: vi.fn(),
	deleteBackground: vi.fn()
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
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: () => {}, afterNavigate: () => {} }));

import Page from './+page.svelte';
import { config } from '$lib/stores/config';
import { LAYOUT_VERSION } from '$lib/layout/geometry';
import { showOnDashboard } from '$lib/utils/showIt';
import { goto } from '$app/navigation';

const A = '/backgrounds/aaaa.jpg';
const B = '/backgrounds/bbbb.png';
const GRID = '/presets/network-grid.jpg';
const list = {
	categories: [
		{ id: 'network', name: 'Network', icon: 'mdi:network' },
		{ id: 'servers', name: 'Servers', icon: 'mdi:server' },
		{ id: 'uploaded', name: 'Uploaded', icon: 'mdi:folder-image' }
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

const yours = () => screen.getByRole('list', { name: 'Your backgrounds' });
const builtIn = () => screen.getByRole('list', { name: 'Built-in backgrounds' });
const rowOf = (list: HTMLElement, url: string) => list.querySelector(`:scope > li[data-bg-url="${url}"]`) as HTMLElement;
const usedOf = (row: HTMLElement) => row.querySelector('[data-used]')!.textContent;
const placesOf = (row: HTMLElement) => row.querySelector('.places') as HTMLElement | null;
const placeRows = (row: HTMLElement) => [...(placesOf(row)?.querySelectorAll<HTMLElement>(':scope > li') ?? [])];
const placeText = (li: HTMLElement) => [li.querySelector('.place-name')?.textContent, li.querySelector('.path')?.textContent];

beforeEach(() => {
	for (const f of Object.values(api)) f.mockReset();
	confirmMock.mockReset();
	vi.mocked(showOnDashboard).mockReset();
	vi.mocked(goto).mockClear();
	api.getBackgrounds.mockResolvedValue(structuredClone(list));
	api.getBackgroundUsage.mockResolvedValue(structuredClone(usage));
});

async function shown() {
	render(Page);
	await waitFor(() => expect(yours()).toBeTruthy());
	await waitFor(() => expect(usedOf(rowOf(yours(), A))).toContain('used by'));
}

describe('Settings › Backgrounds', () => {
	it('lists your backgrounds as groups: thumbnail, name, category · size · used by, Edit… and Delete, then the places', async () => {
		await shown();
		expect(yours().querySelectorAll(':scope > li')).toHaveLength(2);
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

	it('the built-in backgrounds are read-only rows with ?v= pictures, where used and Locate', async () => {
		await shown();
		const grid = rowOf(builtIn(), GRID);
		expect(grid.querySelector('img')?.getAttribute('src')).toBe(`${GRID}?v=testpresets`);
		expect(usedOf(grid)).toBe('used by 1 tab');
		expect(within(grid).queryByRole('button', { name: /^Edit/ })).toBeNull();
		expect(within(grid).queryByRole('button', { name: /^Delete/ })).toBeNull();
		const [lab] = placeRows(grid);
		expect(placeText(lab)).toEqual(['Home › Lab', 'Tab']);
		await fireEvent.click(within(lab).getByRole('button', { name: 'Locate Home › Lab' }));
		expect(showOnDashboard).toHaveBeenCalledWith({
			kind: 'tab', id: 't2', tabId: 't2', folderIds: [], dashboardId: 'd1', dashboardPath: '/home', dashboardName: 'Home'
		});
	});

	it('chips with counts filter both lists; search finds by name, and by a place that uses it', async () => {
		await shown();
		const chips = screen.getByRole('group', { name: 'Show backgrounds by category' });
		const chip = (n: string) => within(chips).getByRole('button', { name: new RegExp(`^${n} \\d+$`) });
		expect(chip('Uploads').textContent).toMatch(/Uploads\s*2/);
		expect(within(chips).queryByRole('button', { name: /^Uploaded/ })).toBeNull();
		await fireEvent.click(chip('Servers'));
		expect(yours().querySelectorAll(':scope > li')).toHaveLength(1);
		await fireEvent.click(chip('Uploads'));
		expect(screen.queryByRole('list', { name: 'Built-in backgrounds' })).toBeNull();
		await fireEvent.click(chip('All'));
		const search = screen.getByRole('searchbox', { name: 'Search backgrounds' });
		await fireEvent.input(search, { target: { value: 'rack' } });
		expect(yours().querySelectorAll(':scope > li')).toHaveLength(1);
		// "Services" is no picture's name or category: it is the folder that uses Rack room.
		await fireEvent.input(search, { target: { value: 'services' } });
		expect([...yours().querySelectorAll(':scope > li')].map((li) => li.getAttribute('data-bg-url'))).toEqual([A]);
	});

	it('each place is listed by name with its own Locate (folder opens its chain, dashboard opens); a dashboard has Edit…', async () => {
		await shown();
		const a = rowOf(yours(), A);
		const places = within(a).getByRole('list', { name: 'Where Rack room is used' });
		const items = [...places.querySelectorAll<HTMLElement>(':scope > li')];
		expect(items.map(placeText)).toEqual([
			['Home', 'Dashboard'],
			['Home › Media', 'Tab, one of its slideshow pictures'],
			['Home › Media › Services', 'Folder']
		]);
		await fireEvent.click(within(items[2]).getByRole('button', { name: 'Locate Home › Media › Services' }));
		expect(showOnDashboard).toHaveBeenLastCalledWith(expect.objectContaining({ kind: 'folder', id: 'f1', folderIds: ['f1'], tabId: 't1' }));
		await fireEvent.click(within(items[0]).getByRole('button', { name: 'Locate Home' }));
		expect(goto).toHaveBeenCalledWith('/home');
		// Edit…: only the dashboard (its own dialog can save from Settings; a tab's or folder's is edit mode's).
		expect(items.map((li) => !!within(li).queryByRole('button', { name: /^Edit / }))).toEqual([true, false, false]);
	});

	it("a dashboard place's Edit… opens the dashboard's dialog; closing it reads where pictures are used again", async () => {
		config.set({
			schemaVersion: 3, layoutVersion: LAYOUT_VERSION,
			dashboards: [{ id: 'd1', name: 'Home', path: '/home', revision: 4, tabs: [{ id: 't1', name: 'Media', root: { columns: 24, children: [] } }] }]
		} as never);
		await shown();
		const [home] = placeRows(rowOf(yours(), A));
		await fireEvent.click(within(home).getByRole('button', { name: 'Edit Home' }));
		const dlg = await screen.findByRole('dialog', { name: 'Edit dashboard' });
		expect(within(dlg).getByRole('tab', { name: 'Background' }).getAttribute('aria-selected')).toBe('true');
		const before = api.getBackgroundUsage.mock.calls.length;
		await fireEvent.click(within(dlg).getByRole('button', { name: /Cancel/ }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit dashboard' })).toBeNull());
		await waitFor(() => expect(api.getBackgroundUsage.mock.calls.length).toBe(before + 1));
		config.set(null);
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

	it('Delete of a picture in use reads where it is used again, names every place and says what happens', async () => {
		await shown();
		api.deleteBackground.mockResolvedValue(undefined);
		await fireEvent.click(within(rowOf(yours(), A)).getByRole('button', { name: 'Delete Rack room' }));
		const dlg = await screen.findByRole('dialog', { name: 'Delete background' });
		expect(api.getBackgroundUsage).toHaveBeenCalledTimes(2);
		expect(dlg.textContent).toContain('"Rack room" is used by these 3 places');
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
		await waitFor(() => expect(api.deleteBackground).toHaveBeenCalledWith('aaaa'));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Delete background' })).toBeNull());
	});

	it('Delete of an unused picture asks plainly; Keep (no) deletes nothing', async () => {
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
		const dlg = await screen.findByRole('dialog', { name: 'Edit background' });
		await fireEvent.input(within(dlg).getByRole('textbox', { name: 'Name' }), { target: { value: 'Racks' } });
		await fireEvent.change(within(dlg).getByRole('combobox', { name: 'Category' }), { target: { value: 'network' } });
		await fireEvent.click(within(dlg).getByRole('button', { name: /Save/ }));
		await waitFor(() => expect(within(dlg).getByRole('alert').textContent).toContain("Couldn't save it: That category doesn't exist."));
		api.updateBackground.mockResolvedValueOnce(undefined);
		await fireEvent.click(within(dlg).getByRole('button', { name: /Save/ }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Edit background' })).toBeNull());
		expect(api.updateBackground).toHaveBeenLastCalledWith('aaaa', { name: 'Racks', category: 'network' });
	});

	it('upload: a wrong type is refused in words; a refusal from the server is shown per file', async () => {
		await shown();
		api.uploadBackground.mockRejectedValueOnce(new Error('This picture is too large: the limit is 10 MB.'));
		const input = screen.getByLabelText('Choose background pictures to upload') as HTMLInputElement;
		const files = [new File(['x'], 'a.svg', { type: 'image/svg+xml' }), new File(['x'], 'big.jpg', { type: 'image/jpeg' })];
		Object.defineProperty(input, 'files', { value: files, configurable: true });
		await fireEvent.change(input);
		const res = await screen.findByText(/None of the 2 backgrounds were added/);
		const box = res.closest('[role="alert"]') as HTMLElement;
		expect(box.textContent).toContain("a.svg: failed: That file isn't a picture HOPS can use");
		expect(box.textContent).toContain('big.jpg: failed: This picture is too large');
		expect(api.uploadBackground).toHaveBeenCalledWith(files[1], 'uploaded');
	});
});

describe('Settings › Backgrounds when your backgrounds could not be read', () => {
	it('shows the error, no empty state, and no count of 0 on the chips', async () => {
		api.getBackgrounds.mockRejectedValue(new Error('Server error'));
		render(Page);
		await waitFor(() => expect(screen.getAllByRole('alert').map((a) => a.textContent).join(' ')).toContain("Couldn't load your backgrounds: Server error"));
		expect(screen.queryByText(/No backgrounds of your own yet/)).toBeNull();
		expect(screen.queryByRole('list', { name: 'Your backgrounds' })).toBeNull();
		const chips = screen.getByRole('group', { name: 'Show backgrounds by category' });
		for (const b of within(chips).getAllByRole('button')) {
			const badge = b.querySelector('.badge')!;
			expect(badge.textContent, b.textContent ?? '').toBe('–');
			expect(badge.getAttribute('title')).toContain("couldn't be loaded");
		}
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
		expect(banner.textContent).toContain('See Settings › Logs. Deleting checks again first.');
		expect(banner.textContent).not.toContain('..');
	});

	it('Edit… on a picture whose category was deleted starts on Uploaded and says so', async () => {
		const l = structuredClone(list);
		l.images[0].category = 'gone-category';
		api.getBackgrounds.mockResolvedValue(l);
		render(Page);
		await waitFor(() => expect(rowOf(yours(), A)).toBeTruthy());
		await fireEvent.click(within(rowOf(yours(), A)).getByRole('button', { name: 'Edit Rack room' }));
		const dlg = await screen.findByRole('dialog', { name: 'Edit background' });
		expect((within(dlg).getByRole('combobox', { name: 'Category' }) as HTMLSelectElement).value).toBe('uploaded');
		expect(dlg.textContent).toContain('Its category no longer exists, so Uploaded is chosen.');
		api.updateBackground.mockResolvedValue(undefined);
		await fireEvent.click(within(dlg).getByRole('button', { name: /Save/ }));
		await waitFor(() => expect(api.updateBackground).toHaveBeenCalledWith('aaaa', { name: 'Rack room', category: 'uploaded' }));
	});

	it('a long place name or path wraps; it never widens the group (Task 45 I1)', () => {
		// jsdom does no layout: the rules are read from the source; the e2e checks the real page.
		const src = readFileSync(resolve(process.cwd(), 'src/lib/components/shared/UsageGroup.svelte'), 'utf8');
		expect(src).toMatch(/\.what \{[^}]*min-width: 0;/);
		expect(src).toMatch(/\.place-name \{[^}]*overflow-wrap: anywhere;/);
		expect(src).toMatch(/\.path \{[^}]*overflow-wrap: anywhere;/);
	});
});
