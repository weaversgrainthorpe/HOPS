// R3.4 review B14: Edit…'s Category list is drawn as the one list's (Uploads, Discovered, then a "Categories" group):
// no "Your icons" or "Your backgrounds" group heading, as there is no such section any more.
import { describe, it, expect, vi } from 'vitest';
import { render } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import EditPictureDialog from './EditPictureDialog.svelte';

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
});
