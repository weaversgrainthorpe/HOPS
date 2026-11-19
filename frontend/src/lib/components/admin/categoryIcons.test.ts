import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';

// Task 82 (owner ruling 2026-11-19): every category has an icon, of every kind. Icon, background and
// detector categories are added and edited with the same form and dialog (YourCategories,
// CategoryAddForm, CategoryEditDialog); only the data differs. The icon field opens the one icon editor,
// titled with what the icon is for; an upload there goes into Uploads with no question. A picker's add
// form asks the Name only, with one line saying where to change the icon.
const api = vi.hoisted(() => ({
	getIcons: vi.fn(),
	getIconCategories: vi.fn(),
	getIconUsage: vi.fn(),
	uploadIcon: vi.fn()
}));
vi.mock('$lib/utils/api', async () => ({
	...(await vi.importActual<object>('$lib/utils/api')),
	...api
}));
const names = vi.hoisted(() => ({ load: vi.fn() }));
vi.mock('$lib/icons/iconNames', () => ({ loadIconNames: names.load }));
const toastMock = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() }));
vi.mock('$lib/stores/toast', () => ({ toast: toastMock }));

import YourCategories from './YourCategories.svelte';
import CategoryAddForm from './CategoryAddForm.svelte';
import { resetIconLibrary } from '$lib/icons/iconLibrary';
import type { CategoryKind } from '$lib/icons/categoryIcon';

beforeEach(() => {
	resetIconLibrary();
	for (const f of Object.values(api)) f.mockReset();
	api.getIcons.mockResolvedValue([]);
	api.getIconCategories.mockResolvedValue([{ id: 'uploads', name: 'Uploads', icon: 'mdi:cloud-upload-outline', order: -1, isPreset: true, createdAt: '' }]);
	api.getIconUsage.mockResolvedValue({ fetchedAt: 'now', icons: {} });
	names.load.mockReset();
	names.load.mockResolvedValue({ suggest: [], known: new Set(['mdi:server', 'mdi:beach']) });
	for (const f of Object.values(toastMock)) f.mockReset();
});

const DEFAULTS: Record<CategoryKind, string> = { icon: 'mdi:folder', background: 'mdi:folder-image', detector: 'mdi:folder' };

function section(kind: CategoryKind) {
	const create = vi.fn().mockResolvedValue(undefined);
	const save = vi.fn().mockResolvedValue(undefined);
	render(YourCategories, {
		props: {
			kind,
			categories: [
				{ id: 'pets', name: 'Pets', icon: 'mdi:dog' },
				{ id: 'pics', name: 'Pics', icon: '/icons/cat.png' }
			],
			takenNames: ['Pets', 'Pics'],
			counts: new Map(),
			noun: { one: 'thing', many: 'things' },
			loaded: true,
			loadFailed: false,
			hasBuiltIns: true,
			create,
			save,
			ondelete: vi.fn()
		}
	});
	return { create, save };
}

async function chooseInEditor(dialogName: string, value: string) {
	const dlg = await screen.findByRole('dialog', { name: dialogName });
	await fireEvent.input(within(dlg).getByRole('combobox'), { target: { value } });
	await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
	await waitFor(() => expect(screen.queryByRole('dialog', { name: dialogName })).toBeNull());
}

for (const kind of ['icon', 'background', 'detector'] as const) {
	describe(`${kind} categories: every category has an icon`, () => {
		it('each row shows the category’s own icon; a stored picture is drawn as an image', () => {
			section(kind);
			const list = screen.getByRole('list', { name: `Your ${kind} categories` });
			const marks = [...list.querySelectorAll('[data-category-icon]')];
			expect(marks.map((m) => m.getAttribute('data-category-icon'))).toEqual(['mdi:dog', '/icons/cat.png']);
			expect(marks[1].querySelector('img')?.getAttribute('src')).toContain('/icons/cat.png');
		});

		it('a stored picture that can’t be loaded shows the folder instead, marked "Picture unavailable" (fix round 1)', async () => {
			section(kind);
			const list = screen.getByRole('list', { name: `Your ${kind} categories` });
			const img = list.querySelector('[data-category-icon="/icons/cat.png"] img')!;
			await fireEvent.error(img);
			const mark = await within(list).findByRole('img', { name: 'Picture unavailable' });
			expect(mark.getAttribute('title')).toBe('Picture unavailable');
			expect(mark.getAttribute('data-category-icon')).toBe('/icons/cat.png');
			expect(mark.querySelector('img')).toBeNull();
			// The other row keeps its own icon.
			expect(list.querySelector('[data-category-icon="mdi:dog"]')!.hasAttribute('data-picture-unavailable')).toBe(false);
		});

		it('Add a category asks for Name and Icon (starting with the kind’s folder) and sends the icon', async () => {
			const { create } = section(kind);
			const form = document.querySelector('[data-category-add-form]') as HTMLElement;
			expect(within(form).getByText('Icon')).toBeTruthy();
			expect(within(form).getByTestId('icon-summary-text').textContent).toContain(DEFAULTS[kind]);
			expect(within(form).queryByRole('button', { name: 'No icon' })).toBeNull();
			expect(within(form).queryByTestId('category-icon-note')).toBeNull();
			await fireEvent.input(within(form).getByRole('textbox', { name: 'New category name' }), { target: { value: 'Holidays' } });
			await fireEvent.click(within(form).getByRole('button', { name: /Edit icon/ }));
			await chooseInEditor(`Icon for the new ${kind} category`, 'mdi:beach');
			await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
			await waitFor(() => expect(create).toHaveBeenCalledWith('Holidays', 'mdi:beach'));
		});

		it('Add a category with the icon left alone sends the kind’s folder', async () => {
			const { create } = section(kind);
			const form = document.querySelector('[data-category-add-form]') as HTMLElement;
			await fireEvent.input(within(form).getByRole('textbox', { name: 'New category name' }), { target: { value: 'Plain' } });
			await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
			await waitFor(() => expect(create).toHaveBeenCalledWith('Plain', DEFAULTS[kind]));
		});

		it('Edit… changes Name and Icon; the editor’s title names the category', async () => {
			const { save } = section(kind);
			await fireEvent.click(screen.getByRole('button', { name: 'Edit category Pets' }));
			const dlg = await screen.findByRole('dialog', { name: 'Edit category' });
			expect(within(dlg).getByTestId('icon-summary-text').textContent).toContain('mdi:dog');
			expect(within(dlg).queryByRole('button', { name: 'No icon' })).toBeNull();
			await fireEvent.click(within(dlg).getByRole('button', { name: /Edit icon/ }));
			await chooseInEditor(`Icon for ${kind} category "Pets"`, 'mdi:server');
			await fireEvent.input(within(dlg).getByRole('textbox', { name: 'Name' }), { target: { value: 'Animals' } });
			await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
			await waitFor(() => expect(save).toHaveBeenCalledWith('pets', { name: 'Animals', icon: 'mdi:server' }));
		});

		it('an upload in a category’s icon editor goes into Uploads, with no question, and becomes its icon', async () => {
			api.uploadIcon.mockResolvedValue({ url: '/icons/beach.png', name: 'beach' });
			const { save } = section(kind);
			await fireEvent.click(screen.getByRole('button', { name: 'Edit category Pets' }));
			const dlg = await screen.findByRole('dialog', { name: 'Edit category' });
			await fireEvent.click(within(dlg).getByRole('button', { name: /Edit icon/ }));
			const editor = await screen.findByRole('dialog', { name: `Icon for ${kind} category "Pets"` });
			expect(within(editor).getByTestId('icon-upload-hint').textContent).toContain('Uploaded pictures go into Your icons › Uploads.');
			const file = new File([new Uint8Array([137, 80, 78, 71])], 'beach.png', { type: 'image/png' });
			await fireEvent.change(within(editor).getByLabelText('Upload custom icon image'), { target: { files: [file] } });
			await waitFor(() => expect(api.uploadIcon).toHaveBeenCalledTimes(1));
			expect(api.uploadIcon.mock.calls[0][1]).toMatchObject({ categoryId: 'uploads' });
			// No question about which icon category it belongs in: no other dialog, no category drop-down.
			expect(screen.getAllByRole('dialog').map((d) => d.getAttribute('aria-label') ?? d.querySelector('h2')?.textContent?.trim())).toHaveLength(2);
			expect(within(editor).queryByRole('combobox', { name: /categor/i })).toBeNull();
			await waitFor(() => expect((within(editor).getByRole('button', { name: /^Save$/ }) as HTMLButtonElement).disabled).toBe(false));
			await fireEvent.click(within(editor).getByRole('button', { name: /^Save$/ }));
			await waitFor(() => expect(screen.queryByRole('dialog', { name: `Icon for ${kind} category "Pets"` })).toBeNull());
			await fireEvent.click(within(dlg).getByRole('button', { name: 'Save' }));
			await waitFor(() => expect(save).toHaveBeenCalledWith('pets', { icon: '/icons/beach.png' }));
		});
	});
}

describe('a picker’s add form: the Name only (no icon editor inside a picker inside an icon editor)', () => {
	for (const [kind, place, icon] of [
		['icon', 'Settings › Icons', 'mdi:folder'],
		['background', 'Settings › Backgrounds', 'mdi:folder-image']
	] as const) {
		it(`${kind}: no Icon field, the one line, and the new category gets the kind’s folder`, async () => {
			const create = vi.fn().mockResolvedValue('new-id');
			const onadded = vi.fn();
			render(CategoryAddForm, { props: { kind, inPicker: true, takenNames: [], create, onadded } });
			const form = document.querySelector('[data-category-add-form]') as HTMLElement;
			expect(within(form).queryByText('Icon')).toBeNull();
			expect(within(form).queryByRole('button', { name: /Edit icon/ })).toBeNull();
			expect(within(form).getByTestId('category-icon-note').textContent).toBe(`It gets the folder icon. Change it with Edit… in ${place}.`);
			await fireEvent.input(within(form).getByRole('textbox', { name: 'New category name' }), { target: { value: 'Trips' } });
			await fireEvent.click(within(form).getByRole('button', { name: 'Add category' }));
			await waitFor(() => expect(create).toHaveBeenCalledWith('Trips', icon));
			expect(onadded).toHaveBeenCalledWith({ name: 'Trips', id: 'new-id' });
		});
	}
});
