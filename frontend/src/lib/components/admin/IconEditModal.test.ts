import { PICTURE_RIGHTS_HINT } from '#lib/icons/iconManage.ts';
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import type { PictureRow } from '#lib/generated/wire.ts';
import { pictureList, pictureRow, pictureUsage } from '../../../test/pictureListFixture';

// The icon editor (tile, folder and tab dialogs): the × beside a picture is "No icon", and a
// picture deleted in the icon picker while this dialog uses it is said here, with the default icon.
// The picker draws the server's one list (rework 3.4): the fake server holds `rows`; its search is the name.
const server = vi.hoisted(() => ({ rows: [] as import('#lib/generated/wire.ts').PictureRow[] }));
const api = vi.hoisted(() => ({
	getPictureList: vi.fn(),
	getPictureUsage: vi.fn(),
	deletePicture: vi.fn(),
	uploadPicture: vi.fn()
}));
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	...api
}));
const names = vi.hoisted(() => ({ load: vi.fn() }));
vi.mock('#lib/icons/iconNames.ts', () => ({ loadIconNames: names.load }));
vi.mock('#lib/stores/confirmModal.ts', async () => ({
	...(await vi.importActual<object>('#lib/stores/confirmModal.ts')),
	confirm: vi.fn().mockResolvedValue(true)
}));

import IconEditModal from './IconEditModal.svelte';

const alpha: PictureRow = pictureRow('yours:1', 'Alpha');

beforeEach(() => {
	for (const f of Object.values(api)) f.mockReset();
	server.rows = [structuredClone(alpha)];
	api.getPictureList.mockImplementation(async (_kind: string, ask: { q?: string } = {}) =>
		pictureList(server.rows.filter((r) => r.name.toLowerCase().includes((ask.q ?? '').toLowerCase())))
	);
	api.getPictureUsage.mockResolvedValue(
		pictureUsage({ 'yours:1': [{ kind: 'tile', id: 't1', name: 'Plex', dashboard: 'Home', dashboardId: 'd1', tab: 'Main' }] })
	);
	names.load.mockReset();
	names.load.mockResolvedValue({ suggest: [], known: new Set() });
});

function open() {
	const props = {
		iconUrl: '/pictures/1.png',
		icon: '',
		onIconChange: vi.fn(),
		onIconUrlChange: vi.fn(),
		onIconBgColorChange: vi.fn(),
		onSave: vi.fn(),
		onClose: vi.fn()
	};
	render(IconEditModal, { props });
	return props;
}

describe('IconEditModal', () => {
	it('beside the picture is THE No icon button (labelled, never a bare ×), and it removes the icon', async () => {
		const p = open();
		const x = screen.getByRole('button', { name: 'No icon' });
		expect(x.textContent?.trim()).toBe('No icon');
		await fireEvent.click(x);
		expect(p.onIconUrlChange).toHaveBeenCalledWith(undefined);
		expect(p.onIconChange).toHaveBeenCalledWith(undefined);
		expect(screen.getByText("Or type an icon's name, such as server")).toBeTruthy();
	});

	it('the picture deleted in the picker: said here, and the default icon is used', async () => {
		api.deletePicture.mockResolvedValue({ message: 'Deleted "Alpha".', changed: 1 });
		const p = open();
		await fireEvent.click(screen.getByRole('button', { name: /Browse/ }));
		await screen.findByRole('button', { name: 'Choose Alpha' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Alpha' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		server.rows = [];
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Delete anyway' }));
		await waitFor(() => expect(p.onIconUrlChange).toHaveBeenCalledWith(undefined));
		expect(p.onIconChange).toHaveBeenCalledWith(undefined);
		expect((await screen.findByTestId('icon-deleted-notice')).textContent).toContain('The icon "Alpha" was deleted from your icons, so this uses its default icon now');
		await fireEvent.click(within(screen.getByRole('dialog', { name: 'Choose an icon' })).getAllByRole('button', { name: 'Close' })[0]);
		// Typing a name (or the ×) means the admin moved on: the notice goes.
		await fireEvent.input(screen.getByRole('combobox'), { target: { value: 'mdi:server' } });
		await waitFor(() => expect(screen.queryByTestId('icon-deleted-notice')).toBeNull());
	});

	it('a picture uploaded after the icon in use was deleted: the notice about the deleted one goes (A24-10)', async () => {
		api.deletePicture.mockResolvedValue({ message: 'Deleted "Alpha".', changed: 1 });
		open();
		await fireEvent.click(screen.getByRole('button', { name: /Browse/ }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Delete Alpha' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		server.rows = [];
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Delete anyway' }));
		await screen.findByTestId('icon-deleted-notice');
		await fireEvent.click(within(screen.getByRole('dialog', { name: 'Choose an icon' })).getAllByRole('button', { name: 'Close' })[0]);
		api.uploadPicture.mockResolvedValue({ entry: { ref: 'yours:2', name: 'pic', address: '/pictures/2.png' }, reused: false });
		await fireEvent.change(screen.getByLabelText('Upload custom icon image'), {
			target: { files: [new File([new Uint8Array([137, 80, 78, 71])], 'pic.png', { type: 'image/png' })] }
		});
		await waitFor(() => expect(api.uploadPicture).toHaveBeenCalled());
		await waitFor(() => expect(screen.queryByTestId('icon-deleted-notice')).toBeNull());
	});
});

// Controller ruling 2026-12-03: the name box's type-ahead asks the server for its own order (sort best: the exact
// name or set name first, then names that start with what was typed, then the rest; store.ListIcons, tested in Go)
// and shows the rows in the order sent; Settings › Icons' Sort by is not this.
describe('IconEditModal: the type-ahead', () => {
	it('asks for the best matches first and shows them in the order the server sent', async () => {
		const sent = [
			pictureRow('mdi:server', 'Server', { source: 'mdi', entry: { ref: 'mdi:server' } }),
			pictureRow('mdi:serial-port', 'Serial Port', { source: 'mdi', entry: { ref: 'mdi:serial-port' } })
		];
		api.getPictureList.mockImplementation(async () => pictureList(sent));
		open();
		await fireEvent.input(screen.getByRole('combobox'), { target: { value: 'mdi:ser' } });
		await waitFor(() => expect(api.getPictureList).toHaveBeenCalledWith('icon', { q: 'mdi:ser', size: 8, sort: 'best' }));
		const list = await screen.findByRole('listbox', { name: 'Icon suggestions' });
		expect(within(list).getAllByRole('option').map((o) => o.querySelector('.suggestion-label')?.textContent)).toEqual(['Server', 'Serial Port']);
	});
});

// R3.4 review B1: a built-in suggestion names its set, as every list row does ("Built-in · Material Design"),
// through the same helper; B6: rows of an older text never stand for the newer one.
describe('IconEditModal: the type-ahead says what it found, for the text typed now', () => {
	const sources = [
		{ key: '', label: 'All', count: 2 },
		{ key: 'mdi', label: 'Material Design', count: 1 }
	];
	it('a built-in names its set (B1)', async () => {
		api.getPictureList.mockImplementation(async () =>
			pictureList([pictureRow('mdi:server', 'Server', { source: 'mdi', entry: { ref: 'mdi:server' } })], { sources })
		);
		open();
		await fireEvent.input(screen.getByRole('combobox'), { target: { value: 'server' } });
		const list = await screen.findByRole('listbox', { name: 'Icon suggestions' });
		expect(within(list).getByRole('option').querySelector('.suggestion-tags')?.textContent?.trim()).toBe('Built-in · Material Design');
	});
	it("while a newer read waits, the older text's rows are gone and Enter picks nothing (B6)", async () => {
		const p = open();
		api.getPictureList.mockImplementation(async () => pictureList([pictureRow('mdi:home', 'Home', { source: 'mdi', entry: { ref: 'mdi:home' } })], { sources }));
		const input = screen.getByRole('combobox');
		await fireEvent.input(input, { target: { value: 'mdi:hom' } });
		await screen.findByRole('listbox', { name: 'Icon suggestions' });
		api.getPictureList.mockImplementation(() => new Promise(() => {})); // never answers
		await fireEvent.input(input, { target: { value: 'mdi:homex' } });
		expect(screen.queryByRole('listbox', { name: 'Icon suggestions' })).toBeNull();
		await fireEvent.keyDown(input, { key: 'Enter' });
		expect(p.onIconChange).not.toHaveBeenCalledWith('mdi:home');
		expect((input as HTMLInputElement).value).toBe('mdi:homex');
	});
	it('a failed read is said, with no rows of an older text under it (B6)', async () => {
		api.getPictureList.mockImplementation(async () => pictureList([pictureRow('mdi:home', 'Home', { source: 'mdi', entry: { ref: 'mdi:home' } })], { sources }));
		open();
		const input = screen.getByRole('combobox');
		await fireEvent.input(input, { target: { value: 'mdi:hom' } });
		await screen.findByRole('listbox', { name: 'Icon suggestions' });
		api.getPictureList.mockRejectedValue(new Error('HOPS is restarting'));
		await fireEvent.input(input, { target: { value: 'mdi:home' } });
		await waitFor(() => expect(document.getElementById('icon-suggest-status')?.textContent).toContain("Couldn't look up the icons: HOPS is restarting"));
		expect(screen.queryByRole('listbox', { name: 'Icon suggestions' })).toBeNull();
	});
	it('a full names list that could not be loaded is said under the box, with its reason; the suggestions still come', async () => {
		names.load.mockRejectedValue(new Error('the file could not be fetched'));
		api.getPictureList.mockImplementation(async () => pictureList([pictureRow('mdi:server', 'Server', { source: 'mdi', entry: { ref: 'mdi:server' } })], { sources }));
		open();
		const input = screen.getByRole('combobox');
		await fireEvent.input(input, { target: { value: 'mdi:serv' } });
		await screen.findByRole('listbox', { name: 'Icon suggestions' });
		await waitFor(() =>
			expect(document.getElementById('icon-suggest-status')?.textContent).toContain(
				"Couldn't load the full icon names list: the file could not be fetched"
			)
		);
	});
});

describe('IconEditModal: Save keeps, Cancel throws away (tenet 5)', () => {
	it('has Cancel and Save; Save hands over the typed name then saves; Cancel and × only close', async () => {
		const p = open();
		const input = screen.getByRole('combobox');
		await fireEvent.input(input, { target: { value: 'mdi:server' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(p.onIconChange).toHaveBeenCalledWith('mdi:server');
		expect(p.onSave).toHaveBeenCalledTimes(1);
		expect(p.onClose).not.toHaveBeenCalled();
	});
	it('Cancel closes without saving', async () => {
		const p = open();
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(p.onClose).toHaveBeenCalledTimes(1);
		expect(p.onSave).not.toHaveBeenCalled();
	});
	it('says where an upload goes and where they are sorted, as plain text: no link to leave the edit by (Task 123)', () => {
		open();
		const hint = screen.getByTestId('icon-upload-hint');
		expect(hint.textContent).toBe('Uploads go into Uploads in Settings › Icons. To move one, open Settings › Icons and use its Edit…');
		expect(hint.querySelector('a')).toBeNull();
		expect(screen.getAllByText(PICTURE_RIGHTS_HINT)).toHaveLength(1);
		expect(screen.getByTestId('picture-rights-hint').textContent).toBe(PICTURE_RIGHTS_HINT);
	});
});

// Task 166 (owner, 2026-11-24): a name from an icon set HOPS doesn't include is refused in the dialog,
// saying which sets can be used and where to pick one; it is never handed on (never fetched). No hint
// sends the admin to iconify.design any more.
describe('IconEditModal: only the icon sets HOPS includes', () => {
	it('refuses another set\'s name on Save, saying which sets can be used; the dialog stays open', async () => {
		const p = open();
		p.onIconChange.mockClear();
		const input = screen.getByRole('combobox');
		await fireEvent.input(input, { target: { value: 'logos:docker' } });
		await fireEvent.blur(input);
		expect(p.onIconChange).not.toHaveBeenCalledWith('logos:docker');
		expect(document.getElementById('icon-preview-status')?.textContent).toBe(
			'"logos:docker" isn\'t the name of one of your icons or of an icon that comes with HOPS. Type part of a name to see the icons that have it, or click Browse to pick one.'
		);
		// Task 5.A8b, U5: no set prefixes and no "Iconify" on the screen.
		expect(document.body.textContent).not.toMatch(/mdi:|fa6-|simple-icons:|iconoir:|Iconify/);
		expect(screen.getByRole('combobox', { name: 'Icon name, such as server' }).getAttribute('placeholder')).toBe('server');
		expect(document.body.innerHTML).not.toContain('iconify.design');
		expect(document.body.textContent).toContain('click Browse to pick one of the icons that come with HOPS');
	});
	it('a name from another set already in this browser\'s icon memory is still never handed on (review N2)', async () => {
		const { addIcon } = await import('@iconify/svelte');
		addIcon('logos:docker', { body: '<path d="M0 0h1v1H0z"/>', width: 24, height: 24 });
		const p = open();
		p.onIconChange.mockClear();
		await fireEvent.input(screen.getByRole('combobox'), { target: { value: 'logos:docker' } });
		await waitFor(() => expect(document.getElementById('icon-preview-status')?.textContent).toContain('"logos:docker" isn\'t the name of one of your icons'));
		expect(p.onIconChange).not.toHaveBeenCalledWith('logos:docker');
		expect(document.querySelector('.icon-preview')).toBeNull();
	});
	it('a web address typed as a name says how to use a picture from one (review N3)', async () => {
		open();
		const input = screen.getByRole('combobox');
		await fireEvent.input(input, { target: { value: 'https://cdn.example.com/a.png' } });
		await fireEvent.blur(input);
		expect(document.getElementById('icon-preview-status')?.textContent).toContain(
			'click Browse to pick one. To use a picture from a web address, click Browse, then From address, and paste the web address there.'
		);
		expect(document.getElementById('icon-preview-status')?.textContent).not.toContain('Settings'); // nothing that leaves the edit (A24-11)
	});
	// Task 5.A8b, W4: the name of one of your icons, which the list under the box offers, is that icon: never refused.
	it('the typed name of one of your icons is that icon, on leaving the box and on Save', async () => {
		server.rows = [pictureRow('yours:7', 'router')];
		const props = { iconUrl: '', icon: '', onIconChange: vi.fn(), onIconUrlChange: vi.fn(), onIconBgColorChange: vi.fn(), onSave: vi.fn(), onClose: vi.fn(), onEntryChange: vi.fn() };
		render(IconEditModal, { props });
		const input = screen.getByRole('combobox');
		await fireEvent.focus(input);
		await fireEvent.input(input, { target: { value: 'router' } });
		await waitFor(() => expect(screen.getByRole('option', { name: /router/ })).toBeTruthy());
		await new Promise((r) => setTimeout(r, 500)); // past the preview's pause
		expect(document.getElementById('icon-preview-status')?.textContent ?? '').not.toMatch(/isn't the name|can't be used/);
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(props.onEntryChange).toHaveBeenCalledWith(expect.objectContaining({ ref: 'yours:7' }));
		expect(props.onIconUrlChange).toHaveBeenCalled();
		expect(props.onSave).toHaveBeenCalled();
	});
	it('a name two of the suggestions have says to pick one of them', async () => {
		server.rows = [pictureRow('yours:7', 'router'), pictureRow('yours:8', 'Router')];
		open();
		const input = screen.getByRole('combobox');
		await fireEvent.focus(input);
		await fireEvent.input(input, { target: { value: 'router' } });
		await waitFor(() => expect(screen.getAllByRole('option').length).toBe(2));
		await waitFor(() => expect(document.getElementById('icon-preview-status')?.textContent).toBe(
			'Several icons are called "router": click the name you typed, then the one you want in the list below it.'), { timeout: 2000 });
		// Task 6.1, R5-18: leaving the field closes the list, so a click on the name opens it again: the list is there.
		await fireEvent.blur(input);
		await waitFor(() => expect(screen.queryAllByRole('option').length).toBe(0));
		await fireEvent.click(input);
		await waitFor(() => expect(screen.getAllByRole('option').length).toBe(2));
	});
	it('with no picture, Save is refused for another set\'s name', async () => {
		const props = { iconUrl: '', icon: '', onIconChange: vi.fn(), onIconUrlChange: vi.fn(), onIconBgColorChange: vi.fn(), onSave: vi.fn(), onClose: vi.fn() };
		render(IconEditModal, { props });
		await fireEvent.input(screen.getByRole('combobox'), { target: { value: 'twemoji:rocket' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(props.onSave).not.toHaveBeenCalled();
		expect(props.onIconChange).not.toHaveBeenCalledWith('twemoji:rocket');
		expect(document.getElementById('icon-preview-status')?.textContent).toContain('"twemoji:rocket" isn\'t the name of one of your icons');
	});
});

// Task 171: every built-in icon is sent by HOPS itself, so a typed name previews with no internet,
// and HOPS's icon address failing says so in plain words (never "offline", never a blank).
describe('IconEditModal: the live preview asks HOPS, never the internet (Task 171)', () => {
	async function typeKnown(name: string, answer: (url: string) => Response) {
		const { registerHopsIcons } = await import('#lib/icons/hopsIcons.ts');
		registerHopsIcons();
		names.load.mockResolvedValue({ suggest: [name], known: new Set([name]) });
		const asked: string[] = [];
		const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation(async (u) => {
			asked.push(String(u));
			return answer(String(u));
		});
		const online = Object.getOwnPropertyDescriptor(Navigator.prototype, 'onLine');
		Object.defineProperty(navigator, 'onLine', { configurable: true, get: () => false });
		const p = open();
		p.onIconChange.mockClear();
		await fireEvent.input(screen.getByRole('combobox'), { target: { value: name } });
		const restore = () => {
			fetchSpy.mockRestore();
			delete (navigator as unknown as Record<string, unknown>).onLine;
			if (online) Object.defineProperty(Navigator.prototype, 'onLine', online);
		};
		return { p, asked, restore };
	}

	it('a Material Design name not in the page is asked of HOPS and previews with the browser offline', async () => {
		const { p, asked, restore } = await typeKnown('mdi:server-network-off', () =>
			new Response(JSON.stringify({ prefix: 'mdi', icons: { 'server-network-off': { body: '<path d="M0 0h1v1H0z"/>' } } }))
		);
		try {
			await waitFor(() => expect(p.onIconChange).toHaveBeenCalledWith('mdi:server-network-off'), { timeout: 3000 });
			expect(asked).toEqual(['/api/icons/iconify/mdi.json?icons=server-network-off']);
			expect(document.getElementById('icon-preview-status')?.textContent ?? '').not.toMatch(/offline/i);
		} finally {
			restore();
		}
	});

	it('HOPS\'s icon address failing says so, in plain words, with what to do', async () => {
		const { p, asked, restore } = await typeKnown('simple-icons:forgejo', () => new Response('no', { status: 500 }));
		try {
			await waitFor(
				() =>
					expect(document.getElementById('icon-preview-status')?.textContent).toBe(
						"Preview unavailable: HOPS couldn't send this icon. Reload the page; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts)."
					),
				{ timeout: 3000 }
			);
			expect(asked.every((u) => u.startsWith('/api/icons/iconify/simple-icons.json?icons='))).toBe(true);
			expect(p.onIconChange).not.toHaveBeenCalledWith('simple-icons:forgejo');
		} finally {
			restore();
		}
	});
});

describe('IconEditModal: Save waits for an upload (R10)', () => {
	it('while a picture uploads, Save is held (busy); it is pressable again when the upload ends', async () => {
		let finish!: (v: unknown) => void;
		api.uploadPicture.mockReturnValue(new Promise((r) => (finish = r)));
		open();
		const input = screen.getByLabelText('Upload custom icon image') as HTMLInputElement;
		const file = new File([new Uint8Array([137, 80, 78, 71])], 'pic.png', { type: 'image/png' });
		await fireEvent.change(input, { target: { files: [file] } });
		const save = screen.getByRole('button', { name: /Sav/ });
		await waitFor(() => expect((save as HTMLButtonElement).disabled).toBe(true));
		finish({ entry: { ref: 'yours:2', name: 'pic', address: '/pictures/2.png' }, reused: false });
		await waitFor(() => expect((screen.getByRole('button', { name: /^Save$/ }) as HTMLButtonElement).disabled).toBe(false));
	});

	it('No icon waits too, as Browse does: a press on it would be undone when the upload ends (R25-7)', async () => {
		let finish!: (v: unknown) => void;
		api.uploadPicture.mockReturnValue(new Promise((r) => (finish = r)));
		const p = open();
		const none = () => screen.getByRole('button', { name: 'No icon' }) as HTMLButtonElement;
		expect(none().disabled).toBe(false);
		await fireEvent.change(screen.getByLabelText('Upload custom icon image'), { target: { files: [new File([new Uint8Array([137, 80, 78, 71])], 'pic.png', { type: 'image/png' })] } });
		await waitFor(() => expect(none().disabled).toBe(true));
		expect((screen.getByRole('button', { name: 'Browse' }) as HTMLButtonElement).disabled).toBe(true);
		none().click();
		expect(p.onIconUrlChange).not.toHaveBeenCalled();
		finish({ entry: { ref: 'yours:2', name: 'pic', address: '/pictures/2.png' }, reused: false });
		await waitFor(() => expect(none().disabled).toBe(false));
		await fireEvent.click(none());
		expect(p.onIconUrlChange).toHaveBeenLastCalledWith(undefined);
	});
});
