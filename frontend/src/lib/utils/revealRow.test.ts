import { describe, it, expect, vi, afterEach } from 'vitest';
import { markRow, pageHolding, ROW_MARK_MS } from './revealRow';

afterEach(() => {
	vi.useRealTimers();
	document.body.innerHTML = '';
});

describe('revealRow (Task 67 fix round 1)', () => {
	it('pageHolding: the 1-based page holding the row, or null', () => {
		const list = Array.from({ length: 120 }, (_, i) => i);
		expect(pageHolding(list, (n) => n === 0, 50)).toBe(1);
		expect(pageHolding(list, (n) => n === 49, 50)).toBe(1);
		expect(pageHolding(list, (n) => n === 50, 50)).toBe(2);
		expect(pageHolding(list, (n) => n === 119, 25)).toBe(5);
		expect(pageHolding(list, (n) => n === 999, 50)).toBeNull();
	});

	it('markRow outlines the row briefly (the new-copy mark), and says when it is not there', async () => {
		vi.useFakeTimers();
		document.body.innerHTML = '<ul><li data-row="a">A</li></ul>';
		expect(await markRow('[data-row="a"]')).toBe(true);
		const li = document.querySelector('[data-row="a"]')!;
		expect(li.getAttribute('data-copy-hit')).toMatch(/^(pulse|still)$/);
		vi.advanceTimersByTime(ROW_MARK_MS);
		expect(li.hasAttribute('data-copy-hit')).toBe(false);
		expect(await markRow('[data-row="gone"]')).toBe(false);
	});
});
