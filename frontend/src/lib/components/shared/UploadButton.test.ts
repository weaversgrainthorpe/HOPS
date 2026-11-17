import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import UploadButton from './UploadButton.svelte';

// Task 48: Settings › Icons and Settings › Backgrounds have the same upload button (one component:
// the same icon, style and label pattern, "Upload icons" against "Upload backgrounds").
const src = (p: string) => readFileSync(resolve(process.cwd(), p), 'utf8');
const shape = (b: HTMLElement) => ({
	className: b.className.replace(/svelte-[a-z0-9]+/g, '').replace(/\s+/g, ' ').trim(),
	icon: b.querySelector('svg')?.outerHTML.replace(/svelte-[a-z0-9]+/g, '') ?? b.innerHTML.replace(/Upload \w+/, '')
});

describe('UploadButton', () => {
	it('renders the same icon and class for icons and backgrounds; only the word differs', () => {
		const a = render(UploadButton, { what: 'icons', inputLabel: 'Choose icon images to upload', accept: ['image/png'], onfiles: () => {} });
		const icons = screen.getByRole('button', { name: 'Upload icons' });
		const one = shape(icons);
		a.unmount();
		render(UploadButton, { what: 'backgrounds', inputLabel: 'Choose background pictures to upload', accept: ['image/jpeg'], onfiles: () => {} });
		const bgs = screen.getByRole('button', { name: 'Upload backgrounds' });
		expect(shape(bgs)).toEqual(one);
		expect(one.className).toContain('upload-button');
		expect(one.className).toContain('btn-primary');
	});

	it('both pages use it, and neither draws an upload button of its own', () => {
		for (const page of ['src/routes/settings/icons/+page.svelte', 'src/routes/settings/backgrounds/+page.svelte']) {
			const s = src(page);
			expect(s, page).toMatch(/<UploadButton\b/);
			expect(s, page).not.toMatch(/mdi:upload/);
			expect(s, page).not.toMatch(/type="file"/);
		}
	});

	it('hands the chosen files over and clears the input, so the same file can be chosen again', async () => {
		const onfiles = vi.fn();
		render(UploadButton, { what: 'icons', inputLabel: 'Choose', accept: ['image/png'], onfiles });
		const input = screen.getByLabelText('Choose') as HTMLInputElement;
		expect(input.multiple).toBe(true);
		expect(input.accept).toBe('image/png');
		const f = new File(['x'], 'a.png', { type: 'image/png' });
		Object.defineProperty(input, 'files', { value: [f], configurable: true });
		// A file input's value can't be set to a name in a test; watch what is written to it instead.
		const written: string[] = [];
		Object.defineProperty(input, 'value', { configurable: true, get: () => 'C:\\fakepath\\a.png', set: (v: string) => written.push(v) });
		await fireEvent.change(input);
		expect(onfiles).toHaveBeenCalledWith([f]);
		expect(written).toEqual(['']);
	});
});
