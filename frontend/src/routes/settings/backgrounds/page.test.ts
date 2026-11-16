import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// /settings/backgrounds: your uploaded backgrounds as rows (where each is used, Locate, Edit…, Delete),
// the chips and search, and the built-in backgrounds (read-only, with where used and Locate).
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
	await waitFor(() => expect(within(rowOf(yours(), A)).getByText(/Used by/)).toBeTruthy());
}

describe('Settings › Backgrounds', () => {
	it('lists your backgrounds as rows: thumbnail, name, category · size · where used, and the actions', async () => {
		await shown();
		expect(yours().querySelectorAll(':scope > li')).toHaveLength(2);
		const a = rowOf(yours(), A);
		expect(a.querySelector('img')?.getAttribute('src')).toBe(A);
		expect(within(a).getByRole('button', { name: 'Rack room' }).getAttribute('title')).toBe('Rack room');
		const details = a.querySelector('.details')!.textContent!.replace(/\s+/g, ' ');
		expect(details).toContain('Servers');
		expect(details).toContain('2.0 MB, 1920×1080');
		expect(details).toContain('Used by 1 dashboard, 1 tab and 1 folder: Home and 2 more');
		for (const name of ['Locate Rack room', 'Edit Rack room', 'Delete Rack room']) expect(within(a).getByRole('button', { name })).toBeTruthy();
		// A hash name is cut; a missing file says so, and its Locate is off (not used).
		const b = rowOf(yours(), B);
		expect(within(b).getByRole('button', { name: list.images[1].name }).textContent).toBe('01234567…');
		expect(b.textContent).toContain('File missing');
		expect(b.textContent).toContain('Not used');
		expect((within(b).getByRole('button', { name: /^Locate/ }) as HTMLButtonElement).disabled).toBe(true);
	});

	it('the built-in backgrounds are read-only rows with ?v= pictures, where used and Locate', async () => {
		await shown();
		const grid = rowOf(builtIn(), GRID);
		expect(grid.querySelector('img')?.getAttribute('src')).toBe(`${GRID}?v=testpresets`);
		expect(grid.textContent).toContain('Used by 1 tab: Home › Lab');
		expect(within(grid).queryByRole('button', { name: /^Edit/ })).toBeNull();
		expect(within(grid).queryByRole('button', { name: /^Delete/ })).toBeNull();
		await fireEvent.click(within(grid).getByRole('button', { name: 'Locate Network grid' }));
		expect(showOnDashboard).toHaveBeenCalledWith({
			kind: 'tab', id: 't2', tabId: 't2', folderIds: [], dashboardId: 'd1', dashboardPath: '/home', dashboardName: 'Home'
		});
	});

	it('chips with counts filter both lists; search finds by name', async () => {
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
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Search backgrounds' }), { target: { value: 'rack' } });
		expect(yours().querySelectorAll(':scope > li')).toHaveLength(1);
	});

	it('several places: Locate opens the list; each place has its own Locate (folder opens its chain, dashboard opens)', async () => {
		await shown();
		const a = rowOf(yours(), A);
		await fireEvent.click(within(a).getByRole('button', { name: 'Locate Rack room' }));
		await waitFor(() => expect(a.querySelector('details')?.open).toBe(true));
		const places = within(a).getByRole('list', { name: 'Where Rack room is used' });
		const items = within(places).getAllByRole('listitem');
		expect(items.map((li) => li.querySelector('.where')?.textContent)).toEqual(['Home', 'Home › Media', 'Home › Media › Services']);
		await fireEvent.click(within(items[2]).getByRole('button', { name: 'Locate' }));
		expect(showOnDashboard).toHaveBeenLastCalledWith(expect.objectContaining({ kind: 'folder', id: 'f1', folderIds: ['f1'], tabId: 't1' }));
		await fireEvent.click(within(items[0]).getByRole('button', { name: 'Locate' }));
		expect(goto).toHaveBeenCalledWith('/home');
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

	it('a failed usage read is shown, rows say "Where used: unknown", and Delete says it could not check', async () => {
		api.getBackgroundUsage.mockRejectedValue(new Error('Server error'));
		render(Page);
		await waitFor(() => expect(screen.getByRole('alert').textContent).toContain("Couldn't work out where the backgrounds are used: Server error"));
		await waitFor(() => expect(rowOf(yours(), A).textContent).toContain('Where used: unknown'));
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

	it('a closed places list is out of the layout (it cannot widen the details line)', () => {
		// jsdom does no layout: the rule is read from the source; the e2e checks the real page.
		const src = readFileSync(resolve(process.cwd(), 'src/routes/settings/backgrounds/+page.svelte'), 'utf8');
		expect(src).toMatch(/\.used:not\(\[open\]\) :global\(\.places\) \{\s*display: none;/);
	});
});
