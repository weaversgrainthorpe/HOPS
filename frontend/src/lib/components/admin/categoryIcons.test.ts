import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';

// Task 82 and Task 87 (owner rulings 2026-11-19): every category, of every kind, can have its own icon,
// but does not have to (No icon, as everywhere else; a new category starts with none). Icon, background and
// detector categories are added and edited with the same form and dialog (YourCategories,
// CategoryAddForm, CategoryEditDialog); only the data differs. Task 85: the add form is one row (Name,
// then Add category) with no Icon field; on a Settings page THE Edit category dialog opens straight after
// on the new category, where the icon field opens the one icon editor, titled with what the icon is for;
// an upload there goes into Uploads with no question. In a picker no Edit dialog opens (one line says
// where to add an icon later).
// Rework 3.4: an icon or background category (the pictures tables) holds its icon as a pointer, drawn from its entry
// (`entry`, ref "" for none); a Discovery category still holds its one icon string (`icon`, until phase 3.7).
const api = vi.hoisted(() => ({
	getPictureList: vi.fn(),
	getPictureUsage: vi.fn(),
	uploadPicture: vi.fn()
}));
vi.mock('$lib/utils/api', async () => ({
	...(await vi.importActual<object>('$lib/utils/api')),
	...api
}));
const names = vi.hoisted(() => ({ load: vi.fn() }));
vi.mock('$lib/icons/iconNames', () => ({ loadIconNames: names.load }));
const toastMock = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() }));
vi.mock('$lib/stores/toast', () => ({ toast: toastMock }));

import CategoryManagerDialog from './CategoryManagerDialog.svelte';
import CategoryAddForm from './CategoryAddForm.svelte';
import type { CategoryKind } from '$lib/icons/categoryIcon';
import { pictureList, pictureUsage } from '../../../test/pictureListFixture';

beforeEach(() => {
	for (const f of Object.values(api)) f.mockReset();
	api.getPictureList.mockResolvedValue(pictureList([]));
	api.getPictureUsage.mockResolvedValue(pictureUsage());
	names.load.mockReset();
	names.load.mockResolvedValue({ suggest: [], known: new Set(['mdi:server', 'mdi:beach']) });
	for (const f of Object.values(toastMock)) f.mockReset();
});

/** The picture of yours a category uses as its icon: its pointer, and its file. */
const PIC = { ref: 'yours:7', name: 'cat', address: '/pictures/7.png' };
/** A category as the dialog is given it: a pointer kind's entry, or Discovery's icon string. */
function cat(kind: CategoryKind, id: string, name: string, icon: '' | 'mdi:dog' | 'pic' | 'mdi:cloud-upload-outline') {
	if (kind === 'detector') return { id, name, icon: icon === 'pic' ? PIC.address : icon };
	return { id, name, entry: icon === 'pic' ? { ...PIC } : { ref: icon } };
}
/** What a row's mark carries for the picture: its pointer, or Discovery's stored address. */
const picMark = (kind: CategoryKind) => (kind === 'detector' ? PIC.address : PIC.ref);

// THE Manage categories dialog (Task 96), for each kind: the list, the add form and the built-in categories.
function section(kind: CategoryKind, newId = 'bare', reload = vi.fn().mockResolvedValue(undefined), extra: Record<string, unknown> = {}) {
	const create = vi.fn().mockResolvedValue(newId);
	const save = vi.fn().mockResolvedValue(undefined);
	const ondelete = vi.fn();
	const onclose = vi.fn();
	const onretry = vi.fn();
	render(CategoryManagerDialog, {
		props: {
			kind,
			categories: [cat(kind, 'pets', 'Pets', 'mdi:dog'), cat(kind, 'pics', 'Pics', 'pic'), cat(kind, 'bare', 'Bare', '')],
			takenNames: ['Pets', 'Pics', 'Bare'],
			counts: new Map(),
			noun: { one: 'thing', many: 'things' },
			loaded: true,
			loadFailed: false,
			builtIns: [cat(kind, 'uploads', 'Uploads', 'mdi:cloud-upload-outline'), cat(kind, 'other', 'Other', '')],
			create,
			reload,
			save,
			ondelete,
			onclose,
			loadError: '',
			onretry,
			...extra
		}
	});
	return { create, save, reload, ondelete, onclose, onretry };
}

// A category's count is THE counted noun (countWords), digits grouped over 999 (Task 179).
describe('a category row counts what is in it in the one number style', () => {
	it('"1,234 things", "1 thing", "0 things"', () => {
		section('icon', 'bare', vi.fn().mockResolvedValue(undefined), { counts: new Map([['pets', 1234], ['pics', 1]]) });
		const text = document.body.textContent ?? '';
		expect(text).toContain('1,234 things');
		expect(text).toContain('1 thing');
		expect(text).toContain('0 things');
	});
});

async function chooseInEditor(dialogName: string, value: string) {
	const dlg = await screen.findByRole('dialog', { name: dialogName });
	await fireEvent.input(within(dlg).getByRole('combobox'), { target: { value } });
	await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
	await waitFor(() => expect(screen.queryByRole('dialog', { name: dialogName })).toBeNull());
}

for (const kind of ['icon', 'background', 'detector'] as const) {
	describe(`${kind} categories: every category can have its own icon (optional)`, () => {
		it('each row shows the category’s own icon; a stored picture is drawn as an image', () => {
			section(kind);
			const list = screen.getByRole('list', { name: 'Your categories' });
			const marks = [...list.querySelectorAll('[data-category-icon]')];
			expect(marks.map((m) => m.getAttribute('data-category-icon'))).toEqual(['mdi:dog', picMark(kind), '']);
			expect(marks[1].querySelector('img')?.getAttribute('src')).toContain('/pictures/7.png');
		});

		it('a row with no icon shows no picture, keeps an icon-wide space so the names line up, and says nothing to screen readers (Task 87)', () => {
			section(kind);
			const list = screen.getByRole('list', { name: 'Your categories' });
			const rows = [...list.querySelectorAll('li')];
			const bare = rows.find((r) => r.textContent?.includes('Bare'))!;
			const mark = bare.querySelector('[data-category-icon]')!;
			expect(mark.hasAttribute('data-no-icon')).toBe(true);
			expect(mark.getAttribute('aria-hidden')).toBe('true');
			expect(mark.getAttribute('role')).toBeNull();
			expect(mark.getAttribute('aria-label')).toBeNull();
			expect(mark.getAttribute('title')).toBeNull();
			expect(mark.children).toHaveLength(0);
			expect(mark.textContent).toBe('');
			// The same element and class as a row with an icon, so it takes the same width (.cat-icon is
			// 18px wide, fixed) and the names start at the same place.
			for (const r of rows) {
				const first = r.firstElementChild!;
				expect(first.classList.contains('cat-icon')).toBe(true);
				expect(first.nextElementSibling!.classList.contains('cat-name')).toBe(true);
			}
			expect(within(bare).queryByRole('img')).toBeNull();
		});

		it('a stored picture that can’t be loaded is still flagged: the plain unavailable mark, "Icon unavailable" (fix round 1, Task 87)', async () => {
			section(kind);
			const list = screen.getByRole('list', { name: 'Your categories' });
			const img = list.querySelector(`[data-category-icon="${picMark(kind)}"] img`)!;
			await fireEvent.error(img);
			const mark = await within(list).findByRole('img', { name: 'Icon unavailable' });
			expect(mark.getAttribute('title')).toBe('Icon unavailable');
			expect(mark.getAttribute('data-category-icon')).toBe(picMark(kind));
			expect(mark.querySelector('img')).toBeNull();
			// The other row keeps its own icon.
			expect(list.querySelector('[data-category-icon="mdi:dog"]')!.hasAttribute('data-picture-unavailable')).toBe(false);
		});

		it('Add a category is one row: the Name box, then Add category; no Icon field (Task 85)', () => {
			section(kind);
			const form = document.querySelector('[data-category-add-form]') as HTMLElement;
			expect(within(form).getByRole('heading', { name: 'Add a category' })).toBeTruthy();
			const row = form.querySelector('[data-category-add-row]') as HTMLElement;
			expect(row).toBeTruthy();
			// The box first (left), the button last (right), both in the one row.
			expect(row.firstElementChild!.querySelector('input[aria-label="New category name"]')).toBeTruthy();
			expect(row.lastElementChild!.textContent).toContain('Add category');
			expect(row.lastElementChild!.tagName).toBe('BUTTON');
			expect(within(form).queryByText('Icon')).toBeNull();
			expect(within(form).queryByRole('button', { name: /Edit icon/ })).toBeNull();
			expect(within(form).queryByTestId('icon-summary-text')).toBeNull();
		});

		it('Add category makes it with no icon, then THE Edit category dialog opens on the new one (No icon); Cancel leaves it with none', async () => {
			const { create, save } = section(kind, 'bare');
			const form = document.querySelector('[data-category-add-form]') as HTMLElement;
			await fireEvent.input(within(form).getByRole('textbox', { name: 'New category name' }), { target: { value: 'Plain' } });
			await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
			await waitFor(() => expect(create).toHaveBeenCalledWith('Plain'));
			expect(create.mock.calls[0]).toHaveLength(1);
			// (This test's list doesn't reload, so the "new" category is the existing no-icon row with the returned id.)
			const dlg = await screen.findByRole('dialog', { name: /^Edit category: / });
			expect((within(dlg).getByRole('textbox', { name: 'Name' }) as HTMLInputElement).value).toBe('Bare');
			expect(within(dlg).getByTestId('icon-summary-text').textContent?.trim()).toBe('No icon');
			expect(within(dlg).getByRole('button', { name: /Choose an icon/ })).toBeTruthy();
			await fireEvent.click(within(dlg).getByRole('button', { name: 'Cancel' }));
			await waitFor(() => expect(screen.queryByRole('dialog', { name: /^Edit category: / })).toBeNull());
			expect(save).not.toHaveBeenCalled();
			expect(screen.queryByTestId('category-added-missing')).toBeNull();
		});

		it('an icon can be chosen in the Edit dialog that opens after Add category', async () => {
			const { save } = section(kind, 'bare');
			const form = document.querySelector('[data-category-add-form]') as HTMLElement;
			await fireEvent.input(within(form).getByRole('textbox', { name: 'New category name' }), { target: { value: 'Holidays' } });
			await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
			const dlg = await screen.findByRole('dialog', { name: /^Edit category: / });
			await fireEvent.click(within(dlg).getByRole('button', { name: /Choose an icon/ }));
			await chooseInEditor(`Icon for ${kind} category "Bare"`, 'mdi:beach');
			await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
			await waitFor(() => expect(save).toHaveBeenCalledWith('bare', { icon: 'mdi:beach' }));
		});

		it('Edit… offers No icon (the ×, as a tile’s icon has); saving with No icon stores an empty icon (Task 87)', async () => {
			const { save } = section(kind);
			await fireEvent.click(screen.getByRole('button', { name: 'Edit category Pets' }));
			const dlg = await screen.findByRole('dialog', { name: /^Edit category: / });
			await fireEvent.click(within(dlg).getByRole('button', { name: 'No icon' }));
			expect(within(dlg).getByTestId('icon-summary-text').textContent?.trim()).toBe('No icon');
			// No icon chosen: the × goes (nothing to clear), as on a tile.
			expect(within(dlg).queryByRole('button', { name: 'No icon' })).toBeNull();
			await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
			await waitFor(() => expect(save).toHaveBeenCalledWith('pets', { icon: '' }));
		});

		it('a picture icon has the × "No icon" in the icon editor too, and no "always has an icon" note (Task 87)', async () => {
			const { save } = section(kind);
			await fireEvent.click(screen.getByRole('button', { name: 'Edit category Pics' }));
			const dlg = await screen.findByRole('dialog', { name: /^Edit category: / });
			await fireEvent.click(within(dlg).getByRole('button', { name: /Edit icon/ }));
			const editor = await screen.findByRole('dialog', { name: `Icon for ${kind} category "Pics"` });
			expect(within(editor).queryByTestId('icon-required-note')).toBeNull();
			expect(editor.textContent).not.toContain('always has an icon');
			await fireEvent.click(within(editor).getByRole('button', { name: 'No icon' }));
			await fireEvent.click(within(editor).getByRole('button', { name: /^Save$/ }));
			await waitFor(() => expect(screen.queryByRole('dialog', { name: `Icon for ${kind} category "Pics"` })).toBeNull());
			expect(within(dlg).getByTestId('icon-summary-text').textContent?.trim()).toBe('No icon');
			await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
			await waitFor(() => expect(save).toHaveBeenCalledWith('pics', { icon: '' }));
		});

		it('a create that fails says "Couldn’t add the category", reloads nothing and opens no Edit dialog (fix round 1)', async () => {
			const { create, reload } = section(kind);
			create.mockRejectedValue(new Error('The server is busy.'));
			const form = document.querySelector('[data-category-add-form]') as HTMLElement;
			await fireEvent.input(within(form).getByRole('textbox', { name: 'New category name' }), { target: { value: 'Broken' } });
			await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
			const err = await within(form).findByRole('alert');
			expect(err.textContent).toBe("Couldn't add the category: The server is busy.");
			expect(reload).not.toHaveBeenCalled();
			expect((within(form).getByRole('textbox', { name: 'New category name' }) as HTMLInputElement).value).toBe('Broken');
			expect(screen.queryByRole('dialog', { name: /^Edit category: / })).toBeNull();
			expect(toastMock.success).not.toHaveBeenCalled();
		});

		it('added but the list couldn’t be reloaded: it says so (never "Couldn’t add"), and opens no Edit dialog (fix round 1)', async () => {
			const reload = vi.fn().mockRejectedValue(new Error('the network is down'));
			const { create } = section(kind, 'bare', reload);
			const form = document.querySelector('[data-category-add-form]') as HTMLElement;
			await fireEvent.input(within(form).getByRole('textbox', { name: 'New category name' }), { target: { value: 'Holidays' } });
			await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
			const err = await within(form).findByTestId('category-reload-error');
			expect(err.getAttribute('role')).toBe('alert');
			expect(err.textContent).toBe(`Added "Holidays", but the list couldn't be reloaded: the network is down. Reload the page to see it.`);
			expect(create).toHaveBeenCalledWith('Holidays');
			expect(form.textContent).not.toContain("Couldn't add");
			expect(screen.queryByRole('dialog', { name: /^Edit category: / })).toBeNull();
			expect(screen.queryByTestId('category-added-missing')).toBeNull();
		});

		it('a new category missing from the reloaded list is said, visibly; no Edit dialog (never silent)', async () => {
			section(kind, 'gone');
			const form = document.querySelector('[data-category-add-form]') as HTMLElement;
			await fireEvent.input(within(form).getByRole('textbox', { name: 'New category name' }), { target: { value: 'Lost' } });
			await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
			const err = await screen.findByTestId('category-added-missing');
			expect(err.getAttribute('role')).toBe('alert');
			expect(err.textContent).toBe(`"Lost" was added, but it isn't in the list below, so its icon can't be chosen yet. Reload the page, then use Edit… on it.`);
			expect(screen.queryByRole('dialog', { name: /^Edit category: / })).toBeNull();
		});

		it('Edit… changes Name and Icon; the editor’s title names the category', async () => {
			const { save } = section(kind);
			await fireEvent.click(screen.getByRole('button', { name: 'Edit category Pets' }));
			const dlg = await screen.findByRole('dialog', { name: /^Edit category: / });
			expect(within(dlg).getByTestId('icon-summary-text').textContent).toContain('mdi:dog');
			expect(within(dlg).getByRole('button', { name: 'No icon' })).toBeTruthy();
			await fireEvent.click(within(dlg).getByRole('button', { name: /Edit icon/ }));
			await chooseInEditor(`Icon for ${kind} category "Pets"`, 'mdi:server');
			await fireEvent.input(within(dlg).getByRole('textbox', { name: 'Name' }), { target: { value: 'Animals' } });
			await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
			await waitFor(() => expect(save).toHaveBeenCalledWith('pets', { name: 'Animals', icon: 'mdi:server' }));
		});

		it('an upload in a category’s icon editor goes into Uploads, with no question, and becomes its icon', async () => {
			const beach = { ref: 'yours:8', name: 'beach', address: '/pictures/8.png' };
			api.uploadPicture.mockResolvedValue({ entry: beach, reused: false });
			const { save } = section(kind);
			await fireEvent.click(screen.getByRole('button', { name: 'Edit category Pets' }));
			const dlg = await screen.findByRole('dialog', { name: /^Edit category: / });
			await fireEvent.click(within(dlg).getByRole('button', { name: /Edit icon/ }));
			const editor = await screen.findByRole('dialog', { name: `Icon for ${kind} category "Pets"` });
			expect(within(editor).getByTestId('icon-upload-hint').textContent).toBe('Uploads go into Uploads in Settings › Icons. To move one, open Settings › Icons and use its Edit…');
			const file = new File([new Uint8Array([137, 80, 78, 71])], 'beach.png', { type: 'image/png' });
			await fireEvent.change(within(editor).getByLabelText('Upload custom icon image'), { target: { files: [file] } });
			await waitFor(() => expect(api.uploadPicture).toHaveBeenCalledTimes(1));
			// Into Uploads: the upload names no category (the server keeps every upload in Uploads), only the name to fall back on.
			expect(api.uploadPicture).toHaveBeenCalledWith('icon', file, { tileName: 'Pets' });
			// No question about which icon category it belongs in: no other dialog (Manage categories, Edit category and the icon editor), no category drop-down.
			expect(screen.getAllByRole('dialog').map((d) => d.getAttribute('aria-label') ?? d.querySelector('h2')?.textContent?.trim())).toHaveLength(3);
			expect(within(editor).queryByRole('combobox', { name: /categor/i })).toBeNull();
			await waitFor(() => expect((within(editor).getByRole('button', { name: /^Save$/ }) as HTMLButtonElement).disabled).toBe(false));
			await fireEvent.click(within(editor).getByRole('button', { name: /^Save$/ }));
			await waitFor(() => expect(screen.queryByRole('dialog', { name: `Icon for ${kind} category "Pets"` })).toBeNull());
			await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
			// Its pointer (Discovery's category: the picture's address, as it stores icons until phase 3.7).
			await waitFor(() => expect(save).toHaveBeenCalledWith('pets', { icon: kind === 'detector' ? beach.address : beach.ref }));
		});
	});
}

// Task 96: THE Manage categories dialog, the same for all three kinds; only the title and data differ.
const TITLES = { icon: 'Icon categories', background: 'Background categories', detector: 'Discovery categories' } as const;
for (const kind of ['icon', 'background', 'detector'] as const) {
	describe(`the Manage categories dialog (${kind})`, () => {
		it(`is titled "${TITLES[kind]}", with the × and no footer button; your categories have Edit… and Delete`, () => {
			const { ondelete, onclose } = section(kind);
			const dlg = screen.getByRole('dialog', { name: TITLES[kind] });
			expect(dlg.querySelector('.modal-footer')).toBeNull();
			const mine = within(dlg).getByRole('list', { name: 'Your categories' });
			const pets = within(mine).getAllByRole('listitem')[0];
			expect(within(pets).getByRole('button', { name: 'Edit category Pets' })).toBeTruthy();
			fireEvent.click(within(pets).getByRole('button', { name: 'Delete category Pets' }));
			expect(ondelete).toHaveBeenCalledWith(expect.objectContaining({ id: 'pets' }));
			fireEvent.click(within(dlg).getByRole('button', { name: /close/i }));
			expect(onclose).toHaveBeenCalled();
		});

		it('lists the built-in categories read-only (icon and name, no buttons), with the built-in hint', () => {
			section(kind);
			const dlg = screen.getByRole('dialog', { name: TITLES[kind] });
			const built = within(dlg).getByRole('list', { name: 'Built-in categories' });
			const rows = within(built).getAllByRole('listitem');
			expect(rows.map((r) => r.textContent?.trim())).toEqual(['Uploads', 'Other']);
			expect(within(built).queryAllByRole('button')).toHaveLength(0);
			expect(within(dlg).getByText("Built-in categories can't be changed or deleted, but you can use them.")).toBeTruthy();
			// In the order: your categories, the add form, then the built-in ones.
			const order = [...dlg.querySelectorAll('[aria-label="Your categories"], [data-category-add-form], [data-builtin-categories]')];
			expect(order.map((e) => (e.hasAttribute('data-category-add-form') ? 'add' : e.hasAttribute('data-builtin-categories') ? 'built' : 'mine'))).toEqual(['mine', 'add', 'built']);
		});

		it('a list that could not be read says so, with Retry (never an empty dialog)', async () => {
			const { onretry } = section(kind, 'bare', undefined, { loaded: false, loadFailed: true, categories: [], builtIns: [], loadError: 'HOPS is not responding' });
			const dlg = screen.getByRole('dialog', { name: TITLES[kind] });
			expect(within(dlg).getByText(/Couldn.t load the categories/)).toBeTruthy();
			await fireEvent.click(within(dlg).getByRole('button', { name: 'Retry the categories' }));
			expect(onretry).toHaveBeenCalled();
		});

		it('marks the category the address names (an in-use question’s Locate)', async () => {
			section(kind, 'bare', undefined, { reveal: 'pics' });
			const row = document.querySelector('[data-category-row="pics"]')!;
			await waitFor(() => expect(row.hasAttribute('data-revealed')).toBe(true));
		});
	});
}
