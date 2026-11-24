import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// The icon picker is Settings › Icons' own list (IconList) in choose mode (Task 68b): the same search
// over Your icons and every built-in icon (an online-only one marked so), the same Category list and
// counts, the same shared dialogs for Edit icon and Delete (with the where-used list and Delete
// anyway) and From address. No category choice for uploads and no add-a-category form (owner rulings Tasks 90 and 95): an
// upload there always goes into Uploads. Adding, renaming and deleting categories happen on Settings ›
// Icons only. Every failure is shown; no toast sends the admin to Settings › Icons instead.
const api = vi.hoisted(() => ({
	getIcons: vi.fn(),
	getIconCategories: vi.fn(),
	getIconUsage: vi.fn(),
	uploadIcon: vi.fn(),
	updateIcon: vi.fn(),
	deleteIcon: vi.fn(),
	createIcon: vi.fn(),
	createIconCategory: vi.fn(),
	updateIconCategory: vi.fn(),
	deleteIconCategory: vi.fn(),
	previewIconFromAddress: vi.fn(),
	addIconFromAddress: vi.fn(),
	getPackagedIcons: vi.fn()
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
const toastMock = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() }));
vi.mock('$lib/stores/toast', () => ({ toast: toastMock }));

import IconPickerModal from './IconPickerModal.svelte';
import { resetIconLibrary } from '$lib/icons/iconLibrary';
import { IconInUseError } from '$lib/utils/api';
import { uploadsHint, PICTURE_RIGHTS_HINT } from '$lib/icons/iconManage';

const cats = [
	{ id: 'uploads', name: 'Uploads', icon: 'mdi:cloud-upload-outline', order: -1, isPreset: true, createdAt: '' },
	{ id: 'found', name: 'Discovered', icon: 'mdi:lan', order: -1, isPreset: true, createdAt: '' },
	{ id: 'containers', name: 'Containers', icon: 'mdi:docker', order: 0, isPreset: true, createdAt: '' },
	{ id: 'mine', name: 'Mine', icon: 'mdi:folder', order: 20, isPreset: false, createdAt: '' },
	{ id: 'spare', name: 'Spare', icon: 'mdi:folder', order: 21, isPreset: false, createdAt: '' }
];
const icons = [
	{ id: 'ia', name: 'Alpha', icon: '', categoryId: 'mine', imageUrl: '/icons/a.png', isPreset: false, createdAt: '' },
	{ id: 'found-abc', name: 'Router', icon: '', categoryId: 'found', imageUrl: '/icons/found-abc.png', isPreset: false, createdAt: '' },
	{ id: 'addr-def', name: 'Web logo', icon: '', categoryId: 'found', imageUrl: '/icons/addr-def.png', isPreset: false, createdAt: '' },
	{ id: 'dock', name: 'Docker', icon: '', categoryId: 'containers', imageUrl: '/api/icons/dashboard/docker.svg', isPreset: true, createdAt: '' }
];
const uses = {
	fetchedAt: 'now',
	icons: {
		ia: [{ kind: 'tile', name: 'Plex', dashboard: 'Home', dashboardId: 'd1', tab: 'Main' }],
		'found-abc': []
	}
};

/** One of Your icons' rows, by its library id. */
const row = (id: string) => document.querySelector(`[data-icon-list="choose"] [data-icon-id="${id}"]`) as HTMLElement;
const tags = (el: HTMLElement) => [...el.querySelectorAll('[data-source-tag]')].map((t) => t.textContent);
/** The category drop-down: the same list as Settings › Icons. */
const picker = () => screen.getByRole('combobox', { name: 'Category' }) as HTMLSelectElement;
const option = (id: string) => picker().querySelector(`option[value="${id}"]`) as HTMLOptionElement;
const loaded = () => screen.findByRole('button', { name: 'Choose Alpha' });

function open(props: Record<string, unknown> = {}) {
	const onSelect = vi.fn();
	const onCancel = vi.fn();
	const onCurrentDeleted = vi.fn();
	render(IconPickerModal, { props: { onSelect, onCancel, onCurrentDeleted, ...props } });
	return { onSelect, onCancel, onCurrentDeleted };
}

beforeEach(() => {
	resetIconLibrary();
	for (const f of Object.values(api)) f.mockReset();
	for (const f of Object.values(toastMock)) f.mockReset();
	confirmMock.mockReset();
	confirmMock.mockResolvedValue(true);
	api.getIcons.mockResolvedValue(structuredClone(icons));
	api.getIconCategories.mockResolvedValue(structuredClone(cats));
	api.getIconUsage.mockResolvedValue(structuredClone(uses));
	api.getPackagedIcons.mockResolvedValue({ fetchedAt: 'now', dashboardNames: ['docker'], dashboardCount: 1, dashboardRows: 1, presetRows: 0, fontAwesome: { 'fa6-solid': 1402, 'fa6-regular': 163, 'fa6-brands': 495 }, fontAwesomeCount: 2060 });
	try {
		localStorage.clear();
	} catch {
		/* none */
	}
});

describe('IconPickerModal: the Settings › Icons list, in choose mode', () => {
	it('the same Category list and counts as Settings › Icons; Your icons with their source tags', async () => {
		open();
		await loaded();
		expect(picker().value).toBe('');
		// The counts wait for the full name lists too (Task 150: Brands and No category count them).
		await waitFor(() => expect(option('').textContent).toMatch(/^All categories \([\d,]+\)$/));
		expect(option('found').textContent).toMatch(/\(2\)$/);
		expect(option('mine').textContent).toMatch(/\(1\)$/);
		expect(option('spare').textContent).toMatch(/\(0\)$/);
		expect(tags(row('ia'))).toEqual(['Uploaded']);
		// In its own Discovered category the category already says it (the Settings › Icons rule).
		expect(tags(row('found-abc'))).toEqual([]);
		expect(tags(row('addr-def'))).toEqual(['From an address']);
		// The places are not listed in the picker (Locate would leave the dialog); the line says where it is used.
		expect(row('ia').textContent).toContain('used by');
		expect(row('ia').querySelector('ul.places')).toBeNull();
	});

	it('Symbols (Task 153): in the picker too, Material Design and Font Awesome solid / regular only; Choose gives its name', async () => {
		const { onSelect } = open();
		await loaded();
		await waitFor(() => expect(option('__symbols__')?.textContent).toMatch(/^Symbols \([\d,]+\)$/));
		const n = Number(option('__symbols__').textContent!.match(/\(([\d,]+)\)$/)![1].replace(/,/g, ''));
		expect(n).toBeGreaterThan(9000);
		// A–Z among the categories, before No category (the last option).
		const opts = [...picker().options];
		expect(opts.at(-1)!.value).toBe('__none__');
		await fireEvent.change(picker(), { target: { value: '__symbols__' } });
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'test-tube' } });
		const choose = await screen.findByRole('button', { name: 'Choose mdi:test-tube' }, { timeout: 5000 });
		const items = [...document.querySelectorAll('[data-icon-list="choose"] [data-source]')];
		expect(items.length).toBeGreaterThan(0);
		expect(items.every((e) => /^(mdi|fa6-solid|fa6-regular):/.test(e.getAttribute('data-key') ?? ''))).toBe(true);
		// None of your icons are symbols.
		expect(screen.queryByRole('button', { name: 'Choose Alpha' })).toBeNull();
		await fireEvent.click(choose);
		expect(onSelect).toHaveBeenCalledWith({ icon: 'mdi:test-tube' });
	});

	it('Choose on one of Your icons picks its picture and the current one is marked Chosen; no Cancel (the × closes)', async () => {
		const { onSelect } = open({ currentImageUrl: '/icons/found-abc.png' });
		await loaded();
		expect(tags(row('found-abc'))).toContain('Chosen');
		await fireEvent.click(screen.getByRole('button', { name: 'Choose Alpha' }));
		expect(onSelect).toHaveBeenCalledWith({ icon: '', imageUrl: '/icons/a.png', id: 'ia' });
		const dlg = screen.getByRole('dialog', { name: 'Choose an icon' });
		expect(within(dlg).queryByRole('button', { name: 'Cancel' })).toBeNull();
	});

	it('search "test-tube" finds the Material Design icon, marked Online only, and Choose gives its Iconify name', async () => {
		const { onSelect } = open();
		await loaded();
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'test-tube' } });
		const choose = await screen.findByRole('button', { name: 'Choose mdi:test-tube' }, { timeout: 5000 });
		const item = choose.closest('[data-key]') as HTMLElement;
		expect(item.getAttribute('data-source')).toBe('mdi');
		expect(tags(item)).toEqual(expect.arrayContaining(['Material Design', 'Online only']));
		expect(document.querySelector('[data-online-tip]')?.textContent).toBe("Online only: shown from the internet the first time; it won't show on a network with no internet.");
		await fireEvent.click(choose);
		expect(onSelect).toHaveBeenCalledWith({ icon: 'mdi:test-tube' });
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
		// The same line as Settings › Icons (one shared uploadsHint, Task 95).
		const hint = screen.getByTestId('upload-hint');
		expect(hint.textContent).toBe('Uploads go into Your icons › Uploads. To move one to another category, use its Edit…');
		expect(hint.textContent).toBe(uploadsHint('Your icons'));
		expect(screen.getAllByText(PICTURE_RIGHTS_HINT)).toHaveLength(1);
		expect(screen.getByTestId('picture-rights-hint').textContent).toBe(PICTURE_RIGHTS_HINT);
	});
});

describe('IconPickerModal: an upload made in the picker is chosen (as From address)', () => {
	it('uploads into Uploads (categoryId uploads, whatever the Category filter shows) and chooses it', async () => {
		api.uploadIcon.mockResolvedValue({ id: 'up1', url: '/icons/up1.png', name: 'up', categoryId: 'uploads' });
		const { onSelect } = open();
		await loaded();
		// The Category filter on another category does not change where an upload goes.
		await fireEvent.change(picker(), { target: { value: 'mine' } });
		api.getIcons.mockResolvedValue([...structuredClone(icons), { id: 'up1', name: 'up', icon: '', categoryId: 'uploads', imageUrl: '/icons/up1.png', isPreset: false, createdAt: '' }]);
		const input = screen.getByLabelText('Choose icon images to upload') as HTMLInputElement;
		const f = new File([new Uint8Array([137, 80, 78, 71])], 'up.png', { type: 'image/png' });
		Object.defineProperty(input, 'files', { value: [f], configurable: true });
		await fireEvent.change(input);
		await waitFor(() => expect(onSelect).toHaveBeenCalledWith({ icon: '', imageUrl: '/icons/up1.png', id: 'up1' }));
		expect(api.uploadIcon).toHaveBeenCalledWith(f, { categoryId: 'uploads', name: 'up' });
	});
});

describe('IconPickerModal: the same manage actions as Settings › Icons', () => {
	it('Edit icon renames and recategorises with the shared dialog; the list updates', async () => {
		api.updateIcon.mockResolvedValue(undefined);
		open();
		await loaded();
		api.getIcons.mockResolvedValue([{ ...icons[0], name: 'Alpha two', categoryId: 'spare' }, icons[1], icons[2]]);
		await fireEvent.click(screen.getByRole('button', { name: 'Edit Alpha' }));
		const dlg = await screen.findByRole('dialog', { name: /^Edit icon: / });
		await fireEvent.input(within(dlg).getByLabelText('Name'), { target: { value: 'Alpha two' } });
		await fireEvent.change(within(dlg).getByLabelText('Category'), { target: { value: 'spare' } });
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.updateIcon).toHaveBeenCalledWith('ia', { name: 'Alpha two', categoryId: 'spare' }));
		await screen.findByRole('button', { name: 'Choose Alpha two' });
		expect(screen.queryByRole('dialog', { name: /^Edit icon: / })).toBeNull();
	});

	it('deleting an icon in use lists where it is used; Delete anyway forces; no toast points elsewhere', async () => {
		api.deleteIcon.mockResolvedValue(undefined);
		const { onCurrentDeleted } = open({ currentImageUrl: '/icons/a.png' });
		await loaded();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Alpha' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		const places = within(dlg).getByRole('list', { name: 'Where it is used' });
		expect(within(places).getAllByRole('listitem')).toHaveLength(1);
		// Opened while editing: each place is named, with no Locate that would leave the edit (Task 123).
		expect(within(places).getAllByRole('listitem')[0].querySelector('.where')!.textContent).not.toBe('');
		expect(within(dlg).queryByRole('button', { name: /Locate/ })).toBeNull();
		api.getIcons.mockResolvedValue([icons[1], icons[2]]);
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Delete anyway' }));
		await waitFor(() => expect(api.deleteIcon).toHaveBeenCalledWith('ia', { force: true }));
		await waitFor(() => expect(screen.queryByRole('button', { name: 'Choose Alpha' })).toBeNull());
		// The open dialog's icon was this one: it is told, so it can say so and use its default.
		expect(onCurrentDeleted).toHaveBeenCalledWith(expect.objectContaining({ id: 'ia' }));
		expect(confirmMock).not.toHaveBeenCalled();
		for (const call of toastMock.error.mock.calls) expect(String(call[0])).not.toContain('Settings › Icons');
	});

	it('an unused icon is deleted after one question; one that became used shows the places, not a toast', async () => {
		api.deleteIcon.mockRejectedValueOnce(new IconInUseError('in use', [{ kind: 'folder', name: 'Box', dashboard: 'Home', dashboardId: 'd1', tab: 'Main' }]));
		const { onCurrentDeleted } = open({ currentImageUrl: '/icons/a.png' });
		await loaded();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Router' }));
		await waitFor(() => expect(api.deleteIcon).toHaveBeenCalledWith('found-abc', { force: false }));
		expect(confirmMock.mock.calls[0][0].message).toBe("No dashboard, tab, folder or tile uses it. This can't be undone.");
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		expect(dlg.textContent).toContain('since this list was read');
		expect(toastMock.error).not.toHaveBeenCalled();
		expect(onCurrentDeleted).not.toHaveBeenCalled();
	});

	it("a failed where-used check is said in the question, and HOPS still checks", async () => {
		api.getIconUsage.mockRejectedValue(new Error('layout unreadable'));
		api.deleteIcon.mockResolvedValue(undefined);
		open();
		await loaded();
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Router' }));
		await waitFor(() => expect(confirmMock).toHaveBeenCalled());
		// The same question as Settings › Icons: the list's own read failed (said above the list, with its reason).
		expect(confirmMock.mock.calls[0][0].message).toContain("couldn't be checked");
		expect(document.querySelector('[data-load-error]')?.textContent).toContain('layout unreadable');
		await waitFor(() => expect(api.deleteIcon).toHaveBeenCalledWith('found-abc', { force: false }));
	});
});

describe('IconPickerModal: From address', () => {
	it('preview, then Add and use: saved to the library and chosen (its library address, never the web one)', async () => {
		api.previewIconFromAddress.mockResolvedValue({ dataUrl: 'data:image/png;base64,AAAA', contentType: 'image/png', bytes: 3 });
		api.addIconFromAddress.mockResolvedValue({ id: 'found-new', url: '/icons/found-new.png', name: 'logo', created: true });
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
		await waitFor(() => expect(api.addIconFromAddress).toHaveBeenCalledWith('data:image/png;base64,AAAA', 'logo', 'uploads'));
		await waitFor(() => expect(onSelect).toHaveBeenCalledWith({ icon: '', imageUrl: '/icons/found-new.png', id: 'found-new' }));
	});

	it('the same picture already in Your icons: the existing icon is used, and the toast says so', async () => {
		api.previewIconFromAddress.mockResolvedValue({ dataUrl: 'data:image/png;base64,AAAA', contentType: 'image/png', bytes: 3 });
		api.addIconFromAddress.mockResolvedValue({ id: 'found-abc', url: '/icons/found-abc.png', name: 'Router', created: false });
		const { onSelect } = open();
		await loaded();
		await fireEvent.click(screen.getByRole('button', { name: 'From address' }));
		await fireEvent.input(screen.getByLabelText("Icon's web address"), { target: { value: 'https://example.invalid/r.png' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Add and use' }));
		await waitFor(() => expect(onSelect).toHaveBeenCalledWith({ icon: '', imageUrl: '/icons/found-abc.png', id: 'found-abc' }));
		expect(toastMock.success).toHaveBeenCalledWith('That icon was already in Your icons, as "Router"; using it');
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
		const list = src('./IconList.svelte');
		expect(picker).toContain('<IconList');
		expect(page).toContain('<IconList');
		for (const name of ['IconManageDialogs', 'IconFromAddress', 'PackagedIcons']) expect(list).toContain(`<${name}`);
		expect(page).toContain('<CategoryManagerDialog');
		expect(src('./CategoryManagerDialog.svelte')).toContain('<YourCategories');
		expect(src('./YourCategories.svelte')).toContain('<CategoryEditDialog');
		expect(src('./IconManageDialogs.svelte')).toContain('<CategoryDeleteDialog');
		// No second copy of the dialogs.
		for (const s of [picker, page, list]) {
			expect(s).not.toContain('Delete anyway');
			expect(s).not.toContain('Move icons and delete');
		}
	});
});
