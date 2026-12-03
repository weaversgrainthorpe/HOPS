// R3.4 review B13: under Source Both (or Yours, or All built-in) the Category counts add up, with one honest line for
// the built-in icons that live only in their set's own categories, and the overlap note when an icon is counted twice.
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen } from '@testing-library/svelte';
import { pictureList, pictureRow, pictureUsage } from '../../../test/pictureListFixture';
import { SET_CATEGORY_NOTE } from '$lib/pictures/pictureList';

const api = vi.hoisted(() => ({ getPictureList: vi.fn(), getPictureUsage: vi.fn() }));
vi.mock('$lib/utils/api', async () => ({ ...(await vi.importActual<object>('$lib/utils/api')), ...api }));

import PictureList from './PictureList.svelte';

const rows = [pictureRow('yours:1', 'Sky')];
beforeEach(() => {
	for (const f of Object.values(api)) f.mockReset();
	api.getPictureUsage.mockResolvedValue(pictureUsage());
});

describe('PictureList: the Category counts add up (B13)', () => {
	it("says how many built-ins are only in a set's own categories, and that an icon can be counted twice", async () => {
		api.getPictureList.mockResolvedValue(pictureList(rows, { all: 15000, setOnly: 1234, overlap: 56 }));
		render(PictureList, { props: { kind: 'icon', mode: 'manage' } });
		const line = await screen.findByTestId('set-only-count');
		expect(line.textContent?.trim()).toBe("In a set's own categories — 1,234 (choose the set as Source to see them)");
		expect(screen.getByTestId('category-overlap-note').textContent?.trim()).toBe(SET_CATEGORY_NOTE);
	});
	it('says neither when there is nothing to say', async () => {
		api.getPictureList.mockResolvedValue(pictureList(rows));
		render(PictureList, { props: { kind: 'icon', mode: 'manage' } });
		await screen.findByRole('list', { name: 'Icons' });
		expect(screen.queryByTestId('set-only-count')).toBeNull();
		expect(screen.queryByTestId('category-overlap-note')).toBeNull();
	});
});
