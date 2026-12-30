// The one Category list (owner ruling 2026-12-04, R3.4 checkpoint: "One list, no notes"; it replaces review ruling B13
// and Task 149's second drop-down):
// - one Category drop-down, "All categories (n)" first;
// - a set chosen as Source that has categories of its own (the server sends setCategories) lists those, Other last,
//   and its choice goes to the server as setCategory; any other Source lists HOPS's categories, sent as category;
// - a category with nothing in it for the Source is left out, except the one chosen, and Uploads and Discovered while
//   Source is All or Yours;
// - no notes about the counts;
// - changing Source starts the list on All (category and setCategory both cleared).
// Source's first choice is "All icons (n)" / "All backgrounds (n)" (the server's label is "All").
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import type { ListCategory, ListSetCategory, PictureList as PictureListAnswer } from '#lib/generated/wire.ts';
import { listCategory, pictureList, pictureRow, pictureUsage } from '../../../test/pictureListFixture';

const api = vi.hoisted(() => ({ getPictureList: vi.fn(), getPictureUsage: vi.fn() }));
vi.mock('#lib/utils/api.ts', async () => ({ ...(await vi.importActual<object>('#lib/utils/api.ts')), ...api }));

import PictureList from './PictureList.svelte';

const rows = [pictureRow('yours:1', 'Sky')];
const SOURCES = [
	{ key: '', label: 'All', count: 120 },
	{ key: 'yours', label: 'Yours', count: 4 },
	{ key: 'builtin', label: 'All built-in', count: 116 },
	{ key: 'app', label: 'Dashboard Icons', count: 60 },
	{ key: 'mdi', label: 'Material Design', count: 56 }
];

/**
 * The fake server's answer for a Source: HOPS's categories counted in it, and, for a set with its own (mdi), its set
 * categories (the real counting is store.ListIcons's, tested in Go). A Source not given reads as All's.
 */
let catsBySource: Record<string, ListCategory[]>;
let setCats: ListSetCategory[];
function answer(ask: { source?: string } = {}): PictureListAnswer {
	const source = ask.source ?? '';
	return pictureList(rows, {
		all: SOURCES.find((s) => s.key === source)!.count,
		sources: SOURCES,
		categories: catsBySource[source] ?? catsBySource[''],
		...(source === 'mdi' ? { setCategories: setCats } : {})
	});
}

const select = (label: string) => screen.getByLabelText(label) as HTMLSelectElement;
const opts = (sel: HTMLSelectElement) => [...sel.options].map((o) => o.textContent);
const lastAsk = () => api.getPictureList.mock.calls.at(-1)?.[1] as Record<string, unknown>;
const choose = (label: string, value: string) => fireEvent.change(select(label), { target: { value } });

beforeEach(() => {
	for (const f of Object.values(api)) f.mockReset();
	api.getPictureUsage.mockResolvedValue(pictureUsage());
	catsBySource = {
		'': [listCategory('uploads', 'Uploads', 0), listCategory('found', 'Discovered', 0), listCategory('media', 'Media', 3), listCategory('yours:5', 'Empty', 0)],
		yours: [listCategory('uploads', 'Uploads', 0), listCategory('found', 'Discovered', 0), listCategory('media', 'Media', 1), listCategory('yours:5', 'Empty', 0)],
		builtin: [listCategory('uploads', 'Uploads', 0), listCategory('found', 'Discovered', 0), listCategory('media', 'Media', 2), listCategory('yours:5', 'Empty', 0)],
		mdi: [listCategory('uploads', 'Uploads', 0), listCategory('found', 'Discovered', 0), listCategory('media', 'Media', 2), listCategory('yours:5', 'Empty', 0)]
	};
	setCats = [
		{ name: 'Animal', count: 20 },
		{ name: 'Weather', count: 0 },
		{ name: 'Nature', count: 9 },
		{ name: 'Other', count: 30 }
	];
	api.getPictureList.mockImplementation(async (_kind: string, ask = {}) => answer(ask));
});

async function shown(kind: 'icon' | 'background' = 'icon') {
	render(PictureList, { props: { kind, mode: 'manage' } });
	await screen.findByRole('list', { name: kind === 'icon' ? 'Icons' : 'Backgrounds' });
	await waitFor(() => expect(opts(select('Category')).length).toBeGreaterThan(1));
}

describe('PictureList: the one Category list (owner ruling 2026-12-04)', () => {
	it('Source\'s first choice is "All icons (n)" on icons and "All backgrounds (n)" on backgrounds, never "Both"', async () => {
		await shown('icon');
		expect(opts(select('Source'))[0]).toBe('All icons (120)');
		expect(document.body.textContent).not.toMatch(/\bBoth\b/);
	});

	it('backgrounds: "All backgrounds (n)", and Uploads stays though empty', async () => {
		catsBySource[''] = [listCategory('uploaded', 'Uploads', 0), listCategory('servers', 'Servers', 4), listCategory('yours:5', 'Empty', 0)];
		await shown('background');
		expect(opts(select('Source'))[0]).toBe('All backgrounds (120)');
		expect(opts(select('Category'))).toEqual(['All categories (120)', 'Uploads (0)', 'Servers (4)']);
	});

	it('one Category drop-down, All first; an empty category is left out, but Uploads and Discovered stay under All icons and Yours', async () => {
		await shown();
		expect(opts(select('Category'))).toEqual(['All categories (120)', 'Uploads (0)', 'Discovered (0)', 'Media (3)']);
		expect(screen.getAllByRole('combobox', { name: /categor/i })).toHaveLength(1);
		await choose('Source', 'yours');
		await waitFor(() => expect(opts(select('Category'))).toEqual(['All categories (4)', 'Uploads (0)', 'Discovered (0)', 'Media (1)']));
		// Any other Source: Uploads and Discovered are left out when empty, like the rest.
		await choose('Source', 'builtin');
		await waitFor(() => expect(opts(select('Category'))).toEqual(['All categories (116)', 'Media (2)']));
	});

	it('the category chosen stays listed when its count goes to 0', async () => {
		await shown();
		await choose('Category', 'media');
		await waitFor(() => expect(lastAsk()).toMatchObject({ category: 'media' }));
		catsBySource[''] = catsBySource[''].map((c) => (c.ref === 'media' ? { ...c, count: 0 } : c));
		await fireEvent.change(screen.getByLabelText('Sort by'), { target: { value: 'most-used' } });
		await waitFor(() => expect(opts(select('Category'))).toContain('Media (0)'));
		expect(select('Category').value).toBe('media');
		expect(opts(select('Category'))).not.toContain('Empty (0)');
	});

	it("a set with categories of its own lists those in the same drop-down (Other last, an empty one left out) and sends the choice as setCategory", async () => {
		await shown();
		await choose('Source', 'mdi');
		await waitFor(() => expect(opts(select('Category'))).toEqual(['All categories (56)', 'Animal (20)', 'Nature (9)', 'Other (30)']));
		// HOPS's categories are not offered while the set's are; no second drop-down.
		expect(document.querySelector('[id$="-set-category"]')).toBeNull();
		expect(screen.getAllByRole('combobox', { name: /categor/i })).toHaveLength(1);
		await choose('Category', 'Nature');
		await waitFor(() => expect(lastAsk()).toMatchObject({ source: 'mdi', setCategory: 'Nature', category: '' }));
		// The chosen set category stays listed if it empties.
		setCats = setCats.map((c) => (c.name === 'Nature' ? { ...c, count: 0 } : c));
		await fireEvent.change(screen.getByLabelText('Sort by'), { target: { value: 'most-used' } });
		await waitFor(() => expect(opts(select('Category'))).toEqual(['All categories (56)', 'Animal (20)', 'Nature (0)', 'Other (30)']));
	});

	it('changing Source starts the Category list on All: both category and setCategory are cleared', async () => {
		await shown();
		await choose('Category', 'media');
		await waitFor(() => expect(lastAsk()).toMatchObject({ source: '', category: 'media' }));
		await choose('Source', 'mdi');
		await waitFor(() => expect(lastAsk()).toMatchObject({ source: 'mdi', category: '', setCategory: '' }));
		expect(select('Category').value).toBe('');
		await choose('Category', 'Animal');
		await waitFor(() => expect(lastAsk()).toMatchObject({ source: 'mdi', setCategory: 'Animal' }));
		await choose('Source', 'app');
		await waitFor(() => expect(lastAsk()).toMatchObject({ source: 'app', category: '', setCategory: '' }));
		expect(select('Category').value).toBe('');
		await waitFor(() => expect(opts(select('Category'))).toEqual(['All categories (60)', 'Media (3)']));
	});

	it('no notes about the counts, under any Source', async () => {
		await shown();
		for (const source of ['', 'yours', 'builtin', 'mdi']) {
			await choose('Source', source);
			await waitFor(() => expect(lastAsk()).toMatchObject({ source }));
			expect(screen.queryByTestId('set-only-count')).toBeNull();
			expect(screen.queryByTestId('category-overlap-note')).toBeNull();
			expect(document.body.textContent).not.toMatch(/add up to more than All|In a set's own categories|choose the set as Source/);
		}
	});
});
