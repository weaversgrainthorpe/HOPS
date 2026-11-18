import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// The icon picker offers the same icon management as Settings › Icons, with the same shared dialogs:
// Edit icon (rename / category), Delete with the where-used list and Delete anyway, Rename category
// and Move icons and delete. Every chip shows its count. From address adds a picture by its web
// address. Every failure is shown; no toast sends the admin to Settings › Icons instead.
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
	addIconFromAddress: vi.fn()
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
import { IconInUseError, CategoryNotEmptyError } from '$lib/utils/api';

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

const card = (name: string) => screen.getByText(name, { selector: '.icon-name' }).closest('.icon-card') as HTMLElement;
/** The category drop-down (Task 54: many categories take the drop-down, not chips). */
const picker = () => screen.getByRole('combobox', { name: 'Category' }) as HTMLSelectElement;
const option = (id: string) => picker().querySelector(`option[value="${id}"]`) as HTMLOptionElement;
const choose = (id: string) => fireEvent.change(picker(), { target: { value: id } });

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
	try {
		localStorage.clear();
	} catch {
		/* none */
	}
});

describe('IconPickerModal: the category drop-down', () => {
	it('every category shows its count, 0 included; Your icons says what it holds; source tags show', async () => {
		open();
		await screen.findByText('Alpha', { selector: '.icon-name' });
		const label = (id: string) => option(id).textContent;
		expect(picker().value).toBe('my-uploads');
		expect(label('my-uploads')).toBe('Your icons (3)');
		expect(document.querySelector('[data-category-hint]')?.textContent).toBe('Icons you uploaded or added from a web address, and ones HOPS saved from your devices');
		expect(label('recently-used')).toBe('Recently used (0)');
		expect(label('uploads')).toMatch(/\(0\)$/);
		expect(label('found')).toMatch(/\(2\)$/);
		expect(label('containers')).toMatch(/\(1\)$/);
		expect(label('mine')).toMatch(/\(1\)$/);
		expect(label('spare')).toMatch(/\(0\)$/);
		expect(screen.queryByText('My uploads')).toBeNull();
		expect(card('Alpha').querySelector('.source-tag')?.textContent).toBe('Uploaded');
		expect(card('Router').querySelector('.source-tag')?.textContent).toBe('Discovered');
		expect(card('Web logo').querySelector('.source-tag')?.textContent).toBe('From an address');
		// No chips are left (one approach: the drop-down, as Settings › Icons).
		expect(document.querySelector('[data-chip]')).toBeNull();
	});

	it('Your icons, Recently used, Uploads, Discovered, then the rest A–Z ignoring case under "Other categories" (the Settings › Icons order)', async () => {
		api.getIconCategories.mockResolvedValue([
			{ id: 'zeta', name: 'zeta', icon: 'mdi:folder', order: 1, isPreset: false, createdAt: '' },
			...structuredClone(cats),
			{ id: 'apps', name: 'apps', icon: 'mdi:folder', order: 99, isPreset: false, createdAt: '' }
		]);
		open();
		await screen.findByText('Alpha', { selector: '.icon-name' });
		const ids = [...picker().querySelectorAll('option')].map((e) => e.value);
		expect(ids).toEqual(['my-uploads', 'recently-used', 'uploads', 'found', 'apps', 'containers', 'mine', 'spare', 'zeta']);
		const group = picker().querySelector('optgroup');
		expect(group?.getAttribute('label')).toBe('Other categories');
		expect([...group!.querySelectorAll('option')].map((e) => e.value)).toEqual(['apps', 'containers', 'mine', 'spare', 'zeta']);
	});
});

describe('IconPickerModal: the same manage actions as Settings › Icons', () => {
	it('Edit icon renames and recategorises with the shared dialog; the list updates', async () => {
		api.updateIcon.mockResolvedValue(undefined);
		open();
		await screen.findByText('Alpha', { selector: '.icon-name' });
		api.getIcons.mockResolvedValue([{ ...icons[0], name: 'Alpha two', categoryId: 'spare' }, icons[1], icons[2]]);
		await fireEvent.click(screen.getByRole('button', { name: 'Edit Alpha' }));
		const dlg = await screen.findByRole('dialog', { name: 'Edit icon' });
		await fireEvent.input(within(dlg).getByLabelText('Name'), { target: { value: 'Alpha two' } });
		await fireEvent.change(within(dlg).getByLabelText('Category'), { target: { value: 'spare' } });
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.updateIcon).toHaveBeenCalledWith('ia', { name: 'Alpha two', categoryId: 'spare' }));
		await screen.findByText('Alpha two', { selector: '.icon-name' });
		expect(screen.queryByRole('dialog', { name: 'Edit icon' })).toBeNull();
	});

	it('deleting an icon in use lists where it is used; Delete anyway forces; no toast points elsewhere', async () => {
		api.deleteIcon.mockResolvedValue(undefined);
		const { onCurrentDeleted } = open({ currentImageUrl: '/icons/a.png' });
		await screen.findByText('Alpha', { selector: '.icon-name' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Alpha' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		const places = within(dlg).getByRole('list', { name: 'Where it is used' });
		expect(within(places).getAllByRole('listitem')).toHaveLength(1);
		api.getIcons.mockResolvedValue([icons[1], icons[2]]);
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Delete anyway' }));
		await waitFor(() => expect(api.deleteIcon).toHaveBeenCalledWith('ia', { force: true }));
		await waitFor(() => expect(screen.queryByText('Alpha', { selector: '.icon-name' })).toBeNull());
		// The open dialog's icon was this one: it is told, so it can say so and use its default.
		expect(onCurrentDeleted).toHaveBeenCalledWith(expect.objectContaining({ id: 'ia' }));
		expect(confirmMock).not.toHaveBeenCalled();
		for (const call of toastMock.error.mock.calls) expect(String(call[0])).not.toContain('Settings › Icons');
	});

	it('an unused icon is deleted after one question; one that became used shows the places, not a toast', async () => {
		api.deleteIcon.mockRejectedValueOnce(new IconInUseError('in use', [{ kind: 'folder', name: 'Box', dashboard: 'Home', dashboardId: 'd1', tab: 'Main' }]));
		const { onCurrentDeleted } = open({ currentImageUrl: '/icons/a.png' });
		await screen.findByText('Router', { selector: '.icon-name' });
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
		await screen.findByText('Router', { selector: '.icon-name' });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Router' }));
		await waitFor(() => expect(confirmMock).toHaveBeenCalled());
		expect(confirmMock.mock.calls[0][0].message).toContain("couldn't be checked (layout unreadable), so HOPS checks before deleting and stops if it is in use");
		await waitFor(() => expect(api.deleteIcon).toHaveBeenCalledWith('found-abc', { force: false }));
	});

	it('Rename category uses the shared form; built-in categories offer no rename or delete', async () => {
		api.updateIconCategory.mockResolvedValue(undefined);
		open();
		await screen.findByText('Alpha', { selector: '.icon-name' });
		await choose('containers');
		expect(screen.queryByRole('button', { name: /Rename category/ })).toBeNull();
		expect(screen.getByText(/Built-in categories can't be renamed or deleted/)).toBeTruthy();
		await choose('spare');
		await fireEvent.click(screen.getByRole('button', { name: 'Rename category Spare' }));
		await fireEvent.input(screen.getByLabelText('New name for Spare'), { target: { value: 'Extra' } });
		await fireEvent.click(within(screen.getByTestId('picker-rename-category')).getByRole('button', { name: 'Save' }));
		await waitFor(() => expect(api.updateIconCategory).toHaveBeenCalledWith('spare', { name: 'Extra' }));
	});

	it('a failed rename is shown in the form', async () => {
		api.updateIconCategory.mockRejectedValue(new Error('name taken'));
		open();
		await screen.findByText('Alpha', { selector: '.icon-name' });
		await choose('spare');
		await fireEvent.click(screen.getByRole('button', { name: 'Rename category Spare' }));
		await fireEvent.input(screen.getByLabelText('New name for Spare'), { target: { value: 'Extra' } });
		await fireEvent.click(within(screen.getByTestId('picker-rename-category')).getByRole('button', { name: 'Save' }));
		expect((await screen.findByText("Couldn't rename the category: name taken")).getAttribute('role')).toBe('alert');
	});

	it('a category with icons is deleted with Move icons and delete; a category that gained icons asks', async () => {
		api.deleteIconCategory.mockResolvedValue(undefined);
		open();
		await screen.findByText('Alpha', { selector: '.icon-name' });
		await choose('mine');
		await fireEvent.click(screen.getByRole('button', { name: 'Delete category Mine' }));
		const dlg = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		expect(dlg.textContent).toContain('"Mine" has 1 icon');
		expect((within(dlg).getByLabelText('Move its icons to') as HTMLSelectElement).value).toBe('uploads');
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Move icons and delete' }));
		await waitFor(() => expect(api.deleteIconCategory).toHaveBeenCalledWith('mine', { moveTo: 'uploads' }));

		api.deleteIconCategory.mockReset();
		api.deleteIconCategory.mockRejectedValueOnce(new CategoryNotEmptyError('not empty', 2));
		await choose('spare');
		await fireEvent.click(screen.getByRole('button', { name: 'Delete category Spare' }));
		const dlg2 = await screen.findByRole('dialog', { name: /^Delete ".*"\?$/ });
		expect(dlg2.textContent).toContain('"Spare" has 2 icons');
		for (const call of toastMock.error.mock.calls) expect(String(call[0])).not.toContain('Settings › Icons');
	});
});

describe('IconPickerModal: From address', () => {
	it('preview, then Add and use: saved to the library and chosen (its library address, never the web one)', async () => {
		api.previewIconFromAddress.mockResolvedValue({ dataUrl: 'data:image/png;base64,AAAA', contentType: 'image/png', bytes: 3 });
		api.addIconFromAddress.mockResolvedValue({ id: 'found-new', url: '/icons/found-new.png', name: 'logo', created: true });
		const { onSelect } = open();
		await screen.findByText('Alpha', { selector: '.icon-name' });
		await fireEvent.click(screen.getByRole('button', { name: 'From address' }));
		await fireEvent.input(screen.getByLabelText("Picture's web address"), { target: { value: 'https://example.invalid/img/logo.png' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
		await waitFor(() => expect(api.previewIconFromAddress).toHaveBeenCalledWith('https://example.invalid/img/logo.png'));
		const img = (await screen.findByAltText('Preview')) as HTMLImageElement;
		expect(img.getAttribute('src')).toBe('data:image/png;base64,AAAA');
		expect((screen.getByLabelText('Name') as HTMLInputElement).value).toBe('logo');
		await fireEvent.click(screen.getByRole('button', { name: 'Add and use' }));
		await waitFor(() => expect(api.addIconFromAddress).toHaveBeenCalledWith('data:image/png;base64,AAAA', 'logo'));
		await waitFor(() => expect(onSelect).toHaveBeenCalledWith({ icon: '', imageUrl: '/icons/found-new.png', id: 'found-new' }));
	});

	it('the same picture already in Your icons: the existing icon is used, and the toast says so', async () => {
		api.previewIconFromAddress.mockResolvedValue({ dataUrl: 'data:image/png;base64,AAAA', contentType: 'image/png', bytes: 3 });
		api.addIconFromAddress.mockResolvedValue({ id: 'found-abc', url: '/icons/found-abc.png', name: 'Router', created: false });
		const { onSelect } = open();
		await screen.findByText('Alpha', { selector: '.icon-name' });
		await fireEvent.click(screen.getByRole('button', { name: 'From address' }));
		await fireEvent.input(screen.getByLabelText("Picture's web address"), { target: { value: 'https://example.invalid/r.png' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Add and use' }));
		await waitFor(() => expect(onSelect).toHaveBeenCalledWith({ icon: '', imageUrl: '/icons/found-abc.png', id: 'found-abc' }));
		expect(toastMock.success).toHaveBeenCalledWith('That picture was already in Your icons, as "Router"; using it');
	});

	it("a refusal is shown in the server's words, and nothing is chosen", async () => {
		const words = "That address didn't return a picture (it returned a web page). Copy the image's own address: right-click the picture › Copy image address.";
		api.previewIconFromAddress.mockRejectedValue(new Error(words));
		const { onSelect } = open();
		await screen.findByText('Alpha', { selector: '.icon-name' });
		await fireEvent.click(screen.getByRole('button', { name: 'From address' }));
		await fireEvent.input(screen.getByLabelText("Picture's web address"), { target: { value: 'https://example.invalid/gallery' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
		expect((await screen.findByText(words)).getAttribute('role')).toBe('alert');
		expect(screen.queryByRole('button', { name: 'Add and use' })).toBeNull();
		expect(onSelect).not.toHaveBeenCalled();
	});

	it('an address that is not http(s) is refused before anything is sent', async () => {
		open();
		await screen.findByText('Alpha', { selector: '.icon-name' });
		await fireEvent.click(screen.getByRole('button', { name: 'From address' }));
		await fireEvent.input(screen.getByLabelText("Picture's web address"), { target: { value: 'logo.png' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Preview' }));
		expect((await screen.findByText(/starting with http:\/\/ or https:\/\//)).getAttribute('role')).toBe('alert');
		expect(api.previewIconFromAddress).not.toHaveBeenCalled();
	});
});

describe('one shared component in both places', () => {
	it('the picker and Settings › Icons both use IconManageDialogs, CategoryRenameForm and IconFromAddress', () => {
		const src = (p: string) => readFileSync(resolve(__dirname, p), 'utf8');
		const picker = src('./IconPickerModal.svelte');
		const page = src('../../../routes/settings/icons/+page.svelte');
		for (const name of ['IconManageDialogs', 'CategoryRenameForm', 'IconFromAddress']) expect(picker).toContain(`<${name}`);
		for (const name of ['IconManageDialogs', 'YourCategories', 'IconFromAddress']) expect(page).toContain(`<${name}`);
		// The page's Your categories section (shared with Settings › Backgrounds) renames with CategoryRenameForm,
		// and every category delete goes through CategoryDeleteDialog.
		expect(src('./YourCategories.svelte')).toContain('<CategoryRenameForm');
		expect(src('./IconManageDialogs.svelte')).toContain('<CategoryDeleteDialog');
		// No second copy of the dialogs: neither builds its own in-use list or Move icons and delete.
		for (const s of [picker, page]) {
			expect(s).not.toContain('Delete anyway');
			expect(s).not.toContain('Move icons and delete');
			expect(s).not.toContain('Settings › Icons shows where it is used');
		}
	});
});
