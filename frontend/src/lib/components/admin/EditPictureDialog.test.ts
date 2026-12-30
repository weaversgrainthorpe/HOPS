// R3.4 review B14: Edit…'s Category list is drawn as the one list's (Uploads, Discovered, then a "Categories" group):
// no "Your icons" or "Your backgrounds" group heading, as there is no such section any more.
import { describe, it, expect, vi } from 'vitest';
import { render, fireEvent } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import EditPictureDialog from './EditPictureDialog.svelte';
import { PICTURE_RIGHTS_HINT } from '#lib/icons/iconManage.ts';

const preview = createRawSnippet(() => ({ render: () => '<span>pic</span>' }));

describe('Edit…: the Category list', () => {
	for (const noun of ['icon', 'background'] as const) {
		it(`${noun}: no "Your …" group heading`, () => {
			const { container } = render(EditPictureDialog, {
				id: 'pic', noun, name: 'Plex', category: 'uploads', firstIds: ['uploads'],
				categories: [{ id: 'uploads', name: 'Uploads' }, { id: 'c1', name: 'Servers' }], preview, facts: '', save: vi.fn(), onclose: vi.fn()
			});
			const groups = [...container.ownerDocument.querySelectorAll('select optgroup')].map((g) => (g as HTMLOptGroupElement).label);
			expect(groups.filter((l) => /^Your /.test(l))).toEqual([]);
		});
	}
	// Task 6.5: most of the icon sets' icons are in no category of yours; the list showed an empty box for them.
	it('a built-in icon in no category says "No category", and saving its name alone leaves it so', async () => {
		const save = vi.fn().mockResolvedValue(undefined);
		const r = render(EditPictureDialog, {
			id: 'pic', noun: 'icon', name: '0', category: '', firstIds: ['uploads'],
			categories: [{ id: 'uploads', name: 'Uploads' }, { id: 'c1', name: 'Servers' }], preview, facts: '', save, onclose: vi.fn()
		});
		const list = r.getByLabelText('Category') as HTMLSelectElement;
		expect(list.selectedOptions[0]?.textContent).toBe('No category');
		await fireEvent.input(r.getByLabelText('Name'), { target: { value: 'Zero' } });
		await fireEvent.click(r.getByRole('button', { name: 'Save' }));
		expect(save).toHaveBeenCalledWith({ name: 'Zero' });
	});
	it('one that has a category is never offered "No category"', () => {
		const r = render(EditPictureDialog, {
			id: 'pic', noun: 'icon', name: 'Plex', category: 'c1', firstIds: ['uploads'],
			categories: [{ id: 'uploads', name: 'Uploads' }, { id: 'c1', name: 'Servers' }], preview, facts: '', save: vi.fn(), onclose: vi.fn()
		});
		expect([...(r.getByLabelText('Category') as HTMLSelectElement).options].map((o) => o.textContent)).toEqual(['Uploads', 'Servers']);
	});
});

// Task 5.A8b, U4 (owner 2026-12-22: "replace picture"): one of yours has Replace picture; the file goes only with Save.
describe('Edit…: Replace picture', () => {
	const base = {
		id: 'pic', noun: 'icon' as const, name: 'router', category: 'uploads', firstIds: ['uploads'],
		categories: [{ id: 'uploads', name: 'Uploads' }], preview, facts: 'Uploaded · 2 KB', onclose: vi.fn()
	};
	it('is offered only for one of yours', () => {
		const builtIn = render(EditPictureDialog, { ...base, save: vi.fn() });
		expect(builtIn.queryByRole('button', { name: 'Replace picture' })).toBeNull();
		builtIn.unmount();
		const yours = render(EditPictureDialog, { ...base, save: vi.fn(), replace: { accept: ['image/png'], problem: () => null } });
		expect(yours.getByRole('button', { name: 'Replace picture' })).toBeTruthy();
	});
	// R18: one short line wherever a picture is added.
	it('has the right-to-use line where a new file can be chosen, and only there', () => {
		const builtIn = render(EditPictureDialog, { ...base, save: vi.fn() });
		expect(builtIn.queryByTestId('picture-rights-hint')).toBeNull();
		builtIn.unmount();
		const yours = render(EditPictureDialog, { ...base, save: vi.fn(), replace: { accept: ['image/png'], problem: () => null } });
		expect(yours.getByTestId('picture-rights-hint').textContent).toBe(PICTURE_RIGHTS_HINT);
	});
	it('sends the chosen file with Save, and says so before', async () => {
		const save = vi.fn().mockResolvedValue(undefined);
		const r = render(EditPictureDialog, { ...base, save, replace: { accept: ['image/png'], problem: () => null } });
		const file = new File([new Uint8Array([137, 80, 78, 71])], 'new-router.png', { type: 'image/png' });
		await fireEvent.change(r.getByTestId('replace-picture-input'), { target: { files: [file] } });
		expect(r.getByTestId('edit-facts').textContent).toBe(
			'New picture: new-router.png. Click Save to show it wherever this icon is used; Cancel keeps the old one.'
		);
		expect(save).not.toHaveBeenCalled();
		await fireEvent.click(r.getByRole('button', { name: 'Save' }));
		expect(save).toHaveBeenCalledWith({ file });
	});
	it('refuses a file an upload would refuse, and keeps the old picture', async () => {
		const save = vi.fn();
		const r = render(EditPictureDialog, { ...base, save, replace: { accept: ['image/png'], problem: () => 'This file is not a picture HOPS can use.' } });
		await fireEvent.change(r.getByTestId('replace-picture-input'), { target: { files: [new File(['x'], 'notes.txt')] } });
		expect(r.getByRole('alert').textContent).toBe('This file is not a picture HOPS can use.');
		expect(r.getByTestId('edit-facts').textContent).toBe('Uploaded · 2 KB');
	});
	it('a failed replace stays open and says what failed, with nothing changed', async () => {
		const save = vi.fn().mockRejectedValue(new Error('Not changed: that file is already the picture of "router", so nothing was changed. Choose another file.'));
		const onclose = vi.fn();
		const r = render(EditPictureDialog, { ...base, onclose, save, replace: { accept: ['image/png'], problem: () => null } });
		await fireEvent.change(r.getByTestId('replace-picture-input'), { target: { files: [new File(['x'], 'a.png', { type: 'image/png' })] } });
		await fireEvent.click(r.getByRole('button', { name: 'Save' }));
		expect((await r.findByRole('alert')).textContent).toContain(`Couldn't save "router": `);
		expect(onclose).not.toHaveBeenCalled();
	});
});
