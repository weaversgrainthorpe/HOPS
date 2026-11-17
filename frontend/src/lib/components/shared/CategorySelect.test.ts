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
	it('Uploads, Discovered, a separator screen readers skip, then the rest A–Z, each with its count', () => {
		const { container } = render(CategorySelect, {
			props: { categories: cats, value: '', counts: new Map([['media', 14], ['uploads', 3]]), allLabel: 'All categories' }
		});
		const opts = [...container.querySelectorAll('option')];
		expect(opts.map((o) => o.textContent)).toEqual([
			'All categories', 'Uploads (3)', 'Discovered (0)', '──────────', 'apps (0)', 'Media & Streaming (14)', 'Operating Systems (0)'
		]);
		const sep = opts[3];
		expect(sep.disabled).toBe(true);
		expect(sep.getAttribute('aria-hidden')).toBe('true');
	});

	it('without counts or an "all" option (Upload into)', () => {
		const { container } = render(CategorySelect, { props: { categories: cats, value: 'uploads' } });
		const opts = [...container.querySelectorAll('option')];
		expect(opts[0].textContent).toBe('Uploads');
		expect(opts.map((o) => o.value)).toEqual(['uploads', 'found', '--separator--', 'mine', 'media', 'os']);
		expect((container.querySelector('select') as HTMLSelectElement).value).toBe('uploads');
	});

	it('no separator when nothing comes before or after it', () => {
		const { container } = render(CategorySelect, { props: { categories: [cats[0], cats[1]], value: 'media' } });
		expect(container.querySelector('[data-separator]')).toBeNull();
	});
});
