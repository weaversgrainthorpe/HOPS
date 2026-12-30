import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// The icon picker is Settings › Icons' own list (PictureList) in choose mode (Task 68b; rework 3.4: the server's
// one list): the same search over yours and every built-in icon (none marked as needing the internet), the same
// Category list and counts, the same shared dialogs for Edit… and Delete (with the where-used list and Delete
// anyway) and From address. No category choice for uploads and no add-a-category form (owner rulings Tasks 90 and 95): an
// upload there always goes into Uploads. Adding, renaming and deleting categories happen on Settings ›
// Icons only. Every failure is shown; no toast sends the admin to Settings › Icons instead.
const server = vi.hoisted(() => ({ rows: [] as import('#lib/generated/wire.ts').PictureRow[] }));
const api = vi.hoisted(() => ({
	getPictureList: vi.fn(),
	getPictureUsage: vi.fn(),
	uploadPicture: vi.fn(),
	editPicture: vi.fn(),
	deletePicture: vi.fn(),
	previewIconFromAddress: vi.fn(),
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
const toastMock = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() }));
vi.mock('#lib/stores/toast.ts', () => ({ toast: toastMock }));

import IconPickerModal from './IconPickerModal.svelte';
import { PictureInUseError } from '#lib/utils/api.ts';
import { uploadsHint, PICTURE_RIGHTS_HINT } from '#lib/icons/iconManage.ts';
import type { PictureRow } from '#lib/generated/wire.ts';
import { listCategory, narrowRows, pictureList, pictureRow, pictureUsage } from '../../../test/pictureListFixture';

// The Category list as the server counts it (store.ListIcons; the counting is the server's).
const cats = [
	listCategory('uploads', 'Uploads', 0),
	listCategory('found', 'Discovered', 2),
	listCategory('containers', 'Containers', 1),
	listCategory('yours:10', 'Mine', 1),
	listCategory('yours:11', 'Spare', 0)
];
const icons: PictureRow[] = [
	pictureRow('yours:1', 'Alpha', { category: 'yours:10', categoryName: 'Mine' }),
	pictureRow('yours:2', 'Router', { addedBy: 'discovery', category: 'found', categoryName: 'Discovered' }),
	pictureRow('yours:3', 'Web logo', { addedBy: 'address', category: 'found', categoryName: 'Discovered' }),
	pictureRow('app:docker', 'Docker', { source: 'app', category: 'containers', categoryName: 'Containers', entry: { ref: 'app:docker', address: '/api/icons/dashboard/docker.svg' } }),
	pictureRow('mdi:test-tube', 'Test Tube', { source: 'mdi', category: '', categoryName: '', entry: { ref: 'mdi:test-tube' } })
];
const uses = pictureUsage({ 'yours:1': [{ kind: 'tile', id: 't1', name: 'Plex', dashboard: 'Home', dashboardId: 'd1', tab: 'Main' }] });
/** A row the fake server holds now. */
const served = (ref: string) => server.rows.find((r) => r.entry.ref === ref)!;

/** One row of the list, by its pointer. */
const row = (ref: string) => document.querySelector(`[data-picture-list] [data-picture-ref="${ref}"]`) as HTMLElement;
const tags = (el: HTMLElement) => [...el.querySelectorAll('[data-source-tag]')].map((t) => t.textContent);
/** The category drop-down: the same list as Settings › Icons. */
const picker = () => screen.getByRole('combobox', { name: 'Category' }) as HTMLSelectElement;
const option = (id: string) => picker().querySelector(`option[value="${id}"]`) as HTMLOptionElement;
const loaded = () => screen.findByRole('button', { name: 'Choose Alpha' });

function open(props: Record<string, unknown> = {}) {
	const onSelect = vi.fn();
	const onCancel = vi.fn();
	const onDeleted = vi.fn();
	render(IconPickerModal, { props: { onSelect, onCancel, onDeleted, ...props } });
	return { onSelect, onCancel, onDeleted };
}

beforeEach(() => {
	for (const f of Object.values(api)) f.mockReset();
	for (const f of Object.values(toastMock)) f.mockReset();
	confirmMock.mockReset();
	confirmMock.mockResolvedValue(true);
	server.rows = structuredClone(icons);
	api.getPictureList.mockImplementation(async (_kind: string, ask: { q?: string; source?: string; category?: string; at?: string } = {}) => {
		const rows = narrowRows(server.rows, ask);
		// `at` (the page that holds an entry, as store.ListIcons answers it): here, its row alone.
		const at = ask.at ? rows.find((r) => r.entry.ref === ask.at) : undefined;
		if (ask.at) return pictureList(at ? [at] : [], { all: server.rows.length, categories: structuredClone(cats), at: { ref: ask.at, found: !!at } });
		return pictureList(rows, { all: server.rows.length, categories: structuredClone(cats) });
	});
	api.getPictureUsage.mockResolvedValue(structuredClone(uses));
	try {
		localStorage.clear();
	} catch {
		/* none */
	}
});

describe('IconPickerModal: the Settings › Icons list, in choose mode', () => {
	it('the same Category list and counts as Settings › Icons; yours with their source tags', async () => {
		open();
		await loaded();
		expect(picker().value).toBe('');
		await waitFor(() => expect(option('').textContent).toMatch(/^All categories \([\d,]+\)$/));
		expect(option('found').textContent).toMatch(/\(2\)$/);
		expect(option('yours:10').textContent).toMatch(/\(1\)$/);
		// The same rule as Settings › Icons (owner ruling 2026-12-04, "One list, no notes"): Spare, empty, is left out;
		// Uploads, empty, stays (where an upload goes).
		expect(option('yours:11')).toBeNull();
		expect(option('uploads').textContent).toBe('Uploads (0)');
		expect(tags(row('yours:1'))).toEqual(['Uploaded']);
		// In its own Discovered category the category already says it (the Settings › Icons rule).
		expect(tags(row('yours:2'))).toEqual([]);
		expect(tags(row('yours:3'))).toEqual(['From an address']);
		// The places are not listed in the picker (Locate would leave the dialog); the line says where it is used.
		expect(row('yours:1').textContent).toContain('used by');
		expect(row('yours:1').querySelector('ul.places')).toBeNull();
	});

	it('Choose on one of yours picks its row and the current one is marked Chosen; no Cancel (the × closes)', async () => {
		const { onSelect } = open({ current: 'yours:2' });
		await loaded();
		expect(tags(row('yours:2'))).toContain('Chosen');
		await fireEvent.click(screen.getByRole('button', { name: 'Choose Alpha' }));
		expect(onSelect).toHaveBeenCalledWith(served('yours:1'));
		expect(onSelect.mock.calls[0][0].entry).toEqual({ ref: 'yours:1', name: 'Alpha', address: '/pictures/1.png' });
		const dlg = screen.getByRole('dialog', { name: 'Choose an icon' });
		expect(within(dlg).queryByRole('button', { name: 'Cancel' })).toBeNull();
	});

	it('search "test-tube" finds the Material Design icon, with no "Online only" mark (Task 171), and Choose gives its pointer', async () => {
		const { onSelect } = open();
		await loaded();
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'test-tube' } });
		const choose = await screen.findByRole('button', { name: 'Choose Test Tube' }, { timeout: 5000 });
		const item = choose.closest('[data-picture-ref]') as HTMLElement;
		expect(item.getAttribute('data-picture-ref')).toBe('mdi:test-tube');
		expect(tags(item)).toEqual(['Built-in']);
		expect(document.querySelector('[data-online-tip]')).toBeNull();
		expect(document.body.textContent).not.toMatch(/Online only/);
		await fireEvent.click(choose);
		expect(onSelect).toHaveBeenCalledWith(served('mdi:test-tube'));
		expect(onSelect.mock.calls[0][0].entry.ref).toBe('mdi:test-tube');
	});

	it('no category choice for uploads and no Add a category (Tasks 90, 95): one line says uploads go into Uploads and Edit… moves one; no rename or delete of categories here', async () => {
		open();
		await loaded();
		expect(screen.queryByRole('button', { name: /^Rename category/ })).toBeNull();
		expect(screen.queryByRole('button', { name: /^Delete category/ })).toBeNull();
		expect(document.querySelector('[data-manage-link="icons"]')).toBeTruthy();
		// It says where categories are managed, as plain text (Task 123: no link to leave the edit by); no
		// Manage categories button in the picker itself.
		const line = document.querySelector('[data-manage-link="icons"]')!;
		expect(line.querySelector('a')).toBeNull();
		expect(line.textContent!.trim()).toBe('Categories are managed in Settings › Icons › Manage categories.');
		expect(screen.getByTestId('upload-limit').querySelector('a')).toBeNull();
		expect(screen.queryByRole('button', { name: 'Manage categories' })).toBeNull();
		expect(within(screen.getByRole('group', { name: 'Icon actions' })).queryByRole('combobox')).toBeNull();
		expect(document.querySelector('[data-category-add-form]')).toBeNull();
		expect(screen.queryByText('Add a category')).toBeNull();
		expect(screen.queryByRole('button', { name: 'Add category' })).toBeNull();
		// The same line as Settings › Icons (one shared uploadsHint, Task 95), naming the one list (no "Your icons" section any more).
		const hint = screen.getByTestId('upload-hint');
		expect(hint.textContent).toBe('Uploads go into Uploads in Settings › Icons. To move one, open Settings › Icons and use its Edit…');
		expect(hint.textContent).toBe(uploadsHint('Icons'));
		expect(screen.getAllByText(PICTURE_RIGHTS_HINT)).toHaveLength(1);
		expect(screen.getByTestId('picture-rights-hint').textContent).toBe(PICTURE_RIGHTS_HINT);
	});
});

describe('IconPickerModal: an upload made in the picker is chosen (as From address)', () => {
	it('uploads into Uploads (no category is sent, whatever the Category filter shows) and chooses it', async () => {
		const up = pictureRow('yours:5', 'up');
		api.uploadPicture.mockImplementation(async () => {
			server.rows = [...server.rows, structuredClone(up)];
			return { entry: up.entry, reused: false };
		});
		const { onSelect } = open();
		await loaded();
		// The Category filter on another category does not change where an upload goes.
		await fireEvent.change(picker(), { target: { value: 'yours:10' } });
		const input = screen.getByLabelText('Choose icon images to upload') as HTMLInputElement;
		const f = new File([new Uint8Array([137, 80, 78, 71])], 'up.png', { type: 'image/png' });
		Object.defineProperty(input, 'files', { value: [f], configurable: true });
		await fireEvent.change(input);
		await waitFor(() => expect(onSelect).toHaveBeenCalledWith(up));
		expect(api.uploadPicture).toHaveBeenCalledWith('icon', f, { tileName: '' });
	});
});

describe('IconPickerModal: the same manage actions as Settings › Icons', () => {
	it('Edit… renames and recategorises with the shared dialog; the list updates', async () => {
		api.editPicture.mockImplementation(async () => {
			Object.assign(served('yours:1'), { name: 'Alpha two', category: 'yours:11', categoryName: 'Spare' });
		});
		open();
		await loaded();
		await fireEvent.click(screen.getByRole('button', { name: 'Edit Alpha' }));
		const dlg = await screen.findByRole('dialog', { name: /^Edit icon: / });
		await fireEvent.input(within(dlg).getByLabelText('Name'), { target: { value: 'Alpha two' } });
		await fireEvent.change(within(dlg).getByLabelText('Category'), { target: { value: 'yours:11' } });
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.editPicture).toHaveBeenCalledWith('icon', 'yours:1', { name: 'Alpha two', category: 'yours:11', categoryName: 'Spare' }));
		await screen.findByRole('button', { name: 'Choose Alpha two' });
		expect(screen.queryByRole('dialog', { name: /^Edit icon: / })).toBeNull();
	});

	it('deleting an icon in use lists where it is used; Delete anyway clears it from them; no toast points elsewhere', async () => {
		api.deletePicture.mockImplementation(async () => {
			server.rows = server.rows.filter((r) => r.entry.ref !== 'yours:1');
			return { message: 'Deleted "Alpha"; 1 place shows no icon now.', changed: 1 };
		});
		const { onDeleted } = open({ current: 'yours:1' });
		await loaded();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Alpha' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		const places = within(dlg).getByRole('list', { name: 'Where it is used' });
		expect(within(places).getAllByRole('listitem')).toHaveLength(1);
		// Opened while editing: each place is named, with no Locate that would leave the edit (Task 123).
		expect(within(places).getAllByRole('listitem')[0].querySelector('.where')!.textContent).not.toBe('');
		expect(within(dlg).queryByRole('button', { name: /Locate/ })).toBeNull();
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Delete anyway' }));
		await waitFor(() => expect(api.deletePicture).toHaveBeenCalledWith('icon', 'yours:1', { clear: true }));
		await waitFor(() => expect(screen.queryByRole('button', { name: 'Choose Alpha' })).toBeNull());
		// The open dialog's icon was this one: it is told (the deleted row, so it can match its pointer or its picture),
		// so it can say so and use its default.
		expect(onDeleted).toHaveBeenCalledWith(icons[0]);
		expect(confirmMock).not.toHaveBeenCalled();
		for (const call of toastMock.error.mock.calls) expect(String(call[0])).not.toContain('Settings › Icons');
	});

	it('an unused icon is deleted after one question; one that became used shows the places, not a toast', async () => {
		api.deletePicture.mockRejectedValueOnce(new PictureInUseError('in use', [{ kind: 'folder', id: 'f1', name: 'Box', dashboard: 'Home', dashboardId: 'd1', tab: 'Main' }]));
		const { onDeleted } = open({ current: 'yours:1' });
		await loaded();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Router' }));
		await waitFor(() => expect(api.deletePicture).toHaveBeenCalledWith('icon', 'yours:2', { clear: false }));
		expect(confirmMock.mock.calls[0][0].message).toBe("No dashboard, tab, folder or tile uses it. This can't be undone.");
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		expect(dlg.textContent).toContain('since this list was read');
		expect(toastMock.error).not.toHaveBeenCalled();
		expect(onDeleted).not.toHaveBeenCalled();
	});

	it("a failed where-used check is said in the question, and HOPS still checks", async () => {
		api.getPictureUsage.mockRejectedValue(new Error('layout unreadable'));
		api.deletePicture.mockResolvedValue({ message: 'Deleted "Router".', changed: 0 });
		open();
		await loaded();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Router' }));
		await waitFor(() => expect(confirmMock).toHaveBeenCalled());
		// The same question as Settings › Icons: the list's own read failed (said above the list, with its reason).
		expect(confirmMock.mock.calls[0][0].message).toContain("couldn't be checked");
		expect(document.querySelector('[data-load-error]')?.textContent).toContain('layout unreadable');
		await waitFor(() => expect(api.deletePicture).toHaveBeenCalledWith('icon', 'yours:2', { clear: false }));
	});
});

describe('IconPickerModal: From address', () => {
	it("preview, then Add and use: kept as one of yours and chosen (HOPS's copy, never the web one)", async () => {
		const added = pictureRow('yours:6', 'logo', { addedBy: 'address' });
		api.previewIconFromAddress.mockResolvedValue({ dataUrl: 'data:image/png;base64,AAAA', contentType: 'image/png', bytes: 3 });
		api.addPictureFromAddress.mockImplementation(async () => {
			server.rows = [...server.rows, structuredClone(added)];
			return { entry: added.entry, reused: false };
		});
		const { onSelect } = open();
		await loaded();
		await fireEvent.click(screen.getByRole('button', { name: 'From address' }));
		await fireEvent.input(screen.getByLabelText("Icon's web address"), { target: { value: 'https://example.invalid/img/logo.png' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
		await waitFor(() => expect(api.previewIconFromAddress).toHaveBeenCalledWith('https://example.invalid/img/logo.png'));
		// The small picture is THE bigger view's thumbnail (PreviewThumb, Task 123), named from the Name field.
		const img = (await screen.findByRole('button', { name: 'Preview logo' })).querySelector('img') as HTMLImageElement;
		expect(img.getAttribute('src')).toBe('data:image/png;base64,AAAA');
		expect((screen.getByLabelText('Name') as HTMLInputElement).value).toBe('logo');
		await fireEvent.click(screen.getByRole('button', { name: 'Add and use' }));
		await waitFor(() => expect(api.addPictureFromAddress).toHaveBeenCalledWith('icon', 'data:image/png;base64,AAAA', 'logo'));
		await waitFor(() => expect(onSelect).toHaveBeenCalledWith(added));
		expect(onSelect.mock.calls[0][0].entry).toEqual({ ref: 'yours:6', name: 'logo', address: '/pictures/6.png' });
	});

	it('the same picture already one of yours: the existing icon is used, and the toast says so', async () => {
		const notice = 'This picture is already one of your icons, "Router"; HOPS used that one';
		api.previewIconFromAddress.mockResolvedValue({ dataUrl: 'data:image/png;base64,AAAA', contentType: 'image/png', bytes: 3 });
		api.addPictureFromAddress.mockResolvedValue({ entry: icons[1].entry, reused: true, notice });
		const { onSelect } = open();
		await loaded();
		await fireEvent.click(screen.getByRole('button', { name: 'From address' }));
		await fireEvent.input(screen.getByLabelText("Icon's web address"), { target: { value: 'https://example.invalid/r.png' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Add and use' }));
		await waitFor(() => expect(onSelect).toHaveBeenCalledWith(served('yours:2')));
		expect(toastMock.success).toHaveBeenCalledWith(notice);
	});

	it("a refusal is shown in the server's words, and nothing is chosen", async () => {
		const words = "That address didn't return a picture (it returned a web page). Copy the image's own address: right-click the picture › Copy image address.";
		api.previewIconFromAddress.mockRejectedValue(new Error(words));
		const { onSelect } = open();
		await loaded();
		await fireEvent.click(screen.getByRole('button', { name: 'From address' }));
		await fireEvent.input(screen.getByLabelText("Icon's web address"), { target: { value: 'https://example.invalid/gallery' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
		expect((await screen.findByText(words)).getAttribute('role')).toBe('alert');
		expect(screen.queryByRole('button', { name: 'Add and use' })).toBeNull();
		expect(onSelect).not.toHaveBeenCalled();
	});

	it('an address that is not http(s) is refused before anything is sent', async () => {
		open();
		await loaded();
		await fireEvent.click(screen.getByRole('button', { name: 'From address' }));
		await fireEvent.input(screen.getByLabelText("Icon's web address"), { target: { value: 'logo.png' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
		expect((await screen.findByText(/starting with http:\/\/ or https:\/\//)).getAttribute('role')).toBe('alert');
		expect(api.previewIconFromAddress).not.toHaveBeenCalled();
	});
});

describe('one shared list in both places', () => {
	it('the picker draws Settings › Icons’ own list, which holds the shared dialogs and From address', () => {
		const src = (p: string) => readFileSync(resolve(__dirname, p), 'utf8');
		const picker = src('./IconPickerModal.svelte');
		const page = src('../../../routes/settings/icons/+page.svelte');
		const list = src('./PictureList.svelte');
		expect(picker).toContain('<PictureList');
		expect(page).toContain('<PictureList');
		for (const name of ['EditPictureDialog', 'InUseDeleteDialog', 'IconFromAddress']) expect(list).toContain(`<${name}`);
		expect(page).toContain('<PictureCategoryManager');
		const manager = src('./PictureCategoryManager.svelte');
		expect(manager).toContain('<CategoryManagerDialog');
		expect(src('./CategoryManagerDialog.svelte')).toContain('<YourCategories');
		expect(src('./YourCategories.svelte')).toContain('<CategoryEditDialog');
		expect(manager).toContain('<CategoryDeleteDialog');
		// No second copy of the dialogs.
		for (const s of [picker, page, list]) {
			expect(s).not.toContain('Delete anyway');
			expect(s).not.toContain('Move icons and delete');
		}
	});
});
