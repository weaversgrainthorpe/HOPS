// Task 5.A8c (S5): a box that must be filled in and was left empty gets HOPS's own words, under the box, as the folder
// dialog does ("A folder needs a name."), never the browser's "Please fill out this field." (its words, its spelling,
// its look). Every form with a box that must be filled in has novalidate, so the browser never answers for HOPS.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';

vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	login: vi.fn()
}));

import * as api from '#lib/utils/api.ts';
import EntryEditModal from './admin/EntryEditModal.svelte';
import TabEditModal from './admin/TabEditModal.svelte';
import LoginDialog from './LoginDialog.svelte';
import RestoreBackupDialog from './admin/RestoreBackupDialog.svelte';
import { editMode } from '#lib/stores/editMode.ts';
import type { TileItem } from '#lib/types/index.ts';

const SRC = resolve(process.cwd(), 'src');
const svelteFiles = (dir: string): string[] =>
	readdirSync(dir).flatMap((n) => {
		const p = join(dir, n);
		return statSync(p).isDirectory() ? svelteFiles(p) : n.endsWith('.svelte') ? [p] : [];
	});

describe('a box left empty: HOPS\'s own words', () => {
	beforeEach(() => editMode.set(true));
	afterEach(() => editMode.set(false));

	it('every form with a box that must be filled in has novalidate (the browser never answers for HOPS)', () => {
		const files = svelteFiles(SRC);
		expect(files.length).toBeGreaterThan(150);
		const bad: string[] = [];
		let forms = 0;
		for (const f of files) {
			const text = readFileSync(f, 'utf8');
			for (const m of text.matchAll(/<form\b[^>]*>([\s\S]*?)<\/form>/g)) {
				if (!/\srequired\b/.test(m[1])) continue;
				forms++;
				// The opening tag ends at the ">" that ends its line (its handlers hold "=>").
				const open = m[0].slice(0, m[0].search(/>\s*\n/) + 1);
				if (!/\snovalidate\b/.test(open)) bad.push(relative(SRC, f));
			}
		}
		expect(forms, 'forms with a box that must be filled in').toBeGreaterThan(4);
		expect(bad).toEqual([]);
	});

	it('a new tile with no name: "A tile needs a name.", under Name, and nothing is saved', async () => {
		const onSave = vi.fn();
		const entry: TileItem = { id: '', kind: 'link', name: '', link: { url: 'http://x.test', statusCheck: false }, icon: 'mdi:lan', size: 'medium' };
		render(EntryEditModal, { entry, onSave, onCancel: vi.fn() });
		await tick();
		await fireEvent.submit(document.getElementById('entry-edit-form')!);
		expect(screen.getByText('A tile needs a name.')).toBeTruthy();
		expect(onSave).not.toHaveBeenCalled();
	});

	it('a note with no heading: "A note needs a name."', async () => {
		const onSave = vi.fn();
		const entry: TileItem = { id: '', kind: 'note', name: '  ', size: 'medium' } as TileItem;
		render(EntryEditModal, { entry, onSave, onCancel: vi.fn() });
		await tick();
		await fireEvent.submit(document.getElementById('entry-edit-form')!);
		expect(screen.getByText('A note needs a name.')).toBeTruthy();
		expect(onSave).not.toHaveBeenCalled();
	});

	it('a tab with no name: "A tab needs a name.", never a silent refusal', async () => {
		const onSave = vi.fn();
		render(TabEditModal, { tabName: '', onSave, onCancel: vi.fn() });
		await tick();
		await fireEvent.submit(document.getElementById('tab-edit-form')!);
		expect(screen.getByText('A tab needs a name.')).toBeTruthy();
		expect(onSave).not.toHaveBeenCalled();
	});

	it('Sign in with no password: "Type the password, then click Sign in.", and nothing is sent', async () => {
		(api.login as unknown as ReturnType<typeof vi.fn>).mockReset();
		render(LoginDialog, { onSuccess: vi.fn(), onCancel: vi.fn() });
		await fireEvent.submit(screen.getByLabelText('Password').closest('form')!);
		expect(screen.getByText('Type the password, then click Sign in.')).toBeTruthy();
		expect(api.login).not.toHaveBeenCalled();
	});

	it('Restore with the boxes empty: each box says what to type', async () => {
		const onrestore = vi.fn();
		render(RestoreBackupDialog, { title: 'Restore the backup?', onrestore, oncancel: vi.fn() });
		await fireEvent.submit(document.getElementById('restore-backup-form')!);
		expect(screen.getByText('Type a new password.')).toBeTruthy();
		expect(screen.getByText('Type the new password again.')).toBeTruthy();
		expect(onrestore).not.toHaveBeenCalled();
	});
});
