import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen, fireEvent, within } from '@testing-library/svelte';
import Harness from './PagerTestHarness.svelte';

const rows = () => within(screen.getByRole('list', { name: 'Rows' })).getAllByRole('listitem').map((li) => li.textContent);
const sizeBox = () => screen.getByLabelText('Rows per page') as HTMLSelectElement;

beforeEach(() => localStorage.clear());
afterEach(() => vi.restoreAllMocks());

describe('Pager', () => {
	it('the folder page navigator « ‹ 1 2 3 › », Showing x–y of n, and Rows per page 25 / 50 / 100 / 200; 50 by default', async () => {
		render(Harness, { props: { total: 120 } });
		expect([...sizeBox().options].map((o) => o.value)).toEqual(['25', '50', '100', '200']);
		expect(sizeBox().value).toBe('50');
		expect(rows()).toHaveLength(50);
		const nav = screen.getByRole('navigation', { name: 'Test pages' });
		expect(nav.textContent).toContain('Page 1 of 3');
		expect(screen.getByRole('button', { name: 'Page 1' }).getAttribute('aria-current')).toBe('page');
		expect(screen.getByText(/Showing 1–50 of 120/)).toBeTruthy();
		// Page 1: nothing before it (« ‹ hidden, as on a folder).
		expect(screen.queryByRole('button', { name: 'Previous page' })).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Next page' }));
		expect(nav.textContent).toContain('Page 2 of 3');
		expect(screen.getByRole('button', { name: 'Page 2' }).getAttribute('aria-current')).toBe('page');
		expect(rows()[0]).toBe('Row 51');
		await fireEvent.click(screen.getByRole('button', { name: 'Last page' }));
		expect(screen.getByText(/Showing 101–120 of 120/)).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: 'First page' }));
		expect(rows()[0]).toBe('Row 1');
	});

	it('changing the size keeps the first row on screen, and is remembered for this list', async () => {
		render(Harness, { props: { total: 300 } });
		await fireEvent.click(screen.getByRole('button', { name: 'Next page' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Next page' })); // rows 101–150
		await fireEvent.change(sizeBox(), { target: { value: '25' } });
		expect(rows()[0]).toBe('Row 101');
		expect(screen.getByRole('navigation').textContent).toContain('Page 5 of 12');
		await fireEvent.change(sizeBox(), { target: { value: '200' } });
		expect(rows()[0]).toBe('Row 1');
		expect(rows()).toContain('Row 101');
		expect(localStorage.getItem('hops-rows-per-page:test-list')).toBe('200');
	});

	it('a remembered choice is used next time; another list keeps its own', () => {
		localStorage.setItem('hops-rows-per-page:test-list', '100');
		const { unmount } = render(Harness, { props: { total: 300 } });
		expect(sizeBox().value).toBe('100');
		expect(rows()).toHaveLength(100);
		unmount();
		render(Harness, { props: { total: 300, listKey: 'other' } });
		expect(sizeBox().value).toBe('50');
	});

	it('storage that throws: still pages at 50, and changing the size still works', async () => {
		vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
			throw new Error('denied');
		});
		vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
			throw new Error('denied');
		});
		render(Harness, { props: { total: 120 } });
		expect(rows()).toHaveLength(50);
		await fireEvent.change(sizeBox(), { target: { value: '100' } });
		expect(rows()).toHaveLength(100);
	});

	it('one rule (Task 67): no pager for 25 rows or fewer; past 25 it pages', () => {
		const { unmount } = render(Harness, { props: { total: 25 } });
		expect(rows()).toHaveLength(25);
		expect(screen.queryByRole('navigation')).toBeNull();
		expect(screen.queryByLabelText('Rows per page')).toBeNull();
		expect(screen.queryByText(/Showing/)).toBeNull();
		unmount();
		render(Harness, { props: { total: 26 } });
		expect(screen.getByRole('navigation', { name: 'Test pages' })).toBeTruthy();
		expect(screen.getByText(/Showing 1–26 of 26/)).toBeTruthy();
	});

	it('a short filtered list says "Showing n of m" in the pager\'s place, once; unfiltered or empty, nothing', () => {
		const { unmount } = render(Harness, { props: { total: 12, all: 40 } });
		expect(screen.getByRole('status').textContent).toBe('Showing 12 of 40');
		expect(screen.queryByRole('navigation')).toBeNull();
		unmount();
		const second = render(Harness, { props: { total: 12, all: 12 } });
		expect(screen.queryByText(/Showing/)).toBeNull();
		second.unmount();
		render(Harness, { props: { total: 0, all: 12 } });
		expect(screen.queryByText(/Showing/)).toBeNull();
	});
});
