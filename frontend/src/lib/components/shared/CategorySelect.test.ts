import { describe, it, expect } from 'vitest';
import { render } from '@testing-library/svelte';
import CategorySelect from './CategorySelect.svelte';

const cats = [
	{ id: 'media', name: 'Media & Streaming' },
	{ id: 'mine', name: 'apps' },
	{ id: 'found', name: 'Discovered' },
	{ id: 'uploads', name: 'Uploads' },
	{ id: 'os', name: 'Operating Systems' }
];

describe('CategorySelect', () => {
	it('Uploads, Discovered, then the rest A–Z in the "Categories" group (the divider), each with its count', () => {
		const { container } = render(CategorySelect, {
			props: { categories: cats, value: '', counts: new Map([['media', 14], ['uploads', 3]]), allLabel: 'All categories' }
		});
		const opts = [...container.querySelectorAll('option')];
		expect(opts.map((o) => o.textContent)).toEqual([
			'All categories', 'Uploads (3)', 'Discovered (0)', 'apps (0)', 'Media & Streaming (14)', 'Operating Systems (0)'
		]);
		// The divider is the group's heading (a native list ignores <hr> styles; Chromium draws a black
		// line, invisible on a dark list): no option, nothing to choose. No <hr> is left.
		expect(container.querySelector('hr')).toBeNull();
		const group = container.querySelector('select > optgroup[data-separator]') as HTMLOptGroupElement;
		expect(group.label).toBe('Categories');
		expect(group.previousElementSibling?.textContent).toBe('Discovered (0)');
		expect([...group.querySelectorAll('option')].map((o) => o.textContent)).toEqual([
			'apps (0)', 'Media & Streaming (14)', 'Operating Systems (0)'
		]);
		expect((container.querySelector('select') as HTMLSelectElement).options).toHaveLength(6);
	});

	it('lastIds come after the rest A–Z (a set\'s "Other", listed last as "Not in a category" was)', () => {
		const set = [{ id: 'Other', name: 'Other' }, { id: 'Animal', name: 'Animal' }, { id: 'Weather', name: 'Weather' }];
		const { container } = render(CategorySelect, { props: { categories: set, value: '', firstIds: [], lastIds: ['Other'], allLabel: 'All' } });
		expect([...container.querySelectorAll('option')].map((o) => o.textContent)).toEqual(['All', 'Animal', 'Weather', 'Other']);
	});

	it('without counts or an "all" option (the Edit… dialog\'s Category)', () => {
		const { container } = render(CategorySelect, { props: { categories: cats, value: 'uploads' } });
		const opts = [...container.querySelectorAll('option')];
		expect(opts[0].textContent).toBe('Uploads');
		expect(opts.map((o) => o.value)).toEqual(['uploads', 'found', 'mine', 'media', 'os']);
		expect(container.querySelector('select > optgroup[data-separator]')).toBeTruthy();
		expect((container.querySelector('select') as HTMLSelectElement).value).toBe('uploads');
	});

	it('no separator when nothing comes before or after it', () => {
		const { container } = render(CategorySelect, { props: { categories: [cats[0], cats[1]], value: 'media' } });
		expect(container.querySelector('[data-separator]')).toBeNull();
		expect(container.querySelector('optgroup')).toBeNull();
		expect([...container.querySelectorAll('option')].map((o) => o.value)).toEqual(['mine', 'media']);
	});

	it('headLabel names the first group, restLabel the rest ("Your icons" / "Categories"); No category is the last option of the rest', () => {
		const { container } = render(CategorySelect, {
			props: {
				categories: cats, value: '', headLabel: 'Your icons', allLabel: 'All categories', allCount: 10,
				counts: new Map([['media', 4], ['uploads', 3]]), noCategoryLabel: 'No category', noCategoryCount: 3
			}
		});
		const groups = [...container.querySelectorAll('select > optgroup')] as HTMLOptGroupElement[];
		expect(groups.map((g) => g.label)).toEqual(['Your icons', 'Categories']);
		expect([...groups[0].querySelectorAll('option')].map((o) => o.value)).toEqual(['uploads', 'found']);
		const last = [...groups[1].querySelectorAll('option')].pop()!;
		expect(last.textContent).toBe('No category (3)');
		expect(last.value).toBe('__none__');
		// The counts add up to All categories.
		const n = (o: Element) => Number(o.textContent!.match(/\((\d+)\)$/)![1]);
		const opts = [...container.querySelectorAll('option')];
		expect(opts.slice(1).reduce((t, o) => t + n(o), 0)).toBe(n(opts[0]));
	});

	it('Backgrounds name their first group "Your backgrounds"; a list with no headLabel keeps its first entries plain above "Categories"', () => {
		const a = render(CategorySelect, { props: { categories: cats, value: '', headLabel: 'Your backgrounds' } });
		expect([...a.container.querySelectorAll('select > optgroup')].map((g) => (g as HTMLOptGroupElement).label)).toEqual(['Your backgrounds', 'Categories']);
		a.unmount();
		const b = render(CategorySelect, { props: { categories: cats, value: '' } });
		expect([...b.container.querySelectorAll('select > optgroup')].map((g) => (g as HTMLOptGroupElement).label)).toEqual(['Categories']);
		expect(b.container.querySelector('select > option:first-child')?.textContent).toBe('Uploads');
		expect(b.container.querySelector('[data-head]')).toBeNull();
	});
});
