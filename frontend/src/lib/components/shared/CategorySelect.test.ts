import { describe, it, expect } from 'vitest';
import { render } from '@testing-library/svelte';
import CategorySelect from './CategorySelect.svelte';

const cats = [
	{ id: 'media', name: 'Media & streaming' },
	{ id: 'mine', name: 'apps' },
	{ id: 'found', name: 'Discovered' },
	{ id: 'uploads', name: 'Uploads' },
	{ id: 'os', name: 'Operating systems' }
];

describe('CategorySelect', () => {
	it('Uploads, Discovered, then the rest A–Z in the "Categories" group (the divider), each with its count', () => {
		const { container } = render(CategorySelect, {
			props: { categories: cats, value: '', counts: new Map([['media', 14], ['uploads', 3]]), allLabel: 'All categories' }
		});
		const opts = [...container.querySelectorAll('option')];
		expect(opts.map((o) => o.textContent)).toEqual([
			'All categories', 'Uploads (3)', 'Discovered (0)', 'apps (0)', 'Media & streaming (14)', 'Operating systems (0)'
		]);
		// The divider is the group's heading (a native list ignores <hr> styles; Chromium draws a black
		// line, invisible on a dark list): no option, nothing to choose. No <hr> is left.
		expect(container.querySelector('hr')).toBeNull();
		const group = container.querySelector('select > optgroup[data-separator]') as HTMLOptGroupElement;
		expect(group.label).toBe('Categories');
		expect(group.previousElementSibling?.textContent).toBe('Discovered (0)');
		expect([...group.querySelectorAll('option')].map((o) => o.textContent)).toEqual([
			'apps (0)', 'Media & streaming (14)', 'Operating systems (0)'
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

	it('the "all" option\'s own count', () => {
		const { container } = render(CategorySelect, {
			props: { categories: cats, value: '', allLabel: 'All categories', allCount: 1234, counts: new Map([['media', 4], ['uploads', 3]]) }
		});
		expect(container.querySelector('option')!.textContent).toBe('All categories (1,234)');
	});

	it('the first entries stay plain options above "Categories"', () => {
		const { container } = render(CategorySelect, { props: { categories: cats, value: '' } });
		expect([...container.querySelectorAll('select > optgroup')].map((g) => (g as HTMLOptGroupElement).label)).toEqual(['Categories']);
		expect(container.querySelector('select > option:first-child')?.textContent).toBe('Uploads');
	});
});
